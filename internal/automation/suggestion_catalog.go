package automation

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const starterSuggestionCatalogVersion = "v1"

type suggestionCatalogEntry struct {
	key      string
	name     string
	prompt   string
	cronExpr string
}

var starterSuggestionCatalog = []suggestionCatalogEntry{
	{
		key:  "daily-workspace-briefing",
		name: "Daily workspace briefing",
		prompt: "Review recent workspace activity and prepare a concise briefing with priorities, " +
			"blockers, and next actions.",
		cronExpr: "0 8 * * *",
	},
	{
		key:      "weekday-standup-draft",
		name:     "Weekday standup draft",
		prompt:   "Review current workspace work and draft a standup update covering progress, plans, and blockers.",
		cronExpr: "0 9 * * 1-5",
	},
	{
		key:  "weekly-project-review",
		name: "Weekly project review",
		prompt: "Review the workspace projects and prepare a weekly summary of outcomes, risks, " +
			"decisions, and next priorities.",
		cronExpr: "0 16 * * 5",
	},
	{
		key:  "workspace-maintenance-scan",
		name: "Workspace maintenance scan",
		prompt: "Inspect the workspace for maintenance needs and report stale tasks, risky dependencies, " +
			"failing checks, and recommended cleanup.",
		cronExpr: "0 10 * * 1",
	},
}

type suggestionCatalogReader interface {
	ListJobs(context.Context, JobListQuery) (JobListPage, error)
	ListTriggers(context.Context, TriggerListQuery) (TriggerListPage, error)
}

// RoutineHistory keeps every decision. Only a hidden starter can yield a slot to a new routine.
func RoutineHistory(
	ctx context.Context,
	manager suggestionCatalogReader,
	scope store.ReadScope,
	workspaceID string,
	stored []Suggestion,
) ([]Suggestion, error) {
	for i := range stored {
		if !stored[i].PendingStarter() {
			continue
		}
		hidden, err := workspaceHasAutomations(ctx, manager, scope, workspaceID)
		if err != nil {
			return nil, err
		}
		if !hidden {
			break
		}
		retained := make([]Suggestion, 0, len(stored))
		for j := range stored {
			if !stored[j].PendingStarter() {
				retained = append(retained, stored[j])
			}
		}
		return retained, nil
	}
	return stored, nil
}

func workspaceHasAutomations(
	ctx context.Context, manager suggestionCatalogReader, scope store.ReadScope, workspaceID string,
) (bool, error) {
	jobs, err := manager.ListJobs(ctx, JobListQuery{
		ReadScope: scope, WorkspaceID: workspaceID, Scope: AutomationScopeWorkspace, Limit: 1,
	})
	if err != nil || len(jobs.Jobs) > 0 {
		return len(jobs.Jobs) > 0, err
	}
	triggers, err := manager.ListTriggers(ctx, TriggerListQuery{
		ReadScope: scope, WorkspaceID: workspaceID, Scope: AutomationScopeWorkspace, Limit: 1,
	})
	return len(triggers.Triggers) > 0, err
}

func (m *Manager) ensureStarterSuggestions(
	ctx context.Context,
	profileID string,
	workspaceID string,
	agentName string,
) error {
	for _, entry := range starterSuggestionCatalog {
		dedupKey := starterSuggestionDedupKey(entry.key)
		_, err := m.store.CreateSuggestion(ctx, &Suggestion{
			ID:          stableConfigID("sugcat", profileID, workspaceID, dedupKey),
			ProfileID:   profileID,
			WorkspaceID: workspaceID,
			Source:      SuggestionSourceCatalog,
			DedupKey:    dedupKey,
			Status:      SuggestionStatusPending,
			Payload: Job{
				ID:          suggestionJobID(profileID, workspaceID, dedupKey),
				ProfileID:   profileID,
				Scope:       AutomationScopeWorkspace,
				Name:        entry.name,
				TargetKind:  TargetKindAgent,
				AgentName:   agentName,
				WorkspaceID: workspaceID,
				Prompt:      entry.prompt,
				Schedule: &ScheduleSpec{
					Mode:          ScheduleModeCron,
					Expr:          entry.cronExpr,
					CatchUpPolicy: SchedulerCatchUpPolicyRunOnce,
				},
				Enabled:      true,
				Retry:        DefaultRetryConfig(),
				FireLimit:    DefaultFireLimitConfig(),
				FailureLimit: DefaultFailureLimit(),
				Source:       JobSourceDynamic,
			},
		}, m.config.Suggestions.PendingCap)
		if errors.Is(err, ErrSuggestionPendingCap) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func starterSuggestionDedupKey(key string) string {
	return "catalog:" + starterSuggestionCatalogVersion + ":" + strings.TrimSpace(key)
}

func suggestionJobID(profileID string, workspaceID string, dedupKey string) string {
	return stableConfigID("jobsug", profileID, workspaceID, dedupKey)
}
