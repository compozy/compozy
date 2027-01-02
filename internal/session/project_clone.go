package session

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	cloneStagePrefix = ".compozy-clone-"
	cloneMarker      = "compozy-clone-id"
	cloneMovePrefix  = ".compozy-move-"

	projectCloneComplete = "complete"
)

var errCloneProof = errors.New("the project folder does not match the clone record")

func (s *MoveService) stageProjectClone(ctx context.Context, key, origin string) (store.ProjectClone, error) {
	var row store.ProjectClone
	if !filepath.IsAbs(s.env.CloneRoot) {
		return row, fileutil.ErrInvalidPath
	}
	rootPath, err := fileutil.CanonicalPathWithExistingPrefix(s.env.CloneRoot)
	if err != nil {
		return row, err
	}
	root, err := fileutil.OpenOrCreateDirectory(rootPath, 0o700)
	if err != nil {
		return row, err
	}
	defer root.Close()
	id := rand.Text()
	name := cloneStagePrefix + id
	row = store.ProjectClone{
		RepositoryKey: key,
		CloneID:       id,
		StagingPath:   filepath.Join(rootPath, name),
		State:         "cloning",
	}
	if err := s.journal.StartProjectClone(ctx, row); err != nil {
		return row, err
	}
	stage, err := root.CreateDirectory(name, 0o700)
	if err != nil {
		return row, err
	}
	defer stage.Close()
	if err := stage.AtomicWriteFile(cloneMarker, []byte(id), 0o600, false); err != nil {
		return row, err
	}
	path, err := s.worktrees.CloneOrigin(ctx, stage, row.StagingPath, origin)
	if err != nil {
		if ctx.Err() != nil {
			return row, err
		}
		return row, errors.Join(err, s.discardCloneStage(ctx, row))
	}
	if err := markCompletedClone(stage, row, path); err != nil {
		return row, err
	}
	row.FinalPath = filepath.Join(rootPath, filepath.Base(path))
	row.State = projectCloneComplete
	return row, s.journal.CompleteProjectClone(ctx, row)
}

func markCompletedClone(stage *fileutil.Directory, row store.ProjectClone, path string) error {
	if filepath.Dir(path) != row.StagingPath {
		return errCloneProof
	}
	if err := cloneProof(stage, row.CloneID); err != nil {
		return err
	}
	current, err := stage.ReopenForMutation(row.StagingPath)
	if err != nil {
		return err
	}
	if err := current.Close(); err != nil {
		return err
	}
	checkout, err := stage.OpenDirectory(filepath.Base(path))
	if err != nil {
		return err
	}
	defer checkout.Close()
	git, err := checkout.OpenDirectoryForMutation(".git")
	if err != nil {
		return err
	}
	defer git.Close()
	return git.AtomicWriteFile(cloneMarker, []byte(row.CloneID), 0o600, false)
}

func cloneProof(dir *fileutil.Directory, id string) error {
	marker, err := dir.OpenRegularFile(cloneMarker)
	if err != nil {
		return cloneEntryError(err)
	}
	defer marker.Close()
	data, err := io.ReadAll(io.LimitReader(marker, int64(len(id)+1)))
	if err != nil {
		return err
	}
	if string(data) != id {
		return errCloneProof
	}
	return nil
}

func cloneEntryError(err error) error {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, fileutil.ErrSymlink) ||
		errors.Is(err, fileutil.ErrNotDirectory) || errors.Is(err, fileutil.ErrNotRegular) {
		return errCloneProof
	}
	return err
}

func openCloneStage(root *fileutil.Directory, row store.ProjectClone) (*fileutil.Directory, error) {
	if row.CloneID == "" || filepath.Base(row.StagingPath) != cloneStagePrefix+row.CloneID {
		return nil, errCloneProof
	}
	stage, err := root.OpenDirectoryForMove(filepath.Base(row.StagingPath))
	if err != nil {
		return nil, cloneEntryError(err)
	}
	if err := cloneProof(stage, row.CloneID); err != nil {
		return nil, errors.Join(err, stage.Close())
	}
	return stage, nil
}

