package execution

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
)

func (c *TerminalCommand) validate() error {
	if c.commandID == "" || c.fence.executionID == "" || c.fence.loopRunID == "" {
		return fmt.Errorf("%w: terminal command identity is required", ErrValidation)
	}
	for _, field := range []struct {
		path  string
		value string
	}{
		{path: "terminal_command.command_id", value: c.commandID},
		{path: "terminal_command.execution_id", value: c.fence.executionID},
		{path: "terminal_command.loop_run_id", value: c.fence.loopRunID},
		{path: "terminal_command.profile_id", value: c.fence.profileID},
		{path: "terminal_command.workspace_id", value: c.fence.workspaceID},
		{path: "terminal_command.session_id", value: c.fence.sessionID},
		{path: "terminal_command.claim_hash", value: c.fence.claimTokenHash},
	} {
		if err := validateReferenceSize(field.value, field.path); err != nil {
			return err
		}
	}
	if !c.fence.status.Valid() {
		return fmt.Errorf("%w: invalid terminal command source status %q", ErrValidation, c.fence.status)
	}
	if err := c.actor.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if err := validateTerminalCommandCredentials(*c); err != nil {
		return err
	}
	if c.terminalCommandTimestamps == nil || c.commandAt.IsZero() || c.admittedAt.IsZero() || c.updatedAt.IsZero() {
		return fmt.Errorf("%w: terminal command timestamps are required", ErrValidation)
	}
	if c.admittedAt.Before(c.commandAt) || c.updatedAt.Before(c.admittedAt) {
		return fmt.Errorf("%w: terminal command timestamps are out of order", ErrValidation)
	}
	if err := validateTerminalCommandPhase(c.phase); err != nil {
		return err
	}
	normalizedIntent, err := validateTerminalCommandIntent(c.kind, c.intent)
	if err != nil {
		return err
	}
	c.intent = normalizedIntent
	if err := validateTerminalCommandAgainstFence(*c); err != nil {
		return err
	}
	if !c.StopRequired() && c.phase != TerminalCommandPhaseAdmitted {
		return fmt.Errorf("%w: a command without a stop must remain admitted until settlement", ErrValidation)
	}
	return nil
}

func validateTerminalCommandCredentials(c TerminalCommand) error {
	for _, field := range []struct {
		path  string
		value string
	}{
		{path: "command_id", value: c.commandID},
		{path: "execution_id", value: c.fence.executionID},
		{path: "loop_run_id", value: c.fence.loopRunID},
		{path: "workspace_id", value: c.fence.workspaceID},
		{path: "session_id", value: c.fence.sessionID},
		{path: "claim_hash", value: c.fence.claimTokenHash},
		{path: "actor_ref", value: c.actor.Actor.Ref},
		{path: "origin_ref", value: c.actor.Origin.Ref},
		{path: "scope_session_id", value: c.actor.Scope.SessionID},
		{path: "scope_workspace_id", value: c.actor.Scope.WorkspaceID},
	} {
		if actor.ContainsRawClaimToken(field.value) {
			return fmt.Errorf("%w: terminal command %s contains raw lease credentials", ErrValidation, field.path)
		}
	}
	return nil
}

func validateTerminalCommandPhase(phase TerminalCommandPhase) error {
	switch phase {
	case TerminalCommandPhaseAdmitted, TerminalCommandPhaseStopRequested, TerminalCommandPhaseStopConfirmed:
		return nil
	default:
		return fmt.Errorf("%w: invalid terminal command phase %q", ErrValidation, phase)
	}
}

func validateTerminalCommandIntent(
	kind TerminalCommandKind,
	intent terminalCommandIntent,
) (terminalCommandIntent, error) {
	if intent.Version != terminalCommandIntentVersion {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: unsupported terminal command intent version %d", ErrValidation, intent.Version,
		)
	}
	if err := validateTerminalCommandShape(kind, intent); err != nil {
		return terminalCommandIntent{}, err
	}
	normalized := cloneTerminalCommandIntent(intent)
	switch kind {
	case TerminalCommandCompleted:
		return validateCompletedTerminalIntent(normalized)
	case TerminalCommandFailed:
		return validateFailedTerminalIntent(normalized)
	case TerminalCommandCanceled:
		return validateCanceledTerminalIntent(normalized)
	case TerminalCommandNeedsAttention:
		return validateNeedsAttentionTerminalIntent(normalized)
	default:
		return terminalCommandIntent{}, fmt.Errorf("%w: invalid terminal command kind %q", ErrValidation, kind)
	}
}

