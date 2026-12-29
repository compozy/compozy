package session

import (
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestExecutionAdditionalDirsForMoveHonorsResolvedPolicy(t *testing.T) {
	t.Parallel()

	// The destination workspace registers every directory below. The move
	// resolver kept only /target/repo (unique basename match); the ambiguous
	// /a/repo and /b/repo candidates and an unrelated /target/other were
	// dropped from the stored lineage policy.
	registered := []string{"/target/repo", "/a/repo", "/b/repo", "/target/other"}
	resolved := []string{"/target/root", "/target/repo"}

	spec := &sessionStartSpec{
		workspace: workspacepkg.ResolvedWorkspace{AdditionalDirs: registered},
		lineage: &store.SessionLineage{
			Kind: store.LineageKindMove,
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				WorkspacePaths: resolved,
			}),
		},
	}

	got := spec.executionAdditionalDirs(t.Context())
	want := []string{"/target/repo"}
	if !slices.Equal(got, want) {
		t.Fatalf("move execution additional dirs = %v, want %v (dropped grants must not reach launch roots)", got, want)
	}
}

func TestExecutionAdditionalDirsForMoveWithEmptyResolvedPolicyGrantsNone(t *testing.T) {
	t.Parallel()

	// Every token was missing/ambiguous and the policy carries no root atom, so
	// the resolved set is explicitly empty. This must fail closed: the
	// destination workspace may still register unrelated directories, but the
	// move never granted them.
	registered := []string{"/dst/docs", "/dst/other"}
	spec := &sessionStartSpec{
		workspace: workspacepkg.ResolvedWorkspace{AdditionalDirs: registered},
		lineage: &store.SessionLineage{
			Kind:             store.LineageKindMove,
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{}),
		},
	}

	if got := spec.executionAdditionalDirs(t.Context()); len(got) != 0 {
		t.Fatalf("explicitly empty move grant set must yield no additional dirs, got %v", got)
	}
}

func TestExecutionAdditionalDirsForMoveDropsStaleResolvedDir(t *testing.T) {
	t.Parallel()

	// The resolved grant was registered at prepare time but removed from the
	// workspace before launch. Intersection with the current registration must
	// not pass a stale path to the provider (which would reject the launch).
	spec := &sessionStartSpec{
		workspace: workspacepkg.ResolvedWorkspace{AdditionalDirs: []string{"/target/current"}},
		lineage: &store.SessionLineage{
			Kind: store.LineageKindMove,
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				WorkspacePaths: []string{"/target/root", "/target/removed"},
			}),
		},
	}

	if got := spec.executionAdditionalDirs(t.Context()); len(got) != 0 {
		t.Fatalf("stale resolved dirs must be excluded, got %v", got)
	}
}

func TestExecutionAdditionalDirsWithoutMoveLineageIsUnfiltered(t *testing.T) {
	t.Parallel()

	registered := []string{"/one", "/two"}
	for _, lineage := range []*store.SessionLineage{
		nil,
		{Kind: store.LineageKindProvenance, PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
			WorkspacePaths: []string{"/one"},
		})},
	} {
		spec := &sessionStartSpec{
			workspace: workspacepkg.ResolvedWorkspace{AdditionalDirs: registered},
			lineage:   lineage,
		}
		got := spec.executionAdditionalDirs(t.Context())
		if !slices.Equal(got, registered) {
			t.Fatalf(
				"lineage %+v: execution additional dirs = %v, want full workspace set %v",
				lineage,
				got,
				registered,
			)
		}
	}
}