func removeCloneStage(row store.ProjectClone) error {
	root, err := fileutil.OpenDirectoryForMutation(filepath.Dir(row.StagingPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	stage, err := openCloneStage(root, row)
	if errors.Is(err, errCloneProof) {
		return nil
	}
	if err != nil {
		return err
	}
	defer stage.Close()
	// A complete checkout must have left the staging directory before cleanup.
	if row.State == projectCloneComplete {
		names, err := stage.ReadDir()
		if err != nil {
			return err
		}
		for _, name := range names {
			if name != cloneMarker && !emptyCloneTransaction(stage, name) {
				return nil
			}
		}
	}
	return stage.RemoveBoundTree()
}

func (s *MoveService) verifyClone(
	ctx context.Context,
	dir *fileutil.Directory,
	path string,
	row store.ProjectClone,
) error {
	git, err := dir.OpenDirectory(".git")
	if err != nil {
		return cloneEntryError(err)
	}
	defer git.Close()
	if err := cloneProof(git, row.CloneID); err != nil {
		return err
	}
	origin, err := s.worktrees.MoveOrigin(ctx, path)
	if _, unsupported := errors.AsType[*worktree.ErrMoveOriginTransportUnsupported](err); unsupported ||
		errors.Is(err, worktree.ErrMoveNoOrigin) || errors.Is(err, worktree.ErrMoveNotGit) {
		return errCloneProof
	}
	if err != nil {
		return err
	}
	key, err := worktree.NormalizeRepoKey(origin)
	if err != nil || key != row.RepositoryKey {
		return errCloneProof
	}
	return nil
}

func (s *MoveService) verifyFinalClone(ctx context.Context, root *fileutil.Directory, row store.ProjectClone) error {
	final, err := root.OpenDirectory(filepath.Base(row.FinalPath))
	if err != nil {
		return cloneEntryError(err)
	}
	defer final.Close()
	return s.verifyClone(ctx, final, row.FinalPath, row)
}

func (s *MoveService) publishProjectClone(ctx context.Context, row store.ProjectClone) (MoveTarget, error) {
	project, err := s.registerProjectClone(ctx, row)
	if err != nil {
		return project, &MoveError{Code: cloneFailed, Cause: err}
	}
	return project, nil
}

func (s *MoveService) registerProjectClone(ctx context.Context, row store.ProjectClone) (MoveTarget, error) {
	var project MoveTarget
	if filepath.Dir(row.FinalPath) != filepath.Dir(row.StagingPath) {
		return project, errCloneProof
	}
	root, err := fileutil.OpenDirectoryForMutation(filepath.Dir(row.StagingPath))
	if err != nil {
		return project, cloneEntryError(err)
	}
	defer root.Close()
	if err := s.verifyFinalClone(ctx, root, row); err != nil {
		if !errors.Is(err, errCloneProof) {
			return project, err
		}
		if err := s.renameProjectClone(ctx, root, &row); err != nil {
			return project, err
		}
	}
	if err := removeCloneStage(row); err != nil {
		return project, err
	}
	if err := s.verifyFinalClone(ctx, root, row); err != nil {
		return project, err
	}
	id, err := s.env.RegisterProject(ctx, row.FinalPath)
	if err != nil {
		return project, err
	}
	project = MoveTarget{WorkspaceID: id, WorkspacePath: row.FinalPath}
	return project, s.journal.ForgetProjectClone(ctx, row)
}

func (s *MoveService) renameProjectClone(ctx context.Context, root *fileutil.Directory, row *store.ProjectClone) error {
	stage, err := openCloneStage(root, *row)
	if err != nil {
		return err
	}
	defer stage.Close()
	names, err := stage.ReadDir()
	if err != nil {
		return err
	}
	var base string
	for _, name := range names {
		// A crash can leave an empty transaction beside the proved checkout.
		if name == cloneMarker || emptyCloneTransaction(stage, name) {
			continue
		}
		if base != "" {
			return fileutil.ErrDirectoryMoveRecoveryRequired
		}
		base = name
	}
	if base == "" {
		return errCloneProof
	}
	path := filepath.Join(row.StagingPath, base)
	if strings.HasPrefix(base, cloneMovePrefix) && base != filepath.Base(row.FinalPath) {
		// On Unix, MoveTo first moves the source into a private transaction.
		// A restart can find the checkout there, with the same Git proof.
		transaction, err := stage.OpenDirectoryForMutation(base)
		if err != nil {
			return cloneEntryError(err)
		}
		defer transaction.Close()
		return s.publishStagedDirectory(ctx, transaction, root, row, filepath.Join(path, "candidate"),
			filepath.Base(row.FinalPath))
	}
	return s.publishStagedDirectory(ctx, stage, root, row, path, base)
}

func emptyCloneTransaction(stage *fileutil.Directory, name string) bool {
	if !strings.HasPrefix(name, cloneMovePrefix) {
		return false
	}
	child, err := stage.OpenDirectory(name)
	if err != nil {
		return false
	}
	defer child.Close()
	names, err := child.ReadDir()
	return err == nil && len(names) == 0
}

func (s *MoveService) publishStagedDirectory(
	ctx context.Context, parent, root *fileutil.Directory, row *store.ProjectClone, path, base string,
) error {
	checkout, err := parent.OpenDirectoryForMove(filepath.Base(path))
	if err != nil {
		return cloneEntryError(err)
	}
	defer checkout.Close()
	if err := s.verifyClone(ctx, checkout, path, *row); err != nil {
		return err
	}
	for suffix := 2; ; suffix++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := checkout.MoveTo(root, filepath.Base(row.FinalPath), false)
		if !result.Collision() {
			return errors.Join(err, result.PostCommitErr)
		}
		if err != nil && !errors.Is(err, fileutil.ErrTargetExists) {
			return err
		}
		row.FinalPath = filepath.Join(filepath.Dir(row.StagingPath), fmt.Sprintf("%s-%d", base, suffix))
		if err := s.journal.CompleteProjectClone(ctx, *row); err != nil {
			return err
		}
	}
}
