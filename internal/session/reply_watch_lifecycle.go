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
	s.startCollectors(runCtx)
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

func (s *replyWatchService) beginClose() (quiesced, closed <-chan struct{}) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.closeDone == nil {
		drained, joined := make(chan struct{}), make(chan struct{})
		s.quiesceDone, s.closeDone = drained, joined
		cancel, sweep := s.cancel, s.sweepDone
		if cancel != nil {
			cancel()
		}
		go func() {
			if sweep != nil {
				<-sweep
			}
			s.operations.Wait()
			close(drained)
			s.wakes.Wait()
			close(joined)
		}()
	}
	return s.quiesceDone, s.closeDone
}

func (s *replyWatchService) Close(ctx context.Context) error {
	_, joined := s.beginClose()
	return waitReplyWatchDrain(ctx, joined)
}

func waitReplyWatchDrain(ctx context.Context, joined <-chan struct{}) error {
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
