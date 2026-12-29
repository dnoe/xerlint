package dcma

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/dnoe/xerlint/pkg/xer"
)

type Options struct {
	MaxDurationDays  int64 // default 44 working days
	MaxFloatDays     int64 // default 44 working days
	MaxOpenEndBps    int64 // default 500 (5.00%)
	MaxLagBps        int64 // default 500 (5.00%)
	MinFSBps         int64 // default 9000 (90.00%)
	MaxConstraintBps int64 // default 500 (5.00%)
	MaxHighFloatBps  int64 // default 500 (5.00%)
	MaxHighDurBps    int64 // default 500 (5.00%)
	MaxMissedBps     int64 // default 500 (5.00%)
	MinCPLIE4        int64 // default 9500 (0.9500)
	MinBEIE4         int64 // default 9500 (0.9500)
	RequireResources bool  // if true, DCMA-10 counts in grade even when schedule has 0 TASKRSRC rows
	ExactThresholds  bool  // when true, explicit 0% Bps/E4 thresholds are preserved rather than defaulted
}

func DefaultOptions() Options {
	return Options{
		MaxDurationDays:  44,
		MaxFloatDays:     44,
		MaxOpenEndBps:    500,
		MaxLagBps:        500,
		MinFSBps:         9000,
		MaxConstraintBps: 500,
		MaxHighFloatBps:  500,
		MaxHighDurBps:    500,
		MaxMissedBps:     500,
		MinCPLIE4:        9500,
		MinBEIE4:         9500,
		ExactThresholds:  true,
	}
}

type Metric struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Category           string   `json:"category"`
	Applicable         bool     `json:"applicable"`
	Pass               bool     `json:"pass"`
	Numerator          int64    `json:"numerator"`
	Denominator        int64    `json:"denominator"`
	RatioBps           int64    `json:"ratio_bps,omitempty"`
	IndexE4            int64    `json:"index_e4,omitempty"`
	Target             string   `json:"target"`
	Actual             string   `json:"actual"`
	Summary            string   `json:"summary"`
	OffendingTaskCodes []string `json:"offending_task_codes,omitempty"`
}

type Report struct {
	TotalActivities      int      `json:"total_activities"`
	IncompleteActivities int      `json:"incomplete_activities"`
	CompletedActivities  int      `json:"completed_activities"`
	TotalRelationships   int      `json:"total_relationships"`
	ResourceLoaded       bool     `json:"resource_loaded"`
	BaselineLoaded       bool     `json:"baseline_loaded"`
	DataDate             string   `json:"data_date,omitempty"`
	ApplicableChecks     int      `json:"applicable_checks"`
	PassedChecks         int      `json:"passed_checks"`
	ScoreBps             int64    `json:"score_bps"`
	Grade                string   `json:"grade"`
	CriticalPathMinutes  int64    `json:"critical_path_minutes"`
	ProjectFloatMinutes  int64    `json:"project_float_minutes"`
	Metrics              []Metric `json:"metrics"`
}

func (o Options) withDefaults() Options {
	d := DefaultOptions()
	if o.MaxDurationDays <= 0 {
		o.MaxDurationDays = d.MaxDurationDays
	}
	if o.MaxFloatDays <= 0 {
		o.MaxFloatDays = d.MaxFloatDays
	}
	unset := func(v int64) bool {
		if o.ExactThresholds {
			return v < 0
		}
		return v <= 0
	}
	if unset(o.MaxOpenEndBps) {
		o.MaxOpenEndBps = d.MaxOpenEndBps
	}
	if unset(o.MaxLagBps) {
		o.MaxLagBps = d.MaxLagBps
	}
	if unset(o.MinFSBps) {
		o.MinFSBps = d.MinFSBps
	}
	if unset(o.MaxConstraintBps) {
		o.MaxConstraintBps = d.MaxConstraintBps
	}
	if unset(o.MaxHighFloatBps) {
		o.MaxHighFloatBps = d.MaxHighFloatBps
	}
	if unset(o.MaxHighDurBps) {
		o.MaxHighDurBps = d.MaxHighDurBps
	}
	if unset(o.MaxMissedBps) {
		o.MaxMissedBps = d.MaxMissedBps
	}
	if unset(o.MinCPLIE4) {
		o.MinCPLIE4 = d.MinCPLIE4
	}
	if unset(o.MinBEIE4) {
		o.MinBEIE4 = d.MinBEIE4
	}
	return o
}

func isHardConstraint(c string) bool {
	switch c {
	case "CS_MSO", "CS_MFO", "CS_MANDSTART", "CS_MANDFIN", "CS_MEO", "CS_MSOB", "CS_MEOB", "CS_SNLT", "CS_FNLT":
		return true
	default:
		return false
	}
}

func isMilestoneOrSummaryOrLOE(taskType string) bool {
	switch taskType {
	case "TT_Mile", "TT_FinMile", "TT_WBS", "TT_LOE":
		return true
	default:
		return false
	}
}

func isSummaryOrLOE(taskType string) bool {
	return taskType == "TT_WBS" || taskType == "TT_LOE"
}

func appendLimited(dst []string, val string) []string {
	if val == "" || len(dst) >= 50 {
		return dst
	}
	for _, x := range dst {
		if x == val {
			return dst
		}
	}
	return append(dst, val)
}

func ratioBps(num, den int64) int64 {
	if den <= 0 || num <= 0 {
		return 0
	}
	return (num*10000 + den/2) / den
}

func formatBpsPct(bps int64) string {
	return fmt.Sprintf("%d.%02d%%", bps/100, bps%100)
}

