package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
)

type legacyTerminalCancellationRequest struct {
	Reason   string          `json:"reason,omitempty"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

type legacyTerminalCancellation struct {
	Request              *legacyTerminalCancellationRequest `json:"request,omitempty"`
	Reason               string                             `json:"reason,omitempty"`
	Metadata             json.RawMessage                    `json:"metadata,omitempty"`
	PropagatedFromTaskID string                             `json:"propagated_from_task_id,omitempty"`
	ReconcileTask        bool                               `json:"reconcile_task,omitempty"`
}

type legacyTerminalBootRecovery struct {
	Action         execution.BootRecoveryAction `json:"action"`
	Reason         string                       `json:"reason,omitempty"`
	SessionState   string                       `json:"session_state,omitempty"`
	Classification string                       `json:"classification,omitempty"`
	Detail         string                       `json:"detail,omitempty"`
	StopRequired   bool                         `json:"stop_required,omitempty"`
}

type legacyTerminalRecoveryAudit struct {
	Recovery          *legacyTerminalBootRecovery  `json:"recovery,omitempty"`
	Action            execution.BootRecoveryAction `json:"action,omitempty"`
	Reason            string                       `json:"reason,omitempty"`
	SessionState      string                       `json:"session_state,omitempty"`
	Classification    string                       `json:"classification,omitempty"`
	Detail            string                       `json:"detail,omitempty"`
	StopRequired      bool                         `json:"stop_required,omitempty"`
	PreviousStatus    execution.Status             `json:"previous_status,omitempty"`
	PreviousSessionID string                       `json:"previous_session_id,omitempty"`
}

type legacyTerminalFailure struct {
	Error      string          `json:"error"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
	TokensUsed int64           `json:"tokens_used,omitempty"`
}

type legacyTerminalCommandIntent struct {
	Version       int                          `json:"version"`
	EventIDs      []string                     `json:"event_ids,omitempty"`
	Result        json.RawMessage              `json:"result,omitempty"`
	Failure       *legacyTerminalFailure       `json:"failure,omitempty"`
	Cancellation  *legacyTerminalCancellation  `json:"cancellation,omitempty"`
	Diagnostic    string                       `json:"diagnostic,omitempty"`
	StopRequired  bool                         `json:"stop_required"`
	StopReason    execution.StopReason         `json:"stop_reason,omitempty"`
	RecoveryAudit *legacyTerminalRecoveryAudit `json:"recovery_audit,omitempty"`
}

type migratedTerminalCommandIntent struct {
	Version       int                           `json:"version"`
	Result        json.RawMessage               `json:"result,omitempty"`
	Failure       *execution.Failure            `json:"failure,omitzero"`
	Cancellation  *execution.CancellationIntent `json:"cancellation,omitzero"`
	Diagnostic    string                        `json:"diagnostic,omitempty"`
	StopRequired  bool                          `json:"stop_required"`
	StopReason    execution.StopReason          `json:"stop_reason,omitempty"`
	RecoveryAudit *execution.RecoveryAudit      `json:"recovery_audit,omitzero"`
}

type stagedTerminalCommandRow struct {
	CommandID            string
	RunID                string
	LoopRunID            string
	ProfileID            string
	WorkspaceID          string
	Kind                 string
	Phase                string
	SourceStatus         string
	SourceSessionID      string
	SourceClaimTokenHash string
	SourceLeaseUntil     sql.NullString
	IntentJSON           string
	ActorJSON            string
	CommandAt            string
	AdmittedAt           string
	UpdatedAt            string
}

