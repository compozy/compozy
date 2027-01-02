package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/procutil"
)

// logErrorKey names the structured log attribute carrying the primary cause.
const (
	logErrorKey      = "error"
	logWorktreeIDKey = "worktree_id"
)

// creationFailedPayload extends the lifecycle payload with the failed phase
// and the redacted cause recorded on the row.
type creationFailedPayload struct {
	HookWorktree
	PendingPhase PendingPhase `json:"pending_phase,omitempty"`
	Error        string       `json:"error"`
}

// rollbackCreate undoes one creation's Git artifacts in dependency order. The
// checkout and its Git admin entry go first; the branch is deleted only when
// this creation minted it and the checkout is gone, so an incomplete rollback
// never leaves a registered worktree on a dangling branch ref.
func (s *Service) rollbackCreate(
	ctx context.Context,
	workspace Workspace,
	commonDir string,
	item Worktree,
) error {
	if item.State == StatePending && item.PendingPhase == PhaseNone {
		return nil
	}
	if !checkoutStarted(item) && !item.CreatedBranch {
		return nil
	}
	targets, err := s.creationRollbackTargets(ctx, workspace.Root, commonDir, item)
	if err != nil {
		return err
	}
	if checkoutStarted(item) {
		if err := s.rollbackCheckout(ctx, workspace.Root, commonDir, item, targets.checkout != nil); err != nil {
			return err
		}
	}
	return s.rollbackCreatedBranch(ctx, workspace.Root, commonDir, targets.ref, item.CreatedHead)
}

type rollbackTargets struct {
	checkout *GitWorktree
	ref      string
}

// Decide which artifacts belong to the creation before removing either one.
// A failed list must leave a ready checkout available for another undo attempt.
func (s *Service) creationRollbackTargets(
	ctx context.Context, root, commonDir string, item Worktree,
) (rollbackTargets, error) {
	var targets rollbackTargets
	if !creationInRepository(item, commonDir) {
		return targets, errCheckoutReplaced
	}
	entries, err := s.readWorktreeList(ctx, root, commonDir)
	if err != nil {
		return targets, err
	}
	if len(entries) == 0 {
		return targets, errors.New("worktree: Git returned no checkouts during rollback")
	}
	created := item.CreatedBranch && item.CreatedHead != ""
	for i := range entries {
		entry := &entries[i]
		if canonicalComparablePath(entry.Path) != item.Path {
			if created && entry.Branch == item.Branch {
				return targets, fmt.Errorf("worktree: branch %s is checked out elsewhere: %w",
					item.Branch, refusal(ErrBranchHeld, entry.Path))
			}
			continue
		}
		if !checkoutStarted(item) || targets.checkout != nil || entry.Main {
			return targets, errCheckoutReplaced
		}
		if entry.Locked && entry.LockReason != gitAddLockReason {
			return targets, errCheckoutReplaced
		}
		initializing := item.PendingPhase == PhaseCheckout && entry.Branch == "" && entry.Locked
		if entry.Branch != item.Branch && !initializing {
			return targets, fmt.Errorf(
				"worktree: %s is checked out on another branch: %w",
				item.Path,
				errCheckoutReplaced,
			)
		}
		targets.checkout = entry
	}
	if created {
		targets.ref, err = s.createdBranchRef(ctx, root, commonDir, item)
	}
	return targets, err
}

