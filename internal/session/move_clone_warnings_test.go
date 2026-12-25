package session

import (
	"context"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/worktree"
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

// aliasProjectWorktrees knows the SSH host aliases of one computer and records the origin that it clones.
type aliasProjectWorktrees struct {
	missingProjectWorktrees
	keys   map[string]string
	cloned *string
}

func (w aliasProjectWorktrees) OriginKey(_ context.Context, origin string) (string, error) {
	if key, ok := w.keys[origin]; ok {
		return key, nil
	}
	return worktree.NormalizeRepoKey(origin)
}

func (w aliasProjectWorktrees) CloneOrigin(_ context.Context, root, origin string) (string, error) {
	*w.cloned = origin
	return root + "/repo", nil
}

func TestAddProjectWithSSHHostAlias(t *testing.T) {
	t.Parallel()

	const repository, origin = "github.com/acme/repo", "git@github.com-work:Acme/Repo.git"
	for _, tc := range []struct {
		name, repository, clone, code string
		keys                          map[string]string
	}{
		{
			name: "clone with an alias that this computer knows", repository: repository, clone: origin,
			keys: map[string]string{origin: repository},
		},
		{
			name: "clone from the forge when this computer does not know the alias", repository: repository,
			clone: "ssh://git@github.com/Acme/Repo.git",
		},
		{name: "refuse an origin of another repository", repository: "github.com/acme/other", code: "invalid_request"},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveTargetFixture(t)
			cloned := ""
			f.s.worktrees = aliasProjectWorktrees{keys: tc.keys, cloned: &cloned}
			f.s.env.CloneRoot = "/projects"
			f.s.env.ResolveTarget = func(context.Context, string, string) (worktree.Workspace, string, error) {
				return worktree.Workspace{}, "", moveError("move_project_not_found")
			}
			f.s.env.ResolveProjectProfile = func(context.Context, string) (string, error) {
				return store.DefaultProfileID, nil
			}
			f.s.env.RegisterProject = func(_ context.Context, path, _ string) (string, error) {
				return "registered:" + path, nil
			}
			target, err := f.s.AddProject(testutil.Context(t), tc.repository, origin, "")
			if MoveErrorCode(err) != tc.code || cloned != tc.clone {
				t.Fatalf("AddProject() error = %v, cloned %q; want code %q, clone %q", err, cloned, tc.code, tc.clone)
			}
			if tc.code == "" && target.WorkspaceID != "registered:/projects/repo" {
				t.Fatalf("AddProject() target = %#v", target)
			}
		})
	}
}
