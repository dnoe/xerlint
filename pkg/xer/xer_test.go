package xer

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

const sampleValidXER = "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
	"%T\tPROJECT\n" +
	"%F\tproj_id\tproj_short_name\tplan_start_date\tplan_end_date\tlast_recalc_date\n" +
	"%R\t100\tTOWER-1\t2026-10-01 08:00\t2026-12-30 17:00\t2026-11-01 08:00\n" +
	"%T\tPROJWBS\n" +
	"%F\twbs_id\tproj_id\tparent_wbs_id\twbs_short_name\twbs_name\tproj_node_flag\n" +
	"%R\t10\t100\t\tTOWER-1\tCommercial Tower\tY\n" +
	"%T\tCALENDAR\n" +
	"%F\tclndr_id\tdefault_flag\tclndr_name\tproj_id\tday_hr_cnt\tclndr_data\n" +
	"%R\t1\tY\tStandard 5-Day\t100\t8.0\t(0||CalendarData()(0||DaysOfWeek()(0||1())(0||2()(0||0(s|08:00)(f|12:00))(0||1(s|13:00)(f|17:00)))(0||3()(0||0(s|08:00)(f|12:00))(0||1(s|13:00)(f|17:00)))(0||4()(0||0(s|08:00)(f|12:00))(0||1(s|13:00)(f|17:00)))(0||5()(0||0(s|08:00)(f|12:00))(0||1(s|13:00)(f|17:00)))(0||6()(0||0(s|08:00)(f|12:00))(0||1(s|13:00)(f|17:00)))(0||7()))(0||Exceptions()(0||0(d|46350)())))\n" +
	"%T\tTASK\n" +
	"%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\tphys_complete_pct\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tearly_start_date\tearly_end_date\tact_start_date\tact_end_date\ttarget_start_date\ttarget_end_date\tcstr_type\tdriving_path_flag\n" +
	"%R\t1\t100\t10\t1\tA1000\tNotice to Proceed\tTT_Mile\tTK_Complete\t100\t0\t0\t0\t\t\t2026-10-01 08:00\t2026-10-01 08:00\t2026-10-01 08:00\t2026-10-01 08:00\t\tN\n" +
	"%R\t2\t100\t10\t1\tA1010\tSite Excavation\tTT_Task\tTK_Active\t50\t80.0\t40.0\t0\t2026-11-01 08:00\t2026-11-06 17:00\t2026-10-02 08:00\t\t2026-10-02 08:00\t2026-10-16 17:00\t\tY\n" +
	"%R\t3\t100\t10\t1\tA1020\tFoundation Pour\tTT_Task\tTK_NotStart\t0\t40.0\t40.0\t0\t2026-11-09 08:00\t2026-11-13 17:00\t\t\t2026-10-19 08:00\t2026-10-23 17:00\t\tY\n" +
	"%T\tTASKPRED\n" +
	"%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_proj_id\tpred_type\tlag_hr_cnt\n" +
	"%R\t1\t2\t1\t100\t100\tPR_FS\t0\n" +
	"%R\t2\t3\t2\t100\t100\tPR_FS\t0\n" +
	"%E\n"

