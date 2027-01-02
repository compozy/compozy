package terminal

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

const savedTailBytes = 64 << 10

func (m *Service) RecoverRecords(ctx context.Context) error {
	return m.RecoverRecordsAt(ctx, time.Time{})
}

func (m *Service) RecoverRecordsAt(ctx context.Context, lost time.Time) error {
	if m.records == nil {
		return nil
	}
	if lost.IsZero() {
		lost = m.now()
	}
	if _, err := m.records.EndTerminalRuns(ctx, "", DaemonCrashed, lost); err != nil {
		return fmt.Errorf("terminal: end interrupted runs: %w", err)
	}
	m.pruneRecords(ctx)
	return nil
}

func (m *Service) pruneRecords(ctx context.Context) {
	if m.records == nil || m.stopping.Load() {
		return
	}
	deleted, err := m.records.PruneTerminalRecords(ctx, m.now().Add(-7*24*time.Hour))
	if err != nil {
		m.logger.Warn("terminal: cannot remove expired records", "error", err)
		return
	}
	for _, ref := range deleted {
		m.notifyRecordDeletion(ctx, ref)
	}
}

func (m *Service) notifyRecordDeletion(ctx context.Context, ref RunRef) {
	m.events.Notify(
		ctx,
		Event{
			Kind:        EventKindDeleted,
			Cause:       "closed",
			WorkspaceID: ref.WorkspaceID,
			ProfileID:   ref.ProfileID,
			TerminalID:  ref.ID,
			At:          m.now(),
		},
	)
}

// CaptureRestart first marks every lost run. A tail that misses the deadline stays not_saved.
func (m *Service) CaptureRestart(parent context.Context, reason EndReason) {
	if m.records == nil {
		return
	}
	m.captureOnce.Do(func() {
		m.stopping.Store(true)
		ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
		defer cancel()
		refs, err := m.records.EndTerminalRuns(ctx, m.instance, reason, m.now())
		if err != nil {
			m.logger.Warn("terminal: cannot end runs before shutdown", "reason", "end_runs_failed")
			return
		}
		m.mu.RLock()
		type capture struct {
			item       *session
			ref        RunRef
			lastOutput time.Time
		}
		items := make([]capture, 0, len(refs))
		var missing []RunRef
		for _, ref := range refs {
			key := terminalKey{workspaceID: ref.WorkspaceID, profileID: ref.ProfileID, id: ref.ID}
			item := m.terminals[key]
			if item == nil {
				item = m.unpublishedExecs[key]
			}
			if item != nil && item.info.Run == ref.Run {
				item.restartEnded.Store(true)
				items = append(items, capture{item: item, ref: ref})
			} else {
				missing = append(missing, ref)
			}
		}
		m.mu.RUnlock()
		for _, ref := range missing {
			m.warnUnsavedTail(ref, "run_unavailable")
		}
		for i := range items {
			item := items[i].item
			item.mu.RLock()
			items[i].lastOutput = item.outputAt
			item.mu.RUnlock()
		}
		slices.SortFunc(items, func(a, b capture) int { return b.lastOutput.Compare(a.lastOutput) })
		jobs := make(chan capture, len(items))
		for _, item := range items {
			jobs <- item
		}
		close(jobs)
		var workers sync.WaitGroup
		for range min(8, len(items)) {
			workers.Go(func() {
				for job := range jobs {
					m.saveRestartTail(ctx, job.item, job.ref)
				}
			})
		}
		workers.Wait()
	})
}

func (m *Service) warnUnsavedTail(ref RunRef, reason string) {
	m.logger.Warn("terminal: output tail not saved", "terminal_id", ref.ID, "run", ref.Run, "reason", reason)
}

func (m *Service) saveRestartTail(ctx context.Context, item *session, ref RunRef) {
	if ctx.Err() != nil {
		m.warnUnsavedTail(ref, "capture_timeout")
		return
	}
	tail, ok := item.outputTail(ctx)
	switch {
	case ctx.Err() != nil:
		m.warnUnsavedTail(ref, "capture_timeout")
	case !ok:
		m.warnUnsavedTail(ref, "redaction_failed")
	default:
		if err := m.records.SaveTerminalOutputTail(ctx, ref, tail); err != nil {
			m.warnUnsavedTail(ref, "write_failed")
		}
	}
}

func (s *session) outputTail(ctx context.Context) (OutputTail, bool) {
	settings := s.settings(ctx)
	s.mu.RLock()
	cwd := s.activity.cwd
	if s.runsCommand || s.consumerOwned {
		cwd = ""
	}
	s.mu.RUnlock()
	if redact.String(cwd) != cwd {
		cwd = ""
	}
	if !settings.SaveOutput {
		return OutputTail{Off: true, Cwd: cwd}, true
	}
	bytes, seq := s.ring.Snapshot()
	tail, ok := filterOutputTail(bytes, func(v string) (string, error) { return redact.String(v), ctx.Err() })
	oldest, _ := s.ring.Bounds()
	tail.Clipped = tail.Clipped || oldest > s.ring.base
	tail.Seq, tail.Cwd = seq, cwd
	return tail, ok
}

func filterOutputTail(input []byte, filter func(string) (string, error)) (OutputTail, bool) {
	value, err := filter(string(input))
	if err != nil || redact.ContainsRegisteredSecret(value) {
		return OutputTail{}, false
	}
	clipped := len(value) > savedTailBytes
	if clipped {
		value = boundedTail(value, savedTailBytes)
	}
	return OutputTail{Bytes: []byte(value), Clipped: clipped}, true
}
