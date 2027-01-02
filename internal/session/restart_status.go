package session

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/telemetry"
)

type RestartState string

const (
	RestartStateIdle        RestartState = "idle"
	RestartStateContinuing  RestartState = "continuing"
	RestartStateInterrupted RestartState = "interrupted"
)

const (
	restartOperator   = "operator"
	restartAgent      = "agent"
	restartBothActors = "both"
)

const (
	StaleInterruptionCode  = "stale_interruption"
	NothingInterruptedCode = "nothing_interrupted"
	ContinueRefusedCode    = "continue_refused"
)

const (
	restartPublicAttemptLimit         = "attempt_limit"
	restartRuntimeUnavailableReason   = "runtime_unavailable"
	restartBindingChangedReason       = "binding_changed"
	restartAgentFailureReason         = "agent_failure"
	restartMaintenanceCommandReason   = "maintenance_command"
	restartPendingInteractionReason   = "pending_interaction"
	restartPermissionsChangedReason   = "permissions_changed"
	restartCrashLoopReason            = "crash_loop"
	restartDirectoryMissingReason     = "directory_missing"
	restartWorktreeMissingReason      = "worktree_missing"
	restartProviderUnavailableReason  = "provider_unavailable"
	restartTurnCompletedReason        = "turn_completed"
	restartTurnCanceledReason         = "turn_canceled"
	restartCanceledReason             = "canceled"
	restartRouteChangedReason         = "route_changed"
	restartWorkspaceUnavailableReason = "workspace_unavailable"
	restartWorktreeChangedReason      = "worktree_changed"
)

type RestartStatus struct {
	phase          string
	State          RestartState `json:"state"`
	Reason         string       `json:"reason,omitempty"`
	MissingPath    string       `json:"missing_path,omitempty"`
	InterruptionID string       `json:"interruption_id,omitempty"`
	RestartID      string       `json:"restart_id,omitempty"`
	TurnID         string       `json:"turn_id,omitempty"`
	CanContinue    bool         `json:"can_continue"`
}

type InterruptionClaim struct {
	failedInputID  string
	Question       *store.PendingInteractionTransition
	Message        string
	SessionID      string
	InterruptionID string
	Actor          string
}

type ClaimResult struct {
	Status  string
	InputID string
}

type InterruptionError struct {
	Code   string
	Reason string
}

func (e *InterruptionError) Error() string {
	switch e.Code {
	case NothingInterruptedCode:
		return "This session has no interrupted work."
	case StaleInterruptionCode:
		return "This work already has a result. Read the session again."
	default:
		return "This session cannot continue: " + restartReasonText(e.Reason) + "."
	}
}

func restartForInfo(info *Info) *RestartStatus {
	if info == nil {
		return nil
	}
	if info.State == StateStopped && !isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
		return nil
	}
	if info.Restart != nil {
		return info.Restart
	}
	return restartProjection(info, nil)
}

func restartProjection(info *Info, row *store.SessionInterruption) *RestartStatus {
	if info.State == StateStopped && !isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
		return nil
	}
	if row == nil {
		if info.State != StateStopped {
			return nil
		}
		return &RestartStatus{State: RestartStateIdle}
	}
	if row.State == store.InterruptionUnchecked {
		return &RestartStatus{State: RestartStateIdle, phase: row.State}
	}
	status := &RestartStatus{
		State:          RestartStateContinuing,
		phase:          row.State,
		InterruptionID: row.ID,
		RestartID:      row.RestartID,
		TurnID:         row.TurnID,
		Reason:         row.Reason,
	}
	if row.State == store.InterruptionNeedsYou {
		status.State = RestartStateInterrupted
		status.CanContinue = restartOverride(restartOperator, row.Reason)
	}
	return status
}

func (info *Info) RestartPending() bool {
	return info.Restart != nil &&
		(info.Restart.State == RestartStateContinuing || info.Restart.phase == store.InterruptionUnchecked)
}

