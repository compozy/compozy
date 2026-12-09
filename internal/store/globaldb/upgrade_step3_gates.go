package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

type upgradeTaskGateInventory struct {
	openBlocks          map[string]bool
	unresolvedDeps      map[string]bool
	restrictiveProfiles map[string]bool
}

type upgradeCellIdentity struct {
	Generation       int64
	NodeID           string
	ItemIndex        int64
	CellEpoch        int64
	GoalControlEpoch sql.NullInt64
	HasCell          bool
	HasCellEpoch     bool
}

type upgradeQuarantineEntry struct {
	NodeID    string                `json:"node_id"`
	InputRef  string                `json:"input_ref"`
	Target    string                `json:"target,omitempty"`
	Episodes  []upgradeQuarantineEp `json:"episodes"`
	Requeues  []json.RawMessage     `json:"requeues,omitempty"`
	Truncated bool                  `json:"truncated,omitzero"`
}

type upgradeQuarantineEp struct {
	Generation    int64                  `json:"generation"`
	QuarantinedAt string                 `json:"quarantined_at"`
	Attempts      []upgradeQuarantineAtt `json:"attempts"`
}

type upgradeQuarantineAtt struct {
	NodeID       string `json:"node_id"`
	Attempt      int64  `json:"attempt"`
	FailureClass string `json:"failure_class,omitempty"`
	FailureCode  string `json:"failure_code,omitempty"`
	Cause        string `json:"cause,omitempty"`
	Hint         string `json:"hint,omitempty"`
	Target       string `json:"target,omitempty"`
	Disposition  string `json:"disposition"`
	StartedAt    string `json:"started_at"`
	EndedAt      string `json:"ended_at,omitempty"`
}

func loadUpgradeTaskGateInventory(
	ctx context.Context,
	db *sql.DB,
	now string,
) (upgradeTaskGateInventory, error) {
	inv := upgradeTaskGateInventory{
		openBlocks:          make(map[string]bool),
		unresolvedDeps:      make(map[string]bool),
		restrictiveProfiles: make(map[string]bool),
	}
	if err := loadStringSet(
		ctx, db,
		`SELECT DISTINCT task_id FROM task_blocks
		 WHERE cleared_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`,
		inv.openBlocks, now,
	); err != nil {
		return inv, fmt.Errorf("globaldb: load open task blocks: %w", err)
	}
	if err := loadStringSet(
		ctx, db,
		`SELECT DISTINCT d.task_id
		 FROM task_dependencies AS d
		 LEFT JOIN tasks AS dep ON dep.id = d.depends_on_task_id
		 WHERE d.kind = 'blocks' AND COALESCE(dep.status, '') <> 'completed'`,
		inv.unresolvedDeps,
	); err != nil {
		return inv, fmt.Errorf("globaldb: load unresolved task dependencies: %w", err)
	}
	if err := loadStringSet(
		ctx, db,
		`SELECT DISTINCT task_id FROM (
			SELECT task_id FROM task_execution_profiles WHERE COALESCE(worker_agent_name, '') <> ''
			UNION
			SELECT task_id FROM task_profile_agents
			WHERE role IN ('worker', 'participant') AND preference IN ('required', 'allowed')
			UNION
			SELECT task_id FROM task_profile_capabilities
			WHERE role IN ('worker', 'participant') AND preference = 'required'
		)`,
		inv.restrictiveProfiles,
	); err != nil {
		return inv, fmt.Errorf("globaldb: load restrictive task profiles: %w", err)
	}
	return inv, nil
}

func loadStringSet(ctx context.Context, db *sql.DB, query string, dst map[string]bool, args ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return errors.Join(err, rows.Close())
		}
		dst[value] = true
	}
	return errors.Join(rows.Err(), rows.Close())
}

