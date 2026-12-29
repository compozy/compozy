package session

import (
	"context"
	"time"
)

func (s *replyWatchService) run(ctx context.Context) {
	ticker := time.NewTicker(s.sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sweep(ctx)
		}
	}
}
func (s *replyWatchService) start(ctx context.Context) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.sweepDone != nil || s.closeDone != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.cancel, s.sweepDone, s.runCtx = cancel, done, runCtx
	go func() { defer close(done); s.run(runCtx) }()
}

// admit joins synchronous callbacks with the worker before shutdown can release storage.
func (s *replyWatchService) admit(ctx context.Context) (context.Context, func(), bool) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.closeDone != nil {
		return ctx, nil, false
	}
	s.operations.Add(1)
	if s.runCtx == nil {
		return ctx, s.operations.Done, true
	}
	work, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.runCtx, cancel)
	return work, func() {
		stop()
		cancel()
		s.operations.Done()
	}, true
}

func (s *replyWatchService) Close(ctx context.Context) error {
	s.lifecycleMu.Lock()
	if s.closeDone == nil {
		joined := make(chan struct{})
		s.closeDone = joined
		cancel, sweep := s.cancel, s.sweepDone
		if cancel != nil {
			cancel()
		}
		go func() {
			if sweep != nil {
				<-sweep
			}
			s.operations.Wait()
			close(joined)
		}()
	}
	joined := s.closeDone
	s.lifecycleMu.Unlock()
	select {
	case <-joined:
		return nil
	default:
	}
	select {
	case <-joined:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
