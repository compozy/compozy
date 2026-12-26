package core

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
)

const (
	automationJobFailureNotification     = "automation-job-failure"
	automationTriggerFailureNotification = "automation-trigger-failure"
)

func (h *BaseHandlers) automationFailureNotificationItems(
	ctx context.Context, reader attention.AutomationFailureReader, scope attention.Scope,
	labels map[string]string, groups automationFailureGroups,
) ([]contract.AttentionNotificationPayload, error) {
	if h.Automation == nil {
		return nil, nil
	}
	// The bell reads all source profiles. The active profile owns the receipts.
	failures, err := reader.ListUnreadAutomationFailures(
		ctx, scope, store.ReadScope{AllProfiles: true}, slices.Sorted(maps.Keys(labels)),
	)
	if err != nil {
		return nil, fmt.Errorf("api: list automation failures for notifications: %w", err)
	}
	items := make([]contract.AttentionNotificationPayload, 0, len(failures))
	for _, run := range failures {
		if groups != nil {
			groups[run.OccurrenceID] = automationFailureSource{
				profile: run.ProfileID, workspace: run.WorkspaceID, job: run.JobID, trigger: run.TriggerID,
			}
		}
		kind, owner := automationJobFailureNotification, run.JobID
		if run.TriggerID != "" {
			kind, owner = automationTriggerFailureNotification, run.TriggerID
		}
		items = append(items, contract.AttentionNotificationPayload{
			ID: run.OccurrenceID, Kind: kind, SourceID: owner, RunID: run.RunID,
			WorkspaceID: run.WorkspaceID, Title: owner, Detail: automationFailureDetail(run),
			FailureStreak: run.FailureStreak, PausedJob: run.PausedJob, OccurredAt: run.OccurredAt,
		})
	}
	return items, nil
}

type automationFailureSource struct {
	profile, workspace, job, trigger string
}

type automationFailureGroups map[string]automationFailureSource

// Collapse only visible occurrences after receipt filtering and newest-first sorting.
// The snapshot retains every underlying run so a receipt cannot clear a later failure.
func (groups automationFailureGroups) collapse(
	items []contract.AttentionNotificationPayload,
) []contract.AttentionNotificationPayload {
	leaders := make(map[automationFailureSource]int)
	rows := items[:0]
	for _, item := range items {
		if source, ok := groups[item.ID]; ok {
			if index, found := leaders[source]; found {
				rows[index].UnreadFailures++
				continue
			}
			leaders[source] = len(rows)
			item.ID = attention.AutomationFailureGroupPrefix + item.RunID
			item.UnreadFailures = 1
		}
		rows = append(rows, item)
	}
	return rows
}

func automationFailureDetail(run attention.AutomationFailure) string {
	switch {
	case run.FailureStreak == 0:
		return "Run failed"
	case run.PausedJob && run.FailureStreak == 1:
		return "Paused after 1 failed run"
	case run.PausedJob:
		return fmt.Sprintf("Paused after %d failed runs", run.FailureStreak)
	default:
		return fmt.Sprintf("%d runs failed in a row", run.FailureStreak)
	}
}

func (h *BaseHandlers) applyAutomationFailureTitles(
	ctx context.Context,
	items []contract.AttentionNotificationPayload,
) {
	type source struct{ kind, id string }
	titles := make(map[source]string)
	for i := range items {
		item := &items[i]
		key := source{kind: item.Kind, id: item.SourceID}
		title, seen := titles[key]
		if !seen {
			switch item.Kind {
			case automationJobFailureNotification:
				job, err := h.Automation.GetJob(ctx, item.SourceID)
				if err == nil {
					title = job.Name
				}
			case automationTriggerFailureNotification:
				trigger, err := h.Automation.GetTrigger(ctx, item.SourceID)
				if err == nil {
					title = trigger.Name
				}
			default:
				continue
			}
			title = strings.TrimSpace(redact.String(title))
			titles[key] = title
		}
		if title != "" {
			item.Title = title
		}
	}
}
