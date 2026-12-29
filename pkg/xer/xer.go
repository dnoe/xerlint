package xer

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Parse auto-detects Primavera P6 .xer or MS Project MSPDI .xml and parses + validates it.
func Parse(raw []byte, opts ParseOptions) (*Document, error) {
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxScheduleBytes
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("%w: %d bytes exceeds limit %d", ErrTooLarge, len(raw), maxBytes)
	}
	if HasUTF16BOM(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, ErrUnknownDialect
	}
	trimmed, hadBOM := StripBOM(raw)
	wsTrimmed := bytes.TrimLeft(trimmed, " \t\r\n")
	if len(wsTrimmed) == 0 {
		return nil, ErrUnknownDialect
	}
	if wsTrimmed[0] == '<' {
		doc, err := ParseMSPDIDocument(raw, opts)
		if err != nil {
			return nil, err
		}
		ValidateDocument(doc)
		return doc, nil
	}
	if bytes.HasPrefix(wsTrimmed, []byte("ERMHDR")) {
		doc, err := parseXERDocument(trimmed, hadBOM, len(raw), opts)
		if err != nil {
			return nil, err
		}
		ValidateDocument(doc)
		return doc, nil
	}
	return nil, ErrUnknownDialect
}

func isIngestedTable(name string) bool {
	switch name {
	case "CURRTYPE", "PROJECT", "PROJWBS", "WBSMEMO", "CALENDAR",
		"TASK", "TASKMEMO", "TASKPRED", "RSRC", "TASKRSRC",
		"ACTVTYPE", "ACTVCODE", "TASKACTV", "UDFTYPE", "UDFVALUE":
		return true
	default:
		return false
	}
}

func appendTabSplit(dst [][]byte, b []byte) [][]byte {
	for {
		idx := bytes.IndexByte(b, '\t')
		if idx < 0 {
			return append(dst, b)
		}
		dst = append(dst, b[:idx])
		b = b[idx+1:]
	}
}

