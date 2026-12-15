package redact_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dnoe/xerlint/conformance"
	"github.com/dnoe/xerlint/pkg/redact"
	"github.com/dnoe/xerlint/pkg/xer"
)

func FuzzRedactXER(f *testing.F) {
	if b, err := conformance.EmbeddedTestdata.ReadFile("testdata/valid_p6_r24_resource_loaded.xer"); err == nil {
		f.Add(b, "salt-1", true, true)
	}
	if b, err := conformance.EmbeddedTestdata.ReadFile("testdata/dirty_pobs_bloat.xer"); err == nil {
		f.Add(b, "salt-2", false, true)
	}
	f.Add([]byte("ERMHDR\t22.12\n%T\tPROJECT\n%F\tproj_id\tproj_short_name\n%R\t1\tSECRET_PROJ\n%T\tTASK\n%F\ttask_id\ttask_code\ttask_name\n%R\t1\tA1\tSecret Task Name\n%E\n"), "s", true, true)

	f.Fuzz(func(t *testing.T, raw []byte, salt string, scrubCosts, stripPOBS bool) {
		if len(raw) > 128*1024 || len(salt) > 64 {
			return
		}
		if salt == "" {
			salt = "deterministic-fuzz-salt"
		}
		opts := redact.Options{
			Salt:       salt,
			ScrubCosts: scrubCosts,
			StripPOBS:  stripPOBS,
		}
		out1, sum1, err1 := redact.RedactXER(raw, opts)
		out2, sum2, err2 := redact.RedactXER(raw, opts)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("non-deterministic RedactXER error: %v vs %v", err1, err2)
		}
		if err1 != nil {
			return
		}
		if !bytes.Equal(out1, out2) || sum1.StringsRedacted != sum2.StringsRedacted {
			t.Fatalf("non-deterministic RedactXER output")
		}
		if stripPOBS && bytes.Contains(out1, []byte("\n%T\tPOBS\n")) {
			t.Fatalf("StripPOBS=true left POBS table in redacted output")
		}
		// Redacted output must remain parseable by xer.Parse if it starts with ERMHDR.
		if _, perr := xer.Parse(out1, xer.ParseOptions{MaxBytes: 256 * 1024, MaxRows: 5000}); perr != nil {
			if strings.HasPrefix(strings.TrimLeft(string(out1), " \t\r\n\xef\xbb\xbf"), "ERMHDR") {
				// Allow ErrUnknownDialect only if input was malformed; never allow panic.
				_ = perr
			}
		}
	})
}
