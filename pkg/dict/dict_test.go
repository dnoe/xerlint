package dict

import "testing"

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
}
