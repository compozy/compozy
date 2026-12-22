package mobilepush

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// Source replays transitions from durable state: session_pending_interactions
// (created → needs_you, resolved → resolved) and settled turns in the session catalog.
type Source interface {
	Since(ctx context.Context, from time.Time) ([]Event, error)
	Subscribe(ctx context.Context) (<-chan Event, error)
}

// Reader reads the durable session state that the store source projects.
type Reader interface {
	// RecentSessionIDs lists sessions with an interaction or attention change at or after since.
	RecentSessionIDs(ctx context.Context, since time.Time) ([]string, error)
	Session(ctx context.Context, id string) (store.SessionInfo, bool, error)
	// Interactions returns the unanswered interactions of a session and those that ended at or after since.
	Interactions(ctx context.Context, sessionID string, since time.Time) ([]store.PendingInteraction, error)
}

// Changes streams the IDs of sessions whose attention committed. The channel closes when the stream ends.
type Changes func(ctx context.Context) (<-chan string, error)

const resubscribe = time.Second

// StoreSource reloads a session after each committed attention change. A commit with a nil or
// partial interaction still names its session, so the reload sees every transition.
type StoreSource struct {
	reader  Reader
	changes Changes
	now     func() time.Time
	logger  *slog.Logger
}

func NewStoreSource(reader Reader, changes Changes, now func() time.Time, logger *slog.Logger) *StoreSource {
	if now == nil {
		now = time.Now
	}
	return &StoreSource{reader: reader, changes: changes, now: now, logger: cmp.Or(logger, slog.Default())}
}

func (s *StoreSource) Since(ctx context.Context, from time.Time) ([]Event, error) {
	ids, err := s.reader.RecentSessionIDs(ctx, from)
	if err != nil {
		return nil, err
	}
	var events []Event
	for _, id := range ids {
		next, err := s.sessionEvents(ctx, id, from)
		if err != nil {
			return nil, err
		}
		events = append(events, next...)
	}
	slices.SortStableFunc(events, func(a, b Event) int { return cmp.Compare(a.Seq, b.Seq) })
	return events, nil
}

// Subscribe follows committed changes. A closed change stream reopens and replays the window,
// because a slow subscriber can miss commits.
func (s *StoreSource) Subscribe(ctx context.Context) (<-chan Event, error) {
	changes, err := s.changes(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan Event, 64)
	go func() {
		defer close(out)
		for {
			for id := range changes {
				events, err := s.sessionEvents(ctx, id, s.now().Add(-ReplayWindow))
				if err != nil {
					s.logger.WarnContext(ctx, "mobilepush: reload session failed", "session_id", id, "error", err)
					continue
				}
				if !send(ctx, out, events) {
					return
				}
			}
			if !s.reopen(ctx, &changes, out) {
				return
			}
		}
	}()
	return out, nil
}

func (s *StoreSource) reopen(ctx context.Context, changes *<-chan string, out chan<- Event) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(resubscribe):
		}
		next, err := s.changes(ctx)
		if err != nil {
			s.logger.WarnContext(ctx, "mobilepush: resubscribe failed", "error", err)
			continue
		}
		*changes = next
		events, err := s.Since(ctx, s.now().Add(-ReplayWindow))
		if err != nil {
			s.logger.WarnContext(ctx, "mobilepush: replay after resubscribe failed", "error", err)
			return true
		}
		return send(ctx, out, events)
	}
}

func send(ctx context.Context, out chan<- Event, events []Event) bool {
	for _, event := range events {
		select {
		case out <- event:
		case <-ctx.Done():
			return false
		}
	}
	return true
}

func (s *StoreSource) sessionEvents(ctx context.Context, id string, from time.Time) ([]Event, error) {
	info, ok, err := s.reader.Session(ctx, id)
	if err != nil || !ok {
		return nil, err
	}
	interactions, err := s.reader.Interactions(ctx, id, from)
	if err != nil {
		return nil, err
	}
	return SessionEvents(info, interactions, from), nil
}

// SessionEvents projects one session's durable state into the transitions at or after from.
func SessionEvents(info store.SessionInfo, interactions []store.PendingInteraction, from time.Time) []Event {
	base := Event{SessionID: info.ID, WorkspaceID: info.WorkspaceID, Title: sessionTitle(info)}
	var events []Event
	pending := false
	for _, interaction := range interactions {
		if interaction.Payload.Mode == "nonblocking" {
			continue // The turn does not wait for it, so the phone never got an alert to withdraw.
		}
		switch interaction.Status {
		case store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned:
			// A daemon restart orphans the request, but the operator can still answer it.
			pending = true
			if interaction.CreatedAt.Before(from) || info.ArchivedAt != nil {
				continue
			}
			event := base
			event.Kind, event.RequestID = KindNeedsYou, interaction.InteractionID
			event.Seq, event.Body = interaction.CreatedAt.UnixMilli(), truncate(requestText(interaction), BodyMaxBytes)
			events = append(events, event)
		default:
			if interaction.ResolvedAt == nil || interaction.ResolvedAt.Before(from) {
				continue
			}
			event := base
			event.Kind, event.RequestID, event.Seq = KindResolved, interaction.InteractionID,
				interaction.ResolvedAt.UnixMilli()
			event.Title = ""
			events = append(events, event)
		}
	}
	if event, ok := finishedEvent(base, info, pending, from); ok {
		events = append(events, event)
	}
	return events
}

// finishedEvent reports a settled turn the operator has not seen. Subagent turns report to their parent.
// A phone opens and marks as seen only sessions of the default profile, so turns of other profiles stay silent.
func finishedEvent(base Event, info store.SessionInfo, pending bool, from time.Time) (Event, bool) {
	attention := info.Attention
	if pending || attention == nil || info.ArchivedAt != nil || attention.AttentionChangedAt == nil ||
		attention.LastSettledRevision <= attention.LastSeenRevision ||
		attention.AttentionChangedAt.Before(from) || (info.Lineage != nil && info.Lineage.ParentSessionID != "") ||
		cmp.Or(info.ProfileID, store.DefaultProfileID) != store.DefaultProfileID {
		return Event{}, false
	}
	base.Kind, base.TurnID = KindFinished, FinishedTurnID(info.ID, attention.LastSettledRevision)
	base.Seq = attention.AttentionChangedAt.UnixMilli()
	return base, true
}

func sessionTitle(info store.SessionInfo) string {
	return truncate(cmp.Or(info.Name, info.AgentName, "Session"), store.PendingInteractionTitleMaxBytes)
}

// requestText is the decrypted body of a needs_you alert: the request itself, never a transcript excerpt.
// It can be empty.
func requestText(interaction store.PendingInteraction) string {
	payload := interaction.Payload
	if interaction.Kind == store.PendingInteractionKindClarify && len(payload.Questions) > 0 {
		return cmp.Or(payload.Questions[0].Question, interaction.Title)
	}
	return cmp.Or(interaction.Title, payload.Description, payload.Resource)
}

// errSourceClosed reports a live stream that ended without a cancellation.
var errSourceClosed = errors.New("mobilepush: source stream closed")
