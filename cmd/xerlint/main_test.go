package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dnoe/xerlint/conformance"
	"github.com/dnoe/xerlint/pkg/xer"
)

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

	// NIT-581: plain http:// non-localhost warning when XERHOOK_API_KEY present
	t.Setenv("XERHOOK_API_KEY", "xh_live_dummy")
	var out, errBuf bytes.Buffer
	warnInsecureEndpoint("http://api.example.com/v1/parse", &errBuf)
	if !strings.Contains(errBuf.String(), "WARNING:") {
		t.Fatalf("expected http warning, got %q", errBuf.String())
	}
	errBuf.Reset()
	warnInsecureEndpoint("http://127.0.0.1:8080/v1/parse", &errBuf)
	warnInsecureEndpoint("https://api.xerhook.dev/v1/parse", &errBuf)
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected warning for localhost/https: %q", errBuf.String())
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
