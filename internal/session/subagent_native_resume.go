package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func nativeTaskActive(task *NativeSubagentTask) bool {
	return task != nil && (task.Kind == acp.NativeTaskKindSpawn ||
		task.Kind == acp.NativeTaskKindProgress ||
		task.Kind == acp.NativeTaskKindState && task.Status == acp.NativeTaskStatusRunning)
}

// The prior run still owns its counters after an anonymous resume.
type nativeAnonymousResume struct {
	sequence int64
	at       time.Time
	priorRun string
}

func (call nativeCall) acceptsResumedTask(row *store.SessionSubagent, ev *NativeSubagentEvent) bool {
	resume := call.anonymous
	// A later binding advances the replay boundary within this same resume.
	if resume == nil || resume.sequence > row.NativeResumeSeq || call.turnID != row.ParentTurnID {
		_, terminal := nativeTaskOutcome(ev.Task)
		return !terminal || row.NativeResumeSeq == 0 ||
			ev.sequence > row.NativeResumeSeq && (row.NativeRunID() == "" || ev.Task.RunID == row.NativeRunID())
	}
	if ev.sequence <= row.NativeResumeSeq || ev.At.Before(resume.at) {
		return false
	}
	// Only a successfully recorded newer activity can give this lifecycle
	// a name. A delayed notification cannot claim the run or its counters.
	run := row.NativeRunID()
	if nativeTaskActive(ev.Task) {
		return ev.Task.RunID == "" || (ev.Task.RunID > resume.priorRun && ev.Task.RunID >= run)
	}
	if run == resume.priorRun {
		return ev.Task.RunID == ""
	}
	return ev.Task.RunID == run
}

func (s *subagentService) resumeNativeTask(
	ctx context.Context,
	row *store.SessionSubagent,
	ev NativeSubagentEvent,
) (*store.SessionSubagent, bool, error) {
	if !nativeTaskActive(ev.Task) || !store.IsSubagentStatusTerminal(row.Status) {
		return row, false, nil
	}
	if row.ParentTurnID != ev.ParentTurnID {
		snap, err := s.runtime.Snapshot(ctx, row.ParentSessionID)
		if err != nil {
			return row, false, err
		}
		if !snap.Active || snap.TurnID != ev.ParentTurnID {
			return row, false, nil
		}
	}
	at := ev.At
	if at.IsZero() {
		at = s.now().UTC()
	}
	updated, changed, err := s.store.ResumeNativeSubagent(ctx, row.ID, ev.ParentTurnID, ev.Task.RunID, ev.sequence, at)
	if err != nil {
		return row, false, err
	}
	if changed {
		s.publish(ctx, &updated)
		s.runtime.PublishParent(ctx, row.ParentSessionID)
	}
	return &updated, changed, nil
}

func (c *nativeReplayCall) observe(ev NativeSubagentEvent) {
	if !c.accepts(&ev) {
		return
	}
	if ev.Task == nil {
		c.background = c.background || ev.Background
		if ev.Status == store.SubagentStatusCompleted || ev.Status == store.SubagentStatusFailed {
			c.result = &ev
		}
		return
	}
	if ev.Task.RunID != "" && ev.Task.RunID < c.runFloor {
		return
	}
	if ev.Task.Background != nil && *ev.Task.Background {
		c.background = true
	}
	active := nativeTaskActive(ev.Task)
	if active {
		if !ev.At.IsZero() && !c.terminalAt.IsZero() && !ev.At.After(c.terminalAt) {
			return
		}
		ev.Task = c.retainNativeRunUsage(ev, c.tasks)
		c.observeActivity(&ev)
		c.tasks = c.tasks[:0]
		c.terminalAt = time.Time{}
	}
	_, terminal := nativeTaskOutcome(ev.Task)
	if terminal && ev.At.After(c.terminalAt) {
		c.terminalAt = ev.At
	}
	if terminal || active {
		c.runFloor = max(c.runFloor, ev.Task.RunID)
		c.retainTask(ev)
	}
}

