package automation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

const (
	pendingEventKey = "pending_event"
	eventQueueLimit = 50
)

var errPendingEventChanged = errors.New("automation: trigger changed before event reservation")

// pendingEvent stores only a normalized observer or hook envelope. Webhook and
// extension senders own redelivery. Their requests never enter this queue.
type pendingEvent struct {
	Envelope ActivationEnvelope `json:"envelope"`
	Depth    int                `json:"depth"`
}

func (req DispatchRequest) isInternalEvent() bool {
	return req.Kind == DispatchKindTrigger && req.Trigger != nil && req.Envelope != nil &&
		(req.Envelope.Source == ActivationSourceHook ||
			(req.Envelope.Source == ActivationSourceObserver &&
				(req.Envelope.Kind == sessionEventCreated || req.Envelope.Kind == sessionEventStopped)))
}

type triggerQueue struct {
	tail  chan struct{}
	count int
}

// eventAdmission belongs to one manager runtime. It orders reservations, not
// turns. Independent triggers and already admitted turns can run concurrently.
type eventAdmission struct {
	ctx        context.Context
	workers    *sync.WaitGroup
	engine     *TriggerEngine
	dispatcher *Dispatcher

	mu      sync.Mutex
	ingress chan struct{}
	last    time.Time
	queues  map[string]*triggerQueue
}

// order assigns a position before the manager detaches a source callback.
// Resolving a hook session must not let a later event overtake it.
func (q *eventAdmission) order() (<-chan struct{}, func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	previous := q.ingress
	next := make(chan struct{})
	q.ingress = next
	return previous, func() { close(next) }
}

func (q *eventAdmission) enqueue(ctx context.Context, req DispatchRequest) (*Run, error) {
	if err := req.Validate("dispatch"); err != nil {
		return nil, err
	}
	d := q.dispatcher
	// Only the ordered ingress appends. Workers can remove a head at any time.
	q.mu.Lock()
	queue := q.queues[req.Trigger.ID]
	full := queue != nil && queue.count >= eventQueueLimit
	when := d.now()
	if !when.After(q.last) {
		when = q.last.Add(time.Nanosecond)
	}
	q.last = when
	q.mu.Unlock()
	if full {
		return d.recordEventSkip(ctx, req, "concurrency_limit")
	}
	raw, err := json.Marshal(pendingEvent{Envelope: *req.Envelope, Depth: hooks.DispatchDepth(ctx)})
	if err != nil {
		return nil, fmt.Errorf("automation: encode pending event: %w", err)
	}
	run, err := d.runs.CreateRun(ctx, Run{
		ProfileID: req.profileID(), WorkspaceID: new(req.Trigger.WorkspaceID), TriggerID: req.Trigger.ID,
		Attribution: runAttributionRecorded, Status: RunScheduled, Attempt: 1, ScheduledAt: &when,
		Metadata: map[string]any{pendingEventKey: string(raw)},
	})
	if err != nil {
		return nil, err
	}
	q.start(ctx, run)
	return &run, nil
}

func isPendingEvent(run Run) bool {
	_, pending := run.Metadata[pendingEventKey]
	return pending && run.Status == RunScheduled && run.TriggerID != "" && run.SessionID == "" &&
		run.StartedAt == nil && run.ScheduledAt != nil
}

func (m *Manager) pendingEvents(ctx context.Context) ([]Run, error) {
	runs, err := m.store.ListRuns(ctx, RunQuery{
		Status: RunScheduled, AllWorkspaces: true, MetadataKey: pendingEventKey,
		ReadScope: store.ReadScope{AllProfiles: true},
	})
	if err != nil {
		return nil, fmt.Errorf("automation: read pending events: %w", err)
	}
	runs = slices.DeleteFunc(runs, func(run Run) bool { return !isPendingEvent(run) })
	slices.SortFunc(runs, func(a, b Run) int {
		if order := a.ScheduledAt.Compare(*b.ScheduledAt); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return runs, nil
}

func (q *eventAdmission) start(source context.Context, run Run) {
	q.mu.Lock()
	if run.ScheduledAt.After(q.last) {
		q.last = *run.ScheduledAt
	}
	queue := q.queues[run.TriggerID]
	if queue == nil {
		queue = &triggerQueue{}
		q.queues[run.TriggerID] = queue
	}
	previous, done := queue.tail, make(chan struct{})
	queue.count++
	queue.tail = done
	q.mu.Unlock()
	release := sync.OnceFunc(func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		queue.count--
		if queue.count == 0 {
			delete(q.queues, run.TriggerID)
		}
		close(done)
	})
	q.workers.Go(func() {
		defer release()
		if previous != nil {
			select {
			case <-q.ctx.Done():
				return
			case <-previous:
			}
		}
		if err := q.run(source, run, release); err != nil && q.ctx.Err() == nil {
			q.engine.logger.Warn("automation.event.dispatch_failed", "run_id", run.ID, "error", err)
		}
	})
}

func decodePendingEvent(metadata map[string]any) (pendingEvent, error) {
	raw, ok := metadata[pendingEventKey].(string)
	if !ok {
		return pendingEvent{}, errors.New("automation: pending event must be a JSON string")
	}
	var event pendingEvent
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		return pendingEvent{}, fmt.Errorf("automation: decode pending event: %w", err)
	}
	if event.Envelope.Source != ActivationSourceObserver && event.Envelope.Source != ActivationSourceHook {
		return pendingEvent{}, errors.New("automation: invalid pending event source")
	}
	return event, nil
}

