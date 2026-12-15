package daemon

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestMCPDeclarationPathsSkipsArchivedAndMissingWorkspaces(t *testing.T) {
	t.Parallel()

	home := testHomePaths(t)
	activeRoot := t.TempDir()
	archivedRoot := t.TempDir()
	missingRoot := filepath.Join(t.TempDir(), "missing-workspace")
	archivedAt := time.Unix(1_700_000_000, 0).UTC()

	registry := stubHookWorkspaceRegistry{
		workspaces: []workspacepkg.Workspace{
			{ID: "ws_active", Name: "active", RootDir: activeRoot},
			{ID: "ws_archived", Name: "archived", RootDir: archivedRoot, ArchivedAt: &archivedAt},
			{ID: "ws_missing", Name: "missing", RootDir: missingRoot},
		},
	}

	pathsFn := mcpDeclarationPaths(home, registry, nil)
	paths, err := pathsFn(t.Context())
	if err != nil {
		t.Fatalf("mcpDeclarationPaths() error = %v", err)
	}

	sawActive := false
	for _, p := range paths {
		if strings.HasPrefix(p, archivedRoot) {
			t.Fatalf("mcpDeclarationPaths included archived workspace path %q", p)
		}
		if strings.HasPrefix(p, missingRoot) {
			t.Fatalf("mcpDeclarationPaths included missing workspace path %q", p)
		}
		if strings.HasPrefix(p, activeRoot) {
			sawActive = true
		}
	}
	if !sawActive {
		t.Fatalf("mcpDeclarationPaths omitted active workspace %q: %v", activeRoot, paths)
	}
}
