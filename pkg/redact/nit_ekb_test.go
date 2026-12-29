package redact_test

import (
	"errors"
	"testing"

	"github.com/dnoe/xerlint/pkg/redact"
	"github.com/dnoe/xerlint/pkg/xer"
)

func TestNITEKBRedactERMHDRAnchoring(t *testing.T) {
	if _, _, err := redact.RedactXER([]byte("ERMHDRfoo\t22.12\n%E\n"), redact.Options{Salt: "fixed-salt"}); !errors.Is(err, xer.ErrUnknownDialect) {
		t.Fatalf("expected ErrUnknownDialect for ERMHDRfoo, got %v", err)
	}
	out, _, err := redact.RedactXER([]byte("ERMHDR\n%E\n"), redact.Options{Salt: "fixed-salt"})
	if err != nil {
		t.Fatalf("expected bare ERMHDR to succeed, got %v", err)
	}
	if string(out) != "ERMHDR\n%E\n" {
		t.Fatalf("got %q, want %q", string(out), "ERMHDR\n%E\n")
	}
}
