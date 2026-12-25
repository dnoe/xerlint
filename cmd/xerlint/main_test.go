package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dnoe/xerlint/conformance"
	"github.com/dnoe/xerlint/pkg/xer"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCLISubcommandsAndMCP(t *testing.T) {
	raw, err := conformance.EmbeddedTestdata.ReadFile("testdata/valid_p6_r22_clean.xer")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"check", "--json"}, bytes.NewReader(raw), &out, &errBuf, nil); code != 0 {
		t.Fatalf("check failed (%d): %s %s", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"dcma", "--json"}, bytes.NewReader(raw), &out, &errBuf, nil); code != 0 {
		t.Fatalf("dcma failed (%d): %s %s", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	pobsRaw, _ := conformance.EmbeddedTestdata.ReadFile("testdata/dirty_pobs_bloat.xer")
	if code := run([]string{"clean"}, bytes.NewReader(pobsRaw), &out, &errBuf, nil); code != 0 {
		t.Fatalf("clean failed (%d): %s", code, errBuf.String())
	}
	if strings.Contains(out.String(), "%T\tPOBS") {
		t.Fatalf("clean did not strip POBS")
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"explain", "CS_MSO"}, nil, &out, &errBuf, nil); code != 0 {
		t.Fatalf("explain failed (%d): %s", code, errBuf.String())
	}

	// MCP round-trip
	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"xer_dcma","arguments":{"payload":` + jsonQuote(string(raw)) + `}}}`,
	}, "\n") + "\n"
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mcp"}, strings.NewReader(reqs), &out, &errBuf, nil); code != 0 {
		t.Fatalf("mcp failed (%d): %s", code, errBuf.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 MCP responses, got %d: %s", len(lines), out.String())
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(lines[2]), &resp); err != nil {
		t.Fatalf("invalid MCP response JSON: %v", err)
	}
	if resp["error"] != nil {
		t.Fatalf("unexpected MCP error: %+v", resp)
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestMCPBoundedLineAndHTTPWarning(t *testing.T) {
	// NIT-579: readBoundedLine rejects oversized lines without unbounded buffering.
	oversize := strings.Repeat("a", maxMCPMessageBytes+32) + "\n"
	if _, _, err := readMCPMessage(bufio.NewReader(strings.NewReader(oversize))); err == nil {
		t.Fatal("expected error for oversized MCP line")
	}

	// NIT-DBD: refuse plain http:// non-localhost endpoints when sending XERHOOK_API_KEY
	t.Setenv("XERHOOK_API_KEY", "xh_live_dummy")
	var out, errBuf bytes.Buffer
	if err := validateEndpointSecurity("http://api.example.com/v1/parse"); err == nil {
		t.Fatal("expected error for non-loopback http:// endpoint")
	}
	if code := callHostedAPI("http://api.example.com/v1/parse", "text/plain", []byte("x"), "", &out, &errBuf, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("must not perform HTTP request to non-loopback http:// endpoint")
		return nil, nil
	})}); code != 2 {
		t.Fatalf("expected exit 2 for non-loopback http:// endpoint, got %d (stderr=%q)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "refusing to send XERHOOK_API_KEY") {
		t.Fatalf("expected refusal message on stderr, got %q", errBuf.String())
	}
	if err := validateEndpointSecurity("http://127.0.0.1:8080/v1/parse"); err != nil {
		t.Fatalf("unexpected error for 127.0.0.1: %v", err)
	}
	if err := validateEndpointSecurity("http://localhost:8080/v1/parse"); err != nil {
		t.Fatalf("unexpected error for localhost: %v", err)
	}
	if err := validateEndpointSecurity("http://[::1]:8080/v1/parse"); err != nil {
		t.Fatalf("unexpected error for [::1]: %v", err)
	}
	if err := validateEndpointSecurity("https://api.xerhook.dev/v1/parse"); err != nil {
		t.Fatalf("unexpected error for https: %v", err)
	}
	_ = out

	// NIT-663: HTTP-style MCP headers with Content-Type before Content-Length
	payload := `{"jsonrpc":"2.0","id":7,"method":"ping","params":{}}`
	framedReq := fmt.Sprintf("Content-Type: application/vscode-jsonrpc; charset=utf-8\r\nContent-Length: %d\r\n\r\n%s", len(payload), payload)
	gotPayload, framed, err := readMCPMessage(bufio.NewReader(strings.NewReader(framedReq)))
	if err != nil || !framed || string(gotPayload) != payload {
		t.Fatalf("readMCPMessage(Content-Type before Content-Length) = (%q, %v, %v), want (%q, true, nil)", gotPayload, framed, err, payload)
	}

	// Missing Content-Length rejected
	if _, _, err := readMCPMessage(bufio.NewReader(strings.NewReader("Content-Type: application/json\r\n\r\n{}"))); err == nil {
		t.Fatal("expected error for missing Content-Length")
	}
	// Conflicting Content-Length rejected
	if _, _, err := readMCPMessage(bufio.NewReader(strings.NewReader("Content-Length: 10\r\nContent-Length: 20\r\n\r\n0123456789"))); err == nil {
		t.Fatal("expected error for conflicting Content-Length")
	}
}

func TestCmdCleanStreamsOver25MiBAtomicFile(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "huge.xer")
	outPath := filepath.Join(dir, "cleaned.xer")

	f, err := os.Create(inPath)
	if err != nil {
		t.Fatalf("create input: %v", err)
	}
	bw := bufio.NewWriter(f)
	_, _ = bw.WriteString("ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n")
	_, _ = bw.WriteString("%T\tPOBS\n%F\tpobs_id\tpobs_name\n")
	pad := strings.Repeat("P", 1024)
	for i := 0; i < 26000; i++ {
		fmt.Fprintf(bw, "%%R\t%d\t%s\n", i+1, pad)
	}
	_, _ = bw.WriteString("%T\tPROJECT\n%F\tproj_id\tproj_short_name\n%R\t1\tSTREAM\n%E\n")
	_ = bw.Flush()
	_ = f.Close()

	st, err := os.Stat(inPath)
	if err != nil || st.Size() <= xer.MaxScheduleBytes {
		t.Fatalf("expected >25 MiB input file, got size=%d err=%v", st.Size(), err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"clean", "-o", outPath, inPath}, nil, &out, &errBuf, nil); code != 0 {
		t.Fatalf("cmdClean >25 MiB failed (%d): %s", code, errBuf.String())
	}
	cleaned, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read cleaned output: %v", err)
	}
	if strings.Contains(string(cleaned), "%T\tPOBS") || !strings.Contains(string(cleaned), "STREAM") {
		t.Fatalf("unexpected cleaned output (%d bytes)", len(cleaned))
	}
}

type errReaderTransport struct{}

func (errReaderTransport) RoundTrip(*http.Request) (*http.Response, error) {
	pr, pw := io.Pipe()
	_ = pw.CloseWithError(errors.New("simulated stream reset"))
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       pr,
		Header:     make(http.Header),
	}, nil
}

func TestNIT1113TrailingFlagsHostedAPIErrorsAndDCMADiagnostics(t *testing.T) {
	// 1. Trailing flags after filename must never be ignored (redact --scrub-costs -o out.xer).
	dir := t.TempDir()
	inPath := filepath.Join(dir, "cost.xer")
	outPath := filepath.Join(dir, "anon.xer")
	raw := "ERMHDR\t22.12\t2026-11-01\tProject\tjdoe\tDB\tJane\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tSECRET\t2026-11-01 08:00\n" +
		"%T\tRSRCRATE\n%F\trsrc_rate_id\trsrc_id\tcost_per_qty\tcost_per_qty2\n%R\t1\t1\t195.00\t225.00\n" +
		"%E\n"
	if err := os.WriteFile(inPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"redact", inPath, "--scrub-costs", "-o", outPath}, nil, &out, &errBuf, nil); code != 0 {
		t.Fatalf("redact trailing flags failed (%d): %s", code, errBuf.String())
	}
	if out.Len() != 0 {
		t.Fatalf("expected empty stdout when -o is after filename, got %q", out.String())
	}
	redacted, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read redacted output: %v", err)
	}
	if strings.Contains(string(redacted), "195.00") || strings.Contains(string(redacted), "225.00") || strings.Contains(string(redacted), "SECRET") {
		t.Fatalf("trailing --scrub-costs ignored; leaked cleartext: %s", string(redacted))
	}

	// Extra positional args exit 2 on file-taking commands.
	for _, cmd := range [][]string{
		{"redact", inPath, "extra.xer"},
		{"check", inPath, "extra.xer"},
		{"clean", inPath, "extra.xer"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(cmd, nil, &out, &errBuf, nil); code != 2 {
			t.Fatalf("expected exit 2 for extra positional args on %v, got %d (%s)", cmd, code, errBuf.String())
		}
	}

	// 2. Trailing --json on explain produces JSON.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"explain", "CS_MSO", "--json"}, nil, &out, &errBuf, nil); code != 0 {
		t.Fatalf("explain trailing --json failed (%d): %s", code, errBuf.String())
	}
	var explained []map[string]any
	if err := json.Unmarshal(out.Bytes(), &explained); err != nil || len(explained) == 0 {
		t.Fatalf("expected JSON from explain CS_MSO --json, got %q err=%v", out.String(), err)
	}

	// 3. callHostedAPI routes non-2xx errors to stderr (not stdout / -o) and enforces read/truncation checks.
	t.Setenv("XERHOOK_API_KEY", "xh_live_test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("case") {
		case "err500":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"upstream failed"}`))
		case "err429":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"code":"ERR_SPEND_CAP_REACHED"}`))
		case "huge":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bytes.Repeat([]byte("A"), 2048))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	out.Reset()
	errBuf.Reset()
	if code := callHostedAPI(srv.URL+"?case=err500", "text/plain", []byte("x"), "", &out, &errBuf, srv.Client()); code != 1 {
		t.Fatalf("expected exit 1 on 500, got %d", code)
	}
	if out.Len() != 0 || !strings.Contains(errBuf.String(), "upstream failed") {
		t.Fatalf("expected error on stderr and empty stdout, got out=%q err=%q", out.String(), errBuf.String())
	}

	srvErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":"ERR_SPEND_CAP_REACHED"}`))
	}))
	defer srvErr.Close()
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"convert", "--api", "--endpoint", srvErr.URL, "--to", "xer", inPath}, nil, &out, &errBuf, srvErr.Client()); code != 3 {
		t.Fatalf("expected exit 3 on convert 429, got %d", code)
	}
	if out.Len() != 0 || !strings.Contains(errBuf.String(), "ERR_SPEND_CAP_REACHED") {
		t.Fatalf("convert error polluted stdout or missed stderr: out=%q err=%q", out.String(), errBuf.String())
	}

	origCap := maxAPIResponseBytes
	maxAPIResponseBytes = 1024
	defer func() { maxAPIResponseBytes = origCap }()
	out.Reset()
	errBuf.Reset()
	if code := callHostedAPI(srv.URL+"?case=huge", "text/plain", []byte("x"), "", &out, &errBuf, srv.Client()); code != 2 {
		t.Fatalf("expected exit 2 on truncated >limit API response, got %d", code)
	}

	out.Reset()
	errBuf.Reset()
	if code := callHostedAPI(srv.URL, "text/plain", []byte("x"), "", &out, &errBuf, &http.Client{Transport: errReaderTransport{}}); code != 2 {
		t.Fatalf("expected exit 2 on HTTP body read error, got %d", code)
	}

	// 4. cmdDCMA in text mode prints ERR_* diagnostics when doc.HasErrors() causes exit 1.
	badCycle := "ERMHDR\t22.12\t2026-11-01\tProject\tadmin\tPMDB\tAdmin\tUSD\n" +
		"%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tCYC\t2026-11-01 08:00\n" +
		"%T\tCALENDAR\n%F\tclndr_id\tdefault_flag\tclndr_name\tday_hr_cnt\tclndr_data\n%R\t1\tY\t5d\t8.0\t\n" +
		"%T\tTASK\n%F\ttask_id\tproj_id\twbs_id\tclndr_id\ttask_code\ttask_name\ttask_type\tstatus_code\ttarget_drtn_hr_cnt\tremain_drtn_hr_cnt\n" +
		"%R\t1\t1\t1\t1\tA1\tLoop 1\tTT_Task\tTK_NotStart\t8\t8\n" +
		"%T\tTASKPRED\n%F\ttask_pred_id\ttask_id\tpred_task_id\tproj_id\tpred_type\tlag_hr_cnt\n" +
		"%R\t1\t1\t1\t1\tPR_FS\t0\n%E\n"
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"dcma"}, strings.NewReader(badCycle), &out, &errBuf, nil); code != 1 {
		t.Fatalf("expected exit 1 on self-loop XER, got %d", code)
	}
	if !strings.Contains(out.String(), "ERR_SELF_LOOP_LOGIC") {
		t.Fatalf("expected cmdDCMA text mode to print ERR_SELF_LOOP_LOGIC, got:\n%s", out.String())
	}
}