func (q *eventAdmission) run(source context.Context, run Run, release func()) error {
	event, err := decodePendingEvent(run.Metadata)
	if err != nil {
		return q.refuse(run, err)
	}
	ctx, err := hooks.ContinueDispatch(q.ctx, source, event.Depth)
	if err != nil {
		return q.refuse(run, err)
	}
	d := q.dispatcher
	for ctx.Err() == nil {
		registration, ok := q.registration(run, event.Envelope)
		if !ok {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return q.refuse(run, errors.New("automation: trigger no longer matches the pending event"))
		}
		req := DispatchRequest{
			Kind: DispatchKindTrigger, Trigger: &registration.Trigger, Envelope: &event.Envelope,
			ReservedRun: &run, eventCurrent: q.engine.eventCurrent, onEventAdmitted: release,
		}
		attemptCtx, cancel := context.WithTimeout(ctx, maxOwnedDispatchDuration)
		result, err := d.Dispatch(attemptCtx, req)
		cancel()
		if result != nil {
			q.engine.holdAfterFireLimit(req.Trigger, err)
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ready <-chan struct{}
		var timer <-chan time.Time
		switch {
		case errors.Is(err, errPendingEventChanged):
			// Match the same queued event again. A disabled or deleted trigger cancels its run.
			continue
		case errors.Is(err, ErrConcurrencyLimitReached):
			ready = d.CapacityAvailable()
		case errors.Is(err, admission.ErrStarting), errors.Is(err, admission.ErrDraining), eventReservationBusy(err):
			// Neither the gate nor SQLite signals readiness. Keep the same pending row and FIFO slot.
			timer = time.After(time.Second)
		case errors.Is(err, account.ErrSignInRequired):
			_, skipErr := d.recordEventSkip(ctx, req, string(SchedulerSkipReasonSignInRequired))
			return skipErr
		case errors.Is(err, ErrRunReservationConflict):
			return err
		default:
			return q.refuse(run, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ready:
		case <-timer:
		}
	}
	return ctx.Err()
}

func eventReservationBusy(err error) bool {
	_, contended := errors.AsType[*store.WriteContentionError](err)
	return contended || store.IsSQLiteBusy(err)
}

func (q *eventAdmission) registration(run Run, envelope ActivationEnvelope) (TriggerRegistration, bool) {
	e := q.engine
	e.mu.RLock()
	defer e.mu.RUnlock()
	reg, ok := e.registrations[run.TriggerID]
	if !ok || e.stopped ||
		cmp.Or(reg.Trigger.ProfileID, store.DefaultProfileID) != cmp.Or(run.ProfileID, store.DefaultProfileID) ||
		!registrationMatchesEnvelope(reg, envelope) {
		return TriggerRegistration{}, false
	}
	return cloneTriggerRegistration(reg), true
}

// The admission checks can block while an operator edits the trigger.
// Recheck the definition at the reservation boundary without holding engine locks during I/O.
func (e *TriggerEngine) eventCurrent(trigger *Trigger) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	current, ok := e.registrations[trigger.ID]
	return ok && !e.stopped && current.Trigger.ProfileID == trigger.ProfileID &&
		current.Trigger.GrantCeiling == trigger.GrantCeiling &&
		current.Trigger.TargetInstanceScope == trigger.TargetInstanceScope &&
		sameTriggerDefinition(current.Trigger, *trigger)
}

func (q *eventAdmission) refuse(run Run, err error) error {
	run.Metadata = nil
	_, finishErr := q.dispatcher.finishRun(q.ctx, &run, RunCancelled, err)
	return finishErr
}
