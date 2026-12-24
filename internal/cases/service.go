package cases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/telemetry"
)

var (
	ErrNotFound      = errors.New("case_not_found")
	ErrCursorInvalid = errors.New("case_cursor_invalid")
	ErrFilterInvalid = errors.New("case_filter_invalid")
	ErrUnavailable   = errors.New("cases_unavailable")
)

type FilterError struct{ Field string }

func (e *FilterError) Error() string { return "case_filter_invalid: " + e.Field }
func (*FilterError) Unwrap() error   { return ErrFilterInvalid }

type Query struct {
	Search                                string
	States, Sources, Agents, WorkspaceIDs []string
	SessionID, Stage, Cursor              string
	Since, Until                          time.Time
	Limit                                 int
}

type AccessFilter struct {
	ProfileID     string
	AllProfiles   bool
	AllWorkspaces bool
	WorkspaceIDs  []string
}

func (a AccessFilter) Allows(profileID, workspaceID string) bool {
	return (a.AllProfiles || profileID == a.ProfileID) &&
		(a.AllWorkspaces || slices.Contains(a.WorkspaceIDs, workspaceID))
}

type Page struct {
	Cases           []Summary `json:"cases"`
	Stage           string    `json:"stage"`
	Total           int       `json:"total"`
	NoWorkTotal     int       `json:"no_work_total"`
	ChangedSince    int       `json:"changed_since"`
	NextCursor      string    `json:"next_cursor"`
	BackfillPending bool      `json:"backfill_pending,omitempty"`
}

// SummaryBasis names the records that a stored summary was computed from.
type SummaryBasis struct {
	Revision   int64
	ObservedAt string
}

type Ledger interface {
	Find(context.Context, Query, AccessFilter) (Page, error)
	Load(context.Context, string) (Snapshot, error)
	Dirty(context.Context, int) ([]string, error)
	SaveSummary(context.Context, string, *Summary, SummaryBasis) error
	Sweep(context.Context, time.Time, int) (int, error)
}

type Service struct {
	ledger Ledger
	now    func() time.Time
}

type Option func(*Service)

func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

