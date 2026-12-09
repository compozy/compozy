package execution

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
)

func (c TerminalCommand) validate() error {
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
	if err := validateTerminalCommandCredentials(c); err != nil {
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
	if err := validateTerminalCommandIntent(c.kind, c.intent); err != nil {
		return err
	}
	if err := validateTerminalCommandAgainstFence(c); err != nil {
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

func validateTerminalCommandIntent(kind TerminalCommandKind, intent terminalCommandIntent) error {
	if intent.Version != terminalCommandIntentVersion {
		return fmt.Errorf("%w: unsupported terminal command intent version %d", ErrValidation, intent.Version)
	}
	if err := validateTerminalCommandShape(kind, intent); err != nil {
		return err
	}
	switch kind {
	case TerminalCommandCompleted:
		if intent.StopReason != StopReasonCompleted {
			return fmt.Errorf("%w: completion command requires completed stop reason", ErrValidation)
		}
		if _, err := normalizeTerminalJSON(intent.Result, MaxActionResultBytes); err != nil {
			return err
		}
		return nil
	case TerminalCommandFailed:
		if intent.StopReason != StopReasonFailed && intent.StopReason != StopReasonRecovery {
			return fmt.Errorf("%w: failure command requires failed or recovery stop reason", ErrValidation)
		}
		if intent.Failure == nil {
			return fmt.Errorf("%w: terminal failure intent is required", ErrValidation)
		}
		if _, err := intent.Failure.normalize(); err != nil {
			return err
		}
		if actor.ContainsRawClaimToken(intent.Failure.Error) || actor.HasRawClaimTokenField(intent.Failure.Metadata) {
			return fmt.Errorf("%w: terminal failure contains raw lease credentials", ErrValidation)
		}
		if intent.RecoveryAudit != nil {
			return validateTerminalRecoveryAudit(*intent.RecoveryAudit)
		}
		return nil
	case TerminalCommandCanceled:
		if intent.StopReason != StopReasonCancellation {
			return fmt.Errorf("%w: cancellation command requires cancellation stop reason", ErrValidation)
		}
		if intent.Cancellation == nil {
			return fmt.Errorf("%w: terminal cancellation intent is required", ErrValidation)
		}
		if len(intent.Cancellation.Reason) > maxReleaseReasonBytes {
			return ErrPayloadTooLarge
		}
		if _, err := normalizeTerminalJSON(intent.Cancellation.Metadata, maxFailureBytes); err != nil {
			return err
		}
		if actor.ContainsRawClaimToken(intent.Cancellation.Reason) ||
			actor.HasRawClaimTokenField(intent.Cancellation.Metadata) {
			return fmt.Errorf("%w: terminal cancellation contains raw lease credentials", ErrValidation)
		}
		return nil
	case TerminalCommandNeedsAttention:
		if intent.StopRequired || intent.StopReason != "" {
			return fmt.Errorf("%w: needs-attention command cannot stop a session", ErrValidation)
		}
		if len(intent.Diagnostic) > maxFailureBytes {
			return ErrPayloadTooLarge
		}
		if actor.ContainsRawClaimToken(intent.Diagnostic) {
			return fmt.Errorf("%w: terminal diagnostic contains raw lease credentials", ErrValidation)
		}
		return nil
	default:
		return fmt.Errorf("%w: invalid terminal command kind %q", ErrValidation, kind)
	}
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
			return fmt.Errorf("%w: terminal command %q cannot use source status %q", ErrValidation, command.kind, status)
		}
		expectedStop = hasSession
	case TerminalCommandFailed:
		if status != StatusStarting && status != StatusRunning {
			return fmt.Errorf("%w: terminal command %q cannot use source status %q", ErrValidation, command.kind, status)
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
			return fmt.Errorf("%w: terminal command %q cannot use source status %q", ErrValidation, command.kind, status)
		}
	case TerminalCommandNeedsAttention:
		if !status.Open() {
			return fmt.Errorf("%w: terminal command %q cannot use source status %q", ErrValidation, command.kind, status)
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