func TestParseValidXERAndCalendar(t *testing.T) {
	doc, err := Parse([]byte(sampleValidXER), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if doc.HasErrors() {
		t.Fatalf("unexpected diagnostics: %+v", doc.Diagnostics)
	}
	if doc.Dialect != DialectXER || len(doc.Tasks) != 3 || len(doc.Predecessors) != 2 {
		t.Fatalf("unexpected counts: tasks=%d preds=%d", len(doc.Tasks), len(doc.Predecessors))
	}
	cal := doc.Calendars[0]
	if cal.MinutesPerDay != 480 {
		t.Fatalf("MinutesPerDay = %d, want 480", cal.MinutesPerDay)
	}
	if cal.Workdays[0] || !cal.Workdays[1] || !cal.Workdays[5] || cal.Workdays[6] {
		t.Fatalf("unexpected workweek mask: %+v", cal.Workdays)
	}
	if len(cal.Holidays) != 1 {
		t.Fatalf("expected 1 holiday exception, got %v", cal.Holidays)
	}
}

func TestCleanXERStripsPOBSAndRepairsCP1252(t *testing.T) {
	dirty := strings.Replace(sampleValidXER, "%E\n", "%T\tPOBS\n%F\tpobs_id\tpobs_name\n%R\t1\tbloat\n%R\t2\tbloat2\n%E\n", 1)
	dirty = strings.Replace(dirty, "Site Excavation", "Site \x93Excavation\x94", 1)

	doc, err := Parse([]byte(dirty), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if !doc.POBS.Present || doc.POBS.RowCount != 2 || !doc.HadMojibake {
		t.Fatalf("expected POBS and mojibake flags, got pobs=%+v mojibake=%v", doc.POBS, doc.HadMojibake)
	}

	cleaned, rep, err := CleanXER([]byte(dirty), CleanOptions{StripPOBS: true, RepairMojibake: true})
	if err != nil {
		t.Fatalf("CleanXER error: %v", err)
	}
	if rep.POBSRowsRemoved != 2 || !rep.MojibakeRepaired || strings.Contains(string(cleaned), "%T\tPOBS") {
		t.Fatalf("unexpected clean report: %+v", rep)
	}
	doc2, err := Parse(cleaned, ParseOptions{})
	if err != nil {
		t.Fatalf("re-parse cleaned error: %v", err)
	}
	if doc2.POBS.Present || doc2.HadMojibake {
		t.Fatalf("cleaned file still flagged POBS=%v mojibake=%v", doc2.POBS.Present, doc2.HadMojibake)
	}
}

func TestCycleAndOrphanValidation(t *testing.T) {
	cycled := strings.Replace(sampleValidXER, "%R\t2\t3\t2\t100\t100\tPR_FS\t0\n",
		"%R\t2\t3\t2\t100\t100\tPR_FS\t0\n%R\t3\t2\t3\t100\t100\tPR_FS\t0\n", 1)
	doc, err := Parse([]byte(cycled), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	foundCycle := false
	for _, d := range doc.Diagnostics {
		if d.Code == "ERR_LOGIC_CYCLE" {
			foundCycle = true
		}
	}
	if !foundCycle {
		t.Fatalf("expected ERR_LOGIC_CYCLE, got %+v", doc.Diagnostics)
	}
}

func TestXMLDTDRejectedAtByteZero(t *testing.T) {
	dtd := `<?xml version="1.0"?><!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><Project></Project>`
	_, err := Parse([]byte(dtd), ParseOptions{})
	if !errors.Is(err, ErrXMLDTDProhibited) {
		t.Fatalf("expected ErrXMLDTDProhibited, got %v", err)
	}
	for _, decl := range []string{
		`<?xml version="1.0"?><!ELEMENT foo ANY><Project/>`,
		`<?xml version="1.0"?><!ATTLIST foo bar CDATA #IMPLIED><Project/>`,
		`<?xml version="1.0"?><!NOTATION gif SYSTEM "image/gif"><Project/>`,
	} {
		if _, err := Parse([]byte(decl), ParseOptions{}); !errors.Is(err, ErrXMLDTDProhibited) {
			t.Fatalf("expected ErrXMLDTDProhibited for %q, got %v", decl, err)
		}
	}
}

func TestParseMSPDIXML(t *testing.T) {
	msp := `<?xml version="1.0" encoding="UTF-8"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <Title>Bridge Rehab</Title>
  <StartDate>2026-10-01T08:00:00</StartDate>
  <StatusDate>2026-10-15T08:00:00</StatusDate>
  <MinutesPerDay>480</MinutesPerDay>
  <Tasks>
    <Task><UID>0</UID><ID>0</ID><Name>Bridge Rehab</Name><Summary>1</Summary></Task>
    <Task><UID>1</UID><ID>10</ID><Name>Mobilize</Name><Duration>PT16H0M0S</Duration><RemainingDuration>PT0H0M0S</RemainingDuration><PercentComplete>100</PercentComplete><ActualStart>2026-10-01T08:00:00</ActualStart><ActualFinish>2026-10-02T17:00:00</ActualFinish></Task>
    <Task><UID>2</UID><ID>20</ID><Name>Deck Pour</Name><Duration>PT40H0M0S</Duration><RemainingDuration>PT40H0M0S</RemainingDuration><EarlyStart>2026-10-16T08:00:00</EarlyStart><EarlyFinish>2026-10-22T17:00:00</EarlyFinish><TotalSlack>0</TotalSlack><PredecessorLink><PredecessorUID>1</PredecessorUID><Type>1</Type><LinkLag>0</LinkLag></PredecessorLink></Task>
  </Tasks>
</Project>`
	doc, err := Parse([]byte(msp), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse MSPDI error: %v", err)
	}
	if doc.HasErrors() || doc.Dialect != DialectMSPDI || len(doc.Tasks) != 2 || len(doc.Predecessors) != 1 {
		t.Fatalf("unexpected MSPDI result: dialect=%s tasks=%d preds=%d diags=%+v", doc.Dialect, len(doc.Tasks), len(doc.Predecessors), doc.Diagnostics)
	}
}

func TestCalendarExceptionsPanicAndNativeP6ShiftSyntax(t *testing.T) {
	// NIT-565: Exceptions at offset 0..3 must not panic.
	for _, raw := range []string{"Exceptions", "ExcExceptions", "Exceptions(0||0(d|46350)())"} {
		_, _, hols, _ := ParseCalendarData(raw, 4800000)
		if raw == "Exceptions(0||0(d|46350)())" && len(hols) != 1 {
			t.Fatalf("expected 1 holiday parsed from short Exceptions string, got %v", hols)
		}
	}

	// NIT-573: Native P6 (s|HH:MM|f|HH:MM) shift syntax.
	native := "(0||CalendarData()(0||DaysOfWeek()(0||1())(0||2()(0||0(s|07:00|f|15:30)()))(0||3()(0||0(s|07:00|f|15:30)()))(0||4()(0||0(s|07:00|f|15:30)()))(0||5()(0||0(s|07:00|f|15:30)()))(0||6()(0||0(s|07:00|f|15:30)()))(0||7()))(0||Exceptions()(0||0(d|46350)(0||0(s|08:00|f|12:00)()))))"
	wm, wd, hols, over := ParseCalendarData(native, 4800000)
	if !wd[1] || wd[0] || wd[6] {
		t.Fatalf("unexpected workdays mask: %+v", wd)
	}
	if wm[1] != 510 {
		t.Fatalf("Monday shift minutes = %d, want 510", wm[1])
	}
	if !over["2026-11-24"] || len(hols) != 0 {
		t.Fatalf("expected working override on 2026-11-24, got over=%v hols=%v", over, hols)
	}
}

func TestPOBSMaxRowsOrderMultilineCommasRestartAndBounds(t *testing.T) {
	// NIT-574 & NIT-575 & NIT-579
	var sb strings.Builder
	sb.WriteString("ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n")
	sb.WriteString("%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tEU-1\t2026-11-10 08:00\n")
	sb.WriteString("%T\tPOBS\n%F\tpobs_id\tpobs_name\n")
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&sb, "%%R\t%d\titem\n", i+1)
	}
	sb.WriteString("%T\tTASK\n%F\ttask_id\tproj_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\tearly_start_date\tearly_end_date\trestart_date\n")
	sb.WriteString("%R\t1\t1\tA1\tActive With Restart\tTT_Task\tTK_Active\t8,5\t4,5\t2026-11-02 08:00\t2026-11-12 17:00\t2026-11-10 08:00\n")
	sb.WriteString("%T\tTASKMEMO\n%F\tmemo_id\ttask_id\tmemo_type_id\tproj_id\ttask_memo\n")
	sb.WriteString("%R\t1\t1\t1\t1\tLine 1 note\nLine 2 continuation\n%E\n")

	doc, err := Parse([]byte(sb.String()), ParseOptions{StripPOBS: true, MaxRows: 5})
	if err != nil {
		t.Fatalf("Parse with StripPOBS over POBS rows failed: %v", err)
	}
	if doc.POBS.RowCount != 10 {
		t.Fatalf("expected 10 POBS rows counted, got %d", doc.POBS.RowCount)
	}
	if doc.Tasks[0].TargetDrtnHoursE4 != 85000 {
		t.Fatalf("comma decimal target_drtn = %d, want 85000", doc.Tasks[0].TargetDrtnHoursE4)
	}
	if len(doc.TaskMemos) != 1 || !strings.Contains(doc.TaskMemos[0].Text, "Line 2 continuation") {
		t.Fatalf("expected joined multiline TASKMEMO, got %+v", doc.TaskMemos)
	}
	for _, d := range doc.Diagnostics {
		if d.Code == "WARN_FORECAST_BEFORE_DATA_DATE" || d.Code == "ERR_XER_UNEXPECTED_LINE" {
			t.Fatalf("unexpected diagnostic %s: %s", d.Code, d.Message)
		}
	}

	// Int64 saturation check
	if got := HoursE4ToMinutes(math.MaxInt64); got <= 0 {
		t.Fatalf("HoursE4ToMinutes overflowed: %d", got)
	}
	if got := MinutesToHoursE4(math.MaxInt64); got != math.MaxInt64 {
		t.Fatalf("MinutesToHoursE4 overflowed: %d", got)
	}
}

func TestMSPDIFidelityAndXMLBounds(t *testing.T) {
	// NIT-569 + NIT-574: ISO-8859-1 prolog, negative duration, Baseline 0 preservation, WBS mapping, Calendar Exceptions, LagFormat 19
	msp := "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n" +
		"<Project xmlns=\"http://schemas.microsoft.com/project\">\n" +
		"  <Title>Canal</Title>\n" +
		"  <Calendars><Calendar><UID>1</UID><Name>Std</Name><IsBaseCalendar>1</IsBaseCalendar>" +
		"<WeekDays><WeekDay><DayType>2</DayType><DayWorking>1</DayWorking></WeekDay></WeekDays>" +
		"<Exceptions><Exception><TimePeriod><FromDate>2026-12-25T00:00:00</FromDate><ToDate>2026-12-26T00:00:00</ToDate></TimePeriod><DayWorking>0</DayWorking></Exception></Exceptions>" +
		"</Calendar></Calendars>\n" +
		"  <Tasks>\n" +
		"    <Task><UID>0</UID><ID>0</ID><Summary>1</Summary></Task>\n" +
		"    <Task><UID>1</UID><ID>10</ID><Name>Excavation Phase</Name><WBS>1.1</WBS><Summary>1</Summary></Task>\n" +
		"    <Task><UID>2</UID><ID>20</ID><Name>Dig</Name><WBS>1.1</WBS><Duration>PT16H</Duration>" +
		"<Baseline><Number>0</Number><Start>2026-10-01T08:00:00</Start><Finish>2026-10-03T17:00:00</Finish></Baseline>" +
		"<Baseline><Number>1</Number><Start>2026-11-01T08:00:00</Start><Finish>2026-11-03T17:00:00</Finish></Baseline>" +
		"<PredecessorLink><PredecessorUID>1</PredecessorUID><Type>1</Type><LinkLag>25</LinkLag><LagFormat>19</LagFormat></PredecessorLink>" +
		"</Task>\n" +
		"  </Tasks>\n" +
		"</Project>"

	doc, err := Parse([]byte(msp), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse ISO-8859-1 MSPDI error: %v", err)
	}
	if parseISO8601DurationMinutes("-PT8H") != -480 {
		t.Fatalf("negative duration = %d, want -480", parseISO8601DurationMinutes("-PT8H"))
	}
	if len(doc.Calendars[0].Holidays) != 2 {
		t.Fatalf("expected 2 exception holidays, got %v", doc.Calendars[0].Holidays)
	}
	if doc.Tasks[1].TargetStart != "2026-10-01 08:00" {
		t.Fatalf("Baseline 0 overwritten: got %q", doc.Tasks[1].TargetStart)
	}
	if doc.Tasks[1].WBSID != "WBS-1.1" || len(doc.WBS) < 2 {
		t.Fatalf("WBS mapping broken: task.WBSID=%s wbs=%+v", doc.Tasks[1].WBSID, doc.WBS)
	}
	if doc.Predecessors[0].LagMin != 0 {
		t.Fatalf("percentage LagFormat should not become minutes, got %d", doc.Predecessors[0].LagMin)
	}

	// Resource/Assignment count against unified MaxRows
	tooManyRes := `<?xml version="1.0"?><Project><Resources>` + strings.Repeat(`<Resource><UID>1</UID><Name>R</Name></Resource>`, 6) + `</Resources></Project>`
	if _, err := Parse([]byte(tooManyRes), ParseOptions{MaxRows: 4}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge for >MaxRows XML resources, got %v", err)
	}

	// Diagnostics cap at MaxDiagnostics
	d := &Document{}
	for i := 0; i < 1500; i++ {
		d.appendDiagnostic(Diagnostic{Severity: SeverityWarning, Code: "W", Message: "m"})
	}
	if len(d.Diagnostics) != MaxDiagnostics || d.Diagnostics[len(d.Diagnostics)-1].Code != "WARN_DIAGNOSTICS_TRUNCATED" {
		t.Fatalf("diagnostics cap failed: len=%d", len(d.Diagnostics))
	}
}

func TestWorkingDaysBetweenO1AccuracyAndPerf(t *testing.T) {
	oracle := func(c *Calendar, start, end time.Time) int64 {
		sU := start.UTC()
		eU := end.UTC()
		sAbsMin := utcEpochDay(sU)*1440 + int64(sU.Hour()*60+sU.Minute())
		eAbsMin := utcEpochDay(eU)*1440 + int64(eU.Hour()*60+eU.Minute())
		if sAbsMin == eAbsMin {
			return 0
		}
		sign := int64(1)
		if eAbsMin < sAbsMin {
			sAbsMin, eAbsMin = eAbsMin, sAbsMin
			sign = -1
		}
		sDay := floorDiv(sAbsMin, 1440)
		lastDay := floorDiv(eAbsMin-1, 1440)
		var totalMin int64
		for d := sDay - 1; d <= lastDay; d++ {
			tDay := time.Unix(d*86400, 0).UTC()
			if !c.IsWorkingDay(tDay) {
				continue
			}
			key := tDay.Format("2006-01-02")
			var shifts []ShiftInterval
			if c != nil && c.ExceptionWorkdays[key] {
				shifts = c.exceptionDayShifts(key)
			} else {
				shifts = c.weekdayShifts(int(tDay.Weekday()))
			}
			totalMin += intersectShifts(d, shifts, sAbsMin, eAbsMin)
		}
		if totalMin == 0 {
			return 0
		}
		dayMin := c.nominalMinutesPerDay()
		return sign * ((totalMin + dayMin/2) / dayMin)
	}

	monFri := [7]bool{false, true, true, true, true, true, false}
	sixDay := [7]bool{false, true, true, true, true, true, true}
	calExc := &Calendar{
		Workdays: monFri,
		ExceptionHolidays: map[string]bool{
			"2026-11-26": true, // Thu (workday -> off)
			"2026-11-28": true, // Sat (already off)
			"2026-12-25": true, // Fri (overridden below -> working wins!)
			"2027-01-01": true, // Fri (out of range for 2026 check)
		},
		ExceptionWorkdays: map[string]bool{
			"2026-11-21": true, // Sat (off -> working)
			"2026-11-23": true, // Mon (already working)
			"2026-12-25": true, // Fri (workday override takes precedence over holiday)
		},
	}
	calSix := &Calendar{Workdays: sixDay}

	ranges := [][2]time.Time{
		{time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 17, 0, 0, 0, time.UTC)},
		{time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC)},
		{time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)},
		{time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)},
		{time.Date(1969, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(1970, 1, 10, 0, 0, 0, 0, time.UTC)},
	}
	for _, cal := range []*Calendar{nil, calExc, calSix} {
		for _, rg := range ranges {
			got := cal.WorkingDaysBetween(rg[0], rg[1])
			want := oracle(cal, rg[0], rg[1])
			if got != want {
				t.Fatalf("WorkingDaysBetween(%s, %s) = %d, want %d", rg[0].Format("2006-01-02"), rg[1].Format("2006-01-02"), got, want)
			}
		}
	}

	perfCal := &Calendar{
		Workdays:          monFri,
		ExceptionHolidays: make(map[string]bool, 20),
		ExceptionWorkdays: make(map[string]bool, 5),
	}
	for i := 0; i < 20; i++ {
		d := time.Date(2022, 1, 3, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i*7)
		perfCal.ExceptionHolidays[d.Format("2006-01-02")] = true
	}
	for i := 0; i < 5; i++ {
		d := time.Date(2023, 1, 7, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i*7)
		perfCal.ExceptionWorkdays[d.Format("2006-01-02")] = true
	}
	s10 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	e10 := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	want10 := oracle(perfCal, s10, e10)
	if got10 := perfCal.WorkingDaysBetween(s10, e10); got10 != want10 {
		t.Fatalf("10y WorkingDaysBetween = %d, want %d", got10, want10)
	}
	startT := time.Now()
	const iters = 1000
	var sink int64
	for i := 0; i < iters; i++ {
		sink += perfCal.WorkingDaysBetween(s10, e10)
	}
	elapsed := time.Since(startT)
	if sink == 0 {
		t.Fatal("unexpected zero sink")
	}
	avg := elapsed / iters
	if avg > 10*time.Microsecond {
		t.Fatalf("10-year WorkingDaysBetween took avg %v (>10us)", avg)
	}
}

