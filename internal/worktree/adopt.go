package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// Adopt validates a discovered checkout under the repository lock before
// registering it for this profile or restoring its existing missing record.
func (s *Service) Adopt(ctx context.Context, profileID, workspaceID, candidatePath string) (*Worktree, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return nil, refusal(ErrRefInvalid, "profile_id is required")
	}
	if _, err := s.capability.Check(ctx); err != nil {
		return nil, err
	}
	workspace, err := s.resolveWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	canonicalCandidate, err := fileutil.CanonicalExistingDirectory(candidatePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, refusal(ErrAdoptionUnreadable, err.Error())
	}
	canonicalWorkspace, err := fileutil.CanonicalExistingDirectory(workspace.Root)
	if err != nil {
		return nil, fmt.Errorf("worktree: canonicalize workspace root: %w", err)
	}
	if canonicalCandidate == canonicalWorkspace {
		return nil, ErrAdoptionMainCheckout
	}
	if err := s.rejectAdoptionTrash(ctx, workspace, canonicalCandidate); err != nil {
		return nil, err
	}
	commonDir, err := s.commonDir(ctx, workspace.Root)
	if err != nil {
		return nil, err
	}
	release, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return nil, err
	}
	defer release()
	identity, matched, err := s.inspectAdoptionCandidate(ctx, workspace, canonicalCandidate, commonDir)
	if err != nil {
		return nil, err
	}
	existing, getErr := s.store.GetByPath(ctx, workspaceID, canonicalCandidate)
	if getErr == nil && existing != nil {
		if existing.ProfileID != profileID {
			return nil, ErrNotFound
		}
		return s.reuseAdoptedWorktree(ctx, existing, identity.adminGitDir)
	}
	if getErr != nil && !errors.Is(getErr, ErrNotFound) {
		return nil, fmt.Errorf("worktree: inspect adopted path: %w", getErr)
	}
	return s.insertAdoptedWorktree(ctx, profileID, workspaceID, canonicalCandidate, identity.adminGitDir, *matched)
}

func (s *Service) rejectAdoptionTrash(ctx context.Context, workspace Workspace, candidate string) error {
	trashRoots, err := s.trashRoots(ctx)
	if err != nil {
		s.logTrashError(err)
	}
	_, managedRoot := s.worktreeSettings(workspace)
	if managedRoot != "" {
		trashRoots = append(trashRoots, filepath.Join(managedRoot, trashDirectory))
	}
	for _, trash := range trashRoots {
		within, err := fileutil.PathWithinRoot(trash, candidate)
		if err != nil || within {
			return refusal(ErrAdoptionUnreadable, "candidate is inside a worktree trash directory")
		}
	}
	return nil
}

func (s *Service) insertAdoptedWorktree(
	ctx context.Context,
	profileID string,
	workspaceID string,
	candidatePath string,
	adminGitDir string,
	entry GitWorktree,
) (*Worktree, error) {
	rows, err := s.store.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("worktree: list adoption names: %w", err)
	}
	taken := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		taken[row.Name] = struct{}{}
	}
	baseName := discoveredLabel(entry)
	name := baseName
	for suffix := 2; ; suffix++ {
		if _, exists := taken[name]; !exists {
			break
		}
		name = fmt.Sprintf("%s-%d", baseName, suffix)
	}
	id, err := s.newID("wt")
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	item := Worktree{
		ProfileID: profileID,
		ID:        id, WorkspaceID: workspaceID, Name: name, Branch: entry.Branch,
		Path: candidatePath, GitDir: adminGitDir, State: StateReady,
		Origin: OriginAdopted, SetupState: SetupNone, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.Insert(ctx, item); err != nil {
		if existing, getErr := s.store.GetByPath(
			ctx,
			workspaceID,
			candidatePath,
		); getErr == nil &&
			existing != nil {
			if filepath.Clean(existing.GitDir) != adminGitDir {
				return nil, refusal(ErrAdoptionUnreadable, "adopted worktree identity changed")
			}
			return existing, nil
		}
		return nil, mapInsertError(err, item)
	}
	s.invalidateDiscovery(workspaceID)
	s.emit(ctx, EventAdopted, item)
	return &item, nil
}

