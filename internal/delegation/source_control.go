package delegation

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// Cancel commits before the caller disposes a wake. It never waits for a transfer.
func (s *Source) Cancel(ctx context.Context, id, reason string) error {
	original, err := s.DB.AttachedDelegation(ctx, id)
	if err != nil {
		return err
	}
	// Interrupt a send that already holds the admission lock. Transfers do not hold it.
	if original.Phase == starting {
		if value, ok := s.transfers.Load(original.DelegationID); ok {
			if cancel, ok := value.(context.CancelFunc); ok {
				cancel()
			}
		}
	}
	unlock, err := s.starts.acquire(ctx, original.DelegationID)
	if err != nil {
		return err
	}
	defer unlock()
	for ctx.Err() == nil {
		row, err := s.DB.SourceDelegation(ctx, original.DelegationID)
		if err != nil {
			return err
		}
		if row.Attached == 0 || row.Phase == closed || row.Phase == returning || row.CancelRequestedAt != "" {
			return nil
		}
		next := row
		next.CancelRequestedAt = timestamp(s.Now())
		next.UpdatedAt = next.CancelRequestedAt
		next.CancelReason = reason
		err = s.DB.SaveSourceDelegation(
			ctx,
			&row,
			&next,
			facts(func(f *RemoteFacts) { f.Stop = session.SubagentCancelRequested }),
		)
		if errors.Is(err, store.ErrDelegationConflict) {
			continue
		}
		if err != nil {
			return err
		}
		s.retry.clear("dispatch/" + row.DelegationID)
		value, ok := s.transfers.Load(row.DelegationID)
		if !ok {
			return nil
		}
		cancel, ok := value.(context.CancelFunc)
		if !ok {
			return errInvalid
		}
		cancel()
		return nil
	}
	return ctx.Err()
}

func (s *Source) retireAttempts(ctx context.Context, e *sendEntry) error {
	changed := false
	for i, a := range e.attempts {
		if !a.Pending {
			continue
		}
		reply, err := s.Client.Send(ctx, a.Computer, cancelOp, &Call{ID: e.row.DelegationID}, "")
		if !errors.Is(err, computers.ErrNotFound) &&
			(err != nil || reply.Refusal != "" || reply.State == nil ||
				reply.State.ID != e.row.DelegationID || !stopped(reply.State)) {
			continue
		}
		e.attempts[i].Pending = false
		changed = true
	}
	if !changed {
		return nil
	}
	next := e.row
	return s.save(ctx, e, &next, nil)
}

func stopped(state *State) bool { return state.Phase == settled || state.Phase == closed }

func (s *Source) sendCancel(ctx context.Context, e *sendEntry) error {
	next := e.row
	if next.CancelRequestedAt != "" || next.Phase == starting && next.CancelReason == notPermitted {
		answer, err := s.Client.Send(ctx, next.ComputerID, cancelOp, &Call{ID: next.DelegationID}, "")
		if err != nil {
			if next.Attached == 0 && errors.Is(err, computers.ErrNotFound) {
				if e.pending() {
					return err
				}
				next.Phase = closed
				return s.save(ctx, e, &next, nil)
			}
			if next.Attached == 0 {
				return err
			}
			return s.recordContact(ctx, e, err)
		}
		if answer.State == nil || answer.State.ID != next.DelegationID || !stopped(answer.State) {
			return computers.ErrRequestFailed
		}
		if next.Attached == 0 && answer.State.Phase == settled {
			if err := s.sendClose(ctx, e, []string{factsPart, bundlePart, filesPart}); err != nil {
				return err
			}
		}
		if next.Attached == 1 {
			return s.resolveCancel(ctx, e, answer.State)
		}
	}
	if e.pending() {
		return computers.ErrRequestFailed
	}
	next.Phase = closed
	return s.save(ctx, e, &next, nil)
}

func (s *Source) resolveCancel(ctx context.Context, e *sendEntry, state *State) error {
	if state.Phase == settled {
		return s.apply(ctx, e, state)
	}
	if e.row.CancelRequestedAt != "" {
		return s.finish(ctx, e, store.SubagentStatusCanceled, failure{})
	}
	code := notPermitted
	if state.Failure != nil && state.Failure.Code == spawnHookDenied {
		code = spawnHookDenied
	}
	return s.finish(ctx, e, store.SubagentStatusFailed, failure{code: code})
}

