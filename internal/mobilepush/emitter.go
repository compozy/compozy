package mobilepush

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const (
	retryBase = 5 * time.Second
	// seenMargin keeps an event ID past the replay window, so a late reload cannot send it again.
	seenMargin = time.Minute
	// outcomeDelay gives Compozy Cloud time to reach the push service before the stage read for status.
	outcomeDelay = 3 * time.Second
	sendTimeout  = 15 * time.Second
	// watchedDelay is the time that the operator has to answer a request on the screen that shows it.
	// The alert goes out after it, because an open window does not prove that a person sits there.
	watchedDelay = 30 * time.Second
)

// Emitter relays session transitions to the phones of this computer. All of its state is in memory:
// a restart replays the durable sources and the cloud drops repeats by event ID.
type Emitter struct {
	source          Source
	credentials     *CredentialSource
	reminders       ReminderStore
	notices         NoticeStore
	reminderWake    chan struct{}
	timezone        func() string
	reminderCancel  context.CancelFunc
	reminderMembers []store.ReminderMember
	eligibility     Eligibility
	relay           Relay
	watched         func(sessionID string) bool
	observe         Observer
	now             func() time.Time
	logger          *slog.Logger
	wake            chan struct{}
	observers       sync.WaitGroup

	mu        sync.Mutex
	config    config.RemotePushConfig
	pending   []*delivery
	seen      map[string]time.Time
	lastAlert map[string]int64
	last      lastEvent
	lastError *remoteproto.PushError
}

// delivery is one event that waits for its first send or a retry.
type delivery struct {
	event    Event
	attempts int
	next     time.Time
	failure  string
	// held marks an alert of a watched session before its first send.
	held bool
	// canceled marks an alert whose request was resolved while a send was in flight.
	canceled bool
	cancel   context.CancelFunc
}

func (d *delivery) cancelLocked() {
	d.canceled = true
	if d.cancel != nil {
		d.cancel()
	}
}

type lastEvent struct {
	eventID  string
	at       time.Time
	stage    string
	platform string
	checkAt  time.Time
}

func NewEmitter(options Options) *Emitter {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	observe := options.Observe
	if observe == nil {
		observe = func(context.Context, Observation) {}
	}
	watched := options.Watched
	if watched == nil {
		watched = func(string) bool { return false }
	}
	emitter := &Emitter{
		source:       options.Source,
		credentials:  options.Credentials,
		reminders:    options.Reminders,
		notices:      options.Notices,
		reminderWake: make(chan struct{}, 1),
		timezone:     options.Timezone,
		eligibility:  options.Eligibility,
		relay:        options.Relay,
		watched:      watched,
		observe:      observe,
		now:          now,
		logger:       cmp.Or(options.Logger, slog.Default()),
		wake:         make(chan struct{}, 1),
		config:       options.Config,
		seen:         make(map[string]time.Time),
		lastAlert:    make(map[string]int64),
	}
	if source, ok := options.Source.(*StoreSource); ok && emitter.reminders != nil {
		owned := *source
		owned.reminderChanged = emitter.NotifyReminders
		emitter.source = &owned
	}
	return emitter
}

// HasSource reports whether Run has transitions to follow. Status and the test push work without them.
func (e *Emitter) HasSource() bool {
	return e.source != nil || e.credentials != nil || e.reminders != nil
}

// Apply changes the push settings live. Turning push off also discards the events that wait for a retry.
func (e *Emitter) Apply(next config.RemotePushConfig) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.config = next
	if e.reminderCancel != nil {
		e.reminderCancel()
	}
	e.NotifyReminders()
	if !next.Enabled {
		for _, item := range e.pending {
			item.cancelLocked()
		}
		e.pending = nil
		e.lastError = nil
	}
}

// accept queues an event once. The source key is stable, so replays and reloads of a session are harmless.
func (e *Emitter) accept(event Event) {
	now := e.now()
	at := time.UnixMilli(event.Seq)
	if now.Sub(at) > ReplayWindow {
		return
	}
	watched := event.Kind == KindNeedsYou && !event.credential && e.watched(event.SessionID)
	e.mu.Lock()
	defer e.mu.Unlock()
	for key, expires := range e.seen {
		if !now.Before(expires) {
			delete(e.seen, key)
		}
	}
	key := string(event.Kind) + "\x00" + event.sourceID()
	if _, repeated := e.seen[key]; repeated {
		return
	}
	e.seen[key] = now.Add(ReplayWindow + seenMargin)
	if !e.config.Enabled {
		return
	}
	if event.Kind == KindResolved && e.reminderCancel != nil &&
		slices.ContainsFunc(e.reminderMembers, func(member store.ReminderMember) bool {
			return member.RequestID == event.RequestID && member.ProfileID == event.ProfileID
		}) {
		e.reminderCancel()
		e.NotifyReminders()
	}
	if event.Kind == KindResolved && e.cancelRequestLocked(event.RequestID) {
		return
	}
	item := &delivery{event: event, next: now}
	switch {
	case watched:
		item.held, item.next = true, at.Add(watchedDelay)
	case event.alert():
		if !event.credential {
			e.releaseLocked(event.SessionID, now)
		}
		e.stampSilentLocked(&item.event, now)
	}
	e.pending = append(e.pending, item)
	e.signal()
}

