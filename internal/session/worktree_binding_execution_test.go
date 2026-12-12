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
			PermissionPolicy: store.SessionPermissionPolicy{
				WorkspacePaths: resolved,
			},
		},
	}

	got := spec.executionAdditionalDirs()
	want := []string{"/target/repo"}
	if !slices.Equal(got, want) {
		t.Fatalf("move execution additional dirs = %v, want %v (dropped grants must not reach launch roots)", got, want)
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
			PermissionPolicy: store.SessionPermissionPolicy{
				WorkspacePaths: []string{"/target/root", "/target/removed"},
			},
		},
	}

	if got := spec.executionAdditionalDirs(); len(got) != 0 {
		t.Fatalf("stale resolved dirs must be excluded, got %v", got)
	}
}

func TestExecutionAdditionalDirsWithoutMoveLineageIsUnfiltered(t *testing.T) {
	t.Parallel()

	registered := []string{"/one", "/two"}
	for _, lineage := range []*store.SessionLineage{
		nil,
		{Kind: store.LineageKindMove}, // no policy atoms: nothing to filter by is not a move grant set
		{Kind: store.LineageKindProvenance, PermissionPolicy: store.SessionPermissionPolicy{
			WorkspacePaths: []string{"/one"},
		}},
	} {
		spec := &sessionStartSpec{
			workspace: workspacepkg.ResolvedWorkspace{AdditionalDirs: registered},
			lineage:   lineage,
		}
		got := spec.executionAdditionalDirs()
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
