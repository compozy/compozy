package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// A native task can finish and resume in the same turn without a provider run
// ID. Track actual resumes for the lifetime of each unlocked recovery read.
// Progress and usage updates alone do not change which run owns a row.
type nativeReplay struct {
	service *subagentService
	resumed map[string]bool
}

func (s *subagentService) beginNativeReplay() *nativeReplay {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nativeReplays == nil {
		s.nativeReplays = make(map[*nativeReplay]struct{})
	}
	r := &nativeReplay{service: s, resumed: make(map[string]bool)}
	s.nativeReplays[r] = struct{}{}
	return r
}

func (r *nativeReplay) close() {
	r.service.mu.Lock()
	defer r.service.mu.Unlock()
	delete(r.service.nativeReplays, r)
}

// The parent lock serializes resumes with projection. A replay applying its
// own committed resume still owns that result, unlike any overlapping reader.
func (s *subagentService) noteNativeResume(id string, owner *nativeReplay) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for replay := range s.nativeReplays {
		if replay != owner {
			replay.resumed[id] = true
		}
	}
}

func (r *nativeReplay) resumedSinceList(id string) bool {
	r.service.mu.Lock()
	defer r.service.mu.Unlock()
	return r.resumed[id]
}

// Fence only resumes racing with this listing. A later listing already
// includes any completed resume and must recover that run on its own merits.
func (s *subagentService) recoverNativeResultPage(
	ctx context.Context, since time.Time, after store.NativeReplayCursor,
) ([]store.SessionSubagent, error) {
	replay := s.beginNativeReplay()
	defer replay.close()
	rows, err := s.store.ListNativeReplayCandidates(ctx, since, after, nativeTaskReplayRowPage)
	if err != nil {
		return nil, err
	}
	for _, group := range groupNativeReplayRows(rows, false) {
		err := replay.replayNativeResults(ctx, group)
		s.recoveryResult(ctx, group[0].ParentSessionID, "native_result", err)
	}
	return rows, nil
}

func (s *subagentService) recoverNativeRows(ctx context.Context) error {
	s.recoveryResult(ctx, "", "native_results", s.recoverNativeResults(ctx))
	replay := s.beginNativeReplay()
	defer replay.close()
	native, err := s.store.ListUnfinalizedNative(ctx)
	if err != nil {
		return err
	}
	for _, turn := range groupNativeReplayRows(native, true) {
		s.recoveryResult(ctx, turn[0].ParentTurnID, "native_interrupted", replay.recoverNative(ctx, turn))
	}
	return nil
}

// The caller holds the parent lock. Keep per-row errors isolated and defer
// interruption until all evidence for the turn has been applied.
func (r *nativeReplay) applyNativeReplay(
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
		interrupt, err := r.replayNativeRow(ctx, row, call)
		if err != nil {
			errs = append(errs, fmt.Errorf("session: replay native row %s: %w", row.ID, err))
		} else if interrupt {
			unfinished = append(unfinished, row)
		}
	}
	return unfinished, errors.Join(errs...)
}

func (r *nativeReplay) replayNativeRow(
	ctx context.Context, listed store.SessionSubagent, call *nativeReplayCall,
) (bool, error) {
	if r.resumedSinceList(listed.ID) {
		return false, nil
	}
	current, err := r.service.store.GetSubagent(ctx, listed.WorkspaceID, listed.ID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return false, nil
	}
	if err != nil || !sameNativeReplayRow(&current, &listed) {
		return false, err
	}
	if err := r.replayNativeCall(ctx, &current, call); err != nil {
		return false, err
	}
	return !store.IsSubagentStatusTerminal(current.Status) && sameNativeReplayRow(&current, &listed), nil
}
