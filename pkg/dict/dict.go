package dict

import (
	"sort"
	"strings"
)

type Entry struct {
	Code        string `json:"code"`
	Category    string `json:"category"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Impact      string `json:"impact,omitempty"`
}

var entries = []Entry{
	// XER Tables
	{Code: "ERMHDR", Category: "xer_table", Title: "XER Export Header", Description: "Line 1 header containing P6 version, export date, export mode, user ID, database name, and base currency."},
	{Code: "PROJECT", Category: "xer_table", Title: "Project Header", Description: "Project-level metadata including proj_id, proj_short_name, plan_start_date, plan_end_date, and last_recalc_date (Data Date)."},
	{Code: "PROJWBS", Category: "xer_table", Title: "Work Breakdown Structure", Description: "Hierarchical WBS tree linked via parent_wbs_id and proj_node_flag."},
	{Code: "CALENDAR", Category: "xer_table", Title: "Schedule Calendars", Description: "Workweek shift blocks and holiday exceptions encoded in the clndr_data S-expression field."},
	{Code: "TASK", Category: "xer_table", Title: "Activities", Description: "Schedule activities, milestones, WBS summaries, durations, floats, constraints, early/late/actual/target dates."},
	{Code: "TASKPRED", Category: "xer_table", Title: "Activity Relationships", Description: "Predecessor/successor network logic (PR_FS, PR_SS, PR_FF, PR_SF) and lag_hr_cnt."},
	{Code: "RSRC", Category: "xer_table", Title: "Resources", Description: "Labor, material, and nonlabor/equipment resource dictionary."},
	{Code: "TASKRSRC", Category: "xer_table", Title: "Resource Assignments", Description: "Resource loading on tasks with target/actual/remaining hours and costs."},
	{Code: "ACTVTYPE", Category: "xer_table", Title: "Activity Code Types", Description: "Project, global, or EPS activity code classifications."},
	{Code: "ACTVCODE", Category: "xer_table", Title: "Activity Code Values", Description: "Lookup values belonging to an ACTVTYPE."},
	{Code: "TASKACTV", Category: "xer_table", Title: "Task Activity Codes", Description: "Junction mapping TASK rows to ACTVCODE tags."},
	{Code: "UDFTYPE", Category: "xer_table", Title: "User Defined Field Types", Description: "Custom UDF schema definitions across TASK, PROJWBS, RSRC, and PROJECT tables."},
	{Code: "UDFVALUE", Category: "xer_table", Title: "User Defined Field Values", Description: "Custom field values linked by fk_id and udf_type_id."},
	{Code: "POBS", Category: "xer_table", Title: "POBS Bloat Table", Description: "Unused Primavera P6 table known for accumulating millions of orphaned rows (the POBS bug), bloating .xer files to 50+ MB and hanging imports.", Impact: "Strip safely with `xerlint clean`."},
	{Code: "RISKTYPE", Category: "xer_table", Title: "Risk Type Bloat Table", Description: "Legacy P6 risk category table that frequently accumulates bloat rows across repeated XER imports/exports."},

	// Task Types
	{Code: "TT_Task", Category: "task_type", Title: "Task Dependent Activity", Description: "Standard work activity scheduled using the activity's own assigned calendar."},
	{Code: "TT_Rsrc", Category: "task_type", Title: "Resource Dependent Activity", Description: "Activity scheduled using the calendars of its assigned primary resources."},
	{Code: "TT_Mile", Category: "task_type", Title: "Start Milestone", Description: "Zero-duration milestone tracking the start of a phase or deliverable."},
	{Code: "TT_FinMile", Category: "task_type", Title: "Finish Milestone", Description: "Zero-duration milestone tracking completion of a phase or contractual deliverable."},
	{Code: "TT_LOE", Category: "task_type", Title: "Level of Effort", Description: "Support/hammock-style activity whose duration spans its driving predecessors/successors; excluded from DCMA open-end and duration checks."},
	{Code: "TT_WBS", Category: "task_type", Title: "WBS Summary", Description: "Roll-up summary bar spanning a WBS node."},

	// Status Codes
	{Code: "TK_NotStart", Category: "status_code", Title: "Not Started", Description: "Activity has not begun; neither actual start nor actual finish is recorded."},
	{Code: "TK_Active", Category: "status_code", Title: "In Progress", Description: "Activity has an actual start date and remaining duration > 0."},
	{Code: "TK_Complete", Category: "status_code", Title: "Completed", Description: "Activity is finished with both actual start and actual finish recorded."},

	// Relationship Types
	{Code: "PR_FS", Category: "pred_type", Title: "Finish-to-Start (FS)", Description: "Successor cannot start until predecessor finishes. DCMA-04 requires >= 90% FS relationships."},
	{Code: "PR_SS", Category: "pred_type", Title: "Start-to-Start (SS)", Description: "Successor cannot start until predecessor starts."},
	{Code: "PR_FF", Category: "pred_type", Title: "Finish-to-Finish (FF)", Description: "Successor cannot finish until predecessor finishes."},
	{Code: "PR_SF", Category: "pred_type", Title: "Start-to-Finish (SF)", Description: "Successor cannot finish until predecessor starts. Discouraged in DCMA/USACE/DOT specifications."},

	// Constraint Types
	{Code: "CS_MSO", Category: "cstr_type", Title: "Start On / Mandatory Start On (Hard)", Description: "Hard constraint pinning Early/Late dates to the constraint date.", Impact: "Counts against DCMA-05."},
	{Code: "CS_MFO", Category: "cstr_type", Title: "Mandatory Finish On (Hard)", Description: "Hard constraint forcing both Early Finish and Late Finish to the constraint date, overriding network logic.", Impact: "Counts against DCMA-05."},
	{Code: "CS_MANDSTART", Category: "cstr_type", Title: "Mandatory Start (Hard)", Description: "Alias for Mandatory Start constraint pinning both Early and Late Start.", Impact: "Counts against DCMA-05."},
	{Code: "CS_MANDFIN", Category: "cstr_type", Title: "Mandatory Finish (Hard)", Description: "Alias for Mandatory Finish constraint pinning both Early and Late Finish.", Impact: "Counts against DCMA-05."},
	{Code: "CS_MEO", Category: "cstr_type", Title: "Finish On (Hard)", Description: "Hard finish constraint locking finish date.", Impact: "Counts against DCMA-05."},
	{Code: "CS_MSOB", Category: "cstr_type", Title: "Start On or Before (Hard)", Description: "Hard constraint capping Late Start on or before constraint date.", Impact: "Counts against DCMA-05."},
	{Code: "CS_MEOB", Category: "cstr_type", Title: "Finish On or Before (Hard)", Description: "Hard constraint capping Late Finish on or before constraint date (can cause negative float).", Impact: "Counts against DCMA-05."},
	{Code: "CS_SNLT", Category: "cstr_type", Title: "Start No Later Than (Hard)", Description: "Hard constraint capping Late Start on or before constraint date.", Impact: "Counts against DCMA-05."},
	{Code: "CS_FNLT", Category: "cstr_type", Title: "Finish No Later Than (Hard)", Description: "Hard constraint capping Late Finish (often causes negative float if late).", Impact: "Counts against DCMA-05."},
	{Code: "CS_MSOA", Category: "cstr_type", Title: "Start On or After (Soft)", Description: "Soft constraint preventing early start before constraint date while preserving late dates."},
	{Code: "CS_MEOA", Category: "cstr_type", Title: "Finish On or After (Soft)", Description: "Soft constraint preventing early finish before constraint date while preserving late dates."},
	{Code: "CS_ALAP", Category: "cstr_type", Title: "As Late As Possible (Soft)", Description: "Soft constraint consuming free float within network logic without adding an arbitrary hard date."},
	{Code: "CS_SNET", Category: "cstr_type", Title: "Start On or After / SNET (Soft)", Description: "Soft constraint preventing early start before constraint date while preserving late dates."},
	{Code: "CS_FNET", Category: "cstr_type", Title: "Finish On or After / FNET (Soft)", Description: "Soft constraint preventing early finish before constraint date."},

	// DCMA 14-Point Metrics
	{Code: "DCMA-01", Category: "dcma", Title: "Logic (Open Ends)", Description: "Incomplete activities (excluding LOE/WBS, and allowing at most one project start milestone without a predecessor and one project finish milestone without a successor) missing a predecessor or successor must not exceed 5.00%."},
	{Code: "DCMA-02", Category: "dcma", Title: "Leads (Negative Lag)", Description: "Negative lag relationships are prohibited (0%)."},
	{Code: "DCMA-03", Category: "dcma", Title: "Lags (Positive Lag)", Description: "Positive lag relationships must not exceed 5.00% of total relationships."},
	{Code: "DCMA-04", Category: "dcma", Title: "Relationship Types", Description: "Finish-to-Start (PR_FS) relationships should comprise >= 90.00% of total logic."},
	{Code: "DCMA-05", Category: "dcma", Title: "Hard Constraints", Description: "Incomplete activities with hard constraints must not exceed 5.00%."},
	{Code: "DCMA-06", Category: "dcma", Title: "High Float", Description: "Incomplete activities with Total Float > 44 working days must not exceed 5.00%."},
	{Code: "DCMA-07", Category: "dcma", Title: "Negative Float", Description: "Zero incomplete activities should exhibit negative Total Float (0%)."},
	{Code: "DCMA-08", Category: "dcma", Title: "High Duration", Description: "Incomplete activities with Original Duration > 44 working days must not exceed 5.00%."},
	{Code: "DCMA-09", Category: "dcma", Title: "Invalid Dates", Description: "Zero activities may have actual dates after the Data Date or forecast dates before the Data Date."},
	{Code: "DCMA-10", Category: "dcma", Title: "Resources", Description: "All incomplete non-milestone activities in resource-loaded schedules must have resource assignments."},
	{Code: "DCMA-11", Category: "dcma", Title: "Missed Tasks", Description: "Baseline tasks finishing after baseline target finish must not exceed 5.00%."},
	{Code: "DCMA-12", Category: "dcma", Title: "Critical Path Test (CPT)", Description: "Adding 600 working days to a driving critical activity must slip project completion by 600 working days."},
	{Code: "DCMA-13", Category: "dcma", Title: "Critical Path Length Index (CPLI)", Description: "(CPL + Total Float) / CPL must be >= 0.9500."},
	{Code: "DCMA-14", Category: "dcma", Title: "Baseline Execution Index (BEI)", Description: "Completed tasks / baseline tasks due by Data Date must be >= 0.9500."},

	// Diagnostics
	{Code: "WARN_POBS_BLOAT", Category: "diagnostic", Title: "POBS Bloat Detected", Description: "File contains orphaned %T POBS rows slowing P6 imports."},
	{Code: "WARN_CP1252_ENCODING", Category: "diagnostic", Title: "Windows-1252 Encoding", Description: "Non-UTF-8 CP1252 bytes detected in activity names or notes."},
	{Code: "ERR_LOGIC_CYCLE", Category: "diagnostic", Title: "Circular Dependency", Description: "TASKPRED contains a directed loop preventing valid CPM scheduling."},
	{Code: "ERR_ORPHAN_TASKPRED_FK", Category: "diagnostic", Title: "Orphan Relationship", Description: "TASKPRED row references a missing task_id or pred_task_id."},
	{Code: "ERR_ACTUAL_AFTER_DATA_DATE", Category: "diagnostic", Title: "Actual After Data Date", Description: "Activity actual start/finish is later than PROJECT.last_recalc_date."},
}

// Lookup searches the offline P6/DCMA dictionary by exact code or substring match.
func Lookup(query string) []Entry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		out := make([]Entry, len(entries))
		copy(out, entries)
		return out
	}
	var exact, partial []Entry
	for _, e := range entries {
		if strings.ToLower(e.Code) == q {
			exact = append(exact, e)
			continue
		}
		hay := strings.ToLower(e.Code + " " + e.Category + " " + e.Title + " " + e.Description)
		if strings.Contains(hay, q) {
			partial = append(partial, e)
		}
	}
	sort.Slice(partial, func(i, j int) bool {
		return partial[i].Code < partial[j].Code
	})
	return append(exact, partial...)
}
