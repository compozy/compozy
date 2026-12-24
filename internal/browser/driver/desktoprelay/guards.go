package desktoprelay

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser"
)

const (
	guardsPerRelay     = 32
	guardsPerTab       = 8
	preflightsPerRelay = 8
	preflightTimeout   = 250 * time.Millisecond
	maxWaitingGuards   = 1024
)

// Relay.mu protects both stages. One destination check per tab preserves
// arrival order without letting a slow name occupy another tab's slot.
type guardQueue struct {
	ctx             context.Context
	cancel          context.CancelFunc
	incoming, ready []*Envelope
	checking        map[string]bool
	running         map[string]int
	active          int
}

func (r *Relay) enqueueGuardLocked(ctx context.Context, e *Envelope) bool {
	if r.guards == nil {
		life, cancel := context.WithCancel(ctx)
		r.guards = &guardQueue{
			ctx:      life,
			cancel:   cancel,
			checking: make(map[string]bool),
			running:  make(map[string]int),
		}
	}
	q := r.guards
	if len(q.incoming)+len(q.ready) >= maxWaitingGuards {
		return false
	}
	pending := *e
	q.incoming = append(q.incoming, &pending)
	r.scheduleGuardsLocked()
	return true
}

func (r *Relay) scheduleGuardsLocked() {
	q := r.guards
	if r.closed || q.ctx.Err() != nil {
		return
	}
	for len(q.checking) < preflightsPerRelay {
		i := slices.IndexFunc(q.incoming, func(e *Envelope) bool { return !q.checking[e.TabID] })
		if i < 0 {
			break
		}
		e := q.incoming[i]
		q.incoming = slices.Delete(q.incoming, i, i+1)
		q.checking[e.TabID] = true
		r.workers.Go(func() { r.checkDestination(q, e) })
	}
	for q.active < guardsPerRelay {
		i := slices.IndexFunc(q.ready, func(e *Envelope) bool { return q.running[e.TabID] < guardsPerTab })
		if i < 0 {
			break
		}
		e := q.ready[i]
		q.ready = slices.Delete(q.ready, i, i+1)
		q.running[e.TabID]++
		q.active++
		r.workers.Go(func() {
			r.answerGuard(q.ctx, e, r.runGuard(q.ctx, e))
			r.mu.Lock()
			defer r.mu.Unlock()
			q.active--
			q.running[e.TabID]--
			if q.running[e.TabID] == 0 {
				delete(q.running, e.TabID)
			}
			r.scheduleGuardsLocked()
		})
	}
}

func (r *Relay) checkDestination(q *guardQueue, e *Envelope) {
	allowed := r.preflight(q.ctx, e)
	if !allowed {
		r.answerGuard(q.ctx, e, false)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(q.checking, e.TabID)
	if allowed && !r.closed {
		q.ready = append(q.ready, e)
	}
	r.scheduleGuardsLocked()
}

func (r *Relay) guardPolicy(e *Envelope) (Policy, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.guestLocked(e)
	return r.policy, !r.closed && err == nil && e.PolicyVersion == r.policy.Version
}

func (r *Relay) preflight(ctx context.Context, e *Envelope) bool {
	_, current := r.guardPolicy(e)
	if !current || r.callbacks.Guard == nil {
		return false
	}
	if r.callbacks.Preflight == nil {
		return true
	}
	check, cancel := context.WithTimeout(ctx, preflightTimeout)
	defer cancel()
	return r.callbacks.Preflight(check, e) == nil && check.Err() == nil
}

func (r *Relay) runGuard(ctx context.Context, e *Envelope) bool {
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

func (r *Relay) answerGuard(ctx context.Context, e *Envelope, allow bool) {
	if ctx.Err() != nil {
		return
	}
	p, current := r.guardPolicy(e)
	allow = allow && current
	// send disconnects the relay on a transport error.
	if err := r.send(ctx, &Envelope{Type: "nav_guard_res", TabID: e.TabID, DriverGen: e.DriverGen,
		RequestID: e.RequestID, PolicyVersion: p.Version, Allow: &allow}); err != nil {
		slog.DebugContext(ctx, "Cannot send the navigation decision.")
	}
}
