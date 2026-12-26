package dcma

import (
	"testing"
	"time"

	"github.com/dnoe/xerlint/pkg/xer"
)

func FuzzDCMAConstraintsAndOverflow(f *testing.F) {
	f.Add(int64(1), int64(4800), int64(100), int64(0), uint8(0))
	f.Add(int64(480), int64(1<<50), int64(1<<40), int64(-480), uint8(3))
	f.Add(int64(1), int64(1<<60), int64(1<<55), int64(1<<50), uint8(7))

	constraints := []string{"", "CS_SNET", "CS_MSO", "CS_MFO", "CS_MANDSTART", "CS_MANDFIN", "CS_FNLT", "CS_ALAP"}
	dd := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)

	f.Fuzz(func(t *testing.T, mpd, dur, tf, lag int64, cIdx uint8) {
		if mpd <= 0 {
			mpd = 1
		}
		if dur < 0 {
			dur = 0
		}
		doc := &xer.Document{
			Projects: []xer.Project{{ProjID: "1", LastRecalcTime: &dd}},
			Calendars: []xer.Calendar{{
				ClndrID:       "1",
				ProjID:        "1",
				IsDefault:     true,
				MinutesPerDay: mpd,
				Workdays:      [7]bool{false, true, true, true, true, true, false},
			}},
			Tasks: []xer.Task{
				{
					TaskID:         "1",
					ProjID:         "1",
					ClndrID:        "1",
					TaskCode:       "A",
					TaskType:       "TT_Task",
					StatusCode:     "TK_NotStart",
					TargetDrtnMin:  dur,
					RemainDrtnMin:  dur,
					HasTotalFloat:  true,
					TotalFloatMin:  tf,
					ConstraintType: constraints[int(cIdx)%len(constraints)],
					ConstraintDate: "2026-01-15 08:00",
				},
				{
					TaskID:        "2",
					ProjID:        "1",
					ClndrID:       "1",
					TaskCode:      "B",
					TaskType:      "TT_Task",
					StatusCode:    "TK_NotStart",
					TargetDrtnMin: 480,
					RemainDrtnMin: 480,
				},
			},
			Predecessors: []xer.Predecessor{
				{TaskPredID: "1", PredTaskID: "1", TaskID: "2", PredType: "PR_FS", LagMin: lag},
			},
		}
		rep := Assess(doc, DefaultOptions())
		if rep.CriticalPathMinutes < 0 {
			t.Fatalf("negative CriticalPathMinutes: %d", rep.CriticalPathMinutes)
		}
	})
}
