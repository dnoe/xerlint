package xer

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestCleanXERStreamAnchoredERMHDR(t *testing.T) {
	var out bytes.Buffer
	_, err := CleanXERStream(strings.NewReader("ERMHDRfoo\t20.12\n%E\n"), &out, CleanOptions{StripPOBS: true})
	if !errors.Is(err, ErrUnknownDialect) {
		t.Fatalf("expected ErrUnknownDialect for ERMHDRfoo, got %v", err)
	}

	out.Reset()
	in := "ERMHDR\n%E\n"
	_, err = CleanXERStream(strings.NewReader(in), &out, CleanOptions{StripPOBS: true})
	if err != nil {
		t.Fatalf("expected bare ERMHDR to succeed, got %v", err)
	}
	if out.String() != in {
		t.Fatalf("got %q, want %q", out.String(), in)
	}
}

func TestCleanXERStreamCaseInsensitiveTablesAndTrailingNewline(t *testing.T) {
	in := "ERMHDR\t20.12\t2026-01-01\tProject\n" +
		"%t\tpobs\n" +
		"%f\tpobs_id\n" +
		"%r\t1\n" +
		"%R\t2\n" +
		"%T\tTASK\n" +
		"%F\ttask_id\n" +
		"%R\t10\n" +
		"%t\trisktype\n" +
		"%f\trisk_type_id\n" +
		"%r\t9\n" +
		"%E"
	var out bytes.Buffer
	rep, err := CleanXERStream(strings.NewReader(in), &out, CleanOptions{StripPOBS: true, StripRiskType: true})
	if err != nil {
		t.Fatalf("CleanXERStream failed: %v", err)
	}
	if rep.POBSRowsRemoved != 2 {
		t.Fatalf("POBSRowsRemoved = %d, want 2", rep.POBSRowsRemoved)
	}
	if rep.RiskTypeRowsRemoved != 1 {
		t.Fatalf("RiskTypeRowsRemoved = %d, want 1", rep.RiskTypeRowsRemoved)
	}
	want := "ERMHDR\t20.12\t2026-01-01\tProject\n" +
		"%T\tTASK\n" +
		"%F\ttask_id\n" +
		"%R\t10\n" +
		"%E"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
	if rep.OutputBytes != len(want) {
		t.Fatalf("OutputBytes = %d, want %d", rep.OutputBytes, len(want))
	}
}

func TestExtractSectionBlockAnchored(t *testing.T) {
	// 46350 -> 2026-11-24, 46351 -> 2026-11-25, 46352 -> 2026-11-26
	raw := "(0||MyExceptions(0||0(d|46350)()))(0||ExceptionsFoo(0||0(d|46351)()))(0||Exceptions(0||0(d|46352)()))"
	_, _, holidays, _ := ParseCalendarData(raw, 4800000)
	if len(holidays) != 1 {
		t.Fatalf("expected exactly 1 holiday from real Exceptions section, got %v", holidays)
	}
	wantDate := excelSerialToDate(46352).Format("2006-01-02")
	if !holidays[wantDate] {
		t.Fatalf("expected holiday %s, got %v", wantDate, holidays)
	}

	onlyFake := "(0||MyExceptions(0||0(d|46350)()))(0||ExceptionsFoo(0||0(d|46351)()))"
	if got := extractSectionBlock(onlyFake, "Exceptions"); got != "" {
		t.Fatalf("expected empty section for unanchored Exceptions, got %q", got)
	}
}
