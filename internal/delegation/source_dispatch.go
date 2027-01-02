package delegation

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (s *Source) Dispatch(ctx context.Context, id string) error {
	row, err := s.DB.AttachedDelegation(ctx, id)
	if err != nil {
		return err
	}
	return s.dispatch(ctx, row.DelegationID)
}

func (s *Source) dispatch(ctx context.Context, id string) error {
	unlock, err := s.locks.acquire(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	for ctx.Err() == nil {
		row, err := s.DB.SourceDelegation(ctx, id)
		if err != nil {
			return err
		}
		if row.Phase == closed {
			return nil
		}
		e, err := loadSend(row)
		if err != nil {
			return err
		}
		if err := s.retireAttempts(ctx, e); err != nil {
			return err
		}
		if row.Attached == 0 || row.CancelRequestedAt != "" && row.Phase != returning {
			return s.sendCancel(ctx, e)
		}
		again, err := s.dispatchPhase(ctx, e)
		if errors.Is(err, store.ErrDelegationConflict) {
			continue
		}
		if err != nil || !again {
			return err
		}
	}
	return ctx.Err()
}

func (s *Source) dispatchPhase(ctx context.Context, e *sendEntry) (bool, error) {
	switch e.row.Phase {
	case admitting:
		return true, s.admit(ctx, e)
	case sending:
		if err := s.transferAttempt(ctx, e); err != nil || e.row.Phase != starting {
			return true, err
		}
		return false, s.start(ctx, e)
	case starting:
		return false, s.resumeStart(ctx, e)
	case returning:
		return false, s.receive(ctx, e)
	case running:
		if e.pending() {
			return false, computers.ErrRequestFailed
		}
		return false, nil
	default:
		return false, errInvalid
	}
}

func (s *Source) admit(ctx context.Context, e *sendEntry) error {
	if err := s.refreshGrant(ctx, e); err != nil {
		return s.authorityFailure(ctx, e, err)
	}
	req := e.req.Wire
	req.Attempt = int(e.row.Attempt)
	if req.Choice == Automatic && e.transfer.Decision.Reason == computers.AllFull {
		req.Choice = AllFull
	}
	call := Call{ID: e.row.DelegationID, Admission: &Admission{Request: req, Grant: e.grant}}
	answer, err := s.Client.Send(ctx, e.row.ComputerID, admit, &call, "")
	if errors.Is(err, computers.ErrNotFound) {
		return s.reject(ctx, e, failure{code: removed}, false)
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e.transfer.Unanswered++
		if req.Choice != Named && e.transfer.Unanswered >= 2 {
			return s.reject(ctx, e, failure{code: string(computers.NoAnswer)}, true)
		}
		if persist := s.recordContact(ctx, e, err); persist != nil {
			return persist
		}
		return err
	}
	if answer.Refusal != "" {
		e.contact = timestamp(s.Now())
		return s.reject(ctx, e, failure{code: answer.Refusal, name: answer.Name}, false)
	}
	if answer.State == nil || answer.State.ID != call.ID {
		return errInvalid
	}
	next := e.row
	next.Phase = sending
	e.contact = timestamp(s.Now())
	return s.saveConnected(ctx, e, &next)
}

var errReachLost = errors.New("delegation: the parent can no longer use this computer")

func (s *Source) refreshGrant(ctx context.Context, e *sendEntry) error {
	if e.row.ComputerID == "" {
		return errDenied
	}
	g, parent, err := s.parentGrant(ctx, e.grant.SessionID)
	if errors.Is(err, errLocalOnly) {
		return errDenied
	}
	if err != nil {
		return err
	}
	// A replacement must inherit the reduced grant, even when the current computer is no longer reachable.
	if err := e.grant.narrow(&g); err != nil {
		return err
	}
	if !s.Reach(ctx, parent, e.row.ComputerID) {
		return errReachLost
	}
	return nil
}

func (s *Source) authorityFailure(ctx context.Context, e *sendEntry, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, errReachLost) {
		if e.req.Wire.Choice == Automatic && e.row.StartSentAt == "" {
			return s.reject(ctx, e, failure{code: notPermitted}, true)
		}
		err = errDenied
	}
	if !errors.Is(err, errDenied) && !errors.Is(err, session.ErrSessionNotFound) &&
		!errors.Is(err, session.ErrSubagentParentNotActive) &&
		!errors.Is(err, session.ErrSpawnLimitExceeded) {
		return err
	}
	if e.row.StartSentAt != "" {
		// Follow can read a reservation while the target commits the start.
		// Retain ownership until cancel serializes with that commit, even across a restart.
		next := e.row
		next.CancelReason = notPermitted
		if err := s.saveConnected(ctx, e, &next); err != nil {
			return err
		}
		return s.sendCancel(ctx, e)
	}
	e.attempts = append(e.attempts, attempt{e.row.ComputerID, notPermitted, true})
	return s.finish(ctx, e, store.SubagentStatusFailed, failure{code: notPermitted})
}

