package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dnoe/xerlint/conformance"
)

func TestOfflineCLI(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var rep conformance.SuiteReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
	if rep.Passed < 35 || rep.Failed != 0 {
		t.Fatalf("unexpected report: passed=%d failed=%d", rep.Passed, rep.Failed)
	}
}
