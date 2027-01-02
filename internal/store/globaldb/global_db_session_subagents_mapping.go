package globaldb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func subagentFromSQL(row *sqlcgen.SessionSubagent) (store.SessionSubagent, error) {
	out := store.SessionSubagent{
		PlacementJSON: row.PlacementJson, RemoteJSON: row.RemoteJson,
		FilesJSON: row.FilesJson, FileReturnJSON: row.FileReturnJson,
		NativeResumeSeq:    row.NativeResumeSeq,
		ID:                 row.ID,
		Isolation:          row.Isolation,
		WorkspaceID:        row.WorkspaceID,
		ParentSessionID:    row.ParentSessionID,
		ParentTurnID:       row.ParentTurnID,
		ParentToolCallID:   row.ParentToolCallID,
		ChildSessionID:     subagentStringPointer(row.ChildSessionID),
		Origin:             row.Origin,
		ProviderToolCallID: row.ProviderToolCallID,
		IdempotencyKey:     row.IdempotencyKey,
		RequestFingerprint: row.RequestFingerprint,
		Title:              row.Title,
		Role:               row.Role,
		TaskChars:          int32(row.TaskChars), //nolint:gosec // written from an int32
		PendingTask:        subagentStringPointer(row.PendingTask),
		RuntimeAgent:       row.RuntimeAgent,
		RuntimeProvider:    row.RuntimeProvider,
		RuntimeModel:       row.RuntimeModel,
		RuntimeEffort:      row.RuntimeReasoningEffort,
		RuntimeSpeed:       row.RuntimeSpeed,
		Depth:              int(row.Depth),
		Status:             row.Status,
		WorkState:          row.WorkState,
		Progress:           row.Progress,
		Result:             subagentStringPointer(row.Result),
		ResultTruncated:    row.ResultTruncated != 0,
		Error:              subagentStringPointer(row.Error),
		Delivery:           row.Delivery,
		WakeMessageID:      subagentStringPointer(row.WakeMessageID),
		AcknowledgedTurnID: row.AcknowledgedTurnID,
	}
	out.DelegationFailureSeen = row.FailureSeenAt.Valid
	out.Usage = subagentUsage(row.UsageTotalTokens, row.UsageToolUses)
	if err := hydrateSubagentMetadata(row, &out); err != nil {
		return out, err
	}
	var err error
	if out.WakePolicy, err = store.ParseSubagentWakePolicy(row.WakePolicy); err != nil {
		return out, err
	}
	if out.Worktree, err = subagentWorktreeFromSQL(row); err != nil {
		return out, err
	}
	out.StartedAt, err = parseOptionalSessionInputTimestamp(row.StartedAt)
	if err != nil {
		return out, fmt.Errorf("store: subagent StartedAt: %w", err)
	}
	out.SettledAt, err = parseOptionalSessionInputTimestamp(row.SettledAt)
	if err != nil {
		return out, fmt.Errorf("store: subagent SettledAt: %w", err)
	}
	out.CreatedAt, err = store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return out, fmt.Errorf("store: subagent CreatedAt: %w", err)
	}
	out.UpdatedAt, err = store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return out, fmt.Errorf("store: subagent UpdatedAt: %w", err)
	}
	return out.WithNativeRunID(row.UsageRunID), nil
}

func subagentWorktreeFromSQL(row *sqlcgen.SessionSubagent) (*store.SubagentWorktreeState, error) {
	state := &store.SubagentWorktreeState{
		ID:      row.WorktreeID.String,
		Name:    row.WorktreeName.String,
		Branch:  row.WorktreeBranch.String,
		BaseRef: row.WorktreeBaseRef.String,
		BaseSHA: row.WorktreeBaseSha.String,
		Path:    row.WorktreePath.String,
		Cleanup: row.WorktreeCleanup.String,
		Facts: store.SubagentWorktreeFacts{
			HeadSHA:      row.GitHeadSha.String,
			CommitsAhead: subagentIntPointer(row.GitCommitsAhead),
			DirtyFiles:   subagentIntPointer(row.GitDirtyFiles),
			PRStatus:     row.PrStatus.String,
			PRURL:        row.PrUrl.String,
			PRNumber:     subagentIntPointer(row.PrNumber),
		},
	}
	if row.GitObservedAt.Valid {
		observed, err := store.ParseTimestamp(row.GitObservedAt.String)
		if err != nil {
			return nil, fmt.Errorf("store: subagent GitObservedAt: %w", err)
		}
		state.Facts.ObservedAt = observed
	}
	if state.ID == "" && state.Cleanup == "" {
		return nil, nil
	}
	return state, nil
}

