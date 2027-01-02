// Package followups owns commitments, expected replies and their deadlines.
package followups

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ownerPerson    = "person"
	kindCommitment = "commitment"
	kindReply      = "reply"
	stateOpen      = "open"
	stateSnoozed   = "snoozed"
	stateDone      = "done"
	stateDismissed = "dismissed"

	NeedsPersonMessage      = "This wait needs an approval. Only the person can close it."
	EvidenceRequiredMessage = "Provide evidence to mark a follow-up as done."
)

var (
	ErrInvalid          = errors.New("invalid follow-up")
	ErrForbidden        = errors.New("this follow-up change requires the operator or evidence")
	ErrNeedsPerson      = errors.Join(ErrForbidden, errors.New("follow_up_needs_person"))
	ErrEvidenceRequired = errors.Join(ErrForbidden, errors.New("follow_up_evidence_required"))
	ErrConflict         = errors.New("the follow-up changed")
	ErrNotFound         = errors.New("follow-up not found")
	ErrQuoteMissing     = errors.New("follow_up_quote_missing")
)

type Item struct {
	RequestID         string     `json:"-"`
	Expects           string     `json:"expects"`
	AnswerMessageID   string     `json:"answer_message_id,omitempty"`
	AnswerText        string     `json:"answer_text,omitempty"`
	AnswerAt          *time.Time `json:"answer_at,omitempty"`
	AnswerVerdict     string     `json:"answer_verdict,omitempty"`
	NameRequiredUntil *time.Time `json:"-"`

	SourceAnchor       string     `json:"-"`
	EvidenceAfter      *time.Time `json:"-"`
	ID                 string     `json:"id"`
	InstanceID         string     `json:"instance_id"`
	Origin             string     `json:"origin"`
	Kind               string     `json:"kind"`
	Owner              string     `json:"owner"`
	Title              string     `json:"title"`
	Quote              string     `json:"quote,omitempty"`
	QuoteDigest        string     `json:"-"`
	DueAt              *time.Time `json:"due_at,omitempty"`
	DueDateOnly        bool       `json:"due_date_only"`
	Timezone           string     `json:"timezone,omitempty"`
	Person             string     `json:"person,omitempty"`
	Subject            string     `json:"subject,omitempty"`
	SourceTool         string     `json:"source_tool,omitempty"`
	SourceAccount      string     `json:"source_account,omitempty"`
	SourceRef          string     `json:"source_ref,omitempty"`
	SourceSessionID    string     `json:"source_session_id,omitempty"`
	SourceTurnID       string     `json:"source_turn_id,omitempty"`
	State              string     `json:"state"`
	SnoozedUntil       *time.Time `json:"snoozed_until,omitempty"`
	DeadlineGeneration int64      `json:"deadline_generation"`
	NudgedGeneration   int64      `json:"nudged_generation"`
	LastCheckAt        *time.Time `json:"last_check_at,omitempty"`
	LastCheckError     string     `json:"last_check_error,omitempty"`
	ClosedReason       string     `json:"closed_reason,omitempty"`
	ClosedAt           *time.Time `json:"closed_at,omitempty"`
}

type Filter struct{ InstanceID, State string }
type CreateInput struct {
	RequestID                                                                                       string
	Expects                                                                                         string
	InstanceID, Title, Kind, Owner, Timezone, Person, Subject, SourceTool, SourceAccount, SourceRef string
	DueAt                                                                                           *time.Time
	DueDateOnly                                                                                     bool
}
type UpdateInput struct {
	Expects                                   string
	InstanceID, ID, State, Evidence, Timezone string
	DueAt, SnoozedUntil                       *time.Time
	DueDateOnly, ClearDue, Agent              bool
}

type Store interface {
	ListFollowUps(context.Context, Filter) ([]Item, error)
	GetFollowUp(context.Context, string) (Item, error)
	InsertFollowUp(context.Context, Item) (Item, bool, error)
	ChangeFollowUp(context.Context, UpdateInput, time.Time) (Item, error)
}

type Service struct {
	store   Store
	Changed func(context.Context, Item)
	Now     func() time.Time
}

func NewService(store Store) *Service { return &Service{store: store, Now: time.Now} }

func (s *Service) List(ctx context.Context, f Filter) ([]Item, error) {
	if f.InstanceID == "" {
		return nil, ErrInvalid
	}
	switch f.State {
	case "", stateOpen, stateSnoozed, stateDone, stateDismissed:
		return s.store.ListFollowUps(ctx, f)
	}
	return nil, ErrInvalid
}

func (s *Service) GetByID(ctx context.Context, id string) (Item, error) {
	if id == "" {
		return Item{}, ErrInvalid
	}
	return s.store.GetFollowUp(ctx, id)
}

