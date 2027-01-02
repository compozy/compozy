package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const retainedFilesDir = "captured"

// Only the private roster stores the manifest. Hooks and clients receive the bounded summary.
type localFileReturn struct {
	hooks.SubagentFileReturnPayload
	CaptureMarker string                `json:"capture_marker,omitempty"`
	Retained      []worktree.PackedFile `json:"retained,omitempty"`
}

type localFilePublisher interface {
	PublishLocalSubagentFiles(context.Context, *store.SessionSubagent, string) error
}

func (f subagentFiles) publishLocal(
	ctx context.Context,
	id string,
	pack *worktree.FilePack,
	result *localFileReturn,
) error {
	dest := filepath.Join(f.root, id, returnedFilesDir)
	if err := worktree.PublishCollectedPack(ctx, *pack, dest); err != nil {
		return err
	}
	result.State = fileReturnReturned
	result.Path = dest
	result.ExpiresAt = nil
	result.Retained = nil
	result.FilesTotal = len(pack.Files)
	for _, entry := range pack.Files {
		result.Bytes += entry.Size
		if len(result.Files) < 20 {
			result.Files = append(result.Files, entry.Path)
		}
	}
	return nil
}

// retainedReturn reports a failed local return whose captured files still exist.
func retainedReturn(row *store.SessionSubagent) (localFileReturn, bool) {
	var result localFileReturn
	if row.RemoteJSON != "" || !store.IsSubagentStatusTerminal(row.Status) || row.FileReturnJSON == "" ||
		json.Unmarshal([]byte(row.FileReturnJSON), &result) != nil {
		return localFileReturn{}, false
	}
	return result, result.State == fileReturnFailed && result.ExpiresAt != nil && len(result.Retained) > 0
}

func (s *subagentService) retryLocalFiles(ctx context.Context, original *store.SessionSubagent) (Subagent, error) {
	unlock, err := s.lockContext(ctx, original.ParentSessionID)
	if err != nil {
		return Subagent{}, err
	}
	defer unlock()
	current, err := s.Get(ctx, original.WorkspaceID, original.ID)
	if err != nil {
		return Subagent{}, err
	}
	row := &current.SessionSubagent
	if row.ParentSessionID != original.ParentSessionID || !row.CreatedAt.Equal(original.CreatedAt) {
		return Subagent{}, ErrSubagentNotFound
	}
	result, ok := retainedReturn(row)
	if !ok {
		return Subagent{}, ErrReturnNotNeeded
	}
	input, err := readFilePack(row)
	if err != nil {
		return Subagent{}, err
	}
	if !s.files.owns(row.ID, input) {
		return Subagent{}, ErrReturnNotNeeded
	}
	if !s.now().Before(*result.ExpiresAt) {
		s.removeLocalCapture(ctx, row.ID, result.CaptureMarker)
		return Subagent{}, ExpiredReturn(row)
	}
	publisher, ok := s.store.(localFilePublisher)
	if !ok {
		return Subagent{}, ErrSubagentTargetUnavailable
	}
	pack := worktree.FilePack{
		Path:   filepath.Join(s.files.root, row.ID, retainedFilesDir),
		Commit: input.Commit,
		Files:  result.Retained,
	}
	if err := worktree.AuthorizeReturnedPack(input, &pack); err != nil {
		return Subagent{}, err
	}
	if err := s.files.publishLocal(ctx, row.ID, &pack, &result); err != nil {
		return Subagent{}, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return Subagent{}, err
	}
	if err := publisher.PublishLocalSubagentFiles(ctx, row, string(raw)); err != nil {
		if errors.Is(err, store.ErrSubagentNotFound) {
			return Subagent{}, ErrSubagentNotFound
		}
		return Subagent{}, err
	}
	row.FileReturnJSON = string(raw)
	s.removeLocalCapture(ctx, row.ID, result.CaptureMarker)
	s.publish(ctx, row)
	return current, nil
}

func (s *subagentService) removeLocalCapture(ctx context.Context, id, marker string) {
	if marker == "" || s.files.root == "" || fileutil.ValidatePathComponent(id) != nil {
		return
	}
	err := removeMarkedCapture(filepath.Join(s.files.root, id), marker)
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, fileutil.ErrNotDirectory) &&
		!errors.Is(err, fileutil.ErrSymlink) {
		s.logError(ctx, "remove_local_capture", err)
	}
}

func removeMarkedCapture(root, marker string) (err error) {
	parent, err := fileutil.OpenDirectoryForMutation(root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	captured, err := parent.OpenDirectoryForMove(retainedFilesDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, captured.Close()) }()
	proof, err := captured.ReadPrivateFile(marker)
	if err != nil || string(proof) != marker {
		return err
	}
	return captured.RemoveBoundTree()
}

// Re-arm expiry on recovery. Never remove a capture from a newer use of the same ID.
func (s *subagentService) retainLocalFiles(ctx context.Context, row *store.SessionSubagent) {
	if row.RemoteJSON != "" || row.FilesJSON == "" || s.files.root == "" ||
		fileutil.ValidatePathComponent(row.ID) != nil {
		return
	}
	root := filepath.Join(s.files.root, row.ID)
	s.logError(ctx, "discard_local_pack_stages", errors.Join(
		worktree.DiscardPackStages(root, retainedFilesDir), worktree.DiscardPackStages(root, returnedFilesDir)))
	result, retained := retainedReturn(row)
	if result.CaptureMarker == "" {
		return
	}
	if !retained || !s.now().Before(*result.ExpiresAt) {
		s.removeLocalCapture(ctx, row.ID, result.CaptureMarker)
		return
	}
	id, parent, created := row.ID, row.ParentSessionID, row.CreatedAt
	delay := result.ExpiresAt.Sub(s.now())
	expiry, cancel := context.WithCancel(s.ctx)
	timer := time.AfterFunc(delay, func() {
		defer cancel()
		unlock, err := s.lockContext(s.ctx, parent)
		if err != nil {
			return
		}
		defer unlock()
		current, err := s.store.GetSubagentByID(s.ctx, id)
		if err == nil && current.CreatedAt.Equal(created) && current.ParentSessionID == parent {
			if saved, ok := retainedReturn(&current); ok && !s.now().Before(*saved.ExpiresAt) {
				s.removeLocalCapture(s.ctx, id, saved.CaptureMarker)
			}
		}
	})
	context.AfterFunc(expiry, func() { timer.Stop() })
}
