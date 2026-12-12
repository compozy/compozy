package session

import (
	"context"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type missingProjectWorktrees struct {
	MoveWorktrees
}

func (missingProjectWorktrees) ValidateMoveOrigin(string) error { return nil }

func TestInspectMissingProjectReportsUnavailableAdditionalDirs(t *testing.T) {
	t.Parallel()

	f := newMoveTargetFixture(t)
	f.s.worktrees = missingProjectWorktrees{}
	f.s.env.ResolveProjectProfile = func(_ context.Context, _ string) (string, error) {
		return store.DefaultProfileID, nil
	}

	in := &MoveTargetCheck{
		AccountID:        f.manifest.AccountID,
		Source:           f.manifest.Source,
		SourceSigningKID: f.manifest.SourceSigningKID,
		ProfileID:        store.DefaultProfileID,
		OriginURL:        "https://github.com/example/platform.git",
		Session: MoveSessionSummary{
			PermissionPolicy: store.NormalizeSessionPermissionPolicy(store.SessionPermissionPolicy{
				WorkspacePaths: []string{moveWorkspaceRoot, moveAdditionalDirToken("repo")},
			}),
		},
	}

	got, err := f.s.inspectMissingProject(testutil.Context(t), in)
	if err != nil {
		t.Fatalf("inspectMissingProject() error = %v", err)
	}
	if !got.MissingProject {
		t.Fatal("expected MissingProject inspection")
	}
	if len(got.PermissionWarnings) != 1 {
		t.Fatalf("PermissionWarnings = %#v, want one warning", got.PermissionWarnings)
	}
	w := got.PermissionWarnings[0]
	if w.Code != moveAdditionalDirUnavailableCode || w.Path != "repo" {
		t.Fatalf("warning = %#v, want code %s path repo", w, moveAdditionalDirUnavailableCode)
	}
}
