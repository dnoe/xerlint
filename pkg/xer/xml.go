package xer

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	MaxXMLDepth           = 16
	MaxXMLTokenSize       = 256 * 1024
	MaxXMLAttrsPerElement = 64
	MaxXMLAttrBytes       = 16384
	MaxWBSDepth           = 64
	MaxCalExceptionDays   = 20000
	MaxDocExceptionDays   = 20000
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
			if hasPrefixFoldASCII(rest, "<!doctype") ||
				hasPrefixFoldASCII(rest, "<!entity") ||
				hasPrefixFoldASCII(rest, "<!element") ||
				hasPrefixFoldASCII(rest, "<!attlist") ||
				hasPrefixFoldASCII(rest, "<!notation") {
				return ErrXMLDTDProhibited
			}
		}
		i = pos + 1
	}
	return nil
}

func xmlDeclaredLegacyCharset(b []byte) bool {
	limit := len(b)
	if limit > 256 {
		limit = 256
	}
	head := string(b[:limit])
	start := strings.Index(head, "<?xml")
	if start < 0 {
		return false
	}
	end := strings.Index(head[start:], "?>")
	if end < 0 {
		return false
	}
	prolog := strings.ToLower(head[start : start+end+2])
	for _, enc := range []string{"iso-8859-1", "latin1", "latin-1", "windows-1252", "cp1252", "ansi"} {
		if strings.Contains(prolog, `"`+enc+`"`) || strings.Contains(prolog, `'`+enc+`'`) {
			return true
		}
	}
	return false
}

