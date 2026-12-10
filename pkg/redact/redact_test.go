package redact

import (
	"strings"
	"testing"

	"github.com/dnoe/xerlint/pkg/dcma"
	"github.com/dnoe/xerlint/pkg/xer"
)

func TestRedactPreservesDCMAInvariance(t *testing.T) {
	orig := "ERMHDR\t22.12\t2026-11-01\tProject\tjdoe\tACME_PROD\tJane Doe\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tSECRET-TOWER\t2026-11-01 08:00\n" +
		"%T\tPROJWBS\n%F\twbs_id\tproj_id\twbs_short_name\twbs_name\tproj_node_flag\n%R\t10\t1\tSEC\tSecret Hospital Wing\tY\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t5d\t8.0\t\n" +
		"%T\tRSRC\n%F\trsrc_id\trsrc_name\trsrc_short_name\temail_addr\n%R\t7\tAlice Architect\tAA\talice@secret.example\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\ttotal_float_hr_cnt\tearly_start_date\tearly_end_date\tdriving_path_flag\n" +
		"%R\t1\t1\t10\t1\tA100\tPour Secret Foundation\tTT_Task\tTK_NotStart\t80\t80\t0\t2026-11-02 08:00\t2026-11-13 17:00\tY\n" +
		"%R\t2\t1\t10\t1\tA110\tInstall Secret Roof\tTT_Task\tTK_NotStart\t40\t40\t0\t2026-11-16 08:00\t2026-11-20 17:00\tY\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n%R\t1\t2\t1\t1\tPR_FS\t0\n" +
		"%T\tTASKRSRC\n%F\ttaskrsrc_id\ttask_id\tproj_id\trsrc_id\ttarget_cost\tremain_cost\n%R\t1\t1\t1\t7\t125000.00\t125000.00\n" +
		"%T\tPOBS\n%F\tpobs_id\n%R\t1\n%E\n"

	redBytes, sum, err := RedactXER([]byte(orig), Options{Salt: "test-salt", ScrubCosts: true, StripPOBS: true})
	if err != nil {
		t.Fatalf("RedactXER error: %v", err)
	}
	red := string(redBytes)
	for _, secret := range []string{"SECRET-TOWER", "Secret Hospital Wing", "Alice Architect", "alice@secret.example", "Pour Secret Foundation", "125000.00", "ACME_PROD", "Jane Doe", "%T\tPOBS"} {
		if strings.Contains(red, secret) {
			t.Fatalf("redacted output still contains %q", secret)
		}
	}
	if sum.StringsRedacted == 0 || sum.CostsScrubbed == 0 || sum.POBSRowsRemoved != 1 {
		t.Fatalf("unexpected redact summary: %+v", sum)
	}

	doc1, err := xer.Parse([]byte(orig), xer.ParseOptions{StripPOBS: true})
	if err != nil {
		t.Fatalf("Parse orig: %v", err)
	}
	doc2, err := xer.Parse(redBytes, xer.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse redacted: %v", err)
	}

	r1 := dcma.Assess(doc1, dcma.DefaultOptions())
	r2 := dcma.Assess(doc2, dcma.DefaultOptions())
	if r1.ScoreBps != r2.ScoreBps || r1.Grade != r2.Grade || r1.CriticalPathMinutes != r2.CriticalPathMinutes {
		t.Fatalf("DCMA invariance broken: orig=(score=%d grade=%s cpl=%d) red=(score=%d grade=%s cpl=%d)",
			r1.ScoreBps, r1.Grade, r1.CriticalPathMinutes, r2.ScoreBps, r2.Grade, r2.CriticalPathMinutes)
	}
	if len(r1.Metrics) != len(r2.Metrics) {
		t.Fatalf("metric length mismatch")
	}
	for i := range r1.Metrics {
		if r1.Metrics[i].RatioBps != r2.Metrics[i].RatioBps || r1.Metrics[i].IndexE4 != r2.Metrics[i].IndexE4 || r1.Metrics[i].Pass != r2.Metrics[i].Pass {
			t.Fatalf("metric %s changed after redaction: %+v vs %+v", r1.Metrics[i].ID, r1.Metrics[i], r2.Metrics[i])
		}
	}
}
