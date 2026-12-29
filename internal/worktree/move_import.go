package worktree

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type ImportInput struct {
	Capture            MoveCapture
	TargetBranch       string
	BranchKey          string
	Create             CreateOptions
	OnStep             func(context.Context, string) error
	BeforeBranchUpdate func(context.Context, MoveBranchUpdate) error
	// AfterRestoreFile runs after a raw checkout entry has been written and closed.
	AfterRestoreFile func(context.Context, string) error
}

type MoveBranchUpdate struct {
	WorktreeID, Branch, Old, New string
}

func (in ImportInput) step(ctx context.Context, step string) error {
	if in.OnStep == nil {
		return nil
	}
	return in.OnStep(ctx, step)
}

// PlanMoveBranch returns the name to bind at admission. Root occupancy derives a name from branchKey.
func (s *Service) PlanMoveBranch(ctx context.Context, ws Workspace, branch, branchKey string) (string, error) {
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return "", err
	}
	commonDir, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return "", err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return "", err
	}
	defer unlock()
	return s.planMoveBranch(ctx, git, ws, commonDir, branch, branchKey)
}

func (s *Service) planMoveBranch(
	ctx context.Context, git moveGit, ws Workspace, commonDir, branch, branchKey string,
) (string, error) {
	if strings.HasPrefix(branch, "-") || git.command(ctx, "check-ref-format", moveHeadsPrefix+branch) != nil {
		return "", ErrRefInvalid
	}
	root, err := canonicalFuturePath(ws.Root)
	if err != nil {
		return "", err
	}
	entries, err := s.readWorktreeList(ctx, ws.Root, commonDir)
	if err != nil {
		return "", err
	}
	target := branch
	for _, entry := range entries {
		if entry.Branch == branch && filepath.Clean(entry.Path) == root {
			target = derivedMoveBranch(branch, branchKey)
			break
		}
	}
	for _, entry := range entries {
		if entry.Branch == target {
			return "", &ErrMoveBranchHeld{Path: entry.Path, Local: entry.HeadSHA}
		}
	}
	return target, nil
}

func derivedMoveBranch(branch, branchKey string) string {
	digest := sha256.Sum256([]byte(branchKey))
	return fmt.Sprintf("%s-moved-%x", branch, digest[:2])
}

func (s *Service) ImportMove(ctx context.Context, ws Workspace, in ImportInput) (Worktree, error) {
	if strings.TrimSpace(in.Create.ProfileID) == "" {
		return Worktree{}, refusal(ErrRefInvalid, "profile_id is required")
	}
	if _, err := s.capability.Check(ctx); err != nil {
		return Worktree{}, err
	}
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return Worktree{}, err
	}
	commonDir, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return Worktree{}, err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return Worktree{}, err
	}
	defer unlock()
	if err := in.step(ctx, "verifying"); err != nil {
		return Worktree{}, err
	}
	if err := git.verifyMoveBundle(ctx, in.Capture); err != nil {
		return Worktree{}, err
	}
	if err := in.step(ctx, "importing"); err != nil {
		return Worktree{}, err
	}
	if err := git.importMoveBundle(ctx, in.Capture); err != nil {
		return Worktree{}, err
	}
	return s.materializeMove(ctx, git, ws, commonDir, in)
}

func (g moveGit) importMoveBundle(ctx context.Context, capture MoveCapture) error {
	// Unbundle imports the objects without updating remote-tracking or temporary refs.
	if err := g.command(
		ctx,
		"-c",
		"fetch.fsckObjects=true",
		"bundle",
		"unbundle",
		capture.BundlePath,
	); err != nil {
		return err
	}
	return g.validateMoveCommits(ctx, capture)
}

func (s *Service) materializeMove(
	ctx context.Context, git moveGit, ws Workspace, commonDir string, in ImportInput,
) (_ Worktree, err error) {
	key := cmp.Or(in.BranchKey, in.Capture.MoveID)
	// A move already admitted before the upgrade may have bound the old suffix.
	if in.TargetBranch == derivedMoveBranch(in.Capture.Branch, in.Capture.MoveID) {
		key = in.Capture.MoveID
	}
	branch, err := s.planMoveBranch(ctx, git, ws, commonDir, in.Capture.Branch, key)
	if err != nil {
		return Worktree{}, err
	}
	if in.TargetBranch != "" && in.TargetBranch != branch {
		return Worktree{}, ErrMoveBranchRace
	}
	return s.materializeMoveCheckout(ctx, git, ws, commonDir, branch, in, false)
}

