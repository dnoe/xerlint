package conformance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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

func TestLiveConformanceProfilesDiffConvertAndSkip(t *testing.T) {
	cleanXER, err := EmbeddedTestdata.ReadFile("testdata/valid_p6_r22_clean.xer")
	if err != nil {
		t.Fatal(err)
	}
	cleanMSP, err := EmbeddedTestdata.ReadFile("testdata/valid_mspdi_basic.xml")
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/parse":
			_, _ = w.Write([]byte(`{"schema":"xerhook.schedule/v1"}`))
		case r.Method == http.MethodPost && (r.URL.Path == "/v1/demo/diff" || r.URL.Path == "/v1/diff"):
			_, _ = w.Write([]byte(`{"schema":"xerhook.diff/v1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/convert":
			switch r.URL.Query().Get("to") {
			case "xer":
				_, _ = w.Write(cleanXER)
			case "mspdi":
				_, _ = w.Write(cleanMSP)
			case "json":
				_, _ = w.Write([]byte(`{"schema":"xerhook.schedule/v1"}`))
			default:
				http.Error(w, "bad to", http.StatusBadRequest)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Authenticated diff + convert + parse all execute and pass
	rep, err := Run(context.Background(), Config{
		BaseURL:  srv.URL,
		WebURL:   srv.URL,
		APIKey:   "xer_live_test",
		Profiles: []string{ProfileParse, ProfileDiff, ProfileConvert},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed != 0 || rep.Passed != 6 {
		t.Fatalf("expected 6 passed live diff/convert/parse cases and 0 failed, got %+v", rep)
	}

	// 2. Without APIKey, authenticated cases record explicit "skip" while public_demo_diff runs
	repNoKey, err := Run(context.Background(), Config{
		BaseURL:  srv.URL,
		WebURL:   srv.URL,
		Profiles: []string{"diff,convert,parse"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if repNoKey.Passed != 1 || repNoKey.Skipped != 5 || repNoKey.Failed != 0 {
		t.Fatalf("expected 1 pass (public_demo_diff) + 5 skips without APIKey, got %+v", repNoKey)
	}
	for _, r := range repNoKey.Results {
		if r.Status == "skip" && !strings.Contains(r.Reason, "XERHOOK_API_KEY") {
			t.Fatalf("unexpected skip reason: %+v", r)
		}
	}
}