func parseXERDocument(trimmed []byte, hadBOM bool, rawLen int, opts ParseOptions) (*Document, error) {
	cleaned, encDiags, hadMojibake, encRepairs := ScanAndRepairEncoding(trimmed, opts.RepairMojibake)

	doc := &Document{
		Dialect:     DialectXER,
		RawBytes:    rawLen,
		HadBOM:      hadBOM,
		HadMojibake: hadMojibake,
		Repairs:     encRepairs,
		Diagnostics: append([]Diagnostic{}, encDiags...),
	}

	maxRows := opts.MaxRows
	if maxRows <= 0 {
		maxRows = MaxRows
	}

	if len(cleaned) == 0 {
		return nil, ErrUnknownDialect
	}

	var (
		tableCount        int
		curTableName      string
		curFields         []string
		curIngest         bool
		colIdx            = map[string]int{}
		totalRows         int
		sawEOF            bool
		pendingRow        [][]byte
		pendingTail       []byte
		pendingTailActive bool
		pendingColCount   int
		pendingActive     bool
		pendingLine       int
		rowStrings        []string
	)

	appendLastCell := func(extra []byte, withNewline bool) {
		if len(pendingRow) == 0 {
			return
		}
		if !pendingTailActive {
			pendingTail = append(pendingTail[:0], pendingRow[len(pendingRow)-1]...)
			pendingTailActive = true
		}
		if withNewline {
			pendingTail = append(pendingTail, '\n')
		}
		if len(extra) > 0 {
			pendingTail = append(pendingTail, extra...)
		}
	}

	commitTail := func() {
		if pendingTailActive && len(pendingRow) > 0 {
			pendingRow[len(pendingRow)-1] = bytes.Clone(pendingTail)
		}
		pendingTailActive = false
	}

	flushPendingRow := func() {
		if !pendingActive || curTableName == "" {
			pendingActive = false
			pendingTailActive = false
			pendingColCount = 0
			return
		}
		commitTail()
		lineNo := pendingLine
		colCount := pendingColCount
		pendingActive = false
		pendingColCount = 0

		if colCount != len(curFields) {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_XER_COLUMN_MISMATCH",
				Line:     lineNo,
				Table:    curTableName,
				Message:  fmt.Sprintf("table %s expected %d columns, got %d", curTableName, len(curFields), colCount),
			})
		}
		if curIngest {
			n := len(pendingRow)
			if cap(rowStrings) < n {
				rowStrings = make([]string, n)
			} else {
				rowStrings = rowStrings[:n]
			}
			for j := 0; j < n; j++ {
				if len(pendingRow[j]) == 0 {
					rowStrings[j] = ""
				} else {
					rowStrings[j] = DecodeP6Cell(string(pendingRow[j]))
				}
			}
			doc.ingestRow(curTableName, lineNo, colIdx, rowStrings)
			clear(pendingRow)
			clear(rowStrings)
			pendingRow = pendingRow[:0]
		}
	}

	rem := cleaned
	lineIdx := 0
	seenHeader := false
	for {
		var rawBytes []byte
		more := false
		if nl := bytes.IndexByte(rem, '\n'); nl >= 0 {
			rawBytes = rem[:nl]
			rem = rem[nl+1:]
			more = true
		} else {
			rawBytes = rem
			rem = nil
		}
		lineNo := lineIdx + 1
		lineIdx++
		rawLine := bytes.TrimSuffix(rawBytes, []byte{'\r'})

		if !seenHeader {
			if len(bytes.TrimSpace(rawLine)) == 0 {
				if !more {
					return nil, ErrUnknownDialect
				}
				continue
			}
			if !bytes.HasPrefix(rawLine, []byte("ERMHDR\t")) && !bytes.Equal(rawLine, []byte("ERMHDR")) {
				return nil, ErrUnknownDialect
			}
			seenHeader = true
			hdrParts := strings.Split(string(rawLine), "\t")
			doc.Header.RawFields = hdrParts
			if len(hdrParts) > 1 {
				doc.Header.Version = strings.TrimSpace(hdrParts[1])
			}
			if len(hdrParts) > 2 {
				doc.Header.ExportDate = strings.TrimSpace(hdrParts[2])
			}
			if len(hdrParts) > 3 {
				doc.Header.ExportFlag = strings.TrimSpace(hdrParts[3])
			}
			if len(hdrParts) > 4 {
				doc.Header.UserID = strings.TrimSpace(hdrParts[4])
			}
			if len(hdrParts) >= 9 {
				doc.Header.ExportUser = strings.TrimSpace(hdrParts[5])
				doc.Header.DBName = strings.TrimSpace(hdrParts[6])
				doc.Header.Currency = strings.TrimSpace(hdrParts[8])
			} else {
				if len(hdrParts) > 5 {
					doc.Header.DBName = strings.TrimSpace(hdrParts[5])
				}
				if len(hdrParts) > 6 {
					doc.Header.ExportUser = strings.TrimSpace(hdrParts[6])
				}
				if len(hdrParts) > 7 {
					doc.Header.Currency = strings.TrimSpace(hdrParts[7])
				}
			}
			if !more {
				break
			}
			continue
		}

		if len(rawLine) == 0 {
			if pendingActive && curTableName != "" && pendingColCount > 0 && pendingColCount <= len(curFields) {
				if curIngest && len(pendingRow) > 0 {
					appendLastCell(nil, true)
				}
				if curTableName == "POBS" {
					doc.POBS.ByteSize++
				}
			}
			if !more {
				break
			}
			continue
		}

		if sawEOF {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityWarning,
				Code:     "WARN_TRAILING_DATA_AFTER_EOF",
				Line:     lineNo,
				Message:  "unexpected data after %E end-of-file marker",
			})
			if !more {
				break
			}
			continue
		}

		switch {
		case isEOFMarker(rawLine):
			flushPendingRow()
			sawEOF = true
			curTableName = ""
			curFields = nil
			curIngest = false

		case bytes.HasPrefix(rawLine, []byte("%T\t")):
			flushPendingRow()
			tableName := strings.TrimSpace(string(rawLine[3:]))
			if tableName == "" {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_XER_EMPTY_TABLE_NAME",
					Line:     lineNo,
					Message:  "%T directive missing table name",
				})
				curTableName = ""
				curFields = nil
				curIngest = false
				if !more {
					goto doneLoop
				}
				continue
			}
			if tableCount >= MaxTables {
				return nil, fmt.Errorf("%w: table count exceeds %d", ErrTooLarge, MaxTables)
			}
			tableCount++
			curTableName = tableName
			curFields = nil
			curIngest = isIngestedTable(tableName)
			colIdx = map[string]int{}
			if tableName == "POBS" {
				doc.POBS.Present = true
				doc.POBS.ByteSize += len(rawLine) + 1
			}

		case bytes.HasPrefix(rawLine, []byte("%F\t")):
			flushPendingRow()
			if curTableName == "" {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_XER_FIELDS_WITHOUT_TABLE",
					Line:     lineNo,
					Message:  "%F field header found before %T table declaration",
				})
				if !more {
					goto doneLoop
				}
				continue
			}
			fields := strings.Split(string(rawLine[3:]), "\t")
			if len(fields) > MaxCols {
				return nil, fmt.Errorf("%w: table %s column count %d exceeds %d", ErrTooLarge, curTableName, len(fields), MaxCols)
			}
			curFields = fields
			if curTableName == "POBS" {
				doc.POBS.ByteSize += len(rawLine) + 1
			}
			if curIngest {
				colIdx = make(map[string]int, len(fields))
				for idx, f := range fields {
					colIdx[strings.TrimSpace(f)] = idx
				}
			}

		case bytes.HasPrefix(rawLine, []byte("%R\t")):
			flushPendingRow()
			if curTableName == "" || len(curFields) == 0 {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_XER_ROW_BEFORE_FIELDS",
					Line:     lineNo,
					Message:  "%R data row found before %T/%F header",
				})
				if !more {
					goto doneLoop
				}
				continue
			}
			if curTableName == "POBS" {
				doc.POBS.RowCount++
				doc.POBS.ByteSize += len(rawLine) + 1
				if opts.StripPOBS {
					if !more {
						goto doneLoop
					}
					continue
				}
			}
			totalRows++
			if totalRows > maxRows {
				return nil, fmt.Errorf("%w: total row count exceeds %d", ErrTooLarge, maxRows)
			}
			rowBody := rawLine[3:]
			if curIngest {
				pendingRow = appendTabSplit(pendingRow[:0], rowBody)
				pendingColCount = len(pendingRow)
			} else {
				pendingColCount = bytes.Count(rowBody, []byte{'\t'}) + 1
			}
			pendingActive = true
			pendingLine = lineNo

		default:
			// Support multiline P6 %R rows containing unescaped newlines inside note/text fields
			// across all tables (mid-row columns and last-column continuations without tabs).
			if pendingActive && curTableName != "" && pendingColCount > 0 && !isUnknownXERDirective(rawLine) {
				if pendingColCount < len(curFields) {
					if curIngest {
						var first, rest []byte
						hasTab := false
						if tabIdx := bytes.IndexByte(rawLine, '\t'); tabIdx >= 0 {
							first = rawLine[:tabIdx]
							rest = rawLine[tabIdx+1:]
							hasTab = true
						} else {
							first = rawLine
						}
						appendLastCell(first, true)
						if hasTab {
							commitTail()
							pendingRow = appendTabSplit(pendingRow, rest)
						}
						pendingColCount = len(pendingRow)
					} else {
						pendingColCount += bytes.Count(rawLine, []byte{'\t'})
					}
					if curTableName == "POBS" {
						doc.POBS.ByteSize += len(rawLine) + 1
					}
					if !more {
						goto doneLoop
					}
					continue
				} else if bytes.IndexByte(rawLine, '\t') < 0 {
					if curIngest && len(pendingRow) > 0 {
						appendLastCell(rawLine, true)
					}
					if curTableName == "POBS" {
						doc.POBS.ByteSize += len(rawLine) + 1
					}
					if !more {
						goto doneLoop
					}
					continue
				}
			}
			flushPendingRow()
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_XER_UNEXPECTED_LINE",
				Line:     lineNo,
				Message:  fmt.Sprintf("unexpected XER record prefix at line %d (expected %%T, %%F, %%R, or %%E)", lineNo),
			})
		}
		if !more {
			break
		}
	}
