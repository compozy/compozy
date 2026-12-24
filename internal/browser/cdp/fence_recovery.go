package cdp

import (
	"context"
	"errors"
	"maps"
	"time"
)

var errTargetDetached = errors.New("browser target detached")

// pendingFence keeps the input barrier after the caller's deadline.
type pendingFence struct {
	session    *Session
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	generation uint64
	stops      map[string]context.CancelCauseFunc
	timedOut   bool
}

func (*pendingFence) Error() string { return ErrControlLost.Error() }
func (*pendingFence) Unwrap() error { return ErrControlLost }

// Wait returns true only after the same target confirmed every pending operation.
func (f *pendingFence) Wait() bool {
	<-f.done
	return f.generation != 0
}

func (f *pendingFence) Cancel() { f.cancel() }

// EndTarget stops a drain even when the shared Chromium connection stays open.
func (s *Session) EndTarget() {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if s.invalid {
		return
	}
	s.generation++
	if s.fence != nil {
		s.fence.cancel()
	}
	s.invalid = true
	for _, r := range s.client.pending {
		if r.scope == s && r.lateFence {
			s.client.retireMutationLocked(r)
		}
	}
	clear(s.held)
	delete(s.client.holders, s)
}

func (f *pendingFence) finish(ctx context.Context, err error) error {
	if !f.complete(err, ctx.Done()) {
		return f.recoverDrain(ctx.Err(), nil)
	}
	if f.generation == 0 {
		return errors.Join(ErrControlLost, err)
	}
	return nil
}

// A dialog can close after the previous drain channel closed. Check the
// current count and publish the result under the same lock as dialog events.
// Return false if the caller leaves while a resumed command still runs.
func (f *pendingFence) complete(err error, expired <-chan struct{}) bool {
	s := f.session
	c := s.client
	for {
		c.mu.Lock()
		valid := err == nil && f.ctx.Err() == nil && c.err == nil && !s.invalid
		if !valid || s.active == 0 {
			if valid {
				f.generation = s.generation
			}
			break
		}
		drain := s.drain
		c.mu.Unlock()
		select {
		case <-drain:
		case <-f.ctx.Done():
		case <-c.done:
		case <-expired:
			return false
		}
	}
	defer c.mu.Unlock()
	f.cancel()
	delete(c.fences, f)
	f.stops = nil
	s.fence = nil
	if f.generation == 0 {
		f.invalidateLocked()
	}
	close(f.done)
	return true
}

func (f *pendingFence) invalidateLocked() {
	s := f.session
	c := s.client
	if !f.timedOut && !s.invalid {
		s.generation++
	}
	s.invalid = true
	clear(s.held)
	delete(c.holders, s)
	for id, r := range c.pending {
		if r.scope != s {
			continue
		}
		delete(c.pending, id)
		if r.mutation && !r.dialogPaused {
			s.finishMutation()
		}
		r.reply <- response{err: ErrControlLost}
	}
}

func (f *pendingFence) start(run func()) bool {
	c := f.session.client
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil || f.ctx.Err() != nil {
		return false
	}
	c.workers.Go(run)
	return true
}

func (s *Session) releasePlan(failure error) (map[inputKey]release, []*request) {
	c := s.client
	c.mu.Lock()
	defer c.mu.Unlock()
	held := maps.Clone(s.held)
	for key, p := range held {
		if p.dialog != nil {
			p.dialog = nil
			s.held[key] = p
		}
	}
	var stalled []*request
	if failure != nil && len(held) != 0 {
		for _, r := range c.pending {
			if r.scope == s && r.mutation && !r.dialogPaused {
				stalled = append(stalled, r)
			}
		}
	}
	return held, stalled
}

