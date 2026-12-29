package daemon

import (
	"context"
	"errors"
	"time"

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
		next = now.Add(24 * time.Hour)
		return suggestWorkspaceRoutines(ctx, state, provider, repo, sessions, now)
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

// One active instance owns the background charge and the proposed job per workspace.
// The instance list has stable ID order. Never share inputs across profiles.
func suggestWorkspaceRoutines(
	ctx context.Context,
	state *bootState,
	provider instanceRepositoryProvider,
	repo automation.Store,
	sessions *session.Manager,
	now time.Time,
) error {
	query := agentinstance.ListQuery{
		AllProfiles: true, AllWorkspaces: true, State: instanceStateActive, Limit: 100,
	}
	seen := map[[2]string]bool{}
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
			if instance.WorkspaceID == "" || instance.MainSessionID == "" || seen[key] {
				continue
			}
			seen[key] = true
			if err := suggestFromCatalog(ctx, state, repo, sessions, instance, now); err != nil {
				failures = errors.Join(failures, err)
			}
		}
		if len(page) < query.Limit {
			return failures
		}
		query.AfterID = page[len(page)-1].ID
	}
}

func suggestFromCatalog(
	ctx context.Context,
	state *bootState,
	repo automation.Store,
	sessions *session.Manager,
	instance *agentinstance.Instance,
	now time.Time,
) error {
	scope := store.ReadScope{ProfileID: instance.ProfileID}
	existing, err := repo.ListSuggestions(ctx, scope, instance.WorkspaceID, "")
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
	catalog, err := sessions.SearchableSessions(
		ctx,
		session.ListQuery{ReadScope: scope, WorkspaceID: instance.WorkspaceID},
	)
	if err != nil {
		return err
	}
	refs := make([]sessionsearch.SessionRef, 0, len(catalog.Sessions))
	for i := range catalog.Sessions {
		row := &catalog.Sessions[i]
		if row.WorkspaceID == instance.WorkspaceID {
			refs = append(refs, sessionsearch.SessionRef(*row))
		}
	}
	messages, err := state.sessionSearch.OperatorMessages(
		ctx,
		refs,
		searchdb.Period{From: now.Add(-automation.RoutineWindow), Before: now.Add(time.Millisecond)},
	)
	if err != nil {
		return err
	}
	input := automation.RoutineInput{
		InstanceID:  instance.ID,
		AgentName:   instance.AgentName,
		WorkspaceID: instance.WorkspaceID,
		ProfileID:   instance.ProfileID,
		Store:       repo,
		Runner:      state.backgroundModel,
		Now:         now,
		PendingCap:  pendingCap,
		Existing:    existing,
		Messages:    make([]automation.RoutineMessage, 0, len(messages)),
	}
	for i := range messages {
		row := &messages[i]
		input.Messages = append(input.Messages, automation.RoutineMessage{
			ProfileID:   instance.ProfileID,
			WorkspaceID: instance.WorkspaceID,
			SessionID:   row.SessionID,
			MessageID:   row.EntryKey,
			Text:        row.Content,
			OccurredAt:  time.UnixMilli(row.OccurredAt).UTC(),
		})
	}
	if !routineSuggestionsEnabled(state) {
		return nil
	}
	_, err = automation.SuggestRoutines(ctx, input)
	return err
}
