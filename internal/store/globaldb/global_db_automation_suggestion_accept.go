package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func checkSuggestionSchedule(ctx context.Context, q *sqlcgen.Queries, s *automation.Suggestion) error {
	prompts, err := q.ListSuggestionSchedulePrompts(ctx, sqlcgen.ListSuggestionSchedulePromptsParams{
		ProfileID: s.ProfileID, WorkspaceID: nullableAutomationString(s.WorkspaceID),
	})
	if err != nil {
		return fmt.Errorf("store: list schedule prompts: %w", err)
	}
	normalize := func(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
	candidate := normalize(s.Payload.Prompt)
	var routine automation.RoutineIndex
	// Suppress paraphrases at discovery. A person may intentionally edit a job
	// to a similar but distinct request, so acceptance keeps its exact comparison.
	if s.Status == automation.SuggestionStatusPending {
		routine.Add(candidate)
	}
	for _, prompt := range prompts {
		if candidate == normalize(prompt) || routine.Matches(prompt) {
			return automation.ErrSuggestionEqualSchedule
		}
	}
	return nil
}

// AcceptSuggestionJob commits the exact job payload with its definition. An
// existing identical job needs only the pending-to-accepted transition.
func (g *AutomationRepo) AcceptSuggestionJob(
	ctx context.Context,
	input *automation.Suggestion,
	existing bool,
	putResource func(context.Context, *store.WriteTx) error,
) (automation.Suggestion, error) {
	if err := g.checkReady(ctx, "accept automation suggestion"); err != nil {
		return automation.Suggestion{}, err
	}
	if input == nil {
		return automation.Suggestion{}, errors.New("store: missing automation suggestion")
	}
	s := *input
	if !existing && putResource == nil {
		job, err := g.normalizeJobForCreate(s.Payload)
		if err != nil {
			return automation.Suggestion{}, err
		}
		s.Payload = job
	}
	now := g.now().UTC()
	s.Status, s.ResolvedAt = automation.SuggestionStatusAccepted, &now
	if err := s.Validate("suggestion"); err != nil {
		return automation.Suggestion{}, err
	}
	payload, err := json.Marshal(s.Payload)
	if err != nil {
		return automation.Suggestion{}, fmt.Errorf("store: encode accepted job: %w", err)
	}
	err = store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		n, err := q.AcceptAutomationSuggestionJob(ctx, sqlcgen.AcceptAutomationSuggestionJobParams{
			ProfileID:   s.ProfileID,
			WorkspaceID: nullableAutomationString(s.WorkspaceID),
			ID:          s.ID,
			CreatedAt: store.FormatTimestamp(
				s.CreatedAt,
			),
			ResolvedAt: nullableAutomationTime(&now),
			Payload:    string(payload),
		})
		if err != nil {
			return fmt.Errorf("store: accept suggestion: %w", err)
		}
		if n != 1 {
			return automation.ErrSuggestionResolved
		}
		if existing {
			return nil
		}
		if s.Source == automation.SuggestionSourceUsage {
			if err := checkSuggestionSchedule(ctx, q, &s); err != nil {
				return err
			}
		}
		if putResource != nil {
			return putResource(ctx, tx)
		}
		if err := g.insertJob(ctx, tx, s.Payload); err != nil {
			return err
		}
		return upsertAutomationJobCatalog(ctx, tx, s.Payload)
	})
	if err != nil {
		return automation.Suggestion{}, err
	}
	return s, nil
}

func (g *AutomationRepo) MarkSuggestionRecovered(ctx context.Context, s *automation.Suggestion) error {
	payload, err := json.Marshal(s.Payload)
	if err != nil {
		return err
	}
	return store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		return sqlcgen.New(tx).MarkSuggestionRecovered(ctx, sqlcgen.MarkSuggestionRecoveredParams{
			ProfileID: s.ProfileID, WorkspaceID: nullableAutomationString(s.WorkspaceID),
			ID: s.ID, CreatedAt: store.FormatTimestamp(s.CreatedAt), Payload: string(payload),
		})
	})
}

// Replace only as many hidden starters as this confirmed routine needs. The
// transaction also checks current workspace activity and commits the new row.
func replaceHiddenStarters(ctx context.Context, q *sqlcgen.Queries, s *automation.Suggestion, needed int64) error {
	rows, err := q.ListAutomationSuggestions(ctx, sqlcgen.ListAutomationSuggestionsParams{
		ProfileID:   s.ProfileID,
		WorkspaceID: nullableAutomationString(s.WorkspaceID),
		Status:      string(automation.SuggestionStatusPending),
	})
	if err != nil {
		return fmt.Errorf("store: list pending starters: %w", err)
	}
	for i := range rows {
		candidate, err := automationSuggestionFromGenerated(rows[i])
		if err != nil {
			return err
		}
		if !candidate.PendingStarter() {
			continue
		}
		n, err := q.DeleteHiddenAutomationStarter(ctx, sqlcgen.DeleteHiddenAutomationStarterParams{
			ProfileID:   s.ProfileID,
			WorkspaceID: nullableAutomationString(s.WorkspaceID),
			ID:          candidate.ID,
			DedupKey:    candidate.DedupKey,
		})
		if err != nil {
			return fmt.Errorf("store: replace pending starter: %w", err)
		}
		needed -= n
		if needed == 0 {
			return nil
		}
	}
	return automation.ErrSuggestionPendingCap
}
