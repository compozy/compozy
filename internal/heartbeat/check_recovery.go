package heartbeat

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

// maxFinishAttempts limits how often the service saves a retained result before a failure replaces it.
const maxFinishAttempts = 3

// pendingFinish is a finished check that the store did not accept. It keeps its triage slot.
type pendingFinish struct {
	req      *FinishRequest
	attempts int
}

// Shutdown cancels the checks in progress and waits for them until ctx ends.
func (s *CheckService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	for _, cancel := range s.collecting {
		cancel()
	}
	s.cancel()
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("heartbeat: wait for proactive checks: %w", ctx.Err())
	}
}

// Recover runs before traffic and preserves already committed outcomes.
// A row that cannot be recovered is retained for the next tick and does not hold the other rows.
func (s *CheckService) Recover(ctx context.Context) error {
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("heartbeat: checks are stopped")
	}
	if s.ready {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	var failures []error
	if s.config.WakeSnoozes != nil {
		failures = append(failures, s.config.WakeSnoozes(ctx, s.now()))
	}
	// Without both lists, an interrupted check could keep its slot unseen, so the service stays not ready.
	previews, err := s.runningPreviews(ctx)
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	inflight, err := s.store.Inflight(ctx)
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, preview := range previews {
		failures = append(failures, s.recoverPreview(ctx, preview))
	}
	for _, state := range inflight {
		failures = append(failures, s.recoverCheck(ctx, state))
	}
	s.mu.Lock()
	s.ready = !s.closed
	s.mu.Unlock()
	return errors.Join(failures...)
}

// recoverUnready repeats a recovery that could not read the interrupted checks.
func (s *CheckService) recoverUnready(ctx context.Context) error {
	s.mu.Lock()
	settled := s.ready || s.closed
	s.mu.Unlock()
	if settled {
		return nil
	}
	return s.Recover(ctx)
}

func (s *CheckService) recoverCheck(ctx context.Context, state InstanceWakeState) error {
	noSession, stopErr := s.stopInterrupted(ctx, state.InstanceID, state.TriageSessionID)
	now := s.now()
	source := checkTimerSource
	if strings.HasPrefix(state.OccurrenceID, "instance_check-") {
		source = checkManualSource
	}
	// Keep the cadence already committed at admission, including per-agent policy.
	var nextWake time.Time
	var scheduleErr error
	if state.NextWakeAt != "" {
		nextWake, scheduleErr = store.ParseTimestamp(state.NextWakeAt)
		if scheduleErr != nil {
			nextWake = NextCheckTime(now, s.config.Interval, state.InstanceID)
		}
	}
	outcome := failedTriage(string(WakeReasonTriageInterrupted))
	return errors.Join(stopErr, scheduleErr, s.finishInterrupted(ctx, &FinishRequest{
		ReadStatus:          string(WakeResultFailed),
		UnattendedTurnLimit: s.config.UnattendedTurnLimit,
		QuietBackoffCap:     s.config.QuietBackoffCap,
		FatigueLimit:        int64(s.config.FatigueLimit),
		NextWakeAt:          nextWake,
		InstanceID:          state.InstanceID,
		OccurrenceID:        state.OccurrenceID,
		Source:              source,
		Result:              outcome.Result,
		Reason:              outcome.Reason,
		Report:              outcome.Report,
		Now:                 now,
		ExpiresAt:           now.Add(s.config.Retention),
		NoSession:           noSession,
	}))
}

func (s *CheckService) runningPreviews(ctx context.Context) ([]CheckPreviewRecord, error) {
	repo, ok := s.store.(CheckPreviewStore)
	if !ok {
		return nil, nil
	}
	return repo.ListRunningCheckPreviews(ctx)
}

func (s *CheckService) recoverPreview(ctx context.Context, row CheckPreviewRecord) error {
	noSession, stopErr := s.stopInterrupted(ctx, row.InstanceID, row.TriageSessionID)
	return errors.Join(
		stopErr,
		s.finishInterrupted(ctx, &FinishRequest{
			InstanceID: row.InstanceID, OccurrenceID: row.OccurrenceID, Preview: true,
			Result: string(WakeResultFailed), Reason: string(WakeReasonTriageInterrupted), Now: s.now(),
			ReadStatus: string(WakeResultFailed), NoSession: noSession,
		}),
	)
}

// stopInterrupted stops the triage session of an interrupted check. The daemon binds the session ID before
// the session starts, so an interruption between them leaves an ID that has no session. A stop between the
// deletion of a quiet session and its finish gives the same result: no session exists to show.
func (s *CheckService) stopInterrupted(
	ctx context.Context, instanceID, sessionID string,
) (noSession bool, err error) {
	if sessionID == "" {
		return false, nil
	}
	err = s.dispatcher.Stop(ctx, sessionID)
	if errors.Is(err, ErrTriageSessionNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("stop interrupted check of agent instance %s: %w", instanceID, err)
	}
	return false, nil
}

func (s *CheckService) finishInterrupted(ctx context.Context, req *FinishRequest) error {
	if err := s.finish(ctx, req); err != nil {
		s.retainFinish(req)
		return fmt.Errorf("recover check of agent instance %s: %w", req.InstanceID, err)
	}
	return nil
}

func (s *CheckService) retainFinish(req *FinishRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[req.OccurrenceID] = pendingFinish{req: req}
}

// flush saves the retained results. A result that fails stays retained and does not hold the others.
func (s *CheckService) flush(ctx context.Context) error {
	s.mu.Lock()
	pending := make([]pendingFinish, 0, len(s.pending))
	for _, item := range s.pending {
		pending = append(pending, item)
	}
	s.mu.Unlock()
	failures := make([]error, 0, len(pending))
	for _, item := range pending {
		err := s.finishRetained(ctx, item)
		if err != nil {
			failures = append(failures, fmt.Errorf(
				"finish proactive check of agent instance %s: %w", item.req.InstanceID, err,
			))
		}
		s.mu.Lock()
		if err == nil {
			delete(s.pending, item.req.OccurrenceID)
		} else if ctx.Err() == nil {
			item.attempts++
			s.pending[item.req.OccurrenceID] = item
		}
		s.mu.Unlock()
	}
	return errors.Join(failures...)
}

// finishRetained saves the result again. The store can refuse one result permanently, and that
// result would keep a triage slot until a restart. After the attempts, a failure replaces it.
// An unavailable store refuses the failure too, so the original result is not lost.
func (s *CheckService) finishRetained(ctx context.Context, item pendingFinish) error {
	err := s.finish(ctx, item.req)
	if err == nil || ctx.Err() != nil || item.attempts+1 < maxFinishAttempts {
		return err
	}
	if replaceErr := s.finish(ctx, unsavedFinish(item.req)); replaceErr != nil {
		return err
	}
	slog.ErrorContext(ctx, "instance.check.result_not_saved", "instance_id", item.req.InstanceID,
		"occurrence_id", item.req.OccurrenceID, "result", item.req.Result, "error", err)
	return nil
}

func unsavedFinish(req *FinishRequest) *FinishRequest {
	failure := failedTriage("triage_failed")
	replacement := *req
	replacement.Result, replacement.Reason, replacement.Report = failure.Result, failure.Reason, failure.Report
	replacement.Detail = "The result of the check could not be saved."
	replacement.ObservedReadFailure = false
	replacement.ReadAudit = agentinstance.ReadAudit{ReadStatus: string(WakeResultFailed)}
	return &replacement
}
