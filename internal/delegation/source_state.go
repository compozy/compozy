package delegation

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type RemoteFacts struct {
	Failure          *hooks.SubagentFailurePayload    `json:"failure,omitempty"`
	Code             *hooks.SubagentCodeReturnPayload `json:"code_return,omitempty"`
	Tree             *store.SubagentWorktreeState     `json:"worktree,omitempty"`
	ComputerID       string                           `json:"computer_id"`
	Name             string                           `json:"name"`
	SessionID        string                           `json:"session_id,omitempty"`
	WorkspaceID      string                           `json:"workspace_id,omitempty"`
	Start            string                           `json:"start,omitempty"`
	Connection       string                           `json:"connection"`
	Stop             string                           `json:"stop,omitempty"`
	WaitingFor       string                           `json:"waiting_for,omitempty"`
	AccountLabel     string                           `json:"account_label,omitempty"`
	AbsentSkills     []string                         `json:"absent_skills,omitempty"`
	AbsentMCPServers []string                         `json:"absent_mcp_servers,omitempty"`
	LastContact      string                           `json:"last_contact_at"`
	Uncommitted      int                              `json:"uncommitted_files"`
}

func (f *RemoteFacts) connectedAt(at string) {
	f.Connection = connected
	f.LastContact = at
}

func place(row *store.SessionSubagent, req *sourceRequest, d *computers.PlacementDecision) error {
	local := d.Local()
	p := store.ComputerPlacement{
		Reason:         string(d.Reason),
		Cause:          d.Cause(),
		Occupied:       local.Occupied,
		Limit:          local.Limit,
		StartingCommit: req.Wire.Head,
		Computer:       d.Chosen.Name,
	}
	var err error
	row.PlacementJSON, err = encode(&p)
	if err != nil {
		return err
	}
	row.RemoteJSON = ""
	if d.Chosen.ComputerID != computers.LocalID {
		row.RemoteJSON, err = encode(
			&RemoteFacts{
				ComputerID: string(d.Chosen.ComputerID), Start: filePending,
				Name:        d.Chosen.Name,
				Uncommitted: req.Dirty,
				Connection:  connected,
				LastContact: timestamp(row.CreatedAt),
			},
		)
	}
	return err
}

func facts(change func(*RemoteFacts)) func(*store.SessionSubagent) error {
	return func(r *store.SessionSubagent) error {
		var f RemoteFacts
		if err := decode(r.RemoteJSON, &f); err != nil {
			return err
		}
		change(&f)
		var err error
		r.RemoteJSON, err = encode(&f)
		return err
	}
}

func (s *Source) save(
	ctx context.Context,
	e *sendEntry,
	next *store.SourceDelegation,
	apply func(*store.SessionSubagent) error,
) error {
	var err error
	next.UpdatedAt = timestamp(s.Now())
	next.BundleJSON, err = encode(&e.transfer)
	if err != nil {
		return err
	}
	next.AttemptsJSON, err = encode(e.attempts)
	if err != nil {
		return err
	}
	next.GrantJSON, err = encode(&e.grant)
	if err != nil {
		return err
	}
	var changed *store.SessionSubagent
	var alreadySettled bool
	if apply != nil && e.transfer.Decision.Chosen.ComputerID != computers.LocalID && s.Roster != nil {
		update := apply
		apply = func(row *store.SessionSubagent) error {
			changed = row
			alreadySettled = row.SettledAt != nil
			return update(row)
		}
	}
	if err := s.DB.SaveSourceDelegation(ctx, &e.row, next, apply); err != nil {
		return err
	}
	e.row = *next
	if changed != nil && alreadySettled {
		s.Roster.RemoteUpdated(ctx, changed)
	} else if changed != nil {
		s.Roster.RemoteChanged(ctx, changed)
	}
	return nil
}

