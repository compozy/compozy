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
	"github.com/compozy/compozy/internal/store"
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

func translateAndValidateLegacyTerminalCommand(
	row *stagedTerminalCommandRow,
	loopRunID, profileID, workspaceID string,
) (string, error) {
	translated, err := translateLegacyTerminalCommandIntent(row.IntentJSON)
	if err != nil {
		return "", fmt.Errorf("translate terminal command %q for run %q: %w", row.CommandID, row.RunID, err)
	}
	cmd, err := terminalCommandFromRowFields(
		row.CommandID, row.RunID, loopRunID, profileID, workspaceID,
		row.Kind, row.Phase, row.SourceStatus, row.SourceSessionID, row.SourceClaimTokenHash,
		row.SourceLeaseUntil, translated, row.ActorJSON, row.CommandAt, row.AdmittedAt, row.UpdatedAt,
	)
	if err != nil {
		return "", fmt.Errorf("validate translated terminal command %q: %w", row.CommandID, err)
	}
	canonical, err := cmd.Record()
	if err != nil {
		return "", fmt.Errorf("encode canonical terminal command %q: %w", row.CommandID, err)
	}
	return string(canonical.IntentJSON), nil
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

// canonicalizeMigratedExecutionTimestamps rewrites legacy RFC3339 timestamps copied from
// task_runs / task_run_terminal_commands into the canonical store.FormatTimestamp layout
// so exact SQL lease-fence CAS and lexicographic range queries match upgraded rows.
func canonicalizeMigratedExecutionTimestamps(ctx context.Context, db *sql.DB) (err error) {
	var exists int
	scanErr := db.QueryRowContext(
		ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'loop_executions'`,
	).Scan(&exists)
	if errors.Is(scanErr, sql.ErrNoRows) {
		return nil
	}
	if scanErr != nil {
		return fmt.Errorf("check loop_executions table before timestamp canonicalization: %w", scanErr)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migrated timestamp canonicalization tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
				err = errors.Join(err, rbErr)
			}
		}
	}()
	stashed, err := stashTerminalCommandsForCanonicalization(ctx, tx)
	if err != nil {
		return err
	}
	if err := canonicalizeLoopExecutionTimestamps(ctx, tx); err != nil {
		return err
	}
	if err := restoreCanonicalizedTerminalCommands(ctx, tx, stashed); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migrated timestamp canonicalization: %w", err)
	}
	committed = true
	return nil
}

func canonicalizeLoopExecutionTimestamps(ctx context.Context, tx *sql.Tx) error {
	type execTimestamps struct {
		id                                                     string
		queuedAt                                               string
		leaseUntil, heartbeatAt, claimedAt, startedAt, endedAt sql.NullString
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, queued_at, lease_until, heartbeat_at, claimed_at, started_at, ended_at
		FROM loop_executions`,
	)
	if err != nil {
		return fmt.Errorf("query migrated loop_executions timestamps: %w", err)
	}
	var updates []execTimestamps
	for rows.Next() {
		var row execTimestamps
		if err := rows.Scan(
			&row.id, &row.queuedAt, &row.leaseUntil, &row.heartbeatAt,
			&row.claimedAt, &row.startedAt, &row.endedAt,
		); err != nil {
			return errors.Join(
				fmt.Errorf("scan migrated loop_executions timestamps: %w", err),
				rows.Close(),
			)
		}
		changed := false
		for _, fieldErr := range []error{
			canonicalizeTimestampField(&row.queuedAt, &changed),
			canonicalizeNullTimestampField(&row.leaseUntil, &changed),
			canonicalizeNullTimestampField(&row.heartbeatAt, &changed),
			canonicalizeNullTimestampField(&row.claimedAt, &changed),
			canonicalizeNullTimestampField(&row.startedAt, &changed),
			canonicalizeNullTimestampField(&row.endedAt, &changed),
		} {
			if fieldErr != nil {
				return errors.Join(
					fmt.Errorf("canonicalize execution %q timestamps: %w", row.id, fieldErr),
					rows.Close(),
				)
			}
		}
		if changed {
			updates = append(updates, row)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("iterate migrated loop_executions timestamps: %w", err)
	}
	for i := range updates {
		u := &updates[i]
		if _, err := tx.ExecContext(ctx, `
			UPDATE loop_executions
			SET queued_at = ?, lease_until = ?, heartbeat_at = ?,
			    claimed_at = ?, started_at = ?, ended_at = ?
			WHERE id = ?`,
			u.queuedAt, u.leaseUntil, u.heartbeatAt, u.claimedAt, u.startedAt, u.endedAt, u.id,
		); err != nil {
			return fmt.Errorf("update canonical timestamps for execution %q: %w", u.id, err)
		}
	}
	return nil
}

func stashTerminalCommandsForCanonicalization(
	ctx context.Context,
	tx *sql.Tx,
) ([]stagedTerminalCommandRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT command_id, execution_id, loop_run_id, workspace_id, kind, phase,
		       source_status, source_session_id, source_claim_token_hash, source_lease_until,
		       intent_json, actor_json, command_at, admitted_at, updated_at
		FROM loop_execution_terminal_commands`,
	)
	if err != nil {
		return nil, fmt.Errorf("query migrated terminal commands for canonicalization: %w", err)
	}
	var stashed []stagedTerminalCommandRow
	for rows.Next() {
		var row stagedTerminalCommandRow
		if err := rows.Scan(
			&row.CommandID, &row.RunID, &row.LoopRunID, &row.WorkspaceID, &row.Kind, &row.Phase,
			&row.SourceStatus, &row.SourceSessionID, &row.SourceClaimTokenHash,
			&row.SourceLeaseUntil, &row.IntentJSON, &row.ActorJSON,
			&row.CommandAt, &row.AdmittedAt, &row.UpdatedAt,
		); err != nil {
			return nil, errors.Join(
				fmt.Errorf("scan migrated terminal command timestamps: %w", err),
				rows.Close(),
			)
		}
		for _, fieldErr := range []error{
			canonicalizeNullTimestampField(&row.SourceLeaseUntil, nil),
			canonicalizeTimestampField(&row.CommandAt, nil),
			canonicalizeTimestampField(&row.AdmittedAt, nil),
			canonicalizeTimestampField(&row.UpdatedAt, nil),
		} {
			if fieldErr != nil {
				return nil, errors.Join(
					fmt.Errorf(
						"canonicalize terminal command %q timestamps: %w",
						row.CommandID,
						fieldErr,
					),
					rows.Close(),
				)
			}
		}
		stashed = append(stashed, row)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("iterate migrated terminal command timestamps: %w", err)
	}
	if len(stashed) > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM loop_execution_terminal_commands`); err != nil {
			return nil, fmt.Errorf("temporarily clear terminal commands for canonicalization: %w", err)
		}
	}
	return stashed, nil
}