// An absent ref needs no cleanup. A symbolic replacement belongs to another writer, even at the same commit.
func (s *Service) createdBranchRef(ctx context.Context, root, commonDir string, item Worktree) (string, error) {
	ref := "refs/heads/" + item.Branch
	refs, stderr, err := s.runner.Run(ctx, root, gitDirFlag, commonDir,
		"for-each-ref", "--format=%(refname) %(objectname) %(symref)", ref)
	if err != nil {
		return "", fmt.Errorf("worktree: read branch for creation rollback: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048), err)
	}
	// Git also lists descendants of the requested ref.
	for line := range strings.Lines(string(refs)) {
		name, head, _ := strings.Cut(line, " ")
		if name != ref {
			continue
		}
		if strings.TrimSpace(head) != item.CreatedHead {
			return "", fmt.Errorf("worktree: branch %s changed after creation", item.Branch)
		}
		return ref, nil
	}
	return "", nil
}

func (s *Service) rollbackCreatedBranch(ctx context.Context, root, commonDir, ref, head string) error {
	if ref == "" {
		return nil
	}
	if _, stderr, err := s.runner.Run(
		ctx, root, gitDirFlag, commonDir, "update-ref", "--no-deref", "-d", ref, head,
	); err != nil {
		return fmt.Errorf(
			"worktree: roll back branch: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048), err,
		)
	}
	return nil
}

// The linked entry can disappear before recovery. Compare its recorded parent
// with the current admin root without requiring the entry to exist.
func creationInRepository(item Worktree, commonDir string) bool {
	if item.PendingPhase == PhaseBranch {
		return item.GitDir == "" || item.GitDir == commonDir
	}
	adminRoot, err := worktreeAdminRoot(commonDir)
	if err != nil {
		return false
	}
	if item.GitDir == "" {
		// Older rows had no Git directory before checkout.
		return true
	}
	if item.GitDir == commonDir {
		return item.PendingPhase == PhaseCheckout
	}
	return filepath.Dir(item.GitDir) == adminRoot
}

func checkoutStarted(item Worktree) bool {
	switch item.PendingPhase {
	case PhaseBranch:
		return false
	case PhaseCheckout, PhaseCopy, PhaseSetup:
		return true
	default:
		return item.GitDir != ""
	}
}

// rollbackCheckout removes the checkout and its Git admin entry. An
// interrupted `git worktree add` leaves the entry locked as "initializing", so
// a pending creation passes the second --force Git requires for locked trees;
// any other row keeps the single force a ready checkout's rollback uses.
func (s *Service) rollbackCheckout(
	ctx context.Context, root, commonDir string, item Worktree, registered bool,
) error {
	forces := 1
	if item.State == StatePending {
		forces = 2
	}
	removeErr := s.removeCreatedCheckout(ctx, root, commonDir, item.Path, forces)
	if removeErr == nil || registered || item.PendingPhase != PhaseCheckout ||
		errors.Is(removeErr, procutil.ErrCommandNotReaped) {
		return removeErr
	}
	if _, err := os.Lstat(item.Path); err != nil {
		return removeErr
	}
	if err := s.removePartialCheckout(ctx, root, commonDir, item); err != nil {
		return errors.Join(err, removeErr)
	}
	return nil
}

// removeCreatedCheckout runs `git worktree remove` with the given number of
// --force flags. Git refuses to remove an entry whose directory is already
// gone; that entry is dropped directly once nothing on disk can still use it.
func (s *Service) removeCreatedCheckout(ctx context.Context, root, commonDir, path string, forces int) error {
	args := []string{gitDirFlag, commonDir, worktreeDescriptorName, exitRemoveAction}
	for range forces {
		args = append(args, "--force")
	}
	_, stderr, err := s.runCheckoutRemoval(ctx, root, append(args, path)...)
	if err == nil {
		return nil
	}
	removeErr := fmt.Errorf(
		"worktree: roll back checkout: %s: %w",
		diagnostics.RedactAndBound(string(stderr), 2048), err,
	)
	if _, statErr := os.Lstat(path); statErr == nil {
		return removeErr
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return errors.Join(removeErr, fmt.Errorf("worktree: inspect checkout rollback path: %w", statErr))
	}
	// Git refused only because the directory is gone; the entry is all that is left.
	if err := dropCheckoutAdminEntries(commonDir, path); err != nil {
		return errors.Join(removeErr, err)
	}
	return nil
}

// dropCheckoutAdminEntries deletes the admin entries under commonDir whose
// gitdir backlink names path/.git. Callers first prove path is absent. Git
// names an entry after the checkout's base name, adding digits on collision;
// such an entry whose backlink cannot be read could still be this checkout's,
// so it is reported instead of being treated as removed.
func dropCheckoutAdminEntries(commonDir, path string) error {
	adminRoot, err := worktreeAdminRoot(commonDir)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(adminRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("worktree: list Git admin entries: %w", err)
	}
	want := filepath.Join(filepath.Clean(path), ".git")
	base := filepath.Base(path)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		adminPath := filepath.Join(adminRoot, entry.Name())
		raw, readErr := os.ReadFile(filepath.Join(adminPath, "gitdir"))
		if readErr != nil {
			if adminEntryNamedFor(entry.Name(), base) {
				return fmt.Errorf("worktree: verify Git admin entry %s: %w", entry.Name(), readErr)
			}
			continue
		}
		backlink := strings.TrimSpace(string(raw))
		if !filepath.IsAbs(backlink) {
			backlink = filepath.Join(adminPath, backlink)
		}
		if filepath.Clean(backlink) != want {
			continue
		}
		if err := os.RemoveAll(adminPath); err != nil {
			return fmt.Errorf("worktree: drop Git admin entry: %w", err)
		}
	}
	return nil
}

