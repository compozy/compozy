package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// WorktreeResolver resolves one ready worktree within its parent workspace.
type WorktreeResolver interface {
	ResolveSessionWorktree(ctx context.Context, workspaceRegistryID, ref string) (id, root string, err error)
}

func (m *Manager) resolveSessionWorktree(
	ctx context.Context,
	workspaceID string,
	ref string,
) (id string, root string, err error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", "", nil
	}
	if m == nil || m.worktreeResolver == nil {
		return "", "", errors.New("session: worktree resolver is required")
	}
	id, root, err = m.worktreeResolver.ResolveSessionWorktree(ctx, strings.TrimSpace(workspaceID), ref)
	if err != nil {
		return "", "", err
	}
	id = strings.TrimSpace(id)
	root = strings.TrimSpace(root)
	if id == "" || root == "" {
		return "", "", errors.New("session: worktree resolver returned an incomplete binding")
	}
	return id, root, nil
}

func (m *Manager) revalidateSessionWorktree(ctx context.Context, spec *sessionStartSpec) error {
	if spec == nil || strings.TrimSpace(spec.worktreeID) == "" {
		return nil
	}
	id, root, err := m.resolveSessionWorktree(ctx, spec.workspace.ID, spec.worktreeID)
	if err != nil {
		return err
	}
	originalRoot, err := canonicalDirectory(spec.worktreeRoot)
	if err != nil {
		return fmt.Errorf("session: canonicalize selected worktree root: %w", err)
	}
	resolvedRoot, err := canonicalDirectory(root)
	if err != nil {
		return fmt.Errorf("session: canonicalize current worktree root: %w", err)
	}
	if id != spec.worktreeID || resolvedRoot != originalRoot {
		return fmt.Errorf("%w: worktree binding changed before runtime start", ErrValidation)
	}
	return nil
}

func (s *sessionStartSpec) executionRoot() string {
	if s == nil {
		return ""
	}
	if root := strings.TrimSpace(s.worktreeRoot); root != "" {
		return root
	}
	return strings.TrimSpace(s.workspace.RootDir)
}

func (s *sessionStartSpec) executionAdditionalDirs(ctx context.Context) []string {
	if s == nil {
		return nil
	}
	dirs := slices.Clone(s.workspace.AdditionalDirs)
	// Only computer-moved sessions carry a destination-resolved grant set in
	// their lineage. For those the resolved set is authoritative, including an
	// explicitly empty one (every token was missing or ambiguous and the root
	// atom is absent): intersect with the current registration and never fall
	// back to the full workspace set, which would widen access to directories
	// the move never granted. Sessions without a move lineage keep the workspace
	// set as before.
	if s.lineage == nil || s.lineage.Kind != store.LineageKindMove {
		return dirs
	}
	allowed := make(map[string]struct{}, len(s.lineage.PermissionPolicy.WorkspacePaths))
	for _, path := range s.lineage.PermissionPolicy.WorkspacePaths {
		if key := moveExecutionPathKey(ctx, path); key != "" {
			allowed[key] = struct{}{}
		}
	}
	filtered := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if _, ok := allowed[moveExecutionPathKey(ctx, dir)]; ok {
			filtered = append(filtered, dir)
		}
	}
	return filtered
}

func moveExecutionPathKey(ctx context.Context, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	// Existing directories are compared on their real path so a symlinked
	// registration still matches the resolved grant; a removed path falls back
	// to the cleaned absolute form and simply cannot match a current root.
	if ctx.Err() == nil {
		if resolvedReal, err := filepath.EvalSymlinks(path); err == nil {
			path = resolvedReal
		}
	}
	return filepath.Clean(path)
}
