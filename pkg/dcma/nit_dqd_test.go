package dcma

import (
	"math"
	"testing"
	"time"

	"github.com/dnoe/xerlint/pkg/xer"
)

func TestDCMAMinuteCalendarExtremeDurationSaturates(t *testing.T) {
	dd := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	doc := &xer.Document{
		Projects: []xer.Project{{ProjID: "1", LastRecalcTime: &dd}},
		Calendars: []xer.Calendar{{
			ClndrID:       "1",
			ProjID:        "1",
			IsDefault:     true,
			MinutesPerDay: 1,
			Workdays:      [7]bool{true, true, true, true, true, true, true},
		}},
		Tasks: []xer.Task{{
			TaskID:        "1",
			ProjID:        "1",
			ClndrID:       "1",
			TaskCode:      "T1",
			TaskType:      "TT_Task",
			StatusCode:    "TK_NotStart",
			TargetDrtnMin: math.MaxInt64 / 2,
			RemainDrtnMin: math.MaxInt64 / 2,
			HasTotalFloat: true,
			TotalFloatMin: math.MaxInt64 / 2,
		}},
	}
	rep := Assess(doc, DefaultOptions())
	if rep.CriticalPathMinutes < 0 {
		t.Fatalf("expected non-negative saturated CriticalPathMinutes, got %d", rep.CriticalPathMinutes)
	}
}

func TestDCMACPTIncludesSNETConstrainedStartTask(t *testing.T) {
	dd := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	snet := dd.AddDate(0, 0, 10)
	doc := &xer.Document{
		Projects: []xer.Project{{ProjID: "1", LastRecalcTime: &dd}},
		Calendars: []xer.Calendar{{
			ClndrID:       "1",
			ProjID:        "1",
			IsDefault:     true,
			MinutesPerDay: 480,
			Workdays:      [7]bool{false, true, true, true, true, true, false},
		}},
		Tasks: []xer.Task{
			{
				TaskID:         "1",
				ProjID:         "1",
				ClndrID:        "1",
				TaskCode:       "SNET1",
				TaskType:       "TT_Task",
				StatusCode:     "TK_NotStart",
				RemainDrtnMin:  480 * 5,
				TargetDrtnMin:  480 * 5,
				ConstraintType: "CS_SNET",
				ConstraintDate: snet.Format("2006-01-02 15:04"),
			},
		},
	}
	rep := Assess(doc, DefaultOptions())
	for _, m := range rep.Metrics {
		if m.ID == "DCMA-12" && !m.Pass {
			t.Fatalf("expected CS_SNET task to be included in CPT and pass, got %+v", m)
		}
	}
}
