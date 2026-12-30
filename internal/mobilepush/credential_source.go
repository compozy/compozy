package mobilepush

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type CredentialStore interface {
	// CredentialPushes returns all pending requests, including sent reminders, and recent decisions.
	CredentialPushes(context.Context, time.Time) ([]store.CredentialPush, error)
	CredentialPushPhones(
		ctx context.Context,
		requestID string,
		now time.Time,
		resolved bool,
	) ([]string, error)
	CompleteCredentialWithdrawal(context.Context, string) error
}

type CredentialSource struct {
	store   CredentialStore
	now     func() time.Time
	logger  *slog.Logger
	changed chan struct{}

	// Replay and subscription reads must compare successive committed snapshots in order.
	readMu  sync.Mutex
	pending map[string]Event
}

var _ Source = (*CredentialSource)(nil)

func NewCredentialSource(db CredentialStore, now func() time.Time, logger *slog.Logger) *CredentialSource {
	if now == nil {
		now = time.Now
	}
	return &CredentialSource{
		store:   db,
		now:     now,
		logger:  cmp.Or(logger, slog.Default()),
		changed: make(chan struct{}, 1),
	}
}

// NotifyCredentials runs after a credential commit. The emitter owns the source and its lifetime.
func (e *Emitter) NotifyCredentials() {
	e.NotifyReminders()
	if e.credentials != nil {
		e.credentials.Notify()
	}
}

// NotifySession runs on the catalog follower, outside the session writer. A session end
// can bypass the credential engine, including a delete that cascades to its requests.
func (s *CredentialSource) NotifySession(id string) {
	// A concurrent read can miss this commit. Schedule another read without blocking the catalog.
	if !s.readMu.TryLock() {
		s.Notify()
		return
	}
	defer s.readMu.Unlock()
	for _, event := range s.pending {
		if event.SessionID == id {
			s.Notify()
			return
		}
	}
}

// Notify coalesces commits because each read covers the entire window.
func (s *CredentialSource) Notify() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *CredentialSource) Since(ctx context.Context, from time.Time) ([]Event, error) {
	events, _, err := s.read(ctx, from)
	return events, err
}

func (s *CredentialSource) Subscribe(ctx context.Context) (<-chan Event, error) {
	out := make(chan Event, 64)
	go func() {
		defer close(out)
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.changed:
			case <-timer.C:
			}
			events, next, err := s.read(ctx, s.now().Add(-ReplayWindow))
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				s.logger.WarnContext(ctx, "mobilepush: credential notifications are unavailable")
				timer.Reset(resubscribe)
				continue
			}
			if !send(ctx, out, events) {
				return
			}
			timer.Reset(next.Sub(s.now()))
		}
	}()
	return out, nil
}

func (s *CredentialSource) read(ctx context.Context, from time.Time) ([]Event, time.Time, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	now := s.now()
	rows, err := s.store.CredentialPushes(ctx, from)
	if err != nil {
		return nil, time.Time{}, err
	}
	// A sweep also recovers commits that did not reach Notify.
	next := now.Add(30 * time.Second)
	var events []Event
	pending := make(map[string]Event)
	for _, row := range rows {
		delete(s.pending, row.RequestID)
		event := Event{
			credential: true, Kind: KindResolved, ProfileID: row.ProfileID,
			WorkspaceID: row.WorkspaceID, SessionID: row.SessionID, RequestID: row.RequestID,
		}
		if row.Withdrawal {
			event.Seq, event.Silent, event.withdrawal = now.UnixMilli(), true, true
			events = append(events, event)
			continue
		}
		if !row.DecidedAt.IsZero() {
			if !row.DecidedAt.Before(from) {
				event.Seq, event.Silent = row.DecidedAt.UnixMilli(), true
				events = append(events, event)
			}
			continue
		}
		pending[row.RequestID] = event
	}
	// A slow reader can miss a decision that has left the replay window.
	for _, event := range s.pending {
		event.Seq, event.Silent = now.UnixMilli(), true
		events = append(events, event)
	}
	s.pending = pending
	slices.SortStableFunc(events, func(a, b Event) int { return cmp.Compare(a.Seq, b.Seq) })
	return events, next, nil
}

func (e *Emitter) completeCredentialDelivery(ctx context.Context, event Event, err error) {
	if !event.withdrawal {
		return
	}
	if errors.Is(err, ErrRouteOff) || errors.Is(err, ErrAccessUnconfirmed) {
		return
	}
	if err != nil && !errors.Is(err, errNoRecipients) && retryable(err) {
		return
	}
	// A cancellation after a final result must not leave a withdrawal pending.
	ackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()
	if ackErr := e.credentials.store.CompleteCredentialWithdrawal(ackCtx, event.RequestID); ackErr != nil {
		e.logger.WarnContext(
			ctx,
			"mobilepush: could not record credential withdrawal",
			"request_id",
			event.RequestID,
		)
	}
}
