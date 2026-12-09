package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
)

const maxSubprocessHealthEscalationDiagnosticBytes = 1024

type subprocessHealthExecutionSource interface {
	ListExecutionsBySession(context.Context, string) ([]execution.Execution, error)
}

type subprocessHealthEscalationActor interface {
	MarkExecutionNeedsAttention(context.Context, *execution.Execution, string) (execution.Execution, error)
}

type subprocessHealthEscalator struct {
	executions subprocessHealthExecutionSource
	actor      subprocessHealthEscalationActor
	threshold  int
	logger     *slog.Logger
}

var _ session.SubprocessHealthNotifier = (*subprocessHealthEscalator)(nil)
var _ subprocessHealthRuntimeNotifier = (*subprocessHealthEscalator)(nil)

func newSubprocessHealthEscalator(
	executions subprocessHealthExecutionSource,
	actor subprocessHealthEscalationActor,
	threshold int,
	logger *slog.Logger,
) (*subprocessHealthEscalator, error) {
	if executions == nil {
		return nil, errors.New("daemon: subprocess health execution source is required")
	}
	if actor == nil {
		return nil, errors.New("daemon: subprocess health escalation actor is required")
	}
	if threshold < 0 {
		return nil, fmt.Errorf("daemon: subprocess health escalation threshold must be zero or positive: %d", threshold)
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &subprocessHealthEscalator{
		executions: executions,
		actor:      actor,
		threshold:  threshold,
		logger:     logger,
	}, nil
}

func (*subprocessHealthEscalator) OnSessionCreated(context.Context, *session.Session) {}

func (e *subprocessHealthEscalator) OnSessionStopped(ctx context.Context, sess *session.Session) {
	if e == nil || e.threshold == 0 || sess == nil {
		return
	}
	info := sess.Info()
	if info == nil || info.StopReason != store.StopAgentCrashed {
		return
	}
	e.escalate(ctx, session.SubprocessHealthSnapshot{
		SessionID:   info.ID,
		WorkspaceID: info.WorkspaceID,
		AgentName:   info.AgentName,
	}, "agent subprocess crashed", true)
}

func (e *subprocessHealthEscalator) OnSubprocessHealth(
	ctx context.Context,
	observation session.SubprocessHealthSnapshot,
) {
	if e == nil || e.threshold == 0 ||
		observation.Health.ConsecutiveFailures < e.threshold ||
		!subprocess.HealthFailureDetected(observation.Health) {
		return
	}
	reason := subprocess.HealthFailureReason(observation.Health)
	if strings.TrimSpace(reason) == "" {
		reason = "subprocess reported an unhealthy verdict"
	}
	e.escalate(ctx, observation, reason, false)
}

func (e *subprocessHealthEscalator) escalate(
	ctx context.Context,
	observation session.SubprocessHealthSnapshot,
	reason string,
	confirmedCrash bool,
) {
	sessionID := strings.TrimSpace(observation.SessionID)
	if sessionID == "" {
		return
	}
	executions, err := e.executions.ListExecutionsBySession(ctx, sessionID)
	if err != nil {
		e.logFailure("list loop executions", observation, nil, err)
		return
	}
	candidates := activeExecutionsForSession(executions, sessionID)
	if len(candidates) == 0 {
		return
	}
	if len(candidates) != 1 {
		e.logFailure(
			"resolve loop execution",
			observation,
			nil,
			fmt.Errorf("daemon: session %q has %d nonterminal loop executions", sessionID, len(candidates)),
		)
		return
	}

	exec := &candidates[0]
	if confirmedCrash && exec.IsLoopWorker() {
		return
	}
	diagnostic := diagnostics.RedactAndBound(
		"subprocess health degraded: "+strings.TrimSpace(reason),
		maxSubprocessHealthEscalationDiagnosticBytes,
	)
	updated, err := e.actor.MarkExecutionNeedsAttention(ctx, exec, diagnostic)
	if errors.Is(err, execution.ErrInvalidStatusTransition) ||
		errors.Is(err, execution.ErrConflict) ||
		errors.Is(err, execution.ErrTerminalCommandInProgress) {
		return
	}
	if err != nil {
		e.logFailure("mark loop execution needs attention", observation, exec, err)
		return
	}
	e.logger.Warn(
		"daemon: subprocess health escalated loop execution",
		daemonWorkspaceIDKey, strings.TrimSpace(observation.WorkspaceID),
		"session_id", sessionID,
		"agent_name", strings.TrimSpace(observation.AgentName),
		daemonLoopRunIDKey, strings.TrimSpace(updated.LoopRunID),
		daemonExecutionIDKey, strings.TrimSpace(updated.ID),
		daemonStatusField, string(updated.Status),
	)
}

func activeExecutionsForSession(executions []execution.Execution, sessionID string) []execution.Execution {
	active := make([]execution.Execution, 0, 1)
	for idx := range executions {
		exec := &executions[idx]
		if strings.TrimSpace(exec.SessionID) != sessionID {
			continue
		}
		switch exec.Status.Normalize() {
		case execution.StatusQueued,
			execution.StatusClaimed,
			execution.StatusStarting,
			execution.StatusRunning:
			active = append(active, *exec)
		}
	}
	return active
}

func (e *subprocessHealthEscalator) logFailure(
	operation string,
	observation session.SubprocessHealthSnapshot,
	exec *execution.Execution,
	err error,
) {
	loopRunID := ""
	executionID := ""
	if exec != nil {
		loopRunID = strings.TrimSpace(exec.LoopRunID)
		executionID = strings.TrimSpace(exec.ID)
	}
	e.logger.Error(
		"daemon: subprocess health escalation failed",
		"operation", operation,
		daemonWorkspaceIDKey, strings.TrimSpace(observation.WorkspaceID),
		"session_id", strings.TrimSpace(observation.SessionID),
		"agent_name", strings.TrimSpace(observation.AgentName),
		daemonLoopRunIDKey, loopRunID,
		daemonExecutionIDKey, executionID,
		"error", err,
	)
}
