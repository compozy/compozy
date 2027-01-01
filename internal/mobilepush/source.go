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
	// HeldAction reports if an action of the session waits for a decision. The reminder queue sends its alert.
	HeldAction(ctx context.Context, sessionID string) (bool, error)
}

// Changes streams the IDs of sessions whose attention committed. The channel closes when the stream ends.
type Changes func(ctx context.Context) (<-chan string, error)

const resubscribe = time.Second

// StoreSource reloads a session after each committed attention change. A commit with a nil or
// partial interaction still names its session, so the reload sees every transition.
type StoreSource struct {
	reader          Reader
	reminderChanged func()
	changes         Changes
	now             func() time.Time
	logger          *slog.Logger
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

// Subscribe follows committed changes. A closed change stream reopens and replays the window.
func (s *StoreSource) Subscribe(ctx context.Context) (<-chan Event, error) {
	changes, err := s.changes(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan Event, 64)
	go func() {
		defer close(out)
		follower := &storeFollower{StoreSource: s, out: out, reloads: make(map[string]reload)}
		follower.run(ctx, changes)
	}()
	return out, nil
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
	if s.reminderChanged != nil &&
		slices.ContainsFunc(
			interactions,
			func(item store.PendingInteraction) bool { return item.Payload.Mode == "nonblocking" },
		) {
		s.reminderChanged()
	}
	return s.keepHeldAlert(ctx, id, SessionEvents(&info, interactions, from))
}

// keepHeldAlert drops the finished alert of a session with a held action. The turn ends after it holds the
// action, and a phone shows one alert for each session. The finished alert would replace the decision.
func (s *StoreSource) keepHeldAlert(ctx context.Context, id string, events []Event) ([]Event, error) {
	finished := func(event Event) bool { return event.Kind == KindFinished }
	if !slices.ContainsFunc(events, finished) {
		return events, nil
	}
	held, err := s.reader.HeldAction(ctx, id)
	if err != nil || !held {
		return events, err
	}
	return slices.DeleteFunc(events, finished), nil
}

// SessionEvents projects one session's durable state into the transitions at or after from.
func SessionEvents(info *store.SessionInfo, interactions []store.PendingInteraction, from time.Time) []Event {
	base := Event{
		ProfileID: cmp.Or(info.ProfileID, store.DefaultProfileID), SessionID: info.ID, WorkspaceID: info.WorkspaceID,
		Title: sessionTitle(info.Name, info.AgentName),
	}
	var events []Event
	// Credential requests update attention outside the interaction list. A finished alert for an
	// older turn would replace the pending request in the same phone notification group.
	pending := info.Attention != nil && info.Attention.PendingCredentialCount > 0
	for _, interaction := range interactions {
		if interaction.Payload.Mode == "nonblocking" {
			continue // The reminder queue owns the first notice and the withdrawal.
		}
		switch interaction.Status {
		case store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned:
			// A daemon restart orphans the request, but the operator can still answer it.
			pending = true
			if event, ok := pendingRequestEvent(&base, info, &interaction, from); ok {
				events = append(events, event)
			}
		default:
			if interaction.ResolvedAt == nil || interaction.ResolvedAt.Before(from) {
				continue
			}
			event := base
			event.Kind, event.RequestID, event.Seq = KindResolved, interaction.InteractionID,
				interaction.ResolvedAt.UnixMilli()
			event.Title = ""
			if interaction.ExpiresAt != nil && interaction.ExpiresAt.After(*interaction.ResolvedAt) {
				event.ExpiresAt = interaction.ExpiresAt.UTC()
			}
			events = append(events, event)
		}
	}
	// A return also changes attention_changed_at. Do not send a second alert for an old turn.
	if info.Attention != nil && info.Attention.LaterReturnedAt != nil && info.ArchivedAt == nil {
		returned := info.Attention.LaterReturnedAt
		if !returned.Before(from) {
			reminder := base
			// The app supplies the localized body. The durable row no longer holds the reason.
			reminder.Kind, reminder.Seq = KindReminder, returned.UnixMilli()
			events = append(events, reminder)
		}
		if info.Attention.AttentionChangedAt == nil || !info.Attention.AttentionChangedAt.After(*returned) {
			return events
		}
	}
	if event, ok := finishedEvent(base, info, pending, from); ok {
		events = append(events, event)
	}
	return events
}

// pendingRequestEvent alerts for an open request. It withdraws the alert after the operator marks it as seen.
func pendingRequestEvent(
	base *Event, info *store.SessionInfo, interaction *store.PendingInteraction, from time.Time,
) (Event, bool) {
	event := *base
	event.RequestID = interaction.InteractionID
	if a := info.Attention; a != nil && a.Acknowledged() {
		if a.AttentionChangedAt == nil || a.AttentionChangedAt.Before(from) {
			return Event{}, false
		}
		event.Kind, event.Seq = KindResolved, a.AttentionChangedAt.UnixMilli()
		event.Silent, event.Title = true, ""
		return event, true
	}
	if interaction.CreatedAt.Before(from) || info.ArchivedAt != nil {
		return Event{}, false
	}
	event.Kind = KindNeedsYou
	if interaction.ExpiresAt != nil {
		event.ExpiresAt = interaction.ExpiresAt.UTC()
	}
	event.Seq, event.Body = interaction.CreatedAt.UnixMilli(), truncate(requestText(*interaction), BodyMaxBytes)
	return event, true
}

// finishedEvent reports a settled turn the operator has not seen. Subagent turns report to their parent.
// A phone opens and marks as seen only sessions of the default profile, so turns of other profiles stay silent.
func finishedEvent(base Event, info *store.SessionInfo, pending bool, from time.Time) (Event, bool) {
	attention := info.Attention
	if pending || attention == nil || info.ArchivedAt != nil || attention.AttentionChangedAt == nil ||
		attention.LastSettledRevision <= attention.LastSeenRevision ||
		attention.AttentionChangedAt.Before(from) || (info.Lineage != nil && info.Lineage.ParentSessionID != "") ||
		base.ProfileID != store.DefaultProfileID {
		return Event{}, false
	}
	base.Kind, base.TurnID = KindFinished, FinishedTurnID(info.ID, attention.LastSettledRevision)
	base.Seq = attention.AttentionChangedAt.UnixMilli()
	return base, true
}

func sessionTitle(name, agentName string) string {
	return truncate(cmp.Or(name, agentName, "Session"), store.PendingInteractionTitleMaxBytes)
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
