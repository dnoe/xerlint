package xer

import (
	"errors"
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
