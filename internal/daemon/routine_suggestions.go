package daemon

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/retention"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/searchdb"
)

// Start only after sign-in and index startup. A disabled role must not consume
// the day's run, so an operator can enable suggestions without a restart.
func (d *Daemon) startRoutineSuggestions(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
	sessions *session.Manager,
	provider instanceRepositoryProvider,
) error {
	if state.automation == nil || state.backgroundModel == nil || state.sessionSearch == nil {
		return nil
	}
	repo, ok := state.registry.(automation.Store)
	if !ok {
		return nil
	}
	var next time.Time
	cooldowns := routineCooldowns{}
	worker := retention.NewPeriodicWorker("routine suggestions", func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-d.readyCh:
		}
		now := d.currentTime()
		if now.Before(next) || !routineSuggestionsEnabled(state) || d.admission.CheckSignIn() != nil {
			return nil
		}
		status, err := state.sessionSearch.Status(ctx)
		if err != nil || status.State != sessionsearch.StateReady && status.State != sessionsearch.StateDegraded {
			return err
		}
		cooldowns.expire(now)
		err = suggestWorkspaceRoutines(ctx, state, provider, repo, sessions, now, cooldowns)
		next = cooldowns.next(now, err)
		return err
	}, time.Minute, func(err error) {
		if !errors.Is(err, context.Canceled) {
			state.logger.Warn("daemon: routine suggestion sweep failed")
		}
	})
	if err := worker.Start(ctx); err != nil {
		return err
	}
	cleanup.add(worker.Shutdown)
	state.runtimeWorkers.routineSuggestions = worker
	return nil
}

func routineSuggestionsEnabled(state *bootState) bool {
	cfg := state.currentConfig()
	return cfg.Automation.Enabled && cfg.Agents.AlwaysOn.RoutineSuggestions && cfg.Roles.Background.Enabled
}

// A retry in one workspace must not repeat completed model calls in another.
type routineCooldowns map[[2]string]time.Time

func (c routineCooldowns) expire(now time.Time) {
	maps.DeleteFunc(c, func(_ [2]string, until time.Time) bool { return !until.After(now) })
}

func routineNextAttempt(now time.Time, err error) time.Time {
	if err != nil {
		return now.Add(time.Hour)
	}
	return now.Add(24 * time.Hour)
}

func (c routineCooldowns) record(key [2]string, now time.Time, err error) error {
	c[key] = routineNextAttempt(now, err)
	// Doctor reports the configuration problem. Keep the retry without a sweep warning.
	if errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) {
		return nil
	}
	return err
}

func (c routineCooldowns) next(now time.Time, err error) time.Time {
	next := routineNextAttempt(now, err)
	for _, until := range c {
		if until.Before(next) {
			next = until
		}
	}
	return next
}

type routineWorkspace struct {
	fallback *agentinstance.Instance
	agents   map[string]string
}

