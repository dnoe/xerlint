package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dnoe/xerlint/pkg/dcma"
	"github.com/dnoe/xerlint/pkg/redact"
	"github.com/dnoe/xerlint/pkg/xer"
)

func resolveProfiles(cfg Config) ([]string, error) {
	raw := cfg.Profiles
	if len(raw) == 0 {
		if strings.TrimSpace(cfg.APIKey) != "" {
			raw = []string{ProfileAll}
		} else {
			raw = []string{ProfilePublic}
		}
	}
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, item := range raw {
		for _, tok := range strings.Split(item, ",") {
			p := strings.ToLower(strings.TrimSpace(tok))
			switch p {
			case "":
			case ProfilePublic, ProfileParse, ProfileDiff, ProfileConvert:
				add(p)
			case ProfileAll:
				add(ProfilePublic)
				add(ProfileParse)
				add(ProfileDiff)
				add(ProfileConvert)
			default:
				return nil, fmt.Errorf("unknown conformance profile %q", p)
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no conformance profiles selected")
	}
	return out, nil
}

func matchesFilter(filter, name string) bool {
	if strings.TrimSpace(filter) == "" {
		return true
	}
	return strings.Contains(strings.ToLower(name), strings.ToLower(strings.TrimSpace(filter)))
}

// RunOffline executes all embedded golden conformance fixtures against pkg/xer, pkg/dcma, and pkg/redact.
func RunOffline(cfg Config) (*SuiteReport, error) {
	rep := &SuiteReport{
		BaseURL:   "offline",
		WebURL:    "offline",
		Profiles:  []string{"offline"},
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	for _, tc := range offlineCases {
		if !matchesFilter(cfg.Filter, tc.Name) {
			continue
		}
		start := time.Now()
		cr := CaseResult{Name: tc.Name, Profile: "offline"}
		raw, err := EmbeddedTestdata.ReadFile(tc.Fixture)
		if err != nil {
			cr.Status = "fail"
			cr.Reason = fmt.Sprintf("read %s: %v", tc.Fixture, err)
		} else if evalErr := evalOfflineCase(tc, raw); evalErr != nil {
			cr.Status = "fail"
			cr.Reason = evalErr.Error()
		} else {
			cr.Status = "pass"
		}
		cr.DurationMs = time.Since(start).Milliseconds()
		rep.Results = append(rep.Results, cr)
		if cr.Status == "pass" {
			rep.Passed++
		} else {
			rep.Failed++
		}
	}
	return rep, nil
}

func evalOfflineCase(tc offlineCase, raw []byte) error {
	doc, err := xer.Parse(raw, tc.Opts)
	if tc.WantParseErr {
		if err == nil {
			return fmt.Errorf("expected parse error, got nil")
		}
		if tc.WantDTDBlock && !errors.Is(err, xer.ErrXMLDTDProhibited) {
			return fmt.Errorf("expected ErrXMLDTDProhibited, got %v", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("unexpected parse error: %v", err)
	}
	if tc.WantHasErrs && !doc.HasErrors() {
		return fmt.Errorf("expected document diagnostics errors, got %+v", doc.Diagnostics)
	}
	if !tc.WantHasErrs && doc.HasErrors() {
		return fmt.Errorf("unexpected document errors: %+v", doc.Diagnostics)
	}
	for _, wantCode := range tc.WantDiagCodes {
		found := false
		for _, d := range doc.Diagnostics {
			if d.Code == wantCode {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("missing expected diagnostic code %s (got %+v)", wantCode, doc.Diagnostics)
		}
	}

	rep := dcma.Assess(doc, dcma.DefaultOptions())
	if tc.WantDCMAGrade != "" && rep.Grade != tc.WantDCMAGrade {
		return fmt.Errorf("expected DCMA grade %s, got %s (score=%d)", tc.WantDCMAGrade, rep.Grade, rep.ScoreBps)
	}
	if tc.WantFailDCMA != "" {
		matched := false
		for _, m := range rep.Metrics {
			if m.ID == tc.WantFailDCMA {
				if m.Pass {
					return fmt.Errorf("expected %s to fail, but it passed (%s)", tc.WantFailDCMA, m.Summary)
				}
				matched = true
			}
		}
		if !matched {
			return fmt.Errorf("DCMA metric %s not found", tc.WantFailDCMA)
		}
	}

	if tc.TestCleanPOBS {
		cleaned, cleanRep, cErr := xer.CleanXER(raw, xer.CleanOptions{StripPOBS: true})
		if cErr != nil {
			return fmt.Errorf("CleanXER failed: %v", cErr)
		}
		if cleanRep.POBSRowsRemoved == 0 || bytes.Contains(cleaned, []byte("%T\tPOBS")) {
			return fmt.Errorf("CleanXER did not strip POBS rows")
		}
	}

	if tc.TestRedact {
		redBytes, _, rErr := redact.RedactXER(raw, redact.Options{Salt: "conform-salt", ScrubCosts: true, StripPOBS: true})
		if rErr != nil {
			return fmt.Errorf("RedactXER failed: %v", rErr)
		}
		redDoc, pErr := xer.Parse(redBytes, xer.ParseOptions{})
		if pErr != nil {
			return fmt.Errorf("re-parse redacted failed: %v", pErr)
		}
		redRep := dcma.Assess(redDoc, dcma.DefaultOptions())
		if redRep.ScoreBps != rep.ScoreBps || redRep.Grade != rep.Grade {
			return fmt.Errorf("redaction altered DCMA grade/score: %s/%d -> %s/%d", rep.Grade, rep.ScoreBps, redRep.Grade, redRep.ScoreBps)
		}
	}
	return nil
}

// Run executes conformance checks against a live XerHook server (and public workbench/health routes).
func Run(ctx context.Context, cfg Config) (*SuiteReport, error) {
	profiles, err := resolveProfiles(cfg)
	if err != nil {
		return nil, err
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.xerhook.dev"
	}
	webURL := strings.TrimRight(strings.TrimSpace(cfg.WebURL), "/")
	if webURL == "" {
		webURL = baseURL
	}
	cli := cfg.HTTPClient
	if cli == nil {
		cli = &http.Client{Timeout: 20 * time.Second}
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = "xerconform/0.1"
	}

	rep := &SuiteReport{
		BaseURL:   baseURL,
		WebURL:    webURL,
		Profiles:  profiles,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}

	has := func(p string) bool {
		for _, item := range profiles {
			if item == p {
				return true
			}
		}
		return false
	}

	record := func(name, prof, status, reason string, dur time.Duration, units int64) {
		cr := CaseResult{
			Name:        name,
			Profile:     prof,
			Status:      status,
			Reason:      reason,
			DurationMs:  dur.Milliseconds(),
			UnitsBilled: units,
		}
		rep.Results = append(rep.Results, cr)
		rep.TotalUnitsBilled += units
		switch status {
		case "pass":
			rep.Passed++
		case "fail":
			rep.Failed++
		case "skip":
			rep.Skipped++
		}
	}

	doReq := func(method, targetURL, contentType string, body []byte, bearer string) (int, []byte, error) {
		req, rErr := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(body))
		if rErr != nil {
			return 0, nil, rErr
		}
		req.Header.Set("User-Agent", ua)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, dErr := cli.Do(req)
		if dErr != nil {
			return 0, nil, dErr
		}
		defer resp.Body.Close()
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if readErr != nil {
			return resp.StatusCode, nil, readErr
		}
		return resp.StatusCode, b, nil
	}

	if has(ProfilePublic) {
		for _, ep := range []struct {
			name string
			url  string
			want int
		}{
			{"public_healthz", webURL + "/healthz", 200},
			{"public_varz_fail_closed", webURL + "/varz", 403},
			{"public_statusz_fail_closed", webURL + "/statusz", 403},
			{"public_llms_txt", webURL + "/llms.txt", 200},
		} {
			if !matchesFilter(cfg.Filter, ep.name) {
				continue
			}
			st := time.Now()
			code, _, reqErr := doReq(http.MethodGet, ep.url, "", nil, "")
			if reqErr != nil || code != ep.want {
				record(ep.name, ProfilePublic, "fail", fmt.Sprintf("status=%d err=%v want=%d", code, reqErr, ep.want), time.Since(st), 0)
			} else {
				record(ep.name, ProfilePublic, "pass", "", time.Since(st), 0)
			}
		}
		if matchesFilter(cfg.Filter, "public_demo_inspect") {
			st := time.Now()
			raw, _ := EmbeddedTestdata.ReadFile("testdata/valid_p6_r22_clean.xer")
			code, body, reqErr := doReq(http.MethodPost, webURL+"/v1/demo/inspect", "text/plain", raw, "")
			if reqErr != nil || code != 200 || !bytes.Contains(body, []byte("xerhook.schedule/v1")) {
				record("public_demo_inspect", ProfilePublic, "fail", fmt.Sprintf("status=%d err=%v", code, reqErr), time.Since(st), 0)
			} else {
				record("public_demo_inspect", ProfilePublic, "pass", "", time.Since(st), 0)
			}
		}
	}

	if has(ProfileParse) && matchesFilter(cfg.Filter, "api_parse_clean_xer") {
		st := time.Now()
		if strings.TrimSpace(cfg.APIKey) == "" {
			record("api_parse_clean_xer", ProfileParse, "skip", "XERHOOK_API_KEY not set", time.Since(st), 0)
		} else {
			raw, _ := EmbeddedTestdata.ReadFile("testdata/valid_p6_r22_clean.xer")
			code, body, reqErr := doReq(http.MethodPost, baseURL+"/v1/parse?profile=dcma14", "text/plain", raw, cfg.APIKey)
			var out struct {
				Schema string `json:"schema"`
			}
			_ = json.Unmarshal(body, &out)
			if reqErr != nil || code != 200 || out.Schema != "xerhook.schedule/v1" {
				record("api_parse_clean_xer", ProfileParse, "fail", fmt.Sprintf("status=%d schema=%s err=%v", code, out.Schema, reqErr), time.Since(st), 0)
			} else {
				record("api_parse_clean_xer", ProfileParse, "pass", "", time.Since(st), 1)
			}
		}
	}

	if has(ProfileDiff) {
		raw, _ := EmbeddedTestdata.ReadFile("testdata/valid_p6_r22_clean.xer")
		upd := bytes.Replace(raw, []byte("\tSpread Footings\tTT_Task\tTK_NotStart\t0\t80\t80\t"), []byte("\tSpread Footings\tTT_Task\tTK_NotStart\t0\t120\t120\t"), 1)
		if matchesFilter(cfg.Filter, "public_demo_diff") {
			st := time.Now()
			reqBody, _ := json.Marshal(map[string]string{"baseline": string(raw), "update": string(upd)})
			code, body, reqErr := doReq(http.MethodPost, webURL+"/v1/demo/diff", "application/json", reqBody, "")
			var out struct {
				Schema string `json:"schema"`
			}
			_ = json.Unmarshal(body, &out)
			if reqErr != nil || code != 200 || out.Schema != "xerhook.diff/v1" {
				record("public_demo_diff", ProfileDiff, "fail", fmt.Sprintf("status=%d schema=%s err=%v", code, out.Schema, reqErr), time.Since(st), 0)
			} else {
				record("public_demo_diff", ProfileDiff, "pass", "", time.Since(st), 0)
			}
		}
		if matchesFilter(cfg.Filter, "api_diff_schedule") {
			st := time.Now()
			if strings.TrimSpace(cfg.APIKey) == "" {
				record("api_diff_schedule", ProfileDiff, "skip", "XERHOOK_API_KEY not set", time.Since(st), 0)
			} else {
				reqBody, _ := json.Marshal(map[string]string{"baseline": string(raw), "update": string(upd)})
				code, body, reqErr := doReq(http.MethodPost, baseURL+"/v1/diff", "application/json", reqBody, cfg.APIKey)
				var out struct {
					Schema string `json:"schema"`
				}
				_ = json.Unmarshal(body, &out)
				if reqErr != nil || code != 200 || out.Schema != "xerhook.diff/v1" {
					record("api_diff_schedule", ProfileDiff, "fail", fmt.Sprintf("status=%d schema=%s err=%v", code, out.Schema, reqErr), time.Since(st), 0)
				} else {
					record("api_diff_schedule", ProfileDiff, "pass", "", time.Since(st), 2)
				}
			}
		}
	}

	if has(ProfileConvert) {
		raw, _ := EmbeddedTestdata.ReadFile("testdata/valid_p6_r22_clean.xer")
		if matchesFilter(cfg.Filter, "api_convert_to_xer") {
			st := time.Now()
			if strings.TrimSpace(cfg.APIKey) == "" {
				record("api_convert_to_xer", ProfileConvert, "skip", "XERHOOK_API_KEY not set", time.Since(st), 0)
			} else {
				code, body, reqErr := doReq(http.MethodPost, baseURL+"/v1/convert?to=xer", "text/plain", raw, cfg.APIKey)
				if reqErr != nil || code != 200 || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("ERMHDR")) {
					record("api_convert_to_xer", ProfileConvert, "fail", fmt.Sprintf("status=%d err=%v", code, reqErr), time.Since(st), 0)
				} else if d, pErr := xer.Parse(body, xer.ParseOptions{}); pErr != nil || d.HasErrors() {
					record("api_convert_to_xer", ProfileConvert, "fail", fmt.Sprintf("roundtrip parse err=%v diags=%+v", pErr, d), time.Since(st), 1)
				} else {
					record("api_convert_to_xer", ProfileConvert, "pass", "", time.Since(st), 1)
				}
			}
		}
		if matchesFilter(cfg.Filter, "api_convert_to_mspdi") {
			st := time.Now()
			if strings.TrimSpace(cfg.APIKey) == "" {
				record("api_convert_to_mspdi", ProfileConvert, "skip", "XERHOOK_API_KEY not set", time.Since(st), 0)
			} else {
				code, body, reqErr := doReq(http.MethodPost, baseURL+"/v1/convert?to=mspdi", "text/plain", raw, cfg.APIKey)
				if reqErr != nil || code != 200 || !bytes.Contains(body, []byte("<Project")) {
					record("api_convert_to_mspdi", ProfileConvert, "fail", fmt.Sprintf("status=%d err=%v", code, reqErr), time.Since(st), 0)
				} else if d, pErr := xer.Parse(body, xer.ParseOptions{}); pErr != nil || d.HasErrors() {
					record("api_convert_to_mspdi", ProfileConvert, "fail", fmt.Sprintf("roundtrip parse err=%v", pErr), time.Since(st), 1)
				} else {
					record("api_convert_to_mspdi", ProfileConvert, "pass", "", time.Since(st), 1)
				}
			}
		}
		if matchesFilter(cfg.Filter, "api_convert_to_json") {
			st := time.Now()
			if strings.TrimSpace(cfg.APIKey) == "" {
				record("api_convert_to_json", ProfileConvert, "skip", "XERHOOK_API_KEY not set", time.Since(st), 0)
			} else {
				code, body, reqErr := doReq(http.MethodPost, baseURL+"/v1/convert?to=json", "text/plain", raw, cfg.APIKey)
				var out struct {
					Schema string `json:"schema"`
				}
				_ = json.Unmarshal(body, &out)
				if reqErr != nil || code != 200 || out.Schema != "xerhook.schedule/v1" {
					record("api_convert_to_json", ProfileConvert, "fail", fmt.Sprintf("status=%d schema=%s err=%v", code, out.Schema, reqErr), time.Since(st), 0)
				} else {
					record("api_convert_to_json", ProfileConvert, "pass", "", time.Since(st), 1)
				}
			}
		}
	}
	return rep, nil
}
