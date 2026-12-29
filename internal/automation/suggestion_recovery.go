package automation

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/resources"
)

func (m *Manager) recoverAcceptedSuggestionsLocked(ctx context.Context) error {
	accepted, err := m.store.ListAcceptedSuggestions(ctx)
	if err != nil {
		return fmt.Errorf("automation: list accepted suggestions for recovery: %w", err)
	}
	for i := range accepted {
		suggestion := &accepted[i]
		// Atomic acceptance stores the prepared job. Its payload is history,
		// even when the operator later changes or deletes the definition.
		if !suggestion.Payload.CreatedAt.IsZero() {
			m.recordSuggestionTransition(ctx, suggestion, suggestion.Payload.ID)
			continue
		}
		id := suggestionJobID(suggestion.ProfileID, suggestion.WorkspaceID, suggestion.DedupKey)
		current, lookupErr := m.authoritativeJobDefinition(ctx, id)
		if errors.Is(lookupErr, ErrJobNotFound) {
			prepared, prepareErr := m.prepareSuggestedJob(ctx, suggestion)
			if prepareErr != nil {
				return prepareErr
			}
			current, lookupErr = m.persistPreparedJobDefinition(ctx, prepared)
		}
		if lookupErr != nil {
			return fmt.Errorf("automation: recover accepted suggestion %q: %w", suggestion.ID, lookupErr)
		}
		suggestion.Payload.ID = id
		suggestion.Payload.CreatedAt = current.CreatedAt
		if err := m.store.MarkSuggestionRecovered(ctx, suggestion); err != nil {
			return fmt.Errorf("automation: record recovered suggestion %q: %w", suggestion.ID, err)
		}
		m.recordSuggestionTransition(ctx, suggestion, current.ID)
	}
	return nil
}

func (m *Manager) persistPreparedJobDefinition(ctx context.Context, prepared Job) (Job, error) {
	if !m.resourceDefinitionsEnabled() {
		return m.store.CreateJob(ctx, prepared)
	}
	record, err := m.jobResources.Put(
		ctx,
		m.resourceActorForSource(JobSourceDynamic),
		resources.Draft[Job]{
			ID:              prepared.ID,
			Scope:           ResourceScopeForAutomation(prepared.Scope, prepared.WorkspaceID),
			ExpectedVersion: 0,
			Spec:            prepared,
		},
	)
	if err != nil {
		return Job{}, err
	}
	return cloneJob(record.Spec), nil
}