func (f *pendingFence) finishDrain(ctx context.Context, failure error) error {
	s := f.session
	select {
	case <-f.ctx.Done():
		return f.finish(ctx, f.ctx.Err())
	case <-s.client.done:
		return f.finish(ctx, s.client.err)
	default:
	}
	held, stalled := s.releasePlan(failure)
	var released chan error
	if len(held) != 0 {
		// The caller's timeout must not cancel a release or cause a second send.
		released = make(chan error, 1)
		if !f.start(func() { released <- s.releaseHeld(f.ctx, held) }) {
			return f.finish(ctx, ErrControlLost)
		}
		if len(stalled) != 0 {
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(f.ctx, 50*time.Millisecond)
			defer stop()
		}
		select {
		case err := <-released:
			if err != nil || failure == nil || s.stoppedForDialog(stalled) {
				return f.finish(ctx, err)
			}
			released = nil
		case <-ctx.Done():
			if failure == nil {
				failure = ctx.Err()
			}
		case <-f.ctx.Done():
			return f.finish(ctx, f.ctx.Err())
		}
	}
	if failure == nil {
		return f.finish(ctx, nil)
	}
	return f.recoverDrain(failure, released)
}

func (f *pendingFence) recoverDrain(failure error, released <-chan error) error {
	sessions := f.session.interrupt()
	if !f.start(func() { f.complete(f.await(sessions, released), nil) }) {
		f.complete(failure, nil)
		return errors.Join(ErrControlLost, failure)
	}
	return errors.Join(f, failure)
}

// Keep interrupted operations in the session drain without retaining caller
// data. Dialog events can retire an input or suspend and resume a script.
func (s *Session) interrupt() map[string]context.Context {
	c := s.client
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.invalid || c.err != nil || s.fence.ctx.Err() != nil {
		return nil
	}
	s.generation++
	s.fence.timedOut = true
	sessions := make(map[string]context.Context)
	s.fence.stops = make(map[string]context.CancelCauseFunc)
	for id, r := range c.pending {
		if r.scope != s || !r.mutation || r.dialogPaused {
			continue
		}
		if sessions[r.session] == nil {
			sessions[r.session], s.fence.stops[r.session] = context.WithCancelCause(s.fence.ctx)
		}
		r.reply <- response{err: r.rejection()}
		c.pending[id] = &request{
			id: id, epoch: r.epoch, scope: s, session: r.session, method: r.method,
			ctx: s.fence.ctx, reply: make(chan response, 1), mutation: true,
			lateFence: true, inputRelease: r.inputRelease, fenceRelease: r.fenceRelease,
		}
	}
	return sessions
}

func (f *pendingFence) await(sessions map[string]context.Context, released <-chan error) error {
	s := f.session
	for sid, ctx := range sessions {
		err := s.call(ctx, sid, 0, "Runtime.terminateExecution", nil, nil, false)
		if err != nil && !errors.Is(context.Cause(ctx), errTargetDetached) {
			return err
		}
	}
	if released != nil {
		select {
		case err := <-released:
			if err != nil {
				return err
			}
		case <-f.ctx.Done():
			return f.ctx.Err()
		case <-s.client.done:
			return ErrDisconnected
		}
	}
	return nil
}

// Only the root owns the shared fence. Detach confirms the end of a
// child command. A renderer crash does not confirm a detach.
func (f *pendingFence) retireTargetLocked(sid string, detached bool) {
	if f.session.root == sid {
		f.cancel()
		return
	}
	if stop := f.stops[sid]; stop != nil {
		if detached {
			stop(errTargetDetached)
		} else {
			f.cancel()
		}
	}
}

func (c *Client) retirePageLocked(sid string, detached bool) {
	for f := range c.fences {
		f.retireTargetLocked(sid, detached)
	}
	delete(c.dialogs, sid)
	c.retireHeldLocked(sid)
	for id, r := range c.pending {
		if r.session != sid {
			continue
		}
		if !detached && r.scope != nil && r.scope.fence != nil {
			r.scope.fence.cancel()
		}
		switch {
		case r.fenceRelease != nil:
			if r.mutation {
				r.scope.finishMutation()
			}
			r.reply <- response{err: ErrInputInterrupted}
		case r.stopLate != nil:
			r.stopLate()
		case r.waitingForSignIn || r.lateFence || detached && r.mutation:
			c.retireMutationLocked(r)
			continue
		case r.dialogPaused:
			r.reply <- response{err: ErrControlLost}
		default:
			continue
		}
		delete(c.pending, id)
	}
}