func adminEntryNamedFor(name, base string) bool {
	return adminEntryWithSuffix(name, base) || adminEntryWithSuffix(name, gitAdminBasename(base))
}

func adminEntryWithSuffix(name, base string) bool {
	suffix, ok := strings.CutPrefix(name, base)
	if !ok || base == "" {
		return false
	}
	for _, r := range suffix {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// New Git versions sanitize the basename as a ref component before adding a numeric suffix.
func gitAdminBasename(base string) string {
	name := make([]byte, 0, len(base))
	for i := range len(base) {
		ch := base[i]
		switch {
		case ch <= ' ' || ch == 0x7f || strings.ContainsRune(":?[\\^~*", rune(ch)):
			ch = '-'
		case ch == '.' && i == 0:
			ch = '-'
		case ch == '.' && i > 0 && base[i-1] == '.':
			continue
		case ch == '{' && i > 0 && base[i-1] == '@':
			name[len(name)-1] = '-'
		}
		name = append(name, ch)
	}
	sanitized := string(name)
	for strings.HasSuffix(sanitized, ".lock") {
		sanitized = strings.TrimSuffix(sanitized, ".lock")
	}
	return sanitized
}

// recordCreateFailure keeps a failed creation visible as a failed row with its
// cause until dismissal, then reports it through a structured log, the
// worktree.creation_failed lifecycle event, and the catalog stream. An
// incomplete rollback is recorded separately so boot reconciliation retries
// it. A row the store cannot settle stays pending for boot reconciliation.
func (s *Service) recordCreateFailure(ctx context.Context, item Worktree, cause, rollbackErr error) error {
	item.CreateError, item.CreateRollbackError = createFailureMessages(item.PendingPhase, cause, rollbackErr)
	now := s.now().UTC()
	recordErr := s.store.FailCreate(
		ctx, item.WorkspaceID, item.ID, item.CreateError, item.CreateRollbackError, now,
	)
	s.logCreateFailure(ctx, item, cause, rollbackErr, recordErr)
	if recordErr != nil {
		return fmt.Errorf("worktree: record failed creation: %w", recordErr)
	}
	item.State, item.UpdatedAt = StateFailed, now
	message := item.CreateFailure()
	s.invalidateDiscovery(item.WorkspaceID)
	s.emitWithPayload(ctx, EventCreationFailed, item, creationFailedPayload{
		HookWorktree: eventPayloadFromWorktree(item, ""), PendingPhase: item.PendingPhase, Error: message,
	})
	s.publishCatalogFailure(item, errors.New(message))
	return nil
}

func (s *Service) logCreateFailure(ctx context.Context, item Worktree, cause, rollbackErr, recordErr error) {
	attrs := []any{
		"workspace_id", item.WorkspaceID, logWorktreeIDKey, item.ID, "phase", string(item.PendingPhase),
		logErrorKey, diagnostics.RedactAndBound(fmt.Sprint(cause), setupDiagnosticLimit),
	}
	if rollbackErr == nil && recordErr == nil {
		s.logger.WarnContext(ctx, "worktree creation failed and was rolled back", attrs...)
		return
	}
	if rollbackErr != nil {
		attrs = append(attrs, "rollback_error", diagnostics.RedactAndBound(rollbackErr.Error(), setupDiagnosticLimit))
	}
	if recordErr != nil {
		attrs = append(attrs, "record_error", diagnostics.RedactAndBound(recordErr.Error(), setupDiagnosticLimit))
	}
	s.logger.ErrorContext(ctx, "worktree creation failed and its rollback is incomplete", attrs...)
}

// createFailureMessages bounds the cause and the rollback error separately so
// neither can crowd the other out of the recorded failure.
func createFailureMessages(phase PendingPhase, cause, rollbackErr error) (string, string) {
	message := fmt.Sprint(cause)
	if phase != PhaseNone {
		message = string(phase) + " phase failed: " + message
	}
	rollback := ""
	if rollbackErr != nil {
		rollback = diagnostics.RedactAndBound(rollbackErr.Error(), setupDiagnosticLimit)
	}
	return diagnostics.RedactAndBound(message, setupDiagnosticLimit), rollback
}
