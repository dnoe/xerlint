package xer

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	MaxXMLDepth           = 16
	MaxXMLTokenSize       = 256 * 1024
	MaxXMLAttrsPerElement = 64
	MaxXMLAttrBytes       = 16384
)

func hasPrefixFoldASCII(b []byte, lowerTarget string) bool {
	if len(b) < len(lowerTarget) {
		return false
	}
	for i := 0; i < len(lowerTarget); i++ {
		c := b[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lowerTarget[i] {
			return false
		}
	}
	return true
}

// ScanXMLFirewall inspects XML bytes at byte 0 to block UTF-16 BOMs, NUL bytes,
// and <!DOCTYPE / <!ENTITY declarations using a zero-allocation streaming scan.
func ScanXMLFirewall(raw []byte) error {
	if HasUTF16BOM(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return ErrUnknownDialect
	}
	trimmed, _ := StripBOM(raw)
	for i := 0; i < len(trimmed); {
		idx := bytes.IndexByte(trimmed[i:], '<')
		if idx < 0 {
			return nil
		}
		pos := i + idx
		rest := trimmed[pos:]
		if len(rest) >= 2 && rest[1] == '!' {
			if hasPrefixFoldASCII(rest, "<!doctype") || hasPrefixFoldASCII(rest, "<!entity") {
				return ErrXMLDTDProhibited
			}
		}
		i = pos + 1
	}
	return nil
}

// ParseMSPDIDocument streams an MS Project MSPDI XML document into the unified Document AST.
func ParseMSPDIDocument(raw []byte, opts ParseOptions) (*Document, error) {
	if err := ScanXMLFirewall(raw); err != nil {
		return nil, err
	}
	trimmed, hadBOM := StripBOM(raw)
	cleaned, encDiags, hadMojibake, encRepairs := ScanAndRepairEncoding(trimmed, opts.RepairMojibake)

	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxScheduleBytes
	}

	doc := &Document{
		Dialect:     DialectMSPDI,
		RawBytes:    len(raw),
		HadBOM:      hadBOM,
		HadMojibake: hadMojibake,
		Repairs:     encRepairs,
	}
	for _, ed := range encDiags {
		doc.appendDiagnostic(ed)
	}

	dec := xml.NewDecoder(bytes.NewReader(cleaned))
	dec.Entity = map[string]string{}
	dec.Strict = true
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(strings.TrimSpace(charset)) {
		case "", "utf-8", "utf8", "us-ascii", "ascii":
			return input, nil
		case "iso-8859-1", "latin1", "latin-1", "windows-1252", "cp1252", "ansi":
			rawBytes, rErr := io.ReadAll(io.LimitReader(input, int64(maxBytes)+1))
			if rErr != nil {
				return nil, rErr
			}
			if len(rawBytes) > maxBytes {
				return nil, ErrTooLarge
			}
			return bytes.NewReader(decodeCP1252(rawBytes)), nil
		default:
			return nil, fmt.Errorf("unsupported XML charset %q", charset)
		}
	}

	var stack []string
	var curText strings.Builder

	proj := Project{ProjID: "1", ShortName: "MSP-1"}
	minutesPerDay := int64(480)
	sawProjectRoot := false

	type mspPred struct {
		predUID  string
		linkType string
		lagRaw   string
		lagFmt   string
	}
	type mspTask struct {
		uid         string
		id          string
		name        string
		wbs         string
		summary     bool
		milestone   bool
		duration    string
		remDuration string
		start       string
		finish      string
		actStart    string
		actFinish   string
		earlyStart  string
		earlyFinish string
		lateStart   string
		lateFinish  string
		baseStart   string
		baseFinish  string
		totalSlack  string
		freeSlack   string
		pctComp     string
		cstrType    string
		cstrDate    string
		calUID      string
		hasBase0    bool
		preds       []mspPred
	}
	type mspRes struct {
		uid   string
		name  string
		short string
		rtype string
		email string
		cal   string
	}
	type mspAsgn struct {
		uid     string
		taskUID string
		rsrcUID string
		work    string
		remWork string
		actWork string
		cost    string
	}
	type mspCal struct {
		uid           string
		name          string
		isBase        bool
		workdays      [7]bool
		holidays      map[string]bool
		workOverrides map[string]bool
	}

	var curTask *mspTask
	var curPred *mspPred
	var curRes *mspRes
	var curAsgn *mspAsgn
	var curCal *mspCal
	var curWeekday int
	var curDayWorking bool
	var inBaseline bool
	var curBaseNum string
	var curBaseStart string
	var curBaseFinish string
	var inException bool
	var curExcFrom string
	var curExcTo string
	var curExcWorking string

	var rawTasks []mspTask
	var rawRes []mspRes
	var rawAsgn []mspAsgn
	var rawCals []mspCal

	maxRows := opts.MaxRows
	if maxRows <= 0 {
		maxRows = MaxRows
	}
	totalRecords := 0
	bumpRecords := func(kind string) error {
		totalRecords++
		if totalRecords > maxRows {
			return fmt.Errorf("%w: XML %s record count exceeds %d", ErrTooLarge, kind, maxRows)
		}
		return nil
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			line, _ := dec.InputPos()
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_XML_SYNTAX",
				Line:     line,
				Message:  fmt.Sprintf("XML parse error: %v", err),
			})
			return doc, nil
		}

		switch el := tok.(type) {
		case xml.StartElement:
			if len(stack) >= MaxXMLDepth {
				line, _ := dec.InputPos()
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_XML_DEPTH_EXCEEDED",
					Line:     line,
					Message:  fmt.Sprintf("XML nesting depth exceeds maximum %d", MaxXMLDepth),
				})
				return doc, nil
			}
			if len(el.Attr) > MaxXMLAttrsPerElement {
				line, _ := dec.InputPos()
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_XML_ATTR_LIMIT",
					Line:     line,
					Message:  fmt.Sprintf("XML element <%s> has %d attributes (max %d)", el.Name.Local, len(el.Attr), MaxXMLAttrsPerElement),
				})
				return doc, nil
			}
			attrBytes := 0
			for _, a := range el.Attr {
				attrBytes += len(a.Name.Local) + len(a.Value)
			}
			if attrBytes > MaxXMLAttrBytes {
				line, _ := dec.InputPos()
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_XML_ATTR_LIMIT",
					Line:     line,
					Message:  fmt.Sprintf("XML element <%s> attributes exceed %d bytes", el.Name.Local, MaxXMLAttrBytes),
				})
				return doc, nil
			}

			name := el.Name.Local
			if len(stack) == 0 {
				if name != "Project" {
					return nil, ErrUnknownDialect
				}
				sawProjectRoot = true
			}
			stack = append(stack, name)
			curText.Reset()

			parent := ""
			if len(stack) >= 2 {
				parent = stack[len(stack)-2]
			}
			switch {
			case name == "Calendar" && parent == "Calendars":
				if recErr := bumpRecords("Calendar"); recErr != nil {
					return nil, recErr
				}
				curCal = &mspCal{
					holidays:      map[string]bool{},
					workOverrides: map[string]bool{},
				}
			case name == "WeekDay" && curCal != nil:
				curWeekday = 0
				curDayWorking = false
			case name == "Exception" && curCal != nil:
				inException = true
				curExcFrom = ""
				curExcTo = ""
				curExcWorking = ""
			case name == "Task" && parent == "Tasks":
				if recErr := bumpRecords("Task"); recErr != nil {
					return nil, recErr
				}
				curTask = &mspTask{calUID: "1"}
			case name == "Baseline" && curTask != nil:
				inBaseline = true
				curBaseNum = ""
				curBaseStart = ""
				curBaseFinish = ""
			case name == "PredecessorLink" && curTask != nil:
				if recErr := bumpRecords("PredecessorLink"); recErr != nil {
					return nil, recErr
				}
				curPred = &mspPred{linkType: "1"}
			case name == "Resource" && parent == "Resources":
				if recErr := bumpRecords("Resource"); recErr != nil {
					return nil, recErr
				}
				curRes = &mspRes{}
			case name == "Assignment" && parent == "Assignments":
				if recErr := bumpRecords("Assignment"); recErr != nil {
					return nil, recErr
				}
				curAsgn = &mspAsgn{}
			}

		case xml.CharData:
			if curText.Len()+len(el) > MaxXMLTokenSize {
				line, _ := dec.InputPos()
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_XML_TOKEN_LIMIT",
					Line:     line,
					Message:  "XML text node exceeds maximum size",
				})
				return doc, nil
			}
			curText.Write(el)

		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			name := el.Name.Local
			val := strings.TrimSpace(curText.String())
			parent := ""
			if len(stack) >= 2 {
				parent = stack[len(stack)-2]
			}
			stack = stack[:len(stack)-1]

			switch {
			case parent == "Project":
				switch name {
				case "Name", "Title":
					if proj.Name == "" || name == "Title" {
						proj.Name = val
						if val != "" {
							proj.ShortName = val
						}
					}
				case "StartDate":
					proj.PlanStartDate, proj.PlanStartTime = normalizeMSPDate(val)
				case "FinishDate":
					proj.PlanEndDate, proj.PlanEndTime = normalizeMSPDate(val)
					proj.ScdEndDate, proj.ScdEndTime = proj.PlanEndDate, proj.PlanEndTime
				case "StatusDate", "CurrentDate":
					if name == "StatusDate" || proj.LastRecalcDate == "" {
						proj.LastRecalcDate, proj.LastRecalcTime = normalizeMSPDate(val)
					}
				case "MinutesPerDay":
					if m, err := strconv.ParseInt(val, 10, 64); err == nil && m > 0 {
						minutesPerDay = m
					}
				case "CurrencyCode":
					doc.Header.Currency = val
				}

			case curCal != nil && inException:
				switch name {
				case "FromDate":
					curExcFrom = val
				case "ToDate":
					curExcTo = val
				case "DayWorking":
					curExcWorking = val
				case "Exception":
					inException = false
					if fromT, okF := ParseXERDate(curExcFrom); okF {
						toT := fromT
						if t2, okT := ParseXERDate(curExcTo); okT && !t2.Before(fromT) {
							toT = t2
						}
						isWork := curExcWorking == "1" || strings.EqualFold(curExcWorking, "true")
						startDay := time.Date(fromT.Year(), fromT.Month(), fromT.Day(), 0, 0, 0, 0, time.UTC)
						endDay := time.Date(toT.Year(), toT.Month(), toT.Day(), 0, 0, 0, 0, time.UTC)
						for d, steps := startDay, 0; !d.After(endDay) && steps < 366; d, steps = d.AddDate(0, 0, 1), steps+1 {
							dt := d.Format("2006-01-02")
							if isWork {
								curCal.workOverrides[dt] = true
							} else {
								curCal.holidays[dt] = true
							}
						}
					}
				}

			case curCal != nil:
				switch name {
				case "UID":
					if parent == "Calendar" {
						curCal.uid = val
					}
				case "Name":
					if parent == "Calendar" {
						curCal.name = val
					}
				case "IsBaseCalendar":
					if parent == "Calendar" {
						curCal.isBase = val == "1" || strings.EqualFold(val, "true")
					}
				case "DayType":
					if parent == "WeekDay" {
						if d, err := strconv.Atoi(val); err == nil && d >= 1 && d <= 7 {
							curWeekday = d
						}
					}
				case "DayWorking":
					if parent == "WeekDay" {
						curDayWorking = val == "1" || strings.EqualFold(val, "true")
					}
				case "WeekDay":
					if curWeekday >= 1 && curWeekday <= 7 {
						curCal.workdays[curWeekday-1] = curDayWorking
					}
				case "Calendar":
					rawCals = append(rawCals, *curCal)
					curCal = nil
				}

			case curPred != nil:
				switch name {
				case "PredecessorUID":
					curPred.predUID = val
				case "Type":
					curPred.linkType = val
				case "LinkLag":
					curPred.lagRaw = val
				case "LagFormat":
					curPred.lagFmt = val
				case "PredecessorLink":
					curTask.preds = append(curTask.preds, *curPred)
					curPred = nil
				}

			case curTask != nil && inBaseline:
				switch name {
				case "Number":
					curBaseNum = val
				case "Start":
					curBaseStart = val
				case "Finish":
					curBaseFinish = val
				case "Baseline":
					inBaseline = false
					if curBaseNum == "0" || (curBaseNum == "" && !curTask.hasBase0 && curTask.baseStart == "" && curTask.baseFinish == "") {
						curTask.baseStart = curBaseStart
						curTask.baseFinish = curBaseFinish
						if curBaseNum == "0" {
							curTask.hasBase0 = true
						}
					}
				}

			case curTask != nil:
				switch name {
				case "UID":
					curTask.uid = val
				case "ID":
					curTask.id = val
				case "Name":
					curTask.name = val
				case "WBS":
					curTask.wbs = val
				case "Summary":
					curTask.summary = val == "1" || strings.EqualFold(val, "true")
				case "Milestone":
					curTask.milestone = val == "1" || strings.EqualFold(val, "true")
				case "Duration":
					curTask.duration = val
				case "RemainingDuration":
					curTask.remDuration = val
				case "Start":
					curTask.start = val
				case "Finish":
					curTask.finish = val
				case "ActualStart":
					curTask.actStart = val
				case "ActualFinish":
					curTask.actFinish = val
				case "EarlyStart":
					curTask.earlyStart = val
				case "EarlyFinish":
					curTask.earlyFinish = val
				case "LateStart":
					curTask.lateStart = val
				case "LateFinish":
					curTask.lateFinish = val
				case "TotalSlack":
					curTask.totalSlack = val
				case "FreeSlack":
					curTask.freeSlack = val
				case "PercentComplete":
					curTask.pctComp = val
				case "ConstraintType":
					curTask.cstrType = val
				case "ConstraintDate":
					curTask.cstrDate = val
				case "CalendarUID":
					if val != "" {
						curTask.calUID = val
					}
				case "Task":
					rawTasks = append(rawTasks, *curTask)
					curTask = nil
				}

			case curRes != nil:
				switch name {
				case "UID":
					curRes.uid = val
				case "Name":
					curRes.name = val
				case "Initials":
					curRes.short = val
				case "Type":
					curRes.rtype = val
				case "EmailAddress":
					curRes.email = val
				case "CalendarUID":
					curRes.cal = val
				case "Resource":
					rawRes = append(rawRes, *curRes)
					curRes = nil
				}

			case curAsgn != nil:
				switch name {
				case "UID":
					curAsgn.uid = val
				case "TaskUID":
					curAsgn.taskUID = val
				case "ResourceUID":
					curAsgn.rsrcUID = val
				case "Work":
					curAsgn.work = val
				case "RemainingWork":
					curAsgn.remWork = val
				case "ActualWork":
					curAsgn.actWork = val
				case "Cost":
					curAsgn.cost = val
				case "Assignment":
					rawAsgn = append(rawAsgn, *curAsgn)
					curAsgn = nil
				}
			}
			curText.Reset()
		}
	}

	if !sawProjectRoot {
		return nil, ErrUnknownDialect
	}

	if proj.LastRecalcDate == "" {
		proj.LastRecalcDate = proj.PlanStartDate
		proj.LastRecalcTime = proj.PlanStartTime
	}
	doc.Projects = append(doc.Projects, proj)

	// Materialize calendars.
	if len(rawCals) == 0 {
		rawCals = append(rawCals, mspCal{
			uid:      "1",
			name:     "Standard",
			isBase:   true,
			workdays: [7]bool{false, true, true, true, true, true, false},
		})
	}
	for idx, rc := range rawCals {
		var wm [7]int64
		for d := 0; d < 7; d++ {
			if rc.workdays[d] {
				wm[d] = minutesPerDay
			}
		}
		exH := rc.holidays
		if exH == nil {
			exH = map[string]bool{}
		}
		exW := rc.workOverrides
		if exW == nil {
			exW = map[string]bool{}
		}
		doc.Calendars = append(doc.Calendars, Calendar{
			ClndrID:           rc.uid,
			ProjID:            proj.ProjID,
			Name:              rc.name,
			IsDefault:         idx == 0 || rc.uid == "1",
			DayHoursE4:        MinutesToHoursE4(minutesPerDay),
			MinutesPerDay:     minutesPerDay,
			WeekMinutes:       wm,
			Workdays:          rc.workdays,
			ExceptionHolidays: exH,
			ExceptionWorkdays: exW,
			Holidays:          SortedHolidays(exH),
		})
	}

	defaultCalID := doc.Calendars[0].ClndrID

	// Materialize WBS root node and map MSPDI <Task><WBS> codes into hierarchy.
	doc.WBS = append(doc.WBS, WBS{
		WBSID:     "1",
		ProjID:    proj.ProjID,
		ShortName: proj.ShortName,
		Name:      proj.Name,
		ProjNode:  true,
	})
	wbsIdxByCode := map[string]int{}
	var ensureWBS func(code, title string) string
	ensureWBS = func(code, title string) string {
		code = strings.TrimSpace(code)
		if code == "" || code == "0" {
			return "1"
		}
		if idx, ok := wbsIdxByCode[code]; ok {
			if title != "" && doc.WBS[idx].Name == code {
				doc.WBS[idx].Name = title
			}
			return doc.WBS[idx].WBSID
		}
		parentID := "1"
		if dot := strings.LastIndexByte(code, '.'); dot > 0 {
			parentCode := code[:dot]
			if parentCode != "" && parentCode != code {
				parentID = ensureWBS(parentCode, parentCode)
			}
		}
		wbsID := "WBS-" + code
		name := title
		if name == "" {
			name = code
		}
		wbsIdxByCode[code] = len(doc.WBS)
		doc.WBS = append(doc.WBS, WBS{
			WBSID:       wbsID,
			ProjID:      proj.ProjID,
			ParentWBSID: parentID,
			ShortName:   code,
			Name:        name,
		})
		return wbsID
	}
	// Pre-register summary tasks so WBS titles prefer summary task names.
	for _, rt := range rawTasks {
		if rt.uid != "0" && rt.summary && rt.wbs != "" {
			ensureWBS(rt.wbs, firstNonEmptyStr(rt.name, rt.wbs))
		}
	}

	predSeq := 0
	for _, rt := range rawTasks {
		// Skip MSPDI UID=0 project summary virtual task if unnamed or summary root.
		if rt.uid == "0" {
			continue
		}
		taskType := "TT_Task"
		if rt.summary {
			taskType = "TT_WBS"
		} else if rt.milestone {
			taskType = "TT_Mile"
		}
		pctBps := int64(0)
		if rt.pctComp != "" {
			if p, err := strconv.ParseInt(rt.pctComp, 10, 64); err == nil {
				pctBps = p * 100
			}
		}
		status := "TK_NotStart"
		if pctBps >= 10000 || rt.actFinish != "" {
			status = "TK_Complete"
		} else if pctBps > 0 || rt.actStart != "" {
			status = "TK_Active"
		}
		durMin := parseISO8601DurationMinutes(rt.duration)
		remMin := durMin
		if rt.remDuration != "" {
			remMin = parseISO8601DurationMinutes(rt.remDuration)
		} else if status == "TK_Complete" {
			remMin = 0
		}

		var tfMin int64
		hasTF := false
		if rt.totalSlack != "" {
			if tenths, err := strconv.ParseInt(rt.totalSlack, 10, 64); err == nil {
				tfMin = tenths / 10
				hasTF = true
			}
		}
		var ffMin int64
		if rt.freeSlack != "" {
			if tenths, err := strconv.ParseInt(rt.freeSlack, 10, 64); err == nil {
				ffMin = tenths / 10
			}
		}

		esRaw := firstNonEmptyStr(rt.earlyStart, rt.start)
		eeRaw := firstNonEmptyStr(rt.earlyFinish, rt.finish)
		es, est := normalizeMSPDate(esRaw)
		ee, eet := normalizeMSPDate(eeRaw)
		ls, lst := normalizeMSPDate(rt.lateStart)
		le, let := normalizeMSPDate(rt.lateFinish)
		as, ast := normalizeMSPDate(rt.actStart)
		ae, aet := normalizeMSPDate(rt.actFinish)
		ts, tst := normalizeMSPDate(rt.baseStart)
		te, tet := normalizeMSPDate(rt.baseFinish)
		cd, _ := normalizeMSPDate(rt.cstrDate)

		calID := rt.calUID
		if calID == "" {
			calID = defaultCalID
		}
		code := rt.id
		if code == "" {
			code = "MSP-" + rt.uid
		}

		wbsID := ensureWBS(rt.wbs, "")
		doc.Tasks = append(doc.Tasks, Task{
			TaskID:            rt.uid,
			ProjID:            proj.ProjID,
			WBSID:             wbsID,
			ClndrID:           calID,
			TaskCode:          code,
			TaskName:          rt.name,
			TaskType:          taskType,
			StatusCode:        status,
			PhysCompleteBps:   pctBps,
			TargetDrtnHoursE4: MinutesToHoursE4(durMin),
			RemainDrtnHoursE4: MinutesToHoursE4(remMin),
			TargetDrtnMin:     durMin,
			RemainDrtnMin:     remMin,
			TotalFloatHoursE4: MinutesToHoursE4(tfMin),
			FreeFloatHoursE4:  MinutesToHoursE4(ffMin),
			TotalFloatMin:     tfMin,
			FreeFloatMin:      ffMin,
			HasTotalFloat:     hasTF,
			ConstraintType:    mapMSPConstraint(rt.cstrType),
			ConstraintDate:    cd,
			EarlyStart:        es,
			EarlyEnd:          ee,
			LateStart:         ls,
			LateEnd:           le,
			ActualStart:       as,
			ActualEnd:         ae,
			TargetStart:       ts,
			TargetEnd:         te,
			DrivingPathFlag:   hasTF && tfMin <= 0,
			EarlyStartTime:    est,
			EarlyEndTime:      eet,
			LateStartTime:     lst,
			LateEndTime:       let,
			ActualStartTime:   ast,
			ActualEndTime:     aet,
			TargetStartTime:   tst,
			TargetEndTime:     tet,
		})

		for _, rp := range rt.preds {
			predSeq++
			lagMin := int64(0)
			switch strings.TrimSpace(rp.lagFmt) {
			case "19", "20", "51", "52":
				// MSPDI percent lag formats store percentage rather than tenths-of-minute.
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityWarning,
					Code:     "WARN_MSPDI_PERCENT_LAG",
					Table:    "TASKPRED",
					RecordID: strconv.Itoa(predSeq),
					Field:    "lag_hr_cnt",
					Message:  fmt.Sprintf("MSPDI PredecessorLink %s->%s uses percentage LagFormat=%s (lag=%s); lag duration treated as 0h", rp.predUID, rt.uid, rp.lagFmt, rp.lagRaw),
				})
			default:
				if rp.lagRaw != "" {
					if tenths, err := strconv.ParseInt(rp.lagRaw, 10, 64); err == nil {
						lagMin = tenths / 10
					}
				}
			}
			doc.Predecessors = append(doc.Predecessors, Predecessor{
				TaskPredID: strconv.Itoa(predSeq),
				TaskID:     rt.uid,
				PredTaskID: rp.predUID,
				ProjID:     proj.ProjID,
				PredProjID: proj.ProjID,
				PredType:   mapMSPLinkType(rp.linkType),
				LagHoursE4: MinutesToHoursE4(lagMin),
				LagMin:     lagMin,
			})
		}
	}

	for _, rr := range rawRes {
		if rr.uid == "0" {
			continue
		}
		rt := "RT_Labor"
		switch rr.rtype {
		case "0":
			rt = "RT_Mat"
		case "2":
			rt = "RT_Equip"
		}
		doc.Resources = append(doc.Resources, Resource{
			RsrcID:    rr.uid,
			ClndrID:   rr.cal,
			Name:      rr.name,
			ShortName: rr.short,
			Type:      rt,
			Email:     rr.email,
		})
	}

	for _, ra := range rawAsgn {
		if ra.taskUID == "0" || ra.rsrcUID == "0" || ra.rsrcUID == "" {
			continue
		}
		twMin := parseISO8601DurationMinutes(ra.work)
		rwMin := parseISO8601DurationMinutes(ra.remWork)
		awMin := parseISO8601DurationMinutes(ra.actWork)
		tcMinor, _ := ParseScaledInt64(ra.cost, 2)
		doc.TaskResources = append(doc.TaskResources, TaskResource{
			TaskRsrcID:      ra.uid,
			TaskID:          ra.taskUID,
			ProjID:          proj.ProjID,
			RsrcID:          ra.rsrcUID,
			TargetQtyE4:     MinutesToHoursE4(twMin),
			RemainQtyE4:     MinutesToHoursE4(rwMin),
			ActRegQtyE4:     MinutesToHoursE4(awMin),
			TargetCostMinor: tcMinor,
		})
	}

	return doc, nil
}