// evaluateOpenTaskGate inspects nondefault Task gates on an open Loop execution.
// It returns (gateReason, mapToNodePause, mapToRunPause).
func evaluateOpenTaskGate(
	task upgradeTaskRow,
	runKind string,
	tasks map[string]upgradeTaskRow,
	gates upgradeTaskGateInventory,
) (string, bool, bool) {
	if task.ApprovalPolicy != "none" || task.ApprovalState != "not_required" {
		return fmt.Sprintf("approval_policy=%s,approval_state=%s", task.ApprovalPolicy, task.ApprovalState),
			false, false
	}
	switch task.Status {
	case "draft", "blocked", "needs_attention":
		return "task_status=" + task.Status, false, false
	}
	if task.OwnerKind.Valid && strings.TrimSpace(task.OwnerKind.String) != "" {
		return "task_owner=" + strings.TrimSpace(task.OwnerKind.String), false, false
	}
	if gates.openBlocks[task.ID] {
		return "open_task_block", false, false
	}
	if gates.unresolvedDeps[task.ID] {
		return "unresolved_task_dependency", false, false
	}
	if gates.restrictiveProfiles[task.ID] {
		return "task_execution_profile_gate", false, false
	}
	ancestorReason, mapToRunPause := evaluateAncestorTaskPauses(task, tasks)
	if ancestorReason != "" {
		return ancestorReason, false, false
	}
	mapToNodePause := false
	if task.Paused == 1 && strings.TrimSpace(task.PausedBy) != "profile" {
		if runKind == upgradeRunKindCoordinator {
			mapToRunPause = true
		} else {
			mapToNodePause = true
		}
	}
	return "", mapToNodePause, mapToRunPause
}

func evaluateAncestorTaskPauses(task upgradeTaskRow, tasks map[string]upgradeTaskRow) (string, bool) {
	mapToRunPause := false
	visited := map[string]bool{task.ID: true}
	parentID := strings.TrimSpace(task.ParentTaskID.String)
	for task.ParentTaskID.Valid && parentID != "" {
		if visited[parentID] {
			break
		}
		visited[parentID] = true
		ancestor, ok := tasks[parentID]
		if !ok {
			break
		}
		if ancestor.Paused == 1 && strings.TrimSpace(ancestor.PausedBy) != "profile" {
			if strings.HasPrefix(ancestor.ID, "loop.") && strings.HasSuffix(ancestor.ID, ".coordinator") {
				mapToRunPause = true
			} else {
				return "ancestor_task_pause", false
			}
		}
		parentID = strings.TrimSpace(ancestor.ParentTaskID.String)
		if !ancestor.ParentTaskID.Valid {
			break
		}
	}
	return "", mapToRunPause
}

func parseUpgradeCellIdentity(raw sql.NullString) (upgradeCellIdentity, map[string]any, error) {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return upgradeCellIdentity{}, nil, nil
	}
	var payload any
	if err := json.Unmarshal([]byte(raw.String), &payload); err != nil {
		return upgradeCellIdentity{}, nil, err
	}
	obj, ok := payload.(map[string]any)
	if !ok {
		return upgradeCellIdentity{}, nil, nil
	}
	var cell upgradeCellIdentity
	gen, hasGen := jsonInt64Field(obj, "generation")
	nodeID, hasNode := jsonNonEmptyStringField(obj, "node_id")
	itemIdx, hasItem := jsonInt64Field(obj, "item_index")
	if !hasItem {
		itemIdx, hasItem = jsonInt64Field(obj, "index")
	}
	if hasGen && gen >= 1 && hasNode && hasItem && itemIdx >= 0 {
		cell.Generation = gen
		cell.NodeID = nodeID
		cell.ItemIndex = itemIdx
		cell.HasCell = true
	}
	if epoch, ok := jsonInt64Field(obj, "epoch"); ok && epoch >= 0 {
		cell.CellEpoch = epoch
		cell.HasCellEpoch = true
	}
	if goalEpoch, ok := jsonInt64Field(obj, "goal_segment_epoch"); ok && goalEpoch >= 1 {
		cell.GoalControlEpoch = sql.NullInt64{Int64: goalEpoch, Valid: true}
	}
	return cell, obj, nil
}