func (s *Service) materializeMoveCheckout(
	ctx context.Context, git moveGit, ws Workspace, commonDir, branch string, in ImportInput, newBranch bool,
) (_ Worktree, err error) {
	if err := s.refuseRemovingBranch(ctx, ws.ID, branch); err != nil {
		return Worktree{}, err
	}
	options := in.Create
	options.ExistingBranch, options.DeferSetup = branch, true
	if options.Name, err = s.availableMoveName(ctx, ws.ID, options.Name); err != nil {
		return Worktree{}, err
	}
	item, err := s.prepareCreate(ctx, ws, options)
	if err != nil {
		return Worktree{}, err
	}
	if existing, err := s.store.Get(ctx, ws.ID, item.ID); err == nil && existing != nil {
		return Worktree{}, ErrNameTaken
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return Worktree{}, err
	}
	update, err := git.planMoveBranchUpdate(ctx, item, in.Capture.Head)
	if err != nil {
		return Worktree{}, err
	}
	if newBranch && update.Old != "" {
		return Worktree{}, ErrMoveBranchRace
	}
	if in.BeforeBranchUpdate != nil {
		if err := in.BeforeBranchUpdate(ctx, update); err != nil {
			return Worktree{}, err
		}
	}
	if err := git.applyMoveBranchUpdate(ctx, update); err != nil {
		return Worktree{}, err
	}
	defer func() {
		if err == nil || errors.Is(err, errCreationOwnershipLost) {
			return
		}
		cleanupCtx := context.WithoutCancel(ctx)
		if rollbackErr := s.rollbackMoveCheckout(cleanupCtx, ws, commonDir, item.ID); rollbackErr != nil {
			err = errors.Join(err, rollbackErr)
			return
		}
		err = errors.Join(err, git.undoMoveBranchUpdate(cleanupCtx, update))
	}()

	created, err := s.createUnderLock(ctx, ws, commonDir, item, options)
	if err != nil {
		return Worktree{}, err
	}
	if created.CreatedHead != in.Capture.Head {
		return Worktree{}, ErrMoveBranchRace
	}
	if err := s.restoreAndSetupMove(ctx, ws, commonDir, created, in); err != nil {
		return Worktree{}, err
	}
	return *created, nil
}

// availableMoveName keeps the requested worktree name unless a registry row holds it.
// A return to the origin computer finds the retained checkout under the same name.
func (s *Service) availableMoveName(ctx context.Context, workspaceID, name string) (string, error) {
	base := DeriveNames(name).Directory
	if base == "" {
		return name, nil
	}
	rows, err := s.store.List(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("worktree: list names: %w", err)
	}
	taken := make(map[string]bool, len(rows))
	for _, row := range rows {
		taken[row.Name] = true
	}
	candidate := base
	for suffix := 2; taken[candidate]; suffix++ {
		candidate = fmt.Sprintf("%s-%d", base, suffix)
	}
	return candidate, nil
}

func (s *Service) restoreAndSetupMove(
	ctx context.Context, ws Workspace, commonDir string, item *Worktree, in ImportInput,
) error {
	if err := in.step(ctx, "restoring"); err != nil {
		return err
	}
	git, err := s.moveGit(item.Path)
	if err != nil {
		return err
	}
	head, err := git.resolveMoveRef(ctx, "HEAD")
	if err != nil {
		return err
	}
	branch, err := git.moveHeadBranch(ctx)
	if err != nil || head != in.Capture.Head || branch != moveHeadsPrefix+item.Branch {
		return errors.Join(ErrMoveBranchRace, err)
	}
	if in.Capture.WorktreeCommit != "" {
		if err := git.restoreMoveProjection(ctx, in.Capture, in.AfterRestoreFile); err != nil {
			return err
		}
	}
	if err := in.step(ctx, "restored"); err != nil {
		return err
	}
	if err := in.step(ctx, "setup_running"); err != nil {
		return err
	}
	if err := s.runDeferredSetup(ctx, ws, commonDir, item); err != nil {
		return err
	}
	return in.step(ctx, "setup_done")
}

func (g moveGit) validateMoveCommits(ctx context.Context, c MoveCapture) error {
	for _, pair := range [][2]string{{c.WorktreeCommit, c.IndexCommit}, {c.IndexCommit, c.Head}} {
		output, err := g.value(ctx, "rev-list", "--parents", "--max-count=1", pair[0], "--")
		if err != nil {
			return err
		}
		if output != pair[0]+" "+pair[1] {
			return errors.New("worktree: invalid snapshot ancestry")
		}
	}
	return nil
}

func (g moveGit) planMoveBranchUpdate(ctx context.Context, item Worktree, incoming string) (MoveBranchUpdate, error) {
	old, err := g.resolveMoveRef(ctx, moveHeadsPrefix+item.Branch)
	if gitExitedWithCode(err, 1) {
		old = ""
	} else if err != nil {
		return MoveBranchUpdate{}, err
	}
	if old != "" && old != incoming {
		err := g.command(ctx, "merge-base", "--is-ancestor", old, incoming)
		if gitExitedWithCode(err, 1) {
			return MoveBranchUpdate{}, &ErrMoveBranchDiverged{Local: old, Incoming: incoming}
		}
		if err != nil {
			return MoveBranchUpdate{}, err
		}
	}
	return MoveBranchUpdate{WorktreeID: item.ID, Branch: item.Branch, Old: old, New: incoming}, nil
}

