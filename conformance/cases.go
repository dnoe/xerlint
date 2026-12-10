package conformance

import "github.com/dnoe/xerlint/pkg/xer"

type offlineCase struct {
	Name          string
	Fixture       string
	Opts          xer.ParseOptions
	WantParseErr  bool
	WantDTDBlock  bool
	WantHasErrs   bool
	WantDiagCodes []string
	WantDCMAGrade string
	WantFailDCMA  string
	TestCleanPOBS bool
	TestRedact    bool
}

var offlineCases = []offlineCase{
	{Name: "valid_p6_r22_clean", Fixture: "testdata/valid_p6_r22_clean.xer", WantDCMAGrade: "A", TestRedact: true},
	{Name: "valid_p6_r8_legacy", Fixture: "testdata/valid_p6_r8_legacy.xer", WantDCMAGrade: "A"},
	{Name: "valid_p6_r24_resource_loaded", Fixture: "testdata/valid_p6_r24_resource_loaded.xer", WantDCMAGrade: "A", TestRedact: true},
	{Name: "valid_p6_utf8_bom", Fixture: "testdata/valid_p6_utf8_bom.xer", WantDCMAGrade: "A"},
	{Name: "valid_p6_escaped_newlines", Fixture: "testdata/valid_p6_escaped_newlines.xer", WantDCMAGrade: "A"},
	{Name: "dirty_pobs_bloat_detected", Fixture: "testdata/dirty_pobs_bloat.xer", WantDiagCodes: []string{"WARN_POBS_BLOAT"}, TestCleanPOBS: true},
	{Name: "dirty_pobs_bloat_repaired", Fixture: "testdata/dirty_pobs_bloat.xer", Opts: xer.ParseOptions{StripPOBS: true}, WantDCMAGrade: "A"},
	{Name: "dirty_cp1252_mojibake_detected", Fixture: "testdata/dirty_cp1252_mojibake.xer", WantDiagCodes: []string{"WARN_CP1252_ENCODING"}},
	{Name: "dirty_cp1252_mojibake_repaired", Fixture: "testdata/dirty_cp1252_mojibake.xer", Opts: xer.ParseOptions{RepairMojibake: true}, WantDCMAGrade: "A"},
	{Name: "dirty_missing_eof", Fixture: "testdata/dirty_missing_eof.xer", WantDiagCodes: []string{"WARN_XER_MISSING_EOF"}},
	{Name: "invalid_no_ermhdr", Fixture: "testdata/invalid_no_ermhdr.xer", WantParseErr: true},
	{Name: "invalid_row_before_fields", Fixture: "testdata/invalid_row_before_fields.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_XER_ROW_BEFORE_FIELDS"}},
	{Name: "invalid_column_mismatch", Fixture: "testdata/invalid_column_mismatch.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_XER_COLUMN_MISMATCH"}},
	{Name: "invalid_orphan_wbs_fk", Fixture: "testdata/invalid_orphan_wbs_fk.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_ORPHAN_WBS_FK"}},
	{Name: "invalid_orphan_calendar_fk", Fixture: "testdata/invalid_orphan_calendar_fk.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_ORPHAN_CALENDAR_FK"}},
	{Name: "invalid_orphan_taskpred_fk", Fixture: "testdata/invalid_orphan_taskpred_fk.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_ORPHAN_TASKPRED_FK"}},
	{Name: "invalid_logic_cycle", Fixture: "testdata/invalid_logic_cycle.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_LOGIC_CYCLE"}},
	{Name: "invalid_duplicate_task_code", Fixture: "testdata/invalid_duplicate_task_code.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_DUPLICATE_TASK_CODE"}},
	{Name: "invalid_actual_after_data_date", Fixture: "testdata/invalid_actual_after_data_date.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_ACTUAL_AFTER_DATA_DATE"}},
	{Name: "invalid_scientific_float", Fixture: "testdata/invalid_scientific_float.xer", WantHasErrs: true, WantDiagCodes: []string{"ERR_INVALID_NUMBER"}},
	{Name: "dcma_open_ends_fail", Fixture: "testdata/dcma_open_ends_fail.xer", WantFailDCMA: "DCMA-01"},
	{Name: "dcma_leads_fail", Fixture: "testdata/dcma_leads_fail.xer", WantFailDCMA: "DCMA-02"},
	{Name: "dcma_sf_relationship", Fixture: "testdata/dcma_sf_relationship.xer", WantFailDCMA: "DCMA-04"},
	{Name: "dcma_hard_constraints_fail", Fixture: "testdata/dcma_hard_constraints_fail.xer", WantFailDCMA: "DCMA-05"},
	{Name: "dcma_high_float_fail", Fixture: "testdata/dcma_high_float_fail.xer", WantFailDCMA: "DCMA-06"},
	{Name: "dcma_negative_float_fail", Fixture: "testdata/dcma_negative_float_fail.xer", WantFailDCMA: "DCMA-07"},
	{Name: "dcma_high_duration_fail", Fixture: "testdata/dcma_high_duration_fail.xer", WantFailDCMA: "DCMA-08"},
	{Name: "dcma_forecast_before_data_date", Fixture: "testdata/dcma_forecast_before_data_date.xer", WantFailDCMA: "DCMA-09"},
	{Name: "valid_mspdi_basic", Fixture: "testdata/valid_mspdi_basic.xml", WantDCMAGrade: "A"},
	{Name: "valid_mspdi_with_resources", Fixture: "testdata/valid_mspdi_with_resources.xml"},
	{Name: "attack_xml_dtd_bomb", Fixture: "testdata/attack_xml_dtd_bomb.xml", WantParseErr: true, WantDTDBlock: true},
	{Name: "attack_xml_entity_bomb", Fixture: "testdata/attack_xml_entity_bomb.xml", WantParseErr: true, WantDTDBlock: true},
	{Name: "attack_xml_depth_bomb", Fixture: "testdata/attack_xml_depth_bomb.xml", WantHasErrs: true, WantDiagCodes: []string{"ERR_XML_DEPTH_EXCEEDED"}},
	{Name: "attack_xml_attr_count_bomb", Fixture: "testdata/attack_xml_attr_count_bomb.xml", WantHasErrs: true, WantDiagCodes: []string{"ERR_XML_ATTR_LIMIT"}},
	{Name: "attack_xml_attr_bytes_bomb", Fixture: "testdata/attack_xml_attr_bytes_bomb.xml", WantHasErrs: true, WantDiagCodes: []string{"ERR_XML_ATTR_LIMIT"}},
	{Name: "attack_xml_nul_byte", Fixture: "testdata/attack_xml_nul_byte.bin", WantParseErr: true},
	{Name: "attack_xml_utf16_le_bom", Fixture: "testdata/attack_xml_utf16_le_bom.bin", WantParseErr: true},
	{Name: "attack_xml_utf16_be_bom", Fixture: "testdata/attack_xml_utf16_be_bom.bin", WantParseErr: true},
	{Name: "invalid_html_payload", Fixture: "testdata/invalid_html_payload.html", WantParseErr: true, WantDTDBlock: true},
	{Name: "invalid_xml_unknown_root", Fixture: "testdata/invalid_xml_unknown_root.xml", WantParseErr: true},
}