var restartReasons = map[string]struct{ text, override string }{
	"interruption_too_old":           {"the interruption is at least 24 hours old", restartBothActors},
	store.RestartOperatorStop:        {"the operator stopped the daemon", restartOperator},
	restartCrashLoopReason:           {"the daemon stopped repeatedly", restartOperator},
	restartPublicAttemptLimit:        {"the session reached the attempt limit", restartBothActors},
	"disabled":                       {"automatic continuation is off", restartOperator},
	store.RestartQuestionExpired:     {"the question expired", restartOperator},
	restartDispatchFailed:            {"the previous continuation did not complete", restartBothActors},
	restartArchivedReason:            {"the session is archived", ""},
	restartPermissionsChangedReason:  {"the permissions changed", ""},
	restartDirectoryMissingReason:    {"the project directory is missing", ""},
	restartWorktreeMissingReason:     {"the worktree is missing", ""},
	restartProviderUnavailableReason: {"the provider is unavailable", ""},
	restartPendingInteractionReason:  {"a question needs an answer", ""},
	"":                               {"the turn is ineligible", ""},
}

type restartRefusal struct{ reason string }

func (r *restartRefusal) Error() string {
	return ErrRestartContinuationSkipped.Error() + ": " + r.reason
}
func (r *restartRefusal) Unwrap() error { return ErrRestartContinuationSkipped }

// Provider and storage errors can contain commands or paths. Only log a class and known reasons.
func (m *Manager) warnRestartFailure(ctx context.Context, id string, err error) {
	message := "session: restart continuation unavailable"
	var reason string
	if refusal, ok := errors.AsType[*restartRefusal](err); ok {
		reason = refusal.reason
	} else if owner, ok := errors.AsType[*MonitorOwnerIneligibleError](err); ok {
		reason = owner.Reason
	} else if claim, ok := errors.AsType[*InterruptionError](err); ok && claim.Code == ContinueRefusedCode {
		message = "session: continuation refused"
		reason = claim.Reason
	}
	attrs := []slog.Attr{slog.String("session_id", id), slog.String("error_type", telemetry.Classify(err))}
	if known := restartLogReason(reason); known != "" {
		attrs = append(attrs, slog.String("reason", known))
	}
	m.logger.LogAttrs(ctx, slog.LevelWarn, message, attrs...)
}

func restartLogReason(reason string) string {
	reason = publicRestartReason(reason)
	if _, ok := restartReasons[reason]; ok && reason != "" {
		return reason
	}
	switch reason {
	case restartBindingUnknownReason, restartInstanceInactiveReason, restartParentStoppedReason,
		restartSpawnBudgetReason, restartSupersededReason, restartAgentFailureReason, restartMaintenanceCommandReason,
		restartBindingChangedReason, "binding_changed_during_resume", "continuation_dispatch_uncertain":
		return reason
	}
	return ""
}

func restartReasonText(reason string) string {
	if r, ok := restartReasons[publicRestartReason(reason)]; ok {
		return r.text
	}
	return restartReasons[""].text
}

func publicRestartReason(reason string) string {
	if strings.HasPrefix(reason, restartAttemptLimitReason+"_") {
		return restartPublicAttemptLimit
	}
	switch reason {
	case restartUserStopReason:
		return store.RestartOperatorStop
	case "interruption_expired":
		return "interruption_too_old"
	case restartAttemptLimitReason:
		return restartPublicAttemptLimit
	case restartRuntimeUnavailableReason, restartRouteChangedReason:
		return restartProviderUnavailableReason
	case restartWorkspaceUnavailableReason:
		return restartDirectoryMissingReason
	case restartWorktreeChangedReason:
		return restartWorktreeMissingReason
	default:
		return reason
	}
}

func restartOverride(actor, reason string) bool {
	scope := restartReasons[publicRestartReason(reason)].override
	return actor == restartOperator && scope != "" || actor == restartAgent && scope == restartBothActors
}

// WithoutPath keeps compact and extension views that omit workspace_path free of local paths.
func (s *RestartStatus) WithoutPath() *RestartStatus {
	if s == nil || s.MissingPath == "" {
		return s
	}
	view := *s
	view.MissingPath = ""
	return &view
}