func BenchmarkWorkingDaysBetween10Years(b *testing.B) {
	cal := &Calendar{
		Workdays:          [7]bool{false, true, true, true, true, true, false},
		ExceptionHolidays: map[string]bool{"2024-12-25": true, "2025-01-01": true, "2026-07-04": true},
		ExceptionWorkdays: map[string]bool{"2024-12-28": true},
	}
	s := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	e := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cal.WorkingDaysBetween(s, e)
	}
}

func TestParseLargeXERNoRawTablesRetention(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n")
	sb.WriteString("%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tLRG\t2026-11-01 08:00\n")
	sb.WriteString("%T\tOBS\n%F\tobs_id\tobs_name\tdesc\n")
	pad := strings.Repeat("X", 200)
	for i := 0; i < 15000; i++ {
		fmt.Fprintf(&sb, "%%R\t%d\tOBS-%d\t%s\n", i+1, i+1, pad)
	}
	sb.WriteString("%T\tTASK\n%F\ttask_id\tproj_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\n")
	sb.WriteString("%R\t1\t1\tA10\tWork\tTT_Task\tTK_NotStart\t8\t8\n%E\n")

	raw := []byte(sb.String())
	doc, err := Parse(raw, ParseOptions{})
	if err != nil {
		t.Fatalf("Parse large XER error: %v", err)
	}
	if len(doc.Tasks) != 1 || doc.RawBytes != len(raw) {
		t.Fatalf("unexpected doc fields: tasks=%d rawBytes=%d", len(doc.Tasks), doc.RawBytes)
	}
}

