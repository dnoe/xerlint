package dcma

import (
	"strings"
	"testing"

	"github.com/dnoe/xerlint/pkg/xer"
)

func TestAssessHealthyAndUnhealthySchedules(t *testing.T) {
	healthy := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tH1\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t5d\t8.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tearly_start_date\tearly_end_date\tdriving_path_flag\n" +
		"%R\t1\t1\t1\t1\tS1\tStart\tTT_Mile\tTK_NotStart\t0\t0\t0\t2026-11-02 08:00\t2026-11-02 08:00\tY\n" +
		"%R\t2\t1\t1\t1\tA1\tExcavate\tTT_Task\tTK_NotStart\t80\t80\t0\t2026-11-02 08:00\t2026-11-13 17:00\tY\n" +
		"%R\t3\t1\t1\t1\tF1\tFinish\tTT_FinMile\tTK_NotStart\t0\t0\t0\t2026-11-13 17:00\t2026-11-13 17:00\tY\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_FS\t0\n" +
		"%R\t2\t3\t2\t1\tPR_FS\t0\n" +
		"%E\n"

	doc, err := xer.Parse([]byte(healthy), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	rep := Assess(doc, DefaultOptions())
	if rep.Grade != "A" {
		t.Fatalf("expected grade A for clean linked schedule, got %s (score=%d, metrics=%+v)", rep.Grade, rep.ScoreBps, rep.Metrics)
	}
	// Check DCMA-12 CPT passed
	var cpt Metric
	for _, m := range rep.Metrics {
		if m.ID == "DCMA-12" {
			cpt = m
		}
	}
	if !cpt.Pass {
		t.Fatalf("expected DCMA-12 CPT pass, got %+v", cpt)
	}

	// Now test negative float, lead, high duration, hard constraint
	broken := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tB1\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t5d\t8.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tcstr_type\tearly_start_date\tearly_end_date\n" +
		"%R\t1\t1\t1\t1\tA1\tLong Task\tTT_Task\tTK_NotStart\t500\t500\t-40\tCS_MSO\t2026-10-20 08:00\t2026-12-30 17:00\n" +
		"%R\t2\t1\t1\t1\tA2\tNext Task\tTT_Task\tTK_NotStart\t80\t80\t500\t\t2026-11-02 08:00\t2026-11-12 17:00\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_SF\t-16\n" +
		"%E\n"

	bDoc, err := xer.Parse([]byte(broken), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse broken error: %v", err)
	}
	bRep := Assess(bDoc, DefaultOptions())
	if bRep.Grade == "A" || bRep.ScoreBps >= 5000 {
		t.Fatalf("expected low score for broken schedule, got grade=%s score=%d", bRep.Grade, bRep.ScoreBps)
	}
}

func TestZeroToleranceAndStrictDCMA14(t *testing.T) {
	// NIT-566 & NIT-575: zero-tolerance threshold preservation, CS_MSOB, non-milestone denominator, 10h cal CPT, downstream CS_MFO block
	sched := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tZ1\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t10h\t10.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tcstr_type\tearly_start_date\tearly_end_date\tdriving_path_flag\n" +
		"%R\t1\t1\t1\t1\tM1\tStart Mile\tTT_Mile\tTK_NotStart\t0\t0\t0\t\t2026-11-02 08:00\t2026-11-02 08:00\tY\n" +
		"%R\t2\t1\t1\t1\tT1\tWork 1\tTT_Task\tTK_NotStart\t100\t100\t0\tCS_MSOB\t2026-11-02 08:00\t2026-11-13 18:00\tY\n" +
		"%R\t3\t1\t1\t1\tT2\tWork 2\tTT_Task\tTK_NotStart\t50\t50\t0\t\t2026-11-16 08:00\t2026-11-20 18:00\tY\n" +
		"%R\t4\t1\t1\t1\tM2\tEnd Pin\tTT_FinMile\tTK_NotStart\t0\t0\t0\tCS_MFO\t2026-11-20 18:00\t2026-11-20 18:00\tY\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_FS\t0\n" +
		"%R\t2\t4\t3\t1\tPR_FS\t0\n" + // Note: T1 lacks successor and T2 lacks predecessor (open ends!); plus an orphan link below
		"%R\t3\t3\t9999\t1\tPR_FS\t0\n" +
		"%E\n"

	doc, err := xer.Parse([]byte(sched), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	opts := DefaultOptions()
	opts.MaxOpenEndBps = 0
	opts.MaxConstraintBps = 0
	opts.RequireResources = true
	rep := Assess(doc, opts)

	byID := map[string]Metric{}
	for _, m := range rep.Metrics {
		byID[m.ID] = m
	}
	if byID["DCMA-01"].Target != "<= 0.00%" || byID["DCMA-01"].Pass {
		t.Fatalf("expected DCMA-01 <= 0.00%% failure (orphan link ignored), got %+v", byID["DCMA-01"])
	}
	if byID["DCMA-05"].Numerator != 2 || byID["DCMA-05"].Pass {
		t.Fatalf("expected CS_MSOB + CS_MFO (2 hard constraints), got %+v", byID["DCMA-05"])
	}
	if byID["DCMA-10"].Denominator != 2 {
		t.Fatalf("expected non-milestone DCMA-10 denominator=2, got %d", byID["DCMA-10"].Denominator)
	}
	if byID["DCMA-12"].Denominator != 600*600 {
		t.Fatalf("expected 10h calendar CPT denominator %d, got %d", 600*600, byID["DCMA-12"].Denominator)
	}
	if byID["DCMA-12"].Pass || !strings.Contains(byID["DCMA-12"].Actual, "CS_MFO") {
		t.Fatalf("expected pinned M2 (CS_MFO) on later path T2->M2 to fail CPT, got %+v", byID["DCMA-12"])
	}

	// Verify downstream CS_MFO constraint blocks CPT even when selected activity is unconstrained.
	downstreamSched := strings.Replace(sched, "CS_MSOB", "", 1)
	downstreamSched = strings.Replace(downstreamSched, "%R\t2\t4\t3\t1\tPR_FS\t0\n", "%R\t2\t3\t2\t1\tPR_FS\t0\n%R\t4\t4\t3\t1\tPR_FS\t0\n", 1)
	dDoc, err := xer.Parse([]byte(downstreamSched), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse downstream error: %v", err)
	}
	dRep := Assess(dDoc, DefaultOptions())
	for _, m := range dRep.Metrics {
		if m.ID == "DCMA-12" && m.Pass {
			t.Fatalf("expected CPT to fail on downstream CS_MFO finish constraint, got %+v", m)
		}
	}
}

func TestTKActiveDCMA09CSMEOBMultiProjectLOEAndDesktopMSPDI(t *testing.T) {
	// NIT-662: TK_Active early_start < DataDate passes DCMA-09; CS_MEOB is hard, CS_MEOA is soft;
	// TT_LOE excluded from DCMA-05/11/14; external stubs & embedded baselines excluded; missedTasks <= baselineDue.
	multi := "ERMHDR\t22.12\t2026-11-10\tProject\tadmin\tJane\tPMDB\tProject Management\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\texport_flag\tsum_base_proj_id\torig_proj_id\tlast_recalc_date\n" +
		"%R\t10\tMAIN\tY\t20\t\t2026-11-10 08:00\n" +
		"%R\t20\tBASE\tN\t\t10\t2026-10-01 08:00\n" +
		"%R\t30\tEXT\tN\t\t\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tproj_id\tday_hr_cnt\tclndr_data\n" +
		"%R\t1\tY\t5d\t10\t8.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tcstr_type\tearly_start_date\tearly_end_date\tact_start_date\tact_end_date\ttarget_start_date\ttarget_end_date\tdriving_path_flag\n" +
		"%R\t1\t10\t1\t1\tA10\tActive Work\tTT_Task\tTK_Active\t80\t40\t0\tCS_MEOA\t2026-11-02 08:00\t2026-11-16 17:00\t2026-11-02 08:00\t\t2026-11-02 08:00\t2026-11-20 17:00\tY\n" +
		"%R\t2\t10\t1\t1\tA20\tLOE Support\tTT_LOE\tTK_Active\t160\t80\t0\tCS_MSO\t2026-11-01 08:00\t2026-12-01 17:00\t2026-11-01 08:00\t\t2026-11-01 08:00\t2026-11-05 17:00\tN\n" +
		"%R\t3\t20\t1\t1\tB10\tBaseline Task\tTT_Task\tTK_NotStart\t80\t80\t-40\tCS_MSO\t2026-10-01 08:00\t2026-10-10 17:00\t\t\t\t\tN\n" +
		"%R\t4\t30\t1\t1\tE10\tExternal Milestone\tTT_Mile\tTK_NotStart\t0\t0\t0\t\t2026-11-01 08:00\t2026-11-01 08:00\t\t\t\t\tN\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_proj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t1\t4\t10\t30\tPR_FS\t0\n" +
		"%E\n"

	doc, err := xer.Parse([]byte(multi), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse multi failed: %v", err)
	}
	rep := Assess(doc, DefaultOptions())
	if rep.TotalActivities != 2 || rep.DataDate != "2026-11-10 08:00" {
		t.Fatalf("multi-project scoping leaked stub/baseline: total=%d dd=%q", rep.TotalActivities, rep.DataDate)
	}
	byID := map[string]Metric{}
	for _, m := range rep.Metrics {
		byID[m.ID] = m
	}
	if !byID["DCMA-05"].Pass || byID["DCMA-05"].Numerator != 0 {
		t.Fatalf("expected CS_MEOA soft and TT_LOE CS_MSO excluded from DCMA-05, got %+v", byID["DCMA-05"])
	}
	if !byID["DCMA-09"].Pass {
		t.Fatalf("expected TK_Active with early_start < DataDate & early_end >= DataDate to pass DCMA-09, got %+v", byID["DCMA-09"])
	}
	if byID["DCMA-11"].Applicable || byID["DCMA-14"].Applicable {
		t.Fatalf("expected TT_LOE excluded from baseline metrics so baselineDue=0, got m11=%+v m14=%+v", byID["DCMA-11"], byID["DCMA-14"])
	}

	// Switch CS_MEOA -> CS_MEOB (Finish On or Before = late-only hard constraint) -> DCMA-05 fails, DCMA-12 passes.
	hardMEOB := strings.Replace(multi, "CS_MEOA", "CS_MEOB", 1)
	dHard, _ := xer.Parse([]byte(hardMEOB), xer.ParseOptions{})
	rHard := Assess(dHard, DefaultOptions())
	for _, m := range rHard.Metrics {
		if m.ID == "DCMA-05" && m.Pass {
			t.Fatalf("expected CS_MEOB to be treated as hard constraint and fail DCMA-05, got %+v", m)
		}
		if m.ID == "DCMA-12" && !m.Pass {
			t.Fatalf("expected late-only CS_MEOB not to block forward-pass DCMA-12 CPT, got %+v", m)
		}
	}

	// Switch CS_MEOA -> CS_MEO (Finish On = early-pinning hard constraint) -> BOTH DCMA-05 and DCMA-12 must fail.
	hardMEO := strings.Replace(multi, "CS_MEOA", "CS_MEO", 1)
	dMEO, _ := xer.Parse([]byte(hardMEO), xer.ParseOptions{})
	rMEO := Assess(dMEO, DefaultOptions())
	for _, m := range rMEO.Metrics {
		if (m.ID == "DCMA-05" || m.ID == "DCMA-12") && m.Pass {
			t.Fatalf("expected CS_MEO to be treated as early-pinning hard constraint and fail %s, got %+v", m.ID, m)
		}
	}

	// Desktop MS Project XML with Finish Milestone, CalendarUID=-1, ResourceUID=-65535 passes DCMA-01 & is not ResourceLoaded.
	msp := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" +
		"<Project xmlns=\"http://schemas.microsoft.com/project\">\n" +
		"  <StartDate>2026-11-01T08:00:00</StartDate>\n" +
		"  <StatusDate>2026-11-01T08:00:00</StatusDate>\n" +
		"  <Calendars><Calendar><UID>1</UID><Name>Std</Name><IsBaseCalendar>1</IsBaseCalendar></Calendar></Calendars>\n" +
		"  <Tasks>\n" +
		"    <Task><UID>0</UID><ID>0</ID><Summary>1</Summary></Task>\n" +
		"    <Task><UID>1</UID><ID>M1</ID><Milestone>1</Milestone><CalendarUID>-1</CalendarUID><Duration>PT0H</Duration><EarlyStart>2026-11-02T08:00:00</EarlyStart><EarlyFinish>2026-11-02T08:00:00</EarlyFinish></Task>\n" +
		"    <Task><UID>2</UID><ID>A1</ID><CalendarUID>-1</CalendarUID><Duration>PT40H</Duration><RemainingDuration>PT40H</RemainingDuration><EarlyStart>2026-11-02T08:00:00</EarlyStart><EarlyFinish>2026-11-06T17:00:00</EarlyFinish><PredecessorLink><PredecessorUID>1</PredecessorUID><Type>1</Type></PredecessorLink></Task>\n" +
		"    <Task><UID>3</UID><ID>M2</ID><Milestone>1</Milestone><CalendarUID>-1</CalendarUID><Duration>PT0H</Duration><EarlyStart>2026-11-06T17:00:00</EarlyStart><EarlyFinish>2026-11-06T17:00:00</EarlyFinish><PredecessorLink><PredecessorUID>2</PredecessorUID><Type>1</Type></PredecessorLink></Task>\n" +
		"  </Tasks>\n" +
		"  <Resources><Resource><UID>-65535</UID><Name>Unassigned</Name></Resource></Resources>\n" +
		"  <Assignments><Assignment><UID>1</UID><TaskUID>2</TaskUID><ResourceUID>-65535</ResourceUID></Assignment></Assignments>\n" +
		"</Project>"
	dm, err := xer.Parse([]byte(msp), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse MSP failed: %v", err)
	}
	rm := Assess(dm, DefaultOptions())
	if rm.ResourceLoaded {
		t.Fatalf("expected ResourceLoaded=false when only -65535 unassigned present")
	}
	for _, m := range rm.Metrics {
		if m.ID == "DCMA-01" && !m.Pass {
			t.Fatalf("expected Finish Milestone desktop MSPDI XML to pass DCMA-01, got %+v", m)
		}
	}
}

func TestDCMA12RelationAwareBackwardWalkAndTaskCalendarDenominator(t *testing.T) {
	// NIT-663: PR_SS, PR_FF, PR_SF, 0-dur milestones, start-slack-safe selection, and task calendar denominator.
	sched := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tCPT\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n" +
		"%R\t1\tY\t8h\t8.0\t\n" +
		"%R\t2\tN\t10h\t10.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tdriving_path_flag\n" +
		// T1 (cal=2, 10h/d) ->SS(0)-> T2(10h) ->FS(0)-> M1(0h) ->FS(0)-> T3(10h) ->FF(5h lag on 10h)-> T4(2h, start not pinned) ->SF(10h)-> M2(0h)
		"%R\t1\t1\t1\t2\tT1\tDriver Start\tTT_Task\tTK_NotStart\t20\t20\t0\tY\n" +
		"%R\t2\t1\t1\t1\tT2\tSS Follow\tTT_Task\tTK_NotStart\t10\t10\t0\tY\n" +
		"%R\t3\t1\t1\t1\tM1\tMid Mile\tTT_Mile\tTK_NotStart\t0\t0\t0\tY\n" +
		"%R\t4\t1\t1\t2\tT3\tCore Work\tTT_Task\tTK_NotStart\t10\t10\t0\tY\n" +
		"%R\t5\t1\t1\t1\tT4\tFF Finish\tTT_Task\tTK_NotStart\t2\t2\t0\tY\n" +
		"%R\t6\t1\t1\t1\tM2\tEnd Mile\tTT_FinMile\tTK_NotStart\t0\t0\t0\tY\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_SS\t0\n" +
		"%R\t2\t3\t2\t1\tPR_FS\t0\n" +
		"%R\t3\t4\t3\t1\tPR_FS\t0\n" +
		"%R\t4\t5\t4\t1\tPR_FF\t5\n" +
		"%R\t5\t6\t5\t1\tPR_FS\t0\n" +
		"%E\n"

	doc, err := xer.Parse([]byte(sched), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	rep := Assess(doc, DefaultOptions())
	var m12 Metric
	for _, m := range rep.Metrics {
		if m.ID == "DCMA-12" {
			m12 = m
			break
		}
	}
	// T4 is FF-driven (start slack > 0), M1/M2 are 0-dur milestones, T1 has SS pred only to T2 (T1's finish doesn't drive T2),
	// so T2 (or T3 via M1) is selected! Wait: in T1 ->SS-> T2 ->FS-> M1 ->FS-> T3 ->FF(5h)-> T4 ->FS-> M2:
	// T2 (clndr_id=1, 480m) is earliest positive-duration candidate on the driving chain.
	if !m12.Pass || m12.Numerator != m12.Denominator {
		t.Fatalf("expected DCMA-12 pass across PR_SS/PR_FF/0-dur milestones, got %+v", m12)
	}

	// Test PR_SF + task calendar denominator (cal 2 = 600m/day -> denominator 600*600 = 360000) when critical task uses cal 2.
	sfSched := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tSF\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n" +
		"%R\t1\tY\t8h\t8.0\t\n" +
		"%R\t2\tN\t10h\t10.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tdriving_path_flag\n" +
		"%R\t1\t1\t1\t2\tP1\tPhase 1\tTT_Task\tTK_NotStart\t10\t10\t0\tY\n" +
		"%R\t2\t1\t1\t1\tM1\tGate Mile\tTT_Mile\tTK_NotStart\t0\t0\t0\tY\n" +
		"%R\t3\t1\t1\t1\tA2\tSF Target\tTT_Task\tTK_NotStart\t10\t10\t0\tY\n" +
		"%R\t4\t1\t1\t1\tA3\tEnd Cap\tTT_Task\tTK_NotStart\t2\t2\t0\tY\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_FS\t0\n" +
		"%R\t2\t3\t2\t1\tPR_FS\t0\n" +
		"%R\t3\t4\t3\t1\tPR_SF\t20\n" + // A3 finish = A2.ES + 20h = 30h; A3.ES = 28h (start not pinned!)
		"%E\n"

	dSF, err := xer.Parse([]byte(sfSched), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse SF error: %v", err)
	}
	rSF := Assess(dSF, DefaultOptions())
	var m12SF Metric
	for _, m := range rSF.Metrics {
		if m.ID == "DCMA-12" {
			m12SF = m
			break
		}
	}
	// Walk from (A3, true) -PR_SF-> (A2, false) -PR_FS-> (M1, true) -> (M1, false) -PR_FS-> (P1, true)
	// P1 uses calendar 2 (10h/day = 600 min/day), so Denominator must be 600*600 = 360000!
	if !m12SF.Pass || m12SF.Denominator != 600*600 || m12SF.Numerator != 600*600 {
		t.Fatalf("expected PR_SF + 0-dur milestone walk to pick P1 (cal=2, 600m/d => 360000), got %+v", m12SF)
	}
}

func TestNIT1110DCMA12SideBranchLateOnlyEarlyPinningAndMixedCalendars(t *testing.T) {
	metric12 := func(rep Report) Metric {
		for _, m := range rep.Metrics {
			if m.ID == "DCMA-12" {
				return m
			}
		}
		t.Fatal("DCMA-12 missing")
		return Metric{}
	}

	// 1. Non-critical side branch with CS_MEO (early-pinning) & 100d float reachable from bestID must NOT fail DCMA-12.
	sideBranch := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tSB\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t8h\t8.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tcstr_type\tdriving_path_flag\n" +
		"%R\t1\t1\t1\t1\tMOB\tMobilize\tTT_Task\tTK_NotStart\t80\t80\t0\t\tY\n" +
		"%R\t2\t1\t1\t1\tCRIT\tCritical Main\tTT_Task\tTK_NotStart\t1000\t1000\t0\t\tY\n" +
		"%R\t3\t1\t1\t1\tSIDE\tSide Pinned\tTT_Task\tTK_NotStart\t80\t80\t800\tCS_MEO\tN\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_FS\t0\n" +
		"%R\t2\t3\t1\t1\tPR_FS\t0\n%E\n"
	dSide, err := xer.Parse([]byte(sideBranch), xer.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mSide := metric12(Assess(dSide, DefaultOptions()))
	if !mSide.Pass {
		t.Fatalf("expected DCMA-12 pass when only non-critical side branch has CS_MEO, got %+v", mSide)
	}

	// 2. Late-only constraints on critical path pass DCMA-12 while failing DCMA-05.
	for _, cType := range []string{"CS_MSOB", "CS_MEOB", "CS_SNLT", "CS_FNLT"} {
		lateSched := strings.Replace(sideBranch, "\tCS_MEO\tN", "\t\tN", 1)
		lateSched = strings.Replace(lateSched, "\t\tY\n%R\t3", "\t"+cType+"\tY\n%R\t3", 1)
		dLate, err := xer.Parse([]byte(lateSched), xer.ParseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		repLate := Assess(dLate, DefaultOptions())
		if m12 := metric12(repLate); !m12.Pass {
			t.Fatalf("expected late-only constraint %s not to block DCMA-12, got %+v", cType, m12)
		}
	}

	// 3. Downstream early-pinning constraints on critical path fail DCMA-12.
	for _, cType := range []string{"CS_MSO", "CS_MANDSTART", "CS_MFO", "CS_MANDFIN", "CS_MEO"} {
		pinSched := strings.Replace(sideBranch, "\tCS_MEO\tN", "\t\tN", 1)
		pinSched = strings.Replace(pinSched, "\t\tY\n%R\t3", "\t"+cType+"\tY\n%R\t3", 1)
		dPin, err := xer.Parse([]byte(pinSched), xer.ParseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if m12 := metric12(Assess(dPin, DefaultOptions())); m12.Pass {
			t.Fatalf("expected early-pinning constraint %s on critical path to fail DCMA-12, got %+v", cType, m12)
		}
	}

	// 4. Mixed calendars: 10d * 10h/d (6000 min) in parallel with 11d * 8h/d (5280 min).
	// Critical path MUST be the 11-day 8h/d task (C8), NOT the 10-day 10h/d task (C10).
	mixedCal := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tMIX\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n" +
		"%R\t1\tY\t8h\t8.0\t\n" +
		"%R\t2\tN\t10h\t10.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tdriving_path_flag\n" +
		"%R\t1\t1\t1\t2\tC10\tTen Days Ten Hr\tTT_Task\tTK_NotStart\t100\t100\t8\tN\n" +
		"%R\t2\t1\t1\t1\tC8\tEleven Days Eight Hr\tTT_Task\tTK_NotStart\t88\t88\t0\tN\n%E\n"
	dMix, err := xer.Parse([]byte(mixedCal), xer.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mMix := metric12(Assess(dMix, DefaultOptions()))
	if !mMix.Pass || !strings.Contains(mMix.Summary, "CPT on C8:") {
		t.Fatalf("expected 11d 8h/d path (C8) to be critical over 10d 10h/d (C10) and pass CPT, got %+v", mMix)
	}
}

func TestNIT1111IntermediateUnlinkedMilestonesFailDCMA01(t *testing.T) {
	sched := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tMS\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t8h\t8.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tearly_start_date\tearly_end_date\n" +
		"%R\t1\t1\t1\t1\tM0\tProject Start\tTT_Mile\tTK_NotStart\t0\t0\t0\t2026-11-02 08:00\t2026-11-02 08:00\n" +
		"%R\t2\t1\t1\t1\tA1\tExcavate\tTT_Task\tTK_NotStart\t40\t40\t0\t2026-11-02 08:00\t2026-11-06 17:00\n" +
		"%R\t3\t1\t1\t1\tM_MID1\tDangling Mid Start Mile\tTT_Mile\tTK_NotStart\t0\t0\t0\t2026-11-04 08:00\t2026-11-04 08:00\n" +
		"%R\t4\t1\t1\t1\tM_MID2\tDangling Mid Finish Mile\tTT_FinMile\tTK_NotStart\t0\t0\t0\t2026-11-05 17:00\t2026-11-05 17:00\n" +
		"%R\t5\t1\t1\t1\tMF\tProject Finish\tTT_FinMile\tTK_NotStart\t0\t0\t0\t2026-11-06 17:00\t2026-11-06 17:00\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_FS\t0\n" +
		"%R\t2\t3\t1\t1\tPR_FS\t0\n" + // M_MID1 has pred M0? Wait: no, give M_MID1 NO pred and give it succ MF!
		"%R\t3\t5\t2\t1\tPR_FS\t0\n%E\n"

	// Give M_MID1 no pred (has succ A1), M_MID2 no succ (has pred M0).
	sched = "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tMS\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t8h\t8.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tearly_start_date\tearly_end_date\n" +
		"%R\t1\t1\t1\t1\tM0\tProject Start\tTT_Mile\tTK_NotStart\t0\t0\t0\t2026-11-02 08:00\t2026-11-02 08:00\n" +
		"%R\t2\t1\t1\t1\tA1\tExcavate\tTT_Task\tTK_NotStart\t40\t40\t0\t2026-11-02 08:00\t2026-11-06 17:00\n" +
		"%R\t3\t1\t1\t1\tM_MID1\tDangling Mid Start Mile\tTT_Mile\tTK_NotStart\t0\t0\t0\t2026-11-04 08:00\t2026-11-04 08:00\n" +
		"%R\t4\t1\t1\t1\tM_MID2\tDangling Mid Finish Mile\tTT_FinMile\tTK_NotStart\t0\t0\t0\t2026-11-05 17:00\t2026-11-05 17:00\n" +
		"%R\t5\t1\t1\t1\tMF\tProject Finish\tTT_FinMile\tTK_NotStart\t0\t0\t0\t2026-11-06 17:00\t2026-11-06 17:00\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t2\t1\t1\tPR_FS\t0\n" + // M0 -> A1
		"%R\t2\t2\t3\t1\tPR_FS\t0\n" + // M_MID1 -> A1 (M_MID1 has NO pred!)
		"%R\t3\t4\t1\t1\tPR_FS\t0\n" + // M0 -> M_MID2 (M_MID2 has NO succ!)
		"%R\t4\t5\t2\t1\tPR_FS\t0\n%E\n" // A1 -> MF

	doc, err := xer.Parse([]byte(sched), xer.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rep := Assess(doc, DefaultOptions())
	var m1 Metric
	for _, m := range rep.Metrics {
		if m.ID == "DCMA-01" {
			m1 = m
			break
		}
	}
	if m1.Pass || m1.Numerator != 2 {
		t.Fatalf("expected M_MID1 and M_MID2 to be flagged by DCMA-01 (numerator=2, pass=false), got %+v", m1)
	}
	for _, bad := range []string{"M0", "MF"} {
		for _, off := range m1.OffendingTaskCodes {
			if off == bad {
				t.Fatalf("project start/finish milestone %s should remain exempted: %+v", bad, m1)
			}
		}
	}
}
