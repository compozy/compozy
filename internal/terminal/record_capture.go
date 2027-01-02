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
			m.logger.Warn("terminal: cannot end runs before shutdown", "error", err)
			return
		}
		m.mu.RLock()
		items := make([]*session, 0, len(refs))
		for _, ref := range refs {
			key := terminalKey{workspaceID: ref.WorkspaceID, profileID: ref.ProfileID, id: ref.ID}
			item := m.terminals[key]
			if item == nil {
				item = m.unpublishedExecs[key]
			}
			if item != nil && item.info.Run == ref.Run {
				item.restartEnded.Store(true)
				items = append(items, item)
			}
		}
		m.mu.RUnlock()
		lastOutput := make(map[*session]time.Time, len(items))
		for _, item := range items {
			item.mu.RLock()
			lastOutput[item] = item.outputAt
			item.mu.RUnlock()
		}
		slices.SortFunc(items, func(a, b *session) int { return lastOutput[b].Compare(lastOutput[a]) })
		jobs := make(chan *session, len(items))
		for _, item := range items {
			jobs <- item
		}
		close(jobs)
		var workers sync.WaitGroup
		for range min(8, len(items)) {
			workers.Go(func() {
				for item := range jobs {
					if ctx.Err() != nil {
						return
					}
					tail, ok := item.outputTail(ctx)
					if !ok || ctx.Err() != nil {
						continue
					}
					if err := m.records.SaveTerminalOutputTail(
						ctx,
						item.Info().ref(),
						tail,
					); err != nil {
						m.logger.Warn("terminal: cannot save output", "terminal_id", item.info.ID, "error", err)
					}
				}
			})
		}
		workers.Wait()
	})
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