func translateAndStageTerminalCommands(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT tc.command_id, tc.run_id, m.loop_run_id, m.profile_id, m.workspace_id,
		       tc.kind, tc.phase, tc.source_status, tc.source_session_id,
		       tc.source_claim_token_hash, tc.source_lease_until,
		       tc.intent_json, tc.actor_json, tc.command_at, tc.admitted_at, tc.updated_at
		FROM task_run_terminal_commands AS tc
		JOIN loop_substrate_migration_executions AS m ON m.run_id = tc.run_id
		ORDER BY tc.run_id ASC`,
	)
	if err != nil {
		return fmt.Errorf("globaldb: load task_run_terminal_commands for upgrade: %w", err)
	}
	staged := make([]stagedTerminalCommandRow, 0)
	for rows.Next() {
		var row stagedTerminalCommandRow
		if err := rows.Scan(
			&row.CommandID, &row.RunID, &row.LoopRunID, &row.ProfileID, &row.WorkspaceID,
			&row.Kind, &row.Phase, &row.SourceStatus, &row.SourceSessionID,
			&row.SourceClaimTokenHash, &row.SourceLeaseUntil,
			&row.IntentJSON, &row.ActorJSON, &row.CommandAt, &row.AdmittedAt, &row.UpdatedAt,
		); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan legacy terminal command: %w", err), rows.Close())
		}
		staged = append(staged, row)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate legacy terminal commands: %w", err)
	}
	for i := range staged {
		row := &staged[i]
		translated, err := translateLegacyTerminalCommandIntent(row.IntentJSON)
		if err != nil {
			return fmt.Errorf("globaldb: translate terminal command %q for run %q: %w", row.CommandID, row.RunID, err)
		}
		cmd, err := terminalCommandFromRowFields(
			row.CommandID, row.RunID, row.LoopRunID, row.ProfileID, row.WorkspaceID,
			row.Kind, row.Phase, row.SourceStatus, row.SourceSessionID, row.SourceClaimTokenHash,
			row.SourceLeaseUntil, translated, row.ActorJSON, row.CommandAt, row.AdmittedAt, row.UpdatedAt,
		)
		if err != nil {
			return fmt.Errorf("globaldb: validate translated terminal command %q: %w", row.CommandID, err)
		}
		canonical, err := cmd.Record()
		if err != nil {
			return fmt.Errorf("globaldb: encode canonical terminal command %q: %w", row.CommandID, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_terminal_commands (run_id, intent_json)
			VALUES (?, ?)`,
			row.RunID, string(canonical.IntentJSON),
		); err != nil {
			return fmt.Errorf("globaldb: stage translated terminal command %q: %w", row.CommandID, err)
		}
	}
	return nil
}

func translateLegacyTerminalCommandIntent(raw string) (string, error) {
	trimmed := bytes.TrimSpace([]byte(raw))
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return "", errors.New("legacy terminal command intent is not valid JSON")
	}
	var legacy legacyTerminalCommandIntent
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&legacy); err != nil {
		return "", fmt.Errorf("decode legacy terminal command intent: %w", err)
	}
	out := migratedTerminalCommandIntent{
		Version:      legacy.Version,
		Result:       bytes.TrimSpace(legacy.Result),
		Diagnostic:   actor.RedactClaimTokens(strings.TrimSpace(legacy.Diagnostic)),
		StopRequired: legacy.StopRequired,
		StopReason:   legacy.StopReason,
	}
	if legacy.Failure != nil {
		out.Failure = &execution.Failure{
			Error:      actor.RedactClaimTokens(strings.TrimSpace(legacy.Failure.Error)),
			Metadata:   bytes.TrimSpace(legacy.Failure.Metadata),
			TokensUsed: legacy.Failure.TokensUsed,
		}
	}
	if legacy.Cancellation != nil {
		reason := legacy.Cancellation.Reason
		meta := legacy.Cancellation.Metadata
		if legacy.Cancellation.Request != nil {
			reason = legacy.Cancellation.Request.Reason
			meta = legacy.Cancellation.Request.Metadata
		}
		out.Cancellation = &execution.CancellationIntent{
			Reason:   actor.RedactClaimTokens(strings.TrimSpace(reason)),
			Metadata: bytes.TrimSpace(meta),
		}
	}
	if legacy.RecoveryAudit != nil {
		audit := translateLegacyRecoveryAudit(legacy.RecoveryAudit)
		out.RecoveryAudit = &audit
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("encode migrated terminal command intent: %w", err)
	}
	return string(encoded), nil
}

