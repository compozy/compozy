package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// nativeReplayCall is what one parent turn's committed events show about a
// native call: whether it ran in the background, its launching call's terminal
// tool result, and its compacted task observations in sequence order.
type nativeReplayCall struct {
	resumeSeq     int64
	interruptedAt *time.Time
	terminalAt    time.Time
	background    bool
	runID         string
	result        *NativeSubagentEvent
	tasks         []NativeSubagentEvent
}

func newNativeReplayCall(row *store.SessionSubagent) *nativeReplayCall {
	// A resumed task runs in the background even after its launch frame is trimmed.
	call := &nativeReplayCall{resumeSeq: row.NativeResumeSeq, background: row.NativeResumeSeq > 0}
	if row.Status == store.SubagentStatusInterrupted {
		call.interruptedAt = row.SettledAt
	}
	return call
}

// A crash may leave an interruption in storage after the next active frame
// committed. Do not collect even usage until that new run appears.
func (c *nativeReplayCall) accepts(ev *NativeSubagentEvent) bool {
	if c.interruptedAt == nil {
		return ev.sequence >= c.resumeSeq
	}
	return ev.sequence > c.resumeSeq && ev.At.After(*c.interruptedAt) &&
		(len(c.tasks) > 0 || nativeTaskActive(ev.Task))
}

func (s *subagentService) recoverNativeResultPage(
	ctx context.Context, since time.Time, after store.NativeReplayCursor,
) ([]store.SessionSubagent, error) {
	rows, err := s.store.ListNativeReplayCandidates(ctx, since, after, nativeTaskReplayRowPage)
	if err != nil {
		return nil, err
	}
	for _, group := range groupNativeReplayRows(rows, false) {
		err := s.replayNativeResults(ctx, group)
		s.recoveryResult(ctx, group[0].ParentSessionID, "native_result", err)
	}
	return rows, nil
}

func (s *subagentService) recoverNativeRows(ctx context.Context) error {
	s.recoveryResult(ctx, "", "native_results", s.recoverNativeResults(ctx))
	native, err := s.store.ListUnfinalizedNative(ctx)
	if err != nil {
		return err
	}
	for _, turn := range groupNativeReplayRows(native, true) {
		s.recoveryResult(ctx, turn[0].ParentTurnID, "native_interrupted", s.recoverNative(ctx, turn))
	}
	return nil
}

// The caller holds the parent lock. Keep per-row errors isolated and defer
// interruption until all evidence for the turn has been applied.
func (s *subagentService) applyNativeReplay(
	ctx context.Context, rows []store.SessionSubagent, calls map[string]*nativeReplayCall,
) ([]store.SessionSubagent, error) {
	var unfinished []store.SessionSubagent
	var errs []error
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		call := calls[row.ProviderToolCallID]
		if store.IsSubagentStatusTerminal(row.Status) && len(call.tasks) == 0 {
			continue
		}
		interrupt, err := s.replayNativeRow(ctx, row, call)
		if err != nil {
			errs = append(errs, fmt.Errorf("session: replay native row %s: %w", row.ID, err))
		} else if interrupt {
			unfinished = append(unfinished, row)
		}
	}
	return unfinished, errors.Join(errs...)
}

func (s *subagentService) replayNativeRow(
	ctx context.Context, listed store.SessionSubagent, call *nativeReplayCall,
) (bool, error) {
	current, err := s.readNativeOwner(ctx, listed.WorkspaceID, listed.ID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !sameNativeReplayRow(&current, &listed) {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := s.replayNativeCall(ctx, &current, call); err != nil {
		return false, err
	}
	// Only this projection could have resumed the row under the parent lock.
	return current.ParentTurnID == listed.ParentTurnID && !store.IsSubagentStatusTerminal(current.Status), nil
}

// Retry just this row once under the parent lock. A missing owner is final,
// and a successful retry still has to match the listing before projection.
func (s *subagentService) readNativeOwner(ctx context.Context, workspace, id string) (store.SessionSubagent, error) {
	row, err := s.store.GetSubagent(ctx, workspace, id)
	if err == nil || errors.Is(err, store.ErrSubagentNotFound) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return row, err
	}
	if canceled := ctx.Err(); canceled != nil {
		return row, errors.Join(err, canceled)
	}
	row, retryErr := s.store.GetSubagent(ctx, workspace, id)
	if retryErr != nil && !errors.Is(retryErr, store.ErrSubagentNotFound) {
		return row, errors.Join(err, retryErr)
	}
	return row, retryErr
}