doneLoop:
	if !seenHeader {
		return nil, ErrUnknownDialect
	}
	flushPendingRow()

	if !sawEOF {
		doc.appendDiagnostic(Diagnostic{
			Severity: SeverityWarning,
			Code:     "WARN_XER_MISSING_EOF",
			Line:     lineIdx,
			Message:  "missing %E end-of-file marker; export may be truncated",
		})
	}

	if doc.POBS.Present && doc.POBS.RowCount > 0 {
		if opts.StripPOBS {
			doc.Repairs = append(doc.Repairs, fmt.Sprintf("stripped %d POBS bloat rows (%d bytes)", doc.POBS.RowCount, doc.POBS.ByteSize))
		} else {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityWarning,
				Code:     "WARN_POBS_BLOAT",
				Table:    "POBS",
				Message:  fmt.Sprintf("XER contains %d P6 POBS bloat rows (%d bytes); pass --repair pobs or run `xerlint clean` to strip", doc.POBS.RowCount, doc.POBS.ByteSize),
			})
		}
	}

	// Parse calendar clndr_data after all rows loaded.
	for i := range doc.Calendars {
		c := &doc.Calendars[i]
		c.WeekMinutes, c.Workdays, c.WeekShifts, c.ExceptionHolidays, c.ExceptionWorkdays, c.ExceptionWorkShifts = parseCalendarDataFull(c.RawData, c.DayHoursE4)
		c.Holidays = SortedHolidays(c.ExceptionHolidays)
		c.MinutesPerDay = HoursE4ToMinutes(c.DayHoursE4)
		if c.MinutesPerDay <= 0 {
			c.MinutesPerDay = inferMinutesPerDay(c.WeekMinutes)
		}
	}

	return doc, nil
}