func Test9ColERMHDRDesktopMSXMLAndTKActiveValidate(t *testing.T) {
	// NIT-662: 9-column P6 ERMHDR header
	xer9 := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tJane Doe\tPMDB_EAST\tProject Management\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tP9\t2026-11-10 08:00\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\ttask_code\ttask_name\ttask_type\tstatus_code\tearly_start_date\tearly_end_date\trestart_date\n" +
		"%R\t1\t1\tA10\tIn Progress\tTT_Task\tTK_Active\t2026-11-02 08:00\t2026-11-16 17:00\t\n%E\n"
	d9, err := Parse([]byte(xer9), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse 9-col ERMHDR failed: %v", err)
	}
	if d9.Header.ExportUser != "Jane Doe" || d9.Header.DBName != "PMDB_EAST" || d9.Header.Currency != "USD" {
		t.Fatalf("9-col ERMHDR mismatch: %+v", d9.Header)
	}
	for _, diag := range d9.Diagnostics {
		if diag.Code == "WARN_FORECAST_BEFORE_DATA_DATE" {
			t.Fatalf("unexpected WARN_FORECAST_BEFORE_DATA_DATE on valid TK_Active task: %+v", diag)
		}
	}

	// TK_Active with restart_date < DataDate must still warn
	xerBadRestart := strings.Replace(xer9, "2026-11-16 17:00\t\n", "2026-11-16 17:00\t2026-11-05 08:00\n", 1)
	dBad, _ := Parse([]byte(xerBadRestart), ParseOptions{})
	foundWarn := false
	for _, diag := range dBad.Diagnostics {
		if diag.Code == "WARN_FORECAST_BEFORE_DATA_DATE" && diag.Field == "restart_date" {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected WARN_FORECAST_BEFORE_DATA_DATE for restart_date < DataDate, got %+v", dBad.Diagnostics)
	}

	// NIT-662: MS Project Desktop XML quirks (-1 cal, -65535 rsrc, IsNull, Active=0, BaseCalendarUID, Resume, PT8.5H, P2W, ISO-8859-1, Finish Milestone)
	if parseISO8601DurationMinutes("PT8.5H") != 510 {
		t.Fatalf("PT8.5H = %d, want 510", parseISO8601DurationMinutes("PT8.5H"))
	}
	if parseISO8601DurationMinutes("P2W") != 20160 {
		t.Fatalf("P2W = %d, want 20160", parseISO8601DurationMinutes("P2W"))
	}
	if parseISO8601DurationMinutes("-PT8.5H") != -510 {
		t.Fatalf("-PT8.5H = %d, want -510", parseISO8601DurationMinutes("-PT8.5H"))
	}

	xmlBytes := append([]byte("<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n"+
		"<Project xmlns=\"http://schemas.microsoft.com/project\">\n"+
		"  <Title>Caf"), 0xE9)
	xmlBytes = append(xmlBytes, []byte(" Build</Title>\n"+
		"  <CalendarUID>1</CalendarUID>\n"+
		"  <MinutesPerDay>480</MinutesPerDay>\n"+
		"  <Calendars>\n"+
		"    <Calendar><UID>1</UID><Name>Std</Name><IsBaseCalendar>1</IsBaseCalendar><WeekDays>"+
		"<WeekDay><DayType>1</DayType><DayWorking>0</DayWorking></WeekDay>"+
		"<WeekDay><DayType>2</DayType><DayWorking>1</DayWorking></WeekDay>"+
		"<WeekDay><DayType>3</DayType><DayWorking>1</DayWorking></WeekDay>"+
		"<WeekDay><DayType>4</DayType><DayWorking>1</DayWorking></WeekDay>"+
		"<WeekDay><DayType>5</DayType><DayWorking>1</DayWorking></WeekDay>"+
		"<WeekDay><DayType>6</DayType><DayWorking>1</DayWorking></WeekDay>"+
		"<WeekDay><DayType>7</DayType><DayWorking>0</DayWorking></WeekDay>"+
		"</WeekDays></Calendar>\n"+
		"    <Calendar><UID>2</UID><Name>Custom</Name><IsBaseCalendar>0</IsBaseCalendar><BaseCalendarUID>1</BaseCalendarUID></Calendar>\n"+
		"  </Calendars>\n"+
		"  <Tasks>\n"+
		"    <Task><UID>0</UID><ID>0</ID><Summary>1</Summary></Task>\n"+
		"    <Task><UID>1</UID><ID>M1</ID><Name>Start</Name><Milestone>1</Milestone><CalendarUID>-1</CalendarUID><Duration>PT0H</Duration></Task>\n"+
		"    <Task><UID>2</UID><ID>A1</ID><Name>Work</Name><CalendarUID>2</CalendarUID><Duration>PT8.5H</Duration><RemainingDuration>PT4.5H</RemainingDuration><Resume>2026-11-10T08:00:00</Resume><PredecessorLink><PredecessorUID>1</PredecessorUID><Type>1</Type></PredecessorLink></Task>\n"+
		"    <Task><UID>3</UID><ID>N1</ID><Name>Blank</Name><IsNull>1</IsNull></Task>\n"+
		"    <Task><UID>4</UID><ID>I1</ID><Name>Inactive</Name><Active>0</Active><PredecessorLink><PredecessorUID>2</PredecessorUID><Type>1</Type></PredecessorLink></Task>\n"+
		"    <Task><UID>5</UID><ID>M2</ID><Name>Finish</Name><Milestone>1</Milestone><Duration>PT0H</Duration><PredecessorLink><PredecessorUID>2</PredecessorUID><Type>1</Type></PredecessorLink></Task>\n"+
		"  </Tasks>\n"+
		"  <Resources>\n"+
		"    <Resource><UID>-65535</UID><Name>Unassigned</Name></Resource>\n"+
		"    <Resource><UID>1</UID><Name>Crew</Name><CalendarUID>-1</CalendarUID></Resource>\n"+
		"  </Resources>\n"+
		"  <Assignments>\n"+
		"    <Assignment><UID>1</UID><TaskUID>2</TaskUID><ResourceUID>-65535</ResourceUID><Work>PT0H</Work></Assignment>\n"+
		"    <Assignment><UID>2</UID><TaskUID>4</TaskUID><ResourceUID>1</ResourceUID><Work>PT8H</Work></Assignment>\n"+
		"  </Assignments>\n"+
		"</Project>")...)

	dx, err := Parse(xmlBytes, ParseOptions{})
	if err != nil {
		t.Fatalf("Parse desktop MSPDI XML failed: %v", err)
	}
	if dx.HadMojibake {
		t.Fatalf("declared ISO-8859-1 should not flag HadMojibake=true; diags=%+v", dx.Diagnostics)
	}
	if dx.HasErrors() {
		t.Fatalf("unexpected desktop MSPDI errors: %+v", dx.Diagnostics)
	}
	for _, diag := range dx.Diagnostics {
		if diag.Code == "WARN_CP1252_ENCODING" {
			t.Fatalf("unexpected WARN_CP1252_ENCODING for declared ISO-8859-1 XML")
		}
	}
	if len(dx.Tasks) != 3 {
		t.Fatalf("expected 3 active non-null tasks (skipping UID=0, IsNull, Active=0), got %d", len(dx.Tasks))
	}
	if dx.Tasks[0].TaskType != "TT_Mile" || dx.Tasks[0].ClndrID != "1" {
		t.Fatalf("expected M1=TT_Mile with default cal 1, got type=%s cal=%s", dx.Tasks[0].TaskType, dx.Tasks[0].ClndrID)
	}
	if dx.Tasks[1].TargetDrtnMin != 510 || dx.Tasks[1].RestartDate != "2026-11-10 08:00" {
		t.Fatalf("expected PT8.5H=510m and Resume mapped to RestartDate, got dur=%d resume=%q", dx.Tasks[1].TargetDrtnMin, dx.Tasks[1].RestartDate)
	}
	if dx.Tasks[2].TaskType != "TT_FinMile" {
		t.Fatalf("expected M2=TT_FinMile, got %s", dx.Tasks[2].TaskType)
	}
	if !dx.Calendars[1].Workdays[1] || dx.Calendars[1].Workdays[0] {
		t.Fatalf("expected Custom cal 2 to inherit Mon-Fri from BaseCalendarUID=1, got %+v", dx.Calendars[1].Workdays)
	}
	if len(dx.Resources) != 1 || len(dx.TaskResources) != 0 {
		t.Fatalf("expected -65535 unassigned & inactive assignments excluded, got rsrc=%d asgn=%d", len(dx.Resources), len(dx.TaskResources))
	}
}

func TestCalendarShiftsOvernight24hExceptionsAndIntersection(t *testing.T) {
	// Standard Mon-Fri 08:00-12:00 / 13:00-17:00
	doc, err := Parse([]byte(sampleValidXER), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	stdCal := &doc.Calendars[0]
	mon08 := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	mon17 := time.Date(2026, 11, 2, 17, 0, 0, 0, time.UTC)
	fri17 := time.Date(2026, 11, 6, 17, 0, 0, 0, time.UTC)
	if got := stdCal.WorkingDaysBetween(mon08, mon17); got != 1 {
		t.Fatalf("Mon 08:00..17:00 = %d, want 1", got)
	}
	if got := stdCal.WorkingDaysBetween(mon08, fri17); got != 5 {
		t.Fatalf("Mon 08:00..Fri 17:00 = %d, want 5", got)
	}
	if got := stdCal.WorkingMinutesBetween(mon08, fri17); got != 2400 {
		t.Fatalf("Mon 08:00..Fri 17:00 minutes = %d, want 2400", got)
	}

	// 24h calendar (00:00..00:00) and overnight shift (22:00..06:00) + (0|2|Exceptions(...) / (0|10|Exceptions(...)
	cal24Raw := "(0||CalendarData()(0||DaysOfWeek()" +
		"(0||1()(0||0(s|00:00|f|00:00)()))(0||2()(0||0(s|00:00|f|00:00)()))(0||3()(0||0(s|00:00|f|00:00)()))" +
		"(0||4()(0||0(s|00:00|f|00:00)()))(0||5()(0||0(s|00:00|f|00:00)()))(0||6()(0||0(s|00:00|f|00:00)()))(0||7()(0||0(s|00:00|f|00:00)()))" +
		")(0|10|Exceptions()(0||0(d|46350)())))"
	wm24, wd24, ws24, hol24, _, _ := parseCalendarDataFull(cal24Raw, 240000)
	if !wd24[0] || wm24[1] != 1440 || len(ws24[1]) != 1 || ws24[1][0].EndMin != 1440 {
		t.Fatalf("24h calendar parse mismatch: wm=%+v wd=%+v ws=%+v", wm24, wd24, ws24)
	}
	if !hol24["2026-11-24"] {
		t.Fatalf("expected (0|10|Exceptions(...)) holiday 2026-11-24, got %v", hol24)
	}
	c24 := &Calendar{
		MinutesPerDay:     1440,
		WeekMinutes:       wm24,
		Workdays:          wd24,
		WeekShifts:        ws24,
		ExceptionHolidays: hol24,
	}
	if got := c24.WorkingMinutesBetween(mon08, mon08.Add(24*time.Hour)); got != 1440 {
		t.Fatalf("24h WorkingMinutesBetween(24h) = %d, want 1440", got)
	}

	// Overnight shift 22:00..06:00 + (0|2|Exceptions(...) work override with shift
	nightRaw := "(0||CalendarData()(0||DaysOfWeek()" +
		"(0||1())(0||2()(0||0(s|22:00)(f|06:00)))(0||3()(0||0(s|22:00)(f|06:00)))(0||4()(0||0(s|22:00)(f|06:00)))" +
		"(0||5()(0||0(s|22:00)(f|06:00)))(0||6()(0||0(s|22:00)(f|06:00)))(0||7()))" +
		"(0|2|Exceptions()(0||0(d|46347)(0||0(s|08:00|f|12:00)()))))"
	wmN, wdN, wsN, _, ovN, excShiftsN := parseCalendarDataFull(nightRaw, 480000)
	if wmN[1] != 480 || len(wsN[1]) != 1 || wsN[1][0].StartMin != 1320 || wsN[1][0].EndMin != 1800 {
		t.Fatalf("overnight shift mismatch: wm=%+v ws=%+v", wmN, wsN)
	}
	if !ovN["2026-11-21"] || len(excShiftsN["2026-11-21"]) != 1 || excShiftsN["2026-11-21"][0].EndMin != 720 {
		t.Fatalf("expected (0|2|Exceptions(...)) work override 2026-11-21 08:00..12:00, got ov=%v shifts=%v", ovN, excShiftsN)
	}
	cNight := &Calendar{
		MinutesPerDay:       480,
		WeekMinutes:         wmN,
		Workdays:            wdN,
		WeekShifts:          wsN,
		ExceptionWorkdays:   ovN,
		ExceptionWorkShifts: excShiftsN,
	}
	tue00 := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	tue06 := time.Date(2026, 11, 3, 6, 0, 0, 0, time.UTC)
	if got := cNight.WorkingMinutesBetween(tue00, tue06); got != 360 {
		t.Fatalf("overnight spillover Tue 00:00..06:00 = %d, want 360", got)
	}
	if _, ok := parseHHMM("24:01"); ok {
		t.Fatal("expected parseHHMM(24:01) to be rejected")
	}
}

func TestMultilinePercentRAllTablesAndCleanStreamLargePOBS(t *testing.T) {
	multi := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\n%R\t1\tML\n" +
		"%T\tRSRC\n%F\trsrc_id\trsrc_name\trsrc_short_name\temail_addr\n" +
		"%R\t7\tAlice\nSmith\tAS\talice@example.com\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\ttask_code\ttask_name\n" +
		"%R\t1\t1\tA1\tPour\nConcrete\nSlab\n" +
		"%T\tUDFVALUE\n%F\tudf_type_id\tfk_id\tproj_id\tudf_text\n" +
		"%R\t1\t1\t1\tNote line 1\nNote line 2\n" +
		"%T\tPROJCOST\n%F\tcost_id\tproj_id\tcost_descr\n" +
		"%R\t1\t1\tCost line 1\nCost line 2\n" +
		"%E\n"

	doc, err := Parse([]byte(multi), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse multiline failed: %v", err)
	}
	if doc.HasErrors() {
		t.Fatalf("unexpected diagnostics on multiline rows across tables: %+v", doc.Diagnostics)
	}
	if len(doc.Resources) != 1 || !strings.Contains(doc.Resources[0].Name, "Smith") {
		t.Fatalf("RSRC multiline failed: %+v", doc.Resources)
	}
	if len(doc.Tasks) != 1 || !strings.Contains(doc.Tasks[0].TaskName, "Slab") {
		t.Fatalf("TASK last-col multiline failed: %+v", doc.Tasks)
	}
	if len(doc.UDFValues) != 1 || !strings.Contains(doc.UDFValues[0].Text, "Note line 2") {
		t.Fatalf("UDFVALUE last-col multiline failed: %+v", doc.UDFValues)
	}

	// Unknown directive inside multiline still flagged
	badDir := strings.Replace(multi, "Note line 2\n", "%X\tunknown\n", 1)
	dBad, _ := Parse([]byte(badDir), ParseOptions{})
	foundUnexpected := false
	for _, dg := range dBad.Diagnostics {
		if dg.Code == "ERR_XER_UNEXPECTED_LINE" {
			foundUnexpected = true
		}
	}
	if !foundUnexpected {
		t.Fatalf("expected ERR_XER_UNEXPECTED_LINE for unknown %%X directive, got %+v", dBad.Diagnostics)
	}

	// CleanXERStream on >25 MiB POBS input
	var sb strings.Builder
	sb.WriteString("ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n")
	sb.WriteString("%T\tPOBS\n%F\tpobs_id\tpobs_name\n")
	rowPad := strings.Repeat("Z", 1024)
	const pobsRows = 26000 // >26 MiB
	for i := 0; i < pobsRows; i++ {
		fmt.Fprintf(&sb, "%%R\t%d\t%s\n", i+1, rowPad)
	}
	sb.WriteString("%T\tPROJECT\n%F\tproj_id\tproj_short_name\n%R\t1\tBIG\n%E\n")
	bigInput := sb.String()
	if len(bigInput) <= MaxScheduleBytes {
		t.Fatalf("expected >25 MiB test input, got %d bytes", len(bigInput))
	}
	var out strings.Builder
	rep, err := CleanXERStream(strings.NewReader(bigInput), &out, CleanOptions{StripPOBS: true, RepairMojibake: true})
	if err != nil {
		t.Fatalf("CleanXERStream >25 MiB failed: %v", err)
	}
	if rep.POBSRowsRemoved != pobsRows || rep.InputBytes != len(bigInput) || strings.Contains(out.String(), "%T\tPOBS") {
		t.Fatalf("unexpected CleanXERStream report: %+v", rep)
	}
}

func TestNIT1114AndNIT1109WBSCyclesDupPKsDurationSaturationAndPIIFields(t *testing.T) {
	// 1. Self-loop + 2-node WBS cycle + duplicate wbs_id + duplicate task_id + WBSMEMO + RSRC PII columns
	xerIn := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\n%R\t1\tWBS-CYC\n" +
		"%T\tPROJWBS\n%F\twbs_id\tproj_id\tparent_wbs_id\twbs_short_name\twbs_name\tseq_num\tproj_node_flag\n" +
		"%R\t10\t1\t10\tSELF\tSelf Loop\t1\tN\n" +
		"%R\t20\t1\t21\tC1\tCycle A\t2\tN\n" +
		"%R\t21\t1\t20\tC2\tCycle B\t3\tN\n" +
		"%R\t20\t1\t\tC1DUP\tDuplicate WBS\t4\tN\n" +
		"%T\tWBSMEMO\n%F\twbs_memo_id\twbs_id\tmemo_type_id\tproj_id\twbs_memo\n" +
		"%R\t1\t10\t5\t1\tNotebook text for WBS 10\n" +
		"%T\tRSRC\n%F\trsrc_id\trsrc_name\trsrc_short_name\temail_addr\temployee_code\tphone_num\trsrc_notes\n" +
		"%R\t1\tAlice Smith\tAS\talice@example.com\tEMP-123\t412-555-0100\tInternal resource note\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\ttask_code\ttask_name\ttask_type\tstatus_code\n" +
		"%R\t100\t1\t10\tA100\tFirst Task\tTT_Task\tTK_NotStart\n" +
		"%R\t100\t1\t10\tA101\tDuplicate Task ID\tTT_Task\tTK_NotStart\n" +
		"%E\n"

	doc, err := Parse([]byte(xerIn), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	hasCode := func(code string) bool {
		for _, dg := range doc.Diagnostics {
			if dg.Code == code {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"ERR_DUPLICATE_WBS_ID", "ERR_DUPLICATE_TASK_ID", "ERR_WBS_CYCLE"} {
		if !hasCode(want) {
			t.Fatalf("expected diagnostic %s, got %+v", want, doc.Diagnostics)
		}
	}
	wbsCycles := 0
	for _, dg := range doc.Diagnostics {
		if dg.Code == "ERR_WBS_CYCLE" {
			wbsCycles++
		}
	}
	if wbsCycles < 2 {
		t.Fatalf("expected >=2 distinct WBS cycles (self-loop + 2-node cycle), got %d (%+v)", wbsCycles, doc.Diagnostics)
	}
	if len(doc.WBSMemos) != 1 || doc.WBSMemos[0].Text != "Notebook text for WBS 10" {
		t.Fatalf("expected WBSMEMO ingested, got %+v", doc.WBSMemos)
	}
	if len(doc.Resources) != 1 || doc.Resources[0].EmployeeCode != "EMP-123" || doc.Resources[0].Phone != "412-555-0100" || doc.Resources[0].Notes != "Internal resource note" {
		t.Fatalf("expected RSRC PII columns ingested, got %+v", doc.Resources)
	}

	// 2. ISO-8601 duration saturation on extreme values (never overflow negative)
	if mins := parseISO8601DurationMinutes("P100000000000W"); mins <= 0 {
		t.Fatalf("expected positive saturated duration for P100000000000W, got %d", mins)
	}
	if mins := parseISO8601DurationMinutes("P99999999999999999999W"); mins <= 0 {
		t.Fatalf("expected positive saturated duration for overflow decimal, got %d", mins)
	}

	// 3. PMXML <APIBusinessObjects> returns ErrUnknownDialect with clear XerHook API hint
	_, pmErr := Parse([]byte(`<?xml version="1.0"?><APIBusinessObjects></APIBusinessObjects>`), ParseOptions{})
	if !errors.Is(pmErr, ErrUnknownDialect) || !strings.Contains(pmErr.Error(), "XerHook") {
		t.Fatalf("expected ErrUnknownDialect mentioning XerHook API for PMXML, got %v", pmErr)
	}
}
