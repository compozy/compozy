package daemon

import (
	"fmt"

	"github.com/compozy/compozy/internal/cases"
)

// The compact case views are projections: every field has the path and value of the full payload. They leave
// out the asked, returned, summary and detail texts, which result_view full returns.

var caseListViews = resultViews[cases.Page]{
	Compact: func(p cases.Page) any {
		return compactCasePage{
			Cases: projectSlice(p.Cases, projectCompactCaseRow), Stage: p.Stage, Total: p.Total,
			NoWorkTotal: p.NoWorkTotal, ChangedSince: p.ChangedSince, NextCursor: p.NextCursor,
			BackfillPending: p.BackfillPending,
		}
	},
	Preview: func(p cases.Page) string { return fmt.Sprintf("%d of %d cases", len(p.Cases), p.Total) },
}

var caseDetailViews = resultViews[cases.Case]{
	Compact: func(c cases.Case) any { return projectCompactCase(&c) },
	Preview: func(c cases.Case) string {
		return fmt.Sprintf("Case %s: %s. Pass step_id to read the attempts of a step, "+
			"or result_view \"full\" for the complete payload.", c.ID, c.State)
	},
}

var caseAttemptsViews = resultViews[cases.AttemptsPage]{
	Compact: func(p cases.AttemptsPage) any {
		return compactCaseAttemptsPage{
			Attempts: projectSlice(p.Attempts, projectCompactCaseAttempt), Total: p.Total, NextCursor: p.NextCursor,
		}
	},
	Preview: func(p cases.AttemptsPage) string { return fmt.Sprintf("%d of %d attempts", len(p.Attempts), p.Total) },
}

var caseEventsViews = resultViews[cases.EventsPage]{
	Compact: func(p cases.EventsPage) any {
		return compactCaseEventsPage{
			Events: projectSlice(p.Events, projectCompactCaseEvent), Total: p.Total,
			TotalUnfiltered: p.TotalUnfiltered, CompleteFrom: p.CompleteFrom, NextCursor: p.NextCursor,
		}
	},
	Preview: func(p cases.EventsPage) string { return fmt.Sprintf("%d of %d events", len(p.Events), p.Total) },
}

// projectSlice keeps a nil slice nil, so that both views encode the same JSON value.
func projectSlice[A, B any](values []A, project func(*A) B) []B {
	if values == nil {
		return nil
	}
	result := make([]B, len(values))
	for i := range values {
		result[i] = project(&values[i])
	}
	return result
}

type compactCasePage struct {
	Cases           []compactCaseRow `json:"cases"`
	Stage           string           `json:"stage"`
	Total           int              `json:"total"`
	NoWorkTotal     int              `json:"no_work_total"`
	ChangedSince    int              `json:"changed_since"`
	NextCursor      string           `json:"next_cursor"`
	BackfillPending bool             `json:"backfill_pending,omitempty"`
}

type compactCaseRow struct {
	ID            string               `json:"id"`
	CaseKey       string               `json:"case_key"`
	Title         string               `json:"title"`
	State         string               `json:"state"`
	NeedsOperator bool                 `json:"needs_operator"`
	LastAgent     *cases.AgentRef      `json:"last_agent,omitempty"`
	UpdatedAt     string               `json:"updated_at"`
	Counts        cases.Counts         `json:"counts"`
	MatchedSignal *cases.MatchedSignal `json:"matched_signal,omitempty"`
}

func projectCompactCaseRow(s *cases.Summary) compactCaseRow {
	return compactCaseRow{
		ID: s.ID, CaseKey: s.CaseKey, Title: s.Title, State: s.State, NeedsOperator: s.NeedsOperator,
		LastAgent: s.LastAgent, UpdatedAt: s.UpdatedAt, Counts: s.Counts, MatchedSignal: s.MatchedSignal,
	}
}

type compactCase struct {
	ID            string              `json:"id"`
	CaseKey       string              `json:"case_key"`
	KeyEvidence   string              `json:"key_evidence"`
	Title         string              `json:"title"`
	State         string              `json:"state"`
	NeedsOperator bool                `json:"needs_operator"`
	PathKind      string              `json:"path_kind"`
	MainPath      []string            `json:"main_path"`
	CurrentStepID string              `json:"current_step_id,omitempty"`
	UpdatedAt     string              `json:"updated_at"`
	Outcome       *compactCaseOutcome `json:"outcome,omitempty"`
	Origin        compactCaseOrigin   `json:"origin"`
	SignalsTotal  int                 `json:"signals_total,omitempty"`
	Counts        cases.Counts        `json:"counts"`
	Steps         []compactCaseStep   `json:"steps"`
	Gaps          []compactCaseGap    `json:"gaps"`
	Idle          []cases.IdleStretch `json:"idle,omitempty"`
}

func projectCompactCase(c *cases.Case) compactCase {
	return compactCase{
		ID: c.ID, CaseKey: c.CaseKey, KeyEvidence: c.KeyEvidence, Title: c.Title, State: c.State,
		NeedsOperator: c.NeedsOperator, PathKind: c.PathKind, MainPath: c.MainPath,
		CurrentStepID: c.CurrentStepID, UpdatedAt: c.UpdatedAt, Outcome: projectCompactCaseOutcome(c.Outcome),
		Origin: compactCaseOrigin{
			Kind: c.Origin.Kind, SourceID: c.Origin.SourceID, Accessible: c.Origin.Accessible,
			Signals: projectSlice(c.Origin.Signals, projectCompactCaseSignal),
		},
		SignalsTotal: c.SignalsTotal, Counts: c.Counts,
		Steps: projectSlice(c.Steps, projectCompactCaseStep),
		Gaps: projectSlice(c.Gaps, func(g *cases.Gap) compactCaseGap {
			return compactCaseGap{ID: g.ID, Kind: g.Kind, Between: g.Between, At: g.At}
		}),
		Idle: c.Idle,
	}
}

