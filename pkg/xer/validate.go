package xer

import (
	"fmt"
	"sort"
	"strings"
)

// ValidateDocument checks relational foreign keys, duplicate activity codes,
// logic cycles (Kahn topological sort), and schedule date invariants.
func ValidateDocument(doc *Document) {
	if doc == nil {
		return
	}

	projDataDate := map[string]*Project{}
	for i := range doc.Projects {
		p := &doc.Projects[i]
		if p.ProjID != "" {
			if _, exists := projDataDate[p.ProjID]; exists {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_DUPLICATE_PROJ_ID",
					Table:    "PROJECT",
					RecordID: p.ProjID,
					Field:    "proj_id",
					Message:  fmt.Sprintf("duplicate proj_id %q", p.ProjID),
				})
				continue
			}
			projDataDate[p.ProjID] = p
		}
	}

	wbsSet := make(map[string]bool, len(doc.WBS))
	wbsParent := make(map[string]string, len(doc.WBS))
	wbsProjNode := make(map[string]bool, len(doc.WBS))
	wbsProj := make(map[string]string, len(doc.WBS))
	for _, w := range doc.WBS {
		if w.WBSID == "" {
			continue
		}
		if wbsSet[w.WBSID] {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_DUPLICATE_WBS_ID",
				Table:    "PROJWBS",
				RecordID: w.WBSID,
				Field:    "wbs_id",
				Message:  fmt.Sprintf("duplicate wbs_id %q", w.WBSID),
			})
			continue
		}
		wbsSet[w.WBSID] = true
		wbsParent[w.WBSID] = w.ParentWBSID
		wbsProjNode[w.WBSID] = w.ProjNode
		wbsProj[w.WBSID] = w.ProjID
	}
	for _, w := range doc.WBS {
		if w.ParentWBSID != "" && !wbsSet[w.ParentWBSID] && !w.ProjNode {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityWarning,
				Code:     "WARN_ORPHAN_WBS_PARENT",
				Table:    "PROJWBS",
				RecordID: w.WBSID,
				Field:    "parent_wbs_id",
				Message:  fmt.Sprintf("WBS %q (%s) references missing parent_wbs_id %s", w.Name, w.WBSID, w.ParentWBSID),
			})
		}
	}

	// Detect self-parent and multi-node WBS hierarchy cycles using 3-color traversal.
	const (
		wbsUnvisited = 0
		wbsVisiting  = 1
		wbsVisited   = 2
	)
	wbsColor := make(map[string]int, len(wbsSet))
	emittedWBSCycle := make(map[string]bool)
	for _, w := range doc.WBS {
		id := w.WBSID
		if id == "" || wbsColor[id] != wbsUnvisited {
			continue
		}
		var path []string
		pathIdx := make(map[string]int)
		cur := id
		for cur != "" && wbsSet[cur] && wbsColor[cur] == wbsUnvisited {
			wbsColor[cur] = wbsVisiting
			pathIdx[cur] = len(path)
			path = append(path, cur)
			next := wbsParent[cur]
			if wbsProjNode[cur] && next != cur && !wbsSet[next] {
				next = ""
			}
			if next == "" || !wbsSet[next] {
				break
			}
			if wbsColor[next] == wbsVisiting {
				cycleStart := pathIdx[next]
				cycleNodes := path[cycleStart:]
				sort.Strings(cycleNodes)
				key := strings.Join(cycleNodes, "\x00")
				if !emittedWBSCycle[key] {
					emittedWBSCycle[key] = true
					doc.appendDiagnostic(Diagnostic{
						Severity: SeverityError,
						Code:     "ERR_WBS_CYCLE",
						Table:    "PROJWBS",
						RecordID: next,
						Field:    "parent_wbs_id",
						Message:  fmt.Sprintf("WBS hierarchy cycle detected involving %s", strings.Join(cycleNodes, ", ")),
					})
				}
				break
			}
			cur = next
		}
		for _, node := range path {
			wbsColor[node] = wbsVisited
		}
	}

	calSet := make(map[string]bool, len(doc.Calendars))
	for _, c := range doc.Calendars {
		if c.ClndrID != "" {
			if calSet[c.ClndrID] {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_DUPLICATE_CLNDR_ID",
					Table:    "CALENDAR",
					RecordID: c.ClndrID,
					Field:    "clndr_id",
					Message:  fmt.Sprintf("duplicate clndr_id %q", c.ClndrID),
				})
				continue
			}
			calSet[c.ClndrID] = true
		}
	}

	rsrcSet := make(map[string]bool, len(doc.Resources))
	for _, r := range doc.Resources {
		if r.RsrcID != "" {
			if rsrcSet[r.RsrcID] {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_DUPLICATE_RSRC_ID",
					Table:    "RSRC",
					RecordID: r.RsrcID,
					Field:    "rsrc_id",
					Message:  fmt.Sprintf("duplicate rsrc_id %q", r.RsrcID),
				})
				continue
			}
			rsrcSet[r.RsrcID] = true
		}
	}

	taskByID := make(map[string]Task, len(doc.Tasks))
	seenTaskCode := make(map[string]bool, len(doc.Tasks))

	for _, t := range doc.Tasks {
		if t.TaskID != "" {
			if _, exists := taskByID[t.TaskID]; exists {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_DUPLICATE_TASK_ID",
					Line:     t.Line,
					Table:    "TASK",
					RecordID: t.TaskID,
					Field:    "task_id",
					Message:  fmt.Sprintf("duplicate task_id %q", t.TaskID),
				})
			} else {
				taskByID[t.TaskID] = t
			}
		}
		if t.TaskCode != "" {
			key := t.ProjID + "\x00" + t.TaskCode
			if seenTaskCode[key] {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_DUPLICATE_TASK_CODE",
					Line:     t.Line,
					Table:    "TASK",
					RecordID: t.TaskID,
					Field:    "task_code",
					Message:  fmt.Sprintf("duplicate task_code %q within project %s", t.TaskCode, t.ProjID),
				})
			}
			seenTaskCode[key] = true
		}
		if len(doc.WBS) > 0 && t.WBSID != "" && !wbsSet[t.WBSID] {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_ORPHAN_WBS_FK",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "wbs_id",
				Message:  fmt.Sprintf("activity %s (%s) references non-existent wbs_id %s", t.TaskCode, t.TaskID, t.WBSID),
			})
		} else if len(doc.WBS) > 0 && t.WBSID != "" && t.ProjID != "" && wbsProj[t.WBSID] != "" && wbsProj[t.WBSID] != t.ProjID {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityWarning,
				Code:     "WARN_CROSS_PROJECT_WBS_FK",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "wbs_id",
				Message:  fmt.Sprintf("activity %s (%s) in project %s references wbs_id %s belonging to project %s", t.TaskCode, t.TaskID, t.ProjID, t.WBSID, wbsProj[t.WBSID]),
			})
		}
		if len(doc.Calendars) > 0 && t.ClndrID != "" && !calSet[t.ClndrID] {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_ORPHAN_CALENDAR_FK",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "clndr_id",
				Message:  fmt.Sprintf("activity %s (%s) references non-existent clndr_id %s", t.TaskCode, t.TaskID, t.ClndrID),
			})
		}
		if len(doc.Resources) > 0 && t.PrimaryRsrcID != "" && !rsrcSet[t.PrimaryRsrcID] {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_ORPHAN_PRIMARY_RSRC_FK",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "rsrc_id",
				Message:  fmt.Sprintf("activity %s (%s) references non-existent primary rsrc_id %s", t.TaskCode, t.TaskID, t.PrimaryRsrcID),
			})
		}

		// Date ordering & Data Date checks
		if t.EarlyStartTime != nil && t.EarlyEndTime != nil && t.EarlyEndTime.Before(*t.EarlyStartTime) {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_INVERTED_EARLY_DATES",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "early_end_date",
				Message:  fmt.Sprintf("activity %s early_end_date (%s) precedes early_start_date (%s)", t.TaskCode, t.EarlyEnd, t.EarlyStart),
			})
		}
		if t.LateStartTime != nil && t.LateEndTime != nil && t.LateEndTime.Before(*t.LateStartTime) {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_INVERTED_LATE_DATES",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "late_end_date",
				Message:  fmt.Sprintf("activity %s late_end_date (%s) precedes late_start_date (%s)", t.TaskCode, t.LateEnd, t.LateStart),
			})
		}
		if t.StatusCode == "TK_NotStart" && (t.ActualStartTime != nil || t.ActualEndTime != nil) {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityWarning,
				Code:     "WARN_STATUS_DATE_CONTRADICTION",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "status_code",
				Message:  fmt.Sprintf("not-started activity %s has actual start/finish dates", t.TaskCode),
			})
		}
		if t.StatusCode == "TK_Complete" && t.RemainDrtnMin > 0 {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityWarning,
				Code:     "WARN_COMPLETE_REMAINING_DURATION",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "remain_drtn_hr_cnt",
				Message:  fmt.Sprintf("completed activity %s still has positive remaining duration (%d min)", t.TaskCode, t.RemainDrtnMin),
			})
		}
		if t.TargetStartTime != nil && t.TargetEndTime != nil && t.TargetEndTime.Before(*t.TargetStartTime) {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_INVERTED_TARGET_DATES",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "target_end_date",
				Message:  fmt.Sprintf("activity %s target_end_date (%s) precedes target_start_date (%s)", t.TaskCode, t.TargetEnd, t.TargetStart),
			})
		}
		if t.ActualStartTime != nil && t.ActualEndTime != nil && t.ActualEndTime.Before(*t.ActualStartTime) {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_INVERTED_ACTUAL_DATES",
				Line:     t.Line,
				Table:    "TASK",
				RecordID: t.TaskID,
				Field:    "act_end_date",
				Message:  fmt.Sprintf("activity %s act_end_date (%s) precedes act_start_date (%s)", t.TaskCode, t.ActualEnd, t.ActualStart),
			})
		}

		if p := projDataDate[t.ProjID]; p != nil && p.LastRecalcTime != nil {
			dd := *p.LastRecalcTime
			if t.ActualStartTime != nil && t.ActualStartTime.After(dd) {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_ACTUAL_AFTER_DATA_DATE",
					Line:     t.Line,
					Table:    "TASK",
					RecordID: t.TaskID,
					Field:    "act_start_date",
					Message:  fmt.Sprintf("activity %s actual start (%s) is after project Data Date (%s)", t.TaskCode, t.ActualStart, p.LastRecalcDate),
				})
			}
			if t.ActualEndTime != nil && t.ActualEndTime.After(dd) {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_ACTUAL_AFTER_DATA_DATE",
					Line:     t.Line,
					Table:    "TASK",
					RecordID: t.TaskID,
					Field:    "act_end_date",
					Message:  fmt.Sprintf("activity %s actual finish (%s) is after project Data Date (%s)", t.TaskCode, t.ActualEnd, p.LastRecalcDate),
				})
			}
			if t.StatusCode == "TK_Active" {
				if t.RestartTime != nil && t.RestartTime.Before(dd) {
					doc.appendDiagnostic(Diagnostic{
						Severity: SeverityWarning,
						Code:     "WARN_FORECAST_BEFORE_DATA_DATE",
						Line:     t.Line,
						Table:    "TASK",
						RecordID: t.TaskID,
						Field:    "restart_date",
						Message:  fmt.Sprintf("active activity %s restart_date (%s) precedes Data Date (%s); schedule needs F9 reschedule", t.TaskCode, t.RestartDate, p.LastRecalcDate),
					})
				} else if t.EarlyEndTime != nil && t.EarlyEndTime.Before(dd) {
					doc.appendDiagnostic(Diagnostic{
						Severity: SeverityWarning,
						Code:     "WARN_FORECAST_BEFORE_DATA_DATE",
						Line:     t.Line,
						Table:    "TASK",
						RecordID: t.TaskID,
						Field:    "early_end_date",
						Message:  fmt.Sprintf("active activity %s early_end_date (%s) precedes Data Date (%s); schedule needs F9 reschedule", t.TaskCode, t.EarlyEnd, p.LastRecalcDate),
					})
				}
			} else if t.StatusCode != "TK_Complete" && t.EarlyStartTime != nil && t.EarlyStartTime.Before(dd) {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityWarning,
					Code:     "WARN_FORECAST_BEFORE_DATA_DATE",
					Line:     t.Line,
					Table:    "TASK",
					RecordID: t.TaskID,
					Field:    "early_start_date",
					Message:  fmt.Sprintf("incomplete activity %s early_start_date (%s) precedes Data Date (%s); schedule needs F9 reschedule", t.TaskCode, t.EarlyStart, p.LastRecalcDate),
				})
			}
		}
	}

	// Validate TASKPRED foreign keys and build graph for cycle detection.
	adj := make(map[string][]string, len(doc.Tasks))
	inDeg := make(map[string]int, len(doc.Tasks))
	for _, t := range doc.Tasks {
		inDeg[t.TaskID] = 0
	}

	seenTaskPredID := make(map[string]bool, len(doc.Predecessors))
	seenLogicLink := make(map[string]bool, len(doc.Predecessors))
	for _, pr := range doc.Predecessors {
		if pr.TaskPredID != "" {
			if seenTaskPredID[pr.TaskPredID] {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_DUPLICATE_TASKPRED_ID",
					Line:     pr.Line,
					Table:    "TASKPRED",
					RecordID: pr.TaskPredID,
					Field:    "task_pred_id",
					Message:  fmt.Sprintf("duplicate task_pred_id %q", pr.TaskPredID),
				})
			} else {
				seenTaskPredID[pr.TaskPredID] = true
			}
		}
		if pr.TaskID != "" && pr.PredTaskID != "" {
			pt := pr.PredType
			if pt == "" {
				pt = "PR_FS"
			}
			linkKey := pr.TaskID + "\x00" + pr.PredTaskID + "\x00" + pt
			if seenLogicLink[linkKey] {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityWarning,
					Code:     "WARN_DUPLICATE_LOGIC_LINK",
					Line:     pr.Line,
					Table:    "TASKPRED",
					RecordID: pr.TaskPredID,
					Message:  fmt.Sprintf("duplicate %s relationship from %s to %s", pt, pr.PredTaskID, pr.TaskID),
				})
			} else {
				seenLogicLink[linkKey] = true
			}
		}
		_, okSucc := taskByID[pr.TaskID]
		_, okPred := taskByID[pr.PredTaskID]
		if !okSucc {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_ORPHAN_TASKPRED_FK",
				Line:     pr.Line,
				Table:    "TASKPRED",
				RecordID: pr.TaskPredID,
				Field:    "task_id",
				Message:  fmt.Sprintf("relationship %s references missing successor task_id %s", pr.TaskPredID, pr.TaskID),
			})
		}
		if !okPred {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_ORPHAN_TASKPRED_FK",
				Line:     pr.Line,
				Table:    "TASKPRED",
				RecordID: pr.TaskPredID,
				Field:    "pred_task_id",
				Message:  fmt.Sprintf("relationship %s references missing predecessor pred_task_id %s", pr.TaskPredID, pr.PredTaskID),
			})
		}
		if okSucc && okPred {
			if pr.TaskID == pr.PredTaskID {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_SELF_LOOP_LOGIC",
					Line:     pr.Line,
					Table:    "TASKPRED",
					RecordID: pr.TaskPredID,
					Message:  fmt.Sprintf("activity %s depends on itself", taskByID[pr.TaskID].TaskCode),
				})
			}
			adj[pr.PredTaskID] = append(adj[pr.PredTaskID], pr.TaskID)
			inDeg[pr.TaskID]++
		}
	}

	// Validate TASKRSRC foreign keys.
	seenTaskRsrcID := make(map[string]bool, len(doc.TaskResources))
	for _, tr := range doc.TaskResources {
		if tr.TaskRsrcID != "" {
			if seenTaskRsrcID[tr.TaskRsrcID] {
				doc.appendDiagnostic(Diagnostic{
					Severity: SeverityError,
					Code:     "ERR_DUPLICATE_TASKRSRC_ID",
					Table:    "TASKRSRC",
					RecordID: tr.TaskRsrcID,
					Field:    "taskrsrc_id",
					Message:  fmt.Sprintf("duplicate taskrsrc_id %q", tr.TaskRsrcID),
				})
			} else {
				seenTaskRsrcID[tr.TaskRsrcID] = true
			}
		}
		if _, ok := taskByID[tr.TaskID]; !ok {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_ORPHAN_TASKRSRC_FK",
				Table:    "TASKRSRC",
				RecordID: tr.TaskRsrcID,
				Field:    "task_id",
				Message:  fmt.Sprintf("resource assignment %s references missing task_id %s", tr.TaskRsrcID, tr.TaskID),
			})
		}
		if len(doc.Resources) > 0 && tr.RsrcID != "" && !rsrcSet[tr.RsrcID] {
			doc.appendDiagnostic(Diagnostic{
				Severity: SeverityError,
				Code:     "ERR_ORPHAN_TASKRSRC_FK",
				Table:    "TASKRSRC",
				RecordID: tr.TaskRsrcID,
				Field:    "rsrc_id",
				Message:  fmt.Sprintf("resource assignment %s references missing rsrc_id %s", tr.TaskRsrcID, tr.RsrcID),
			})
		}
	}

	// Kahn's algorithm for logic cycle detection.
	queue := make([]string, 0, len(inDeg))
	for id, deg := range inDeg {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	visited := 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		visited++
		for _, nxt := range adj[cur] {
			inDeg[nxt]--
			if inDeg[nxt] == 0 {
				queue = append(queue, nxt)
			}
		}
	}
	if visited < len(inDeg) {
		var cycleCodes []string
		for id, deg := range inDeg {
			if deg > 0 {
				code := id
				if t, ok := taskByID[id]; ok && t.TaskCode != "" {
					code = t.TaskCode
				}
				cycleCodes = append(cycleCodes, code)
			}
		}
		sort.Strings(cycleCodes)
		if len(cycleCodes) > 15 {
			cycleCodes = append(cycleCodes[:15], "...")
		}
		doc.appendDiagnostic(Diagnostic{
			Severity: SeverityError,
			Code:     "ERR_LOGIC_CYCLE",
			Table:    "TASKPRED",
			Message:  fmt.Sprintf("circular dependency cycle detected involving %s", strings.Join(cycleCodes, ", ")),
		})
	}
}
