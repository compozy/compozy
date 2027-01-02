package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

var (
	ErrReturnNotNeeded      = errors.New("session: no subagent return needs a retry")
	ErrReturnExpired        = errors.New("session: the subagent return expired")
	ErrPriorCodeNotReturned = errors.New("session: the prior subagent has no returned commits")
)

func ExpiredReturn(row *store.SessionSubagent) *SubagentError {
	name := "The selected computer"
	if c := SubagentLocationFor(row, "").Computer; c != nil && c.Name != "" {
		name = c.Name
	}
	return &SubagentError{
		Code: "return_expired", Err: ErrReturnExpired,
		Message: fmt.Sprintf("%s no longer keeps this return. Its worktree can still have the commits.", name),
	}
}

type RemoteReturns interface {
	RetryReturn(context.Context, string) error
}

func (s *subagentService) PublishRemotePart(ctx context.Context, parent string, fn func() error) error {
	unlock, err := s.lockContext(ctx, parent)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func (s *subagentService) RemoteResultLimit(ctx context.Context, workspace string) (int, error) {
	return s.resultLimit(ctx, workspace)
}

func (s *subagentService) RemoteUpdated(ctx context.Context, saved *store.SessionSubagent) {
	unlock, err := s.lockContext(ctx, saved.ParentSessionID)
	if err != nil {
		return
	}
	defer unlock()
	r, err := s.store.GetSubagentByID(ctx, saved.ID)
	if err == nil && r.CreatedAt.Equal(saved.CreatedAt) && r.ParentSessionID == saved.ParentSessionID {
		s.publish(ctx, &r)
	}
}

func (s *subagentService) RetryReturn(ctx context.Context, workspace, id string) (Subagent, error) {
	row, err := s.Get(ctx, workspace, id)
	if err != nil {
		return Subagent{}, err
	}
	if row.RemoteJSON == "" {
		return s.retryLocalFiles(ctx, &row.SessionSubagent)
	}
	d, ok := s.remote.(RemoteReturns)
	if !ok {
		return Subagent{}, ErrReturnNotNeeded
	}
	var info struct {
		Code *hooks.SubagentCodeReturnPayload `json:"code_return"`
	}
	var files hooks.SubagentFileReturnPayload
	if err := json.Unmarshal([]byte(row.RemoteJSON), &info); err != nil {
		return Subagent{}, err
	}
	if row.FileReturnJSON != "" {
		if err := json.Unmarshal([]byte(row.FileReturnJSON), &files); err != nil {
			return Subagent{}, err
		}
	}
	expired := func(t *time.Time) bool { return t != nil && !s.now().Before(*t) }
	if (info.Code != nil && expired(info.Code.ExpiresAt)) || expired(files.ExpiresAt) {
		return Subagent{}, ExpiredReturn(&row.SessionSubagent)
	}
	if err := d.RetryReturn(ctx, id); err != nil {
		if errors.Is(err, ErrReturnExpired) {
			return Subagent{}, ExpiredReturn(&row.SessionSubagent)
		}
		return Subagent{}, err
	}
	return s.Get(ctx, workspace, id)
}

func acknowledgeWaitResult(row *Subagent) bool {
	if row.WakePolicy != store.SubagentWakePolicySettledOnly || row.Delivery != store.SubagentDeliveryPending {
		return false
	}
	interrupted := row.Status == store.SubagentStatusInterrupted && row.ChildSessionID == nil && row.Result == nil
	return row.RemoteJSON != "" || interrupted
}
