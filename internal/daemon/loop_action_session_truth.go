package daemon

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

type loopActionSessionTokenUsage interface {
	TokenUsage(context.Context, string) ([]store.TokenUsage, error)
}

// sessionProjectedTokens reads the session usage projection when the live
// prompt stream reported nothing; zero means the projection is empty too.
func (r *loopActionRuntime) sessionProjectedTokens(ctx context.Context, sessionID string) int64 {
	trimmed := strings.TrimSpace(sessionID)
	if r == nil || trimmed == "" {
		return 0
	}
	reader, ok := r.sessions.(loopActionSessionTokenUsage)
	if !ok {
		return 0
	}
	usage, err := reader.TokenUsage(ctx, trimmed)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			r.logger.Warn(
				"daemon: read loop action session token usage",
				"session_id", trimmed,
				"error", err,
			)
		}
		return 0
	}
	return sessionTokenUsageTotal(usage)
}

func sessionTokenUsageTotal(usage []store.TokenUsage) int64 {
	var total int64
	for idx := range usage {
		turn := &usage[idx]
		switch {
		case turn.TotalTokens != nil:
			total += *turn.TotalTokens
		case turn.InputTokens != nil || turn.OutputTokens != nil:
			if turn.InputTokens != nil {
				total += *turn.InputTokens
			}
			if turn.OutputTokens != nil {
				total += *turn.OutputTokens
			}
		}
	}
	return total
}

// persistBoundActionSession records the executing ACP session on the leased execution
// so run detail and session links resolve while the node is still live.
func (r *loopActionRuntime) persistBoundActionSession(
	ctx context.Context,
	claimed *claimedLoopAction,
	sessionID string,
) bool {
	if r == nil || claimed == nil {
		return true
	}
	bindCtx, cancel := loopExecutionActivationContext(ctx)
	defer cancel()
	current, err := r.store.GetExecution(bindCtx, claimed.exec.ID)
	if err != nil {
		r.logger.Error(
			"daemon: read loop action execution session binding",
			daemonExecutionIDKey, claimed.exec.ID,
			daemonLoopRunIDKey, claimed.exec.LoopRunID,
			"session_id", sessionID,
			"error", err,
		)
		return loopActionSessionBindingTerminalError(err)
	}
	if strings.TrimSpace(current.SessionID) == sessionID {
		return true
	}
	if err := r.executions.BindSession(bindCtx, claimed.fence, sessionID); err != nil {
		// The node execution stays healthy without the durable link; losing it
		// only degrades run detail navigation, so log instead of failing the run.
		r.logger.Error(
			"daemon: bind loop action execution session",
			daemonExecutionIDKey, claimed.exec.ID,
			daemonLoopRunIDKey, claimed.exec.LoopRunID,
			"session_id", sessionID,
			"error", err,
		)
		return loopActionSessionBindingTerminalError(err)
	}
	return true
}

func loopActionSessionBindingTerminalError(err error) bool {
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, store.ErrClosed) ||
		errors.Is(err, execution.ErrInvalidClaimToken) ||
		errors.Is(err, execution.ErrLeaseExpired) ||
		errors.Is(err, execution.ErrInvalidStatusTransition) ||
		errors.Is(err, execution.ErrValidation) ||
		errors.Is(err, execution.ErrPermissionDenied) ||
		errors.Is(err, execution.ErrNotFound) ||
		errors.Is(err, execution.ErrPayloadTooLarge) ||
		errors.Is(err, execution.ErrConflict)
}
