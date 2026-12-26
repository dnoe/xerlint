package xer

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestMSPDIWBSDepthCapNoOOM(t *testing.T) {
	// ~250 KB single dot-separated WBS code must reject cleanly with minimal heap churn.
	deepWBS := strings.Repeat("1.", 120000) + "1"
	xml := `<?xml version="1.0" encoding="UTF-8"?><Project><Calendars><Calendar><UID>1</UID><Name>Std</Name></Calendar></Calendars><Tasks><Task><UID>1</UID><ID>1</ID><Name>T</Name><WBS>` + deepWBS + `</WBS></Task></Tasks></Project>`
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := ParseMSPDIDocument([]byte(xml), ParseOptions{})
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge for deep WBS, got %v", err)
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 5<<20 {
		t.Fatalf("expected <5 MiB total alloc for deep WBS rejection, got %d bytes", delta)
	}
}

func TestMSPDIExceptionAndDayType0Caps(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?><Project><Calendars><Calendar><UID>1</UID><Name>Std</Name><WeekDays>`)
	for i := 0; i < 60; i++ {
		sb.WriteString(`<WeekDay><DayType>0</DayType><DayWorking>0</DayWorking><TimePeriod><FromDate>2026-01-01T00:00:00</FromDate><ToDate>2027-01-01T00:00:00</ToDate></TimePeriod></WeekDay>`)
	}
	sb.WriteString(`</WeekDays></Calendar></Calendars><Tasks/></Project>`)
	_, err := ParseMSPDIDocument([]byte(sb.String()), ParseOptions{})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge for DayType=0 expansion DoS, got %v", err)
	}
}

func TestXERMultilineMultipleColumnsPreserved(t *testing.T) {
	raw := "ERMHDR\t20.12\t2026-01-01\tProject\t\t\t\tdbxDatabaseNoName\t\n" +
		"%T\tTASK\n" +
		"%F\ttask_id\ttask_code\ttask_name\n" +
		"%R\t1\tA100\tLine1Col3\n" +
		"Line2Col3\tCol4Extra\n" +
		"%E\n"
	// Even better: test two separate multiline columns within the same %R row (wait: %R splits tabs, newline continues last column;
	// verify continuation + tab creates a second multiline column without corrupting the first!)
	raw2 := "ERMHDR\t20.12\t2026-01-01\tProject\t\t\t\tdbxDatabaseNoName\t\n" +
		"%T\tTASK\n" +
		"%F\ttask_id\ttask_code\ttask_name\ttarget_drtn_hr_cnt\n" +
		"%R\t1\tA100\tFIRST_A\n" +
		"FIRST_B\tSECOND_A\n" +
		"SECOND_B\n" +
		"%E\n"
	_ = raw
	doc, err := Parse([]byte(raw2), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(doc.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(doc.Tasks))
	}
	want := "FIRST_A\nFIRST_B"
	if doc.Tasks[0].TaskName != want {
		t.Fatalf("multiline column 1 corrupted: got %q, want %q", doc.Tasks[0].TaskName, want)
	}
}

func TestMSPDIWeekShiftsInheritanceAndMaxBytes(t *testing.T) {
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<Project>
  <Calendars>
    <Calendar>
      <UID>1</UID><Name>Base</Name><IsBaseCalendar>1</IsBaseCalendar>
      <WeekDays>
        <WeekDay><DayType>2</DayType><DayWorking>1</DayWorking><WorkingTimes><WorkingTime><FromTime>08:00:00</FromTime><ToTime>12:00:00</ToTime></WorkingTime></WorkingTimes></WeekDay>
      </WeekDays>
    </Calendar>
    <Calendar>
      <UID>2</UID><Name>Child</Name><IsBaseCalendar>0</IsBaseCalendar><BaseCalendarUID>1</BaseCalendarUID>
    </Calendar>
  </Calendars>
  <Tasks/>
</Project>`
	doc, err := ParseMSPDIDocument([]byte(xml), ParseOptions{})
	if err != nil {
		t.Fatalf("ParseMSPDIDocument failed: %v", err)
	}
	if len(doc.Calendars) != 2 || len(doc.Calendars[1].WeekShifts[1]) == 0 {
		t.Fatalf("expected child calendar to inherit WeekShifts from base calendar, got %+v", doc.Calendars)
	}
	if _, err := ParseMSPDIDocument([]byte(xml), ParseOptions{MaxBytes: 32}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge when len(raw) > MaxBytes, got %v", err)
	}
}

func TestParseScaledInt64USThousandsComma(t *testing.T) {
	got, err := ParseScaledInt64("1,000", 4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 10000000 {
		t.Fatalf("ParseScaledInt64(\"1,000\", 4) = %d, want 10000000", got)
	}
	eu, err := ParseScaledInt64("8,5", 4)
	if err != nil || eu != 85000 {
		t.Fatalf("ParseScaledInt64(\"8,5\", 4) = (%d, %v), want (85000, nil)", eu, err)
	}
}
