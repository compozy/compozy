package mobilepush

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

var errIncompleteReceipt = errors.New("mobilepush: the relay did not confirm every recipient")

// NotifyReminders coalesces committed changes while a delivery is in progress.
func (e *Emitter) NotifyReminders() {
	if e.reminders == nil {
		return
	}
	select {
	case e.reminderWake <- struct{}{}:
	default:
	}
}

func (e *Emitter) followReminders(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	var retry time.Duration
	var nextPrune time.Time
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-e.reminderWake:
		}
		if now := e.now(); !now.Before(nextPrune) {
			if err := e.reminders.PruneReminderHistory(ctx, now); err != nil && ctx.Err() == nil {
				e.logger.WarnContext(ctx, "mobilepush: could not remove expired reminder history")
			}
			nextPrune = now.Add(time.Hour)
		}
		// The due query reads five minutes ahead. At idle, also check the
		// next local minute for quiet hours and missed change notifications.
		pass := reminderSweep{watched: e.watched, next: e.now().Truncate(time.Minute).Add(time.Minute)}
		err := e.dispatchReminders(ctx, &pass)
		if err != nil && !errors.Is(err, context.Canceled) {
			if retry == 0 && !errors.Is(err, errNoRecipients) && !errors.Is(err, ErrRouteOff) &&
				!errors.Is(err, ErrAccessUnconfirmed) {
				e.logger.WarnContext(ctx, "mobilepush: the relay did not confirm a request notification")
			}
			retry = min(time.Minute, max(2*retry, time.Second))
		} else {
			retry = 0
		}
		wait := pass.next.Sub(e.now())
		if retry > 0 {
			wait = retry
		}
		timer.Reset(max(0, wait))
	}
}

// DispatchReminders reads the live settings for one pass through the durable queue.
func (e *Emitter) DispatchReminders(ctx context.Context) error {
	return e.dispatchReminders(ctx, &reminderSweep{watched: e.watched})
}

func (e *Emitter) dispatchReminders(ctx context.Context, sweep *reminderSweep) error {
	e.mu.Lock()
	cfg := e.config
	if e.reminders == nil || e.reminderCancel != nil {
		e.mu.Unlock()
		return nil
	}
	pass, cancel := context.WithCancel(ctx)
	e.reminderCancel = cancel
	e.mu.Unlock()
	defer func() {
		cancel()
		e.mu.Lock()
		e.reminderCancel = nil
		e.mu.Unlock()
	}()
	computer, _ := e.eligibility.Identity()
	if !cfg.Enabled || computer == "" {
		return e.cancelPendingNotices(pass, e.now(), "disabled")
	}
	now := e.now()
	if e.timezone != nil && cfg.QuietHours != "" {
		location, err := time.LoadLocation(e.timezone())
		if err != nil {
			return err
		}
		now = now.In(location)
	}
	sweep.stampFirst = func(event *Event, at time.Time) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.stampSilentLocked(event, at)
	}
	send := func(delivery context.Context, event Event) error {
		event.ComputerID = computer
		event.durable = true
		if event.alert() {
			e.mu.Lock()
			e.reminderMembers = event.ReminderMembers
			e.mu.Unlock()
			defer func() {
				e.mu.Lock()
				e.reminderMembers = nil
				e.mu.Unlock()
			}()
		}
		call, stop := context.WithTimeout(delivery, sendTimeout)
		defer stop()
		stamped, result, err := e.send(call, event, cfg.Preview)
		if err != nil {
			e.recordReminderRefusal(delivery, err)
			return err
		}
		if observation, stored := e.recordSent(stamped, result); stored {
			e.report(ctx, observation)
		}
		return nil
	}
	if err := sweep.send(pass, e.reminders, now, computer, cfg, send); err != nil || sweep.pendingRequest {
		return err
	}
	return e.sendNotices(pass, now, computer, cfg, send)
}

// The durable queue retires permanent refusals without passing them to fail.
func (e *Emitter) recordReminderRefusal(ctx context.Context, err error) {
	if retryable(err) {
		return
	}
	problem := describe(err)
	problem.At = e.now().UTC()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.config.Enabled && ctx.Err() == nil {
		e.lastError = &problem
	}
}

// A dropped event has a terminal receipt too. Retrying it cannot change the phone's preferences.
func confirmed(part []remoteproto.PushEnvelope, result remoteproto.PushRelayResult) bool {
	if len(part) != len(result.Results) {
		return false
	}
	pending := make(map[remoteproto.DeviceID]bool, len(part))
	for _, envelope := range part {
		pending[envelope.DeviceID] = true
	}
	for _, device := range result.Results {
		if !pending[device.DeviceID] {
			return false
		}
		switch device.State {
		case remoteproto.PushStateQueued,
			remoteproto.PushStateProviderAccepted,
			remoteproto.PushStateProviderRejected,
			remoteproto.PushStateDropped:
			delete(pending, device.DeviceID)
		default:
			return false
		}
	}
	return len(pending) == 0
}
