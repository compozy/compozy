package delegation

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (r *receipt) updateReturns(row *store.SessionSubagent) error {
	if r.Files != nil {
		raw, err := encode(r.Files)
		if err != nil {
			return err
		}
		row.FileReturnJSON = raw
	}
	return facts(func(f *RemoteFacts) {
		f.Code = r.Code
		if r.Lost == removed {
			f.Connection = removed
		}
		if r.Result.Output != nil {
			f.Tree = &r.Result.Output.Tree
		}
	})(row)
}

func (s *Source) settleReturn(ctx context.Context, e *sendEntry, r *receipt) error {
	retry := r.SettledAt != nil
	if !retry {
		now := s.Now().UTC()
		r.SettledAt = &now
	}
	r.setExpiry()
	r.Retry = false
	if retry {
		return s.writeReceipt(ctx, e, r, r.updateReturns)
	}
	limit := 60000
	if s.Roster != nil {
		var err error
		limit, err = s.Roster.RemoteResultLimit(ctx, e.grant.WorkspaceID)
		if err != nil {
			return err
		}
	}
	text, cut := session.LimitSubagentResult(r.Result.Text, limit)
	return s.writeReceipt(ctx, e, r, func(row *store.SessionSubagent) error {
		if err := r.updateReturns(row); err != nil {
			return err
		}
		row.SettledAt = r.SettledAt
		row.Status = r.Result.Status
		row.WorkState = store.SubagentWorkStateResultAvailable
		row.Result = &text
		row.ResultTruncated = cut || r.Result.Truncated
		if r.Result.Error != "" {
			row.Error = &r.Result.Error
		}
		if row.Delivery == store.SubagentDeliveryNone {
			row.Delivery = store.SubagentDeliveryPending
		}
		return facts(func(f *RemoteFacts) {
			if r.Failure != nil {
				failure{code: r.Failure.Code, name: r.Failure.Name, files: e.req.Wire.Pack.Files}.record(row, f)
			}
			f.WaitingFor = ""
			f.Stop = ""
		})(row)
	})
}

func (r *receipt) setExpiry() {
	out := r.Result.Output
	if out == nil || r.Lost != "" {
		return
	}
	expires := r.SettledAt.Add(retentionPeriod)
	if out.Code.State == worktree.SubagentReturnPending && (r.Code.State == fileFailed || r.Code.State == fileLarge) {
		r.Code.ExpiresAt = &expires
	}
	if r.Files != nil && r.Files.State == fileFailed && out.Files != nil && out.Files.State == filePending {
		r.Files.ExpiresAt = &expires
	}
}

func returnUnavailable(err error) bool {
	return errors.Is(err, remotehost.ErrCallerUnavailable) || errors.Is(err, computers.ErrOffline) ||
		errors.Is(err, computers.ErrDisabled) ||
		errors.Is(err, computers.ErrNotFound) ||
		errors.Is(err, store.ErrDelegationNotFound) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, store.ErrDelegationConflict)
}

func (s *Source) returnFailure(ctx context.Context, e *sendEntry, r *receipt, err error) error {
	switch {
	case errors.Is(err, remotehost.ErrCallerUnavailable):
		return err
	case errors.Is(err, computers.ErrOffline), errors.Is(err, computers.ErrDisabled):
		return errors.Join(err, s.recordContact(ctx, e, err))
	case errors.Is(err, computers.ErrNotFound):
		r.Lost = removed
	case errors.Is(err, store.ErrDelegationNotFound):
		r.Lost = missingRecord
	default:
		return err
	}
	if r.Code.State == filePending {
		r.Code.State = fileFailed
	}
	r.Code.ExpiresAt = nil
	if r.Files != nil {
		if r.Files.State == filePending {
			r.Files.State = fileFailed
		}
		r.Files.ExpiresAt = nil
	}
	r.Result.Status = store.SubagentStatusInterrupted
	r.Failure = failure{code: r.Lost}.payload()
	return s.settleReturn(ctx, e, r)
}
