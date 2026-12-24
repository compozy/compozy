package desktoprelay

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/compozy/compozy/internal/browser"
)

const (
	guardsPerRelay   = 32
	guardsPerTab     = 8
	maxWaitingGuards = 1024
)

type guardQueue struct {
	cancel   context.CancelFunc
	incoming chan Envelope
	finished chan string
}

// The reader must remain available for CDP replies, including replies that
// a hook needs. Never block that reader behind a full work queue.
func (r *Relay) enqueueGuardLocked(ctx context.Context, e Envelope) error {
	if r.guards == nil {
		life, cancel := context.WithCancel(ctx)
		q := &guardQueue{
			cancel:   cancel,
			incoming: make(chan Envelope, maxWaitingGuards),
			finished: make(chan string, guardsPerRelay),
		}
		r.guards = q
		r.workers.Go(func() { r.scheduleGuards(life, q) })
	}
	select {
	case r.guards.incoming <- e:
		return nil
	default:
		return denied()
	}
}

func (r *Relay) scheduleGuards(ctx context.Context, q *guardQueue) {
	active := make(map[string]int)
	total := 0
	var waiting []Envelope
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case id := <-q.finished:
			active[id]--
			total--
			if active[id] == 0 {
				delete(active, id)
			}
		case e := <-q.incoming:
			// Check the destination even when all hook slots are in use.
			if !r.preflight(ctx, e) || len(waiting) >= maxWaitingGuards {
				r.answerGuard(ctx, e, false)
				continue
			}
			waiting = append(waiting, e)
		}
		for total < guardsPerRelay && len(waiting) > 0 {
			index := slices.IndexFunc(waiting, func(e Envelope) bool { return active[e.TabID] < guardsPerTab })
			if index < 0 {
				break
			}
			e := waiting[index]
			waiting = slices.Delete(waiting, index, index+1)
			active[e.TabID]++
			total++
			r.workers.Go(func() {
				r.answerGuard(ctx, e, r.runGuard(ctx, e))
				q.finished <- e.TabID
			})
		}
	}
}

func (r *Relay) guardPolicy(e Envelope) (Policy, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.guestLocked(e)
	return r.policy, !r.closed && err == nil && e.PolicyVersion == r.policy.Version
}

func (r *Relay) preflight(ctx context.Context, e Envelope) bool {
	p, current := r.guardPolicy(e)
	if !current || r.callbacks.Guard == nil {
		return false
	}
	if r.callbacks.Preflight == nil {
		return true
	}
	check, cancel := context.WithTimeout(ctx, browser.HookChainDeadline(p.Hooks))
	defer cancel()
	return r.callbacks.Preflight(check, e) == nil && check.Err() == nil
}

func (r *Relay) runGuard(ctx context.Context, e Envelope) bool {
	p, current := r.guardPolicy(e)
	if !current || ctx.Err() != nil {
		return false
	}
	hook, cancel := context.WithTimeout(ctx, browser.HookChainDeadline(p.Hooks))
	defer cancel()
	err := r.callbacks.Guard(hook, e)
	if errors.Is(err, context.DeadlineExceeded) || err == nil && errors.Is(hook.Err(), context.DeadlineExceeded) {
		return r.callbacks.Preflight != nil &&
			!slices.ContainsFunc(p.Hooks, func(h browser.NavigationHook) bool { return h.Required })
	}
	return err == nil && hook.Err() == nil
}

func (r *Relay) answerGuard(ctx context.Context, e Envelope, allow bool) {
	if ctx.Err() != nil {
		return
	}
	p, current := r.guardPolicy(e)
	allow = allow && current
	// send disconnects the relay on a transport error.
	if err := r.send(ctx, Envelope{Type: "nav_guard_res", TabID: e.TabID, DriverGen: e.DriverGen,
		RequestID: e.RequestID, PolicyVersion: p.Version, Allow: &allow}); err != nil {
		slog.DebugContext(ctx, "Cannot send the navigation decision.")
	}
}
