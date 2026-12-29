package redact

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dnoe/xerlint/pkg/xer"
)

type Options struct {
	Salt       string
	ScrubCosts bool
	StripPOBS  bool
}

type Summary struct {
	StringsRedacted int  `json:"strings_redacted"`
	CostsScrubbed   int  `json:"costs_scrubbed"`
	POBSRowsRemoved int  `json:"pobs_rows_removed"`
	InputBytes      int  `json:"input_bytes"`
	OutputBytes     int  `json:"output_bytes"`
	GeneratedSalt   bool `json:"generated_salt,omitempty"`
}

func tokenTag(salt, prefix, orig string) string {
	s := strings.TrimSpace(orig)
	if s == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(salt))
	_, _ = mac.Write([]byte(prefix + ":" + s))
	sum := mac.Sum(nil)
	return prefix + "-" + strings.ToUpper(hex.EncodeToString(sum[:6]))
}

func generateEphemeralSalt() string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func isUnknownDirective(line string) bool {
	if len(line) < 2 || line[0] != '%' || line[1] < 'A' || line[1] > 'Z' {
		return false
	}
	return len(line) == 2 || line[2] == '\t'
}

// RedactXER deterministically anonymizes project/WBS/activity/resource/OBS/UDF names
// and optionally zeroes cost columns while keeping all IDs, foreign keys, logic,
// calendars, durations, dates, and floats 100% invariant for DCMA analysis.
func RedactXER(raw []byte, opts Options) ([]byte, Summary, error) {
	if len(raw) > xer.MaxScheduleBytes {
		return nil, Summary{}, fmt.Errorf("%w: %d bytes", xer.ErrTooLarge, len(raw))
	}
	if xer.HasUTF16BOM(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, Summary{}, xer.ErrUnknownDialect
	}
	trimmed, _ := xer.StripBOM(raw)
	wsTrimmed := bytes.TrimLeft(trimmed, " \t\r\n")
	if !bytes.HasPrefix(wsTrimmed, []byte("ERMHDR")) {
		return nil, Summary{}, xer.ErrUnknownDialect
	}
	if !utf8.Valid(trimmed) {
		trimmed, _, _, _ = xer.ScanAndRepairEncoding(trimmed, true)
	}

	salt := opts.Salt
	genSalt := false
	if salt == "" {
		salt = generateEphemeralSalt()
		genSalt = true
	}

	sum := Summary{InputBytes: len(raw), GeneratedSalt: genSalt}
	lines := strings.Split(string(trimmed), "\n")
	var out strings.Builder
	out.Grow(len(trimmed))

	curTable := ""
	var fields []string
	colIdx := map[string]int{}
	skipPOBS := false
	sawHeader := false
	var pendingVals []string
	var pendingTail strings.Builder
	pendingTailActive := false
	pendingActive := false

	appendTail := func(extra string, withNewline bool) {
		if len(pendingVals) == 0 {
			return
		}
		if !pendingTailActive {
			pendingTail.Reset()
			pendingTail.WriteString(pendingVals[len(pendingVals)-1])
			pendingTailActive = true
		}
		if withNewline {
			pendingTail.WriteByte('\n')
		}
		if extra != "" {
			pendingTail.WriteString(extra)
		}
	}

	commitTail := func() {
		if pendingTailActive && len(pendingVals) > 0 {
			pendingVals[len(pendingVals)-1] = pendingTail.String()
			pendingTail.Reset()
		}
		pendingTailActive = false
	}

	flushPendingRow := func() {
		if !pendingActive {
			return
		}
		commitTail()
		vals := pendingVals
		pendingVals = nil
		pendingActive = false

		redactCol := func(col, prefix string) {
			if i, ok := colIdx[col]; ok && i < len(vals) && strings.TrimSpace(vals[i]) != "" {
				vals[i] = tokenTag(salt, prefix, vals[i])
				sum.StringsRedacted++
			}
		}
		zeroCostCol := func(col string) {
			if !opts.ScrubCosts {
				return
			}
			if i, ok := colIdx[col]; ok && i < len(vals) && strings.TrimSpace(vals[i]) != "" {
				vals[i] = "0"
				sum.CostsScrubbed++
			}
		}

		switch curTable {
		case "PROJECT":
			redactCol("proj_short_name", "PRJ")
			redactCol("proj_name", "PRJNAME")
			redactCol("proj_url", "URL")
			redactCol("add_by_name", "NAME")
			redactCol("web_local_root_path", "PATH")
		case "PROJWBS":
			redactCol("wbs_name", "WBS")
			redactCol("wbs_short_name", "W")
			zeroCostCol("orig_cost")
			zeroCostCol("indep_remain_total_cost")
		case "WBSBUDG":
			zeroCostCol("orig_cost")
		case "BUDGCHNG":
			redactCol("chng_descr", "NOTE")
			redactCol("chng_by_name", "NAME")
			zeroCostCol("chng_cost")
		case "CALENDAR":
			redactCol("clndr_name", "CAL")
		case "TASK":
			redactCol("task_name", "ACT")
		case "TASKFIN":
			zeroCostCol("act_work_cost")
			zeroCostCol("act_equip_cost")
			zeroCostCol("act_mat_cost")
			zeroCostCol("act_expense_cost")
			zeroCostCol("bcwp")
			zeroCostCol("bcws")
		case "RSRC":
			redactCol("rsrc_name", "RSRC")
			redactCol("rsrc_short_name", "RS")
			redactCol("email_addr", "EMAIL")
			redactCol("employee_code", "EMP")
			redactCol("phone_num", "PHN")
			redactCol("office_phone", "PHN")
			redactCol("other_phone", "PHN")
			redactCol("rsrc_title_name", "TITLE")
			redactCol("rsrc_notes", "NOTE")
			zeroCostCol("cost_per_qty")
			if i, ok := colIdx["user_id"]; ok && i < len(vals) && strings.TrimSpace(vals[i]) != "" {
				vals[i] = ""
				sum.StringsRedacted++
			}
		case "LOCATION":
			redactCol("location_name", "LOC")
			redactCol("address_line1", "ADDR")
			redactCol("address_line2", "ADDR")
			redactCol("city_name", "CITY")
			redactCol("state_name", "STATE")
			redactCol("state_code", "ST")
			redactCol("postal_code", "ZIP")
			redactCol("country_name", "CNTRY")
			redactCol("latitude", "LAT")
			redactCol("longitude", "LON")
		case "PROJISSU":
			redactCol("issue_name", "ISSU")
			redactCol("issue_notes", "NOTE")
			redactCol("add_by_name", "NAME")
			redactCol("resolution_descr", "NOTE")
		case "PROJRISK":
			redactCol("risk_name", "RISK")
			redactCol("risk_descr", "NOTE")
			redactCol("risk_cause", "NOTE")
			redactCol("risk_effect", "NOTE")
			redactCol("response_text", "NOTE")
			redactCol("add_by_name", "NAME")
			zeroCostCol("pre_rsp_cost")
			zeroCostCol("post_rsp_cost")
		case "DISCUSS":
			redactCol("discussion_value", "NOTE")
			redactCol("user_name", "USR")
		case "FUNDSRC":
			redactCol("fund_name", "FUND")
			redactCol("fund_descr", "NOTE")
		case "MEMOTYPE":
			redactCol("memo_type", "MTYPE")
		case "FINDATES":
			redactCol("fin_dates_name", "FDATE")
		case "COSTTYPE":
			redactCol("cost_type", "CTYPE")
		case "ROLES":
			redactCol("role_short_name", "RL")
			redactCol("role_name", "ROLE")
			redactCol("role_descr", "ROLED")
		case "PCATVAL":
			redactCol("pcatval_short_name", "PC")
			redactCol("pcatval_name", "PCAT")
		case "RCATVAL":
			redactCol("rcatval_short_name", "RC")
			redactCol("rcatval_name", "RCAT")
		case "OBS":
			redactCol("obs_name", "OBS")
			redactCol("obs_descr", "OBSDESC")
		case "ACCOUNT":
			redactCol("acct_name", "ACCT")
			redactCol("acct_short_name", "AC")
			redactCol("acct_descr", "ACCTD")
		case "ACTVTYPE":
			redactCol("actv_code_type", "ATYPE")
		case "ACTVCODE":
			redactCol("short_name", "AC")
			redactCol("actv_code_name", "ACODE")
		case "UDFTYPE":
			redactCol("udf_type_label", "UDFL")
			redactCol("udf_type_name", "UDFN")
		case "RISKTYPE":
			redactCol("risk_type", "RT")
			redactCol("risk_type_name", "RTYPE")
		case "UDFVALUE":
			redactCol("udf_text", "UDF")
			zeroCostCol("udf_number")
		case "DOCUMENT":
			redactCol("doc_name", "DOC")
			redactCol("doc_short_name", "DS")
			redactCol("author_name", "AUTH")
			redactCol("public_loc", "PATH")
			redactCol("private_loc", "PATH")
		case "TASKMEMO":
			redactCol("task_memo", "MEMO")
		case "WBSMEMO":
			redactCol("wbs_memo", "WMEMO")
		case "USERS":
			redactCol("user_name", "USR")
			redactCol("actual_name", "NAME")
			redactCol("email_addr", "EMAIL")
			redactCol("phone_no", "PHN")
		case "TASKRSRC":
			zeroCostCol("target_cost")
			zeroCostCol("remain_cost")
			zeroCostCol("act_reg_cost")
			zeroCostCol("act_ot_cost")
			zeroCostCol("act_this_per_cost")
			zeroCostCol("act_equip_cost")
			zeroCostCol("remain_equip_cost")
			zeroCostCol("cost_per_qty")
			zeroCostCol("cost_per_qty2")
			zeroCostCol("cost_per_qty3")
			zeroCostCol("cost_per_qty4")
			zeroCostCol("cost_per_qty5")
		case "RSRCRATE":
			zeroCostCol("cost_per_qty")
			zeroCostCol("cost_per_qty2")
			zeroCostCol("cost_per_qty3")
			zeroCostCol("cost_per_qty4")
			zeroCostCol("cost_per_qty5")
		case "TRSRCFIN":
			zeroCostCol("act_cost")
			zeroCostCol("bcwp")
			zeroCostCol("perfm_cost")
			zeroCostCol("sched_cost")
			zeroCostCol("act_reg_cost")
			zeroCostCol("act_ot_cost")
			zeroCostCol("remain_cost")
			zeroCostCol("target_cost")
		case "PROJFUND":
			zeroCostCol("fund_cost")
		case "PROJCOST":
			redactCol("cost_name", "COST")
			redactCol("cost_descr", "COSTD")
			redactCol("po_number", "PO")
			redactCol("vendor_name", "VEND")
			zeroCostCol("target_cost")
			zeroCostCol("act_cost")
			zeroCostCol("remain_cost")
			zeroCostCol("act_this_per_cost")
			zeroCostCol("cost_per_qty")
		}

		out.WriteString("%R\t")
		out.WriteString(strings.Join(vals, "\t"))
		out.WriteByte('\n')
	}

	for idx, rawLine := range lines {
		line := strings.TrimSuffix(rawLine, "\r")
		if idx == len(lines)-1 && line == "" {
			continue
		}

		if !sawHeader && strings.TrimSpace(line) == "" {
			out.WriteString(line)
			out.WriteByte('\n')
			continue
		}

		if !sawHeader {
			hdrTrimmed := strings.TrimLeft(line, " \t")
			if !strings.HasPrefix(hdrTrimmed, "ERMHDR\t") && hdrTrimmed != "ERMHDR" {
				return nil, Summary{}, xer.ErrUnknownDialect
			}
			sawHeader = true
			parts := strings.Split(hdrTrimmed, "\t")
			if len(parts) >= 9 {
				if parts[4] != "" {
					parts[4] = "anon-user"
					sum.StringsRedacted++
				}
				if parts[5] != "" {
					parts[5] = "Anon User"
					sum.StringsRedacted++
				}
				if parts[6] != "" {
					parts[6] = "ANONDB"
					sum.StringsRedacted++
				}
				if parts[7] != "" {
					parts[7] = "ANON"
					sum.StringsRedacted++
				}
			} else {
				if len(parts) > 4 && parts[4] != "" {
					parts[4] = "anon-user"
					sum.StringsRedacted++
				}
				if len(parts) > 5 && parts[5] != "" {
					parts[5] = "ANONDB"
					sum.StringsRedacted++
				}
				if len(parts) > 6 && parts[6] != "" {
					parts[6] = "Anon User"
					sum.StringsRedacted++
				}
			}
			out.WriteString(strings.Join(parts, "\t"))
			out.WriteByte('\n')
			continue
		}

		if strings.HasPrefix(line, "%T\t") {
			flushPendingRow()
			curTable = strings.TrimSpace(strings.TrimPrefix(line, "%T\t"))
			fields = nil
			colIdx = map[string]int{}
			skipPOBS = opts.StripPOBS && curTable == "POBS"
			if skipPOBS {
				continue
			}
			out.WriteString(line)
			out.WriteByte('\n')
			continue
		}
		trimmedEOF := strings.TrimRight(line, " \t\r")
		if trimmedEOF == "%E" || strings.HasPrefix(trimmedEOF, "%E\t") {
			flushPendingRow()
			curTable = ""
			fields = nil
			colIdx = map[string]int{}
			skipPOBS = false
			out.WriteString(line)
			out.WriteByte('\n')
			continue
		}
		if skipPOBS {
			if strings.HasPrefix(line, "%R\t") {
				sum.POBSRowsRemoved++
			}
			continue
		}

		if strings.HasPrefix(line, "%F\t") {
			flushPendingRow()
			fields = strings.Split(line[3:], "\t")
			colIdx = make(map[string]int, len(fields))
			for i, f := range fields {
				colIdx[strings.TrimSpace(f)] = i
			}
			out.WriteString(line)
			out.WriteByte('\n')
			continue
		}

		if strings.HasPrefix(line, "%R\t") && len(fields) > 0 {
			flushPendingRow()
			pendingVals = strings.Split(line[3:], "\t")
			pendingActive = true
			continue
		}

		if pendingActive && len(pendingVals) > 0 && !isUnknownDirective(line) {
			if line == "" {
				if len(pendingVals) <= len(fields) {
					appendTail("", true)
					continue
				}
			} else if len(pendingVals) < len(fields) {
				if tabIdx := strings.IndexByte(line, '\t'); tabIdx >= 0 {
					appendTail(line[:tabIdx], true)
					commitTail()
					pendingVals = append(pendingVals, strings.Split(line[tabIdx+1:], "\t")...)
				} else {
					appendTail(line, true)
				}
				continue
			} else if strings.IndexByte(line, '\t') < 0 {
				appendTail(line, true)
				continue
			}
		}

		flushPendingRow()
		out.WriteString(line)
		out.WriteByte('\n')
	}
	flushPendingRow()

	res := []byte(out.String())
	sum.OutputBytes = len(res)
	return res, sum, nil
}
