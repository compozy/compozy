package globaldb

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	execCapabilityRequired        = "required"
	execCapabilityPreferred       = "preferred"
	execMetadataAgentNameKey      = "agent_name"
	execMetadataDesignationGrpKey = "designation_group_id"
)

var (
	_ execution.Store                 = (*LoopExecutionRepo)(nil)
	_ execution.Store                 = (*GlobalDB)(nil)
	_ execution.LoopRunLivenessReader = (*GlobalDB)(nil)
)

type loopExecutionRow = sqlcgen.GetLoopExecutionByIDRow

func scanLoopExecutionRow(scanner interface{ Scan(...any) error }) (loopExecutionRow, error) {
	var r loopExecutionRow
	err := scanner.Scan(
		&r.ID, &r.ProfileID, &r.WorkspaceID, &r.LoopRunID, &r.Kind,
		&r.Generation, &r.NodeID, &r.ItemIndex, &r.Attempt, &r.CellEpoch, &r.GoalControlEpoch,
		&r.Status, &r.RecoveryCount, &r.MaxAttempts, &r.PreviousExecutionID, &r.FailureKind,
		&r.ClaimedByKind, &r.ClaimedByRef, &r.ClaimToken, &r.ClaimTokenHash,
		&r.LeaseUntil, &r.HeartbeatAt, &r.SessionID, &r.WorktreeID,
		&r.ResolvedWorktreeMode, &r.ResolvedWorktreeRef, &r.OriginKind, &r.OriginRef,
		&r.IdempotencyKey, &r.Priority, &r.MetadataJson, &r.ResultJson, &r.Error,
		&r.TokensUsed, &r.QueuedAt, &r.ClaimedAt, &r.StartedAt, &r.EndedAt, &r.LoopName,
	)
	return r, err
}

func scanLoopExecutionListRow(scanner interface{ Scan(...any) error }) (loopExecutionRow, bool, error) {
	var (
		r         loopExecutionRow
		hasResult int
	)
	err := scanner.Scan(
		&r.ID, &r.ProfileID, &r.WorkspaceID, &r.LoopRunID, &r.Kind,
		&r.Generation, &r.NodeID, &r.ItemIndex, &r.Attempt, &r.CellEpoch, &r.GoalControlEpoch,
		&r.Status, &r.RecoveryCount, &r.MaxAttempts, &r.PreviousExecutionID, &r.FailureKind,
		&r.ClaimedByKind, &r.ClaimedByRef, &r.ClaimToken, &r.ClaimTokenHash,
		&r.LeaseUntil, &r.HeartbeatAt, &r.SessionID, &r.WorktreeID,
		&r.ResolvedWorktreeMode, &r.ResolvedWorktreeRef, &r.OriginKind, &r.OriginRef,
		&r.IdempotencyKey, &r.Priority, &r.MetadataJson, &r.ResultJson, &r.Error,
		&r.TokensUsed, &r.QueuedAt, &r.ClaimedAt, &r.StartedAt, &r.EndedAt, &r.LoopName,
		&hasResult,
	)
	return r, hasResult != 0, err
}

func executionFromGetByIDRow(row *sqlcgen.GetLoopExecutionByIDRow) (execution.Execution, error) {
	return executionFromRow(row)
}

func executionFromScopedRow(row *sqlcgen.GetScopedLoopExecutionRow) (execution.Execution, error) {
	r := loopExecutionRow{
		ID: row.ID, ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID, LoopRunID: row.LoopRunID,
		Kind: row.Kind, Generation: row.Generation, NodeID: row.NodeID, ItemIndex: row.ItemIndex,
		Attempt: row.Attempt, CellEpoch: row.CellEpoch, GoalControlEpoch: row.GoalControlEpoch,
		Status: row.Status, RecoveryCount: row.RecoveryCount, MaxAttempts: row.MaxAttempts,
		PreviousExecutionID: row.PreviousExecutionID, FailureKind: row.FailureKind,
		ClaimedByKind: row.ClaimedByKind, ClaimedByRef: row.ClaimedByRef,
		ClaimToken: row.ClaimToken, ClaimTokenHash: row.ClaimTokenHash,
		LeaseUntil: row.LeaseUntil, HeartbeatAt: row.HeartbeatAt, SessionID: row.SessionID,
		WorktreeID: row.WorktreeID, ResolvedWorktreeMode: row.ResolvedWorktreeMode,
		ResolvedWorktreeRef: row.ResolvedWorktreeRef, OriginKind: row.OriginKind, OriginRef: row.OriginRef,
		IdempotencyKey: row.IdempotencyKey, Priority: row.Priority, MetadataJson: row.MetadataJson,
		Error: row.Error, TokensUsed: row.TokensUsed, QueuedAt: row.QueuedAt, ClaimedAt: row.ClaimedAt,
		StartedAt: row.StartedAt, EndedAt: row.EndedAt, LoopName: row.LoopName,
	}
	return executionFromRow(&r)
}