func isUnknownXERDirective(line []byte) bool {
	if len(line) < 2 || line[0] != '%' || line[1] < 'A' || line[1] > 'Z' {
		return false
	}
	return len(line) == 2 || line[2] == '\t'
}

func inferMinutesPerDay(weekMin [7]int64) int64 {
	var sum, cnt int64
	for _, m := range weekMin {
		if m > 0 {
			sum += m
			cnt++
		}
	}
	if cnt > 0 {
		return sum / cnt
	}
	return 480
}

func colGet(colIdx map[string]int, row []string, name string) string {
	idx, ok := colIdx[name]
	if !ok || idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func (d *Document) addNumDiag(line int, table, recID, field, raw string, err error) {
	d.appendDiagnostic(Diagnostic{
		Severity: SeverityError,
		Code:     "ERR_INVALID_NUMBER",
		Line:     line,
		Table:    table,
		RecordID: recID,
		Field:    field,
		Message:  fmt.Sprintf("invalid %s.%s %q: %v", table, field, raw, err),
	})
}

func isEOFMarker(line []byte) bool {
	trimmed := bytes.TrimRight(line, " \t\r")
	return bytes.Equal(trimmed, []byte("%E")) || bytes.HasPrefix(trimmed, []byte("%E\t"))
}

func (d *Document) parseScaledField(line int, table, recID, field, raw string, scale int) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	v, err := ParseScaledInt64(raw, scale)
	if err != nil {
		d.appendDiagnostic(Diagnostic{
			Severity: SeverityWarning,
			Code:     "WARN_INVALID_NUMBER",
			Line:     line,
			Table:    table,
			RecordID: recID,
			Field:    field,
			Message:  fmt.Sprintf("invalid numeric value %q in %s.%s: %v", raw, table, field, err),
		})
		return 0
	}
	return v
}

func (d *Document) parseHoursField(line int, table, recID, field, raw string) int64 {
	if raw == "" {
		return 0
	}
	v, err := ParseScaledInt64(raw, 4)
	if err != nil {
		d.addNumDiag(line, table, recID, field, raw, err)
		return 0
	}
	return v
}

func (d *Document) parseDateField(line int, table, recID, field, raw string) (string, *time.Time) {
	if raw == "" {
		return "", nil
	}
	t, ok := ParseXERDate(raw)
	if !ok {
		d.appendDiagnostic(Diagnostic{
			Severity: SeverityError,
			Code:     "ERR_INVALID_DATE",
			Line:     line,
			Table:    table,
			RecordID: recID,
			Field:    field,
			Message:  fmt.Sprintf("invalid %s.%s date %q", table, field, raw),
		})
		return raw, nil
	}
	return t.UTC().Format("2006-01-02 15:04"), &t
}

