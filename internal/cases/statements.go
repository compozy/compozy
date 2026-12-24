package cases

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// Kinds that a caller can state about a case or about its own attempt.
const (
	StatementResolved        = "resolved"
	StatementNoAction        = "no_action"
	StatementSpecRecommended = "spec_recommended"
	StatementRejected        = "rejected"
	StatementWithdraw        = "withdraw"

	// StatementNoteLimit is the longest note that a statement keeps, in characters.
	StatementNoteLimit = 500

	// ConcludeLine is what a task of a case is told before its text.
	ConcludeLine = "[This task belongs to a case. If you refuse it, conclude that no action is needed, " +
		"or move it to Spec Cycle, state that with compozy__case_conclude.]"
)

var (
	ErrOutcomeOperatorOnly   = errors.New("case_outcome_operator_only")
	ErrOutcomeNotParticipant = errors.New("case_outcome_not_participant")
	ErrOutcomeOriginDenied   = errors.New("case_outcome_origin_denied")
	ErrOutcomeInvalid        = errors.New("case_outcome_invalid")
	ErrOutcomeTargetRequired = errors.New("case_outcome_target_required")
	ErrOutcomeKeyConflict    = errors.New("case_outcome_key_conflict")
)

// OutcomeInvalidError names the input that a statement got wrong.
type OutcomeInvalidError struct{ Field string }

func (e *OutcomeInvalidError) Error() string { return ErrOutcomeInvalid.Error() + ": " + e.Field }
func (*OutcomeInvalidError) Unwrap() error   { return ErrOutcomeInvalid }

// OutcomeTargetError carries the signals that a result can cover.
type OutcomeTargetError struct{ SignalKeys []string }

func (e *OutcomeTargetError) Error() string {
	return ErrOutcomeTargetRequired.Error() + ": " + strings.Join(e.SignalKeys, ", ")
}
func (*OutcomeTargetError) Unwrap() error { return ErrOutcomeTargetRequired }