// Assess computes the DCMA 14-Point schedule assessment using strictly int64 arithmetic.
func Assess(doc *xer.Document, opts Options) Report {
	opts = opts.withDefaults()
	rep := Report{}
	if doc == nil {
		return rep
	}

	calMap := make(map[string]*xer.Calendar, len(doc.Calendars))
	var defaultCal *xer.Calendar
	for i := range doc.Calendars {
		c := &doc.Calendars[i]
		calMap[c.ClndrID] = c
		if c.IsDefault || defaultCal == nil {
			defaultCal = c
		}
	}
	primaryProjs := doc.PrimaryProjectIDs()
	inScope := func(projID string) bool {
		return len(primaryProjs) == 0 || projID == "" || primaryProjs[projID]
	}

	projMap := make(map[string]*xer.Project, len(doc.Projects))
	var dataDate *time.Time
	for i := range doc.Projects {
		p := &doc.Projects[i]
		if !inScope(p.ProjID) {
			continue
		}
		projMap[p.ProjID] = p
		if p.LastRecalcTime != nil && (dataDate == nil || p.LastRecalcTime.After(*dataDate)) {
			t := *p.LastRecalcTime
			dataDate = &t
			rep.DataDate = p.LastRecalcDate
		}
	}

	// Predecessor / Successor maps
	hasPred := make(map[string]bool, len(doc.Tasks))
	hasSucc := make(map[string]bool, len(doc.Tasks))
	hasFinishSucc := make(map[string]bool, len(doc.Tasks))
	var leadsCount, lagsCount, fsCount, sfCount int64
	var leadCodes, lagCodes []string

	allTaskByID := make(map[string]xer.Task, len(doc.Tasks))
	inScopeTaskID := make(map[string]bool, len(doc.Tasks))
	for _, t := range doc.Tasks {
		allTaskByID[t.TaskID] = t
		if inScope(t.ProjID) {
			inScopeTaskID[t.TaskID] = true
		}
	}

	var activeRelCount int64
	for _, pr := range doc.Predecessors {
		pTask, okPred := allTaskByID[pr.PredTaskID]
		sTask, okSucc := allTaskByID[pr.TaskID]
		if !okPred || !okSucc {
			continue
		}
		if isSummaryOrLOE(pTask.TaskType) || isSummaryOrLOE(sTask.TaskType) {
			continue
		}
		hasPred[pr.TaskID] = true
		hasSucc[pr.PredTaskID] = true
		if pr.PredType == "" || pr.PredType == "PR_FS" || pr.PredType == "PR_FF" {
			hasFinishSucc[pr.PredTaskID] = true
		}
		if !inScopeTaskID[pr.PredTaskID] || !inScopeTaskID[pr.TaskID] {
			continue
		}
		if pTask.StatusCode == "TK_Complete" && sTask.StatusCode == "TK_Complete" {
			continue
		}
		activeRelCount++
		label := pTask.TaskCode + "->" + sTask.TaskCode
		if pr.LagMin < 0 {
			leadsCount++
			leadCodes = appendLimited(leadCodes, label)
		} else if pr.LagMin > 0 {
			lagsCount++
			lagCodes = appendLimited(lagCodes, label)
		}
		if pr.PredType == "PR_FS" || pr.PredType == "" {
			fsCount++
		} else if pr.PredType == "PR_SF" {
			sfCount++
		}
	}

	rsrcAssigned := make(map[string]bool, len(doc.TaskResources))
	primaryRsrcAssignments := 0
	for _, tr := range doc.TaskResources {
		if !inScopeTaskID[tr.TaskID] || strings.TrimSpace(tr.RsrcID) == "" {
			continue
		}
		rsrcAssigned[tr.TaskID] = true
		primaryRsrcAssignments++
	}

	// NIT-1111: Identify at most one project start milestone (earliest TT_Mile)
	// and one project finish milestone (latest TT_FinMile) per primary project
	// to exempt from DCMA-01 predecessor/successor requirements, so intermediate
	// unlinked milestones are flagged properly.
	startTimeFor := func(t *xer.Task) *time.Time {
		if t.EarlyStartTime != nil {
			return t.EarlyStartTime
		}
		if t.TargetStartTime != nil {
			return t.TargetStartTime
		}
		return t.ActualStartTime
	}
	finishTimeFor := func(t *xer.Task) *time.Time {
		if t.EarlyEndTime != nil {
			return t.EarlyEndTime
		}
		if t.TargetEndTime != nil {
			return t.TargetEndTime
		}
		return t.ActualEndTime
	}
	exemptStartMile := make(map[string]string)
	exemptStartTime := make(map[string]*time.Time)
	exemptFinishMile := make(map[string]string)
	exemptFinishTime := make(map[string]*time.Time)
	for i := range doc.Tasks {
		t := &doc.Tasks[i]
		if !inScope(t.ProjID) {
			continue
		}
		switch t.TaskType {
		case "TT_Mile":
			st := startTimeFor(t)
			curID, exists := exemptStartMile[t.ProjID]
			curTime := exemptStartTime[t.ProjID]
			better := !exists
			if exists {
				if st != nil && curTime == nil {
					better = true
				} else if st != nil && curTime != nil && st.Before(*curTime) {
					better = true
				} else if st == nil && curTime == nil && curID == "" {
					better = true
				}
			}
			if better {
				exemptStartMile[t.ProjID] = t.TaskID
				exemptStartTime[t.ProjID] = st
			}
		case "TT_FinMile":
			ft := finishTimeFor(t)
			_, exists := exemptFinishMile[t.ProjID]
			curTime := exemptFinishTime[t.ProjID]
			better := !exists
			if exists {
				if ft != nil && curTime == nil {
					better = true
				} else if ft != nil && curTime != nil && (ft.After(*curTime) || ft.Equal(*curTime)) {
					better = true
				} else if ft == nil && curTime == nil {
					better = true
				}
			}
			if better {
				exemptFinishMile[t.ProjID] = t.TaskID
				exemptFinishTime[t.ProjID] = ft
			}
		}
	}
	// If a project has no TT_FinMile, allow its latest terminal TT_Mile (with a predecessor and no successor)
	// to serve as the exempt project finish milestone for DCMA-01.
	hasExplicitFinMile := make(map[string]bool, len(exemptFinishMile))
	for pid, id := range exemptFinishMile {
		if id != "" {
			hasExplicitFinMile[pid] = true
		}
	}
	for i := range doc.Tasks {
		t := &doc.Tasks[i]
		if !inScope(t.ProjID) || t.TaskType != "TT_Mile" {
			continue
		}
		if hasExplicitFinMile[t.ProjID] {
			continue
		}
		if !hasPred[t.TaskID] || hasSucc[t.TaskID] {
			continue
		}
		ft := finishTimeFor(t)
		_, exists := exemptFinishMile[t.ProjID]
		curTime := exemptFinishTime[t.ProjID]
		if !exists || (ft != nil && (curTime == nil || ft.After(*curTime) || ft.Equal(*curTime))) {
			exemptFinishMile[t.ProjID] = t.TaskID
			exemptFinishTime[t.ProjID] = ft
		}
	}

	var incompleteNonWBS, incompleteLogicEligible, incompleteNonMilestone, incompleteNoRsrc int64
	var openEnds, hardCstr, highFloat, negFloat, highDur, invalidDates int64
	var missedTasks, baselineDue, baselineTotal int64
	var completedCount, beiCompleted, incompleteCount int64
	var openEndCodes, hardCstrCodes, highFloatCodes, negFloatCodes, highDurCodes, invalidDateCodes, noRsrcCodes, missedCodes []string

	var maxEarlyEnd *time.Time
	var minCritFloat int64
	var minCritFloatDaysE4 int64
	hasCritFloat := false

	projDataDate := func(projID string) *time.Time {
		if p := projMap[projID]; p != nil && p.LastRecalcTime != nil {
			return p.LastRecalcTime
		}
		return dataDate
	}

	addSat := func(a, b int64) int64 {
		if b > 0 && a > math.MaxInt64-b {
			return math.MaxInt64
		}
		if b < 0 && a < math.MinInt64-b {
			return math.MinInt64
		}
		return a + b
	}
	scaleDivRoundSat := func(v, mul, div int64) int64 {
		if v == 0 || mul == 0 || div <= 0 {
			return 0
		}
		neg := v < 0
		var av uint64
		if neg {
			av = uint64(-(v + 1)) + 1
		} else {
			av = uint64(v)
		}
		umul := uint64(mul)
		udiv := uint64(div)
		q := av / udiv
		r := av % udiv
		if q > uint64(math.MaxInt64)/umul {
			if neg {
				return math.MinInt64
			}
			return math.MaxInt64
		}
		hi := q * umul
		var lo uint64
		if r > (math.MaxUint64-udiv/2)/umul {
			lo = (r/udiv)*umul + ((r%udiv)*umul+udiv/2)/udiv
		} else {
			lo = (r*umul + udiv/2) / udiv
		}
		if hi > uint64(math.MaxInt64)-lo {
			if neg {
				return math.MinInt64
			}
			return math.MaxInt64
		}
		res := int64(hi + lo)
		if neg {
			return -res
		}
		return res
	}
	toDaysE4 := func(mins, mpd int64) int64 {
		if mpd <= 0 {
			mpd = 480
		}
		return scaleDivRoundSat(mins, 10000, mpd)
	}

	for _, t := range doc.Tasks {
		if !inScope(t.ProjID) || t.TaskType == "TT_WBS" {
			continue
		}
		rep.TotalActivities++
		taskDD := projDataDate(t.ProjID)
		isComplete := t.StatusCode == "TK_Complete"
		if isComplete {
			completedCount++
			if !isSummaryOrLOE(t.TaskType) && t.TargetEndTime != nil {
				if taskDD == nil || t.ActualEndTime == nil || !t.ActualEndTime.After(*taskDD) {
					beiCompleted++
				}
			}
		} else {
			incompleteCount++
		}

		cal := calMap[t.ClndrID]
		if cal == nil {
			cal = defaultCal
		}
		minPerDay := int64(480)
		if cal != nil && cal.MinutesPerDay > 0 {
			minPerDay = cal.MinutesPerDay
		}

		if !isSummaryOrLOE(t.TaskType) && t.TargetEndTime != nil {
			baselineTotal++
			if taskDD != nil && !t.TargetEndTime.After(*taskDD) {
				baselineDue++
				missed := !isComplete
				if isComplete {
					if t.ActualEndTime != nil && t.ActualEndTime.After(*t.TargetEndTime) {
						missed = true
					} else if t.ActualEndTime == nil && t.EarlyEndTime != nil && t.EarlyEndTime.After(*t.TargetEndTime) {
						missed = true
					}
				}
				if missed {
					missedTasks++
					missedCodes = appendLimited(missedCodes, t.TaskCode)
				}
			}
		}

		if !isComplete && t.TaskType != "TT_LOE" && t.EarlyEndTime != nil && (maxEarlyEnd == nil || t.EarlyEndTime.After(*maxEarlyEnd)) {
			et := *t.EarlyEndTime
			maxEarlyEnd = &et
		}

		// Invalid dates (applies to all in-scope activities)
		taskInvalidDate := false
		if p := projMap[t.ProjID]; p != nil && p.LastRecalcTime != nil {
			dd := *p.LastRecalcTime
			if (t.ActualStartTime != nil && t.ActualStartTime.After(dd)) || (t.ActualEndTime != nil && t.ActualEndTime.After(dd)) {
				taskInvalidDate = true
			}
			if !isComplete {
				if t.StatusCode == "TK_Active" {
					if (t.EarlyEndTime != nil && t.EarlyEndTime.Before(dd)) || (t.RestartTime != nil && t.RestartTime.Before(dd)) {
						taskInvalidDate = true
					}
				} else if (t.EarlyStartTime != nil && t.EarlyStartTime.Before(dd)) || (t.EarlyEndTime != nil && t.EarlyEndTime.Before(dd)) {
					taskInvalidDate = true
				}
			}
		}
		if (t.EarlyStartTime != nil && t.EarlyEndTime != nil && t.EarlyEndTime.Before(*t.EarlyStartTime)) ||
			(t.ActualStartTime != nil && t.ActualEndTime != nil && t.ActualEndTime.Before(*t.ActualStartTime)) {
			taskInvalidDate = true
		}
		if taskInvalidDate {
			invalidDates++
			invalidDateCodes = appendLimited(invalidDateCodes, t.TaskCode)
		}

		if isComplete {
			continue
		}

		// Incomplete checks
		incompleteNonWBS++
		if !isSummaryOrLOE(t.TaskType) {
			missingPred := !hasPred[t.TaskID] && !(t.TaskType == "TT_Mile" && exemptStartMile[t.ProjID] == t.TaskID)
			exemptFin := (t.TaskType == "TT_FinMile" || t.TaskType == "TT_Mile") && exemptFinishMile[t.ProjID] == t.TaskID
			missingSucc := !hasFinishSucc[t.TaskID] && !exemptFin
			if missingPred || missingSucc {
				openEnds++
				openEndCodes = appendLimited(openEndCodes, t.TaskCode)
			}
			incompleteLogicEligible++

			if isHardConstraint(t.ConstraintType) || isHardConstraint(t.ConstraintType2) {
				hardCstr++
				hardCstrCodes = appendLimited(hardCstrCodes, t.TaskCode)
			}

			if t.HasTotalFloat {
				tfDaysE4 := toDaysE4(t.TotalFloatMin, minPerDay)
				if !hasCritFloat || tfDaysE4 < minCritFloatDaysE4 {
					minCritFloatDaysE4 = tfDaysE4
					minCritFloat = t.TotalFloatMin
					hasCritFloat = true
				}
				if t.TotalFloatMin > opts.MaxFloatDays*minPerDay {
					highFloat++
					highFloatCodes = appendLimited(highFloatCodes, t.TaskCode)
				}
				if t.TotalFloatMin < 0 {
					negFloat++
					negFloatCodes = appendLimited(negFloatCodes, t.TaskCode)
				}
			}

			maxDur := t.TargetDrtnMin
			if t.RemainDrtnMin > maxDur {
				maxDur = t.RemainDrtnMin
			}
			if maxDur > opts.MaxDurationDays*minPerDay && !isMilestoneOrSummaryOrLOE(t.TaskType) {
				highDur++
				highDurCodes = appendLimited(highDurCodes, t.TaskCode)
			}
		}

		if !isMilestoneOrSummaryOrLOE(t.TaskType) {
			incompleteNonMilestone++
			if !rsrcAssigned[t.TaskID] && t.PrimaryRsrcID == "" {
				incompleteNoRsrc++
				noRsrcCodes = appendLimited(noRsrcCodes, t.TaskCode)
			}
		}
	}

	_ = incompleteNonWBS
	rep.IncompleteActivities = int(incompleteCount)
	rep.CompletedActivities = int(completedCount)
	rep.TotalRelationships = int(activeRelCount)
	rep.ResourceLoaded = primaryRsrcAssignments > 0
	rep.BaselineLoaded = baselineTotal > 0

	// 1. Logic (Open Ends)
	m1Ratio := ratioBps(openEnds, incompleteLogicEligible)
	m1 := Metric{
		ID:                 "DCMA-01",
		Name:               "Logic (Open Ends)",
		Category:           "logic",
		Applicable:         incompleteLogicEligible > 0,
		Pass:               incompleteLogicEligible == 0 || m1Ratio <= opts.MaxOpenEndBps,
		Numerator:          openEnds,
		Denominator:        incompleteLogicEligible,
		RatioBps:           m1Ratio,
		Target:             "<= " + formatBpsPct(opts.MaxOpenEndBps),
		Actual:             formatBpsPct(m1Ratio),
		Summary:            fmt.Sprintf("%d of %d incomplete activities lack a predecessor or successor", openEnds, incompleteLogicEligible),
		OffendingTaskCodes: openEndCodes,
	}

	// 2. Leads
	relDen := activeRelCount
	m2Ratio := ratioBps(leadsCount, relDen)
	m2 := Metric{
		ID:                 "DCMA-02",
		Name:               "Leads (Negative Lag)",
		Category:           "logic",
		Applicable:         relDen > 0,
		Pass:               leadsCount == 0,
		Numerator:          leadsCount,
		Denominator:        relDen,
		RatioBps:           m2Ratio,
		Target:             "0 (0.00%)",
		Actual:             fmt.Sprintf("%d (%s)", leadsCount, formatBpsPct(m2Ratio)),
		Summary:            fmt.Sprintf("%d relationships use negative lag (leads)", leadsCount),
		OffendingTaskCodes: leadCodes,
	}

	// 3. Lags
	m3Ratio := ratioBps(lagsCount, relDen)
	m3 := Metric{
		ID:                 "DCMA-03",
		Name:               "Lags (Positive Lag)",
		Category:           "logic",
		Applicable:         relDen > 0,
		Pass:               relDen == 0 || m3Ratio <= opts.MaxLagBps,
		Numerator:          lagsCount,
		Denominator:        relDen,
		RatioBps:           m3Ratio,
		Target:             "<= " + formatBpsPct(opts.MaxLagBps),
		Actual:             formatBpsPct(m3Ratio),
		Summary:            fmt.Sprintf("%d of %d relationships use positive lag", lagsCount, relDen),
		OffendingTaskCodes: lagCodes,
	}

	// 4. Relationship Types
	m4Ratio := ratioBps(fsCount, relDen)
	m4 := Metric{
		ID:          "DCMA-04",
		Name:        "Relationship Types (FS %)",
		Category:    "logic",
		Applicable:  relDen > 0,
		Pass:        relDen == 0 || m4Ratio >= opts.MinFSBps,
		Numerator:   fsCount,
		Denominator: relDen,
		RatioBps:    m4Ratio,
		Target:      ">= " + formatBpsPct(opts.MinFSBps),
		Actual:      formatBpsPct(m4Ratio),
		Summary:     fmt.Sprintf("%d of %d relationships are Finish-to-Start (%d Start-to-Finish)", fsCount, relDen, sfCount),
	}

	// 5. Hard Constraints
	m5Ratio := ratioBps(hardCstr, incompleteLogicEligible)
	m5 := Metric{
		ID:                 "DCMA-05",
		Name:               "Hard Constraints",
		Category:           "constraints",
		Applicable:         incompleteLogicEligible > 0,
		Pass:               incompleteLogicEligible == 0 || m5Ratio <= opts.MaxConstraintBps,
		Numerator:          hardCstr,
		Denominator:        incompleteLogicEligible,
		RatioBps:           m5Ratio,
		Target:             "<= " + formatBpsPct(opts.MaxConstraintBps),
		Actual:             formatBpsPct(m5Ratio),
		Summary:            fmt.Sprintf("%d of %d incomplete activities carry hard constraints", hardCstr, incompleteLogicEligible),
		OffendingTaskCodes: hardCstrCodes,
	}

	// 6. High Float
	m6Ratio := ratioBps(highFloat, incompleteLogicEligible)
	m6 := Metric{
		ID:                 "DCMA-06",
		Name:               fmt.Sprintf("High Float (>%dd)", opts.MaxFloatDays),
		Category:           "float",
		Applicable:         incompleteLogicEligible > 0,
		Pass:               incompleteLogicEligible == 0 || m6Ratio <= opts.MaxHighFloatBps,
		Numerator:          highFloat,
		Denominator:        incompleteLogicEligible,
		RatioBps:           m6Ratio,
		Target:             "<= " + formatBpsPct(opts.MaxHighFloatBps),
		Actual:             formatBpsPct(m6Ratio),
		Summary:            fmt.Sprintf("%d incomplete activities exceed %d working days of total float", highFloat, opts.MaxFloatDays),
		OffendingTaskCodes: highFloatCodes,
	}

	// 7. Negative Float
	m7Ratio := ratioBps(negFloat, incompleteLogicEligible)
	m7 := Metric{
		ID:                 "DCMA-07",
		Name:               "Negative Float",
		Category:           "float",
		Applicable:         incompleteLogicEligible > 0,
		Pass:               negFloat == 0,
		Numerator:          negFloat,
		Denominator:        incompleteLogicEligible,
		RatioBps:           m7Ratio,
		Target:             "0 (0.00%)",
		Actual:             fmt.Sprintf("%d (%s)", negFloat, formatBpsPct(m7Ratio)),
		Summary:            fmt.Sprintf("%d incomplete activities show negative total float", negFloat),
		OffendingTaskCodes: negFloatCodes,
	}

	// 8. High Duration
	m8Ratio := ratioBps(highDur, incompleteNonMilestone)
	m8 := Metric{
		ID:                 "DCMA-08",
		Name:               fmt.Sprintf("High Duration (>%dd)", opts.MaxDurationDays),
		Category:           "duration",
		Applicable:         incompleteNonMilestone > 0,
		Pass:               incompleteNonMilestone == 0 || m8Ratio <= opts.MaxHighDurBps,
		Numerator:          highDur,
		Denominator:        incompleteNonMilestone,
		RatioBps:           m8Ratio,
		Target:             "<= " + formatBpsPct(opts.MaxHighDurBps),
		Actual:             formatBpsPct(m8Ratio),
		Summary:            fmt.Sprintf("%d of %d incomplete non-milestone activities exceed %d working days original duration", highDur, incompleteNonMilestone, opts.MaxDurationDays),
		OffendingTaskCodes: highDurCodes,
	}

	// 9. Invalid Dates
	allDen := int64(rep.TotalActivities)
	m9Ratio := ratioBps(invalidDates, allDen)
	m9 := Metric{
		ID:                 "DCMA-09",
		Name:               "Invalid Dates",
		Category:           "dates",
		Applicable:         allDen > 0,
		Pass:               invalidDates == 0,
		Numerator:          invalidDates,
		Denominator:        allDen,
		RatioBps:           m9Ratio,
		Target:             "0",
		Actual:             fmt.Sprintf("%d", invalidDates),
		Summary:            fmt.Sprintf("%d activities have actuals after Data Date, forecasts before Data Date, or inverted dates", invalidDates),
		OffendingTaskCodes: invalidDateCodes,
	}

	// 10. Resources
	rsrcApp := rep.ResourceLoaded || opts.RequireResources
	m10Ratio := ratioBps(incompleteNoRsrc, incompleteNonMilestone)
	m10 := Metric{
		ID:                 "DCMA-10",
		Name:               "Resource Assignments",
		Category:           "resources",
		Applicable:         rsrcApp && incompleteNonMilestone > 0,
		Pass:               !rsrcApp || incompleteNoRsrc == 0,
		Numerator:          incompleteNoRsrc,
		Denominator:        incompleteNonMilestone,
		RatioBps:           m10Ratio,
		Target:             "0% missing (when resource-loaded)",
		Actual:             formatBpsPct(m10Ratio),
		Summary:            fmt.Sprintf("%d of %d incomplete non-milestone activities lack resource assignments (resource_loaded=%v)", incompleteNoRsrc, incompleteNonMilestone, rep.ResourceLoaded),
		OffendingTaskCodes: noRsrcCodes,
	}

	// 11. Missed Tasks
	m11App := rep.BaselineLoaded && baselineDue > 0
	m11Ratio := ratioBps(missedTasks, baselineDue)
	m11 := Metric{
		ID:                 "DCMA-11",
		Name:               "Missed Tasks",
		Category:           "baseline",
		Applicable:         m11App,
		Pass:               !m11App || m11Ratio <= opts.MaxMissedBps,
		Numerator:          missedTasks,
		Denominator:        baselineDue,
		RatioBps:           m11Ratio,
		Target:             "<= " + formatBpsPct(opts.MaxMissedBps),
		Actual:             formatBpsPct(m11Ratio),
		Summary:            fmt.Sprintf("%d of %d baseline-due tasks slipped past baseline target finish", missedTasks, baselineDue),
		OffendingTaskCodes: missedCodes,
	}

	// 12. Critical Path Test (CPM integer forward pass + 600-day slip test)
	cptPass, cptMakespanMin, cptSlipMin, cptDelayMin, cptCritCode, cptReason := runCriticalPathTest(doc, defaultCal, calMap, primaryProjs, projMap, dataDate)
	rep.CriticalPathMinutes = cptMakespanMin
	defaultMPD := int64(480)
	if defaultCal != nil && defaultCal.MinutesPerDay > 0 {
		defaultMPD = defaultCal.MinutesPerDay
	}
	var projFloatDaysE4 int64
	if hasCritFloat {
		rep.ProjectFloatMinutes = minCritFloat
		projFloatDaysE4 = minCritFloatDaysE4
	} else if maxEarlyEnd != nil {
		for _, p := range projMap {
			targetFin := p.PlanEndTime
			if targetFin != nil {
				flMin := defaultCal.WorkingMinutesBetween(*maxEarlyEnd, *targetFin)
				flDaysE4 := toDaysE4(flMin, defaultMPD)
				if !hasCritFloat || flDaysE4 < projFloatDaysE4 {
					projFloatDaysE4 = flDaysE4
					rep.ProjectFloatMinutes = flMin
					hasCritFloat = true
				}
			}
		}
	}
	m12 := Metric{
		ID:          "DCMA-12",
		Name:        "Critical Path Test (CPT)",
		Category:    "cpm",
		Applicable:  incompleteLogicEligible > 0,
		Pass:        incompleteLogicEligible == 0 || cptPass,
		Numerator:   cptSlipMin,
		Denominator: cptDelayMin,
		Target:      "600-day critical activity delay slips finish by 600 days",
		Actual:      cptReason,
		Summary:     fmt.Sprintf("CPT on %s: %s", cptCritCode, cptReason),
	}

	// 13. CPLI = (CPL + TotalFloat) / CPL (computed in consistent working-day units)
	cplMin := cptMakespanMin
	if dataDate != nil && maxEarlyEnd != nil && maxEarlyEnd.After(*dataDate) {
		calCPL := defaultCal.WorkingMinutesBetween(*dataDate, *maxEarlyEnd)
		if calCPL > cplMin {
			cplMin = calCPL
		}
	}
	cplDaysE4 := toDaysE4(cplMin, defaultMPD)
	cpliApp := cplDaysE4 > 0
	var cpliE4 int64 = 10000
	if cpliApp {
		num := addSat(cplDaysE4, projFloatDaysE4)
		if num < 0 {
			cpliE4 = 0
		} else {
			cpliE4 = scaleDivRoundSat(num, 10000, cplDaysE4)
		}
	}
	m13 := Metric{
		ID:          "DCMA-13",
		Name:        "Critical Path Length Index (CPLI)",
		Category:    "cpm",
		Applicable:  cpliApp,
		Pass:        !cpliApp || cpliE4 >= opts.MinCPLIE4,
		Numerator:   addSat(cplMin, rep.ProjectFloatMinutes),
		Denominator: cplMin,
		IndexE4:     cpliE4,
		Target:      ">= " + xer.FormatScaledInt64(opts.MinCPLIE4, 4),
		Actual:      xer.FormatScaledInt64(cpliE4, 4),
		Summary:     fmt.Sprintf("CPLI = %s (CPL=%d min, project float=%d min)", xer.FormatScaledInt64(cpliE4, 4), cplMin, rep.ProjectFloatMinutes),
	}

	// 14. BEI = Completed / BaselineDue
	beiApp := baselineDue > 0
	var beiE4 int64
	if beiApp {
		beiE4 = (beiCompleted*10000 + baselineDue/2) / baselineDue
	}
	m14 := Metric{
		ID:          "DCMA-14",
		Name:        "Baseline Execution Index (BEI)",
		Category:    "baseline",
		Applicable:  beiApp,
		Pass:        !beiApp || beiE4 >= opts.MinBEIE4,
		Numerator:   beiCompleted,
		Denominator: baselineDue,
		IndexE4:     beiE4,
		Target:      ">= " + xer.FormatScaledInt64(opts.MinBEIE4, 4),
		Actual:      xer.FormatScaledInt64(beiE4, 4),
		Summary:     fmt.Sprintf("BEI = %s (%d completed / %d baseline due by Data Date)", xer.FormatScaledInt64(beiE4, 4), beiCompleted, baselineDue),
	}

	rep.Metrics = []Metric{m1, m2, m3, m4, m5, m6, m7, m8, m9, m10, m11, m12, m13, m14}
	for _, m := range rep.Metrics {
		if m.Applicable {
			rep.ApplicableChecks++
			if m.Pass {
				rep.PassedChecks++
			}
		}
	}
	if rep.ApplicableChecks > 0 {
		rep.ScoreBps = (int64(rep.PassedChecks)*10000 + int64(rep.ApplicableChecks)/2) / int64(rep.ApplicableChecks)
	} else {
		rep.ScoreBps = 10000
	}
	switch {
	case rep.ScoreBps >= 9000:
		rep.Grade = "A"
	case rep.ScoreBps >= 8000:
		rep.Grade = "B"
	case rep.ScoreBps >= 7000:
		rep.Grade = "C"
	case rep.ScoreBps >= 6000:
		rep.Grade = "D"
	default:
		rep.Grade = "F"
	}

	return rep
}