// ParseXERDate parses P6 date strings ("YYYY-MM-DD HH:MM", "YYYY-MM-DD HH:MM:SS", "YYYY-MM-DD", or RFC3339).
func ParseXERDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		time.RFC3339,
		"2006-01-02T15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func (d *Document) ingestRow(table string, line int, colIdx map[string]int, row []string) {
	switch table {
	case "CURRTYPE":
		digits, _ := strconv.Atoi(colGet(colIdx, row, "decimal_digit_cnt"))
		exch := d.parseHoursField(line, table, colGet(colIdx, row, "curr_id"), "base_exch_rate", colGet(colIdx, row, "base_exch_rate"))
		d.Currencies = append(d.Currencies, Currency{
			CurrID:        colGet(colIdx, row, "curr_id"),
			ShortName:     colGet(colIdx, row, "curr_short_name"),
			Symbol:        colGet(colIdx, row, "curr_symbol"),
			DecimalDigits: digits,
			BaseExchE4:    exch,
		})

	case "PROJECT":
		pid := colGet(colIdx, row, "proj_id")
		ps, pst := d.parseDateField(line, table, pid, "plan_start_date", colGet(colIdx, row, "plan_start_date"))
		pe, pet := d.parseDateField(line, table, pid, "plan_end_date", colGet(colIdx, row, "plan_end_date"))
		lr, lrt := d.parseDateField(line, table, pid, "last_recalc_date", colGet(colIdx, row, "last_recalc_date"))
		se, set := d.parseDateField(line, table, pid, "scd_end_date", colGet(colIdx, row, "scd_end_date"))
		d.Projects = append(d.Projects, Project{
			ProjID:         pid,
			ShortName:      colGet(colIdx, row, "proj_short_name"),
			PlanStartDate:  ps,
			PlanEndDate:    pe,
			LastRecalcDate: lr,
			ScdEndDate:     se,
			ExportFlag:     colGet(colIdx, row, "export_flag"),
			SumBaseProjID:  colGet(colIdx, row, "sum_base_proj_id"),
			OrigProjID:     colGet(colIdx, row, "orig_proj_id"),
			PlanStartTime:  pst,
			PlanEndTime:    pet,
			LastRecalcTime: lrt,
			ScdEndTime:     set,
		})

	case "PROJWBS":
		seq, _ := strconv.ParseInt(colGet(colIdx, row, "seq_num"), 10, 64)
		d.WBS = append(d.WBS, WBS{
			WBSID:       colGet(colIdx, row, "wbs_id"),
			ProjID:      colGet(colIdx, row, "proj_id"),
			ParentWBSID: colGet(colIdx, row, "parent_wbs_id"),
			ShortName:   colGet(colIdx, row, "wbs_short_name"),
			Name:        colGet(colIdx, row, "wbs_name"),
			SeqNum:      seq,
			ProjNode:    strings.EqualFold(colGet(colIdx, row, "proj_node_flag"), "Y"),
			StatusCode:  colGet(colIdx, row, "status_code"),
		})

	case "CALENDAR":
		cid := colGet(colIdx, row, "clndr_id")
		dayHr := d.parseHoursField(line, table, cid, "day_hr_cnt", colGet(colIdx, row, "day_hr_cnt"))
		d.Calendars = append(d.Calendars, Calendar{
			ClndrID:    cid,
			ProjID:     colGet(colIdx, row, "proj_id"),
			Name:       colGet(colIdx, row, "clndr_name"),
			Type:       colGet(colIdx, row, "clndr_type"),
			IsDefault:  strings.EqualFold(colGet(colIdx, row, "default_flag"), "Y"),
			DayHoursE4: dayHr,
			RawData:    colGet(colIdx, row, "clndr_data"),
		})

	case "TASK":
		tid := colGet(colIdx, row, "task_id")
		pct := int64(0)
		if rawPct := colGet(colIdx, row, "phys_complete_pct"); rawPct != "" {
			if p, err := ParseScaledInt64(rawPct, 2); err != nil {
				d.addNumDiag(line, table, tid, "phys_complete_pct", rawPct, err)
			} else {
				pct = p
			}
		}
		targetDrtn := d.parseHoursField(line, table, tid, "target_drtn_hr_cnt", colGet(colIdx, row, "target_drtn_hr_cnt"))
		remainDrtn := d.parseHoursField(line, table, tid, "remain_drtn_hr_cnt", colGet(colIdx, row, "remain_drtn_hr_cnt"))
		rawTF := colGet(colIdx, row, "total_float_hr_cnt")
		tf := d.parseHoursField(line, table, tid, "total_float_hr_cnt", rawTF)
		ff := d.parseHoursField(line, table, tid, "free_float_hr_cnt", colGet(colIdx, row, "free_float_hr_cnt"))
		tw := d.parseHoursField(line, table, tid, "target_work_qty", colGet(colIdx, row, "target_work_qty"))
		aw := d.parseHoursField(line, table, tid, "act_work_qty", colGet(colIdx, row, "act_work_qty"))
		rw := d.parseHoursField(line, table, tid, "remain_work_qty", colGet(colIdx, row, "remain_work_qty"))

		es, est := d.parseDateField(line, table, tid, "early_start_date", colGet(colIdx, row, "early_start_date"))
		ee, eet := d.parseDateField(line, table, tid, "early_end_date", colGet(colIdx, row, "early_end_date"))
		ls, lst := d.parseDateField(line, table, tid, "late_start_date", colGet(colIdx, row, "late_start_date"))
		le, let := d.parseDateField(line, table, tid, "late_end_date", colGet(colIdx, row, "late_end_date"))
		as, ast := d.parseDateField(line, table, tid, "act_start_date", colGet(colIdx, row, "act_start_date"))
		ae, aet := d.parseDateField(line, table, tid, "act_end_date", colGet(colIdx, row, "act_end_date"))
		rs, rst := d.parseDateField(line, table, tid, "restart_date", colGet(colIdx, row, "restart_date"))
		ts, tst := d.parseDateField(line, table, tid, "target_start_date", colGet(colIdx, row, "target_start_date"))
		te, tet := d.parseDateField(line, table, tid, "target_end_date", colGet(colIdx, row, "target_end_date"))
		cd, _ := d.parseDateField(line, table, tid, "cstr_date", colGet(colIdx, row, "cstr_date"))
		cd2, _ := d.parseDateField(line, table, tid, "cstr_date2", colGet(colIdx, row, "cstr_date2"))

		fp, _ := strconv.ParseInt(colGet(colIdx, row, "float_path"), 10, 64)
		fpo, _ := strconv.ParseInt(colGet(colIdx, row, "float_path_order"), 10, 64)

		d.Tasks = append(d.Tasks, Task{
			TaskID:            tid,
			ProjID:            colGet(colIdx, row, "proj_id"),
			WBSID:             colGet(colIdx, row, "wbs_id"),
			ClndrID:           colGet(colIdx, row, "clndr_id"),
			TaskCode:          colGet(colIdx, row, "task_code"),
			TaskName:          colGet(colIdx, row, "task_name"),
			TaskType:          colGet(colIdx, row, "task_type"),
			DurationType:      colGet(colIdx, row, "duration_type"),
			StatusCode:        colGet(colIdx, row, "status_code"),
			PhysCompleteBps:   pct,
			TargetDrtnHoursE4: targetDrtn,
			RemainDrtnHoursE4: remainDrtn,
			TargetDrtnMin:     HoursE4ToMinutes(targetDrtn),
			RemainDrtnMin:     HoursE4ToMinutes(remainDrtn),
			TotalFloatHoursE4: tf,
			FreeFloatHoursE4:  ff,
			TotalFloatMin:     HoursE4ToMinutes(tf),
			FreeFloatMin:      HoursE4ToMinutes(ff),
			HasTotalFloat:     rawTF != "",
			TargetWorkHoursE4: tw,
			ActWorkHoursE4:    aw,
			RemainWorkHoursE4: rw,
			PrimaryRsrcID:     colGet(colIdx, row, "rsrc_id"),
			ConstraintType:    colGet(colIdx, row, "cstr_type"),
			ConstraintDate:    cd,
			ConstraintType2:   colGet(colIdx, row, "cstr_type2"),
			ConstraintDate2:   cd2,
			EarlyStart:        es,
			EarlyEnd:          ee,
			LateStart:         ls,
			LateEnd:           le,
			ActualStart:       as,
			ActualEnd:         ae,
			RestartDate:       rs,
			TargetStart:       ts,
			TargetEnd:         te,
			DrivingPathFlag:   strings.EqualFold(colGet(colIdx, row, "driving_path_flag"), "Y"),
			FloatPath:         fp,
			FloatPathOrder:    fpo,
			GUID:              colGet(colIdx, row, "guid"),
			Line:              line,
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

	case "TASKMEMO":
		d.TaskMemos = append(d.TaskMemos, TaskMemo{
			MemoID:     colGet(colIdx, row, "memo_id"),
			TaskID:     colGet(colIdx, row, "task_id"),
			MemoTypeID: colGet(colIdx, row, "memo_type_id"),
			ProjID:     colGet(colIdx, row, "proj_id"),
			Text:       colGet(colIdx, row, "task_memo"),
		})

	case "WBSMEMO":
		d.WBSMemos = append(d.WBSMemos, WBSMemo{
			MemoID:     colGet(colIdx, row, "wbs_memo_id"),
			WBSID:      colGet(colIdx, row, "wbs_id"),
			MemoTypeID: colGet(colIdx, row, "memo_type_id"),
			ProjID:     colGet(colIdx, row, "proj_id"),
			Text:       colGet(colIdx, row, "wbs_memo"),
		})

	case "TASKPRED":
		tpid := colGet(colIdx, row, "task_pred_id")
		lag := d.parseHoursField(line, table, tpid, "lag_hr_cnt", colGet(colIdx, row, "lag_hr_cnt"))
		pt := colGet(colIdx, row, "pred_type")
		if pt == "" {
			pt = "PR_FS"
		}
		d.Predecessors = append(d.Predecessors, Predecessor{
			TaskPredID: tpid,
			TaskID:     colGet(colIdx, row, "task_id"),
			PredTaskID: colGet(colIdx, row, "pred_task_id"),
			ProjID:     colGet(colIdx, row, "proj_id"),
			PredProjID: colGet(colIdx, row, "pred_proj_id"),
			PredType:   pt,
			LagHoursE4: lag,
			LagMin:     HoursE4ToMinutes(lag),
			Line:       line,
		})

	case "RSRC":
		rid := colGet(colIdx, row, "rsrc_id")
		dq := d.parseHoursField(line, table, rid, "def_qty_per_hr", colGet(colIdx, row, "def_qty_per_hr"))
		d.Resources = append(d.Resources, Resource{
			RsrcID:        rid,
			ParentRsrcID:  colGet(colIdx, row, "parent_rsrc_id"),
			ClndrID:       colGet(colIdx, row, "clndr_id"),
			Name:          colGet(colIdx, row, "rsrc_name"),
			ShortName:     colGet(colIdx, row, "rsrc_short_name"),
			Type:          colGet(colIdx, row, "rsrc_type"),
			Email:         colGet(colIdx, row, "email_addr"),
			EmployeeCode:  colGet(colIdx, row, "employee_code"),
			Phone:         colGet(colIdx, row, "phone_num"),
			Notes:         colGet(colIdx, row, "rsrc_notes"),
			DefQtyPerHrE4: dq,
		})

	case "TASKRSRC":
		trid := colGet(colIdx, row, "taskrsrc_id")
		tq := d.parseHoursField(line, table, trid, "target_qty", colGet(colIdx, row, "target_qty"))
		rq := d.parseHoursField(line, table, trid, "remain_qty", colGet(colIdx, row, "remain_qty"))
		aq := d.parseHoursField(line, table, trid, "act_reg_qty", colGet(colIdx, row, "act_reg_qty"))
		tc := d.parseScaledField(line, table, trid, "target_cost", colGet(colIdx, row, "target_cost"), 2)
		rc := d.parseScaledField(line, table, trid, "remain_cost", colGet(colIdx, row, "remain_cost"), 2)
		ac := d.parseScaledField(line, table, trid, "act_reg_cost", colGet(colIdx, row, "act_reg_cost"), 2)
		cpq := d.parseScaledField(line, table, trid, "cost_per_qty", colGet(colIdx, row, "cost_per_qty"), 4)
		d.TaskResources = append(d.TaskResources, TaskResource{
			TaskRsrcID:      trid,
			TaskID:          colGet(colIdx, row, "task_id"),
			ProjID:          colGet(colIdx, row, "proj_id"),
			RsrcID:          colGet(colIdx, row, "rsrc_id"),
			TargetQtyE4:     tq,
			RemainQtyE4:     rq,
			ActRegQtyE4:     aq,
			TargetCostMinor: tc,
			RemainCostMinor: rc,
			ActRegCostMinor: ac,
			CostPerQtyE4:    cpq,
		})

	case "ACTVTYPE":
		d.ActivityCodeTypes = append(d.ActivityCodeTypes, ActivityCodeType{
			TypeID: colGet(colIdx, row, "actv_code_type_id"),
			Name:   colGet(colIdx, row, "actv_code_type"),
			Scope:  colGet(colIdx, row, "actv_code_type_scope"),
		})

	case "ACTVCODE":
		d.ActivityCodes = append(d.ActivityCodes, ActivityCode{
			CodeID:   colGet(colIdx, row, "actv_code_id"),
			ParentID: colGet(colIdx, row, "parent_actv_code_id"),
			TypeID:   colGet(colIdx, row, "actv_code_type_id"),
			Name:     colGet(colIdx, row, "actv_code_name"),
			Short:    colGet(colIdx, row, "short_name"),
		})

	case "TASKACTV":
		d.TaskActivityCodes = append(d.TaskActivityCodes, TaskActivityCode{
			TaskID: colGet(colIdx, row, "task_id"),
			TypeID: colGet(colIdx, row, "actv_code_type_id"),
			CodeID: colGet(colIdx, row, "actv_code_id"),
			ProjID: colGet(colIdx, row, "proj_id"),
		})

	case "UDFTYPE":
		d.UDFTypes = append(d.UDFTypes, UDFType{
			TypeID:    colGet(colIdx, row, "udf_type_id"),
			TableName: colGet(colIdx, row, "table_name"),
			Name:      colGet(colIdx, row, "udf_type_name"),
			Label:     colGet(colIdx, row, "udf_type_label"),
			DataType:  colGet(colIdx, row, "logical_data_type"),
		})

	case "UDFVALUE":
		d.UDFValues = append(d.UDFValues, UDFValue{
			TypeID: colGet(colIdx, row, "udf_type_id"),
			FKID:   colGet(colIdx, row, "fk_id"),
			ProjID: colGet(colIdx, row, "proj_id"),
			Date:   colGet(colIdx, row, "udf_date"),
			Number: colGet(colIdx, row, "udf_number"),
			Text:   colGet(colIdx, row, "udf_text"),
			CodeID: colGet(colIdx, row, "udf_code_id"),
		})
	}
}

const (
	maxCleanLineBytes         = 16 << 20
	maxCleanLeadingBlankBytes = 64 << 10
)

func readStreamLine(br *bufio.Reader, maxLen int) ([]byte, bool, error) {
	var buf []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(buf)+len(frag) > maxLen {
			return nil, false, fmt.Errorf("%w: XER line exceeds %d byte limit", ErrTooLarge, maxLen)
		}
		if len(buf) == 0 && (err == nil || err == io.EOF) {
			return frag, err == io.EOF, nil
		}
		buf = append(buf, frag...)
		if err == nil {
			return buf, false, nil
		}
		if err == io.EOF {
			return buf, true, nil
		}
		if err != bufio.ErrBufferFull {
			return buf, false, err
		}
	}
}

