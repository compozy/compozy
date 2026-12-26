package terminal

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	idleSampleInterval  = 100 * time.Millisecond
	idleSamplesNeeded   = 3
	idleMaximumWait     = 700 * time.Millisecond
	waitSnapshotTimeout = time.Second
)

func (s *session) Wait(ctx context.Context, condition WaitCondition) (*WaitResult, error) {
	if ctx == nil {
		return nil, errors.New("terminal: wait context is required")
	}
	until, matcher, err := prepareWaitCondition(condition)
	if err != nil {
		return nil, err
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if condition.TimeoutMs > 0 {
		waitCtx, cancel = context.WithTimeoutCause(
			ctx,
			time.Duration(condition.TimeoutMs)*time.Millisecond,
			ErrWaitTimeout,
		)
		defer cancel()
	}
	if until == terminalWaitIdle {
		return s.waitIdle(waitCtx)
	}
	scan := newMatchScanner(matcher)
	var knownPrompt *pendingInput
	if condition.ReturnOnInput {
		knownPrompt = s.manager.inputs.reportedPrompt(s)
	}
	for {
		s.mu.RLock()
		exit := cloneExit(s.exit)
		readerEnded := s.readerEnded
		revisionReady := s.revisionReady
		s.mu.RUnlock()
		if exit != nil {
			if until == terminalWaitExit {
				select {
				case <-waitCtx.Done():
					return s.waitInterruptedResult(waitCtx)
				case <-s.done:
				}
				s.mu.RLock()
				exit = cloneExit(s.exit)
				s.mu.RUnlock()
			}
			return s.waitExitResult(waitCtx, exit)
		}
		if until == terminalWaitMatch && scan.matches(s.ring) {
			return s.waitStateResult(waitCtx, terminalWaitMatch)
		}
		if readerEnded && until != terminalWaitExit {
			return s.waitStateResult(waitCtx, "stalled")
		}
		if condition.ReturnOnInput && s.manager.inputs.reportPrompt(s, knownPrompt) {
			return s.waitStateResult(waitCtx, terminalWaitStillRunning)
		}
		select {
		case <-waitCtx.Done():
			return s.waitInterruptedResult(waitCtx)
		case <-revisionReady:
		}
	}
}

func prepareWaitCondition(condition WaitCondition) (string, *regexp.Regexp, error) {
	until := strings.TrimSpace(condition.Until)
	if until == "" {
		until = terminalWaitExit
	}
	if until != terminalWaitExit && until != terminalWaitMatch && until != terminalWaitIdle {
		return "", nil, fmt.Errorf("terminal wait condition must be exit, match, or idle: %w", ErrUnsupported)
	}
	if until != terminalWaitMatch {
		return until, nil, nil
	}
	if strings.TrimSpace(condition.Pattern) == "" {
		return "", nil, fmt.Errorf("terminal wait match requires a pattern: %w", ErrUnsupported)
	}
	matcher, err := regexp.Compile(condition.Pattern)
	if err != nil {
		return "", nil, fmt.Errorf("terminal wait pattern is invalid: %w", errors.Join(ErrUnsupported, err))
	}
	return until, matcher, nil
}

func (s *session) waitIdle(ctx context.Context) (*WaitResult, error) {
	deadline := time.NewTimer(idleMaximumWait)
	defer deadline.Stop()
	ticker := time.NewTicker(idleSampleInterval)
	defer ticker.Stop()
	stable := 0
	s.mu.RLock()
	lastRevision := s.revision
	s.mu.RUnlock()
	for {
		select {
		case <-ctx.Done():
			return s.waitInterruptedResult(ctx)
		case <-deadline.C:
			return s.waitStateResult(ctx, terminalWaitStillRunning)
		case <-ticker.C:
			s.mu.RLock()
			exit := cloneExit(s.exit)
			revision := s.revision
			readerEnded := s.readerEnded
			s.mu.RUnlock()
			if exit != nil {
				return s.waitExitResult(ctx, exit)
			}
			if readerEnded {
				return s.waitStateResult(ctx, "stalled")
			}
			if lastRevision == revision {
				stable++
			} else {
				stable = 0
				lastRevision = revision
			}
			if stable >= idleSamplesNeeded {
				return s.waitStateResult(ctx, terminalWaitIdle)
			}
		}
	}
}

// waitInterruptedResult ends a wait whose context ended. Only the timeout of the wait has a result.
func (s *session) waitInterruptedResult(ctx context.Context) (*WaitResult, error) {
	cause := context.Cause(ctx)
	if errors.Is(cause, ErrWaitTimeout) {
		return s.waitTimeoutResult(ctx, cause)
	}
	return nil, cause
}

func (s *session) waitTimeoutResult(ctx context.Context, cause error) (*WaitResult, error) {
	snapshotCtx, cancel := boundedCleanupContext(ctx, waitSnapshotTimeout)
	defer cancel()
	result, snapshotErr := s.waitStateResult(snapshotCtx, "timeout")
	if snapshotErr != nil {
		return result, errors.Join(cause, snapshotErr)
	}
	return result, nil
}

func (s *session) currentScreen(ctx context.Context) (string, error) {
	read, screenErr := s.Screen(ctx, ReadOptions{View: terminalViewScreen})
	if screenErr == nil {
		return read.Content, nil
	}
	read, tailErr := s.Screen(ctx, ReadOptions{View: terminalViewTail, MaxBytes: 64 << 10})
	if tailErr != nil {
		return "", errors.Join(
			fmt.Errorf("terminal: snapshot wait screen: %w", screenErr),
			fmt.Errorf("terminal: snapshot wait tail: %w", tailErr),
		)
	}
	return read.Content, nil
}

func (s *session) waitStateResult(ctx context.Context, reason string) (*WaitResult, error) {
	screen, err := s.currentScreen(ctx)
	return &WaitResult{
		Reason: reason, Screen: screen, Untrusted: true, InputPending: s.manager.inputs.hasPending(s),
	}, err
}

func (s *session) waitExitResult(ctx context.Context, exit *Exit) (*WaitResult, error) {
	result, err := s.waitStateResult(ctx, terminalWaitExit)
	result.BackgroundCleanupFailed = exit.BackgroundCleanupFailed
	result.BackgroundProcessesStopped = exit.BackgroundProcessesStopped
	result.ExitCode, result.InputPending = exit.Code, false
	return result, err
}
