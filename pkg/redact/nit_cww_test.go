package redact_test

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dnoe/xerlint/pkg/redact"
)

func TestNITCWWRedactERMHDRLeadingWhitespaceAndRsrcUserID(t *testing.T) {
	input := "   ERMHDR\t22.12\t2026-11-01\tProject\tjdoe\tJohn Doe\tPRODDB\tUSD\n" +
		"%T\tRSRC\n%F\trsrc_id\trsrc_name\tuser_id\n%R\t10\tAlice Smith\t42\n%E\n"
	out, _, err := redact.RedactXER([]byte(input), redact.Options{Salt: "fixed-salt"})
	if err != nil {
		t.Fatalf("RedactXER failed: %v", err)
	}
	got := string(out)
	for _, secret := range []string{"jdoe", "John Doe", "PRODDB", "Alice Smith"} {
		if strings.Contains(got, secret) {
			t.Fatalf("leaked %q in redacted output:\n%s", secret, got)
		}
	}
	if strings.Contains(got, "UID-") {
		t.Fatalf("corrupted RSRC.user_id with UID- string:\n%s", got)
	}
}

func TestNITCWWRedactMultilineContinuationLinearAlloc(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("ERMHDR\t22.12\t2026-11-01\tProject\tuser\tFull Name\tDB\tUSD\n")
	b.WriteString("%T\tTASKMEMO\n%F\tmemo_id\ttask_id\ttask_memo\n%R\t1\t1\tstart")
	line := strings.Repeat("y", 20)
	for i := 0; i < 200000; i++ {
		b.WriteByte('\n')
		b.WriteString(line)
	}
	b.WriteString("\n%E\n")
	input := b.Bytes()

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	_, _, err := redact.RedactXER(input, redact.Options{Salt: "fixed-salt"})
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("RedactXER failed: %v", err)
	}
	alloc := after.TotalAlloc - before.TotalAlloc
	if elapsed > 2*time.Second {
		t.Fatalf("RedactXER multiline took too long: %v", elapsed)
	}
	if alloc > 60*1024*1024 {
		t.Fatalf("RedactXER multiline allocated too much: %d bytes", alloc)
	}
}