func normalizeMSPDate(raw string) (string, *time.Time) {
	if raw == "" {
		return "", nil
	}
	t, ok := ParseXERDate(raw)
	if !ok {
		return raw, nil
	}
	return t.UTC().Format("2006-01-02 15:04"), &t
}

func parseISO8601DurationMinutes(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = strings.TrimSpace(s[1:])
	}
	if !strings.HasPrefix(s, "P") {
		return 0
	}
	s = strings.TrimPrefix(s, "P")
	var days, hours, mins int64
	inTime := false
	var num strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == 'T' {
			inTime = true
			continue
		}
		if c >= '0' && c <= '9' {
			num.WriteByte(c)
			continue
		}
		v, _ := strconv.ParseInt(num.String(), 10, 64)
		num.Reset()
		switch c {
		case 'D':
			if !inTime {
				days = v
			}
		case 'H':
			hours = v
		case 'M':
			if inTime {
				mins = v
			}
		}
	}
	total := days*24*60 + hours*60 + mins
	if neg {
		return -total
	}
	return total
}

func mapMSPLinkType(t string) string {
	switch strings.TrimSpace(t) {
	case "0":
		return "PR_FF"
	case "1":
		return "PR_FS"
	case "2":
		return "PR_SF"
	case "3":
		return "PR_SS"
	default:
		return "PR_FS"
	}
}

func mapMSPConstraint(c string) string {
	switch strings.TrimSpace(c) {
	case "0", "":
		return "" // ASAP
	case "1":
		return "CS_ALAP"
	case "2":
		return "CS_MSO"
	case "3":
		return "CS_MFO"
	case "4":
		return "CS_SNET"
	case "5":
		return "CS_SNLT"
	case "6":
		return "CS_FNET"
	case "7":
		return "CS_FNLT"
	default:
		return c
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