func executionFromScopedDetailRow(
	row *sqlcgen.GetScopedLoopExecutionDetailRow,
) (execution.Execution, bool, error) {
	r := loopExecutionRow{
		ID: row.ID, ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID, LoopRunID: row.LoopRunID,
		Kind: row.Kind, Generation: row.Generation, NodeID: row.NodeID, ItemIndex: row.ItemIndex,
		Attempt: row.Attempt, CellEpoch: row.CellEpoch, GoalControlEpoch: row.GoalControlEpoch,
		Status: row.Status, RecoveryCount: row.RecoveryCount, MaxAttempts: row.MaxAttempts,
		PreviousExecutionID: row.PreviousExecutionID, FailureKind: row.FailureKind,
		ClaimedByKind: row.ClaimedByKind, ClaimedByRef: row.ClaimedByRef,
		ClaimToken: row.ClaimToken, ClaimTokenHash: row.ClaimTokenHash,
		LeaseUntil: row.LeaseUntil, HeartbeatAt: row.HeartbeatAt, SessionID: row.SessionID,
		WorktreeID: row.WorktreeID, ResolvedWorktreeMode: row.ResolvedWorktreeMode,
		ResolvedWorktreeRef: row.ResolvedWorktreeRef, OriginKind: row.OriginKind, OriginRef: row.OriginRef,
		IdempotencyKey: row.IdempotencyKey, Priority: row.Priority, MetadataJson: row.MetadataJson,
		Error: row.Error, TokensUsed: row.TokensUsed, QueuedAt: row.QueuedAt, ClaimedAt: row.ClaimedAt,
		StartedAt: row.StartedAt, EndedAt: row.EndedAt, LoopName: row.LoopName,
	}
	parsed, err := executionFromRow(&r)
	return parsed, row.HasResult != 0, err
}

func executionFromSessionRow(row *sqlcgen.ListLoopExecutionsBySessionRow) (execution.Execution, error) {
	r := loopExecutionRow(*row)
	return executionFromRow(&r)
}

func executionFromRunRow(row *sqlcgen.ListLoopRunExecutionsRow) (execution.Execution, error) {
	r := loopExecutionRow(*row)
	return executionFromRow(&r)
}

func executionFromOpenRow(row *sqlcgen.ListOpenLoopExecutionsRow) (execution.Execution, error) {
	r := loopExecutionRow(*row)
	return executionFromRow(&r)
}

func executionFromActiveLeaseRow(row *sqlcgen.ListSessionActiveExecutionLeasesRow) (execution.Execution, error) {
	r := loopExecutionRow(*row)
	return executionFromRow(&r)
}

func executionFromRow(row *loopExecutionRow) (execution.Execution, error) {
	queuedAt, err := store.ParseTimestamp(row.QueuedAt)
	if err != nil {
		return execution.Execution{}, fmt.Errorf("store: parse execution %q queued_at: %w", row.ID, err)
	}
	exec := execution.Execution{
		ID:                   row.ID,
		ProfileID:            row.ProfileID,
		WorkspaceID:          row.WorkspaceID,
		LoopRunID:            row.LoopRunID,
		LoopName:             row.LoopName,
		Kind:                 execution.Kind(row.Kind).Normalize(),
		Attempt:              row.Attempt,
		Status:               execution.Status(row.Status).Normalize(),
		RecoveryCount:        row.RecoveryCount,
		MaxAttempts:          row.MaxAttempts,
		PreviousExecutionID:  strings.TrimSpace(row.PreviousExecutionID.String),
		FailureKind:          strings.TrimSpace(row.FailureKind),
		ClaimTokenHash:       strings.TrimSpace(row.ClaimTokenHash.String),
		SessionID:            strings.TrimSpace(row.SessionID.String),
		WorktreeID:           strings.TrimSpace(row.WorktreeID.String),
		ResolvedWorktreeMode: strings.TrimSpace(row.ResolvedWorktreeMode),
		ResolvedWorktreeRef:  strings.TrimSpace(row.ResolvedWorktreeRef),
		Origin: actor.Origin{
			Kind: actor.OriginKind(strings.TrimSpace(row.OriginKind)),
			Ref:  strings.TrimSpace(row.OriginRef),
		},
		IdempotencyKey: strings.TrimSpace(row.IdempotencyKey.String),
		Priority:       execution.Priority(row.Priority).Normalize(),
		Error:          strings.TrimSpace(row.Error.String),
		TokensUsed:     row.TokensUsed,
		QueuedAt:       queuedAt,
	}
	hydrateExecutionNullables(&exec, row)
	if err := hydrateExecutionTimestamps(&exec, row); err != nil {
		return execution.Execution{}, err
	}
	return exec, nil
}

