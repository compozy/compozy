package delegation

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/store"
)

// Cancel commits before the caller disposes a wake. It never waits for a transfer.
func (s *Source) Cancel(ctx context.Context, id, reason string) error {
	original, err := s.DB.AttachedDelegation(ctx, id)
	if err != nil {
		return err
	}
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
		err = s.DB.SaveSourceDelegation(ctx, &row, &next, facts(func(f *RemoteFacts) { f.Stop = "requested" }))
		if !errors.Is(err, store.ErrDelegationConflict) {
			return err
		}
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
		if err != nil || reply.Refusal != "" || reply.State == nil || reply.State.ID != e.row.DelegationID ||
			!stopped(reply.State) {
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
	if next.CancelRequestedAt != "" {
		answer, err := s.Client.Send(ctx, next.ComputerID, cancelOp, &Call{ID: next.DelegationID}, "")
		if err != nil {
			if next.Attached == 0 {
				return err
			}
			return s.recordContact(ctx, e, err)
		}
		if answer.State == nil || answer.State.ID != next.DelegationID || !stopped(answer.State) {
			return nil
		}
		if next.Attached == 1 {
			if answer.State.Phase == settled {
				return s.apply(ctx, e, answer.State)
			}
			return s.finish(ctx, e, store.SubagentStatusCanceled, "")
		}
	}
	if e.pending() {
		return nil
	}
	next.Phase = closed
	return s.save(ctx, e, &next, nil)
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

func (s *Source) Run(ctx context.Context, logger *slog.Logger) {
	var wg sync.WaitGroup
	defer wg.Wait()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		rows, err := s.DB.SourceDelegations(ctx)
		if err != nil {
			logger.WarnContext(ctx, "Cannot read source delegations", "error", err)
		}
		groups := map[string][]store.SourceDelegation{}
		for i := range rows {
			r := &rows[i]
			if r.Attached == 1 && r.Phase == running && r.CancelRequestedAt == "" {
				groups[r.ComputerID] = append(groups[r.ComputerID], *r)
			}
			if r.Attached == 1 && (r.Phase == returning || r.Phase == running && r.CancelRequestedAt == "") {
				e, err := loadSend(*r)
				if err != nil || !e.pending() {
					continue
				}
			}
			s.launch(&wg, "dispatch/"+r.DelegationID, func() error { return s.dispatch(ctx, r.DelegationID) }, logger)
		}
		for target, batch := range groups {
			s.launch(&wg, "follow/"+target, func() error {
				var result error
				for len(batch) > 0 {
					n := min(256, len(batch))
					result = errors.Join(result, s.Follow(ctx, target, batch[:n]))
					batch = batch[n:]
				}
				return result
			}, logger)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Source) launch(wg *sync.WaitGroup, key string, work func() error, logger *slog.Logger) {
	if _, busy := s.workers.LoadOrStore(key, true); busy {
		return
	}
	wg.Go(func() {
		defer s.workers.Delete(key)
		if err := work(); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, computers.ErrOffline) {
			logger.Warn("Cannot advance a remote subagent", "worker", key, "error", err)
		}
	})
}
