package session

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sync"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

func remotePrior(prior *store.SessionSubagent, req *SubagentRequest) error {
	var f struct {
		Checkout string                           `json:"checkout"`
		Code     *hooks.SubagentCodeReturnPayload `json:"code_return"`
	}
	if err := json.Unmarshal([]byte(prior.RemoteJSON), &f); err != nil {
		return err
	}
	if f.Code == nil || f.Code.State != fileReturnReturned || f.Code.HeadSHA == "" || f.Code.Ref == "" ||
		f.Checkout == "" {
		state := fileReturnPending
		if f.Code != nil {
			state = f.Code.State
		}
		return &SubagentError{
			Code: "prior_code_not_returned",
			Err:  ErrPriorCodeNotReturned,
			Message: fmt.Sprintf(
				"%s has no returned commits (%s). Return its code first, or set base_ref.",
				prior.Title,
				state,
			),
		}
	}
	req.BaseRef = f.Code.HeadSHA
	req.priorCheckout = f.Checkout
	return nil
}

// Local priors keep their resolved branch in the fingerprint. Remote priors use the original request.
func (s *subagentService) priorReplay(
	ctx context.Context,
	req *SubagentRequest,
	id string,
) (string, store.SessionSubagent, bool, error) {
	var empty store.SessionSubagent
	raw, err := subagentFingerprint(*req)
	if err != nil {
		return "", empty, false, err
	}
	if req.PriorSubagentID != "" && req.Isolation == SubagentIsolationWorktree && req.BaseRef == "" {
		saved, err := s.store.GetSubagent(ctx, req.Caller.WorkspaceID, id)
		if err == nil && saved.RequestFingerprint == raw {
			return raw, saved, true, nil
		}
		if err != nil && !errors.Is(err, store.ErrSubagentNotFound) {
			return "", empty, false, err
		}
	}
	if err := s.resolvePriorDelegation(ctx, req); err != nil {
		return "", empty, false, err
	}
	if req.PriorSubagentID != "" && req.priorCheckout == "" {
		raw, err = subagentFingerprint(*req)
		if err != nil {
			return "", empty, false, err
		}
	}
	saved, found, err := s.savedDelegation(ctx, req.Caller.WorkspaceID, id, raw)
	return raw, saved, found, err
}

// A remote admission pins its own snapshot before releasing the same parent lock.
func (s *subagentService) pinPrior(ctx context.Context, req *SubagentRequest) (func(), error) {
	if req.priorCheckout == "" || req.Remote != nil {
		return func() {}, nil
	}
	service := s.files.service()
	if service == nil {
		return nil, ErrPriorCodeNotReturned
	}
	key := "prior-" + rand.Text()
	root := req.priorCheckout
	if err := service.PinSubagentCommit(ctx, root, key, req.BaseRef); err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		s.logError(cleanup, "release_prior_commit", service.DropSubagentPins(cleanup, root, key))
	}), nil
}