func NewService(ledger Ledger, options ...Option) *Service {
	s := &Service{ledger: ledger, now: time.Now}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *Service) List(ctx context.Context, q Query, access AccessFilter) (Page, error) {
	if s == nil || s.ledger == nil {
		return Page{}, ErrUnavailable
	}
	if q.Stage == "" {
		q.Stage = "worked"
		if q.Search != "" || q.SessionID != "" {
			q.Stage = "all"
		}
	}
	if !slices.Contains([]string{"worked", "no_work", "all"}, q.Stage) {
		return Page{}, &FilterError{Field: "stage"}
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > 100 {
		return Page{}, &FilterError{Field: fieldLimit}
	}
	if !q.Since.IsZero() && !q.Until.IsZero() && !q.Until.After(q.Since) {
		return Page{}, &FilterError{Field: "until"}
	}
	for _, state := range q.States {
		if !slices.Contains(
			[]string{
				stateInProgress,
				stateNeedsOperator,
				statusStalled,
				stateDelivered,
				stateResolved,
				outcomeNoAction,
				statusFailed,
				stateRegressed,
				stateSettled,
				statusUnknown,
			},
			state,
		) {
			return Page{}, &FilterError{Field: "state"}
		}
	}
	return s.ledger.Find(ctx, q, access)
}

func (s *Service) Get(ctx context.Context, id string, access AccessFilter, selected ...string) (Case, error) {
	if s == nil || s.ledger == nil {
		return Case{}, ErrUnavailable
	}
	snapshot, err := s.ledger.Load(ctx, id)
	if err != nil {
		return Case{}, err
	}
	snapshot.ReadAt = s.now()
	started := time.Now()
	value, err := AssembleForAccess(&snapshot, access)
	telemetry.RecordCaseAssembly(ctx, time.Since(started))
	if err != nil {
		return Case{}, err
	}
	attempt := ""
	if len(selected) > 0 {
		attempt = selected[0]
	}
	return pageCase(&value, snapshot.Revision, access, attempt)
}

// AssembleForAccess applies the same disclosure rules to detail and catalog reads.
func AssembleForAccess(source *Snapshot, access AccessFilter) (Case, error) {
	snapshot := *source
	snapshot.Attempts = slices.Clone(snapshot.Attempts)
	originAllowed := access.Allows(snapshot.Origin.ProfileID, snapshot.Origin.WorkspaceID)
	visible := originAllowed
	denied := map[string]bool{}
	for i := range snapshot.Attempts {
		a := &snapshot.Attempts[i]
		a.Denied = !access.Allows(a.ProfileID, a.WorkspaceID)
		visible = visible || !a.Denied
		denied[a.ID] = a.Denied
	}
	if !visible {
		return Case{}, ErrNotFound
	}
	keepHiddenEntries(snapshot.Attempts, snapshot.Links, denied)
	snapshot.Links = slices.DeleteFunc(
		slices.Clone(snapshot.Links),
		func(link Link) bool { return denied[link.From] || denied[link.To] },
	)
	snapshot.Outcomes = slices.DeleteFunc(slices.Clone(snapshot.Outcomes), func(o OutcomeRecord) bool {
		return denied[o.AttemptID] || !originAllowed && o.SignalID != ""
	})
	if !originAllowed {
		// The state of the case still needs the kind of a case statement. Its text belongs to the origin.
		for i := range snapshot.Outcomes {
			if o := &snapshot.Outcomes[i]; o.AttemptID == "" {
				o.Note, o.Label, o.URL = "", "", ""
			}
		}
	}
	snapshot.Gaps = slices.DeleteFunc(slices.Clone(snapshot.Gaps), func(g Gap) bool {
		return slices.ContainsFunc(g.Between, func(id string) bool { return denied[id] })
	})
	snapshot.Events = slices.Clone(snapshot.Events)
	for i := range snapshot.Events {
		e := &snapshot.Events[i]
		if denied[e.AttemptID] || !originAllowed && e.AttemptID == "" {
			e.Summary, e.SignalKey, e.StatedBy = "", "", ""
			e.Outcome = nil
		}
		if !originAllowed {
			e.SignalKey = ""
		}
	}
	for i := range snapshot.Links {
		snapshot.Links[i].Sender = senderForAccess(snapshot.Links[i].Sender, access)
	}
	for i := range snapshot.Attempts {
		snapshot.Attempts[i].Sender = senderForAccess(snapshot.Attempts[i].Sender, access)
	}
	if !originAllowed {
		snapshot.Summary.Title, snapshot.Summary.CaseKey, snapshot.Summary.KeyEvidence = "", "", ""
		snapshot.Summary.Owner = Owner{}
		snapshot.Summary.Origin = CaseOrigin{Kind: snapshot.Origin.Kind, Signals: []Signal{}}
		snapshot.Summary.Batch = nil
		snapshot.Summary.SignalsTotal = 0
		snapshot.Summary.MatchedSignal = nil
		snapshot.Sightings = nil
		for i := range snapshot.Attempts {
			snapshot.Attempts[i].SignalKeys = nil
			snapshot.Attempts[i].SharedWithCaseIDs = nil
		}
	}
	return Assemble(&snapshot), nil
}

// senderForAccess returns a copy of a sender that names nothing the reader cannot open.
func senderForAccess(source *Sender, access AccessFilter) *Sender {
	if source == nil {
		return nil
	}
	sender := *source
	if sender.Session != nil && !access.Allows(sender.ProfileID, sender.Session.WorkspaceID) {
		sender.Session = &SessionRef{Accessible: false}
		sender.Title = ""
	}
	return &sender
}

func (s *Service) Refresh(ctx context.Context, limit int) error {
	ids, err := s.ledger.Dirty(ctx, limit)
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		snapshot, err := s.ledger.Load(ctx, id)
		if err == nil {
			assembled := s.assemble(ctx, &snapshot)
			basis := SummaryBasis{Revision: snapshot.Revision, ObservedAt: snapshot.ObservedAt}
			err = s.ledger.SaveSummary(ctx, id, &assembled.Summary, basis)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("case %s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func (s *Service) Run(ctx context.Context, interval time.Duration, batchSize int) error {
	if interval <= 0 || batchSize < 1 {
		return errors.New("case summary worker requires a positive interval and batch size")
	}
	timer := time.NewTicker(interval)
	defer timer.Stop()
	for {
		if err := s.Refresh(ctx, batchSize); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "case summary refresh failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *Service) Sweep(ctx context.Context, retention time.Duration) (int, error) {
	if retention == 0 {
		return 0, nil
	}
	if retention < 48*time.Hour {
		return 0, ErrFilterInvalid
	}
	count, err := s.ledger.Sweep(ctx, s.now().Add(-retention), 1000)
	if err == nil {
		telemetry.RecordCaseRetention(ctx, count)
	}
	return count, err
}

func (s *Service) assemble(ctx context.Context, snapshot *Snapshot) Case {
	started := time.Now()
	value := Assemble(snapshot)
	telemetry.RecordCaseAssembly(ctx, time.Since(started))
	return value
}

// keepHiddenEntries copies the evidence of each link that the reader loses onto the attempt that it started.
func keepHiddenEntries(attempts []AttemptRecord, links []Link, denied map[string]bool) {
	hidden := map[string]Link{}
	for _, link := range links {
		if link.Kind != kindReturned && (denied[link.From] || denied[link.To]) {
			hidden[link.To] = link
		}
	}
	for i := range attempts {
		if link, ok := hidden[attempts[i].ID]; ok {
			attempts[i].HiddenEvidence, attempts[i].HiddenRule = link.Evidence, link.Rule
		}
	}
}