func hydrateSubagentMetadata(row *sqlcgen.SessionSubagent, out *store.SessionSubagent) error {
	labels, err := unmarshalSubagentLabels(row.LabelsJson)
	if err != nil {
		return err
	}
	out.Labels = labels
	childActivity, err := store.ParseSubagentChildActivity(row.ChildActivity)
	if err != nil {
		return err
	}
	out.ChildActivity = childActivity
	return nil
}

func subagentsFromSQL(rows []sqlcgen.SessionSubagent) ([]store.SessionSubagent, error) {
	out := make([]store.SessionSubagent, 0, len(rows))
	for i := range rows {
		v, err := subagentFromSQL(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
func subagentStringPointer(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return new(v.String)
}
func subagentNullString(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}
func subagentNullTime(v *time.Time) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: store.FormatTimestamp(*v), Valid: true}
}
func subagentBool(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
func subagentWakeFromSQL(row sqlcgen.SessionSubagentWake) (store.SessionSubagentWake, error) {
	out := store.SessionSubagentWake{
		WakeMessageID:   row.WakeMessageID,
		WorkspaceID:     row.WorkspaceID,
		ParentSessionID: row.ParentSessionID,
		State:           row.State,
		Route:           row.Route,
		InputEntryID:    row.InputEntryID,
		SteerRequeued:   row.SteerRequeued != 0,
		Attempts:        int(row.Attempts),
	}
	var err error
	out.CreatedAt, err = store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return out, err
	}
	out.UpdatedAt, err = store.ParseTimestamp(row.UpdatedAt)
	return out, err
}
func subagentInsertParams(row *store.SessionSubagent) sqlcgen.ReserveSubagentParams {
	return sqlcgen.ReserveSubagentParams{
		PlacementJson: row.PlacementJSON, RemoteJson: row.RemoteJSON,
		FilesJson: row.FilesJSON, FileReturnJson: row.FileReturnJSON,
		ID:                     row.ID,
		Isolation:              row.Isolation,
		WorkspaceID:            row.WorkspaceID,
		ParentSessionID:        row.ParentSessionID,
		ParentTurnID:           row.ParentTurnID,
		ParentToolCallID:       row.ParentToolCallID,
		ChildSessionID:         subagentNullString(row.ChildSessionID),
		Origin:                 row.Origin,
		ProviderToolCallID:     row.ProviderToolCallID,
		IdempotencyKey:         row.IdempotencyKey,
		RequestFingerprint:     row.RequestFingerprint,
		Title:                  row.Title,
		Role:                   row.Role,
		TaskChars:              int64(row.TaskChars),
		PendingTask:            subagentNullString(row.PendingTask),
		RuntimeAgent:           row.RuntimeAgent,
		RuntimeProvider:        row.RuntimeProvider,
		RuntimeModel:           row.RuntimeModel,
		RuntimeReasoningEffort: row.RuntimeEffort,
		RuntimeSpeed:           row.RuntimeSpeed,
		Depth:                  int64(row.Depth),
		Status:                 row.Status,
		WorkState:              row.WorkState,
		Progress:               row.Progress,
		Result:                 subagentNullString(row.Result),
		ResultTruncated:        subagentBool(row.ResultTruncated),
		Error:                  subagentNullString(row.Error),
		WakePolicy:             row.WakePolicy.String(),
		Delivery:               row.Delivery,
		WakeMessageID:          subagentNullString(row.WakeMessageID),
		AcknowledgedTurnID:     row.AcknowledgedTurnID,
		StartedAt:              subagentNullTime(row.StartedAt),
		SettledAt:              subagentNullTime(row.SettledAt),
		CreatedAt:              store.FormatTimestamp(row.CreatedAt),
		UpdatedAt:              store.FormatTimestamp(row.UpdatedAt),
		LabelsJson:             marshalSubagentLabels(row.Labels),
	}
}

func marshalSubagentLabels(labels map[string]string) sql.NullString {
	if len(labels) == 0 {
		return sql.NullString{}
	}
	raw, err := json.Marshal(labels)
	if err != nil {
		return sql.NullString{}
	}
	return sql.NullString{String: string(raw), Valid: true}
}

func unmarshalSubagentLabels(raw sql.NullString) (map[string]string, error) {
	if !raw.Valid || raw.String == "" {
		return nil, nil
	}
	var labels map[string]string
	if err := json.Unmarshal([]byte(raw.String), &labels); err != nil {
		return nil, fmt.Errorf("store: subagent labels: %w", err)
	}
	if len(labels) == 0 {
		return nil, nil
	}
	return labels, nil
}

func subagentUsage(tokens, tools sql.NullInt64) *store.SubagentUsage {
	if !tokens.Valid && !tools.Valid {
		return nil
	}
	return &store.SubagentUsage{TotalTokens: tokens.Int64, ToolUses: tools.Int64}
}
