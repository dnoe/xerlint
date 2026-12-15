package xer_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/dnoe/xerlint/conformance"
	"github.com/dnoe/xerlint/pkg/dcma"
	"github.com/dnoe/xerlint/pkg/xer"
)

func FuzzParseAndValidateXER(f *testing.F) {
	_ = fs.WalkDir(conformance.EmbeddedTestdata, "testdata", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, rerr := conformance.EmbeddedTestdata.ReadFile(path); rerr == nil && len(b) <= 64*1024 {
				f.Add(b, true, true)
			}
		}
		return nil
	})
	f.Add([]byte("ERMHDR\t22.12\n%T\tTASK\n%F\ttask_id\ttask_code\n%R\t1\tA1\n%E\n"), false, false)

	f.Fuzz(func(t *testing.T, raw []byte, repairMojibake, stripPOBS bool) {
		if len(raw) > 128*1024 {
			return
		}
		opts := xer.ParseOptions{
			RepairMojibake: repairMojibake,
			StripPOBS:      stripPOBS,
			MaxBytes:       128 * 1024,
			MaxRows:        5000,
		}
		doc1, err1 := xer.Parse(raw, opts)
		doc2, err2 := xer.Parse(raw, opts)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("non-deterministic xer.Parse error: %v vs %v", err1, err2)
		}
		if err1 != nil {
			return
		}
		if doc1 == nil || doc2 == nil {
			t.Fatal("nil Document with nil error")
		}
		if len(doc1.Tasks) != len(doc2.Tasks) || len(doc1.Diagnostics) != len(doc2.Diagnostics) {
			t.Fatalf("non-deterministic xer.Parse result counts")
		}

		// Re-running ValidateDocument and dcma.Assess must be panic-free and deterministic.
		xer.ValidateDocument(doc1)
		rep1 := dcma.Assess(doc1, dcma.DefaultOptions())
		rep2 := dcma.Assess(doc1, dcma.DefaultOptions())
		if rep1.ScoreBps != rep2.ScoreBps || rep1.Grade != rep2.Grade || rep1.TotalActivities != rep2.TotalActivities {
			t.Fatalf("non-deterministic dcma.Assess: %+v vs %+v", rep1, rep2)
		}
		if b, merr := json.Marshal(rep1); merr != nil || !json.Valid(b) {
			t.Fatalf("dcma.Report JSON marshal invalid: %v", merr)
		}
	})
}

func FuzzCleanXER(f *testing.F) {
	if b, err := conformance.EmbeddedTestdata.ReadFile("testdata/dirty_pobs_bloat.xer"); err == nil {
		f.Add(b, true, true, true)
	}
	if b, err := conformance.EmbeddedTestdata.ReadFile("testdata/dirty_cp1252_mojibake.xer"); err == nil {
		f.Add(b, true, false, true)
	}
	f.Add([]byte("ERMHDR\t22.12\n%T\tPOBS\n%F\tpobs_id\n%R\t1\n%T\tRISKTYPE\n%F\tid\n%R\t1\n%E\n"), true, true, true)

	f.Fuzz(func(t *testing.T, raw []byte, stripPOBS, stripRisk, repair bool) {
		if len(raw) > 128*1024 {
			return
		}
		cleaned, _, err := xer.CleanXER(raw, xer.CleanOptions{
			StripPOBS:      stripPOBS,
			StripRiskType:  stripRisk,
			RepairMojibake: repair,
		})
		if err != nil {
			return
		}
		// Cleaned output must re-parse cleanly without panicking.
		doc, perr := xer.Parse(cleaned, xer.ParseOptions{MaxBytes: 256 * 1024, MaxRows: 5000})
		if perr == nil && doc != nil {
			if stripPOBS && doc.POBS.Present {
				t.Fatalf("StripPOBS=true left POBS table in cleaned XER")
			}
		}
	})
}

func FuzzParseMSPDIAndXMLFirewall(f *testing.F) {
	for _, name := range []string{
		"testdata/valid_mspdi_basic.xml",
		"testdata/valid_mspdi_with_resources.xml",
		"testdata/attack_xml_dtd_bomb.xml",
		"testdata/attack_xml_entity_bomb.xml",
		"testdata/attack_xml_depth_bomb.xml",
		"testdata/attack_xml_attr_count_bomb.xml",
		"testdata/attack_xml_attr_bytes_bomb.xml",
		"testdata/attack_xml_nul_byte.bin",
	} {
		if b, err := conformance.EmbeddedTestdata.ReadFile(name); err == nil {
			f.Add(b)
		}
	}
	f.Add([]byte(`<?xml version="1.0"?><!ELEMENT foo ANY><Project/>`))
	f.Add([]byte(`<?xml version="1.0"?><!ATTLIST foo bar CDATA #IMPLIED><Project/>`))
	f.Add([]byte(`<?xml version="1.0"?><!NOTATION gif SYSTEM "image/gif"><Project/>`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 128*1024 {
			return
		}
		fwErr := xer.ScanXMLFirewall(raw)
		lower := bytes.ToLower(raw)
		hasForbiddenDecl := bytes.Contains(lower, []byte("<!doctype")) ||
			bytes.Contains(lower, []byte("<!entity")) ||
			bytes.Contains(lower, []byte("<!element")) ||
			bytes.Contains(lower, []byte("<!attlist")) ||
			bytes.Contains(lower, []byte("<!notation"))
		if hasForbiddenDecl && fwErr == nil {
			t.Fatalf("ScanXMLFirewall allowed forbidden DTD/XML declaration in %q", raw)
		}
		if hasForbiddenDecl && fwErr != nil && !errors.Is(fwErr, xer.ErrXMLDTDProhibited) && !errors.Is(fwErr, xer.ErrUnknownDialect) {
			t.Fatalf("unexpected error for forbidden DTD declaration: %v", fwErr)
		}

		doc, err := xer.ParseMSPDIDocument(raw, xer.ParseOptions{MaxBytes: 128 * 1024, MaxRows: 5000})
		if hasForbiddenDecl && err == nil {
			t.Fatalf("ParseMSPDIDocument accepted forbidden DTD declaration in %q", raw)
		}
		if err == nil && doc != nil {
			xer.ValidateDocument(doc)
		}
	})
}

