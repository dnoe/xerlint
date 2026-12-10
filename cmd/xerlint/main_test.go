package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dnoe/xerlint/conformance"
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
