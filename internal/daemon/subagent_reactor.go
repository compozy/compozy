package daemon

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (d *Daemon) bootSubagents(_ context.Context, state *bootState) error {
	manager, ok := state.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	db, ok := state.registry.(store.SubagentStore)
	if !ok {
		return errors.New("daemon: registry does not implement the subagent store")
	}
	service, err := session.NewSubagentService(db, manager,
		session.WithSubagentFiles(d.homePaths.HomeDir, func() *worktree.Service { return state.worktrees }),
		session.WithSubagentWorktrees(daemonSubagentWorktrees{lookup: func() subagentWorktreeService {
			if state.worktrees == nil {
				return nil
			}
			return state.worktrees
		}}),
		session.WithSubagentResultLimit(func(ctx context.Context, workspaceID string) (int, error) {
			workspace, err := state.workspaceResolver.Resolve(ctx, workspaceID)
			if err != nil {
				return 0, err
			}
			return workspace.Config.SubagentResultMaxChars(), nil
		}),
		session.WithSubagentSettledDispatcher(subagentSettledBridge{state: state}),
		session.WithSubagentCaseLine(subagentCaseLine(state)),
	)
	if err != nil {
		return fmt.Errorf("daemon: create subagent service: %w", err)
	}
	manager.SetSubagentService(service)
	state.subagents = service
	// Runtime deps are assembled before this step; HTTP/UDS read them at server boot.
	state.deps.Subagents = service
	return nil
}

type subagentSettledBridge struct{ state *bootState }

var _ session.SubagentSettledDispatcher = subagentSettledBridge{}

func (b subagentSettledBridge) DispatchSubagentSettled(ctx context.Context, row *store.SessionSubagent) error {
	if b.state.browser != nil && row.ChildSessionID != nil {
		child, err := browserSessionDirectory(b).read(ctx, *row.ChildSessionID)
		if err != nil {
			b.state.logger.WarnContext(
				ctx,
				"Cannot read the settled browser session",
				"session_id",
				*row.ChildSessionID,
				"error",
				err,
			)
		} else {
			b.state.browser.changes.enqueue(browserSessionScope(child.ProfileID, child.WorkspaceID), child.ID)
		}
	}
	if b.state.hooks == nil {
		return nil
	}
	dispatcher, ok := b.state.hooks.(interface {
		DispatchSubagentSettled(context.Context, hooks.SubagentSettledPayload) (hooks.SubagentSettledPayload, error)
	})
	if !ok {
		return errors.New("daemon: hook runtime lacks subagent dispatch")
	}
	location := session.SubagentLocationFor(row, "")
	if location.Tree != nil {
		withTree := *row
		withTree.Worktree = location.Tree
		row = &withTree
	}
	payload := hooks.SubagentSettledPayload{
		Placement: location.Placement, Computer: location.Computer, CodeReturn: location.Code,
		Isolation:       row.Isolation,
		Worktree:        subagentSettledWorktree(row),
		FileReturn:      session.SubagentFileReturn(row),
		Event:           hooks.HookSubagentSettled,
		Timestamp:       row.UpdatedAt,
		WorkspaceID:     row.WorkspaceID,
		SubagentID:      row.ID,
		ParentSessionID: row.ParentSessionID,
		ChildSessionID:  row.ChildSessionID,
		Origin:          row.Origin,
		Status:          row.Status,
		Runtime:         hooks.SubagentRuntimePayload{Provider: row.RuntimeProvider, Model: row.RuntimeModel},
		Role:            row.Role,
		Depth:           row.Depth,
		TaskChars:       int(row.TaskChars),
		ResultTruncated: row.ResultTruncated,
		Labels:          maps.Clone(row.Labels),
	}
	if payload.Isolation == "" {
		payload.Isolation = "shared"
	}
	if row.SettledAt != nil {
		payload.Timestamp = *row.SettledAt
	}
	if row.StartedAt != nil && row.SettledAt != nil {
		payload.DurationMS = row.SettledAt.Sub(*row.StartedAt).Milliseconds()
	}
	if b.state.notifier != nil {
		profile, err := b.state.notifier.sessionProfile(ctx, row.ParentSessionID)
		if err != nil {
			return err
		}
		payload.ProfileID = profile
	}
	payload.Usage = b.settledUsage(ctx, row)
	_, err := dispatcher.DispatchSubagentSettled(ctx, payload)
	return err
}

func (b subagentSettledBridge) settledUsage(
	ctx context.Context,
	row *store.SessionSubagent,
) *hooks.SubagentUsagePayload {
	if row.Usage != nil {
		return &hooks.SubagentUsagePayload{
			TotalTokens: new(row.Usage.TotalTokens),
			ToolUses:    new(row.Usage.ToolUses),
		}
	}
	if row.ChildSessionID == nil || *row.ChildSessionID == "" || b.state.observer == nil {
		return nil
	}
	stats, err := b.state.observer.QueryTokenStats(ctx, store.TokenStatsQuery{SessionID: *row.ChildSessionID})
	if err != nil {
		if b.state.logger != nil {
			b.state.logger.Warn(
				"subagent settled: query child token stats failed",
				"subagent_id", row.ID,
				"child_session_id", *row.ChildSessionID,
				"error", err,
			)
		}
		return nil
	}
	var total int64
	var reported bool
	for _, stat := range stats {
		if stat.TotalTokens != nil {
			total += *stat.TotalTokens
			reported = true
		}
	}
	if !reported {
		return nil
	}
	return &hooks.SubagentUsagePayload{
		TotalTokens: new(total),
	}
}

func subagentSettledWorktree(row *store.SessionSubagent) *hooks.SubagentWorktreePayload {
	wt := row.WorktreeState()
	if row.Isolation != worktreeKey || wt.ID == "" {
		return nil
	}
	facts := wt.Facts
	payload := &hooks.SubagentWorktreePayload{
		ID: wt.ID, Name: wt.Name, Branch: wt.Branch, BaseRef: wt.BaseRef, BaseSHA: wt.BaseSHA, Path: wt.Path,
		HeadSHA: facts.HeadSHA, CommitsAhead: facts.CommitsAhead, DirtyFiles: facts.DirtyFiles,
		PullRequestStatus: facts.PRStatus,
	}
	if !facts.ObservedAt.IsZero() {
		payload.ObservedAt = new(facts.ObservedAt)
	}
	if facts.PRNumber != nil && facts.PRURL != "" {
		switch facts.PRStatus {
		case subagentPRStatusOpen, subagentPRStatusDraft, subagentPRStatusMerged, subagentPRStatusClosed:
			payload.PullRequest = &hooks.SubagentPullRequestPayload{
				URL:    facts.PRURL,
				Number: *facts.PRNumber,
				State:  facts.PRStatus,
			}
		}
	}
	return payload
}

func (d *Daemon) SubagentService() session.SubagentService {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.subagents
}