func validateCompletedTerminalIntent(normalized terminalCommandIntent) (terminalCommandIntent, error) {
	if normalized.StopReason != StopReasonCompleted {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: completion command requires completed stop reason", ErrValidation,
		)
	}
	resultJSON, err := normalizeTerminalJSON(normalized.Result, MaxActionResultBytes)
	if err != nil {
		return terminalCommandIntent{}, err
	}
	if containsRawClaimTokenJSON(resultJSON) {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: terminal completion result contains raw lease credentials", ErrValidation,
		)
	}
	normalized.Result = resultJSON
	return normalized, nil
}

func validateFailedTerminalIntent(normalized terminalCommandIntent) (terminalCommandIntent, error) {
	if normalized.StopReason != StopReasonFailed && normalized.StopReason != StopReasonRecovery {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: failure command requires failed or recovery stop reason", ErrValidation,
		)
	}
	if normalized.Failure == nil {
		return terminalCommandIntent{}, fmt.Errorf("%w: terminal failure intent is required", ErrValidation)
	}
	failure, err := normalized.Failure.normalize()
	if err != nil {
		return terminalCommandIntent{}, err
	}
	if actor.ContainsRawClaimToken(failure.Error) || containsRawClaimTokenJSON(failure.Metadata) {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: terminal failure contains raw lease credentials", ErrValidation,
		)
	}
	normalized.Failure = &Failure{
		Error:      failure.Error,
		Metadata:   failure.Metadata,
		TokensUsed: failure.TokensUsed,
	}
	if normalized.RecoveryAudit != nil {
		if err := validateTerminalRecoveryAudit(*normalized.RecoveryAudit); err != nil {
			return terminalCommandIntent{}, err
		}
	}
	return normalized, nil
}

func validateCanceledTerminalIntent(normalized terminalCommandIntent) (terminalCommandIntent, error) {
	if normalized.StopReason != StopReasonCancellation {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: cancellation command requires cancellation stop reason", ErrValidation,
		)
	}
	if normalized.Cancellation == nil {
		return terminalCommandIntent{}, fmt.Errorf("%w: terminal cancellation intent is required", ErrValidation)
	}
	reason := actor.RedactClaimTokens(strings.TrimSpace(normalized.Cancellation.Reason))
	if len(reason) > maxReleaseReasonBytes {
		return terminalCommandIntent{}, ErrPayloadTooLarge
	}
	metadata, err := normalizeTerminalJSON(normalized.Cancellation.Metadata, maxFailureBytes)
	if err != nil {
		return terminalCommandIntent{}, err
	}
	if actor.ContainsRawClaimToken(reason) || containsRawClaimTokenJSON(metadata) {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: terminal cancellation contains raw lease credentials", ErrValidation,
		)
	}
	normalized.Cancellation = &CancellationIntent{Reason: reason, Metadata: metadata}
	return normalized, nil
}

func validateNeedsAttentionTerminalIntent(normalized terminalCommandIntent) (terminalCommandIntent, error) {
	if normalized.StopRequired || normalized.StopReason != "" {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: needs-attention command cannot stop a session", ErrValidation,
		)
	}
	diagnostic := actor.RedactClaimTokens(strings.TrimSpace(normalized.Diagnostic))
	if len(diagnostic) > maxFailureBytes {
		return terminalCommandIntent{}, ErrPayloadTooLarge
	}
	if actor.ContainsRawClaimToken(diagnostic) {
		return terminalCommandIntent{}, fmt.Errorf(
			"%w: terminal diagnostic contains raw lease credentials", ErrValidation,
		)
	}
	normalized.Diagnostic = diagnostic
	return normalized, nil
}

