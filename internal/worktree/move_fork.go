package worktree

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	ForkCodeBundle           = "bundle"
	ForkCodeRetainedMatching = "retained_matching"
	ForkCodeRetainedChanged  = "retained_changed"
	ForkCodeBranchTip        = "branch_tip"
)

type MoveForkInput struct {
	Departure MoveCapture
	Retained  Worktree
	Create    CreateOptions
}

type MoveForkPlan struct {
	Branch, CodeSource string
}

// PreviewMoveFork measures the available code without updating the repository or reserving a branch.
func (s *Service) PreviewMoveFork(ctx context.Context, workspaceID string, in *MoveForkInput) (MoveForkPlan, error) {
	_, plan, _, err := s.moveFork(ctx, workspaceID, in, true)
	return plan, err
}

// ForkMove creates an independent checkout and returns the branch ownership needed for rollback.
func (s *Service) ForkMove(
	ctx context.Context, workspaceID string, in *MoveForkInput,
) (Worktree, MoveForkPlan, func(context.Context) error, error) {
	return s.moveFork(ctx, workspaceID, in, false)
}

func (s *Service) moveFork(
	ctx context.Context, workspaceID string, in *MoveForkInput, preview bool,
) (Worktree, MoveForkPlan, func(context.Context) error, error) {
	ws, err := s.resolveProfileWorkspace(ctx, workspaceID, in.Create.ProfileID)
	if err != nil {
		return Worktree{}, MoveForkPlan{}, nil, err
	}
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return Worktree{}, MoveForkPlan{}, nil, err
	}
	if !preview {
		if _, err := s.capability.Check(ctx); err != nil {
			return Worktree{}, MoveForkPlan{}, nil, err
		}
	}
	capture, code, err := s.selectMoveForkCode(ctx, git, ws, in, preview)
	if err != nil {
		return Worktree{}, MoveForkPlan{}, nil, err
	}
	commonDir, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return Worktree{}, MoveForkPlan{}, nil, err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return Worktree{}, MoveForkPlan{}, nil, err
	}
	defer unlock()
	branch, err := git.availableMoveForkBranch(ctx, capture.Branch, capture.MoveID)
	if err != nil {
		return Worktree{}, MoveForkPlan{}, nil, err
	}
	plan := MoveForkPlan{Branch: branch, CodeSource: code}
	if preview {
		return Worktree{}, plan, nil, nil
	}
	var update MoveBranchUpdate
	item, err := s.materializeMoveCheckout(ctx, git, ws, commonDir, branch, ImportInput{
		Capture: capture, Create: in.Create,
		BeforeBranchUpdate: func(_ context.Context, planned MoveBranchUpdate) error {
			update = planned
			return nil
		},
	}, true)
	if err != nil {
		return Worktree{}, MoveForkPlan{}, nil, err
	}
	return item, plan, func(ctx context.Context) error { return s.RollbackMoveImport(ctx, ws, update) }, nil
}

func (s *Service) selectMoveForkCode(
	ctx context.Context, git moveGit, ws Workspace, in *MoveForkInput, preview bool,
) (MoveCapture, string, error) {
	capture := in.Departure
	if capture.BundlePath != "" {
		err := git.verifyMoveBundle(ctx, capture)
		if err == nil && !preview {
			err = git.importMoveBundle(ctx, capture)
		}
		if err == nil {
			return capture, ForkCodeBundle, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return MoveCapture{}, "", err
		}
	}
	if in.Retained.ID != "" {
		selected, code, err := s.snapshotRetainedMoveFork(ctx, ws, in, preview)
		if err == nil {
			return selected, code, nil
		}
		if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotReady) && !errors.Is(err, ErrMissing) {
			return MoveCapture{}, "", err
		}
	}
	if err := git.command(ctx, "check-ref-format", moveHeadsPrefix+capture.Branch); err != nil {
		return MoveCapture{}, "", ErrRefInvalid
	}
	head, err := git.resolveMoveRef(ctx, moveHeadsPrefix+capture.Branch)
	return MoveCapture{Branch: capture.Branch, MoveID: capture.MoveID, Head: head}, ForkCodeBranchTip, err
}

func (s *Service) snapshotRetainedMoveFork(
	ctx context.Context, ws Workspace, in *MoveForkInput, preview bool,
) (MoveCapture, string, error) {
	if in.Retained.WorkspaceID != ws.ID || in.Retained.ProfileID != in.Create.ProfileID {
		return MoveCapture{}, "", ErrSafetyCheckFailed
	}
	capture := in.Departure
	code := ForkCodeRetainedChanged
	use := func(snapshot moveSnapshot) {
		if snapshot.agreesWith(in.Departure.SnapshotExpectation(nil)) {
			code = ForkCodeRetainedMatching
		}
		// The restore takes tree-ish values. The retained checkout already shares this repository.
		capture.Head, capture.IndexCommit, capture.WorktreeCommit = snapshot.head, snapshot.indexTree, snapshot.worktreeTree
	}
	err := s.withRetainedCheckout(
		ctx,
		in.Retained,
		false,
		func(git moveGit, _ Workspace, _ Worktree, _ string) (err error) {
			if preview {
				return git.withTemporarySnapshot(ctx, true, func(_ moveGit, snapshot moveSnapshot) error {
					use(snapshot)
					return nil
				})
			}
			dir, err := os.MkdirTemp("", "compozy-fork-index-")
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
			snapshot, err := git.stableSnapshot(ctx, dir)
			if err != nil {
				return err
			}
			use(snapshot)
			return nil
		},
	)
	return capture, code, err
}

func (g moveGit) availableMoveForkBranch(ctx context.Context, source, moveID string) (string, error) {
	prefix := source + "-fork-"
	pattern := moveHeadsPrefix + prefix
	if err := g.command(ctx, "check-ref-format", pattern+"0000"); err != nil {
		return "", ErrRefInvalid
	}
	refs, err := g.run(ctx, "for-each-ref", "--format=%(refname)", pattern+"*")
	if err != nil {
		return "", err
	}
	taken := make(map[string]bool)
	for ref := range strings.FieldsSeq(refs) {
		suffix, _ := strings.CutPrefix(ref, pattern)
		suffix, _, _ = strings.Cut(suffix, "/")
		taken[suffix] = true
	}
	digest := sha256.Sum256([]byte(moveID))
	const suffixCount = 1 << 16
	first := int(binary.BigEndian.Uint16(digest[:2]))
	for offset := range suffixCount {
		suffix := fmt.Sprintf("%04x", (first+offset)%suffixCount)
		if !taken[suffix] {
			return prefix + suffix, nil
		}
	}
	return "", ErrNameTaken
}
