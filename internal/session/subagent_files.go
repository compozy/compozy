package session

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	fileReturnPending  = "pending"
	fileReturnReturned = "returned"
	fileReturnEmpty    = "no_files"
	fileReturnTooLarge = "too_large"
	fileReturnFailed   = "failed"
	returnedFilesDir   = "files"
)

type subagentFiles struct {
	root   string
	lookup func() *worktree.Service
}

func WithSubagentFiles(home string, lookup func() *worktree.Service) SubagentOption {
	return func(s *subagentService) {
		if home != "" {
			s.files = subagentFiles{filepath.Join(home, "subagents"), lookup}
		}
	}
}

func (s *subagentService) prepareFiles(
	ctx context.Context,
	req *SubagentRequest,
	snap subagentSnapshot,
	authority *store.SessionPermissionPolicy,
	id string,
) error {
	hasFiles := req.Files != nil || req.ReturnFiles != nil
	if !hasFiles && (req.Isolation != SubagentIsolationWorktree || req.Handoff == nil || len(req.Handoff.Files) == 0) {
		return nil
	}
	parent := snap.Info
	service := s.files.service()
	if service == nil {
		if !hasFiles {
			return nil
		}
		return fileIsolationError(statusUnavailable, nil)
	}
	input, err := service.ResolvePackInput(
		ctx,
		parent.WorkspaceID,
		parent.ProfileID,
		parent.WorktreeID,
		cmp.Or(snap.CWD, parent.Workspace),
		cmp.Or(req.BaseRef, "HEAD"),
	)
	if err != nil {
		return fileIsolationError("base_ref_not_found", err)
	}
	lineage := store.NormalizeSessionLineage(parent.ID, parent.Lineage)
	policy := store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(parent.Type))
	if authority != nil && authority.ConfinedToPaths() {
		policy = *authority
	}
	if policy.ConfinedToPaths() {
		input.AllowedRoots = append([]string{}, policy.WorkspacePaths...)
	}
	input.Destination = filepath.Join(s.files.root, id, "in")
	input.Files = req.Files
	input.ReturnFiles = req.ReturnFiles
	if req.Handoff != nil {
		input.HandoffFiles = req.Handoff.Files
	}
	pack, err := service.PackFiles(ctx, input)
	if err != nil {
		return subagentFileError(err)
	}
	if !hasFiles && len(pack.MissingHandoff) == 0 {
		return nil
	}
	data, err := json.Marshal(pack)
	if err != nil {
		s.removeFiles(ctx, id, true)
		return err
	}
	req.fileManifest = string(data)
	if hasFiles {
		var size int64
		for _, file := range pack.Files {
			size += file.Size
		}
		s.logger.InfoContext(
			ctx,
			"subagent.files.packed",
			"subagent_id",
			id,
			"files",
			len(pack.Files),
			"bytes",
			size,
			"skipped",
			0,
		)
	}
	return nil
}

func (f subagentFiles) service() *worktree.Service {
	if f.lookup == nil {
		return nil
	}
	return f.lookup()
}

func fileIsolationError(cause string, err error) error {
	failure := &ErrSubagentIsolationFailed{Cause: cause, Err: err}
	return &SubagentError{Code: "isolation_failed", Message: failure.Error(), Err: failure}
}

// Keep pack names out of daemon logs. The tool still reports the rejected path.
func subagentLogCause(err error) error {
	if detail, ok := errors.AsType[*worktree.FileError](err); ok {
		return errors.New(detail.Code)
	}
	return err
}

func subagentFileError(err error) error {
	if detail, ok := errors.AsType[*worktree.FileError](err); ok {
		return &SubagentError{Code: detail.Code, Message: detail.Message, Err: err}
	}
	return fileIsolationError("file_transfer_failed", err)
}

func readFilePack(row *store.SessionSubagent) (*worktree.FilePack, error) {
	if row.FilesJSON == "" {
		return nil, nil
	}
	var pack worktree.FilePack
	if err := json.Unmarshal([]byte(row.FilesJSON), &pack); err != nil {
		return nil, fmt.Errorf("session: read file manifest: %w", err)
	}
	return &pack, nil
}