func restoreCanonicalizedTerminalCommands(
	ctx context.Context,
	tx *sql.Tx,
	stashed []stagedTerminalCommandRow,
) error {
	for i := range stashed {
		row := &stashed[i]
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_execution_terminal_commands (
				command_id, execution_id, loop_run_id, workspace_id, kind, phase,
				source_status, source_session_id, source_claim_token_hash, source_lease_until,
				intent_json, actor_json, command_at, admitted_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.CommandID, row.RunID, row.LoopRunID, row.WorkspaceID, row.Kind, row.Phase,
			row.SourceStatus, row.SourceSessionID, row.SourceClaimTokenHash, row.SourceLeaseUntil,
			row.IntentJSON, row.ActorJSON, row.CommandAt, row.AdmittedAt, row.UpdatedAt,
		); err != nil {
			return fmt.Errorf("restore canonicalized terminal command %q: %w", row.CommandID, err)
		}
	}
	return nil
}

func canonicalizeNullTimestampField(value *sql.NullString, changed *bool) error {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return nil
	}
	parsed, err := store.ParseTimestamp(value.String)
	if err != nil {
		return err
	}
	formatted := store.FormatTimestamp(parsed)
	if formatted != value.String {
		value.String = formatted
		if changed != nil {
			*changed = true
		}
	}
	return nil
}

func canonicalizeTimestampField(value *string, changed *bool) error {
	if strings.TrimSpace(*value) == "" {
		return nil
	}
	parsed, err := store.ParseTimestamp(*value)
	if err != nil {
		return err
	}
	formatted := store.FormatTimestamp(parsed)
	if formatted != *value {
		*value = formatted
		if changed != nil {
			*changed = true
		}
	}
	return nil
}