type compactCaseOutcome struct {
	Kind     string          `json:"kind"`
	Artifact *cases.Artifact `json:"artifact,omitempty"`
	URL      string          `json:"url,omitempty"`
	StatedBy string          `json:"stated_by"`
	Evidence string          `json:"evidence"`
}

func projectCompactCaseOutcome(o *cases.Outcome) *compactCaseOutcome {
	if o == nil {
		return nil
	}
	return &compactCaseOutcome{
		Kind: o.Kind, Artifact: o.Artifact, URL: o.URL, StatedBy: o.StatedBy, Evidence: o.Evidence,
	}
}

type compactCaseOrigin struct {
	Kind       string              `json:"kind"`
	SourceID   string              `json:"source_id"`
	Accessible bool                `json:"accessible"`
	Signals    []compactCaseSignal `json:"signals"`
}

type compactCaseSignal struct {
	Untrusted bool   `json:"untrusted"`
	Key       string `json:"key"`
	Title     string `json:"title"`
	URL       string `json:"url,omitempty"`
	State     string `json:"state,omitempty"`
}

func projectCompactCaseSignal(s *cases.Signal) compactCaseSignal {
	return compactCaseSignal{Untrusted: s.Untrusted, Key: s.Key, Title: s.Title, URL: s.URL, State: s.State}
}

type compactCaseStep struct {
	ID              string               `json:"id"`
	Kind            string               `json:"kind"`
	Label           string               `json:"label"`
	Accessible      *bool                `json:"accessible,omitempty"`
	OnMainPath      bool                 `json:"on_main_path"`
	ChosenAttemptID string               `json:"chosen_attempt_id,omitempty"`
	Attempts        []compactCaseAttempt `json:"attempts"`
	AttemptsTotal   int                  `json:"attempts_total"`
	NextCursor      string               `json:"next_cursor,omitempty"`
	StatusTotals    map[string]int       `json:"status_totals"`
	WaitingOperator int                  `json:"waiting_operator"`
}

func projectCompactCaseStep(s *cases.Step) compactCaseStep {
	return compactCaseStep{
		ID: s.ID, Kind: s.Kind, Label: s.Label, Accessible: s.Accessible, OnMainPath: s.OnMainPath,
		ChosenAttemptID: s.ChosenAttemptID, Attempts: projectSlice(s.Attempts, projectCompactCaseAttempt),
		AttemptsTotal: s.AttemptsTotal, NextCursor: s.NextCursor, StatusTotals: s.StatusTotals,
		WaitingOperator: s.WaitingOperator,
	}
}

type compactCaseAttempt struct {
	ID             string                   `json:"id"`
	Session        *cases.SessionRef        `json:"session"`
	Status         string                   `json:"status"`
	WaitingOn      string                   `json:"waiting_on,omitempty"`
	StartedAt      string                   `json:"started_at,omitempty"`
	EndedAt        string                   `json:"ended_at,omitempty"`
	SignalKeys     []string                 `json:"signal_keys,omitempty"`
	SignalEvidence string                   `json:"signal_evidence,omitempty"`
	Relation       *cases.Relation          `json:"relation,omitempty"`
	Error          *compactCaseAttemptError `json:"error,omitempty"`
}

type compactCaseAttemptError struct {
	Code string `json:"code,omitempty"`
}

func projectCompactCaseAttempt(a *cases.Attempt) compactCaseAttempt {
	result := compactCaseAttempt{
		ID: a.ID, Session: a.Session, Status: a.Status, WaitingOn: a.WaitingOn, StartedAt: a.StartedAt,
		EndedAt: a.EndedAt, SignalKeys: a.SignalKeys, SignalEvidence: a.SignalEvidence, Relation: a.Relation,
	}
	if a.Error != nil {
		result.Error = &compactCaseAttemptError{Code: a.Error.Code}
	}
	return result
}

type compactCaseAttemptsPage struct {
	Attempts   []compactCaseAttempt `json:"attempts"`
	Total      int                  `json:"total"`
	NextCursor string               `json:"next_cursor"`
}

type compactCaseGap struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Between []string `json:"between,omitempty"`
	At      string   `json:"at,omitempty"`
}

type compactCaseEventsPage struct {
	Events          []compactCaseEvent `json:"events"`
	Total           int                `json:"total"`
	TotalUnfiltered int                `json:"total_unfiltered"`
	CompleteFrom    string             `json:"complete_from,omitempty"`
	NextCursor      string             `json:"next_cursor"`
}

type compactCaseEvent struct {
	ID        string              `json:"id"`
	At        string              `json:"at,omitempty"`
	Kind      string              `json:"kind"`
	StepID    string              `json:"step_id,omitempty"`
	AttemptID string              `json:"attempt_id,omitempty"`
	SignalKey string              `json:"signal_key,omitempty"`
	StatedBy  string              `json:"stated_by,omitempty"`
	Outcome   *compactCaseOutcome `json:"outcome,omitempty"`
	Evidence  string              `json:"evidence"`
}

func projectCompactCaseEvent(e *cases.Event) compactCaseEvent {
	return compactCaseEvent{
		ID: e.ID, At: e.At, Kind: e.Kind, StepID: e.StepID, AttemptID: e.AttemptID, SignalKey: e.SignalKey,
		StatedBy: e.StatedBy, Outcome: projectCompactCaseOutcome(e.Outcome), Evidence: e.Evidence,
	}
}
