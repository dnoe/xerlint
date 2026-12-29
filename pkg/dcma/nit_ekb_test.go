package dcma

import (
	"math"
	"testing"
	"time"

	"github.com/dnoe/xerlint/pkg/xer"
)

func TestDCMASaturatingMathExtremeLagsAndCPLI(t *testing.T) {
	dd := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	huge := int64(math.MaxInt64 / 2)
	for _, predType := range []string{"PR_FS", "PR_SS", "PR_FF", "PR_SF"} {
		t.Run(predType, func(t *testing.T) {
			doc := &xer.Document{
				Projects: []xer.Project{{ProjID: "1", LastRecalcTime: &dd}},
				Calendars: []xer.Calendar{{
					ClndrID:       "1",
					ProjID:        "1",
					IsDefault:     true,
					MinutesPerDay: 480,
					Workdays:      [7]bool{true, true, true, true, true, true, true},
				}},
				Tasks: []xer.Task{
					{
						TaskID:        "1",
						ProjID:        "1",
						ClndrID:       "1",
						TaskCode:      "A",
						TaskType:      "TT_Task",
						StatusCode:    "TK_NotStart",
						TargetDrtnMin: huge,
						RemainDrtnMin: huge,
						HasTotalFloat: true,
						TotalFloatMin: huge,
					},
					{
						TaskID:        "2",
						ProjID:        "1",
						ClndrID:       "1",
						TaskCode:      "B",
						TaskType:      "TT_Task",
						StatusCode:    "TK_NotStart",
						TargetDrtnMin: huge,
						RemainDrtnMin: huge,
						HasTotalFloat: true,
						TotalFloatMin: huge,
					},
				},
				Predecessors: []xer.Predecessor{
					{
						TaskID:     "2",
						PredTaskID: "1",
						PredType:   predType,
						LagMin:     huge,
					},
				},
			}
			rep := Assess(doc, DefaultOptions())
			for _, m := range rep.Metrics {
				if m.ID == "DCMA-13" {
					if m.Numerator < 0 {
						t.Fatalf("DCMA-13 numerator overflowed negative: %d", m.Numerator)
					}
					if m.Numerator != math.MaxInt64 && m.Denominator == math.MaxInt64 && rep.ProjectFloatMinutes > 0 {
						t.Fatalf("expected saturated DCMA-13 numerator, got %d (denom=%d float=%d)", m.Numerator, m.Denominator, rep.ProjectFloatMinutes)
					}
				}
			}
		})
	}
}