func (s *Source) transferAndCommit(ctx context.Context, e *sendEntry) error {
	if err := s.refreshGrant(ctx, e); err != nil {
		return s.authorityFailure(ctx, e, err)
	}
	if err := s.sendParts(ctx, e); err != nil {
		if ctx.Err() != nil || errors.Is(err, store.ErrDelegationConflict) {
			return err
		}
		if e.contact != "" {
			// An earlier part answered, but that does not prove that the computer is still connected.
			next := e.row
			next.LastContactAt, e.contact = e.contact, ""
			heard := facts(func(f *RemoteFacts) { f.LastContact = next.LastContactAt })
			if saved := s.save(ctx, e, &next, heard); saved != nil {
				return saved
			}
		}
		if errors.Is(err, errPeerUnavailable) && e.req.Wire.Choice == Named {
			return errors.Join(err, s.recordContact(ctx, e, err))
		}
		reason := failure{code: transferFailed}
		if r, ok := errors.AsType[*Refusal](err); ok {
			e.contact = timestamp(s.Now())
			reason = failure{code: r.Code, name: r.Name}
		}
		if large, ok := errors.AsType[*worktree.ErrCodeTooLarge](err); ok {
			reason = failure{code: tooLarge, large: large}
		}
		return s.reject(ctx, e, reason, true)
	}
	if err := s.refreshGrant(ctx, e); err != nil {
		return s.authorityFailure(ctx, e, err)
	}
	next := e.row
	next.StartSentAt = timestamp(s.Now())
	next.Phase = starting
	if e.contact != "" {
		next.LastContactAt = e.contact
	}
	return s.save(ctx, e, &next, facts(func(f *RemoteFacts) {
		f.Start = unknown
		if e.contact != "" {
			f.connectedAt(next.LastContactAt)
		}
	}))
}

// A saved intent does not prove that the target accepted a start.
func (s *Source) resumeStart(ctx context.Context, e *sendEntry) error {
	if e.row.CancelReason == notPermitted {
		return s.sendCancel(ctx, e)
	}
	id := e.row.DelegationID
	answer, err := s.Client.Send(ctx, e.row.ComputerID, follow, &Call{Cursors: map[string]int64{id: 0}}, "")
	if err != nil {
		return s.recordContact(ctx, e, err)
	}
	if answer.Refusal != "" {
		return errors.Join(errInvalid, s.recordContact(ctx, e, nil))
	}
	if len(answer.Changes) != 1 || answer.Changes[0].ID != id {
		return errInvalid
	}
	state := &answer.Changes[0]
	e.contact = timestamp(s.Now())
	// The target can retain a hook refusal after it removes the staged files.
	if state.Failure != nil && state.Failure.Code == spawnHookDenied &&
		(state.Phase == reserved || state.Phase == received || state.Phase == closed) {
		return s.reject(ctx, e, failure{code: spawnHookDenied}, state.Phase != closed)
	}
	if state.Phase != reserved && state.Phase != received {
		return s.apply(ctx, e, state)
	}
	if err := s.refreshGrant(ctx, e); err != nil {
		return s.authorityFailure(ctx, e, err)
	}
	next := e.row
	if err := s.saveConnected(ctx, e, &next); err != nil {
		return err
	}
	return s.start(ctx, e)
}

func (s *Source) sendStart(ctx context.Context, e *sendEntry) (Answer, error) {
	id := e.row.DelegationID
	sendCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	unlock, err := s.starts.acquire(sendCtx, id)
	if err != nil {
		return Answer{}, err
	}
	s.transfers.Store(id, cancel)
	defer s.transfers.Delete(id)
	current, err := s.DB.SourceDelegation(sendCtx, id)
	unlock()
	if err != nil {
		return Answer{}, err
	}
	if current.UpdatedAt != e.row.UpdatedAt || current.Attempt != e.row.Attempt ||
		current.ComputerID != e.row.ComputerID || current.Phase != starting ||
		current.Attached == 0 || current.CancelRequestedAt != "" {
		return Answer{}, store.ErrDelegationConflict
	}
	return s.Client.Send(sendCtx, current.ComputerID, start, &Call{ID: id, Grant: &e.grant}, "")
}

func (s *Source) start(ctx context.Context, e *sendEntry) error {
	if e.row.StartSentAt == "" {
		return errInvalid
	}
	answer, err := s.sendStart(ctx, e)
	if errors.Is(err, store.ErrDelegationConflict) || errors.Is(err, context.Canceled) {
		return err
	}
	if err != nil {
		return s.recordContact(ctx, e, err)
	}
	if answer.Refusal != "" {
		e.contact = timestamp(s.Now())
		return s.reject(ctx, e, failure{code: answer.Refusal, name: answer.Name}, true)
	}
	return s.apply(ctx, e, answer.State)
}