func runCriticalPathTest(doc *xer.Document, defaultCal *xer.Calendar, calMap map[string]*xer.Calendar, primaryProjs map[string]bool, projMap map[string]*xer.Project, dataDate *time.Time) (pass bool, baseMakespanMin int64, slipMin int64, delayMin int64, critCode string, reason string) {
	defaultMinPerDay := int64(480)
	if defaultCal != nil && defaultCal.MinutesPerDay > 0 {
		defaultMinPerDay = defaultCal.MinutesPerDay
	}
	inScope := func(projID string) bool {
		return len(primaryProjs) == 0 || projID == "" || primaryProjs[projID]
	}
	// Build DAG over in-scope incomplete non-WBS/non-LOE activities.
	active := make(map[string]xer.Task)
	for _, t := range doc.Tasks {
		if !inScope(t.ProjID) || t.TaskType == "TT_WBS" || t.TaskType == "TT_LOE" || t.StatusCode == "TK_Complete" {
			continue
		}
		active[t.TaskID] = t
	}
	if len(active) == 0 {
		return true, 0, 0, 600 * defaultMinPerDay, "none", "no incomplete activities"
	}

	type edge struct {
		succID   string
		predType string
		lagMin   int64
	}
	adj := make(map[string][]edge, len(active))
	preds := make(map[string][]edge, len(active))
	inDeg := make(map[string]int, len(active))
	for id := range active {
		inDeg[id] = 0
	}
	for _, pr := range doc.Predecessors {
		if _, ok1 := active[pr.PredTaskID]; !ok1 {
			continue
		}
		if _, ok2 := active[pr.TaskID]; !ok2 {
			continue
		}
		adj[pr.PredTaskID] = append(adj[pr.PredTaskID], edge{succID: pr.TaskID, predType: pr.PredType, lagMin: pr.LagMin})
		preds[pr.TaskID] = append(preds[pr.TaskID], edge{succID: pr.PredTaskID, predType: pr.PredType, lagMin: pr.LagMin})
		inDeg[pr.TaskID]++
	}

	// Topological sort
	queue := make([]string, 0, len(active))
	for id, deg := range inDeg {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	order := make([]string, 0, len(active))
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		order = append(order, cur)
		for _, e := range adj[cur] {
			inDeg[e.succID]--
			if inDeg[e.succID] == 0 {
				queue = append(queue, e.succID)
			}
		}
	}
	if len(order) < len(active) {
		return false, 0, 0, 600 * defaultMinPerDay, "CYCLE", "circular logic dependency prevents CPM topological pass"
	}

	taskMPD := func(id string) int64 {
		if t, ok := active[id]; ok {
			if c := calMap[t.ClndrID]; c != nil && c.MinutesPerDay > 0 {
				return c.MinutesPerDay
			}
		}
		return defaultMinPerDay
	}

	const cptDayScale int64 = 144000
	addSat := func(a, b int64) int64 {
		if b > 0 && a > math.MaxInt64-b {
			return math.MaxInt64
		}
		if b < 0 && a < math.MinInt64-b {
			return math.MinInt64
		}
		return a + b
	}
	subSat := func(a, b int64) int64 {
		if b == math.MinInt64 {
			if a >= 0 {
				return math.MaxInt64
			}
			return a - b
		}
		return addSat(a, -b)
	}
	scaleDivRound := func(v, mul, div int64) int64 {
		if v == 0 || mul == 0 || div <= 0 {
			return 0
		}
		neg := v < 0
		var av uint64
		if neg {
			av = uint64(-(v + 1)) + 1
		} else {
			av = uint64(v)
		}
		umul := uint64(mul)
		udiv := uint64(div)
		q := av / udiv
		r := av % udiv
		if q > uint64(math.MaxInt64)/umul {
			if neg {
				return math.MinInt64
			}
			return math.MaxInt64
		}
		hi := q * umul
		var lo uint64
		if r > (math.MaxUint64-udiv/2)/umul {
			lo = (r/udiv)*umul + ((r%udiv)*umul+udiv/2)/udiv
		} else {
			lo = (r*umul + udiv/2) / udiv
		}
		if hi > uint64(math.MaxInt64)-lo {
			if neg {
				return math.MinInt64
			}
			return math.MaxInt64
		}
		res := int64(hi + lo)
		if neg {
			return -res
		}
		return res
	}
	minToTicks := func(mins, mpd int64) int64 {
		return scaleDivRound(mins, cptDayScale, mpd)
	}
	ticksToMin := func(ticks, mpd int64) int64 {
		return scaleDivRound(ticks, mpd, cptDayScale)
	}

	taskDur := func(id string) int64 {
		t := active[id]
		dur := t.RemainDrtnMin
		if dur <= 0 && t.StatusCode == "TK_NotStart" {
			dur = t.TargetDrtnMin
		}
		if dur < 0 {
			dur = 0
		}
		return dur
	}
	taskDurTicks := func(id string) int64 {
		return minToTicks(taskDur(id), taskMPD(id))
	}

	pinsStartConstraint := func(t xer.Task) (string, bool) {
		for _, c := range []string{t.ConstraintType, t.ConstraintType2} {
			switch c {
			case "CS_MSO", "CS_MANDSTART":
				return c, true
			}
		}
		return "", false
	}
	pinsFinishConstraint := func(t xer.Task) (string, bool) {
		for _, c := range []string{t.ConstraintType, t.ConstraintType2} {
			switch c {
			case "CS_MFO", "CS_MANDFIN", "CS_MEO":
				return c, true
			}
		}
		return "", false
	}

	seedSet := make(map[string]bool)
	taskStartOffsetTicks := func(id string) int64 {
		t := active[id]
		dd := dataDate
		if p := projMap[t.ProjID]; p != nil && p.LastRecalcTime != nil {
			dd = p.LastRecalcTime
		}
		if dd == nil {
			return 0
		}
		cal := calMap[t.ClndrID]
		if cal == nil {
			cal = defaultCal
		}
		var floor *time.Time
		if t.ConstraintDate != "" {
			switch t.ConstraintType {
			case "CS_MSO", "CS_MSOA", "CS_SNET", "CS_MANDSTART":
				if ct, ok := xer.ParseXERDate(t.ConstraintDate); ok {
					floor = &ct
				}
			}
		}
		if floor == nil && len(preds[id]) == 0 && t.EarlyStartTime != nil && t.EarlyStartTime.After(*dd) {
			floor = t.EarlyStartTime
		}
		if floor == nil || !floor.After(*dd) {
			return 0
		}
		mins := cal.WorkingMinutesBetween(*dd, *floor)
		if mins <= 0 {
			return 0
		}
		return minToTicks(mins, taskMPD(id))
	}

	startOffset := make(map[string]int64, len(order))
	for _, id := range order {
		startOffset[id] = taskStartOffsetTicks(id)
	}

	forwardPass := func(boostID string, boostTicks int64, pinBaseES, pinBaseEF map[string]int64, measureSeeds map[string]bool) (makespan int64, es map[string]int64, ef map[string]int64, blockedBy string) {
		es = make(map[string]int64, len(order))
		ef = make(map[string]int64, len(order))
		for _, id := range order {
			dur := taskDurTicks(id)
			if id == boostID {
				dur = addSat(dur, boostTicks)
			}
			start := startOffset[id]
			for _, pe := range preds[id] {
				pID := pe.succID
				pES := es[pID]
				pEF := ef[pID]
				lagTicks := minToTicks(pe.lagMin, taskMPD(pID))
				var reqStart int64
				switch pe.predType {
				case "PR_SS":
					reqStart = addSat(pES, lagTicks)
				case "PR_FF":
					reqStart = subSat(addSat(pEF, lagTicks), dur)
				case "PR_SF":
					reqStart = subSat(addSat(pES, lagTicks), dur)
				default: // PR_FS
					reqStart = addSat(pEF, lagTicks)
				}
				if reqStart > start {
					start = reqStart
				}
			}
			if pinBaseES != nil {
				if c, ok := pinsStartConstraint(active[id]); ok && start > pinBaseES[id] {
					start = pinBaseES[id]
					if blockedBy == "" {
						code := active[id].TaskCode
						if code == "" {
							code = id
						}
						blockedBy = fmt.Sprintf("activity %s has early-pinning constraint %s blocking CPM slip", code, c)
					}
				}
			}
			finish := addSat(start, dur)
			if pinBaseEF != nil {
				if c, ok := pinsFinishConstraint(active[id]); ok && finish > pinBaseEF[id] {
					finish = pinBaseEF[id]
					start = subSat(finish, dur)
					if blockedBy == "" {
						code := active[id].TaskCode
						if code == "" {
							code = id
						}
						blockedBy = fmt.Sprintf("activity %s has early-pinning constraint %s blocking CPM slip", code, c)
					}
				}
			}
			es[id] = start
			ef[id] = finish
			if len(measureSeeds) > 0 {
				if measureSeeds[id] && finish > makespan {
					makespan = finish
				}
			} else if finish > makespan {
				makespan = finish
			}
		}
		return makespan, es, ef, blockedBy
	}

	baseMakespanTicks, baseES, baseEF, _ := forwardPass("", 0, nil, nil, nil)
	if baseMakespanTicks == 0 {
		return true, 0, 0, 600 * defaultMinPerDay, "milestone-only", "zero remaining CPM duration"
	}

	hasDrivingFlag := false
	for _, id := range order {
		if active[id].DrivingPathFlag {
			hasDrivingFlag = true
			break
		}
	}

	startPinned := func(v string) bool {
		if baseES[v] == startOffset[v] {
			return true
		}
		for _, pe := range preds[v] {
			u := pe.succID
			lagTicks := minToTicks(pe.lagMin, taskMPD(u))
			switch pe.predType {
			case "PR_SS":
				if addSat(baseES[u], lagTicks) == baseES[v] {
					return true
				}
			case "PR_FS", "":
				if addSat(baseEF[u], lagTicks) == baseES[v] {
					return true
				}
			}
		}
		return false
	}

	var terminalAtMakespan []string
	var leafTerminalAtMakespan []string
	var drivingTerminalAtMakespan []string
	var drivingLeafAtMakespan []string
	for _, id := range order {
		if baseEF[id] == baseMakespanTicks {
			terminalAtMakespan = append(terminalAtMakespan, id)
			if len(adj[id]) == 0 {
				leafTerminalAtMakespan = append(leafTerminalAtMakespan, id)
			}
			if active[id].DrivingPathFlag {
				drivingTerminalAtMakespan = append(drivingTerminalAtMakespan, id)
				if len(adj[id]) == 0 {
					drivingLeafAtMakespan = append(drivingLeafAtMakespan, id)
				}
			}
		}
	}
	seeds := terminalAtMakespan
	if hasDrivingFlag && len(drivingLeafAtMakespan) > 0 {
		seeds = drivingLeafAtMakespan
	} else if len(leafTerminalAtMakespan) > 0 {
		seeds = leafTerminalAtMakespan
	} else if hasDrivingFlag && len(drivingTerminalAtMakespan) > 0 {
		seeds = drivingTerminalAtMakespan
	}

	// Relation-aware, milestone-traversing, start-slack-safe event-graph backward walk.
	type eventNode struct {
		id       string
		atFinish bool
	}
	visited := make(map[eventNode]bool, len(order)*2)
	eventQueue := make([]eventNode, 0, len(seeds)*2)
	enqueueEvent := func(id string, atFinish bool) {
		n := eventNode{id: id, atFinish: atFinish}
		if !visited[n] {
			visited[n] = true
			eventQueue = append(eventQueue, n)
		}
	}
	for _, seed := range seeds {
		seedSet[seed] = true
		enqueueEvent(seed, true)
	}

	critDurCandidates := make(map[string]bool)
	visitedStartPinned := make(map[string]bool)
	for len(eventQueue) > 0 {
		cur := eventQueue[0]
		eventQueue = eventQueue[1:]
		v := cur.id
		if cur.atFinish {
			for _, pe := range preds[v] {
				u := pe.succID
				lagTicks := minToTicks(pe.lagMin, taskMPD(u))
				switch pe.predType {
				case "PR_FF":
					if addSat(baseEF[u], lagTicks) == baseEF[v] {
						enqueueEvent(u, true)
					}
				case "PR_SF":
					if addSat(baseES[u], lagTicks) == baseEF[v] {
						enqueueEvent(u, false)
					}
				}
			}
			if startPinned(v) {
				visitedStartPinned[v] = true
				if taskDurTicks(v) > 0 {
					critDurCandidates[v] = true
				}
				enqueueEvent(v, false)
			}
		} else {
			for _, pe := range preds[v] {
				u := pe.succID
				lagTicks := minToTicks(pe.lagMin, taskMPD(u))
				switch pe.predType {
				case "PR_FS", "":
					if addSat(baseEF[u], lagTicks) == baseES[v] {
						enqueueEvent(u, true)
					}
				case "PR_SS":
					if addSat(baseES[u], lagTicks) == baseES[v] {
						enqueueEvent(u, false)
					}
				}
			}
		}
	}

	var bestID string
	if len(critDurCandidates) > 0 {
		for _, id := range order {
			if critDurCandidates[id] && active[id].DrivingPathFlag {
				bestID = id
				break
			}
		}
		if bestID == "" {
			for _, id := range order {
				if critDurCandidates[id] {
					bestID = id
					break
				}
			}
		}
	}
	if bestID == "" && len(visitedStartPinned) > 0 {
		for _, id := range order {
			if visitedStartPinned[id] {
				bestID = id
				break
			}
		}
	}
	if bestID == "" && len(seeds) > 0 {
		bestID = seeds[0]
	}

	minPerDay := taskMPD(bestID)
	delayMin = 600 * minPerDay
	delayTicks := 600 * cptDayScale
	baseMakespanMin = ticksToMin(baseMakespanTicks, defaultMinPerDay)

	critCode = active[bestID].TaskCode
	if critCode == "" {
		critCode = bestID
	}

	newMakespanTicks, _, _, blockedBy := forwardPass(bestID, delayTicks, baseES, baseEF, seedSet)
	slipTicks := newMakespanTicks - baseMakespanTicks
	slipMin = ticksToMin(slipTicks, minPerDay)

	if slipTicks < delayTicks {
		reason := fmt.Sprintf("slipped %d min vs expected %d min (+600d)", slipMin, delayMin)
		if blockedBy != "" {
			reason = blockedBy
		}
		return false, baseMakespanMin, slipMin, delayMin, critCode, reason
	}
	return true, baseMakespanMin, slipMin, delayMin, critCode, fmt.Sprintf("+%d min (+600d) project finish slip verified", slipMin)
}