func translateLegacyRecoveryAudit(legacy *legacyTerminalRecoveryAudit) execution.RecoveryAudit {
	audit := execution.RecoveryAudit{
		Action:            legacy.Action,
		Reason:            actor.RedactClaimTokens(strings.TrimSpace(legacy.Reason)),
		SessionState:      actor.RedactClaimTokens(strings.TrimSpace(legacy.SessionState)),
		Classification:    actor.RedactClaimTokens(strings.TrimSpace(legacy.Classification)),
		Detail:            actor.RedactClaimTokens(strings.TrimSpace(legacy.Detail)),
		StopRequired:      legacy.StopRequired,
		PreviousStatus:    legacy.PreviousStatus,
		PreviousSessionID: strings.TrimSpace(legacy.PreviousSessionID),
	}
	if legacy.Recovery != nil {
		audit.Action = legacy.Recovery.Action
		audit.Reason = actor.RedactClaimTokens(strings.TrimSpace(legacy.Recovery.Reason))
		audit.SessionState = actor.RedactClaimTokens(strings.TrimSpace(legacy.Recovery.SessionState))
		audit.Classification = actor.RedactClaimTokens(strings.TrimSpace(legacy.Recovery.Classification))
		audit.Detail = actor.RedactClaimTokens(strings.TrimSpace(legacy.Recovery.Detail))
		audit.StopRequired = legacy.Recovery.StopRequired
	}
	return audit
}

// verifyMigratedTerminalCommands decodes EVERY migrated loop_execution_terminal_commands row using
// the production RestoreTerminalCommand decoder (DisallowUnknownFields + fence/phase validation).
func verifyMigratedTerminalCommands(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `
		SELECT cmd.command_id, cmd.execution_id, cmd.loop_run_id, e.profile_id, cmd.workspace_id,
		       cmd.kind, cmd.phase, cmd.source_status, cmd.source_session_id,
		       cmd.source_claim_token_hash, cmd.source_lease_until,
		       cmd.intent_json, cmd.actor_json, cmd.command_at, cmd.admitted_at, cmd.updated_at
		FROM loop_execution_terminal_commands AS cmd
		JOIN loop_executions AS e ON e.id = cmd.execution_id
		ORDER BY cmd.execution_id ASC`,
	)
	if err != nil {
		return fmt.Errorf("query migrated terminal commands: %w", err)
	}
	for rows.Next() {
		var row stagedTerminalCommandRow
		if err := rows.Scan(
			&row.CommandID, &row.RunID, &row.LoopRunID, &row.ProfileID, &row.WorkspaceID,
			&row.Kind, &row.Phase, &row.SourceStatus, &row.SourceSessionID,
			&row.SourceClaimTokenHash, &row.SourceLeaseUntil,
			&row.IntentJSON, &row.ActorJSON, &row.CommandAt, &row.AdmittedAt, &row.UpdatedAt,
		); err != nil {
			return errors.Join(fmt.Errorf("scan migrated terminal command: %w", err), rows.Close())
		}
		if _, err := terminalCommandFromRowFields(
			row.CommandID, row.RunID, row.LoopRunID, row.ProfileID, row.WorkspaceID,
			row.Kind, row.Phase, row.SourceStatus, row.SourceSessionID, row.SourceClaimTokenHash,
			row.SourceLeaseUntil, row.IntentJSON, row.ActorJSON, row.CommandAt, row.AdmittedAt, row.UpdatedAt,
		); err != nil {
			return errors.Join(
				fmt.Errorf("migrated terminal command %q (execution %q) failed production decode: %w",
					row.CommandID, row.RunID, err),
				rows.Close(),
			)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("iterate migrated terminal commands: %w", err)
	}
	return nil
}