func rewriteNonTerminalResumeMetadata(raw sql.NullString, obj map[string]any, isOpen bool) (sql.NullString, error) {
	if !isOpen || !raw.Valid || obj == nil {
		return raw, nil
	}
	value, exists := obj["resume_from_task_run_id"]
	if !exists {
		return raw, nil
	}
	cloned := make(map[string]any, len(obj))
	for key, entry := range obj {
		if key == "resume_from_task_run_id" {
			continue
		}
		cloned[key] = entry
	}
	if _, alreadySet := cloned["resume_from_execution_id"]; !alreadySet {
		cloned["resume_from_execution_id"] = value
	}
	encoded, err := json.Marshal(cloned)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("globaldb: encode rewritten resume metadata: %w", err)
	}
	return sql.NullString{String: string(encoded), Valid: true}, nil
}

func jsonInt64Field(obj map[string]any, key string) (int64, bool) {
	raw, ok := obj[key]
	if !ok || raw == nil {
		return 0, false
	}
	num, ok := raw.(float64)
	if !ok || math.IsNaN(num) || math.IsInf(num, 0) || math.Trunc(num) != num {
		return 0, false
	}
	return int64(num), true
}

func jsonNonEmptyStringField(obj map[string]any, key string) (string, bool) {
	raw, ok := obj[key]
	if !ok || raw == nil {
		return "", false
	}
	str, ok := raw.(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(str)
	return trimmed, trimmed != ""
}

func buildUpgradeQuarantineJSON(
	existingJSON sql.NullString,
	loopRunID string,
	generation int64,
	nodeID string,
	itemIndex int64,
	attempt int64,
	reasonCode string,
	detail string,
	at string,
) (string, string, error) {
	var entry upgradeQuarantineEntry
	if existingJSON.Valid && strings.TrimSpace(existingJSON.String) != "" {
		if err := json.Unmarshal([]byte(existingJSON.String), &entry); err != nil {
			entry = upgradeQuarantineEntry{}
		}
	}
	if strings.TrimSpace(entry.NodeID) == "" {
		entry.NodeID = nodeID
	}
	if strings.TrimSpace(entry.InputRef) == "" {
		entry.InputRef = fmt.Sprintf("loop-run:%s:node:%s:input", loopRunID, nodeID)
	}
	if attempt <= 0 {
		attempt = 1
	}
	cause := detail
	if strings.TrimSpace(cause) == "" {
		cause = reasonCode
	}
	hint := "Requeue or cancel this node to continue."
	if reasonCode == upgradeQuarantineReasonTaskGate {
		cause = "Retired Task gate held this execution during upgrade: " + cause
	} else {
		cause = "Execution could not be classified during upgrade: " + cause
	}
	entry.Episodes = append(entry.Episodes, upgradeQuarantineEp{
		Generation:    generation,
		QuarantinedAt: at,
		Attempts: []upgradeQuarantineAtt{{
			NodeID:       nodeID,
			Attempt:      attempt,
			FailureClass: "authoring",
			FailureCode:  reasonCode,
			Cause:        cause,
			Hint:         hint,
			Disposition:  "quarantined",
			StartedAt:    at,
			EndedAt:      at,
		}},
	})
	entryBytes, err := json.Marshal(entry)
	if err != nil {
		return "", "", fmt.Errorf("globaldb: encode upgrade quarantine entry: %w", err)
	}
	eventPayload := map[string]any{
		"generation":  generation,
		"node_id":     nodeID,
		"item_index":  itemIndex,
		"attempt":     attempt,
		"disposition": "quarantined",
		"reason":      reasonCode,
		"failure": map[string]any{
			"class": "authoring",
			"code":  reasonCode,
			"cause": cause,
			"hint":  hint,
		},
		"entry": json.RawMessage(entryBytes),
	}
	eventBytes, err := json.Marshal(eventPayload)
	if err != nil {
		return "", "", fmt.Errorf("globaldb: encode upgrade quarantine event payload: %w", err)
	}
	return string(entryBytes), string(eventBytes), nil
}