func (g moveGit) applyMoveBranchUpdate(ctx context.Context, update MoveBranchUpdate) error {
	old := update.Old
	if old == "" {
		old = strings.Repeat("0", len(update.New))
	}
	command := fmt.Sprintf("option no-deref\nupdate refs/heads/%s %s %s\n", update.Branch, update.New, old)
	if update.Old == update.New {
		command = fmt.Sprintf("option no-deref\nverify refs/heads/%s %s\n", update.Branch, old)
	}
	args := []string{"-c", "user.name=Compozy", "-c", "user.email=move@compozy.local", "update-ref", "--stdin"}
	if update.Old != update.New {
		args = append(args, "--create-reflog", "-m", update.reflogMessage())
	}
	if err := g.withInput(command).command(ctx, args...); err != nil {
		return errors.Join(ErrMoveBranchRace, err)
	}
	return nil
}

func (g moveGit) undoMoveBranchUpdate(ctx context.Context, update MoveBranchUpdate) error {
	if update.Old == update.New {
		return nil
	}
	ref := moveHeadsPrefix + update.Branch
	current, err := g.resolveMoveRef(ctx, ref)
	if gitExitedWithCode(err, 1) {
		return nil
	}
	if err != nil {
		return err
	}
	if current != update.New {
		return nil
	}
	message, err := g.value(ctx, "reflog", "show", "--max-count=1", "--format=%gs", ref)
	if err != nil || message != update.reflogMessage() {
		return err
	}
	// A newly checked out branch may have been claimed by an external Git process.
	list, err := g.run(ctx, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return err
	}
	entries, err := ParseWorktreeList([]byte(list))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Branch == update.Branch {
			return refusal(ErrBranchHeld, entry.Path)
		}
	}
	if update.Old == "" {
		return g.command(ctx, "update-ref", "--no-deref", "-d", ref, update.New)
	}
	return g.command(ctx, "update-ref", "--no-deref", ref, update.Old, update.New)
}

func (update MoveBranchUpdate) reflogMessage() string {
	return "compozy move import " + update.WorktreeID
}

func (s *Service) RollbackMoveImport(ctx context.Context, ws Workspace, update MoveBranchUpdate) error {
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return err
	}
	if !moveOID(update.New) || (update.Old != "" && !moveOID(update.Old)) ||
		git.command(ctx, "check-ref-format", moveHeadsPrefix+update.Branch) != nil {
		return ErrRefInvalid
	}
	commonDir, err := s.commonDir(ctx, ws.Root)
	if err != nil {
		return err
	}
	unlock, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.rollbackMoveCheckout(ctx, ws, commonDir, update.WorktreeID); err != nil {
		return err
	}
	return git.undoMoveBranchUpdate(ctx, update)
}

func (s *Service) rollbackMoveCheckout(ctx context.Context, ws Workspace, commonDir, id string) error {
	item, err := s.store.Get(ctx, ws.ID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && item == nil) {
		return nil
	}
	if err != nil {
		return err
	}
	switch item.State {
	case StateReady:
		presence, _, err := s.validateRemovalIdentity(ctx, *item, commonDir)
		if err != nil {
			return err
		}
		if presence == checkoutOrphaned {
			return ErrCheckoutOrphaned
		}
		if err := s.requireNoBoundSession(ctx, *item); err != nil {
			return err
		}
		if err := s.rollbackCheckout(ctx, ws.Root, commonDir, *item); err != nil {
			return err
		}
		if err := s.finishRemoval(ctx, ws, *item, removalMode{keepBranch: true}); err != nil {
			return err
		}
		// A retried prepare binds the same branch and checkout name. Release that name
		// while retaining the abandoned attempt's worktree history.
		return s.Dismiss(ctx, ws.ID, item.ID)
	case StatePending:
		if s.locks.checkoutQueued(commonDir, *item) {
			return ErrOperationInProgress
		}
		if err := s.rollbackCreate(ctx, ws, commonDir, *item); err != nil {
			return err
		}
		if err := s.store.DeletePending(ctx, ws.ID, id); err != nil {
			return err
		}
		s.invalidateDiscovery(ws.ID)
		s.publishCatalogEvent(CatalogEventDeleted, *item)
		return nil
	case StateRemoved:
		return s.Dismiss(ctx, ws.ID, item.ID)
	case StateDismissed:
		return nil
	default:
		return ErrNotReady
	}
}

// MoveBranchState inspects an existing target branch without updating it.
func (s *Service) MoveBranchState(ctx context.Context, ws Workspace, branch, incoming string) (string, error) {
	git, err := s.moveGit(ws.Root)
	if err != nil {
		return "", err
	}
	old, err := git.resolveMoveRef(ctx, moveHeadsPrefix+branch)
	switch {
	case gitExitedWithCode(err, 1):
		return "absent", nil
	case err != nil:
		return "", err
	case old == incoming:
		return "equal", nil
	}
	// The incoming commit can still be private to the source. Import validates ancestry
	// after unbundling, before updating any branch.
	id, decodeErr := hex.DecodeString(incoming)
	if decodeErr != nil || len(id) != 20 && len(id) != sha256.Size ||
		git.command(ctx, "cat-file", "-e", incoming+"^{commit}") != nil {
		return "unknown", nil
	}
	if _, err := git.planMoveBranchUpdate(ctx, Worktree{Branch: branch}, incoming); err != nil {
		return "", err
	}
	return "fast_forward", nil
}
