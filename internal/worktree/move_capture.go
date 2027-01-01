package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type CaptureOptions struct {
	BeforeSnapshotRefs func(context.Context, MoveCapture) error
	MoveID             string
	BundlePath         string
	MaxBundleBytes     int64 // Zero leaves sizing to the caller.
	KnownCommits       []string
}

type MoveCapture struct {
	Branch                            string
	Head, IndexCommit, WorktreeCommit string
	IndexTree, WorktreeTree           string
	BundlePath                        string
	BundleBytes                       int64
	BundleSHA256                      string
	Prerequisites                     []string
	UnpushedCommits, Staged, Unstaged int
	SelfContained                     bool

	MoveID           string
	RepositoryGitDir string
	MaxBundleBytes   int64
}

type MoveEstimate struct {
	Branch, Head                      string
	Bytes                             int64
	Candidates                        []string
	ShallowRoots                      []string            `json:",omitempty"`
	ShallowParents                    map[string][]string `json:",omitempty"`
	UnpushedCommits, Staged, Unstaged int
}

func (s *Service) EstimateMove(ctx context.Context, wt Worktree, limit int64, known []string) (MoveEstimate, error) {
	git, err := s.moveSourceGit(ctx, wt)
	if err != nil {
		return MoveEstimate{}, err
	}
	var estimate MoveEstimate
	err = git.withTemporarySnapshot(ctx, false, func(git moveGit, snapshot moveSnapshot) error {
		capture, err := git.commitMoveSnapshot(ctx, snapshot)
		if err != nil {
			return err
		}
		refs, err := git.run(ctx, "for-each-ref", "--format=%(objectname)", "refs/remotes/origin/")
		if err != nil {
			return err
		}
		// Remote-tracking tips may have advanced since preflight. Keep the commits
		// negotiated with the destination on the paths we verify at admission.
		candidates := append(strings.Fields(refs), known...)
		estimate, err = git.moveHistory(ctx, capture.Head, candidates)
		if err != nil {
			return fmt.Errorf("estimate move history: %w", err)
		}
		bytes, err := git.inspectUnpushedObjects(ctx, capture.WorktreeCommit)
		if err != nil {
			return err
		}
		estimate.Branch, estimate.Bytes = capture.Branch, bytes
		estimate.UnpushedCommits = capture.UnpushedCommits
		estimate.Staged, estimate.Unstaged = capture.Staged, capture.Unstaged
		return checkMoveBundleSize(bytes, limit, true)
	})
	return estimate, err
}

func (s *Service) moveSourceGit(ctx context.Context, wt Worktree) (moveGit, error) {
	git, err := s.moveGit(wt.Path)
	if err != nil {
		return moveGit{}, err
	}
	if _, err := s.commonDir(ctx, wt.Path); errors.Is(err, ErrWorkspaceNotGitBacked) {
		return moveGit{}, ErrMoveNotGit
	} else if err != nil {
		return moveGit{}, err
	}
	// A rebase detaches HEAD, so this check comes before the branch.
	if err := git.checkMoveOperation(ctx); err != nil {
		return moveGit{}, err
	}
	if _, err := git.moveHeadBranch(ctx); gitExitedWithCode(err, 1) {
		return moveGit{}, ErrMoveDetachedHead
	} else if err != nil {
		return moveGit{}, err
	}
	if _, err := s.MoveOrigin(ctx, wt.Path); err != nil {
		return moveGit{}, err
	}
	return git, nil
}

// checkMoveOperation refuses an open merge, cherry-pick, revert or rebase. A move carries commits and files, so the
// operation stays behind, and the next commit on the target loses the second parent of a merge.
func (g moveGit) checkMoveOperation(ctx context.Context) error {
	open, err := g.moveOperationOpen(ctx, "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD")
	if err != nil {
		return fmt.Errorf("read the open Git operation: %w", err)
	}
	if open {
		return refusal(ErrMoveOperationInProgress, MoveOperationAdvice)
	}
	return nil
}

