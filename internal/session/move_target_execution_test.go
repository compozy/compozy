package session

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

// TestMoveActivationLaunchRootsOnlyIncludeResolvedDirs proves the dropped
// additional-dir grants do not reach the provider launch roots after the
// prepared session is activated. The destination workspace registers the
// matched dir, two ambiguous same-base-name dirs and an unrelated dir; only
// the unique token match survives resolution and launch.
func TestMoveActivationLaunchRootsOnlyIncludeResolvedDirs(t *testing.T) {
	t.Parallel()

	f := newMoveTargetFixture(t)

	uniq := filepath.Join(f.h.homePaths.HomeDir, "uniq")
	ambigA := filepath.Join(f.h.homePaths.HomeDir, "move-a", "ambig")
	ambigB := filepath.Join(f.h.homePaths.HomeDir, "move-b", "ambig")
	other := filepath.Join(f.h.homePaths.HomeDir, "move-other")
	registered := []string{uniq, ambigA, ambigB, other}
	for _, dir := range registered {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%q): %v", dir, err)
		}
	}

	f.h.resolver.upsert(&workspace.ResolvedWorkspace{
		ID:             f.h.workspaceID,
		RootDir:        f.h.workspace,
		AdditionalDirs: registered,
		Name:           f.h.workspaceName,
		Config:         f.h.cfg,
		Agents: []config.AgentDef{{
			Name:     "coder",
			Provider: "claude",
			Prompt:   "You are a coding assistant.",
		}},
	})
	f.s.env.ResolveTarget = func(_ context.Context, _ string, profile string) (worktree.Workspace, string, error) {
		if profile == "" {
			profile = store.DefaultProfileID
		}
		return worktree.Workspace{
			ID:             f.h.workspaceID,
			Root:           f.h.workspace,
			AdditionalDirs: registered,
			Worktrees:      config.DefaultWorktreesConfig(),
		}, profile, nil
	}

	policy := store.NormalizeSessionPermissionPolicy(store.SessionPermissionPolicy{
		WorkspacePaths: []string{
			moveWorkspaceRoot,
			moveAdditionalDirToken("uniq"),
			moveAdditionalDirToken("ambig"),
		},
	})
	f.manifest.Session.PermissionPolicy = policy
	digest, err := MovePolicyDigest(f.manifest.Session)
	requireMoveOK(t, err)
	f.manifest.PolicyDigest = digest

	receipt, err := f.s.Prepare(testutil.Context(t), &f.manifest, "controller", f.open)
	requireMoveOK(t, err)
	if len(receipt.PermissionWarnings) != 1 ||
		receipt.PermissionWarnings[0].Code != moveAdditionalDirUnavailableCode ||
		receipt.PermissionWarnings[0].Path != "ambig" {
		t.Fatalf("prepare receipt warnings = %#v, want one ambiguity warning for ambig", receipt.PermissionWarnings)
	}
	token := f.commit(t, receipt)
	if _, err := f.s.Activate(testutil.Context(t), moveTestID, token, "controller"); err != nil {
		t.Fatalf("Activate() error = %v", err)
	}

	testutil.Eventually(t, "moved session driver start", 5*time.Second, func() bool {
		f.h.driver.mu.Lock()
		defer f.h.driver.mu.Unlock()
		return len(f.h.driver.startCalls) == 1
	})
	f.h.driver.mu.Lock()
	got := slices.Clone(f.h.driver.startCalls[0].AdditionalDirs)
	f.h.driver.mu.Unlock()

	if !slices.Equal(got, []string{uniq}) {
		t.Fatalf("activated move AdditionalDirs = %v, want only resolved unique match [%s]", got, uniq)
	}
}
