package xer

import (
	"testing"
	"time"
)

func FuzzCalendarWorkingMinutes(f *testing.F) {
	f.Add(int64(480), int64(0), int64(10))
	f.Add(int64(1), int64(5), int64(400))
	f.Add(int64(600), int64(-3), int64(30))

	base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, mpd, startOffDays, spanDays int64) {
		if mpd <= 0 || mpd > 1440 {
			mpd = 480
		}
		if startOffDays < -365 || startOffDays > 365 {
			startOffDays = 0
		}
		if spanDays < -400 || spanDays > 400 {
			spanDays = 10
		}
		holidays := make(map[string]bool)
		for i := 0; i < 60; i += 3 {
			holidays[base.AddDate(0, 0, i).Format("2006-01-02")] = true
		}
		cal := Calendar{
			ClndrID:           "1",
			MinutesPerDay:     mpd,
			Workdays:          [7]bool{false, true, true, true, true, true, false},
			ExceptionHolidays: holidays,
		}
		s := base.AddDate(0, 0, int(startOffDays))
		e := s.AddDate(0, 0, int(spanDays))
		_ = cal.WorkingMinutesBetween(s, e)
	})
}
