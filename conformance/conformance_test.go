package conformance

import "testing"

func TestOfflineGoldenSuite(t *testing.T) {
	rep, err := RunOffline(Config{})
	if err != nil {
		t.Fatalf("RunOffline error: %v", err)
	}
	if rep.Passed < 35 {
		t.Fatalf("expected at least 35 passing offline fixtures, got %d", rep.Passed)
	}
	if rep.Failed != 0 {
		for _, r := range rep.Results {
			if r.Status == "fail" {
				t.Errorf("conformance failure [%s]: %s", r.Name, r.Reason)
			}
		}
	}
}
