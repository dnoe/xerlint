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

func TestRedactExtendedFieldsAndEphemeralSalt(t *testing.T) {
	// NIT-577: Leading blank line, ephemeral per-run salt when Salt=="", 12-hex tags, extended tables/cols, multiline TASKMEMO
	raw := "\n\nERMHDR\t22.12\t2026-11-01\tProject\tjdoe\tSENSITIVE_DB\tJane Secret\tUSD\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\tSecret Corp Calendar\t8.0\t\n" +
		"%T\tROLES\n%F\trole_id\trole_short_name\trole_name\trole_descr\n%R\t1\tPM\tSenior Director PM\tExec lead\n" +
		"%T\tRSRC\n%F\trsrc_id\trsrc_name\tphone_num\trsrc_title_name\trsrc_notes\tuser_id\n%R\t7\tBob\t555-0199\tPrincipal VP\tPrivate note\tjdoe\n" +
		"%T\tDOCUMENT\n%F\tdoc_id\tdoc_name\tdoc_short_name\tauthor_name\tpublic_loc\tprivate_loc\n%R\t1\tSecret Spec.pdf\tSPEC\tJane Doe\t/mnt/private/client.pdf\tC:\\Secret\\bid.xlsx\n" +
		"%T\tPROJCOST\n%F\tcost_id\tcost_name\tcost_descr\tpo_number\tvendor_name\ttarget_cost\n%R\t1\tCrane\tConfidential lift scope\tPO-998877\tAcme Cranes\t50000.00\n" +
		"%T\tUDFVALUE\n%F\tudf_type_id\tfk_id\tproj_id\tudf_number\tudf_text\n%R\t1\t1\t1\t98765.43\tSensitive UDF\n" +
		"%T\tTASKMEMO\n%F\tmemo_id\ttask_id\tmemo_type_id\tproj_id\ttask_memo\n%R\t1\t1\t1\t1\tFirst secret line\nContinuation leak line\n" +
		"%E\n"

	out1, sum1, err := RedactXER([]byte(raw), Options{ScrubCosts: true})
	if err != nil {
		t.Fatalf("RedactXER error: %v", err)
	}
	out2, _, err := RedactXER([]byte(raw), Options{ScrubCosts: true})
	if err != nil {
		t.Fatalf("RedactXER error 2: %v", err)
	}
	if !sum1.GeneratedSalt {
		t.Fatal("expected GeneratedSalt=true when Salt empty")
	}
	if string(out1) == string(out2) {
		t.Fatal("expected unique CSPRNG ephemeral salt per run when Salt is omitted")
	}
	red := string(out1)
	for _, secret := range []string{
		"SENSITIVE_DB", "Jane Secret", "Secret Corp Calendar", "Senior Director PM", "Exec lead",
		"555-0199", "Principal VP", "Private note", "Secret Spec.pdf", "/mnt/private/client.pdf",
		"PO-998877", "Confidential lift scope", "98765.43", "50000.00", "First secret line", "Continuation leak line",
	} {
		if strings.Contains(red, secret) {
			t.Fatalf("leaked sensitive field %q in:\n%s", secret, red)
		}
	}
	// Verify >= 12 hex char HMAC tag ("RSRC-XXXXXXXXXXXX")
	if idx := strings.Index(red, "ROLE-"); idx < 0 || len(red[idx+5:]) < 12 {
		t.Fatalf("expected >=12 hex char ROLE tag in %s", red)
	}
}

func TestRedactMultilineRowsAcrossTables(t *testing.T) {
	raw := "ERMHDR\t22.12\t2026-11-01\tProject\tjdoe\tDB\tJane Doe\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\n%R\t1\tPRJ-1\n" +
		"%T\tRSRC\n%F\trsrc_id\trsrc_name\temail_addr\trsrc_notes\n" +
		"%R\t1\tAlice\nSecretLast\talice@secret.invalid\tLine 1 PII\nLine 2 PII\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\ttask_code\ttask_name\n" +
		"%R\t1\t1\tA10\tSecret Task Line 1\nSecret Task Line 2\n" +
		"%T\tUDFVALUE\n%F\tudf_type_id\tfk_id\tproj_id\tudf_text\n" +
		"%R\t1\t1\t1\tSecret UDF Line 1\nSecret UDF Line 2\n" +
		"%T\tPROJCOST\n%F\tcost_id\tproj_id\tcost_name\tcost_descr\n" +
		"%R\t1\t1\tSecret Cost\tCost Descr 1\nCost Descr 2\n" +
		"%E\n"

	redBytes, _, err := RedactXER([]byte(raw), Options{Salt: "ml-salt", ScrubCosts: true, StripPOBS: true})
	if err != nil {
		t.Fatalf("RedactXER multiline failed: %v", err)
	}
	red := string(redBytes)
	for _, leak := range []string{
		"SecretLast", "alice@secret.invalid", "Line 1 PII", "Line 2 PII",
		"Secret Task Line 1", "Secret Task Line 2",
		"Secret UDF Line 1", "Secret UDF Line 2",
		"Secret Cost", "Cost Descr 1", "Cost Descr 2",
	} {
		if strings.Contains(red, leak) {
			t.Fatalf("multiline redaction leaked %q in:\n%s", leak, red)
		}
	}
	doc, err := xer.Parse(redBytes, xer.ParseOptions{})
	if err != nil {
		t.Fatalf("re-parse redacted multiline XER failed: %v", err)
	}
	if doc.HasErrors() {
		t.Fatalf("re-parsed redacted multiline XER has errors: %+v", doc.Diagnostics)
	}
	if len(doc.Resources) != 1 || !strings.HasPrefix(doc.Resources[0].Email, "EMAIL-") {
		t.Fatalf("column alignment broken after RSRC multiline redaction: %+v", doc.Resources)
	}
}
