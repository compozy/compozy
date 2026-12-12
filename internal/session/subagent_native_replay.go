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
	resumeSeq       int64
	interruption    *nativeReplayInterruption
	terminalAt      time.Time
	background      bool
	runFloor        string
	resumeRunID     string
	anonymousResume bool
	resumeTurn      string
	settledAt       *time.Time
	result          *NativeSubagentEvent
	tasks           []NativeSubagentEvent
}

// A terminal report can commit after the interruption but before its usage
// reaches the roster. Keep only the counters, separate from any later resume.
type nativeReplayInterruption struct {
	turn, run  string
	usage      store.SubagentUsage
	reportedAt time.Time
}

func newNativeReplayCall(row *store.SessionSubagent) *nativeReplayCall {
	// A resumed task runs in the background even after its launch frame is trimmed.
	call := &nativeReplayCall{
		resumeSeq: row.NativeResumeSeq, background: row.NativeResumeSeq > 0, runFloor: row.NativeRunID(),
		resumeTurn: row.ParentTurnID, settledAt: row.SettledAt,
	}
	if row.Status == store.SubagentStatusInterrupted {
		call.interruption = &nativeReplayInterruption{turn: row.ParentTurnID, run: row.NativeRunID()}
	}
	return call
}

func (c *nativeReplayCall) accepts(ev *NativeSubagentEvent) bool {
	if ev.sequence < c.resumeSeq {
		return false
	}
	if stop := c.interruption; stop != nil {
		if c.settledAt == nil || ev.sequence == c.resumeSeq || ev.Task == nil {
			return false
		}
		// A final report can be stamped before interruption and committed after it.
		if len(c.tasks) == 0 && !nativeTaskActive(ev.Task) {
			stop.observeUsage(ev)
			return false
		}
		if !ev.At.After(*c.settledAt) {
			return false
		}
	}
	if c.anonymousResume && len(c.tasks) == 1 && nativeTaskActive(ev.Task) {
		return c.acceptsAnonymousActivity(ev)
	}
	if _, terminal := nativeTaskOutcome(ev.Task); !terminal {
		return true
	}
	return c.matchesTerminal(ev)
}

// Reject delayed activity before it can replace the anonymous frame or
// contribute usage. A projected replacement starts at its own named frame.
func (c *nativeReplayCall) acceptsAnonymousActivity(ev *NativeSubagentEvent) bool {
	active := &c.tasks[0]
	if c.settledAt != nil && !active.At.After(*c.settledAt) && ev.At.After(*c.settledAt) {
		// The stored settlement separates two lifecycles even if its event was trimmed.
		return true
	}
	return ev.ParentTurnID == active.ParentTurnID && ev.sequence > active.sequence &&
		!ev.At.Before(active.At) && (ev.Task.RunID == "" || ev.Task.RunID > c.runFloor)
}

// A named accounting floor survives an anonymous resume. Only retained
// activity can establish that this lifecycle expects an anonymous answer.
func (c *nativeReplayCall) observeActivity(ev *NativeSubagentEvent) {
	c.resumeRunID = c.compactedResumeRunID(ev)
	if ev.Task.RunID != "" || c.runFloor == "" {
		c.anonymousResume = false
		return
	}
	continued := c.anonymousResume && len(c.tasks) == 1 && c.tasks[0].ParentTurnID == ev.ParentTurnID
	c.anonymousResume = continued ||
		(c.resumeSeq > 0 && ev.sequence == c.resumeSeq && ev.ParentTurnID == c.resumeTurn) ||
		(c.settledAt != nil && ev.At.After(*c.settledAt))
}

// Resume an unbound row anonymously when the retained activity started that
// way. The later ID binds through recordNativeUsage, preserving stored peaks.
// A direct named resume or a replacement run starts its own counters.
func (c *nativeReplayCall) compactedResumeRunID(ev *NativeSubagentEvent) string {
	run := ev.Task.RunID
	if run == "" || c.settledAt == nil || len(c.tasks) != 1 || !ev.At.After(*c.settledAt) {
		return run
	}
	prior := &c.tasks[0]
	if !nativeTaskActive(prior.Task) || prior.ParentTurnID != ev.ParentTurnID ||
		prior.sequence <= c.resumeSeq || !prior.At.After(*c.settledAt) {
		return run
	}
	if c.runFloor == "" || prior.Task.RunID == run {
		return c.resumeRunID
	}
	return run
}

func (c *nativeReplayCall) matchesTerminal(ev *NativeSubagentEvent) bool {
	if c.resumeSeq > 0 && ev.sequence == c.resumeSeq {
		return false
	}
	if c.interruption == nil && c.resumeSeq == 0 && !c.anonymousResume {
		return true
	}
	if len(c.tasks) > 0 && nativeTaskActive(c.tasks[0].Task) {
		active := &c.tasks[0]
		if ev.ParentTurnID != active.ParentTurnID || ev.sequence <= active.sequence || ev.At.Before(active.At) {
			return false
		}
		if c.anonymousResume {
			return ev.Task.RunID == ""
		}
	}
	// When activity is trimmed the persisted run remains the only proof.
	return c.runFloor == "" || ev.Task.RunID == c.runFloor
}

func (stop *nativeReplayInterruption) observeUsage(ev *NativeSubagentEvent) {
	if !hasFinalNativeUsage(ev.Task) ||
		ev.ParentTurnID != stop.turn || stop.run == "" || ev.Task.RunID != stop.run {
		return
	}
	stop.usage.TotalTokens = max(stop.usage.TotalTokens, ev.Task.Usage.TotalTokens)
	stop.usage.ToolUses = max(stop.usage.ToolUses, ev.Task.Usage.ToolUses)
	if ev.At.After(stop.reportedAt) {
		stop.reportedAt = ev.At
	}
}

func (c *nativeReplayCall) hasFinalUsage() bool {
	return c.interruption != nil && !c.interruption.reportedAt.IsZero()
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
	for i := range rows {
		row := &rows[i]
		if ctx.Err() != nil {
			break
		}
		call := calls[row.ProviderToolCallID]
		if store.IsSubagentStatusTerminal(row.Status) && len(call.tasks) == 0 && !call.hasFinalUsage() {
			continue
		}
		interrupt, err := s.replayNativeRow(ctx, row, call)
		if err != nil {
			errs = append(errs, fmt.Errorf("session: replay native row %s: %w", row.ID, err))
		} else if interrupt {
			unfinished = append(unfinished, *row)
		}
	}
	return unfinished, errors.Join(errs...)
}

func (s *subagentService) replayNativeRow(
	ctx context.Context, listed *store.SessionSubagent, call *nativeReplayCall,
) (bool, error) {
	current, err := s.readNativeOwner(ctx, listed.WorkspaceID, listed.ID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !sameNativeReplayRow(&current, listed) {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// Anonymous and same-run resumes inherit the interrupted run's final totals.
	if stop := call.interruption; call.hasFinalUsage() && (call.resumeRunID == "" || call.resumeRunID == stop.run) {
		if err := s.saveNativeUsage(ctx, &current, stop.run, stop.usage, stop.reportedAt); err != nil {
			return false, err
		}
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