// reuseAdoptedWorktree restores only the validated saved Git identity. A lost
// state swap succeeds only if the winning operation already made the row ready.
func (s *Service) reuseAdoptedWorktree(
	ctx context.Context,
	existing *Worktree,
	adminGitDir string,
) (*Worktree, error) {
	if filepath.Clean(existing.GitDir) != adminGitDir {
		return nil, refusal(ErrAdoptionUnreadable, "adopted worktree identity changed")
	}
	if existing.State != StateMissing {
		return existing, nil
	}
	now := s.now().UTC()
	swapped, err := s.store.CompareAndSwapState(
		ctx, existing.WorkspaceID, existing.ID, StateMissing, StateReady, now,
	)
	if err != nil {
		return nil, fmt.Errorf("worktree: restore adopted path: %w", err)
	}
	if !swapped {
		current, currentErr := s.store.Get(ctx, existing.WorkspaceID, existing.ID)
		if currentErr != nil {
			return nil, fmt.Errorf("worktree: reread adopted path: %w", currentErr)
		}
		if current == nil || current.State != StateReady {
			return nil, ErrNotReady
		}
		return current, nil
	}
	existing.State = StateReady
	existing.UpdatedAt = now
	s.invalidateDiscovery(existing.WorkspaceID)
	s.publishCatalogEvent(CatalogEventUpserted, *existing)
	return existing, nil
}

func (s *Service) inspectAdoptionCandidate(
	ctx context.Context,
	workspace Workspace,
	candidate string,
	commonDir string,
) (adoptionIdentity, *GitWorktree, error) {
	identity, err := s.validateAdoptionIdentity(ctx, candidate, commonDir)
	if err != nil {
		return adoptionIdentity{}, nil, err
	}
	entries, err := s.readWorktreeList(ctx, workspace.Root, commonDir)
	if err != nil {
		return adoptionIdentity{}, nil, refusal(ErrAdoptionUnreadable, err.Error())
	}
	var matched *GitWorktree
	for index := range entries {
		if canonicalComparablePath(entries[index].Path) == candidate {
			matched = &entries[index]
			break
		}
	}
	if matched == nil || matched.Main || matched.Bare || matched.Prunable {
		return adoptionIdentity{}, nil, refusal(ErrAdoptionUnreadable, "candidate is not an attached linked worktree")
	}
	if err := s.rejectCoreWorktreeRedirect(ctx, candidate); err != nil {
		return adoptionIdentity{}, nil, err
	}
	return identity, matched, nil
}

// rejectCoreWorktreeRedirect refuses a checkout whose Git config points its
// working tree elsewhere, so lifecycle operations never act on another directory.
func (s *Service) rejectCoreWorktreeRedirect(ctx context.Context, candidate string) error {
	// Git accepts whitespace as a directory name. Only the exit code proves presence.
	_, stderr, configErr := s.runner.Run(ctx, candidate, "config", "--get", "core.worktree")
	if configErr == nil {
		return refusal(ErrAdoptionUnreadable, "core.worktree redirects the checkout")
	}
	// Only exit code 1 with no diagnostic proves that the setting is absent.
	if !gitExitedWithCode(configErr, 1) || strings.TrimSpace(string(stderr)) != "" {
		return refusal(ErrAdoptionUnreadable, "core.worktree configuration is unreadable")
	}
	return nil
}

type adoptionIdentity struct {
	adminGitDir string
}