func (s *Source) reject(ctx context.Context, e *sendEntry, reason failure, pending bool) error {
	e.attempts = append(e.attempts, attempt{e.row.ComputerID, reason.code, pending})
	if e.req.Wire.Choice == Named || e.row.StartSentAt != "" {
		return s.finish(ctx, e, store.SubagentStatusFailed, reason)
	}
	d := e.transfer.Decision
	state := computers.CandidateState(reason.code)
	if pending || state != computers.AutomaticLimitReached || d.Reason == computers.AllFull {
		state = computers.NoAnswer
	}
	for {
		next, err := computers.RetryPlacement(d, state)
		if err != nil {
			return s.finish(ctx, e, store.SubagentStatusFailed, failure{code: noEligible})
		}
		if next.Chosen.ComputerID != computers.LocalID {
			return s.retarget(ctx, e, &next)
		}
		err = s.local(ctx, e, &next)
		if !errors.Is(err, session.ErrAutomaticLimit) {
			return err
		}
		d = next
		state = computers.AutomaticLimitReached
	}
}

func (s *Source) retarget(ctx context.Context, e *sendEntry, d *computers.PlacementDecision) error {
	next := e.row
	next.Attempt++
	next.ComputerID = string(d.Chosen.ComputerID)
	next.Phase = admitting
	e.transfer = transfer{Decision: *d, Files: e.transfer.Files}
	return s.save(ctx, e, &next, func(r *store.SessionSubagent) error { return place(r, &e.req, d) })
}

func (s *Source) local(ctx context.Context, e *sendEntry, d *computers.PlacementDecision) error {
	transferred := false
	next := e.row
	next.Attached = 0
	next.Phase = admitting
	if !e.pending() {
		next.Phase = closed
	}
	if d.Chosen.State == computers.Available {
		slot, err := s.Slots.ReserveSlot(
			session.SlotRequest{Owner: "local", RequestID: next.DelegationID, Attempt: int(next.Attempt) + 1},
			d.Chosen.Limit,
		)
		if err != nil {
			return err
		}
		ctx = session.WithSubagentSlot(ctx, slot, d.Chosen.Limit)
		defer func() {
			if transferred {
				return
			}
			if err := s.Slots.ReleaseSlot(slot.Owner, slot.ID); err != nil {
				slog.WarnContext(ctx, "Cannot release the local subagent slot",
					"delegation_id", next.DelegationID, "slot_id", slot.ID, "error", err)
			}
		}()
	}
	g := &e.grant
	req := session.SubagentRequest{
		Caller:         e.req.Local,
		Target:         e.req.Wire.Runtime,
		Isolation:      session.SubagentIsolationWorktree,
		BaseRef:        e.req.Wire.Head,
		PermissionMode: g.Level,
		Narrowing: &session.SubagentPermissionNarrowing{
			Tools: slices.Clone(
				g.Tools.Names,
			),
			Skills:     slices.Clone(g.Skills.Names),
			MCPServers: slices.Clone(g.MCPServers.Names),
		},
	}
	err := s.Roster.ScheduleLocal(ctx, req, e.row.SubagentID, func() (*store.SessionSubagent, error) {
		previous := e.transfer.Decision
		e.transfer.Decision = *d
		var saved *store.SessionSubagent
		err := s.save(ctx, e, &next, func(r *store.SessionSubagent) error {
			if r.Status != store.SubagentStatusQueued || r.RemoteJSON == "" || r.SettledAt != nil {
				return store.ErrDelegationConflict
			}
			if e.req.Wire.Pack.Requested {
				r.FileReturnJSON = `{"state":"pending"}`
			}
			saved = r
			return place(r, &e.req, d)
		})
		if err != nil {
			e.transfer.Decision = previous
			return nil, err
		}
		transferred = true
		return saved, nil
	})
	if err != nil && !transferred && !errors.Is(err, store.ErrDelegationConflict) && ctx.Err() == nil {
		slog.WarnContext(ctx, "Cannot admit the local subagent", "error", err, "subagent_id", e.row.SubagentID)
		e.attempts = append(e.attempts, attempt{Computer: string(computers.LocalID), Reason: err.Error()})
		return s.finish(ctx, e, store.SubagentStatusFailed, failure{code: noEligible})
	}
	return err
}

// Register before the reread so a concurrent stop either cancels the transfer or prevents it.
func (s *Source) transferAttempt(ctx context.Context, e *sendEntry) error {
	transferCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	id := e.row.DelegationID
	s.transfers.Store(id, cancel)
	defer s.transfers.Delete(id)
	current, err := s.DB.SourceDelegation(ctx, id)
	if err != nil {
		return err
	}
	if current.UpdatedAt != e.row.UpdatedAt || current.CancelRequestedAt != "" || current.Attached == 0 {
		return store.ErrDelegationConflict
	}
	err = s.transferAndCommit(transferCtx, e)
	if transferCtx.Err() != nil && ctx.Err() == nil {
		return store.ErrDelegationConflict
	}
	return err
}