// Collect all active agents before selecting a recipient. Keep the first instance
// in stable ID order as a fallback for conversations with different agents.
func suggestWorkspaceRoutines(
	ctx context.Context,
	state *bootState,
	provider instanceRepositoryProvider,
	repo automation.Store,
	sessions *session.Manager,
	now time.Time,
	cooldowns routineCooldowns,
) error {
	query := agentinstance.ListQuery{
		AllProfiles: true, AllWorkspaces: true, State: instanceStateActive, Limit: 100,
	}
	seen := map[[2]string]*routineWorkspace{}
	var workspaces []*routineWorkspace
	var failures error
	for {
		page, err := provider.Instances().List(ctx, query)
		if err != nil {
			return errors.Join(failures, err)
		}
		for i := range page {
			instance := &page[i]
			if !routineSuggestionsEnabled(state) || ctx.Err() != nil {
				return errors.Join(failures, ctx.Err())
			}
			key := [2]string{instance.ProfileID, instance.WorkspaceID}
			if instance.WorkspaceID == "" || instance.MainSessionID == "" || cooldowns[key].After(now) {
				continue
			}
			if seen[key] == nil {
				seen[key] = &routineWorkspace{fallback: instance, agents: make(map[string]string)}
				workspaces = append(workspaces, seen[key])
			}
			seen[key].agents[instance.AgentName] = instance.ID
		}
		if len(page) < query.Limit {
			break
		}
		query.AfterID = page[len(page)-1].ID
	}
	for _, workspace := range workspaces {
		if !routineSuggestionsEnabled(state) || ctx.Err() != nil {
			return errors.Join(failures, ctx.Err())
		}
		err := suggestFromCatalog(ctx, state, repo, sessions, workspace, now)
		key := [2]string{workspace.fallback.ProfileID, workspace.fallback.WorkspaceID}
		if err := cooldowns.record(key, now, err); err != nil {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}

func suggestFromCatalog(
	ctx context.Context,
	state *bootState,
	repo automation.Store,
	sessions *session.Manager,
	workspace *routineWorkspace,
	now time.Time,
) error {
	instance := workspace.fallback
	scope := store.ReadScope{ProfileID: instance.ProfileID}
	existing, err := repo.ListSuggestions(ctx, scope, instance.WorkspaceID, "")
	if err != nil {
		return err
	}
	existing, err = automation.RoutineHistory(ctx, state.automation, scope, instance.WorkspaceID, existing)
	if err != nil {
		return err
	}
	pending := 0
	for i := range existing {
		if existing[i].Status == automation.SuggestionStatusPending {
			pending++
		}
	}
	pendingCap := min(state.currentConfig().Automation.Suggestions.PendingCap, automation.DefaultSuggestionPendingCap)
	if pending >= pendingCap {
		return nil
	}
	messages, err := routineMessages(ctx, state, sessions, instance, now)
	if err != nil {
		return err
	}
	if len(messages) < 2 {
		return nil
	}
	schedules, err := routineSchedules(ctx, state.automation, scope, instance.WorkspaceID)
	if err != nil {
		return err
	}
	input := automation.RoutineInput{
		Agents:      workspace.agents,
		Schedules:   schedules,
		InstanceID:  instance.ID,
		AgentName:   instance.AgentName,
		WorkspaceID: instance.WorkspaceID,
		ProfileID:   instance.ProfileID,
		Store:       repo,
		Runner:      state.backgroundModel,
		Now:         now,
		PendingCap:  pendingCap,
		Existing:    existing,
		Messages:    messages,
	}
	if !routineSuggestionsEnabled(state) {
		return nil
	}
	_, err = automation.SuggestRoutines(ctx, input)
	return err
}

func routineMessages(
	ctx context.Context,
	state *bootState,
	sessions *session.Manager,
	instance *agentinstance.Instance,
	now time.Time,
) ([]automation.RoutineMessage, error) {
	scope := store.ReadScope{ProfileID: instance.ProfileID}
	catalog, err := sessions.SearchableSessions(
		ctx,
		session.ListQuery{ReadScope: scope, WorkspaceID: instance.WorkspaceID},
	)
	if err != nil {
		return nil, err
	}
	sessionAgents := make(map[string]string, len(catalog.Sessions))
	refs := make([]sessionsearch.SessionRef, 0, len(catalog.Sessions))
	for i := range catalog.Sessions {
		row := &catalog.Sessions[i]
		if row.WorkspaceID == instance.WorkspaceID {
			sessionAgents[row.ID] = row.AgentName
			refs = append(refs, sessionsearch.SessionRef(*row))
		}
	}
	messages, err := state.sessionSearch.OperatorMessages(
		ctx,
		refs,
		searchdb.Period{From: now.Add(-automation.RoutineWindow), Before: now.Add(time.Millisecond)},
	)
	if err != nil {
		return nil, err
	}
	result := make([]automation.RoutineMessage, 0, len(messages))
	for i := range messages {
		row := &messages[i]
		result = append(result, automation.RoutineMessage{
			ProfileID:   instance.ProfileID,
			WorkspaceID: instance.WorkspaceID,
			AgentName:   sessionAgents[row.SessionID],
			SessionID:   row.SessionID,
			MessageID:   row.EntryKey,
			Text:        row.Content,
			OccurredAt:  time.UnixMilli(row.OccurredAt).UTC(),
		})
	}
	return result, nil
}

func routineSchedules(
	ctx context.Context,
	manager automationRuntime,
	scope store.ReadScope,
	workspace string,
) ([]automation.Job, error) {
	query := automation.JobListQuery{
		ReadScope:   scope,
		Scope:       automation.AutomationScopeWorkspace,
		WorkspaceID: workspace,
	}
	var jobs []automation.Job
	for {
		page, err := manager.ListJobs(ctx, query)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, page.Jobs...)
		if !page.HasMore {
			return jobs, nil
		}
		query.Cursor = page.NextCursor
	}
}