func (s *subagentService) installFiles(
	ctx context.Context,
	id string,
	wt SubagentWorktree,
	pack *worktree.FilePack,
) error {
	service := s.files.service()
	if service == nil || !s.files.owns(id, pack) {
		return fileIsolationError("file_transfer_failed", nil)
	}
	if wt.BaseSHA != pack.Commit {
		return &ErrSubagentIsolationFailed{Cause: "starting_commit_changed"}
	}
	if err := service.InstallFiles(ctx, wt.Path, *pack); err != nil {
		return subagentFileError(err)
	}
	return nil
}

func (f subagentFiles) owns(id string, pack *worktree.FilePack) bool {
	return f.root != "" && fileutil.ValidatePathComponent(id) == nil && pack != nil &&
		pack.Path == filepath.Join(f.root, id, "in")
}

func pendingFileReturn(req *SubagentRequest) string {
	if req.Files != nil || req.ReturnFiles != nil {
		return `{"state":"pending"}`
	}
	return ""
}

func fileInstructions(row *store.SessionSubagent) string {
	pack, err := readFilePack(row)
	if err != nil || pack == nil || row.FileReturnJSON == "" {
		return ""
	}
	var names []string
	for _, f := range pack.Files {
		names = append(names, f.Path)
	}
	return fmt.Sprintf(
		"[Received files: %q. Return paths: %q. Changed input files also return. "+
			"Other ignored files stay in this worktree.]\n\n",
		names,
		pack.ReturnFiles,
	)
}

func SubagentFileHint(row *store.SessionSubagent) string {
	pack, err := readFilePack(row)
	if err != nil || pack == nil || len(pack.MissingHandoff) == 0 {
		return ""
	}
	return "These files did not travel: " + strings.Join(pack.MissingHandoff, ", ") + ". Add them to files."
}

// SubagentFileReturn exposes the bounded result. The input manifest stays private.
func SubagentFileReturn(row *store.SessionSubagent) *hooks.SubagentFileReturnPayload {
	if row.FileReturnJSON == "" {
		if row.FilesJSON != "" && store.IsSubagentStatusTerminal(row.Status) {
			pack, err := readFilePack(row)
			if err == nil && pack != nil && pack.Requested {
				return &hooks.SubagentFileReturnPayload{State: fileReturnEmpty}
			}
		}
		return nil
	}
	var result localFileReturn
	if err := json.Unmarshal([]byte(row.FileReturnJSON), &result); err != nil {
		return &hooks.SubagentFileReturnPayload{State: fileReturnFailed}
	}
	if row.RemoteJSON == "" && result.State == fileReturnPending && store.IsSubagentStatusTerminal(row.Status) {
		result.State = fileReturnEmpty
	}
	if row.RemoteJSON == "" && result.State == fileReturnFailed && len(result.Retained) == 0 {
		result.ExpiresAt = nil
	}
	return &result.SubagentFileReturnPayload
}

