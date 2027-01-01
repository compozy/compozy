package monitor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// CaptureOwners runs before session stop clears the live route.
func (s *Service) CaptureOwners(ctx context.Context) error {
	if s.owners == nil || s.store == nil {
		return nil
	}
	s.mu.Lock()
	var ids []string
	for id, bucket := range s.sessions {
		for _, item := range bucket {
			if item.occupies() && !item.recovering {
				ids = append(ids, id)
				break
			}
		}
	}
	s.mu.Unlock()
	var failures []error
	for _, id := range ids {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		binding, err := s.owners.Binding(ctx, id)
		if errors.Is(err, ErrSessionGone) {
			continue
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("monitor: capture owner %q: %w", id, err))
			continue
		}
		s.mu.Lock()
		var changed []*entry
		for _, item := range s.sessions[id] {
			if item.occupies() && !item.recovering && item.binding != binding {
				item.binding = binding
				changed = append(changed, item)
			}
		}
		s.mu.Unlock()
		for _, item := range changed {
			s.mu.Lock()
			record := s.decideLocked(item)
			s.mu.Unlock()
			if err := s.persistDecisionWithin(ctx, item, record, 1); err != nil {
				failures = append(failures, fmt.Errorf("monitor: save binding for %q: %w", record.Monitor.ID, err))
			}
		}
	}
	return errors.Join(failures...)
}

type interruptionReporter interface {
	ReportMonitorInterruption(context.Context, string, string, string) error
}

func (s *Service) reportInterruption(ctx context.Context, item *entry, mon Monitor) {
	if s.tryInterruption(ctx, item, mon) {
		return
	}
	s.wg.Go(func() {
		ticker := time.NewTicker(durableRetryInterval)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				if s.tryInterruption(s.ctx, item, mon) {
					return
				}
			}
		}
	})
}

func (s *Service) tryInterruption(ctx context.Context, item *entry, mon Monitor) bool {
	s.mu.Lock()
	pending := item.noticePending && s.sessions[mon.SessionID][mon.ID] == item
	s.mu.Unlock()
	if !pending {
		return true
	}
	var err error
	if reporter, ok := s.owners.(interruptionReporter); ok {
		attempt, cancel := context.WithTimeout(ctx, storeTimeout)
		err = reporter.ReportMonitorInterruption(attempt, mon.SessionID, mon.ID, mon.Reason)
		cancel()
	}
	gone := errors.Is(err, ErrSessionGone)
	if err != nil && !gone {
		s.logger.Log(ctx, slog.LevelWarn, "monitor.notice_failed", "monitor_id", mon.ID, "session_id", mon.SessionID)
		return false
	}
	s.mu.Lock()
	item.noticePending = false
	if !item.awaitingTurn || (!item.turnEnded && !gone) {
		s.mu.Unlock()
		return true
	}
	item.awaitingTurn = false
	record := s.decideLocked(item)
	s.mu.Unlock()
	s.writeDecision(item, record, saveRetries)
	return true
}

// OwnerTurnEnded releases refused outcomes to normal history retention.
func (s *Service) OwnerTurnEnded(ctx context.Context, id string) {
	s.mu.Lock()
	var changed []*entry
	for _, item := range s.sessions[id] {
		if !item.awaitingTurn || item.turnEnded {
			continue
		}
		item.turnEnded = true
		item.awaitingTurn = item.noticePending
		changed = append(changed, item)
	}
	s.mu.Unlock()
	for _, item := range changed {
		s.mu.Lock()
		record := s.decideLocked(item)
		s.mu.Unlock()
		if err := s.persistDecisionWithin(ctx, item, record, 1); err != nil {
			s.logger.Log(ctx, slog.LevelDebug, "monitor.retention_pending", "monitor_id", record.Monitor.ID)
		}
	}
}
