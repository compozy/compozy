package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"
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
	Reason    string                `json:"reason,omitempty"`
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
	case "draft", "blocked", upgradeStatusNeedsAttention:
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

func parseUpgradeCellIdentity(raw sql.NullString) (upgradeCellIdentity, map[string]json.RawMessage, error) {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return upgradeCellIdentity{}, nil, nil
	}
	trimmed := bytes.TrimSpace([]byte(raw.String))
	if !json.Valid(trimmed) {
		return upgradeCellIdentity{}, nil, errors.New("invalid JSON metadata")
	}
	if trimmed[0] != '{' {
		return upgradeCellIdentity{}, nil, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return upgradeCellIdentity{}, nil, err
	}
	var cell upgradeCellIdentity
	gen, hasGen := jsonRawInt64Field(obj, "generation")
	nodeID, hasNode := jsonRawNonEmptyStringField(obj, "node_id")
	itemIdx, hasItem := jsonRawInt64Field(obj, "item_index")
	if !hasItem {
		itemIdx, hasItem = jsonRawInt64Field(obj, "index")
	}
	if hasGen && gen >= 1 && hasNode && hasItem && itemIdx >= 0 {
		cell.Generation = gen
		cell.NodeID = nodeID
		cell.ItemIndex = itemIdx
		cell.HasCell = true
	}
	if epoch, ok := jsonRawInt64Field(obj, "epoch"); ok && epoch >= 0 {
		cell.CellEpoch = epoch
		cell.HasCellEpoch = true
	}
	if goalEpoch, ok := jsonRawInt64Field(obj, "goal_segment_epoch"); ok && goalEpoch >= 1 {
		cell.GoalControlEpoch = sql.NullInt64{Int64: goalEpoch, Valid: true}
	}
	return cell, obj, nil
}

func rewriteNonTerminalResumeMetadata(
	raw sql.NullString,
	obj map[string]json.RawMessage,
	isOpen bool,
) (sql.NullString, error) {
	if !isOpen || !raw.Valid || obj == nil {
		return raw, nil
	}
	value, exists := obj["resume_from_task_run_id"]
	if !exists {
		return raw, nil
	}
	cloned := make(map[string]json.RawMessage, len(obj))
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

func jsonRawInt64Field(obj map[string]json.RawMessage, key string) (int64, bool) {
	raw, ok := obj[key]
	if !ok {
		return 0, false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] == '"' {
		return 0, false
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return 0, false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return 0, false
	}
	num, ok := val.(json.Number)
	if !ok {
		return 0, false
	}
	text := num.String()
	if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
		return parsed, true
	}
	rat, ok := new(big.Rat).SetString(text)
	if !ok || !rat.IsInt() {
		return 0, false
	}
	intVal := rat.Num()
	if !intVal.IsInt64() {
		return 0, false
	}
	return intVal.Int64(), true
}

func jsonRawNonEmptyStringField(obj map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := obj[key]
	if !ok {
		return "", false
	}
	trimmedRaw := bytes.TrimSpace(raw)
	if len(trimmedRaw) == 0 || trimmedRaw[0] != '"' {
		return "", false
	}
	var str string
	if err := json.Unmarshal(trimmedRaw, &str); err != nil {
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
	entry.Reason = strings.TrimSpace(reasonCode)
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
		"generation":                 generation,
		"node_id":                    nodeID,
		"item_index":                 itemIndex,
		"attempt":                    attempt,
		"disposition":                "quarantined",
		loopRunEventPayloadKeyReason: reasonCode,
		instanceReportKindFailure: map[string]any{
			"class":                    "authoring",
			loopRunEventPayloadKeyCode: reasonCode,
			"cause":                    cause,
			"hint":                     hint,
		},
		"entry": json.RawMessage(entryBytes),
	}
	eventBytes, err := json.Marshal(eventPayload)
	if err != nil {
		return "", "", fmt.Errorf("globaldb: encode upgrade quarantine event payload: %w", err)
	}
	return string(entryBytes), string(eventBytes), nil
}

func (c *step3Classifier) validateRunRow(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	task upgradeTaskRow,
	metaErr error,
) string {
	if reason := c.validateRunScope(run, loopRun, task); reason != "" {
		return reason
	}
	return c.validateRunFields(run, loopRun, metaErr)
}

func (c *step3Classifier) validateRunScope(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	task upgradeTaskRow,
) string {
	if strings.TrimSpace(run.ID) == "" {
		return "empty_run_id"
	}
	if !c.snap.profiles[loopRun.ProfileID] {
		return "missing_profile"
	}
	if task.ProfileID != loopRun.ProfileID {
		return "profile_scope_mismatch"
	}
	if normalizeUpgradeWorkspace(task.WorkspaceID) != loopRun.WorkspaceID ||
		normalizeUpgradeWorkspace(run.WorkspaceID) != loopRun.WorkspaceID {
		return "workspace_scope_mismatch"
	}
	if loopRun.WorkspaceID != "" {
		if _, exists := c.snap.workspaces[loopRun.WorkspaceID]; !exists {
			return "missing_workspace"
		}
	}
	return ""
}

func (c *step3Classifier) validateRunFields(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	metaErr error,
) string {
	if !isValidExecutionStatus(run.Status) {
		return "invalid_status"
	}
	if run.Attempt <= 0 || run.RecoveryCount < 0 || run.TokensUsed < 0 {
		return "invalid_counters"
	}
	if run.FailureKind != "" && run.FailureKind != "operator_forced" {
		return "invalid_failure_kind"
	}
	if run.ClaimedByKind.Valid != run.ClaimedByRef.Valid {
		return "invalid_claimed_by"
	}
	if run.ClaimedByKind.Valid && !isValidActorKind(run.ClaimedByKind.String) {
		return "invalid_claimed_by_kind"
	}
	if !isValidOriginKind(run.OriginKind) {
		return "invalid_origin_kind"
	}
	if run.Status == upgradeStatusQueued && run.SessionID.Valid {
		return "queued_with_session"
	}
	if !isValidWorktreeMode(run.ResolvedWorktreeMode) ||
		(run.ResolvedWorktreeMode == "ref") != (run.ResolvedWorktreeRef != "") {
		return "invalid_worktree_state"
	}
	if run.WorktreeID.Valid && !c.snap.worktrees[loopRun.WorkspaceID+"\x00"+run.WorktreeID.String] {
		return "invalid_worktree_reference"
	}
	if metaErr != nil {
		return "invalid_metadata_json"
	}
	return ""
}
