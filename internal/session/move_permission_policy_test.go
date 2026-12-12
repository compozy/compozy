package session

import (
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func policyInfoWithPaths(id string, paths ...string) *Info {
	return &Info{
		ID: id,
		Lineage: &store.SessionLineage{
			PermissionPolicy: store.SessionPermissionPolicy{
				WorkspacePaths: paths,
			},
		},
	}
}

func TestSourceMovePermissionPolicyEncodesAdditionalDirs(t *testing.T) {
	t.Parallel()

	root := filepath.Clean("/Users/alice/Dev/platform")
	additional := filepath.Clean("/Users/alice/Dev/projects/repo")

	info := policyInfoWithPaths("sess-1", root, additional)
	policy, err := sourceMovePermissionPolicy(info, root)
	if err != nil {
		t.Fatalf("sourceMovePermissionPolicy returned error for an add_dir project: %v", err)
	}

	got := policy.WorkspacePaths
	wantRoot := moveWorkspaceRoot
	wantToken := moveAdditionalDirToken(filepath.Base(additional))
	if len(got) != 2 {
		t.Fatalf("WorkspacePaths len = %d (%v), want 2 entries", len(got), got)
	}
	if !containsString(got, wantRoot) {
		t.Errorf("root entry missing: want %q in %v", wantRoot, got)
	}
	if !containsString(got, wantToken) {
		t.Errorf("additional dir not encoded: want %q in %v", wantToken, got)
	}
	for _, p := range got {
		if filepath.IsAbs(p) {
			t.Errorf("source policy still carries absolute path %q; it must be portable", p)
		}
	}
}

func TestSourceMovePermissionPolicyToleratesStaleRemovedAddDirs(t *testing.T) {
	t.Parallel()

	root := filepath.Clean("/home/bob/work/platform")
	// Lineage from an older session still lists an add_dir that the project has
	// since removed. It must not refuse the whole move.
	stale := filepath.Clean("/home/bob/work/old-extra")

	info := policyInfoWithPaths("sess-2", root, stale)
	policy, err := sourceMovePermissionPolicy(info, root)
	if err != nil {
		t.Fatalf("stale add_dir must degrade, not refuse: %v", err)
	}
	if !containsString(policy.WorkspacePaths, moveAdditionalDirToken(filepath.Base(stale))) {
		t.Errorf("stale add_dir should still be encoded for target-side matching: %v", policy.WorkspacePaths)
	}
}

func TestSourceMovePermissionPolicyKeepsNonAbsoluteAtoms(t *testing.T) {
	t.Parallel()

	root := filepath.Clean("/srv/app")
	info := policyInfoWithPaths("sess-3", root, moveWorkspaceRoot)
	policy, err := sourceMovePermissionPolicy(info, root)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !containsString(policy.WorkspacePaths, moveWorkspaceRoot) {
		t.Errorf("expected root marker in %v", policy.WorkspacePaths)
	}
}

func TestTargetMovePermissionPolicyResolvesMatchingAdditionalDir(t *testing.T) {
	t.Parallel()

	root := "/home/bob/platform"
	targetAddDirs := []string{"/home/bob/dev/repo"}
	policy := store.SessionPermissionPolicy{
		WorkspacePaths: []string{moveWorkspaceRoot, moveAdditionalDirToken("repo")},
	}

	got, warnings := resolveTargetMovePermissionPolicy(policy, root, targetAddDirs)
	if len(warnings) != 0 {
		t.Fatalf("expected no warnings, got %#v", warnings)
	}
	if !containsString(got.WorkspacePaths, root) {
		t.Errorf("root not mapped: %v", got.WorkspacePaths)
	}
	if !containsString(got.WorkspacePaths, "/home/bob/dev/repo") {
		t.Errorf("add_dir token not mapped to target path: %v", got.WorkspacePaths)
	}
}

func TestTargetMovePermissionPolicyDropsMissingAdditionalDirWithWarning(t *testing.T) {
	t.Parallel()

	policy := store.SessionPermissionPolicy{
		WorkspacePaths: []string{moveWorkspaceRoot, moveAdditionalDirToken("gone-repo")},
	}
	got, warnings := resolveTargetMovePermissionPolicy(policy, "/target/root", []string{"/target/other"})

	if containsString(got.WorkspacePaths, moveAdditionalDirToken("gone-repo")) {
		t.Errorf("unmatched token must be dropped, got %v", got.WorkspacePaths)
	}
	if !containsString(got.WorkspacePaths, "/target/root") {
		t.Errorf("root must survive: %v", got.WorkspacePaths)
	}
	if len(warnings) != 1 || warnings[0].Path != "gone-repo" {
		t.Fatalf("expected one warning naming gone-repo, got %#v", warnings)
	}
}

func TestTargetMovePermissionPolicyDropsAmbiguousAdditionalDir(t *testing.T) {
	t.Parallel()

	policy := store.SessionPermissionPolicy{
		WorkspacePaths: []string{moveAdditionalDirToken("repo")},
	}
	targetAddDirs := []string{"/a/repo", "/b/repo"}
	got, warnings := resolveTargetMovePermissionPolicy(policy, "/target/root", targetAddDirs)

	if len(got.WorkspacePaths) != 0 {
		t.Errorf("ambiguous token must not authorize either path, got %v", got.WorkspacePaths)
	}
	if len(warnings) != 1 || warnings[0].Path != "repo" {
		t.Fatalf("expected one ambiguity warning, got %#v", warnings)
	}
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
