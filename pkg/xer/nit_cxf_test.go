package xer

import (
	"strings"
	"testing"
)

func hasDiagCode(doc *Document, code string) bool {
	for _, d := range doc.Diagnostics {
		if d.Code == code {
			return true
		}
	}
	return false
}

func TestNITCXF_WBSCycleWithProjNodeFlag(t *testing.T) {
	doc := &Document{
		Projects: []Project{{ProjID: "1", ShortName: "P1"}},
		WBS: []WBS{
			{WBSID: "10", ProjID: "1", ParentWBSID: "20", ProjNode: true, Name: "Root"},
			{WBSID: "20", ProjID: "1", ParentWBSID: "10", ProjNode: false, Name: "Child"},
		},
	}
	ValidateDocument(doc)
	if !hasDiagCode(doc, "ERR_WBS_CYCLE") {
		t.Fatalf("expected ERR_WBS_CYCLE for proj_node_flag=Y cycle, got %+v", doc.Diagnostics)
	}
}

func TestNITCXF_DuplicatePKsCrossProjectWBSAndStatusContradictions(t *testing.T) {
	raw := strings.Join([]string{
		"ERMHDR\t20.12\t2026-12-01\tProject\tADMIN\tDB\tProj\tUSD",
		"%T\tPROJECT",
		"%F\tproj_id\tproj_short_name",
		"%R\t1\tP1",
		"%R\t1\tP1-DUP",
		"%R\t2\tP2",
		"%T\tPROJWBS",
		"%F\twbs_id\tproj_id\tparent_wbs_id\tproj_node_flag\twbs_name",
		"%R\t100\t2\t\tY\tOtherProjWBS",
		"%T\tCALENDAR",
		"%F\tclndr_id\tclndr_name",
		"%R\t1\tStd",
		"%R\t1\tStd-Dup",
		"%T\tRSRC",
		"%F\trsrc_id\trsrc_name",
		"%R\t10\tLabor1",
		"%R\t10\tLabor1-Dup",
		"%T\tTASK",
		"%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\trsrc_id\tact_start_date\tremain_drtn_hr_cnt\tlate_start_date\tlate_end_date",
		"%R\t1\t1\t100\t1\tA100\tNotStartWithActual\tTT_Task\tTK_NotStart\t999\t2026-11-01 08:00\t8\t2026-12-10 08:00\t2026-12-05 17:00",
		"%R\t2\t1\t100\t1\tA200\tCompleteWithRem\tTT_Task\tTK_Complete\t10\t2026-11-01 08:00\t8\t2026-12-01 08:00\t2026-12-05 17:00",
		"%T\tTASKPRED",
		"%F\ttask_pred_id\ttask_id\tpred_task_id\tpred_type",
		"%R\t1\t2\t1\tPR_FS",
		"%R\t1\t2\t1\tPR_FS",
		"%T\tTASKRSRC",
		"%F\ttaskrsrc_id\ttask_id\trsrc_id\ttarget_cost",
		"%R\t1\t1\t10\tnot-a-number",
		"%R\t1\t2\t10\t100.00",
		"%E   ",
	}, "\n")

	doc, err := Parse([]byte(raw), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(doc.TaskResources) != 2 {
		t.Fatalf("expected 2 TASKRSRC rows, got %d", len(doc.TaskResources))
	}
	for _, code := range []string{
		"ERR_DUPLICATE_PROJ_ID",
		"ERR_DUPLICATE_CLNDR_ID",
		"ERR_DUPLICATE_RSRC_ID",
		"ERR_DUPLICATE_TASKPRED_ID",
		"WARN_DUPLICATE_LOGIC_LINK",
		"ERR_DUPLICATE_TASKRSRC_ID",
		"WARN_CROSS_PROJECT_WBS_FK",
		"ERR_ORPHAN_PRIMARY_RSRC_FK",
		"ERR_INVERTED_LATE_DATES",
		"WARN_STATUS_DATE_CONTRADICTION",
		"WARN_COMPLETE_REMAINING_DURATION",
		"WARN_INVALID_NUMBER",
	} {
		if !hasDiagCode(doc, code) {
			t.Errorf("missing expected diagnostic %s; got %+v", code, doc.Diagnostics)
		}
	}
}

func TestNITCXF_TrailingSpacesAfterEOF(t *testing.T) {
	raw := "ERMHDR\t20.12\t2026-12-01\tProject\tADMIN\tDB\tProj\tUSD\n" +
		"%T\tPROJECT\n" +
		"%F\tproj_id\tproj_short_name\n" +
		"%R\t1\tP1\n" +
		"%E   \n"
	doc, err := Parse([]byte(raw), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(doc.Projects) != 1 || doc.Projects[0].ShortName != "P1" {
		t.Fatalf("trailing spaces after %%E corrupted last cell: %+v", doc.Projects)
	}
}

func TestNITCXF_MSPDIExternalMilestoneAndLagRounding(t *testing.T) {
	xmlData := `<?xml version="1.0" encoding="UTF-8"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <Title>Test</Title>
  <Tasks>
    <Task><UID>0</UID><ID>0</ID><Name>Root</Name></Task>
    <Task><UID>1</UID><ID>1</ID><Name>ExtStub</Name><ExternalTask>1</ExternalTask></Task>
    <Task><UID>2</UID><ID>2</ID><Name>PosDurMile</Name><Milestone>1</Milestone><Duration>PT8H0M0S</Duration></Task>
    <Task>
      <UID>3</UID><ID>3</ID><Name>Succ</Name><Duration>PT8H0M0S</Duration>
      <PredecessorLink><PredecessorUID>2</PredecessorUID><Type>1</Type><LinkLag>-5</LinkLag></PredecessorLink>
    </Task>
  </Tasks>
</Project>`
	doc, err := ParseMSPDIDocument([]byte(xmlData), ParseOptions{})
	if err != nil {
		t.Fatalf("ParseXML failed: %v", err)
	}
	if len(doc.Tasks) != 2 {
		t.Fatalf("expected 2 non-external tasks, got %d: %+v", len(doc.Tasks), doc.Tasks)
	}
	if doc.Tasks[0].TaskType != "TT_Task" {
		t.Fatalf("positive-duration Milestone should be TT_Task, got %s", doc.Tasks[0].TaskType)
	}
	if len(doc.Predecessors) != 1 || doc.Predecessors[0].LagMin != -1 {
		t.Fatalf("expected LinkLag -5 to round to -1 min, got %+v", doc.Predecessors)
	}
}