// cancelRequestLocked drops an alert that waits: its request no longer needs an answer. It reports whether
// the alert was held, so that no phone has a notification to remove.
func (e *Emitter) cancelRequestLocked(requestID string) bool {
	held := false
	e.pending = slices.DeleteFunc(e.pending, func(item *delivery) bool {
		if item.event.Kind != KindNeedsYou || item.event.RequestID != requestID {
			return false
		}
		item.cancelLocked()
		held = item.held
		return true
	})
	return held
}

// releaseLocked sends the held alerts of a session now. A new alert went past the screen, so nobody
// watches the session any more, and the older alerts must come first.
func (e *Emitter) releaseLocked(sessionID string, now time.Time) {
	for _, item := range e.pending {
		if item.held && item.event.SessionID == sessionID {
			item.held, item.next = false, now
			e.stampSilentLocked(&item.event, now)
		}
	}
}

// stampSilentLocked mutes an alert that follows another alert of its session within 30 seconds (Rule 29).
func (e *Emitter) stampSilentLocked(event *Event, now time.Time) {
	for session, seq := range e.lastAlert {
		if now.Sub(time.UnixMilli(seq)) > ReplayWindow {
			delete(e.lastAlert, session)
		}
	}
	if previous, ok := e.lastAlert[event.SessionID]; ok {
		gap := time.Duration(event.Seq-previous) * time.Millisecond
		event.Silent = gap >= 0 && gap < SilentWindow
	}
	e.lastAlert[event.SessionID] = max(event.Seq, e.lastAlert[event.SessionID])
}

func (e *Emitter) signal() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// deliverLoop sends due events one at a time, so the events of one session keep their order.
func (e *Emitter) deliverLoop(ctx context.Context) {
	for {
		if item := e.nextDue(); item != nil {
			e.attempt(ctx, item)
			if ctx.Err() != nil {
				return
			}
			continue
		}
		e.refreshStage(ctx)
		timer := time.NewTimer(e.idleFor())
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-e.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (e *Emitter) nextDue() *delivery {
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	var due *delivery
	for _, item := range e.pending {
		if item.next.After(now) {
			continue
		}
		if due == nil || item.event.Seq < due.event.Seq {
			due = item
		}
	}
	return due
}

func (e *Emitter) idleFor() time.Duration {
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	wait := time.Minute
	for _, item := range e.pending {
		wait = min(wait, item.next.Sub(now))
	}
	if !e.last.checkAt.IsZero() {
		wait = min(wait, e.last.checkAt.Sub(now))
	}
	return max(wait, 10*time.Millisecond)
}

// attempt resolves the recipients again and sends the event once.
func (e *Emitter) attempt(ctx context.Context, item *delivery) {
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	e.mu.Lock()
	expired := (item.attempts > 0 || item.event.credential) && !e.now().Before(item.event.deadline())
	preview := e.config.Preview
	if item.canceled {
		e.mu.Unlock()
		return
	}
	item.cancel = cancel
	if item.held {
		// The sound depends on the alerts that phones got, so a held alert reads them at its first send.
		item.held = false
		e.stampSilentLocked(&item.event, e.now())
	}
	if !expired {
		item.attempts++
	}
	e.mu.Unlock()
	if expired {
		e.expire(ctx, item)
		return
	}

	event, result, err := e.send(sendCtx, item.event, preview)
	e.completeCredentialDelivery(ctx, event, err)
	if ctx.Err() != nil {
		return
	}
	switch {
	case err == nil:
		e.finish(item)
		if observation, stored := e.recordSent(event, result); stored {
			e.report(ctx, observation)
		}
	case errors.Is(err, errNoRecipients):
		e.finish(item)
	case errors.Is(err, ErrRouteOff), errors.Is(err, ErrAccessUnconfirmed):
		// The route opens, and the access is confirmed, only while the control link is up. The event waits
		// in silence.
		e.postpone(item)
	default:
		e.fail(ctx, item, event, err)
	}
}

// finish removes the event from the queue.
func (e *Emitter) finish(item *delivery) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.removeLocked(item)
}

func (e *Emitter) removeLocked(item *delivery) {
	e.pending = slices.DeleteFunc(e.pending, func(other *delivery) bool { return other == item })
}

// postpone doubles the wait from 5 seconds. The last attempt happens before the event deadline.
func (e *Emitter) postpone(item *delivery) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.postponeLocked(item)
}