// OutcomeRequest is the body of an operator statement.
type OutcomeRequest struct {
	Kind           string `json:"kind"`
	Note           string `json:"note,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// OperatorStatement is a result that the operator states about a whole case.
type OperatorStatement struct {
	CaseID, Kind, Note, RequestKey string
}

// AgentStatement is what an agent states about its own attempt. The turn names the attempt.
type AgentStatement struct {
	SessionID, TurnID, Kind, Note, RequestKey string
	SignalKeys                                []string
}

// StatedResult is the answer to an operator statement.
type StatedResult struct {
	Created bool      `json:"created"`
	Outcome *Outcome  `json:"outcome"`
	Case    CaseState `json:"case"`
}

// WithdrawnResult is the answer to an operator withdrawal. When nothing was withdrawn because a newer
// statement stands, Outcome is that statement.
type WithdrawnResult struct {
	Withdrawn bool      `json:"withdrawn"`
	Outcome   *Outcome  `json:"outcome,omitempty"`
	Case      CaseState `json:"case"`
}

// CaseState is the state of a case right after a statement.
type CaseState struct {
	ID              string `json:"id"`
	State           string `json:"state"`
	WorkingSessions int    `json:"working_sessions,omitempty"`
}

// StatedCase names a case that an agent statement reached.
type StatedCase struct {
	CaseID string `json:"case_id"`
}

// AgentStatementResult is the answer of the agent tool.
type AgentStatementResult struct {
	Stated  string       `json:"stated"`
	Created bool         `json:"created"`
	Cases   []StatedCase `json:"cases"`
}

// StatementStore writes stated results. A statement is the request itself, so every failure is returned.
type StatementStore interface {
	StateOperatorOutcome(context.Context, OperatorStatement) (Outcome, bool, error)
	// WithdrawOperatorOutcome withdraws only the statement made at statedAt, or the standing one when it is empty.
	WithdrawOperatorOutcome(ctx context.Context, caseID, statedAt string) (WithdrawnResult, error)
	StateAgentOutcome(context.Context, AgentStatement) (AgentStatementResult, error)
}

// Conclude records the result that the operator states for a case.
func (s *Service) Conclude(ctx context.Context, in OperatorStatement, access AccessFilter) (StatedResult, error) {
	if in.Kind != StatementResolved && in.Kind != StatementNoAction {
		return StatedResult{}, &OutcomeInvalidError{Field: fieldKind}
	}
	note, err := boundNote(in.Note)
	if err != nil {
		return StatedResult{}, err
	}
	in.Note = note
	store, err := s.operatorStore(ctx, in.CaseID, access)
	if err != nil {
		return StatedResult{}, err
	}
	outcome, created, err := store.StateOperatorOutcome(ctx, in)
	if err != nil {
		return StatedResult{}, err
	}
	state, err := s.stateAfter(ctx, in.CaseID, access)
	return StatedResult{Created: created, Outcome: &outcome, Case: state}, err
}

// Withdraw takes back the statement of the operator. A case without one answers with Withdrawn false, and
// so does a case whose statement is not the one made at statedAt.
func (s *Service) Withdraw(
	ctx context.Context,
	caseID, statedAt string,
	access AccessFilter,
) (WithdrawnResult, error) {
	store, err := s.operatorStore(ctx, caseID, access)
	if err != nil {
		return WithdrawnResult{}, err
	}
	result, err := store.WithdrawOperatorOutcome(ctx, caseID, statedAt)
	if err != nil {
		return WithdrawnResult{}, err
	}
	result.Case, err = s.stateAfter(ctx, caseID, access)
	return result, err
}

// ConcludeAttempt records what an agent states about the attempt of its active turn.
func (s *Service) ConcludeAttempt(ctx context.Context, in AgentStatement) (AgentStatementResult, error) {
	switch in.Kind {
	case StatementResolved:
		return AgentStatementResult{}, ErrOutcomeOperatorOnly
	case StatementNoAction, StatementSpecRecommended, StatementRejected, StatementWithdraw:
	default:
		return AgentStatementResult{}, &OutcomeInvalidError{Field: "kind"}
	}
	note, err := boundNote(in.Note)
	if err != nil {
		return AgentStatementResult{}, err
	}
	in.Note = note
	in.SignalKeys = uniqueKeys(slices.Clone(in.SignalKeys))
	if s == nil || s.ledger == nil {
		return AgentStatementResult{}, ErrUnavailable
	}
	store, ok := s.ledger.(StatementStore)
	if !ok {
		return AgentStatementResult{}, ErrUnavailable
	}
	return store.StateAgentOutcome(ctx, in)
}

func boundNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > StatementNoteLimit {
		return "", &OutcomeInvalidError{Field: "note"}
	}
	return note, nil
}

// operatorStore admits a reader of the origin of the case. A hidden case stays not found.
func (s *Service) operatorStore(ctx context.Context, caseID string, access AccessFilter) (StatementStore, error) {
	if s == nil || s.ledger == nil {
		return nil, ErrUnavailable
	}
	store, ok := s.ledger.(StatementStore)
	if !ok {
		return nil, ErrUnavailable
	}
	snapshot, err := s.ledger.Load(ctx, caseID)
	if err != nil {
		return nil, err
	}
	if _, err := AssembleForAccess(&snapshot, access); err != nil {
		return nil, err
	}
	if !access.Allows(snapshot.Origin.ProfileID, snapshot.Origin.WorkspaceID) {
		return nil, ErrOutcomeOriginDenied
	}
	return store, nil
}

func (s *Service) stateAfter(ctx context.Context, caseID string, access AccessFilter) (CaseState, error) {
	value, _, err := s.loadAccessible(ctx, caseID, access)
	if err != nil {
		return CaseState{}, err
	}
	sessions := map[string]bool{}
	for _, step := range value.Steps {
		for _, a := range step.Attempts {
			working := a.Status == statusQueued || a.Status == statusRunning || a.Status == statusWaiting
			if working && a.Session != nil && a.Session.SessionID != "" {
				sessions[a.Session.SessionID] = true
			}
		}
	}
	return CaseState{ID: caseID, State: value.State, WorkingSessions: len(sessions)}, nil
}
