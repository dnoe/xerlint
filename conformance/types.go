package conformance

import "net/http"

const (
	ProfilePublic  = "public"
	ProfileParse   = "parse"
	ProfileDiff    = "diff"
	ProfileConvert = "convert"
	ProfileAll     = "all"
)

type Config struct {
	BaseURL    string
	WebURL     string
	APIKey     string
	Profiles   []string
	Filter     string
	HTTPClient *http.Client
	UserAgent  string
}

type CaseResult struct {
	Name        string `json:"name"`
	Profile     string `json:"profile"`
	Status      string `json:"status"` // pass, fail, skip
	Reason      string `json:"reason,omitempty"`
	DurationMs  int64  `json:"duration_ms"`
	UnitsBilled int64  `json:"units_billed,omitempty"`
}

type SuiteReport struct {
	BaseURL          string       `json:"base_url"`
	WebURL           string       `json:"web_url"`
	Profiles         []string     `json:"profiles"`
	StartedAt        string       `json:"started_at"`
	Passed           int          `json:"passed"`
	Failed           int          `json:"failed"`
	Skipped          int          `json:"skipped"`
	TotalUnitsBilled int64        `json:"total_units_billed"`
	Results          []CaseResult `json:"results"`
}