func validateTerminalCommandShape(kind TerminalCommandKind, intent terminalCommandIntent) error {
	unexpected := false
	switch kind {
	case TerminalCommandCompleted:
		unexpected = intent.Failure != nil || intent.Cancellation != nil ||
			strings.TrimSpace(intent.Diagnostic) != "" || intent.RecoveryAudit != nil
	case TerminalCommandFailed:
		unexpected = len(intent.Result) != 0 || intent.Cancellation != nil ||
			strings.TrimSpace(intent.Diagnostic) != ""
	case TerminalCommandCanceled:
		unexpected = len(intent.Result) != 0 || intent.Failure != nil ||
			strings.TrimSpace(intent.Diagnostic) != "" || intent.RecoveryAudit != nil
	case TerminalCommandNeedsAttention:
		unexpected = len(intent.Result) != 0 || intent.Failure != nil ||
			intent.Cancellation != nil || intent.RecoveryAudit != nil
	}
	if unexpected {
		return fmt.Errorf("%w: terminal command contains fields for another intent kind", ErrValidation)
	}
	return nil
}

func validateTerminalRecoveryAudit(audit RecoveryAudit) error {
	if !audit.Action.Valid() || strings.TrimSpace(audit.Reason) == "" || !audit.PreviousStatus.Valid() {
		return fmt.Errorf("%w: terminal recovery audit is incomplete", ErrValidation)
	}
	if actor.ContainsRawClaimToken(audit.Reason) ||
		actor.ContainsRawClaimToken(audit.SessionState) ||
		actor.ContainsRawClaimToken(audit.Classification) ||
		actor.ContainsRawClaimToken(audit.Detail) {
		return fmt.Errorf("%w: terminal recovery audit contains raw lease credentials", ErrValidation)
	}
	return nil
}

func validateTerminalCommandAgainstFence(command TerminalCommand) error {
	status := command.fence.status
	hasSession := command.fence.sessionID != ""
	expectedStop := false

	switch command.kind {
	case TerminalCommandCompleted:
		if status != StatusRunning {
			return fmt.Errorf(
				"%w: terminal command %q cannot use source status %q",
				ErrValidation,
				command.kind,
				status,
			)
		}
		expectedStop = hasSession
	case TerminalCommandFailed:
		if status != StatusStarting && status != StatusRunning {
			return fmt.Errorf(
				"%w: terminal command %q cannot use source status %q",
				ErrValidation,
				command.kind,
				status,
			)
		}
		expectedStop = hasSession
		if audit := command.intent.RecoveryAudit; audit != nil {
			if audit.Action != BootRecoveryFail ||
				audit.PreviousStatus != status ||
				strings.TrimSpace(audit.PreviousSessionID) != command.fence.sessionID {
				return fmt.Errorf("%w: terminal failure recovery audit does not match its source fence", ErrValidation)
			}
			if audit.StopRequired && !hasSession {
				return fmt.Errorf("%w: terminal failure recovery requires a fenced session to stop", ErrValidation)
			}
			expectedStop = audit.StopRequired && hasSession
		}
	case TerminalCommandCanceled:
		switch status {
		case StatusQueued, StatusClaimed:
		case StatusStarting, StatusRunning:
			expectedStop = hasSession
		default:
			return fmt.Errorf(
				"%w: terminal command %q cannot use source status %q",
				ErrValidation,
				command.kind,
				status,
			)
		}
	case TerminalCommandNeedsAttention:
		if !status.Open() {
			return fmt.Errorf(
				"%w: terminal command %q cannot use source status %q",
				ErrValidation,
				command.kind,
				status,
			)
		}
	}

	if command.intent.StopRequired != expectedStop {
		return fmt.Errorf("%w: terminal command stop requirement does not match its source fence", ErrValidation)
	}
	return nil
}

func validateReferenceSize(value string, path string) error {
	if len(value) > actor.MaxReferenceBytes {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrValidation, path, actor.MaxReferenceBytes)
	}
	return nil
}
