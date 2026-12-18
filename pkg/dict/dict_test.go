package dict

import (
	"strings"
	"testing"
)

func TestLookup(t *testing.T) {
	if got := Lookup("POBS"); len(got) == 0 || got[0].Code != "POBS" {
		t.Fatalf("expected POBS exact match, got %+v", got)
	}
	if got := Lookup("CS_MSO"); len(got) == 0 || got[0].Code != "CS_MSO" {
		t.Fatalf("expected CS_MSO match, got %+v", got)
	}
	if got := Lookup("DCMA-12"); len(got) == 0 || got[0].Code != "DCMA-12" {
		t.Fatalf("expected DCMA-12 match, got %+v", got)
	}

	for _, hard := range []string{"CS_MSO", "CS_MFO", "CS_MANDSTART", "CS_MANDFIN", "CS_MEO", "CS_MSOB", "CS_MEOB", "CS_SNLT", "CS_FNLT"} {
		got := Lookup(hard)
		if len(got) == 0 || got[0].Code != hard || !strings.Contains(got[0].Title, "(Hard)") || !strings.Contains(got[0].Impact, "DCMA-05") {
			t.Fatalf("expected %s documented as Hard counting against DCMA-05, got %+v", hard, got)
		}
	}
	for _, soft := range []string{"CS_ALAP", "CS_MSOA", "CS_MEOA", "CS_SNET", "CS_FNET"} {
		got := Lookup(soft)
		if len(got) == 0 || got[0].Code != soft || !strings.Contains(got[0].Title, "(Soft)") || strings.Contains(got[0].Impact, "DCMA-05") {
			t.Fatalf("expected %s documented as Soft without DCMA-05 impact, got %+v", soft, got)
		}
	}
	m1 := Lookup("DCMA-01")
	if len(m1) == 0 || !strings.Contains(m1[0].Description, "one project start milestone") {
		t.Fatalf("expected DCMA-01 description aligned with single start/finish milestone rule, got %+v", m1)
	}
}