func hydrateExecutionNullables(exec *execution.Execution, row *loopExecutionRow) {
	if row.Generation.Valid {
		exec.Generation = new(row.Generation.Int64)
	}
	if row.NodeID.Valid && strings.TrimSpace(row.NodeID.String) != "" {
		exec.NodeID = new(strings.TrimSpace(row.NodeID.String))
	}
	if row.ItemIndex.Valid {
		exec.ItemIndex = new(row.ItemIndex.Int64)
	}
	if row.CellEpoch.Valid {
		exec.CellEpoch = row.CellEpoch.Int64
	}
	if row.GoalControlEpoch.Valid {
		exec.GoalControlEpoch = new(row.GoalControlEpoch.Int64)
	}
	if row.ClaimedByKind.Valid || row.ClaimedByRef.Valid {
		exec.ClaimedBy = actor.Ref{
			Kind: actor.Kind(strings.TrimSpace(row.ClaimedByKind.String)),
			Ref:  strings.TrimSpace(row.ClaimedByRef.String),
		}
	}
	if row.MetadataJson.Valid && strings.TrimSpace(row.MetadataJson.String) != "" {
		exec.Metadata = json.RawMessage(row.MetadataJson.String)
		exec.AgentName, exec.DesignationGroupID = extractExecMetadataFields(exec.Metadata)
	}
	if row.ResultJson.Valid && len(bytes.TrimSpace([]byte(row.ResultJson.String))) > 0 {
		exec.SetResult(json.RawMessage(row.ResultJson.String))
	}
}

func hydrateExecutionTimestamps(exec *execution.Execution, row *loopExecutionRow) error {
	var err error
	if exec.LeaseUntil, err = parseOptionalExecTime(row.ID, "lease_until", row.LeaseUntil); err != nil {
		return err
	}
	if exec.HeartbeatAt, err = parseOptionalExecTime(row.ID, "heartbeat_at", row.HeartbeatAt); err != nil {
		return err
	}
	if exec.ClaimedAt, err = parseOptionalExecTime(row.ID, "claimed_at", row.ClaimedAt); err != nil {
		return err
	}
	if exec.StartedAt, err = parseOptionalExecTime(row.ID, "started_at", row.StartedAt); err != nil {
		return err
	}
	if exec.EndedAt, err = parseOptionalExecTime(row.ID, "ended_at", row.EndedAt); err != nil {
		return err
	}
	return nil
}

func parseOptionalExecTime(id, field string, value sql.NullString) (time.Time, error) {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return time.Time{}, nil
	}
	parsed, err := store.ParseTimestamp(value.String)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse execution %q %s: %w", id, field, err)
	}
	return parsed, nil
}

func extractExecMetadataFields(raw json.RawMessage) (agentName string, designationGroupID string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", ""
	}
	var fields struct {
		AgentName          string `json:"agent_name"`
		DesignationGroupID string `json:"designation_group_id"`
	}
	if json.Unmarshal(raw, &fields) != nil {
		return "", ""
	}
	return strings.TrimSpace(fields.AgentName), strings.TrimSpace(fields.DesignationGroupID)
}

func mergeExecMetadataFields(raw []byte, agentName, designationGroupID string) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	agentName = strings.TrimSpace(agentName)
	designationGroupID = strings.TrimSpace(designationGroupID)
	if agentName == "" && designationGroupID == "" {
		return normalizeExecJSON(trimmed), nil
	}
	if len(trimmed) > 0 && trimmed[0] != '{' {
		return normalizeExecJSON(trimmed), nil
	}
	obj := make(map[string]any)
	if len(trimmed) > 0 {
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return normalizeExecJSON(trimmed), nil
		}
	}
	if agentName != "" {
		if _, exists := obj[execMetadataAgentNameKey]; !exists {
			obj[execMetadataAgentNameKey] = agentName
		}
	}
	if designationGroupID != "" {
		if _, exists := obj[execMetadataDesignationGrpKey]; !exists {
			obj[execMetadataDesignationGrpKey] = designationGroupID
		}
	}
	encoded, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("store: marshal execution metadata: %w", err)
	}
	return encoded, nil
}

func nullableExecString(value string) sql.NullString {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: trimmed, Valid: true}
}

func nullableExecInt64(value *int64) sql.NullInt64 {
	if value == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *value, Valid: true}
}

func nullableExecTime(value time.Time) sql.NullString {
	if value.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: store.FormatTimestamp(value.UTC()), Valid: true}
}

func nullableExecRawJSON(raw json.RawMessage) sql.NullString {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return sql.NullString{}
	}
	return sql.NullString{String: string(trimmed), Valid: true}
}

func normalizeExecJSON(raw []byte) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), trimmed...)
}
