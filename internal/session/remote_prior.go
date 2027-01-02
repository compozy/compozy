package session

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func remotePrior(prior *store.SessionSubagent, req *SubagentRequest) error {
	var f struct {
		Code *hooks.SubagentCodeReturnPayload `json:"code_return"`
	}
	if err := json.Unmarshal([]byte(prior.RemoteJSON), &f); err != nil {
		return err
	}
	if f.Code == nil || f.Code.State != fileReturnReturned || f.Code.HeadSHA == "" || f.Code.Ref == "" {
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
	req.remotePrior = true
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
	if req.PriorSubagentID != "" && !req.remotePrior {
		raw, err = subagentFingerprint(*req)
		if err != nil {
			return "", empty, false, err
		}
	}
	saved, found, err := s.savedDelegation(ctx, req.Caller.WorkspaceID, id, raw)
	return raw, saved, found, err
}

const priorPrefix = "prior-"
const priorMarker = "owner.json"

type priorOwner struct {
	Workspace, Profile, Parent, ID string
}

// A remote admission pins its own snapshot before releasing the same parent lock.
func (s *subagentService) pinPrior(ctx context.Context, req *SubagentRequest, profile, id string) (func(), error) {
	if !req.remotePrior || req.Remote != nil {
		return func() {}, nil
	}
	service := s.files.service()
	if service == nil || s.files.root == "" {
		return nil, ErrPriorCodeNotReturned
	}
	ws, err := service.DelegationWorkspace(ctx, req.Caller.WorkspaceID, profile)
	if err != nil {
		return nil, err
	}
	key := priorPrefix + rand.Text()
	owner := priorOwner{Workspace: req.Caller.WorkspaceID, Profile: profile, Parent: req.Caller.SessionID, ID: id}
	raw, err := json.Marshal(owner)
	if err != nil {
		return nil, err
	}
	// A boot sweep must not remove the directory between creation and marker publication.
	unlock := s.lock(key)
	err = writeRefOwner(s.files.root, key, priorMarker, raw)
	unlock()
	if err != nil {
		return nil, err
	}
	release := sync.OnceFunc(func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		s.logError(cleanup, "release_prior_commit", s.dropPrior(cleanup, service, ws.Root, key))
	})
	if err := service.PinSubagentCommit(ctx, ws.Root, key, req.BaseRef); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (s *subagentService) dropPrior(ctx context.Context, service *worktree.Service, root, key string) error {
	if err := service.DropSubagentPins(ctx, root, key); err != nil {
		return err
	}
	return s.deletePack(key, true)
}

func (s *subagentService) readPriorMarker(ctx context.Context, key string) ([]byte, error) {
	if fileutil.ValidatePathComponent(key) != nil || !strings.HasPrefix(key, priorPrefix) {
		return nil, ErrSubagentInvalidRequest
	}
	unlock, err := s.lockContext(ctx, key)
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := fileutil.ReadPrivateFile(filepath.Join(s.files.root, key, priorMarker))
	if errors.Is(err, os.ErrNotExist) {
		return nil, s.deletePack(key, true)
	}
	return raw, err
}

func (s *subagentService) sweepPrior(ctx context.Context, key string) error {
	raw, err := s.readPriorMarker(ctx, key)
	if err != nil || raw == nil {
		return err
	}
	var owner priorOwner
	if err := json.Unmarshal(raw, &owner); err != nil {
		return err
	}
	if owner.Workspace == "" || owner.Parent == "" || owner.ID == "" {
		return ErrSubagentInvalidRequest
	}
	unlock, err := s.lockContext(ctx, owner.Parent)
	if err != nil {
		return err
	}
	defer unlock()
	if s.inFlight(owner.ID) {
		return nil
	}
	service := s.files.service()
	root, err := remoteCleanupRoot(ctx, service, owner.Workspace, owner.Profile)
	if err != nil {
		return err
	}
	if root == "" {
		return s.deletePack(key, true)
	}
	return s.dropPrior(ctx, service, root, key)
}
