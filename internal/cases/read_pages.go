package cases

import (
	"cmp"
	"context"
	"slices"

	"github.com/compozy/compozy/internal/listcursor"
)

type AttemptsQuery struct {
	StepID, AttemptID, Cursor string
	Limit                     int
}
type AttemptsPage struct {
	Attempts   []Attempt `json:"attempts"`
	Total      int       `json:"total"`
	NextCursor string    `json:"next_cursor"`
}
type EventsQuery struct {
	Kinds        []string
	Cursor, From string
	Limit        int
}
type EventsPage struct {
	Events          []Event `json:"events"`
	Total           int     `json:"total"`
	TotalUnfiltered int     `json:"total_unfiltered"`
	CompleteFrom    string  `json:"complete_from,omitempty"`
	NextCursor      string  `json:"next_cursor"`
}

func (s *Service) loadAccessible(ctx context.Context, id string, access AccessFilter) (Case, int64, error) {
	if s == nil || s.ledger == nil {
		return Case{}, 0, ErrUnavailable
	}
	snapshot, err := s.ledger.Load(ctx, id)
	if err != nil {
		return Case{}, 0, err
	}
	value, err := AssembleForAccess(&snapshot, access)
	return value, snapshot.Revision, err
}

func (s *Service) Attempts(ctx context.Context, id string, q AttemptsQuery, access AccessFilter) (AttemptsPage, error) {
	if q.StepID == "" {
		return AttemptsPage{}, &FilterError{Field: "step_id"}
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 100 {
		return AttemptsPage{}, &FilterError{Field: fieldLimit}
	}
	value, revision, err := s.loadAccessible(ctx, id, access)
	if err != nil {
		return AttemptsPage{}, err
	}
	fingerprint, err := listcursor.Fingerprint(access)
	if err != nil {
		return AttemptsPage{}, err
	}
	var position AttemptCursor
	if q.Cursor != "" {
		position, err = listcursor.Decode[AttemptCursor](q.Cursor, 1, tableCaseAttempts, fingerprint, 0)
		if err != nil || position.CaseID != id || position.StepID != q.StepID || position.Revision != revision {
			return AttemptsPage{}, ErrCursorInvalid
		}
		q.AttemptID = position.SelectedAttemptID
	}
	for i := range value.Steps {
		if value.Steps[i].ID != q.StepID {
			continue
		}
		next := AttemptCursor{CaseID: id, StepID: q.StepID, Revision: revision}
		return stepAttemptsPage(&value.Steps[i], resultAttempts(&value), q, position, next, fingerprint)
	}
	return AttemptsPage{}, ErrNotFound
}

// stepAttemptsPage cuts one page of a step. The first page also carries the chosen, selected and waiting attempts
// and the ones that gave a result.
func stepAttemptsPage(
	step *Step,
	results map[string]bool,
	q AttemptsQuery,
	position, next AttemptCursor,
	fingerprint string,
) (AttemptsPage, error) {
	denied := step.Accessible != nil && !*step.Accessible
	if denied || !slices.ContainsFunc(step.Attempts, func(a Attempt) bool { return a.ID == q.AttemptID }) {
		q.AttemptID = ""
	}
	page := AttemptsPage{Attempts: []Attempt{}, Total: step.AttemptsTotal}
	extra := func(a Attempt) bool {
		return a.ID == step.ChosenAttemptID || a.ID == q.AttemptID || a.WaitingOn == actorOperator || results[a.ID]
	}
	candidates := slices.DeleteFunc(slices.Clone(step.Attempts), func(a Attempt) bool {
		if q.Cursor == "" {
			return false
		}
		order := cmp.Or(cmp.Compare(a.StartedAt, position.StartedAt), cmp.Compare(a.ID, position.AttemptID))
		return extra(a) || order <= 0
	})
	n := min(q.Limit, len(candidates))
	page.Attempts = append(page.Attempts, candidates[:n]...)
	if n < len(candidates) {
		last := candidates[n-1]
		next.StartedAt, next.AttemptID, next.SelectedAttemptID = last.StartedAt, last.ID, q.AttemptID
		cursor, err := listcursor.Encode(1, tableCaseAttempts, fingerprint, next)
		if err != nil {
			return AttemptsPage{}, err
		}
		page.NextCursor = cursor
	}
	if q.Cursor == "" {
		for _, a := range candidates[n:] {
			if extra(a) {
				page.Attempts = append(page.Attempts, a)
			}
		}
	}
	return page, nil
}

type eventCursor struct {
	CaseID   string
	Revision int64
	Offset   int
}

func validateEventsQuery(q *EventsQuery) error {
	if q.From != "" && q.From != "start" && q.From != "end" {
		return &FilterError{Field: "from"}
	}
	q.Kinds = uniqueKeys(q.Kinds)
	known := []string{
		kindSignalCollected, "proposed", kindPicked, kindDelegated, kindReturned, statusFailed, kindRetried,
		statusStalled, kindResumed, "waiting_operator", statusInterrupted, statusCanceled, kindPrompted, "rejected",
		"withdrawn", kindOutcome,
	}
	for _, kind := range q.Kinds {
		if !slices.Contains(known, kind) {
			return &FilterError{Field: fieldKind}
		}
	}
	return nil
}

func (s *Service) Events(ctx context.Context, id string, q EventsQuery, access AccessFilter) (EventsPage, error) {
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > 100 {
		return EventsPage{}, &FilterError{Field: fieldLimit}
	}
	if err := validateEventsQuery(&q); err != nil {
		return EventsPage{}, err
	}
	value, revision, err := s.loadAccessible(ctx, id, access)
	if err != nil {
		return EventsPage{}, err
	}
	fingerprint, err := listcursor.Fingerprint(struct {
		Access AccessFilter
		Kinds  []string
	}{access, q.Kinds})
	if err != nil {
		return EventsPage{}, err
	}
	page := EventsPage{Events: []Event{}, TotalUnfiltered: len(value.Events), CompleteFrom: value.OpenedAt}
	for _, gap := range value.Gaps {
		if gap.Kind != "access_denied" {
			page.CompleteFrom = ""
			break
		}
	}
	events := slices.DeleteFunc(
		slices.Clone(value.Events),
		func(e Event) bool { return len(q.Kinds) > 0 && !slices.Contains(q.Kinds, e.Kind) },
	)
	page.Total = len(events)
	start := 0
	if q.From == "end" {
		start = max(0, len(events)-q.Limit)
	}
	if q.Cursor != "" {
		pos, decodeErr := listcursor.Decode[eventCursor](q.Cursor, 1, "case_events", fingerprint, 0)
		if decodeErr != nil || pos.CaseID != id || pos.Revision != revision || pos.Offset < 0 ||
			pos.Offset > len(events) {
			return EventsPage{}, ErrCursorInvalid
		}
		start = pos.Offset
	}
	end := min(len(events), start+q.Limit)
	page.Events = append(page.Events, events[start:end]...)
	if end < len(events) {
		page.NextCursor, err = listcursor.Encode(1, "case_events", fingerprint, eventCursor{id, revision, end})
	}
	return page, err
}
