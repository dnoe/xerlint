package dcma

import (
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