// CleanXERStream streams a Primavera P6 .xer input from r to w in O(1) memory,
// stripping POBS (and optionally RISKTYPE) bloat tables and repairing CP1252 encoding
// on kept lines while keeping all remaining tables and columns intact.
func CleanXERStream(r io.Reader, w io.Writer, opts CleanOptions) (CleanReport, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	bw := bufio.NewWriterSize(w, 64*1024)

	var (
		rep          CleanReport
		sawHeader    bool
		leadingLines [][]byte
		leadingBytes int
		curTable     string
		skipTable    bool
		lineNum      int
	)

	writeKeptLine := func(line []byte, hasNewline bool) error {
		if opts.RepairMojibake && !utf8.Valid(line) {
			line = decodeCP1252(line)
			rep.MojibakeRepaired = true
		}
		if _, err := bw.Write(line); err != nil {
			return err
		}
		if hasNewline {
			if err := bw.WriteByte('\n'); err != nil {
				return err
			}
			rep.OutputBytes += len(line) + 1
		} else {
			rep.OutputBytes += len(line)
		}
		return nil
	}

	for {
		rawLine, eof, err := readStreamLine(br, maxCleanLineBytes)
		if err != nil {
			return CleanReport{}, err
		}
		if len(rawLine) == 0 && eof {
			break
		}
		lineNum++
		rep.InputBytes += len(rawLine)

		hasNewline := bytes.HasSuffix(rawLine, []byte{'\n'})
		line := bytes.TrimSuffix(rawLine, []byte{'\n'})
		line = bytes.TrimSuffix(line, []byte{'\r'})

		if bytes.IndexByte(line, 0) >= 0 {
			return CleanReport{}, ErrUnknownDialect
		}
		if lineNum == 1 {
			if HasUTF16BOM(line) {
				return CleanReport{}, ErrUnknownDialect
			}
			line, _ = StripBOM(line)
		}

		if !sawHeader {
			if len(bytes.TrimSpace(line)) == 0 {
				if eof {
					return CleanReport{}, ErrUnknownDialect
				}
				leadingBytes += len(line) + 1
				if leadingBytes > maxCleanLeadingBlankBytes {
					return CleanReport{}, ErrUnknownDialect
				}
				cp := make([]byte, len(line))
				copy(cp, line)
				leadingLines = append(leadingLines, cp)
				continue
			}
			ws := bytes.TrimLeft(line, " \t")
			if !bytes.HasPrefix(ws, []byte("ERMHDR\t")) && !bytes.Equal(ws, []byte("ERMHDR")) {
				return CleanReport{}, ErrUnknownDialect
			}
			sawHeader = true
			for _, ll := range leadingLines {
				if wErr := writeKeptLine(ll, true); wErr != nil {
					return CleanReport{}, wErr
				}
			}
			leadingLines = nil
		}

		if len(line) >= 3 && line[0] == '%' && (line[1] == 'T' || line[1] == 't') && line[2] == '\t' {
			curTable = strings.ToUpper(strings.TrimSpace(string(line[3:])))
			skipTable = (opts.StripPOBS && curTable == "POBS") || (opts.StripRiskType && curTable == "RISKTYPE")
		} else if isEOFMarker(line) {
			curTable = ""
			skipTable = false
		}

		if skipTable {
			nl := 0
			if hasNewline {
				nl = 1
			}
			isRow := len(line) >= 3 && line[0] == '%' && (line[1] == 'R' || line[1] == 'r') && line[2] == '\t'
			switch curTable {
			case "POBS":
				if isRow {
					rep.POBSRowsRemoved++
				}
				rep.POBSBytesRemoved += len(line) + nl
			case "RISKTYPE":
				if isRow {
					rep.RiskTypeRowsRemoved++
				}
				rep.RiskTypeBytesRemoved += len(line) + nl
			}
		} else {
			if wErr := writeKeptLine(line, hasNewline); wErr != nil {
				return CleanReport{}, wErr
			}
		}

		if eof {
			break
		}
	}

	if !sawHeader {
		return CleanReport{}, ErrUnknownDialect
	}
	if err := bw.Flush(); err != nil {
		return CleanReport{}, err
	}
	return rep, nil
}

// CleanXER strips POBS (and optionally RISKTYPE) bloat tables and repairs CP1252 encoding
// while keeping all remaining tables and columns intact.
func CleanXER(raw []byte, opts CleanOptions) ([]byte, CleanReport, error) {
	if len(raw) > MaxScheduleBytes {
		return nil, CleanReport{}, fmt.Errorf("%w: %d bytes", ErrTooLarge, len(raw))
	}
	var out bytes.Buffer
	out.Grow(len(raw))
	rep, err := CleanXERStream(bytes.NewReader(raw), &out, opts)
	if err != nil {
		return nil, CleanReport{}, err
	}
	return out.Bytes(), rep, nil
}