func (g moveGit) moveOperationOpen(ctx context.Context, heads ...string) (bool, error) {
	for _, head := range heads {
		_, err := g.resolveMoveRef(ctx, head)
		if err == nil {
			return true, nil
		}
		if !gitExitedWithCode(err, 1) {
			return false, err
		}
	}
	for _, folder := range []string{"rebase-merge", "rebase-apply"} {
		path, err := g.moveGitPath(ctx, folder)
		if err != nil {
			return false, err
		}
		_, err = os.Lstat(path)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func (s *Service) CaptureForMove(ctx context.Context, wt Worktree, opts CaptureOptions) (_ MoveCapture, err error) {
	git, err := s.moveSourceGit(ctx, wt)
	if err != nil {
		return MoveCapture{}, err
	}
	refs, err := git.moveRefs(ctx, opts.MoveID)
	if err != nil {
		return MoveCapture{}, err
	}
	commonDir, err := s.commonDir(ctx, wt.Path)
	if err != nil {
		return MoveCapture{}, err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return MoveCapture{}, err
	}
	defer unlock()
	capture, err := git.captureStableSnapshot(ctx)
	if err != nil {
		return MoveCapture{}, err
	}
	if _, err := git.inspectUnpushedObjects(ctx, capture.WorktreeCommit); err != nil {
		return MoveCapture{}, err
	}
	capture.MoveID, capture.BundlePath, capture.MaxBundleBytes = opts.MoveID, opts.BundlePath, opts.MaxBundleBytes
	capture.RepositoryGitDir = commonDir
	if opts.BeforeSnapshotRefs != nil {
		if err := opts.BeforeSnapshotRefs(ctx, capture); err != nil {
			return MoveCapture{}, err
		}
	}
	if err := git.createMoveRefs(ctx, refs, capture); err != nil {
		return MoveCapture{}, err
	}
	result, err := git.buildMoveBundle(ctx, refs, capture, opts.KnownCommits)
	if err != nil {
		cleanupCtx := context.WithoutCancel(ctx)
		return MoveCapture{}, errors.Join(err, git.deleteMoveRefs(cleanupCtx, refs, capture))
	}
	return result, nil
}

func (g moveGit) captureStableSnapshot(ctx context.Context) (_ MoveCapture, err error) {
	directory, err := os.MkdirTemp("", "compozy-move-index-")
	if err != nil {
		return MoveCapture{}, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(directory)) }()
	snapshot, err := g.stableSnapshot(ctx, directory)
	if err != nil {
		return MoveCapture{}, err
	}
	return g.commitMoveSnapshot(ctx, snapshot)
}

func (g moveGit) commitMoveSnapshot(ctx context.Context, snapshot moveSnapshot) (MoveCapture, error) {
	if snapshot.branch == "" {
		return MoveCapture{}, ErrMoveDetachedHead
	}
	staged, err := g.changedPaths(ctx, snapshot.head, snapshot.indexTree)
	if err != nil {
		return MoveCapture{}, err
	}
	unstaged, err := g.changedPaths(ctx, snapshot.indexTree, snapshot.worktreeTree)
	if err != nil {
		return MoveCapture{}, err
	}
	ahead, err := g.value(ctx, "rev-list", "--count", snapshot.head, "--not", "--remotes=origin")
	if err != nil {
		return MoveCapture{}, err
	}
	var count int
	if _, err := fmt.Sscan(ahead, &count); err != nil {
		return MoveCapture{}, err
	}
	index, err := g.snapshotCommit(ctx, snapshot.indexTree, snapshot.head, "Compozy move index")
	if err != nil {
		return MoveCapture{}, err
	}
	worktree, err := g.snapshotCommit(ctx, snapshot.worktreeTree, index, "Compozy move worktree")
	if err != nil {
		return MoveCapture{}, err
	}
	return MoveCapture{
		Branch: snapshot.branch, Head: snapshot.head, IndexCommit: index, WorktreeCommit: worktree,
		IndexTree: snapshot.indexTree, WorktreeTree: snapshot.worktreeTree,
		UnpushedCommits: count, Staged: len(staged), Unstaged: len(unstaged),
	}, nil
}

func (g moveGit) inspectUnpushedObjects(ctx context.Context, tip string) (int64, error) {
	output, err := g.run(ctx, "rev-list", "--objects", "--no-object-names", tip, "--not", "--remotes=origin")
	if err != nil {
		return 0, err
	}
	objects, err := g.objectInfo(ctx, strings.Fields(output))
	if err != nil {
		return 0, err
	}
	var size int64
	var possiblePointers []string
	for oid, info := range objects {
		size += info.bytes
		if info.kind == gitBlob && info.bytes > 0 && info.bytes <= 1024 {
			possiblePointers = append(possiblePointers, oid)
		}
	}
	return size, g.refuseLFSPointers(ctx, possiblePointers)
}

func (g moveGit) refuseLFSPointers(ctx context.Context, oids []string) error {
	if len(oids) == 0 {
		return nil
	}
	// Bound each batch so tiny blobs from a large history need little memory.
	for start := 0; start < len(oids); start += 256 {
		batch := oids[start:min(start+256, len(oids))]
		raw, err := g.withInput(strings.Join(batch, "\n")+"\n").run(ctx, "cat-file", "--batch")
		if err != nil {
			return err
		}
		for range batch {
			header, rest, found := strings.Cut(raw, "\n")
			fields := strings.Fields(header)
			var size int
			if !found || len(fields) != 3 {
				return errors.New("worktree: invalid Git blob header")
			}
			if _, err := fmt.Sscan(fields[2], &size); err != nil || size < 0 || size >= len(rest) {
				return errors.New("worktree: invalid Git blob length")
			}
			blob := rest[:size]
			if isMoveLFSPointer(blob) {
				return ErrMoveLFSUnpushed
			}
			raw = rest[size+1:]
		}
	}
	return nil
}

func isMoveLFSPointer(blob string) bool {
	version, lines, _ := strings.Cut(blob, "\n")
	if strings.TrimSuffix(version, "\r") != "version https://git-lfs.github.com/spec/v1" {
		return false
	}
	for line := range strings.SplitSeq(lines, "\n") {
		if oid, ok := strings.CutPrefix(
			strings.TrimSuffix(line, "\r"),
			"oid sha256:",
		); ok && len(oid) == 64 &&
			moveOID(oid) {
			return true
		}
	}
	return false
}

// RebundleForMove reads the retained refs and publishes at c.BundlePath for the new attempt.
func (s *Service) RebundleForMove(
	ctx context.Context, wt Worktree, c MoveCapture, known []string,
) (MoveCapture, error) {
	git, err := s.moveSnapshotGit(wt, c)
	if err != nil {
		return MoveCapture{}, err
	}
	refs, err := git.moveRefs(ctx, c.MoveID)
	if err != nil {
		return MoveCapture{}, err
	}
	for i, oid := range c.moveOIDs() {
		current, err := git.value(ctx, "rev-parse", "--verify", refs[i])
		if err != nil || oid != current {
			return MoveCapture{}, errors.New("worktree: move snapshot refs changed")
		}
	}
	return git.buildMoveBundle(ctx, refs, c, known)
}

func (s *Service) DropMoveSnapshot(ctx context.Context, wt Worktree, capture MoveCapture) error {
	git, err := s.moveSnapshotGit(wt, capture)
	if err != nil {
		return err
	}
	refs, err := git.moveRefs(ctx, capture.MoveID)
	if err != nil {
		return err
	}
	return git.deleteMoveRefs(ctx, refs, capture)
}

// After capture only the private refs and objects are needed. Operate from Git's
// admin directory so export and ref cleanup never visit the workspace checkout.
func (s *Service) moveSnapshotGit(wt Worktree, capture MoveCapture) (moveGit, error) {
	if capture.RepositoryGitDir != "" {
		return s.moveGit(capture.RepositoryGitDir)
	}
	return s.moveGit(wt.Path)
}

func (g moveGit) moveRefs(ctx context.Context, moveID string) ([3]string, error) {
	if moveID == "" || filepath.Base(moveID) != moveID {
		return [3]string{}, errors.New("worktree: invalid move ID")
	}
	base := "refs/compozy/move/" + moveID + "/"
	refs := [3]string{base + "head", base + "index", base + "worktree"}
	return refs, g.command(ctx, "check-ref-format", refs[0])
}

func (c MoveCapture) moveOIDs() [3]string {
	return [3]string{c.Head, c.IndexCommit, c.WorktreeCommit}
}

func (g moveGit) createMoveRefs(ctx context.Context, refs [3]string, c MoveCapture) error {
	var commands strings.Builder
	for i, oid := range c.moveOIDs() {
		fmt.Fprintf(&commands, "create %s %s\n", refs[i], oid)
	}
	return g.withInput(commands.String()).command(ctx, "update-ref", "--stdin")
}

func (g moveGit) deleteMoveRefs(ctx context.Context, refs [3]string, c MoveCapture) error {
	var commands strings.Builder
	for i, oid := range c.moveOIDs() {
		if !moveOID(oid) {
			return errors.New("worktree: invalid snapshot object ID")
		}
		_, err := g.resolveMoveRef(ctx, refs[i])
		if gitExitedWithCode(err, 1) {
			continue
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(&commands, "delete %s %s\n", refs[i], oid)
	}
	if commands.Len() == 0 {
		return nil
	}
	return g.withInput(commands.String()).command(ctx, "update-ref", "--stdin")
}

func checkMoveBundleSize(size, limit int64, estimated bool) error {
	if limit > 0 && size > limit {
		return &ErrMoveBundleTooLarge{Size: size, Limit: limit, Estimated: estimated}
	}
	return nil
}

// DropManagedMoveSnapshot locates the private refs even after their checkout has been removed.
func (s *Service) DropManagedMoveSnapshot(ctx context.Context, wt Worktree, capture MoveCapture) error {
	ws, err := s.resolveProfileWorkspace(ctx, wt.WorkspaceID, wt.ProfileID)
	if err != nil {
		return err
	}
	common, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return err
	}
	unlock, err := s.locks.Acquire(ctx, common)
	if err != nil {
		return err
	}
	defer unlock()
	if capture.RepositoryGitDir != "" && capture.RepositoryGitDir != common {
		return ErrSafetyCheckFailed
	}
	capture.RepositoryGitDir = common
	return s.DropMoveSnapshot(ctx, Worktree{}, capture)
}
