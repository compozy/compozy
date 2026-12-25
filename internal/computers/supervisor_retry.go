package computers

import (
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/retry"
	"github.com/compozy/compozy/internal/store"
)

const (
	reconnectInterval = time.Second
	// reconnectBurst keeps the short interval while an interruption can still end soon.
	reconnectBurst    = 30 * time.Second
	reconnectMaxDelay = time.Minute
	// stableLink is the link life after which the next outage starts with short intervals again.
	stableLink       = 30 * time.Second
	approvalInterval = 5 * time.Second
	// routeSwitchDrain leaves time for the open requests of a link that a better route replaced.
	routeSwitchDrain    = 10 * time.Second
	routeSwitchInterval = 100 * time.Millisecond
)

var reconnectDelay = retry.Exponential(retry.ExponentialConfig{
	BaseDelay: reconnectInterval, MaxDelay: reconnectMaxDelay,
})

// reconnectPace spaces the attempts of a supervisor without a link. The zero value starts a new outage.
type reconnectPace struct {
	since time.Time
	delay time.Duration
}

func (p *reconnectPace) next(now time.Time) time.Duration {
	if p.since.IsZero() {
		p.since = now
	}
	if now.Sub(p.since) < reconnectBurst {
		return reconnectInterval
	}
	p.delay = reconnectDelay(retry.DelayInput{Previous: p.delay})
	return p.delay - rand.N(p.delay/2) // #nosec G404 -- retry jitter has no security role.
}

// retry waits for the next attempt. A wake request shortens the wait, but never below the interval
// between two attempts or the time that Compozy Cloud asked for.
func (s *supervisor) retry(err error) bool {
	clock := s.scope.registry.clock
	started := clock.Now()
	floor := max(reconnectInterval, cloudclient.RetryDelay(started, err))
	delay := max(floor, approvalInterval)
	if describe(err).Code != "device_pending_approval" {
		delay = max(floor, s.pace.next(started))
	}
	timer := clock.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return false
		case <-timer.Chan():
			return true
		case <-s.wake:
			s.pace.delay = 0
			remaining := started.Add(floor).Sub(clock.Now())
			if remaining <= 0 {
				return true
			}
			timer.Reset(remaining)
		}
	}
}

// nudge asks a waiting supervisor for an early attempt. It never blocks.
func (s *supervisor) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// refused keeps a route without probes for the time that the route itself asked for.
func (s *supervisor) refused(routeID string, err error) {
	refusal, ok := errors.AsType[*remoteproto.DescriptorRefusal](err)
	if !ok {
		return
	}
	health := s.health[routeID]
	health.refusedUntil = s.scope.registry.clock.Now().Add(min(refusal.RetryAfter, holdBack))
	s.health[routeID] = health
}

// retire closes a replaced link after its open requests end. New requests already use the new link.
func (s *supervisor) retire(link *connection) {
	s.scope.workers.Go(func() {
		defer link.close()
		deadline := time.NewTimer(routeSwitchDrain)
		defer deadline.Stop()
		poll := time.NewTicker(routeSwitchInterval)
		defer poll.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-link.CloseChan():
				return
			case <-deadline.C:
				return
			case <-poll.C:
				if link.NumStreams() == 0 {
					return
				}
			}
		}
	})
}

// routes reads the current list and forgets the state of removed routes. Only run calls it.
func (s *supervisor) routes() []store.ComputerRoute {
	s.scope.mu.Lock()
	defer s.scope.mu.Unlock()
	entry := s.currentEntry()
	if entry == nil {
		return nil
	}
	routes := entry.view.Routes
	gone := func(id string) bool {
		return !slices.ContainsFunc(routes, func(route store.ComputerRoute) bool { return route.ID == id })
	}
	maps.DeleteFunc(s.errors, func(id, _ string) bool { return gone(id) })
	maps.DeleteFunc(s.health, func(id string, _ routeHealth) bool { return gone(id) })
	return routes
}

// listsRoute reports whether routes still contains route at the same address.
func listsRoute(routes []store.ComputerRoute, route store.ComputerRoute) bool {
	return slices.ContainsFunc(routes, func(item store.ComputerRoute) bool {
		return item.ID == route.ID && item.Address == route.Address
	})
}
