package xer

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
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