func (s *Source) finish(ctx context.Context, e *sendEntry, status string, reason failure) error {
	now := s.Now().UTC()
	next := e.row
	// A local failure cannot establish contact. Only a verified reply supplies this time.
	if e.contact != "" {
		next.LastContactAt = e.contact
	}
	next.Phase = closed
	if e.pending() {
		next.Attached = 0
		next.Phase = admitting
	}
	return s.save(ctx, e, &next, func(r *store.SessionSubagent) error {
		r.Status = status
		r.SettledAt = &now
		r.WorkState = store.SubagentWorkStateResultAvailable
		if r.Delivery == store.SubagentDeliveryNone {
			r.Delivery = store.SubagentDeliveryPending
		}
		if files := session.SubagentFileReturn(r); files != nil && files.State == filePending {
			r.FileReturnJSON = `{"state":"failed"}`
		}
		return facts(func(f *RemoteFacts) {
			if f.Code != nil && f.Code.State == filePending {
				f.Code.State = fileFailed
			}
			reason.record(r, f)
			if e.contact != "" {
				f.connectedAt(next.LastContactAt)
			}
			if reason.code == removed {
				f.Connection = removed
			}
			if status == store.SubagentStatusCanceled {
				f.Stop = confirmed
			}
			f.WaitingFor = ""
		})(r)
	})
}

func (e *sendEntry) pending() bool {
	for _, a := range e.attempts {
		if a.Pending {
			return true
		}
	}
	return false
}

func (s *Source) apply(ctx context.Context, e *sendEntry, state *State) error {
	if state == nil || state.ID != e.row.DelegationID || e.row.Attached == 0 {
		return errInvalid
	}
	now := s.Now().UTC()
	e.contact = timestamp(now)
	if state.Phase == "missing" {
		return s.finish(ctx, e, store.SubagentStatusInterrupted, failure{code: missingRecord})
	}
	if state.Revision <= e.row.Revision {
		next := e.row
		return s.saveConnected(ctx, e, &next)
	}
	if state.Phase == closed {
		return s.finish(ctx, e, store.SubagentStatusCanceled, failure{})
	}
	if state.Phase != running && state.Phase != starting && state.Phase != settled {
		return errInvalid
	}
	next := e.row
	next.Revision = state.Revision
	next.LastContactAt = e.contact
	next.Phase = running
	if state.Phase == settled {
		next.Phase = returning
		var err error
		snapshot := *state
		if f := state.Failure; f != nil && f.Code == pathConflict {
			snapshot.Failure = failure{code: f.Code, name: f.Name, files: e.req.Wire.Pack.Files}.payload()
		}
		next.ReturnJSON, err = encode(&snapshot)
		if err != nil {
			return err
		}
	}
	return s.save(ctx, e, &next, func(r *store.SessionSubagent) error {
		r.Status = store.SubagentStatusRunning
		if state.Status == store.SubagentStatusWaiting {
			r.Status = state.Status
		}
		if r.StartedAt == nil {
			r.StartedAt = &now
		}
		return facts(func(f *RemoteFacts) {
			f.Start = confirmed
			f.connectedAt(next.LastContactAt)
			f.SessionID = state.SessionID
			f.WorkspaceID = state.WorkspaceID
			f.AccountLabel = state.AccountLabel
			f.AbsentSkills = state.AbsentSkills
			f.AbsentMCPServers = state.AbsentMCPServers
			f.WaitingFor = state.WaitingFor
			if state.Phase == settled {
				f.WaitingFor = ""
				f.Code = &hooks.SubagentCodeReturnPayload{State: filePending, Merge: unknown, BaseSHA: e.req.Wire.Head}
				if wantsFiles(&e.req.Wire.Pack) {
					r.FileReturnJSON = `{"state":"pending"}`
				}
			}
			if state.Status == store.SubagentStatusCanceled {
				f.Stop = confirmed
			}
		})(r)
	})
}

func (s *Source) recordContact(ctx context.Context, e *sendEntry, err error) error {
	if errors.Is(err, computers.ErrNotFound) {
		return s.finish(ctx, e, store.SubagentStatusInterrupted, failure{code: removed})
	}
	if errors.Is(err, store.ErrDelegationNotFound) {
		e.contact = timestamp(s.Now())
		return s.finish(ctx, e, store.SubagentStatusInterrupted, failure{code: missingRecord})
	}
	next := e.row
	if err == nil {
		e.contact = timestamp(s.Now())
		return s.saveConnected(ctx, e, &next)
	}
	return s.save(ctx, e, &next, facts(func(f *RemoteFacts) {
		f.LastContact = next.LastContactAt
		f.Connection = offline
	}))
}

func (s *Source) saveConnected(ctx context.Context, e *sendEntry, next *store.SourceDelegation) error {
	next.LastContactAt = e.contact
	return s.save(ctx, e, next, facts(func(f *RemoteFacts) { f.connectedAt(next.LastContactAt) }))
}
