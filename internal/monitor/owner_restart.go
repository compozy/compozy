package monitor

import (
	"context"
	"errors"
	"log/slog"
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
			failures = append(failures, err)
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
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

type interruptionReporter interface {
	ReportMonitorInterruption(context.Context, string, string, string) error
}

func (s *Service) reportInterruption(ctx context.Context, mon Monitor) {
	reporter, ok := s.owners.(interruptionReporter)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	if err := reporter.ReportMonitorInterruption(ctx, mon.SessionID, mon.ID, mon.Reason); err != nil {
		s.logger.Log(
			ctx,
			slog.LevelWarn,
			"monitor.notice_failed",
			"monitor_id",
			mon.ID,
			"session_id",
			mon.SessionID,
			"reason",
			mon.Reason,
		)
	}
}

// OwnerTurnEnded releases refused outcomes to normal history retention.
func (s *Service) OwnerTurnEnded(ctx context.Context, id string) {
	s.mu.Lock()
	var released []*entry
	for _, item := range s.sessions[id] {
		if item.awaitingTurn {
			item.awaitingTurn = false
			released = append(released, item)
		}
	}
	s.mu.Unlock()
	for _, item := range released {
		s.mu.Lock()
		record := s.decideLocked(item)
		s.mu.Unlock()
		if err := s.persistDecisionWithin(ctx, item, record, 1); err != nil {
			s.logger.Log(ctx, slog.LevelDebug, "monitor.retention_pending", "monitor_id", record.Monitor.ID)
		}
	}
}
