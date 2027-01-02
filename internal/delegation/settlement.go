package delegation

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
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
	expires := r.SettledAt.Add(retentionPeriod)
	if r.Code.State == fileFailed || r.Code.State == fileLarge {
		r.Code.ExpiresAt = &expires
	}
	if r.Files != nil && r.Files.State == fileFailed {
		r.Files.ExpiresAt = &expires
	}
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
			f.WaitingFor = ""
			f.Stop = ""
			f.Connection = connected
			f.LastContact = timestamp(*r.SettledAt)
		})(row)
	})
}

func (s *Source) DeleteReturn(ctx context.Context, row *store.SessionSubagent) error {
	var f RemoteFacts
	if err := decode(row.RemoteJSON, &f); err != nil {
		return err
	}
	checkout := f.Checkout
	if checkout == "" {
		j, err := s.DB.AttachedDelegation(ctx, row.ID)
		if errors.Is(err, store.ErrDelegationNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		e, err := loadSend(j)
		if err != nil {
			return err
		}
		checkout = e.req.Checkout
	}
	if checkout == "" || f.Code == nil {
		return nil
	}
	return s.Trees.DeleteSubagentRef(ctx, checkout, row.ID)
}