// ParseMSPDIDocument streams an MS Project MSPDI XML document into the unified Document AST.
func ParseMSPDIDocument(raw []byte, opts ParseOptions) (*Document, error) {
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxScheduleBytes
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("%w: %d bytes exceeds limit %d", ErrTooLarge, len(raw), maxBytes)
	}
	if err := ScanXMLFirewall(raw); err != nil {
		return nil, err
	}
	trimmed, hadBOM := StripBOM(raw)
	var (
		cleaned     []byte
		encDiags    []Diagnostic
		hadMojibake bool
		encRepairs  []string
	)
	if xmlDeclaredLegacyCharset(trimmed) {
		cleaned = trimmed
	} else {
		cleaned, encDiags, hadMojibake, encRepairs = ScanAndRepairEncoding(trimmed, opts.RepairMojibake)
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
	projCalUID := ""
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
		isNull      bool
		inactive    bool
		external    bool
		duration    string
		remDuration string
		start       string
		finish      string
		actStart    string
		actFinish   string
		resume      string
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
		baseCalUID    string
		isBase        bool
		workdays      [7]bool
		weekDaySet    [7]bool
		weekShifts    [7][]ShiftInterval
		holidays      map[string]bool
		workOverrides map[string]bool
		excDays       int
	}

	var curTask *mspTask
	var curPred *mspPred
	var curRes *mspRes
	var curAsgn *mspAsgn
	var curCal *mspCal
	var curWeekday int
	var curDayWorking bool
	var curWeekShifts []ShiftInterval
	var curWorkFrom string
	var curWorkTo string
	var curWDExcFrom string
	var curWDExcTo string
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
	totalExcDays := 0
	bumpRecords := func(kind string) error {
		totalRecords++
		if totalRecords > maxRows {
			return fmt.Errorf("%w: XML %s record count exceeds %d", ErrTooLarge, kind, maxRows)
		}
		return nil
	}
	recordExcDay := func(cal *mspCal, dt string, isWork bool) error {
		totalExcDays++
		if totalExcDays > MaxDocExceptionDays {
			return fmt.Errorf("%w: expanded calendar exception days exceed document limit %d", ErrTooLarge, MaxDocExceptionDays)
		}
		cal.excDays++
		if cal.excDays > MaxCalExceptionDays {
			return fmt.Errorf("%w: expanded calendar exception days exceed calendar limit %d", ErrTooLarge, MaxCalExceptionDays)
		}
		if isWork {
			cal.workOverrides[dt] = true
		} else {
			cal.holidays[dt] = true
		}
		return nil
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if errors.Is(err, ErrTooLarge) {
				return nil, err
			}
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
					if strings.EqualFold(name, "APIBusinessObjects") {
						return nil, fmt.Errorf("%w: PMXML <APIBusinessObjects> is supported via XerHook API rather than offline xerlint", ErrUnknownDialect)
					}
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
				curWeekShifts = nil
				curWDExcFrom = ""
				curWDExcTo = ""
			case name == "WorkingTime" && curCal != nil:
				curWorkFrom = ""
				curWorkTo = ""
			case name == "Exception" && curCal != nil:
				if recErr := bumpRecords("Exception"); recErr != nil {
					return nil, recErr
				}
				inException = true
				curExcFrom = ""
				curExcTo = ""
				curExcWorking = ""
			case name == "Task" && parent == "Tasks":
				if recErr := bumpRecords("Task"); recErr != nil {
					return nil, recErr
				}
				curTask = &mspTask{}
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
				case "CalendarUID":
					if val != "" && !strings.HasPrefix(val, "-") {
						projCalUID = val
					}
				case "CurrencyCode":
					doc.Header.Currency = val
				}

			case curCal != nil && inException:
				switch name {
				case "FromDate":
					if parent == "TimePeriod" || parent == "Exception" {
						curExcFrom = val
					}
				case "ToDate":
					if parent == "TimePeriod" || parent == "Exception" {
						curExcTo = val
					}
				case "DayWorking":
					if parent == "Exception" {
						curExcWorking = val
					}
				case "Exception":
					if parent == "Exceptions" || parent == "Calendar" {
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
								if rErr := recordExcDay(curCal, d.Format("2006-01-02"), isWork); rErr != nil {
									return nil, rErr
								}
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
				case "BaseCalendarUID":
					if parent == "Calendar" && val != "" && !strings.HasPrefix(val, "-") {
						curCal.baseCalUID = val
					}
				case "DayType":
					if parent == "WeekDay" {
						if d, err := strconv.Atoi(val); err == nil && d >= 0 && d <= 7 {
							curWeekday = d
						}
					}
				case "DayWorking":
					if parent == "WeekDay" {
						curDayWorking = val == "1" || strings.EqualFold(val, "true")
					}
				case "FromDate":
					if parent == "TimePeriod" && !inException {
						curWDExcFrom = val
					}
				case "ToDate":
					if parent == "TimePeriod" && !inException {
						curWDExcTo = val
					}
				case "FromTime":
					if parent == "WorkingTime" {
						curWorkFrom = val
					}
				case "ToTime":
					if parent == "WorkingTime" {
						curWorkTo = val
					}
				case "WorkingTime":
					if parent == "WorkingTimes" || parent == "WeekDay" {
						if sMin, ok1 := parseHHMM(curWorkFrom); ok1 {
							if eMin, ok2 := parseHHMM(curWorkTo); ok2 {
								if iv, ok := makeShiftInterval(sMin, eMin); ok {
									curWeekShifts = append(curWeekShifts, iv)
								}
							}
						}
						curWorkFrom = ""
						curWorkTo = ""
					}
				case "WeekDay":
					if parent == "WeekDays" || parent == "Calendar" {
						if curWeekday >= 1 && curWeekday <= 7 {
							curCal.workdays[curWeekday-1] = curDayWorking
							curCal.weekDaySet[curWeekday-1] = true
							if curDayWorking && len(curWeekShifts) > 0 {
								curCal.weekShifts[curWeekday-1] = normalizeShiftIntervals(curWeekShifts)
							} else if !curDayWorking {
								curCal.weekShifts[curWeekday-1] = nil
							}
						} else if curWeekday == 0 && curWDExcFrom != "" {
							if recErr := bumpRecords("Exception"); recErr != nil {
								return nil, recErr
							}
							if fromT, okF := ParseXERDate(curWDExcFrom); okF {
								toT := fromT
								if t2, okT := ParseXERDate(curWDExcTo); okT && !t2.Before(fromT) {
									toT = t2
								}
								startDay := time.Date(fromT.Year(), fromT.Month(), fromT.Day(), 0, 0, 0, 0, time.UTC)
								endDay := time.Date(toT.Year(), toT.Month(), toT.Day(), 0, 0, 0, 0, time.UTC)
								for d, steps := startDay, 0; !d.After(endDay) && steps < 366; d, steps = d.AddDate(0, 0, 1), steps+1 {
									if rErr := recordExcDay(curCal, d.Format("2006-01-02"), curDayWorking); rErr != nil {
										return nil, rErr
									}
								}
							}
						}
						curWeekShifts = nil
						curWDExcFrom = ""
						curWDExcTo = ""
					}
				case "Calendar":
					if parent == "Calendars" {
						rawCals = append(rawCals, *curCal)
						curCal = nil
					}
				}

			case curPred != nil:
				if name == "PredecessorLink" && parent == "Task" {
					curTask.preds = append(curTask.preds, *curPred)
					curPred = nil
				} else if parent == "PredecessorLink" {
					switch name {
					case "PredecessorUID":
						curPred.predUID = val
					case "Type":
						curPred.linkType = val
					case "LinkLag":
						curPred.lagRaw = val
					case "LagFormat":
						curPred.lagFmt = val
					}
				}

			case curTask != nil && inBaseline:
				if name == "Baseline" && parent == "Task" {
					inBaseline = false
					if curBaseNum == "0" || (curBaseNum == "" && !curTask.hasBase0 && curTask.baseStart == "" && curTask.baseFinish == "") {
						curTask.baseStart = curBaseStart
						curTask.baseFinish = curBaseFinish
						if curBaseNum == "0" {
							curTask.hasBase0 = true
						}
					}
				} else if parent == "Baseline" {
					switch name {
					case "Number":
						curBaseNum = val
					case "Start":
						curBaseStart = val
					case "Finish":
						curBaseFinish = val
					}
				}

			case curTask != nil:
				if name == "Task" && parent == "Tasks" {
					rawTasks = append(rawTasks, *curTask)
					curTask = nil
				} else if parent == "Task" {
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
					case "IsNull":
						curTask.isNull = val == "1" || strings.EqualFold(val, "true")
					case "Active":
						curTask.inactive = val == "0" || strings.EqualFold(val, "false")
					case "ExternalTask":
						curTask.external = val == "1" || strings.EqualFold(val, "true")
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
					case "Resume":
						curTask.resume = val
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
					}
				}

			case curRes != nil:
				if name == "Resource" && parent == "Resources" {
					rawRes = append(rawRes, *curRes)
					curRes = nil
				} else if parent == "Resource" {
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
					}
				}

			case curAsgn != nil:
				if name == "Assignment" && parent == "Assignments" {
					rawAsgn = append(rawAsgn, *curAsgn)
					curAsgn = nil
				} else if parent == "Assignment" {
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
					}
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

	// Materialize calendars (inheriting BaseCalendarUID weekdays & exceptions when needed).
	if len(rawCals) == 0 {
		rawCals = append(rawCals, mspCal{
			uid:      "1",
			name:     "Standard",
			isBase:   true,
			workdays: [7]bool{false, true, true, true, true, true, false},
		})
	}
	rawCalByUID := make(map[string]*mspCal, len(rawCals))
	for i := range rawCals {
		rawCalByUID[rawCals[i].uid] = &rawCals[i]
	}
	resolveCal := func(rc *mspCal) ([7]bool, [7][]ShiftInterval, map[string]bool, map[string]bool) {
		var chain []*mspCal
		seen := map[string]bool{}
		for cur := rc; cur != nil && len(chain) < 8; {
			if seen[cur.uid] {
				break
			}
			seen[cur.uid] = true
			chain = append(chain, cur)
			if cur.baseCalUID == "" || cur.baseCalUID == cur.uid {
				break
			}
			cur = rawCalByUID[cur.baseCalUID]
		}
		var wd [7]bool
		var ws [7][]ShiftInterval
		var setMask [7]bool
		exH := map[string]bool{}
		exW := map[string]bool{}
		// Walk from base down to child so child overrides base.
		for i := len(chain) - 1; i >= 0; i-- {
			cur := chain[i]
			for d := 0; d < 7; d++ {
				if cur.weekDaySet[d] {
					wd[d] = cur.workdays[d]
					setMask[d] = true
					if cur.workdays[d] && len(cur.weekShifts[d]) > 0 {
						ws[d] = cur.weekShifts[d]
					} else if !cur.workdays[d] {
						ws[d] = nil
					}
				} else if !setMask[d] && cur.workdays[d] {
					wd[d] = true
					if len(cur.weekShifts[d]) > 0 {
						ws[d] = cur.weekShifts[d]
					}
				}
			}
			for dt := range cur.holidays {
				delete(exW, dt)
				exH[dt] = true
			}
			for dt := range cur.workOverrides {
				delete(exH, dt)
				exW[dt] = true
			}
		}
		anyWD := false
		for d := 0; d < 7; d++ {
			if wd[d] {
				anyWD = true
				break
			}
		}
		if !anyWD && len(chain) > 0 {
			hasExplicit := false
			for _, cur := range chain {
				for d := 0; d < 7; d++ {
					if cur.weekDaySet[d] {
						hasExplicit = true
						break
					}
				}
				if hasExplicit {
					break
				}
			}
			if !hasExplicit {
				wd = [7]bool{false, true, true, true, true, true, false}
			}
		}
		return wd, ws, exH, exW
	}

	defaultCalID := ""
	if projCalUID != "" && rawCalByUID[projCalUID] != nil {
		defaultCalID = projCalUID
	} else if rawCalByUID["1"] != nil {
		defaultCalID = "1"
	} else {
		defaultCalID = rawCals[0].uid
	}

	for idx := range rawCals {
		rc := &rawCals[idx]
		wd, resWS, exH, exW := resolveCal(rc)
		var wm [7]int64
		var ws [7][]ShiftInterval
		var totalDayMin int64
		var workDayCount int64
		for d := 0; d < 7; d++ {
			if wd[d] {
				if len(resWS[d]) > 0 {
					ws[d] = resWS[d]
					wm[d] = sumShiftIntervalMinutes(ws[d])
				} else {
					wm[d] = minutesPerDay
				}
				if wm[d] > 0 {
					totalDayMin += wm[d]
					workDayCount++
				}
			}
		}
		calMinPerDay := minutesPerDay
		if workDayCount > 0 {
			calMinPerDay = totalDayMin / workDayCount
		}
		doc.Calendars = append(doc.Calendars, Calendar{
			ClndrID:           rc.uid,
			ProjID:            proj.ProjID,
			Name:              rc.name,
			IsDefault:         rc.uid == defaultCalID || (defaultCalID == "" && idx == 0),
			DayHoursE4:        MinutesToHoursE4(calMinPerDay),
			MinutesPerDay:     calMinPerDay,
			WeekMinutes:       wm,
			WeekShifts:        ws,
			Workdays:          wd,
			ExceptionHolidays: exH,
			ExceptionWorkdays: exW,
			Holidays:          SortedHolidays(exH),
		})
	}

	// Materialize WBS root node and map MSPDI <Task><WBS> codes into hierarchy.
	doc.WBS = append(doc.WBS, WBS{
		WBSID:     "1",
		ProjID:    proj.ProjID,
		ShortName: proj.ShortName,
		Name:      proj.Name,
		ProjNode:  true,
	})
	wbsIdxByCode := map[string]int{}
	ensureWBS := func(code, title string) (string, error) {
		code = strings.TrimSpace(code)
		if code == "" || code == "0" {
			return "1", nil
		}
		if idx, ok := wbsIdxByCode[code]; ok {
			if title != "" && doc.WBS[idx].Name == code {
				doc.WBS[idx].Name = title
			}
			return doc.WBS[idx].WBSID, nil
		}
		// Count dot segments iteratively without allocating prefixes to prevent WBS OOM DoS.
		var prefixEnds []int
		for i := 0; i < len(code); i++ {
			if code[i] == '.' && i > 0 {
				prefixEnds = append(prefixEnds, i)
				if len(prefixEnds) >= MaxWBSDepth {
					return "", fmt.Errorf("%w: MSPDI WBS depth exceeds maximum %d", ErrTooLarge, MaxWBSDepth)
				}
			}
		}
		prefixEnds = append(prefixEnds, len(code))
		parentID := "1"
		for idx, end := range prefixEnds {
			segCode := code[:end]
			if existingIdx, ok := wbsIdxByCode[segCode]; ok {
				if idx == len(prefixEnds)-1 && title != "" && doc.WBS[existingIdx].Name == segCode {
					doc.WBS[existingIdx].Name = title
				}
				parentID = doc.WBS[existingIdx].WBSID
				continue
			}
			if recErr := bumpRecords("WBS"); recErr != nil {
				return "", recErr
			}
			wbsID := "WBS-" + segCode
			name := segCode
			if idx == len(prefixEnds)-1 && title != "" {
				name = title
			}
			wbsIdxByCode[segCode] = len(doc.WBS)
			doc.WBS = append(doc.WBS, WBS{
				WBSID:       wbsID,
				ProjID:      proj.ProjID,
				ParentWBSID: parentID,
				ShortName:   segCode,
				Name:        name,
			})
			parentID = wbsID
		}
		return parentID, nil
	}
	// Identify excluded tasks (UID=0 project root, IsNull=1 blank rows, Active=0 inactive tasks, ExternalTask=1 stubs)
	// and precompute successor presence for Finish Milestone classification.
	excludedTaskUIDs := map[string]bool{"0": true}
	validTaskUIDs := map[string]bool{}
	for _, rt := range rawTasks {
		if rt.uid == "" || rt.uid == "0" || rt.isNull || rt.inactive || rt.external {
			if rt.uid != "" {
				excludedTaskUIDs[rt.uid] = true
			}
			continue
		}
		validTaskUIDs[rt.uid] = true
	}
	hasSuccUID := map[string]bool{}
	for _, rt := range rawTasks {
		if !validTaskUIDs[rt.uid] {
			continue
		}
		for _, rp := range rt.preds {
			if !excludedTaskUIDs[rp.predUID] {
				hasSuccUID[rp.predUID] = true
			}
		}
	}

	// Pre-register summary tasks so WBS titles prefer summary task names.
	for _, rt := range rawTasks {
		if validTaskUIDs[rt.uid] && rt.summary && rt.wbs != "" {
			if _, wErr := ensureWBS(rt.wbs, firstNonEmptyStr(rt.name, rt.wbs)); wErr != nil {
				return nil, wErr
			}
		}
	}

	predSeq := 0
	for _, rt := range rawTasks {
		if !validTaskUIDs[rt.uid] {
			continue
		}
		var validPreds []mspPred
		for _, rp := range rt.preds {
			if !excludedTaskUIDs[rp.predUID] {
				validPreds = append(validPreds, rp)
			}
		}
		durMin := parseISO8601DurationMinutes(rt.duration)
		taskType := "TT_Task"
		if rt.summary {
			taskType = "TT_WBS"
		} else if rt.milestone && durMin == 0 {
			if len(validPreds) > 0 && !hasSuccUID[rt.uid] {
				taskType = "TT_FinMile"
			} else {
				taskType = "TT_Mile"
			}
		}
		pctBps := int64(0)
		if rt.pctComp != "" {
			if p, err := strconv.ParseInt(rt.pctComp, 10, 64); err == nil {
				pctBps = p * 100
			} else {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityWarning,
					Code:     "WARN_INVALID_NUMBER",
					Table:    "TASK",
					RecordID: rt.uid,
					Field:    "phys_complete_pct",
					Message:  fmt.Sprintf("invalid MSPDI PercentComplete %q on task UID %s", rt.pctComp, rt.uid),
				})
			}
		}
		status := "TK_NotStart"
		if pctBps >= 10000 || rt.actFinish != "" {
			status = "TK_Complete"
		} else if pctBps > 0 || rt.actStart != "" {
			status = "TK_Active"
		}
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
				tfMin = roundDiv10(tenths)
				hasTF = true
			} else {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityWarning,
					Code:     "WARN_INVALID_NUMBER",
					Table:    "TASK",
					RecordID: rt.uid,
					Field:    "total_float_hr_cnt",
					Message:  fmt.Sprintf("invalid MSPDI TotalSlack %q on task UID %s", rt.totalSlack, rt.uid),
				})
			}
		}
		var ffMin int64
		if rt.freeSlack != "" {
			if tenths, err := strconv.ParseInt(rt.freeSlack, 10, 64); err == nil {
				ffMin = roundDiv10(tenths)
			} else {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityWarning,
					Code:     "WARN_INVALID_NUMBER",
					Table:    "TASK",
					RecordID: rt.uid,
					Field:    "free_float_hr_cnt",
					Message:  fmt.Sprintf("invalid MSPDI FreeSlack %q on task UID %s", rt.freeSlack, rt.uid),
				})
			}
		}

		parseDateWarn := func(field, raw string) (string, *time.Time) {
			norm, t := normalizeMSPDate(raw)
			if strings.TrimSpace(raw) != "" && t == nil {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityWarning,
					Code:     "WARN_INVALID_DATE",
					Table:    "TASK",
					RecordID: rt.uid,
					Field:    field,
					Message:  fmt.Sprintf("invalid MSPDI date %q in %s on task UID %s", raw, field, rt.uid),
				})
			}
			return norm, t
		}
		esRaw := firstNonEmptyStr(rt.earlyStart, rt.start)
		eeRaw := firstNonEmptyStr(rt.earlyFinish, rt.finish)
		es, est := parseDateWarn("early_start_date", esRaw)
		ee, eet := parseDateWarn("early_end_date", eeRaw)
		ls, lst := parseDateWarn("late_start_date", rt.lateStart)
		le, let := parseDateWarn("late_end_date", rt.lateFinish)
		as, ast := parseDateWarn("act_start_date", rt.actStart)
		ae, aet := parseDateWarn("act_end_date", rt.actFinish)
		rs, rst := parseDateWarn("restart_date", rt.resume)
		ts, tst := parseDateWarn("target_start_date", rt.baseStart)
		te, tet := parseDateWarn("target_end_date", rt.baseFinish)
		cd, _ := parseDateWarn("cstr_date", rt.cstrDate)

		calID := rt.calUID
		if calID == "" || calID == "0" || strings.HasPrefix(calID, "-") {
			calID = defaultCalID
		}
		code := rt.id
		if code == "" {
			code = "MSP-" + rt.uid
		}

		wbsID, wErr := ensureWBS(rt.wbs, "")
		if wErr != nil {
			return nil, wErr
		}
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
			RestartDate:       rs,
			TargetStart:       ts,
			TargetEnd:         te,
			DrivingPathFlag:   hasTF && tfMin <= 0,
			EarlyStartTime:    est,
			EarlyEndTime:      eet,
			LateStartTime:     lst,
			LateEndTime:       let,
			ActualStartTime:   ast,
			ActualEndTime:     aet,
			RestartTime:       rst,
			TargetStartTime:   tst,
			TargetEndTime:     tet,
		})

		for _, rp := range validPreds {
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
						lagMin = roundDiv10(tenths)
					} else {
						doc.appendDiagnostic(Diagnostic{
							Severity: SeverityWarning,
							Code:     "WARN_INVALID_NUMBER",
							Table:    "TASKPRED",
							RecordID: strconv.Itoa(predSeq),
							Field:    "lag_hr_cnt",
							Message:  fmt.Sprintf("invalid MSPDI LinkLag %q on %s->%s", rp.lagRaw, rp.predUID, rt.uid),
						})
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
		if rr.uid == "0" || strings.HasPrefix(rr.uid, "-") {
			continue
		}
		rt := "RT_Labor"
		switch rr.rtype {
		case "0":
			rt = "RT_Mat"
		case "2":
			rt = "RT_Equip"
		}
		cal := rr.cal
		if cal == "0" || strings.HasPrefix(cal, "-") {
			cal = ""
		}
		doc.Resources = append(doc.Resources, Resource{
			RsrcID:    rr.uid,
			ClndrID:   cal,
			Name:      rr.name,
			ShortName: rr.short,
			Type:      rt,
			Email:     rr.email,
		})
	}

	for _, ra := range rawAsgn {
		if ra.taskUID == "0" || !validTaskUIDs[ra.taskUID] || ra.rsrcUID == "0" || ra.rsrcUID == "" || strings.HasPrefix(ra.rsrcUID, "-") {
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

func mulSatInt64(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt64/b {
		return math.MaxInt64
	}
	return a * b
}

func addSatInt64(a, b int64) int64 {
	if b <= 0 {
		return a
	}
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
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
	var totalMinE4 int64
	inTime := false
	var num strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == 'T' {
			inTime = true
			num.Reset()
			continue
		}
		if (c >= '0' && c <= '9') || c == '.' || c == ',' {
			num.WriteByte(c)
			continue
		}
		tok := num.String()
		num.Reset()
		if tok == "" {
			continue
		}
		vE4, err := ParseScaledInt64(tok, 4)
		if err != nil {
			if errors.Is(err, ErrDecimalOverflow) {
				totalMinE4 = math.MaxInt64
			}
			continue
		}
		if vE4 < 0 {
			continue
		}
		switch c {
		case 'Y':
			if !inTime {
				totalMinE4 = addSatInt64(totalMinE4, mulSatInt64(vE4, 365*24*60))
			}
		case 'W':
			if !inTime {
				totalMinE4 = addSatInt64(totalMinE4, mulSatInt64(vE4, 7*24*60))
			}
		case 'D':
			if !inTime {
				totalMinE4 = addSatInt64(totalMinE4, mulSatInt64(vE4, 24*60))
			}
		case 'H':
			totalMinE4 = addSatInt64(totalMinE4, mulSatInt64(vE4, 60))
		case 'M':
			if inTime {
				totalMinE4 = addSatInt64(totalMinE4, vE4)
			}
		case 'S':
			if inTime {
				totalMinE4 = addSatInt64(totalMinE4, vE4/60)
			}
		}
	}
	var total int64
	if totalMinE4 > math.MaxInt64-5000 {
		total = totalMinE4 / 10000
	} else {
		total = (totalMinE4 + 5000) / 10000
	}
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

func roundDiv10(tenths int64) int64 {
	if tenths >= 0 {
		return (tenths + 5) / 10
	}
	return (tenths - 5) / 10
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