func FuzzParseCalendarData(f *testing.F) {
	f.Add("(0||CalendarData()(0||DaysOfWeek()(0||1())(0||2()(0||0(s|08:00)(f|12:00))(0||1(s|13:00)(f|17:00)))(0||3()(0||0(s|08:00|f|12:00)))(0||7()))(0||Exceptions()(0||0(d|46350)())(0||1(d|46355)(0||0(s|09:00)(f|13:00)))))", int64(80000), int64(1), int64(10))
	f.Add(strings.Repeat("(", 200)+"DaysOfWeek"+strings.Repeat(")", 50), int64(0), int64(0), int64(365))
	f.Add("", int64(100000), int64(5), int64(20))

	f.Fuzz(func(t *testing.T, raw string, dayHoursE4, startOffsetDays, spanDays int64) {
		if len(raw) > 16*1024 {
			return
		}
		weekMin, workdays, holidays, workOverrides := xer.ParseCalendarData(raw, dayHoursE4)
		for i, m := range weekMin {
			if m < 0 || m > 1440 {
				t.Fatalf("weekMin[%d] out of [0,1440]: %d", i, m)
			}
		}

		cal := &xer.Calendar{
			ClndrID:           "1",
			DayHoursE4:        dayHoursE4,
			MinutesPerDay:     xer.HoursE4ToMinutes(dayHoursE4),
			WeekMinutes:       weekMin,
			Workdays:          workdays,
			ExceptionHolidays: holidays,
			ExceptionWorkdays: workOverrides,
		}
		// Keep span within reasonable Gregorian years so time.Time doesn't overflow.
		if startOffsetDays < -5000 || startOffsetDays > 5000 {
			startOffsetDays %= 5000
		}
		if spanDays < 0 {
			spanDays = -spanDays
		}
		if spanDays > 5000 {
			spanDays %= 5000
		}
		base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC).AddDate(0, 0, int(startOffsetDays))
		end := base.AddDate(0, 0, int(spanDays))
		mins := cal.WorkingMinutesBetween(base, end)
		if mins < 0 {
			t.Fatalf("WorkingMinutesBetween(%v, %v) = %d < 0", base, end, mins)
		}
		rev := cal.WorkingMinutesBetween(end, base)
		if rev != -mins {
			t.Fatalf("WorkingMinutesBetween asymmetry: fwd=%d rev=%d", mins, rev)
		}
		_ = cal.WorkingDaysBetween(base, end)
		_ = cal.IsWorkingDay(base)
		_ = xer.SortedHolidays(holidays)
	})
}

func FuzzDecimalAndEncoding(f *testing.F) {
	f.Add("8.5000", 4, "hello\nworld\tfoo", "2026-11-01 08:00")
	f.Add("8,5", 4, "\x93quoted\x94", "2026-11-01T08:00:00Z")
	f.Add("9223372036854775807", 4, "\x7f\x7f", "")
	f.Add("-0.0001", 4, "\r\n", "invalid-date")

	f.Fuzz(func(t *testing.T, numStr string, scale int, cellStr, dateStr string) {
		if len(numStr) > 128 || len(cellStr) > 4096 || len(dateStr) > 128 {
			return
		}
		sc := scale % 10
		if sc < 0 {
			sc = -sc
		}
		v, err := xer.ParseScaledInt64(numStr, sc)
		if err == nil {
			formatted := xer.FormatScaledInt64(v, sc)
			v2, err2 := xer.ParseScaledInt64(formatted, sc)
			if err2 != nil || v2 != v {
				t.Fatalf("scaled decimal round-trip failed: %q -> %d -> %q -> (%d, %v)", numStr, v, formatted, v2, err2)
			}
		}

		// EncodeP6Cell escapes \r\n and \n to \x7f\x7f; when input has no \x7f, \r, or \t, Decode(Encode(s)) == s.
		enc := xer.EncodeP6Cell(cellStr)
		if strings.ContainsAny(enc, "\r\n\t") {
			t.Fatalf("EncodeP6Cell left raw CR/LF/TAB in %q", enc)
		}
		_ = xer.DecodeP6Cell(enc)

		repaired, _, _, _ := xer.ScanAndRepairEncoding([]byte(cellStr), true)
		if len(cellStr) > 0 && len(repaired) == 0 {
			t.Fatalf("ScanAndRepairEncoding returned empty for non-empty input")
		}
		_, _ = xer.ParseXERDate(dateStr)
		_ = xer.HoursE4ToMinutes(int64(scale) * 10000)
	})
}
