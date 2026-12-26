package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dnoe/xerlint/pkg/dcma"
	"github.com/dnoe/xerlint/pkg/dict"
	"github.com/dnoe/xerlint/pkg/redact"
	"github.com/dnoe/xerlint/pkg/xer"
)

var (
	version = "0.1.10"
	commit  = "dev"
)

const defaultAPIEndpoint = "https://api.xerhook.dev"

var maxAPIResponseBytes = 64 << 20

func parseFlagsPermuted(fs *flag.FlagSet, args []string) error {
	var flags []string
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") {
				name := strings.TrimLeft(arg, "-")
				if f := fs.Lookup(name); f != nil {
					bf, isBool := f.Value.(interface{ IsBoolFlag() bool })
					if !isBool || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flags = append(flags, args[i])
						}
					}
				}
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	ordered := make([]string, 0, len(flags)+len(positionals)+1)
	ordered = append(ordered, flags...)
	if len(positionals) > 0 {
		ordered = append(ordered, "--")
		ordered = append(ordered, positionals...)
	}
	return fs.Parse(ordered)
}

func noRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect}))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, httpClient *http.Client) int {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect}
	}
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "xerlint %s (%s)\n", version, commit)
		return 0
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "check":
		return cmdCheck(args[1:], stdin, stdout, stderr)
	case "dcma":
		return cmdDCMA(args[1:], stdin, stdout, stderr)
	case "clean":
		return cmdClean(args[1:], stdin, stdout, stderr)
	case "redact":
		return cmdRedact(args[1:], stdin, stdout, stderr)
	case "explain":
		return cmdExplain(args[1:], stdout, stderr)
	case "parse":
		return cmdParse(args[1:], stdin, stdout, stderr, httpClient)
	case "diff":
		return cmdDiff(args[1:], stdout, stderr, httpClient)
	case "convert":
		return cmdConvert(args[1:], stdin, stdout, stderr, httpClient)
	case "mcp":
		for _, a := range args[1:] {
			if a == "-h" || a == "--help" || a == "help" {
				fmt.Fprintln(stdout, "usage: xerlint mcp (runs JSON-RPC 2.0 MCP server over stdio)")
				return 0
			}
		}
		return cmdMCP(stdin, stdout, stderr, httpClient)
	default:
		fmt.Fprintf(stderr, "xerlint: unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `xerlint — Zero-dependency Primavera P6 .xer / MS Project XML validator, POBS scrubber, DCMA 14-point auditor, redactor & MCP server

Usage:
  xerlint check [--json] [--repair mojibake,pobs] [file]
  xerlint dcma [--json] [--require-resources] [file]
  xerlint clean [--strip-pobs=true] [--strip-risk] [--repair-encoding=true] [-o out] [file]
  xerlint redact [--salt STR] [--scrub-costs] [--strip-pobs=true] [-o out] [file]
  xerlint explain [--json] <query>
  xerlint parse --api [--profile NAME] [--repair LIST] [--endpoint URL] [--spend-cap USD] [file]
  xerlint diff --api [--endpoint URL] [--spend-cap USD] <baseline> <update>
  xerlint convert --api [--to xer|mspdi|json] [--repair LIST] [--endpoint URL] [--spend-cap USD] [-o out] [file]
  xerlint mcp
  xerlint version

Exit codes:
  0  Valid / success
  1  Validation, FK, cycle, XML DTD, or DCMA failure
  2  CLI usage or I/O error
  3  API spend cap reached (429) or invalid/missing API key (401)`)
}

func readBoundedFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() && st.Size() > xer.MaxScheduleBytes {
		return nil, fmt.Errorf("%w: %s (%d bytes exceeds %d limit)", xer.ErrTooLarge, path, st.Size(), xer.MaxScheduleBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(xer.MaxScheduleBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > xer.MaxScheduleBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", xer.ErrTooLarge, path, xer.MaxScheduleBytes)
	}
	return data, nil
}

func readInput(args []string, stdin io.Reader) ([]byte, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("unexpected extra arguments: %v (expected at most one input file)", args[1:])
	}
	if len(args) == 0 || args[0] == "-" {
		data, err := io.ReadAll(io.LimitReader(stdin, int64(xer.MaxScheduleBytes)+1))
		if err != nil {
			return nil, err
		}
		if len(data) > xer.MaxScheduleBytes {
			return nil, fmt.Errorf("%w: stdin exceeds %d bytes", xer.ErrTooLarge, xer.MaxScheduleBytes)
		}
		return data, nil
	}
	return readBoundedFile(args[0])
}

func writeOutput(outPath string, data []byte, stdout io.Writer) error {
	if outPath == "" || outPath == "-" {
		_, err := stdout.Write(data)
		return err
	}
	return os.WriteFile(outPath, data, 0o644)
}

func parseRepairFlags(raw string) (mojibake, pobs bool) {
	for _, tok := range strings.Split(strings.ToLower(raw), ",") {
		switch strings.TrimSpace(tok) {
		case "all":
			mojibake, pobs = true, true
		case "mojibake", "encoding":
			mojibake = true
		case "pobs":
			pobs = true
		}
	}
	return mojibake, pobs
}

func apiEndpoint(flagVal string) string {
	if v := strings.TrimSpace(flagVal); v != "" {
		return strings.TrimRight(v, "/")
	}
	if v := strings.TrimSpace(os.Getenv("XERHOOK_API_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return defaultAPIEndpoint
}

func cmdCheck(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit JSON report")
	repair := fs.String("repair", "", "Comma-separated repairs: mojibake,pobs,all")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	raw, err := readInput(fs.Args(), stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read error: %v\n", err)
		return 2
	}
	repMoji, repPOBS := parseRepairFlags(*repair)
	doc, err := xer.Parse(raw, xer.ParseOptions{RepairMojibake: repMoji, StripPOBS: repPOBS})
	if err != nil {
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": false, "error": err.Error()})
		} else {
			fmt.Fprintf(stderr, "ERROR: %v\n", err)
		}
		return 1
	}
	hasErr := doc.HasErrors()
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"ok":            !hasErr,
			"dialect":       doc.Dialect,
			"projects":      len(doc.Projects),
			"wbs":           len(doc.WBS),
			"calendars":     len(doc.Calendars),
			"tasks":         len(doc.Tasks),
			"relationships": len(doc.Predecessors),
			"pobs":          doc.POBS,
			"repairs":       doc.Repairs,
			"diagnostics":   doc.Diagnostics,
		})
	} else {
		fmt.Fprintf(stdout, "Dialect: %s | Tasks: %d | Relationships: %d | POBS rows: %d\n",
			doc.Dialect, len(doc.Tasks), len(doc.Predecessors), doc.POBS.RowCount)
		for _, r := range doc.Repairs {
			fmt.Fprintf(stdout, "  [REPAIRED] %s\n", r)
		}
		for _, d := range doc.Diagnostics {
			fmt.Fprintf(stdout, "  [%s] %s (line %d %s): %s\n", strings.ToUpper(string(d.Severity)), d.Code, d.Line, d.Table, d.Message)
		}
		if !hasErr && len(doc.Diagnostics) == 0 {
			fmt.Fprintln(stdout, "OK: zero structural, FK, cycle, or encoding diagnostics.")
		}
	}
	if hasErr {
		return 1
	}
	return 0
}

func cmdDCMA(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dcma", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit JSON report")
	reqRes := fs.Bool("require-resources", false, "Enforce DCMA-10 even if schedule has 0 resource assignments")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	raw, err := readInput(fs.Args(), stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read error: %v\n", err)
		return 2
	}
	doc, err := xer.Parse(raw, xer.ParseOptions{RepairMojibake: true})
	if err != nil {
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": false, "error": err.Error()})
		} else {
			fmt.Fprintf(stderr, "ERROR: %v\n", err)
		}
		return 1
	}
	opts := dcma.DefaultOptions()
	opts.RequireResources = *reqRes
	rep := dcma.Assess(doc, opts)
	ok := !doc.HasErrors() && rep.Grade != "F" && rep.Grade != "D"

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"ok":          ok,
			"dialect":     doc.Dialect,
			"diagnostics": doc.Diagnostics,
			"dcma":        rep,
		})
	} else {
		fmt.Fprintf(stdout, "DCMA 14-Point Grade: %s (%d.%02d%%, %d/%d checks passed) | Activities: %d | Relationships: %d\n",
			rep.Grade, rep.ScoreBps/100, rep.ScoreBps%100, rep.PassedChecks, rep.ApplicableChecks, rep.TotalActivities, rep.TotalRelationships)
		for _, m := range rep.Metrics {
			status := "PASS"
			if !m.Applicable {
				status = "SKIP"
			} else if !m.Pass {
				status = "FAIL"
			}
			fmt.Fprintf(stdout, "  [%s] %-7s %-34s actual=%-12s target=%s\n", status, m.ID, m.Name, m.Actual, m.Target)
		}
		if doc.HasErrors() {
			for _, d := range doc.Diagnostics {
				if d.Severity == xer.SeverityError {
					fmt.Fprintf(stdout, "  [%s] %s (line %d %s): %s\n", strings.ToUpper(string(d.Severity)), d.Code, d.Line, d.Table, d.Message)
				}
			}
		}
	}
	if !ok {
		return 1
	}
	return 0
}

func cmdClean(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(stderr)
	stripPOBS := fs.Bool("strip-pobs", true, "Strip %T POBS bloat table")
	stripRisk := fs.Bool("strip-risk", false, "Strip %T RISKTYPE table")
	repEnc := fs.Bool("repair-encoding", true, "Repair Windows-1252 bytes to UTF-8")
	outPath := fs.String("o", "", "Output path (default stdout)")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	if len(fs.Args()) > 1 {
		fmt.Fprintf(stderr, "usage error: unexpected extra arguments: %v (expected at most one input file)\n", fs.Args()[1:])
		return 2
	}

	var inReader io.Reader
	var inFile *os.File
	if len(fs.Args()) == 0 || fs.Args()[0] == "-" {
		inReader = stdin
	} else {
		f, err := os.Open(fs.Args()[0])
		if err != nil {
			fmt.Fprintf(stderr, "read error: %v\n", err)
			return 2
		}
		inFile = f
		defer inFile.Close()
		inReader = f
	}

	opts := xer.CleanOptions{
		StripPOBS:      *stripPOBS,
		StripRiskType:  *stripRisk,
		RepairMojibake: *repEnc,
	}

	var rep xer.CleanReport
	var cleanErr error
	if *outPath == "" || *outPath == "-" {
		rep, cleanErr = xer.CleanXERStream(inReader, stdout, opts)
		if cleanErr != nil {
			fmt.Fprintf(stderr, "clean error: %v\n", cleanErr)
			return 1
		}
	} else {
		dir := filepath.Dir(*outPath)
		tmp, err := os.CreateTemp(dir, ".xerlint-clean-*")
		if err != nil {
			fmt.Fprintf(stderr, "write error: %v\n", err)
			return 2
		}
		tmpPath := tmp.Name()
		cleanup := true
		defer func() {
			if cleanup {
				_ = tmp.Close()
				_ = os.Remove(tmpPath)
			}
		}()

		rep, cleanErr = xer.CleanXERStream(inReader, tmp, opts)
		if cleanErr != nil {
			fmt.Fprintf(stderr, "clean error: %v\n", cleanErr)
			return 1
		}
		if err := tmp.Chmod(0o644); err != nil {
			fmt.Fprintf(stderr, "write error: %v\n", err)
			return 2
		}
		if err := tmp.Close(); err != nil {
			fmt.Fprintf(stderr, "write error: %v\n", err)
			return 2
		}
		if inFile != nil {
			_ = inFile.Close()
		}
		if err := os.Rename(tmpPath, *outPath); err != nil {
			fmt.Fprintf(stderr, "write error: %v\n", err)
			return 2
		}
		cleanup = false
	}

	fmt.Fprintf(stderr, "Cleaned XER: %d -> %d bytes (POBS rows removed: %d, mojibake repaired: %v)\n",
		rep.InputBytes, rep.OutputBytes, rep.POBSRowsRemoved, rep.MojibakeRepaired)
	return 0
}

func cmdRedact(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("redact", flag.ContinueOnError)
	fs.SetOutput(stderr)
	salt := fs.String("salt", "", "HMAC salt for deterministic pseudonymization")
	scrubCosts := fs.Bool("scrub-costs", false, "Zero cost/rate fields in TASKRSRC/RSRCRATE/PROJCOST")
	stripPOBS := fs.Bool("strip-pobs", true, "Strip %T POBS bloat table")
	outPath := fs.String("o", "", "Output path (default stdout)")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	raw, err := readInput(fs.Args(), stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read error: %v\n", err)
		return 2
	}
	redacted, sum, err := redact.RedactXER(raw, redact.Options{
		Salt:       *salt,
		ScrubCosts: *scrubCosts,
		StripPOBS:  *stripPOBS,
	})
	if err != nil {
		fmt.Fprintf(stderr, "redact error: %v\n", err)
		return 1
	}
	if wErr := writeOutput(*outPath, redacted, stdout); wErr != nil {
		fmt.Fprintf(stderr, "write error: %v\n", wErr)
		return 2
	}
	if sum.GeneratedSalt {
		fmt.Fprintln(stderr, "Note: generated ephemeral per-run HMAC salt (pass --salt STR for deterministic pseudonyms across runs)")
	}
	fmt.Fprintf(stderr, "Redacted XER: %d strings masked, %d cost fields zeroed, %d POBS rows stripped\n",
		sum.StringsRedacted, sum.CostsScrubbed, sum.POBSRowsRemoved)
	return 0
}

func cmdExplain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "Emit JSON")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		fmt.Fprintln(stderr, "usage: xerlint explain [--json] <query>")
		return 2
	}
	matches := dict.Lookup(query)
	if len(matches) == 0 {
		fmt.Fprintf(stderr, "no P6/DCMA dictionary match for %q\n", query)
		return 1
	}
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(matches)
		return 0
	}
	for _, m := range matches {
		fmt.Fprintf(stdout, "%s [%s] — %s\n  %s\n", m.Code, m.Category, m.Title, m.Description)
		if m.Impact != "" {
			fmt.Fprintf(stdout, "  Impact: %s\n", m.Impact)
		}
	}
	return 0
}

func cmdParse(args []string, stdin io.Reader, stdout, stderr io.Writer, httpClient *http.Client) int {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	useAPI := fs.Bool("api", false, "Call hosted XerHook API")
	profile := fs.String("profile", "dcma14", "Validation profile (dcma14, usace_nas, dot_highway, owner_strict)")
	repair := fs.String("repair", "mojibake,pobs", "Repair flags")
	endpoint := fs.String("endpoint", "", "API endpoint URL")
	spendCap := fs.String("spend-cap", "", "Per-request spend cap USD")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	if !*useAPI {
		fmt.Fprintln(stderr, "xerlint parse requires --api (or use `xerlint check` / `xerlint dcma` offline)")
		return 2
	}
	raw, err := readInput(fs.Args(), stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read error: %v\n", err)
		return 2
	}
	q := url.Values{}
	q.Set("profile", *profile)
	q.Set("repair", *repair)
	return callHostedAPI(apiEndpoint(*endpoint)+"/v1/parse?"+q.Encode(), "text/plain; charset=utf-8", raw, *spendCap, stdout, stderr, httpClient)
}

func cmdDiff(args []string, stdout, stderr io.Writer, httpClient *http.Client) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	useAPI := fs.Bool("api", false, "Call hosted XerHook API")
	endpoint := fs.String("endpoint", "", "API endpoint URL")
	spendCap := fs.String("spend-cap", "", "Per-request spend cap USD")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	if !*useAPI {
		fmt.Fprintln(stderr, "xerlint diff requires --api (hosted baseline-vs-update diff at https://xerhook.dev)")
		return 2
	}
	if len(fs.Args()) != 2 {
		fmt.Fprintln(stderr, "usage: xerlint diff --api <baseline.xer> <update.xer>")
		return 2
	}
	b1, err := readBoundedFile(fs.Args()[0])
	if err != nil {
		fmt.Fprintf(stderr, "read baseline error: %v\n", err)
		return 2
	}
	b2, err := readBoundedFile(fs.Args()[1])
	if err != nil {
		fmt.Fprintf(stderr, "read update error: %v\n", err)
		return 2
	}
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	p1, err := mw.CreateFormFile("baseline", filepath.Base(fs.Args()[0]))
	if err != nil {
		fmt.Fprintf(stderr, "multipart error: %v\n", err)
		return 2
	}
	if _, err := p1.Write(b1); err != nil {
		fmt.Fprintf(stderr, "multipart error: %v\n", err)
		return 2
	}
	p2, err := mw.CreateFormFile("update", filepath.Base(fs.Args()[1]))
	if err != nil {
		fmt.Fprintf(stderr, "multipart error: %v\n", err)
		return 2
	}
	if _, err := p2.Write(b2); err != nil {
		fmt.Fprintf(stderr, "multipart error: %v\n", err)
		return 2
	}
	if err := mw.Close(); err != nil {
		fmt.Fprintf(stderr, "multipart close error: %v\n", err)
		return 2
	}
	return callHostedAPI(apiEndpoint(*endpoint)+"/v1/diff", mw.FormDataContentType(), mpBuf.Bytes(), *spendCap, stdout, stderr, httpClient)
}

func cmdConvert(args []string, stdin io.Reader, stdout, stderr io.Writer, httpClient *http.Client) int {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	fs.SetOutput(stderr)
	useAPI := fs.Bool("api", false, "Call hosted XerHook API")
	to := fs.String("to", "json", "Target format: xer, mspdi, json")
	repair := fs.String("repair", "mojibake,pobs", "Repair flags")
	endpoint := fs.String("endpoint", "", "API endpoint URL")
	spendCap := fs.String("spend-cap", "", "Per-request spend cap USD")
	outPath := fs.String("o", "", "Output file path")
	if err := parseFlagsPermuted(fs, args); err != nil {
		return 2
	}
	if !*useAPI {
		fmt.Fprintln(stderr, "xerlint convert requires --api (hosted conversion at https://xerhook.dev)")
		return 2
	}
	raw, err := readInput(fs.Args(), stdin)
	if err != nil {
		fmt.Fprintf(stderr, "read error: %v\n", err)
		return 2
	}
	q := url.Values{}
	q.Set("to", *to)
	q.Set("repair", *repair)
	var buf bytes.Buffer
	code := callHostedAPI(apiEndpoint(*endpoint)+"/v1/convert?"+q.Encode(), "text/plain; charset=utf-8", raw, *spendCap, &buf, stderr, httpClient)
	if code == 0 {
		if wErr := writeOutput(*outPath, buf.Bytes(), stdout); wErr != nil {
			fmt.Fprintf(stderr, "write error: %v\n", wErr)
			return 2
		}
		return 0
	}
	return code
}

func validateEndpointSecurity(reqURL string) error {
	u, err := url.Parse(reqURL)
	if err != nil {
		return fmt.Errorf("invalid endpoint URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return nil
	}
	if scheme == "http" {
		h := strings.ToLower(u.Hostname())
		if h == "localhost" || h == "127.0.0.1" || h == "::1" {
			return nil
		}
		return fmt.Errorf("refusing to send XERHOOK_API_KEY over unencrypted http:// endpoint (%s); use https://", u.Redacted())
	}
	return fmt.Errorf("unsupported endpoint scheme %q (expected https://)", u.Scheme)
}

func callHostedAPI(reqURL, contentType string, body []byte, spendCap string, stdout, stderr io.Writer, httpClient *http.Client) int {
	apiKey := strings.TrimSpace(os.Getenv("XERHOOK_API_KEY"))
	if apiKey == "" {
		fmt.Fprintln(stderr, "XERHOOK_API_KEY is not set (get a free 20-unit/mo sandbox key at https://xerhook.dev)")
		return 3
	}
	if err := validateEndpointSecurity(reqURL); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect}
	} else {
		clientCopy := *httpClient
		clientCopy.CheckRedirect = noRedirect
		httpClient = &clientCopy
	}
	req, err := http.NewRequest(http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		fmt.Fprintf(stderr, "request error: %v\n", err)
		return 2
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", contentType)
	if strings.TrimSpace(spendCap) != "" {
		req.Header.Set("X-Spend-Cap-USD", strings.TrimSpace(spendCap))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "http error: %v\n", err)
		return 2
	}
	defer resp.Body.Close()
	respBytes, rErr := io.ReadAll(io.LimitReader(resp.Body, int64(maxAPIResponseBytes)+1))
	if rErr != nil {
		fmt.Fprintf(stderr, "http read error: %v\n", rErr)
		return 2
	}
	if len(respBytes) > maxAPIResponseBytes {
		fmt.Fprintf(stderr, "http error: API response exceeds %d byte limit\n", maxAPIResponseBytes)
		return 2
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = stderr.Write(respBytes)
		if len(respBytes) > 0 && respBytes[len(respBytes)-1] != '\n' {
			_, _ = stderr.Write([]byte("\n"))
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusTooManyRequests {
			return 3
		}
		return 1
	}
	_, _ = stdout.Write(respBytes)
	if len(respBytes) > 0 && respBytes[len(respBytes)-1] != '\n' {
		_, _ = stdout.Write([]byte("\n"))
	}
	return 0
}

// --- MCP JSON-RPC 2.0 Server ---

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const (
	maxMCPMessageBytes = 36 << 20
	maxMCPHeaderBytes  = 64 << 10
)

var errMCPMessageTooLarge = errors.New("MCP message exceeds size limit")

func drainLine(r *bufio.Reader) {
	for {
		_, err := r.ReadSlice('\n')
		if err == nil || err != bufio.ErrBufferFull {
			return
		}
	}
}

func readBoundedLine(r *bufio.Reader, maxLen int) (string, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > maxLen {
			if err == bufio.ErrBufferFull {
				drainLine(r)
			}
			return "", fmt.Errorf("%w (%d bytes)", errMCPMessageTooLarge, maxLen)
		}
		buf = append(buf, frag...)
		if err == nil {
			return string(buf), nil
		}
		if err != bufio.ErrBufferFull {
			return string(buf), err
		}
	}
}

func parseMCPHeaderLine(line string) (name, val string, ok bool) {
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return "", "", false
	}
	name = line[:colon]
	for i := 0; i < len(name); i++ {
		c := name[i]
		isToken := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !isToken {
			return "", "", false
		}
	}
	return name, strings.TrimSpace(line[colon+1:]), true
}

func readMCPMessage(r *bufio.Reader) ([]byte, bool, error) {
	for {
		line, err := readBoundedLine(r, maxMCPMessageBytes)
		if len(line) == 0 && err != nil {
			return nil, false, err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if err != nil {
				return nil, false, err
			}
			continue
		}
		if trimmed[0] == '{' || trimmed[0] == '[' {
			return []byte(trimmed), false, nil
		}
		hName, hVal, isHeader := parseMCPHeaderLine(trimmed)
		if !isHeader {
			return []byte(trimmed), false, nil
		}

		headerBytes := len(line)
		if headerBytes > maxMCPHeaderBytes {
			return nil, true, fmt.Errorf("MCP headers exceed %d byte limit", maxMCPHeaderBytes)
		}
		hasContentLength := false
		contentLength := 0
		handleHeader := func(name, val string) error {
			if strings.EqualFold(name, "Content-Length") {
				n, convErr := strconv.Atoi(val)
				if convErr != nil || n < 0 || n > maxMCPMessageBytes {
					return fmt.Errorf("invalid Content-Length %q", val)
				}
				if hasContentLength {
					return fmt.Errorf("conflicting Content-Length headers (%d and %d)", contentLength, n)
				}
				hasContentLength = true
				contentLength = n
			}
			return nil
		}
		if hErr := handleHeader(hName, hVal); hErr != nil {
			return nil, true, hErr
		}
		if err != nil {
			return nil, true, err
		}

		for {
			hLine, hErr := readBoundedLine(r, maxMCPHeaderBytes)
			headerBytes += len(hLine)
			if headerBytes > maxMCPHeaderBytes {
				return nil, true, fmt.Errorf("MCP headers exceed %d byte limit", maxMCPHeaderBytes)
			}
			hTrimmed := strings.TrimSpace(hLine)
			if hTrimmed == "" {
				if hErr != nil && !errors.Is(hErr, io.EOF) {
					return nil, true, hErr
				}
				break
			}
			hn, hv, ok := parseMCPHeaderLine(hTrimmed)
			if !ok {
				return nil, true, fmt.Errorf("malformed MCP header %q", hTrimmed)
			}
			if cErr := handleHeader(hn, hv); cErr != nil {
				return nil, true, cErr
			}
			if hErr != nil {
				return nil, true, hErr
			}
		}

		if !hasContentLength {
			return nil, true, errors.New("missing Content-Length header")
		}
		payload := make([]byte, contentLength)
		if _, rErr := io.ReadFull(r, payload); rErr != nil {
			return nil, true, rErr
		}
		return payload, true, nil
	}
}

func cmdMCP(stdin io.Reader, stdout, stderr io.Writer, httpClient *http.Client) int {
	reader := bufio.NewReaderSize(stdin, 64*1024)
	enc := json.NewEncoder(stdout)
	for {
		payload, framed, err := readMCPMessage(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0
			}
			if errors.Is(err, errMCPMessageTooLarge) {
				resp := mcpResponse{
					JSONRPC: "2.0",
					ID:      nil,
					Error:   &mcpError{Code: -32600, Message: err.Error()},
				}
				if framed {
					if b, mErr := json.Marshal(resp); mErr == nil {
						_, _ = fmt.Fprintf(stdout, "Content-Length: %d\r\n\r\n%s", len(b), b)
					}
					return 1
				}
				_ = enc.Encode(resp)
				continue
			}
			fmt.Fprintf(stderr, "mcp read error: %v\n", err)
			return 1
		}
		resp, shouldReply := handleMCPMessage(payload, httpClient)
		if shouldReply {
			if framed {
				b, mErr := json.Marshal(resp)
				if mErr != nil {
					fmt.Fprintf(stderr, "mcp marshal error: %v\n", mErr)
					return 1
				}
				if _, wErr := fmt.Fprintf(stdout, "Content-Length: %d\r\n\r\n%s", len(b), b); wErr != nil {
					fmt.Fprintf(stderr, "mcp write error: %v\n", wErr)
					return 1
				}
			} else {
				if wErr := enc.Encode(resp); wErr != nil {
					fmt.Fprintf(stderr, "mcp write error: %v\n", wErr)
					return 1
				}
			}
		}
	}
}

func handleMCPMessage(raw []byte, httpClient *http.Client) (mcpResponse, bool) {
	var req mcpRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return mcpResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &mcpError{Code: -32700, Message: "parse error"}}, true
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		id := req.ID
		if len(id) == 0 {
			id = json.RawMessage("null")
		}
		return mcpResponse{JSONRPC: "2.0", ID: id, Error: &mcpError{Code: -32600, Message: "invalid request"}}, true
	}
	if strings.HasPrefix(req.Method, "notifications/") || len(req.ID) == 0 {
		return mcpResponse{}, false
	}

	switch req.Method {
	case "initialize":
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "xerlint", "version": version},
			},
		}, true
	case "ping":
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}, true
	case "tools/list":
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": mcpToolsList()}}, true
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			return mcpResponse{JSONRPC: "2.0", ID: req.ID, Error: &mcpError{Code: -32602, Message: "invalid tools/call params"}}, true
		}
		res, rpcErr := executeMCPTool(params.Name, params.Arguments, httpClient)
		if rpcErr != nil {
			return mcpResponse{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}, true
		}
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: res}, true
	default:
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Error: &mcpError{Code: -32601, Message: "method not found"}}, true
	}
}

func mcpToolsList() []map[string]any {
	return []map[string]any{
		{
			"name":        "xer_check",
			"description": "Offline Primavera P6 .xer and MS Project MSPDI .xml validator: checks ERMHDR/%T/%F/%R framing, POBS bloat, CP1252 mojibake, XML DTD firewall, relational foreign keys, logic cycles, and date consistency. Offline local tool. For hosted Domain JSON conversion, schedule diffing, USACE/DOT profiles, and @in.xerhook.dev SMTP intake, use https://xerhook.dev.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"payload"},
				"properties": map[string]any{
					"payload": map[string]any{"type": "string", "description": "Raw .xer or MSPDI .xml schedule text"},
					"repair":  map[string]any{"type": "string", "description": "Optional repairs: mojibake, pobs, all"},
				},
			},
		},
		{
			"name":        "xer_dcma",
			"description": "Offline pure-int64 DCMA 14-Point schedule assessment (open ends, leads, lags, FS%, hard constraints, high/negative float, high duration, invalid dates, resources, missed tasks, Critical Path Test, CPLI, BEI) with letter grade A-F.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"payload"},
				"properties": map[string]any{
					"payload":           map[string]any{"type": "string"},
					"require_resources": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			"name":        "xer_clean",
			"description": "Offline P6 .xer scrubber stripping %T POBS (and optional RISKTYPE) bloat tables and repairing Windows-1252 encoding while preserving all schedule tables.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"payload"},
				"properties": map[string]any{
					"payload":         map[string]any{"type": "string"},
					"strip_pobs":      map[string]any{"type": "boolean"},
					"strip_risk":      map[string]any{"type": "boolean"},
					"repair_encoding": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			"name":        "xer_redact",
			"description": "Schedule-safe anonymizer replacing project, WBS, activity, resource, OBS, and UDF names with deterministic HMAC tokens (and optionally zeroing costs) while preserving IDs, logic, calendars, durations, and DCMA scores.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"payload"},
				"properties": map[string]any{
					"payload":     map[string]any{"type": "string"},
					"salt":        map[string]any{"type": "string"},
					"scrub_costs": map[string]any{"type": "boolean"},
					"strip_pobs":  map[string]any{"type": "boolean"},
				},
			},
		},
		{
			"name":        "xer_explain",
			"description": "Offline encyclopedia for Primavera P6 XER tables, task_type, status_code, pred_type, cstr_type, DCMA-01..DCMA-14 metrics, and xerlint diagnostic codes.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"query"},
				"properties": map[string]any{
					"query": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "xer_parse",
			"description": "Hosted XerHook API (/v1/parse): normalizes .xer or MSPDI .xml into canonical xerhook.schedule/v1 Domain JSON with resolved WBS tree, calendars, and profile audit (requires XERHOOK_API_KEY).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"payload"},
				"properties": map[string]any{
					"payload": map[string]any{"type": "string"},
					"profile": map[string]any{"type": "string", "description": "dcma14, usace_nas, dot_highway, owner_strict"},
					"repair":  map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "xer_diff",
			"description": "Hosted XerHook API (/v1/diff): compares baseline vs. update .xer/.xml schedules for finish slippage, logic changes, added hard constraints, float erosion, and DCMA deltas (requires XERHOOK_API_KEY).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"baseline", "update"},
				"properties": map[string]any{
					"baseline": map[string]any{"type": "string"},
					"update":   map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "xer_convert",
			"description": "Hosted XerHook API (/v1/convert): converts between P6 .xer, MS Project MSPDI .xml, and Domain JSON (requires XERHOOK_API_KEY).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"payload", "to"},
				"properties": map[string]any{
					"payload": map[string]any{"type": "string"},
					"to":      map[string]any{"type": "string", "description": "xer, mspdi, json"},
				},
			},
		},
	}
}

func mcpTextResult(text string, isErr bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isErr,
	}
}

func executeMCPTool(name string, rawArgs json.RawMessage, httpClient *http.Client) (map[string]any, *mcpError) {
	switch name {
	case "xer_check":
		var a struct {
			Payload string `json:"payload"`
			Repair  string `json:"repair"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Payload == "" {
			return nil, &mcpError{Code: -32602, Message: "missing payload"}
		}
		repMoji, repPOBS := parseRepairFlags(a.Repair)
		doc, err := xer.Parse([]byte(a.Payload), xer.ParseOptions{RepairMojibake: repMoji, StripPOBS: repPOBS})
		if err != nil {
			b, _ := json.Marshal(map[string]any{"ok": false, "error": err.Error()})
			return mcpTextResult(string(b), true), nil
		}
		fail := doc.HasErrors()
		b, _ := json.MarshalIndent(map[string]any{
			"ok":            !fail,
			"dialect":       doc.Dialect,
			"tasks":         len(doc.Tasks),
			"relationships": len(doc.Predecessors),
			"pobs":          doc.POBS,
			"repairs":       doc.Repairs,
			"diagnostics":   doc.Diagnostics,
		}, "", "  ")
		return mcpTextResult(string(b), fail), nil

	case "xer_dcma":
		var a struct {
			Payload          string `json:"payload"`
			RequireResources bool   `json:"require_resources"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Payload == "" {
			return nil, &mcpError{Code: -32602, Message: "missing payload"}
		}
		doc, err := xer.Parse([]byte(a.Payload), xer.ParseOptions{RepairMojibake: true})
		if err != nil {
			return mcpTextResult("parse error: "+err.Error(), true), nil
		}
		opts := dcma.DefaultOptions()
		opts.RequireResources = a.RequireResources
		rep := dcma.Assess(doc, opts)
		out := struct {
			dcma.Report
			Diagnostics []xer.Diagnostic `json:"diagnostics,omitempty"`
		}{
			Report:      rep,
			Diagnostics: doc.Diagnostics,
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		return mcpTextResult(string(b), doc.HasErrors()), nil

	case "xer_clean":
		var a struct {
			Payload        string `json:"payload"`
			StripPOBS      *bool  `json:"strip_pobs"`
			StripRisk      bool   `json:"strip_risk"`
			RepairEncoding *bool  `json:"repair_encoding"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Payload == "" {
			return nil, &mcpError{Code: -32602, Message: "missing payload"}
		}
		sp := true
		if a.StripPOBS != nil {
			sp = *a.StripPOBS
		}
		re := true
		if a.RepairEncoding != nil {
			re = *a.RepairEncoding
		}
		out, _, err := xer.CleanXER([]byte(a.Payload), xer.CleanOptions{
			StripPOBS:      sp,
			StripRiskType:  a.StripRisk,
			RepairMojibake: re,
		})
		if err != nil {
			return mcpTextResult("clean error: "+err.Error(), true), nil
		}
		return mcpTextResult(string(out), false), nil

	case "xer_redact":
		var a struct {
			Payload    string `json:"payload"`
			Salt       string `json:"salt"`
			ScrubCosts bool   `json:"scrub_costs"`
			StripPOBS  *bool  `json:"strip_pobs"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Payload == "" {
			return nil, &mcpError{Code: -32602, Message: "missing payload"}
		}
		sp := true
		if a.StripPOBS != nil {
			sp = *a.StripPOBS
		}
		out, _, err := redact.RedactXER([]byte(a.Payload), redact.Options{
			Salt:       a.Salt,
			ScrubCosts: a.ScrubCosts,
			StripPOBS:  sp,
		})
		if err != nil {
			return mcpTextResult("redact error: "+err.Error(), true), nil
		}
		return mcpTextResult(string(out), false), nil

	case "xer_explain":
		var a struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Query == "" {
			return nil, &mcpError{Code: -32602, Message: "missing query"}
		}
		res := dict.Lookup(a.Query)
		if len(res) == 0 {
			return mcpTextResult("No P6/DCMA dictionary match for "+a.Query, true), nil
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return mcpTextResult(string(b), false), nil

	case "xer_parse":
		var a struct {
			Payload string `json:"payload"`
			Profile string `json:"profile"`
			Repair  string `json:"repair"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Payload == "" {
			return nil, &mcpError{Code: -32602, Message: "missing payload"}
		}
		if a.Profile == "" {
			a.Profile = "dcma14"
		}
		if a.Repair == "" {
			a.Repair = "mojibake,pobs"
		}
		q := url.Values{}
		q.Set("profile", a.Profile)
		q.Set("repair", a.Repair)
		var out, errBuf bytes.Buffer
		code := callHostedAPI(apiEndpoint("")+"/v1/parse?"+q.Encode(), "text/plain; charset=utf-8", []byte(a.Payload), "", &out, &errBuf, httpClient)
		if code != 0 {
			msg := strings.TrimSpace(out.String() + " " + errBuf.String())
			return mcpTextResult(msg, true), nil
		}
		return mcpTextResult(out.String(), false), nil

	case "xer_diff":
		var a struct {
			Baseline string `json:"baseline"`
			Update   string `json:"update"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Baseline == "" || a.Update == "" {
			return nil, &mcpError{Code: -32602, Message: "missing baseline or update"}
		}
		body, _ := json.Marshal(map[string]string{
			"baseline_b64": base64.StdEncoding.EncodeToString([]byte(a.Baseline)),
			"update_b64":   base64.StdEncoding.EncodeToString([]byte(a.Update)),
		})
		var out, errBuf bytes.Buffer
		code := callHostedAPI(apiEndpoint("")+"/v1/diff", "application/json", body, "", &out, &errBuf, httpClient)
		if code != 0 {
			msg := strings.TrimSpace(out.String() + " " + errBuf.String())
			return mcpTextResult(msg, true), nil
		}
		return mcpTextResult(out.String(), false), nil

	case "xer_convert":
		var a struct {
			Payload string `json:"payload"`
			To      string `json:"to"`
			Repair  string `json:"repair"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil || a.Payload == "" || a.To == "" {
			return nil, &mcpError{Code: -32602, Message: "missing payload or to"}
		}
		q := url.Values{}
		q.Set("to", a.To)
		if a.Repair != "" {
			q.Set("repair", a.Repair)
		}
		var out, errBuf bytes.Buffer
		code := callHostedAPI(apiEndpoint("")+"/v1/convert?"+q.Encode(), "text/plain; charset=utf-8", []byte(a.Payload), "", &out, &errBuf, httpClient)
		if code != 0 {
			msg := strings.TrimSpace(out.String() + " " + errBuf.String())
			return mcpTextResult(msg, true), nil
		}
		return mcpTextResult(out.String(), false), nil

	default:
		return nil, &mcpError{Code: -32601, Message: "unknown tool: " + name}
	}
}
