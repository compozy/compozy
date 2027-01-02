package nativeapps

import (
	"context"
	"time"
	"unicode/utf8"
)

// The session owns the durable hold. The run tracks input that Stop can still interrupt.
type desktopRun struct {
	id, profileID string
	stopped       bool
}

func (s *Service) EndSession(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retireLocked(id)
}

func (s *Service) currentRunLocked(a Scope) bool {
	run, ok := s.runs[a.SessionID]
	return ok && run.id == a.RunID
}

func (s *Service) stoppedLocked(a Scope) bool {
	run := s.runs[a.SessionID]
	return run.stopped && run.id == a.RunID
}

// Stop is an operator decision. Relay loss, a config reload and a grant change only invalidate the epoch.
func (s *Service) Stop(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.runs))
	for id, run := range s.runs {
		ids = append(ids, id)
		if run.stopped {
			continue
		}
		if s.active == nil || s.active.SessionID != id {
			s.changedLocked(id)
		}
		run.stopped = true
		s.runs[id] = run
	}
	s.stopLocked()
	if len(ids) == 0 {
		return nil
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.StopNativeApps(save, ids); err != nil {
		return Disabled("store_unavailable")
	}
	return nil
}

// OperatorMessage runs only after the session manager records a new message from the person.
func (s *Service) OperatorMessage(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	removed, err := s.store.ClearNativeAppStop(save, id)
	if err != nil {
		return err
	}
	run := s.runs[id]
	if run.stopped {
		run.stopped = false
		s.runs[id] = run
	}
	if removed {
		s.changedLocked(id)
	}
	return nil
}

func stopped(progress *Error) *Error {
	e := Disabled("stopped_by_person")
	if progress != nil {
		e.Details = progress.Details
		e.EffectMayHaveCommitted = progress.EffectMayHaveCommitted
	}
	return e
}

func (s *Service) canceled(a Scope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stoppedLocked(a) {
		return stopped(nil)
	}
	return interrupted(0, false)
}

func queueTimeout() *Error {
	e := Disabled("queue_timeout")
	e.Retryable = true
	return e
}

func (s *Service) acquire(ctx context.Context, a Scope, op string, in Input) (chan struct{}, error) {
	s.mu.Lock()
	generation := s.generation
	_, err := s.authorizeLocked(ctx, a, op, in)
	quiet := s.config().OperatorQuiet - time.Since(s.lastInput)
	s.mu.Unlock()
	if err != nil {
		s.refusals.Add(1)
		return nil, err
	}
	// The click that approved this exact call is physical input too. A new intervening event cancels it.
	if in.PersonApproved && isWrite(op) && quiet > 0 {
		timer := time.NewTimer(quiet)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, queueTimeout()
		case <-generation:
			return nil, s.canceled(a)
		case <-timer.C:
		}
	}
	wait, cancel := context.WithTimeout(ctx, s.config().ActionTimeout)
	defer cancel()
	select {
	case <-wait.Done():
		return nil, queueTimeout()
	case <-generation:
		return nil, s.canceled(a)
	case s.queue <- struct{}{}:
		return generation, nil
	}
}

func (s *Service) outcomeLocked(a Scope, cmd Command, result *Result, err error, generation chan struct{}) *Error {
	var failure *Error
	switch {
	case err != nil && isWrite(cmd.Op):
		failure = unknown()
	case err != nil:
		failure = Disabled(stateDriverStopped)
	case result.Error != nil:
		failure = driverError(result.Error)
	case generation == s.generation:
		return nil
	case !isWrite(cmd.Op):
		return stale()
	case result.Effect == "confirmed":
		sent := 0
		if cmd.Action == actionTypeText && cmd.Text != nil {
			sent = utf8.RuneCountInString(*cmd.Text)
		}
		failure = interrupted(sent, true)
	default:
		failure = unknown()
	}
	if isWrite(cmd.Op) && s.stoppedLocked(a) {
		return stopped(failure)
	}
	return failure
}
