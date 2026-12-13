package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type subagentProgress struct {
	sequence int64
	text     string
	count    int
}

func (s *subagentService) OnChildActivity(ctx context.Context, child, progress string) {
	row, err := s.store.GetSubagentByChild(ctx, child)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return
	}
	if err != nil {
		s.logError(ctx, "progress", err)
		return
	}
	if store.IsSubagentStatusTerminal(row.Status) {
		return
	}
	s.queueProgress(row.WorkspaceID, row.ParentSessionID, row.ID, progress, 0)
}

// queueProgress coalesces a subagent's progress lines into one write (and one
// published row, which bumps updated_at) per second. Terminal rows are skipped.
func (s *subagentService) queueProgress(workspaceID, parentID, id, progress string, sequence int64) {
	progress = subagentFirstLine(progress, 280)
	if progress == "" {
		return
	}
	s.mu.Lock()
	if pending := s.progress[id]; pending != nil {
		// Nested native events can arrive after newer task progress. Delegated
		// updates have no parent sequence and keep their arrival order.
		if sequence >= pending.sequence {
			pending.text, pending.sequence = progress, sequence
			pending.count++
		}
		s.mu.Unlock()
		return
	}
	pending := &subagentProgress{text: progress, sequence: sequence, count: 1}
	s.progress[id] = pending
	s.mu.Unlock()
	s.launch(func() {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
			s.mu.Lock()
			delete(s.progress, id)
			s.mu.Unlock()
			return
		case <-timer.C:
		}
		unlock := s.lock(parentID)
		defer unlock()
		s.mu.Lock()
		update := *pending
		delete(s.progress, id)
		s.mu.Unlock()
		latest, err := s.store.GetSubagent(s.ctx, workspaceID, id)
		if errors.Is(err, store.ErrSubagentNotFound) {
			return
		}
		if err != nil {
			s.logError(s.ctx, "progress", err)
			return
		}
		if store.IsSubagentStatusTerminal(latest.Status) || update.sequence < latest.NativeResumeSeq {
			return
		}
		if err := s.store.UpdateProgress(s.ctx, id, update.text, s.now().UTC()); err != nil {
			s.logError(s.ctx, "progress", err)
			return
		}
		s.logError(s.ctx, "progress_publish", s.publishID(s.ctx, workspaceID, id))
		if update.count > 1 {
			s.logger.DebugContext(s.ctx, "subagent.progress_coalesced", "subagent_id", id, "count", update.count)
		}
	})
}