func (s *subagentService) collectFiles(ctx context.Context, row *store.SessionSubagent, settledAt time.Time) string {
	if row.FileReturnJSON == "" {
		return ""
	}
	var result localFileReturn
	result.State = fileReturnEmpty
	pack, err := readFilePack(row)
	service := s.files.service()
	if err == nil && s.files.owns(row.ID, pack) && service != nil && row.WorktreeState().Path != "" {
		// An earlier attempt can have published the capture before the settlement write failed.
		owner := sha256.Sum256([]byte(row.ID + "\x00" + store.FormatTimestamp(row.CreatedAt)))
		marker := ".compozy-capture-" + hex.EncodeToString(owner[:])
		s.removeLocalCapture(ctx, row.ID, marker)
		in := worktree.CollectInput{
			CaptureMarker: marker,
			Input:         *pack,
			WorktreePath:  row.WorktreeState().Path,
			Destination:   filepath.Join(s.files.root, row.ID, retainedFilesDir),
		}
		var out worktree.FilePack
		var skipped []worktree.SkippedFile
		out, skipped, err = service.CollectFiles(ctx, in)
		for _, skip := range skipped {
			result.Skipped = append(result.Skipped, hooks.SubagentSkippedFilePayload(skip))
		}
		if err == nil && len(out.Files) > 0 {
			result.CaptureMarker = in.CaptureMarker
			err = s.files.publishLocal(ctx, row.ID, &out, &result)
			if err != nil {
				result.Retained = out.Files
				result.ExpiresAt = new(settledAt.Add(14 * 24 * time.Hour))
			}
		}
	} else if err == nil {
		err = errors.New("session: the worktree is unavailable")
	}
	if err != nil {
		detail, ok := errors.AsType[*worktree.FileError](err)
		if ok && result.ExpiresAt == nil && detail.Code == "files_too_large" {
			result.State = fileReturnTooLarge
			result.Path = row.WorktreeState().Path
		} else {
			result.State = fileReturnFailed
			s.logger.ErrorContext(
				ctx,
				"subagent.files.failed",
				"subagent_id",
				row.ID,
				"error_type",
				fmt.Sprintf("%T", err),
			)
		}
	}
	s.logger.InfoContext(ctx, "subagent.files.returned", "subagent_id", row.ID, "state", result.State,
		"files", result.FilesTotal, "bytes", result.Bytes, "skipped", len(result.Skipped))
	raw, err := json.Marshal(result)
	if err != nil {
		s.logError(ctx, "encode_file_return", err)
		return `{"state":"failed"}`
	}
	return string(raw)
}

func (s *subagentService) removeFiles(ctx context.Context, id string, all bool) {
	s.logError(ctx, "remove_subagent_files", s.deletePack(id, all))
}
func (s *subagentService) deletePack(id string, all bool) error {
	if s.files.root == "" || fileutil.ValidatePathComponent(id) != nil {
		return nil
	}
	dir, name := filepath.Join(s.files.root, id), "in"
	if all {
		dir, name = s.files.root, id
	}
	parent, err := fileutil.OpenDirectoryForMutation(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = errors.Join(parent.RemoveAll(name), parent.Close())
	}
	return err
}

func (s *subagentService) sweepUnownedFiles(ctx context.Context, owned map[string]bool) {
	if s.files.root == "" {
		return
	}
	root, err := fileutil.OpenDirectory(s.files.root)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		s.logError(ctx, "open_subagent_files", err)
		return
	}
	names, err := root.ReadDir()
	if err = errors.Join(err, root.Close()); err != nil {
		s.logError(ctx, "list_subagent_files", err)
		return
	}
	for _, id := range names {
		if strings.HasPrefix(id, priorPrefix) {
			s.logError(ctx, "sweep_prior_commit", s.sweepPrior(ctx, id))
			continue
		}
		key, err := hex.DecodeString(strings.TrimPrefix(id, "sub-"))
		if owned[id] || !strings.HasPrefix(id, "sub-") || err != nil || len(key) != 8 {
			continue
		}
		s.sweepSubagentPack(ctx, id)
	}
}

// A probe can own a pack before the delegation row exists.
func (s *subagentService) sweepSubagentPack(ctx context.Context, id string) {
	unlock, err := s.lockContext(ctx, delegationLockPrefix+id)
	if err != nil {
		s.logError(ctx, "subagent_file_owner", err)
		return
	}
	defer unlock()
	if s.inFlight(id) {
		return
	}
	row, err := s.store.GetSubagentByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrSubagentNotFound):
		s.clearSubagentArtifacts(ctx, id)
	case err != nil:
		s.logError(ctx, "subagent_file_owner", err)
	case store.IsSubagentStatusTerminal(row.Status) || row.ChildSessionID != nil && row.PendingTask == nil:
		s.removeFiles(ctx, id, false)
		if row.RemoteJSON == "" && store.IsSubagentStatusTerminal(row.Status) {
			s.retainLocalFiles(ctx, &row)
		}
	}
}
