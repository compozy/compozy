package daemon

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const loopSubagentListPageLimit = 100

type loopActionSubagentAwaiter struct {
	subagents  session.SubagentService
	subscriber session.SubagentUpdateSubscriber
	sessions   loopPromptSessionManager
	logger     *slog.Logger
}

var _ looppkg.ActionSubagentAwaiter = (*loopActionSubagentAwaiter)(nil)

func newLoopActionSubagentAwaiter(
	subagents session.SubagentService,
	sessions loopPromptSessionManager,
	logger *slog.Logger,
) *loopActionSubagentAwaiter {
	if logger == nil {
		logger = slog.Default()
	}
	var subscriber session.SubagentUpdateSubscriber
	if candidate, ok := subagents.(session.SubagentUpdateSubscriber); ok {
		subscriber = candidate
	}
	return &loopActionSubagentAwaiter{
		subagents:  subagents,
		subscriber: subscriber,
		sessions:   sessions,
		logger:     logger,
	}
}

func (a *loopActionSubagentAwaiter) ListHostSubagents(
	ctx context.Context,
	workspaceID looppkg.WorkspaceID,
	parentSessionID string,
) ([]looppkg.ActionSubagentSummary, error) {
	if a == nil || a.subagents == nil {
		return nil, errors.New("daemon: subagent service is unavailable")
	}
	query := store.SubagentListQuery{
		WorkspaceID:     strings.TrimSpace(string(workspaceID)),
		ParentSessionID: strings.TrimSpace(parentSessionID),
		Origins:         []string{store.SubagentOriginDelegated},
		Limit:           loopSubagentListPageLimit,
	}
	summaries := []looppkg.ActionSubagentSummary{}
	for {
		page, err := a.subagents.List(ctx, query)
		if err != nil {
			return nil, err
		}
		for index := range page.Items {
			row := &page.Items[index]
			if !isHostMediatedSubagent(row) {
				continue
			}
			tokensUsed := int64(0)
			if row.ChildSessionID != nil {
				tokensUsed = a.childSessionTokens(ctx, *row.ChildSessionID)
			}
			summaries = append(summaries, summarizeHostSubagent(row, tokensUsed))
		}
		if page.NextCursor == "" {
			return summaries, nil
		}
		query.Cursor = page.NextCursor
	}
}

func (a *loopActionSubagentAwaiter) SubscribeHostSubagents(
	ctx context.Context,
	parentSessionID string,
) (<-chan looppkg.ActionSubagentUpdate, func(), error) {
	if a == nil || a.subscriber == nil {
		return nil, nil, errors.New("daemon: subagent update subscriber is unavailable")
	}
	adapterCtx, cancelAdapter := context.WithCancel(ctx)
	rawCh, cancelUpstream, err := a.subscriber.SubscribeSubagentUpdates(adapterCtx, strings.TrimSpace(parentSessionID))
	if err != nil {
		cancelAdapter()
		return nil, nil, err
	}
	out := make(chan looppkg.ActionSubagentUpdate)
	done := make(chan struct{})
	var cleanupOnce sync.Once
	go func() {
		defer close(done)
		defer close(out)
		for {
			var update session.SubagentUpdate
			var ok bool
			select {
			case <-adapterCtx.Done():
				return
			case update, ok = <-rawCh:
				if !ok {
					return
				}
			}
			row := &update.Subagent.SessionSubagent
			if !update.Removed && !isHostMediatedSubagent(row) {
				continue
			}
			mapped := looppkg.ActionSubagentUpdate{
				Subagent: summarizeHostSubagent(row, 0),
				Removed:  update.Removed,
			}
			select {
			case out <- mapped:
			case <-adapterCtx.Done():
				return
			}
		}
	}()
	cleanup := func() {
		cleanupOnce.Do(func() {
			cancelAdapter()
			cancelUpstream()
			<-done
		})
	}
	return out, cleanup, nil
}

func (a *loopActionSubagentAwaiter) IsSessionStopped(
	ctx context.Context,
	sessionID string,
) (bool, error) {
	if a == nil || a.sessions == nil {
		return false, nil
	}
	trimmed := strings.TrimSpace(sessionID)
	if trimmed == "" {
		return true, nil
	}
	info, err := a.sessions.Status(ctx, trimmed)
	if errors.Is(err, session.ErrSessionNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if info == nil {
		return true, nil
	}
	return info.State == session.StateStopped || info.State == session.StateStopping || info.State == session.StateOrphaned, nil
}

func (a *loopActionSubagentAwaiter) childSessionTokens(ctx context.Context, childSessionID string) int64 {
	if a == nil || a.sessions == nil {
		return 0
	}
	reader, ok := a.sessions.(loopActionSessionTokenUsage)
	if !ok {
		return 0
	}
	trimmed := strings.TrimSpace(childSessionID)
	if trimmed == "" {
		return 0
	}
	usage, err := reader.TokenUsage(ctx, trimmed)
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, session.ErrSessionNotFound) {
			a.logger.Warn(
				"daemon: read loop subagent token usage",
				"session_id", trimmed,
				"error", err,
			)
		}
		return 0
	}
	return sessionTokenUsageTotal(usage)
}

func isHostMediatedSubagent(row *store.SessionSubagent) bool {
	return row.Origin == store.SubagentOriginDelegated
}

func summarizeHostSubagent(row *store.SessionSubagent, tokensUsed int64) looppkg.ActionSubagentSummary {
	return looppkg.ActionSubagentSummary{
		ID:         row.ID,
		Status:     row.Status,
		TokensUsed: tokensUsed,
		Terminal:   store.IsSubagentStatusTerminal(row.Status),
		Completed:  row.Status == store.SubagentStatusCompleted,
	}
}
