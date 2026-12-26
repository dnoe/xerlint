package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateEndpointSecurityAllowlist(t *testing.T) {
	for _, okURL := range []string{"https://api.xerhook.dev/v1/parse", "http://127.0.0.1:8080/v1/parse", "http://localhost:8080/v1/parse", "http://[::1]:8080/v1/parse"} {
		if err := validateEndpointSecurity(okURL); err != nil {
			t.Errorf("expected %q allowed, got %v", okURL, err)
		}
	}
	for _, badURL := range []string{"http://example.com/v1/parse", "ftp://api.xerhook.dev/v1/parse", "file:///etc/passwd", "api.xerhook.dev/v1/parse"} {
		if err := validateEndpointSecurity(badURL); err == nil {
			t.Errorf("expected %q rejected", badURL)
		}
	}
}

func TestCallHostedAPIBlocksRedirects(t *testing.T) {
	t.Setenv("XERHOOK_API_KEY", "xh_test_dummy")
	leaked := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked = true
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	var stdout, stderr bytes.Buffer
	code := callHostedAPI(redirector.URL, "text/plain", []byte("x"), "", &stdout, &stderr, redirector.Client())
	if code == 0 {
		t.Fatalf("expected non-zero exit code on redirect response, got 0")
	}
	if leaked {
		t.Fatal("Authorization header leaked across redirect")
	}
}

func TestCmdMCPAbortsOnOversizedFramedHeader(t *testing.T) {
	oversized := "X-Big: " + strings.Repeat("a", maxMCPHeaderBytes+10) + "\r\n\r\n"
	var stdout, stderr bytes.Buffer
	code := cmdMCP(strings.NewReader(oversized), &stdout, &stderr, nil)
	if code != 1 {
		t.Fatalf("expected exit code 1 on oversized framed MCP header, got %d (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}
}
