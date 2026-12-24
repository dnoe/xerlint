package dcma

import (
	"testing"
	"time"

	"github.com/dnoe/xerlint/pkg/xer"
)

func TestNITCXF_DCMA01DanglingFinishAndTTMileAndDCMA10EmptyRsrc(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	t1 := t0.Add(24 * time.Hour)
	t2 := t1.Add(24 * time.Hour)

	doc := &xer.Document{
		Projects: []xer.Project{{ProjID: "1", ShortName: "P1", ExportFlag: "Y", LastRecalcTime: &t0}},
		Tasks: []xer.Task{
			{TaskID: "M0", ProjID: "1", TaskCode: "M0", TaskType: "TT_Mile", StatusCode: "TK_NotStart", EarlyStartTime: &t0, EarlyEndTime: &t0},
			{TaskID: "A", ProjID: "1", TaskCode: "A", TaskType: "TT_Task", StatusCode: "TK_NotStart", EarlyStartTime: &t0, EarlyEndTime: &t1, TargetDrtnMin: 480},
			{TaskID: "B", ProjID: "1", TaskCode: "B", TaskType: "TT_Task", StatusCode: "TK_NotStart", EarlyStartTime: &t0, EarlyEndTime: &t1, TargetDrtnMin: 480},
			{TaskID: "MF", ProjID: "1", TaskCode: "MF", TaskType: "TT_Mile", StatusCode: "TK_NotStart", EarlyStartTime: &t2, EarlyEndTime: &t2},
		},
		Predecessors: []xer.Predecessor{
			{TaskPredID: "1", PredTaskID: "M0", TaskID: "A", PredType: "PR_FS"},
			// A only has an outgoing SS link to B (dangling finish!).
			{TaskPredID: "2", PredTaskID: "A", TaskID: "B", PredType: "PR_SS"},
			// B connects FS to terminal TT_Mile MF (should be exempt as project finish milestone).
			{TaskPredID: "3", PredTaskID: "B", TaskID: "MF", PredType: "PR_FS"},
		},
		TaskResources: []xer.TaskResource{
			// Role-only placeholder with empty RsrcID should NOT count as resource-loaded.
			{TaskRsrcID: "TR1", TaskID: "A", ProjID: "1", RsrcID: ""},
			{TaskRsrcID: "TR2", TaskID: "B", ProjID: "1", RsrcID: "R1"},
		},
	}

	rep := Assess(doc, DefaultOptions())
	var m1, m10 Metric
	for _, m := range rep.Metrics {
		if m.ID == "DCMA-01" {
			m1 = m
		} else if m.ID == "DCMA-10" {
			m10 = m
		}
	}
	// Only A has an open end (SS-only outgoing link); M0 and MF are exempt start/finish milestones.
	if m1.Numerator != 1 {
		t.Fatalf("expected DCMA-01 numerator=1 (A dangling finish only), got %+v", m1)
	}
	// A has only role-only empty RsrcID, so A is missing a resource assignment.
	if m10.Numerator != 1 {
		t.Fatalf("expected DCMA-10 numerator=1 (role-only TASKRSRC ignored), got %+v", m10)
	}
}