func (s *Service) validateAdoptionIdentity(
	ctx context.Context,
	candidate string,
	commonDir string,
) (adoptionIdentity, error) {
	dotGitPath := filepath.Join(candidate, ".git")
	info, err := os.Lstat(dotGitPath)
	if err != nil {
		return adoptionIdentity{}, refusal(ErrAdoptionUnreadable, "candidate .git metadata is unreadable")
	}
	if info.IsDir() {
		return adoptionIdentity{}, ErrAdoptionForeignRepo
	}
	rawPointer, err := os.ReadFile(dotGitPath)
	if err != nil {
		return adoptionIdentity{}, refusal(ErrAdoptionUnreadable, "candidate .git pointer is unreadable")
	}
	pointer := strings.TrimSpace(string(rawPointer))
	if !strings.HasPrefix(pointer, "gitdir:") {
		return adoptionIdentity{}, refusal(ErrAdoptionUnreadable, "candidate .git pointer is malformed")
	}
	adminPath := strings.TrimSpace(strings.TrimPrefix(pointer, "gitdir:"))
	if !filepath.IsAbs(adminPath) {
		adminPath = filepath.Join(candidate, adminPath)
	}
	adminPath, err = filepath.Abs(filepath.Clean(adminPath))
	if err != nil {
		return adoptionIdentity{}, refusal(ErrAdoptionUnreadable, "linked-worktree admin directory is invalid")
	}
	adminGitDir, err := validateAdoptionAdminPath(adminPath, commonDir)
	if err != nil {
		return adoptionIdentity{}, err
	}
	//nolint:gosec // Reads Git metadata to verify the identity of the operator-chosen worktree.
	commonPointer, err := os.ReadFile(filepath.Join(adminGitDir, "commondir"))
	linkedCommonPath := ""
	switch {
	case err == nil:
		linkedCommonPath = filepath.Join(adminGitDir, strings.TrimSpace(string(commonPointer)))
	case errors.Is(err, os.ErrNotExist):
		stdout, stderr, fallbackErr := s.runner.Run(
			ctx, candidate, "rev-parse", "--path-format=absolute", "--git-common-dir",
		)
		if fallbackErr != nil {
			return adoptionIdentity{}, refusal(
				ErrAdoptionUnreadable,
				"linked-worktree commondir is unreadable: "+strings.TrimSpace(string(stderr)),
			)
		}
		linkedCommonPath = strings.TrimSpace(string(stdout))
	default:
		return adoptionIdentity{}, refusal(ErrAdoptionUnreadable, "linked-worktree commondir is unreadable")
	}
	linkedCommon, err := fileutil.CanonicalExistingDirectory(linkedCommonPath)
	if err != nil || linkedCommon != commonDir {
		return adoptionIdentity{}, ErrAdoptionForeignRepo
	}
	//nolint:gosec // Reads Git metadata to verify the identity of the operator-chosen worktree.
	backlink, err := os.ReadFile(filepath.Join(adminGitDir, "gitdir"))
	if err != nil {
		return adoptionIdentity{}, refusal(ErrAdoptionUnreadable, "linked-worktree backlink is unreadable")
	}
	backlinkPath := strings.TrimSpace(string(backlink))
	if !filepath.IsAbs(backlinkPath) {
		backlinkPath = filepath.Join(adminGitDir, backlinkPath)
	}
	backlinkAbs, err := filepath.Abs(filepath.Clean(backlinkPath))
	if err != nil {
		return adoptionIdentity{}, refusal(ErrAdoptionUnreadable, "linked-worktree backlink is invalid")
	}
	canonicalBacklink, err := filepath.EvalSymlinks(backlinkAbs)
	if err != nil || canonicalBacklink != filepath.Join(candidate, ".git") {
		return adoptionIdentity{}, refusal(
			ErrAdoptionUnreadable,
			"linked-worktree backlink does not match the candidate",
		)
	}
	return adoptionIdentity{adminGitDir: adminGitDir}, nil
}

func validateAdoptionAdminPath(adminPath string, commonDir string) (string, error) {
	adminRoot, err := worktreeAdminRoot(commonDir)
	if err != nil {
		return "", refusal(ErrAdoptionUnreadable, "linked-worktree admin root is invalid")
	}
	lexicallyContained, lexicalErr := fileutil.PathWithinRoot(filepath.Join(commonDir, "worktrees"), adminPath)
	adminGitDir, err := fileutil.CanonicalExistingDirectory(adminPath)
	if err != nil {
		return "", refusal(ErrAdoptionUnreadable, "linked-worktree admin directory is unreadable")
	}
	contained, err := fileutil.PathWithinRoot(adminRoot, adminGitDir)
	if err == nil && contained && adminGitDir != adminRoot {
		return adminGitDir, nil
	}
	if lexicalErr == nil && lexicallyContained {
		return "", refusal(ErrAdoptionUnreadable, "linked-worktree admin directory escapes the repository")
	}
	modulesRoot := filepath.Join(commonDir, "modules")
	if inModules, modulesErr := fileutil.PathWithinRoot(modulesRoot, adminGitDir); modulesErr == nil && inModules {
		return "", refusal(ErrAdoptionUnreadable, "candidate is a submodule checkout")
	}
	return "", ErrAdoptionForeignRepo
}
