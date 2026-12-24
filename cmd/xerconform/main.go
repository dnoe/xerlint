package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/dnoe/xerlint/conformance"
)

var (
	version = "0.1.5"
	commit  = "dev"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("xerconform", flag.ContinueOnError)
	fs.SetOutput(stderr)
	target := fs.String("target", "", "Live XerHook API base URL (omit for offline conformance suite)")
	webURL := fs.String("web", "", "Live XerHook web URL (defaults to --target)")
	profiles := fs.String("profile", "", "Comma-separated profiles (public,parse,diff,convert,all)")
	filter := fs.String("filter", "", "Filter case names by substring")
	jsonOut := fs.Bool("json", false, "Emit JSON report")
	showVer := fs.Bool("version", false, "Print version")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *showVer {
		fmt.Fprintf(stdout, "xerconform %s (%s)\n", version, commit)
		return 0
	}

	var profList []string
	if strings.TrimSpace(*profiles) != "" {
		profList = strings.Split(*profiles, ",")
	}
	cfg := conformance.Config{
		BaseURL:  *target,
		WebURL:   *webURL,
		APIKey:   strings.TrimSpace(os.Getenv("XERHOOK_API_KEY")),
		Profiles: profList,
		Filter:   *filter,
	}

	var rep *conformance.SuiteReport
	var err error
	if strings.TrimSpace(*target) == "" {
		rep, err = conformance.RunOffline(cfg)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		rep, err = conformance.Run(ctx, cfg)
	}
	if err != nil {
		fmt.Fprintf(stderr, "xerconform error: %v\n", err)
		return 2
	}

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		for _, r := range rep.Results {
			fmt.Fprintf(stdout, "[%s] %-36s (%dms) %s\n", strings.ToUpper(r.Status), r.Name, r.DurationMs, r.Reason)
		}
		fmt.Fprintf(stdout, "\nPassed: %d  Failed: %d  Skipped: %d\n", rep.Passed, rep.Failed, rep.Skipped)
	}
	if rep.Failed > 0 {
		return 1
	}
	if rep.Passed == 0 && rep.Failed == 0 {
		fmt.Fprintln(stderr, "xerconform: no conformance cases matched")
		return 1
	}
	return 0
}