func (s *Service) Add(ctx context.Context, in CreateInput) (Item, error) {
	if in.RequestID != "" && strings.TrimSpace(in.RequestID) == "" {
		return Item{}, ErrInvalid
	}
	if in.Kind == "" {
		in.Kind = kindCommitment
	}
	if in.Owner == "" {
		in.Owner = ownerPerson
	}
	return s.insert(
		ctx,
		Item{
			RequestID:     in.RequestID,
			InstanceID:    in.InstanceID,
			Origin:        "manual",
			EvidenceAfter: new(s.Now()),
			Kind:          in.Kind,
			Expects:       in.Expects,
			Owner:         in.Owner,
			Title:         strings.TrimSpace(in.Title),
			DueAt:         in.DueAt,
			DueDateOnly:   in.DueDateOnly,
			Timezone:      namedTimezone(in.Timezone),
			Person:        in.Person,
			Subject:       in.Subject,
			SourceTool:    in.SourceTool,
			SourceAccount: in.SourceAccount,
			SourceRef:     in.SourceRef,
		},
	)
}

func (s *Service) insert(ctx context.Context, item Item) (Item, error) {
	if item.Expects == "" {
		item.Expects = kindReply
	}
	if !validExpectation(item.Expects) || item.InstanceID == "" || strings.TrimSpace(item.Title) == "" ||
		utf8.RuneCountInString(item.Title) > 500 ||
		(item.Kind != kindCommitment && item.Kind != kindReply) ||
		(item.Owner != "agent" && item.Owner != ownerPerson && item.Owner != "third_party") ||
		(item.DueDateOnly && item.DueAt == nil) {
		return Item{}, ErrInvalid
	}
	fields := []string{item.Person, item.Subject, item.SourceTool, item.SourceAccount, item.SourceRef, item.Timezone}
	for _, v := range fields {
		if len(v) > 512 {
			return Item{}, ErrInvalid
		}
	}
	if _, err := time.LoadLocation(item.Timezone); err != nil {
		return Item{}, ErrInvalid
	}
	item.State = stateOpen
	item.DeadlineGeneration = 1
	saved, created, err := s.store.InsertFollowUp(ctx, item)
	if err == nil && created && s.Changed != nil {
		s.Changed(ctx, saved)
	}
	return saved, err
}

func (s *Service) Update(ctx context.Context, in UpdateInput) (Item, error) {
	if in.ID == "" || in.InstanceID == "" {
		return Item{}, ErrInvalid
	}
	saved, err := s.store.ChangeFollowUp(ctx, in, s.Now())
	if err == nil && s.Changed != nil {
		s.Changed(ctx, saved)
	}
	return saved, err
}

func (item Item) validateChange(in UpdateInput) error {
	if item.State != stateOpen && item.State != stateSnoozed {
		return ErrConflict
	}
	if in.Agent && item.Expects == Approval &&
		(in.State == stateDone || in.State == stateDismissed || in.Expects != "" && in.Expects != Approval) {
		return ErrNeedsPerson
	}
	if in.Agent && in.State == stateDone && strings.TrimSpace(in.Evidence) == "" {
		return ErrEvidenceRequired
	}
	if in.Agent && in.State == stateDismissed {
		return ErrForbidden
	}
	if len(in.Evidence) > 2000 || in.DueAt != nil && in.ClearDue || in.State != stateSnoozed && in.SnoozedUntil != nil {
		return ErrInvalid
	}
	return nil
}

func (item Item) Change(in UpdateInput, now time.Time) (Item, error) {
	if err := item.validateChange(in); err != nil {
		return Item{}, err
	}
	if in.Expects != "" && in.Expects != item.Expects {
		if !validExpectation(in.Expects) {
			return Item{}, ErrInvalid
		}
		item.Expects = in.Expects
		item.AnswerMessageID, item.AnswerAt, item.AnswerText, item.AnswerVerdict = "", nil, "", ""
	}
	if in.DueAt != nil || in.ClearDue {
		return item.reschedule(in)
	}
	if in.State == "" && in.Expects == "" {
		return Item{}, ErrInvalid
	}
	item.LastCheckError = ""
	return item.transition(in, now)
}

func (item Item) reschedule(in UpdateInput) (Item, error) {
	if in.State != "" && in.State != stateOpen {
		return Item{}, ErrInvalid
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return Item{}, ErrInvalid
	}
	item.DueAt, item.DueDateOnly = in.DueAt, in.DueAt != nil && in.DueDateOnly
	item.Timezone = namedTimezone(in.Timezone)
	item.State, item.SnoozedUntil = stateOpen, nil
	item.DeadlineGeneration++
	item.LastCheckError = ""
	return item, nil
}

func (item Item) transition(in UpdateInput, now time.Time) (Item, error) {
	switch in.State {
	case "":
		return item, nil
	case stateDone, stateDismissed:
		item.State, item.ClosedAt, item.ClosedReason, item.SnoozedUntil = in.State, &now, strings.TrimSpace(
			in.Evidence,
		), nil
	case stateSnoozed:
		if in.SnoozedUntil == nil || !in.SnoozedUntil.After(now) {
			return Item{}, ErrInvalid
		}
		item.State, item.SnoozedUntil = stateSnoozed, in.SnoozedUntil
		item.DeadlineGeneration++
	case stateOpen:
		if item.State != stateSnoozed {
			return Item{}, ErrConflict
		}
		item.State, item.SnoozedUntil = stateOpen, nil
	default:
		return Item{}, ErrInvalid
	}
	return item, nil
}
