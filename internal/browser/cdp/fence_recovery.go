package cdp

import (
	"context"
	"errors"
	"maps"
	"time"
)

// pendingFence keeps the input barrier after the caller's deadline.
type pendingFence struct {
	session  *Session
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	ok       bool
	timedOut bool
}

func (*pendingFence) Error() string { return ErrControlLost.Error() }
func (*pendingFence) Unwrap() error { return ErrControlLost }

// Wait returns true only after the same target confirmed every pending operation.
func (f *pendingFence) Wait() bool {
	<-f.done
	return f.ok
}

func (f *pendingFence) Cancel() { f.cancel() }

// EndTarget stops a drain even when the shared Chromium connection stays open.
func (s *Session) EndTarget() {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if s.fence != nil {
		s.fence.cancel()
	}
	s.invalid = true
	clear(s.held)
	delete(s.client.holders, s)
}

func (f *pendingFence) finish(err error) error {
	f.complete(err)
	if !f.ok {
		return errors.Join(ErrControlLost, err)
	}
	return nil
}

func (f *pendingFence) complete(err error) {
	s := f.session
	c := s.client
	c.mu.Lock()
	defer c.mu.Unlock()
	f.ok = err == nil && f.ctx.Err() == nil && c.err == nil && !s.invalid && s.active == 0
	f.cancel()
	s.fence = nil
	if !f.ok {
		if !f.timedOut {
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
	close(f.done)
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
	if errors.Is(failure, context.DeadlineExceeded) && len(held) != 0 {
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
	if failure != nil && !errors.Is(failure, context.DeadlineExceeded) {
		return f.finish(failure)
	}
	held, stalled := s.releasePlan(failure)
	var released chan error
	if len(held) != 0 {
		// The caller's timeout must not cancel a release or cause a second send.
		released = make(chan error, 1)
		if !f.start(func() { released <- s.releaseHeld(f.ctx, held) }) {
			return f.finish(ErrControlLost)
		}
		if len(stalled) != 0 {
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(f.ctx, 50*time.Millisecond)
			defer stop()
		}
		select {
		case err := <-released:
			if err != nil || failure == nil || s.stoppedForDialog(stalled) {
				return f.finish(err)
			}
			released = nil
		case <-ctx.Done():
			if failure == nil {
				failure = ctx.Err()
			}
		case <-f.ctx.Done():
			return f.finish(f.ctx.Err())
		}
	}
	if failure == nil {
		return f.finish(nil)
	}
	sessions, replies := s.interrupt()
	if !f.start(func() { f.complete(f.await(sessions, replies, released)) }) {
		return f.finish(failure)
	}
	return errors.Join(f, failure)
}

// Preserve only the reply slots. The old callers must stop before the next owner starts.
func (s *Session) interrupt() (map[string]struct{}, []<-chan response) {
	c := s.client
	c.mu.Lock()
	defer c.mu.Unlock()
	s.generation++
	s.fence.timedOut = true
	sessions := make(map[string]struct{})
	var replies []<-chan response
	for id, r := range c.pending {
		if r.scope != s || !r.mutation || r.dialogPaused {
			continue
		}
		sessions[r.session] = struct{}{}
		r.reply <- response{err: ErrControlLost}
		s.finishMutation()
		slot := &request{
			scope: s, session: r.session, reply: make(chan response, 1),
			lateFence: true, inputRelease: r.inputRelease,
		}
		c.pending[id] = slot
		replies = append(replies, slot.reply)
	}
	return sessions, replies
}

func (f *pendingFence) await(sessions map[string]struct{}, replies []<-chan response, released <-chan error) error {
	s := f.session
	for sid := range sessions {
		if err := s.call(f.ctx, sid, 0, "Runtime.terminateExecution", nil, nil, false); err != nil {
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
	for _, reply := range replies {
		select {
		case <-reply:
		case <-f.ctx.Done():
			return f.ctx.Err()
		case <-s.client.done:
			return ErrDisconnected
		}
	}
	return nil
}