func (e *Emitter) postponeLocked(item *delivery) {
	item.next = e.now().Add(retryBase << min(item.attempts-1, 7))
	if deadline := item.event.deadline(); item.next.After(deadline) {
		item.next = deadline
	}
}

// fail records a send failure. A temporary failure waits for the next attempt, any other one drops the event.
func (e *Emitter) fail(ctx context.Context, item *delivery, event Event, failure error) {
	problem := describe(failure)
	problem.At = e.now().UTC()
	keep := retryable(failure)
	e.mu.Lock()
	if item.canceled {
		e.mu.Unlock()
		return
	}
	item.failure = problem.Code
	e.lastError = &problem
	if keep {
		e.postponeLocked(item)
	} else {
		e.removeLocked(item)
	}
	attempts := item.attempts
	e.mu.Unlock()

	state := "retrying"
	if !keep {
		state = "dropped"
	}
	e.logger.WarnContext(ctx, "mobilepush: send failed",
		"event_id", event.EventID, "state", state, "attempt", attempts, "code", problem.Code)
	if !keep {
		e.reportFailure(ctx, event, problem.Code)
	}
}

// expire drops an event 10 minutes after its transition. An event that only waited for the route or the
// access confirmation is not a failed send.
func (e *Emitter) expire(ctx context.Context, item *delivery) {
	e.mu.Lock()
	e.removeLocked(item)
	failure, attempts, canceled := item.failure, item.attempts, item.canceled
	e.mu.Unlock()
	if failure == "" || canceled {
		return
	}
	computer, _ := e.eligibility.Identity()
	event := item.event.stamp(computer)
	e.logger.WarnContext(ctx, "mobilepush: send failed",
		"event_id", event.EventID, "state", "dropped", "attempt", attempts, "code", failure)
	e.reportFailure(ctx, event, failure)
}

func (e *Emitter) reportFailure(ctx context.Context, event Event, reason string) {
	e.report(ctx, Observation{
		EventID: event.EventID, Kind: event.Kind, ProfileID: event.ProfileID, SessionID: event.SessionID,
		State: ObservationFailed, Reason: reason,
	})
}

// recordSent updates the status and returns the hook observation when the cloud stored the event for a phone.
func (e *Emitter) recordSent(event Event, result remoteproto.PushRelayResult) (Observation, bool) {
	stored := 0
	for _, device := range result.Results {
		if device.State != remoteproto.PushStateDropped {
			stored++
		}
	}
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	// A test push omits expires_at, so it cannot confirm recovery from a format refusal.
	if event.Kind != KindTest || e.lastError == nil || e.lastError.Code != codeInvalidRequest {
		e.lastError = nil
	}
	if stored == 0 {
		return Observation{}, false
	}
	if event.Kind != KindResolved {
		e.last = lastEvent{
			eventID: event.EventID, at: now.UTC(), stage: remoteproto.PushStateQueued, checkAt: now.Add(outcomeDelay),
		}
	}
	return Observation{
		EventID: event.EventID, Kind: event.Kind, ProfileID: event.ProfileID, SessionID: event.SessionID,
		DeviceCount: stored, State: ObservationSent,
	}, true
}

// report runs hooks outside the send path. Run waits for them before it returns.
func (e *Emitter) report(ctx context.Context, observation Observation) {
	e.observers.Go(func() { e.observe(ctx, observation) })
}

// refreshStage reads the push service result of the newest event once, for the status line.
func (e *Emitter) refreshStage(ctx context.Context) {
	e.mu.Lock()
	target := e.last
	due := !target.checkAt.IsZero() && !e.now().Before(target.checkAt)
	if due {
		e.last.checkAt = time.Time{}
	}
	e.mu.Unlock()
	if !due {
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	outcome, err := e.relay.Outcome(readCtx, target.eventID)
	if err != nil {
		return
	}
	e.recordOutcome(target.eventID, outcome.Results)
}

// recordOutcome keeps the best stage of an event: one phone that the push service accepted wins.
func (e *Emitter) recordOutcome(eventID string, results []remoteproto.PushDeviceOutcome) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.last.eventID != eventID {
		return
	}
	rank := map[string]int{
		remoteproto.PushStateDropped: 1, remoteproto.PushStateProviderRejected: 2,
		remoteproto.PushStateQueued: 3, remoteproto.PushStateProviderAccepted: 4,
	}
	best := remoteproto.PushDeviceOutcome{}
	for _, result := range results {
		if rank[result.State] > rank[best.State] {
			best = result
		}
	}
	if best.State != "" {
		e.last.stage, e.last.platform = best.State, best.Platform
	}
}