// After a resume keep the first settlement and, at most, the first matching
// enrichment. Repeated notifications can raise usage without growing the buffer.
func (c *nativeReplayCall) retainTask(ev NativeSubagentEvent) {
	if c.interruption == nil || len(c.tasks) < 2 {
		c.tasks = append(c.tasks, ev)
		return
	}
	first := c.tasks[1].Task
	status, _ := nativeTaskOutcome(first)
	incoming, _ := nativeTaskOutcome(ev.Task)
	if len(c.tasks) == 2 && first.Summary == nil && ev.Task.Summary != nil && status == incoming {
		c.tasks = append(c.tasks, ev)
		return
	}
	if ev.Task.Usage != nil {
		last := &c.tasks[len(c.tasks)-1]
		last.Task = c.retainNativeRunUsage(*last, []NativeSubagentEvent{ev})
	}
}

// Keep a run's usage when replay compacts its earlier lifecycle edges.
func (c *nativeReplayCall) retainNativeRunUsage(
	ev NativeSubagentEvent,
	earlier []NativeSubagentEvent,
) *NativeSubagentTask {
	task := *ev.Task
	// Adjacent activity in the same turn uses the store's first-binding
	// rule. An anonymous update cannot replace an already identified run.
	var firstBinding bool
	if len(earlier) == 1 && earlier[0].ParentTurnID == ev.ParentTurnID && nativeTaskActive(earlier[0].Task) {
		prior := earlier[0].Task.RunID
		firstBinding = c.runFloor == "" && prior == ""
		if task.RunID == "" && prior != "" {
			task.RunID, task.Usage = prior, nil
		}
	}
	var peak acp.NativeTaskUsage
	if task.Usage != nil {
		peak = *task.Usage
	}
	for _, old := range earlier {
		if old.Task.Usage == nil || (!firstBinding && old.Task.RunID != task.RunID) ||
			(task.RunID == "" && old.ParentTurnID != ev.ParentTurnID) {
			continue
		}
		peak.TotalTokens = max(peak.TotalTokens, old.Task.Usage.TotalTokens)
		peak.ToolUses = max(peak.ToolUses, old.Task.Usage.ToolUses)
		task.Usage = &peak
	}
	return &task
}

func hasFinalNativeUsage(task *NativeSubagentTask) bool {
	_, terminal := nativeTaskOutcome(task)
	return terminal && task.Usage != nil
}

func (s *subagentService) recordInterruptedNativeUsage(
	ctx context.Context, row *store.SessionSubagent, ev *NativeSubagentEvent,
) error {
	if !hasFinalNativeUsage(ev.Task) || ev.sequence <= row.NativeResumeSeq {
		return nil
	}
	return s.recordNativeUsage(ctx, row, ev)
}

func (s *subagentService) recordNativeUsage(
	ctx context.Context, row *store.SessionSubagent, ev *NativeSubagentEvent,
) error {
	// An anonymous lifecycle can supply an answer without owning the named counters.
	if ev.Task.RunID == "" && row.NativeRunID() != "" {
		return nil
	}
	at := ev.At
	if at.IsZero() {
		at = s.now().UTC()
	}
	var usage *store.SubagentUsage
	if u := ev.Task.Usage; u != nil {
		usage = &store.SubagentUsage{TotalTokens: u.TotalTokens, ToolUses: u.ToolUses}
	}
	if nativeTaskActive(ev.Task) && row.Status == store.SubagentStatusRunning &&
		ev.Task.RunID > row.NativeRunID() && (usage == nil || row.NativeResumeSeq > 0) {
		// Commit the binding and its counters together. A restart must see
		// the identified frame as the boundary, even if it had no counters.
		updated, changed, err := s.store.BindNativeSubagentRun(
			ctx, row.ID, ev.ParentTurnID, ev.Task.RunID, ev.sequence, usage, at,
		)
		if err != nil {
			return err
		}
		if changed && (usage != nil || row.Usage != nil && updated.Usage == nil) {
			s.publish(ctx, &updated)
		}
		*row = updated
		return nil
	}
	if usage == nil {
		return nil
	}
	return s.saveNativeUsage(ctx, row, ev.Task.RunID, *usage, at)
}

func (s *subagentService) saveNativeUsage(
	ctx context.Context, row *store.SessionSubagent, runID string, usage store.SubagentUsage, at time.Time,
) error {
	updated, changed, err := s.store.UpdateSubagentUsage(ctx, row.ID, runID, usage, at)
	if err != nil {
		return err
	}
	*row = updated
	if changed {
		s.publish(ctx, &updated)
	}
	return nil
}
