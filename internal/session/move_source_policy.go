package session

import (
	"context"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/store"
)

func sourceMovePermissionPolicy(
	ctx context.Context,
	info *Info,
	workspaceRoot string,
) (store.SessionPermissionPolicy, error) {
	policy := store.NormalizeSessionLineage(info.ID, info.Lineage).PermissionPolicy.Thaw()
	// The workspace root is generated when a normal session starts. Its equivalent on the
	// destination is the matched workspace root. Other absolute grants are extra registered
	// directories (add_dirs): they cannot be represented by their source-machine path, so
	// encode their base name as a portable token. The target either resolves the token against
	// its own additional dirs or drops the grant with a warning; never refuse the whole move.
	root := filepath.Clean(workspaceRoot)
	for i, path := range policy.WorkspacePaths {
		if !filepath.IsAbs(path) {
			continue
		}
		clean := filepath.Clean(path)
		if clean == root || sameMoveDirectory(ctx, clean, root) {
			policy.WorkspacePaths[i] = moveWorkspaceRoot
			continue
		}
		policy.WorkspacePaths[i] = moveAdditionalDirToken(filepath.Base(clean))
	}
	if err := ctx.Err(); err != nil {
		return store.SessionPermissionPolicy{}, err
	}
	return store.NormalizeSessionPermissionPolicy(policy), nil
}

// A workspace registration and its stored grant may use different paths through a symlink.
func sameMoveDirectory(ctx context.Context, path, root string) bool {
	if ctx.Err() != nil {
		return false
	}
	first, err := os.Stat(path)
	if err != nil || !first.IsDir() || ctx.Err() != nil {
		return false
	}
	second, err := os.Stat(root)
	return err == nil && os.SameFile(first, second)
}

func (s *MoveService) checkMoveInteractions(ctx context.Context, info *Info) error {
	if journal, ok := s.journal.(interface {
		CredentialMoveBusy(context.Context, string) (bool, error)
	}); ok {
		busy, err := journal.CredentialMoveBusy(ctx, info.ID)
		if err != nil {
			return err
		}
		if busy {
			return moveError("move_session_busy_interaction")
		}
	}
	if info.PendingCredentialCount > 0 || info.PendingPermissionCount > 0 || info.PendingClarifyCount > 0 ||
		info.PendingPermission ||
		len(info.PendingInteractions) > 0 {
		return moveError("move_session_busy_interaction")
	}
	return nil
}