// Follow reads each cursor independently. Conditional updates fence obsolete pages.
func (s *Source) Follow(ctx context.Context, target string, rows []store.SourceDelegation) error {
	cursors := make(map[string]int64, len(rows))
	for i := range rows {
		r := &rows[i]
		if r.Attached == 1 && r.ComputerID == target && r.Phase == running {
			cursors[r.DelegationID] = r.Revision
		}
	}
	if len(cursors) == 0 {
		return nil
	}
	reply, sendErr := s.Client.Send(ctx, target, follow, &Call{Cursors: cursors}, "")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if reply.Refusal != "" {
		sendErr = errDenied
	}
	changes := make(map[string]State, len(reply.Changes))
	for _, st := range reply.Changes {
		if old, ok := changes[st.ID]; !ok || st.Revision > old.Revision {
			changes[st.ID] = st
		}
	}
	var failures error
	for i := range rows {
		r := &rows[i]
		if _, ok := cursors[r.DelegationID]; !ok {
			continue
		}
		state, changed := changes[r.DelegationID]
		e, err := loadSend(*r)
		if err == nil {
			if changed && sendErr == nil {
				err = s.apply(ctx, e, &state)
			} else {
				err = s.recordContact(ctx, e, sendErr)
			}
		}
		if err != nil && !errors.Is(err, store.ErrDelegationConflict) {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}

type page struct {
	ids    []string
	cancel context.CancelFunc
}

func (s *Source) Run(ctx context.Context, logger *slog.Logger) {
	pages := map[string]page{}
	var wg sync.WaitGroup
	defer wg.Wait()
	defer func() {
		for _, p := range pages {
			p.cancel()
		}
	}()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		if s.retry.ready("source-list", s.Now()) {
			rows, err := s.DB.SourceDelegations(ctx)
			s.retry.record(ctx, logger, "source-list", s.Now(), err)
			if err == nil {
				s.schedule(ctx, &wg, logger, pages, rows)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Source) schedule(
	ctx context.Context,
	wg *sync.WaitGroup,
	logger *slog.Logger,
	pages map[string]page,
	rows []store.SourceDelegation,
) {
	groups := map[string][]store.SourceDelegation{}
	for i := range rows {
		r := &rows[i]
		if r.Attached == 1 && r.Phase == running && r.CancelRequestedAt == "" {
			key := "read/" + r.DelegationID
			if !s.retry.ready(key, s.Now()) {
				continue
			}
			e, err := loadSend(*r)
			s.retry.record(ctx, logger, key, s.Now(), err)
			if err != nil {
				continue
			}
			groups[r.ComputerID] = append(groups[r.ComputerID], *r)
			if !e.pending() {
				continue
			}
		}
		s.launch(ctx, wg, "dispatch/"+r.DelegationID, func() error { return s.dispatch(ctx, r.DelegationID) }, logger)
	}
	s.followGroups(ctx, wg, logger, pages, groups)
}

func (s *Source) followGroups(
	ctx context.Context,
	wg *sync.WaitGroup,
	logger *slog.Logger,
	pages map[string]page,
	groups map[string][]store.SourceDelegation,
) {
	for target, p := range pages {
		ids := groupIDs(groups[target])
		if !slices.Equal(p.ids, ids) {
			p.cancel()
			delete(pages, target)
		}
	}
	for target, batch := range groups {
		key := "follow/" + target
		if _, busy := s.workers.Load(key); busy || !s.retry.ready(key, s.Now()) {
			continue
		}
		if previous, ok := pages[target]; ok {
			previous.cancel()
		}
		child, cancel := context.WithCancel(ctx)
		pages[target] = page{groupIDs(batch), cancel}
		s.launch(child, wg, key, func() error {
			var result error
			for len(batch) > 0 && child.Err() == nil {
				n := min(256, len(batch))
				result = errors.Join(result, s.Follow(child, target, batch[:n]))
				batch = batch[n:]
			}
			return result
		}, logger)
	}
}

func groupIDs(rows []store.SourceDelegation) []string {
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].DelegationID
	}
	return ids
}

func (s *Source) launch(ctx context.Context, wg *sync.WaitGroup, key string, work func() error, logger *slog.Logger) {
	if !s.retry.ready(key, s.Now()) {
		return
	}
	if _, busy := s.workers.LoadOrStore(key, true); busy {
		return
	}
	wg.Go(func() {
		defer s.workers.Delete(key)
		err := work()
		s.retry.record(ctx, logger, key, s.Now(), err)
	})
}
