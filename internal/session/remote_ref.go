package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

const remoteRefOwner = "return-owner.json"

type refOwner struct {
	Workspace, Profile, Head string
}

// TrackRemoteRef persists ownership before publishing the ref. A parent cascade can delete the entire roster.
func TrackRemoteRef(home, id, project, profile, head string) error {
	if home == "" || fileutil.ValidatePathComponent(id) != nil || project == "" || head == "" {
		return ErrSubagentInvalidRequest
	}
	raw, err := json.Marshal(refOwner{Workspace: project, Profile: profile, Head: head})
	if err != nil {
		return err
	}
	return writeRefOwner(filepath.Join(home, "subagents"), id, remoteRefOwner, raw)
}

func writeRefOwner(root, id, marker string, raw []byte) error {
	dir, err := fileutil.OpenOrCreateDirectory(filepath.Join(root, id), 0700)
	if err != nil {
		return err
	}
	return errors.Join(dir.AtomicWriteFile(marker, raw, 0600, true), dir.Close())
}

// The marker and returned files stay together until Git confirms cleanup.
func (s *subagentService) clearSubagentArtifacts(ctx context.Context, id string) {
	if s.files.root == "" || fileutil.ValidatePathComponent(id) != nil {
		return
	}
	if err := s.sweepRemoteRef(ctx, id); err != nil {
		s.logError(ctx, "remove_orphaned_ref", err)
		return
	}
	s.removeFiles(ctx, id, true)
}

func (s *subagentService) sweepRemoteRef(ctx context.Context, id string) error {
	raw, err := fileutil.ReadPrivateFile(filepath.Join(s.files.root, id, remoteRefOwner))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var owner refOwner
	if err := json.Unmarshal(raw, &owner); err != nil {
		return err
	}
	return removeRemoteRef(ctx, s.files.service(), owner.Workspace, owner.Profile, id, owner.Head)
}

func removeRemoteRef(ctx context.Context, trees *worktree.Service, project, profile, id, head string) error {
	root, err := remoteCleanupRoot(ctx, trees, project, profile)
	if err != nil || root == "" {
		return err
	}
	return trees.DeleteReturnedCommit(ctx, root, id, head)
}

// A deleted project has no repository in which to release a pin or a return ref.
func remoteCleanupRoot(ctx context.Context, trees *worktree.Service, project, profile string) (string, error) {
	if trees == nil {
		return "", ErrSubagentTargetUnavailable
	}
	ws, err := trees.DelegationWorkspace(ctx, project, profile)
	if errors.Is(err, workspace.ErrWorkspaceRootMissing) || errors.Is(err, workspace.ErrWorkspaceNotFound) ||
		errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(ws.Root); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return ws.Root, nil
}
