package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/fileutil"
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

const fixtureProjectOrigin = "https://example.test/org/checkout.git"
const fixtureRepositoryKey = "example.test/org/checkout"

type interruptedCloneWorktrees struct {
	missingProjectWorktrees
	clones int
}

func (w *interruptedCloneWorktrees) MoveOrigin(context.Context, string) (string, error) {
	return fixtureProjectOrigin, nil
}

func (w *interruptedCloneWorktrees) CloneOrigin(
	_ context.Context, _ *fileutil.Directory, stage, _ string,
) (string, error) {
	if data, err := os.ReadFile(
		filepath.Join(stage, cloneMarker),
	); err != nil ||
		cloneStagePrefix+string(data) != filepath.Base(stage) {
		return "", errors.New("Git started without a clone ID")
	}
	w.clones++
	path := filepath.Join(stage, "checkout")
	if err := os.MkdirAll(filepath.Join(path, ".git"), 0o700); err != nil {
		return "", err
	}
	return path, os.WriteFile(filepath.Join(path, "README"), []byte("complete"), 0o600)
}

func TestRecoverProjectClone(t *testing.T) {
	t.Parallel()
	for _, step := range []string{
		"during clone", "before switch", "before rename", "empty transaction", "during rename", "before registration",
		"after registration", "replaced stage", "replaced final", "occupied name",
	} {
		t.Run("Should recover one project after interruption "+step+" [UT-042]", func(t *testing.T) {
			t.Parallel()
			f := newMoveTargetFixture(t)
			ctx := t.Context()
			git := &interruptedCloneWorktrees{}
			s := f.s
			s.worktrees = git
			root, err := filepath.EvalSymlinks(t.TempDir())
			requireMoveOK(t, err)
			s.env.CloneRoot = root
			var registered string
			const id = "ws_project"
			s.env.ResolveTarget = func(context.Context, string, string) (worktree.Workspace, string, error) {
				if registered == "" {
					return worktree.Workspace{}, "", moveError(moveProjectMissing)
				}
				return worktree.Workspace{ID: id, Root: registered}, store.DefaultProfileID, nil
			}
			s.env.ResolveProjectProfile = func(context.Context, string) (string, error) {
				return store.DefaultProfileID, nil
			}
			s.env.RegisterProject = func(_ context.Context, path string) (string, error) {
				if registered != "" {
					t.Fatal("duplicate registration")
				}
				registered = path
				return id, nil
			}
			stage, foreign, wantClones := seedInterruptedClone(t, s, step, &registered)
			if step == "before registration" || step == "empty transaction" {
				f.restart(t)
				s = f.s
				requireMoveOK(t, s.Recover(ctx))
			}
			project, created, err := s.AddProject(ctx, fixtureRepositoryKey, fixtureProjectOrigin, "")
			requireMoveOK(t, err)
			if project.WorkspaceID != id || project.WorkspacePath != registered || git.clones != wantClones ||
				created != (wantClones == 1) {
				t.Fatalf("registration = %+v, created = %v, clones = %d", project, created, git.clones)
			}
			data, err := os.ReadFile(filepath.Join(registered, "README"))
			requireMoveOK(t, err)
			if string(data) != "complete" {
				t.Fatal("incomplete checkout")
			}
			if foreign != "" {
				data, err := os.ReadFile(filepath.Join(foreign, "keep"))
				if err != nil || string(data) != "user" || foreign == registered {
					t.Fatalf("foreign path %s: %v", foreign, err)
				}
			}
			if foreign != stage {
				if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("stage remains: %v", err)
				}
			}
			if keys, err := s.journal.ListProjectCloneKeys(ctx); err != nil || len(keys) != 0 {
				t.Fatalf("clone rows = %v, %v", keys, err)
			}
			again, created, err := s.AddProject(ctx, fixtureRepositoryKey, fixtureProjectOrigin, "")
			if err != nil || created || again.WorkspacePath != registered || git.clones != wantClones {
				t.Fatalf("repeat = %+v, %v", again, err)
			}
		})
	}
}

func seedInterruptedClone(t *testing.T, s *MoveService, step string, registered *string) (string, string, int) {
	t.Helper()
	ctx := t.Context()
	root := s.env.CloneRoot
	stage := filepath.Join(root, cloneStagePrefix+"first")
	final := filepath.Join(root, "checkout")
	row := store.ProjectClone{RepositoryKey: fixtureRepositoryKey, CloneID: "first", StagingPath: stage}
	requireMoveOK(t, s.journal.StartProjectClone(ctx, row))
	requireMoveOK(t, os.Mkdir(stage, 0o700))
	if step != "replaced stage" {
		requireMoveOK(t, os.WriteFile(filepath.Join(stage, cloneMarker), []byte(row.CloneID), 0o600))
	}
	path := filepath.Join(stage, "checkout")
	var foreign string
	wantClones := 0
	switch step {
	case "during clone", "before switch", "replaced stage":
		wantClones = 1
		requireMoveOK(t, os.Mkdir(path, 0o700))
		if step == "before switch" {
			requireMoveOK(t, os.Mkdir(filepath.Join(path, ".git"), 0o700))
		}
		if step == "replaced stage" {
			foreign = stage
		}
	default:
		if step == "empty transaction" {
			requireMoveOK(t, os.Mkdir(filepath.Join(stage, cloneMovePrefix+"interrupted"), 0o700))
		}
		if step == "during rename" {
			path = filepath.Join(stage, cloneMovePrefix+"interrupted", "candidate")
		}
		row.FinalPath = final
		requireMoveOK(t, s.journal.CompleteProjectClone(ctx, row))
		if step == "before registration" || step == "after registration" || step == "replaced final" {
			path = final
		}
		requireMoveOK(t, os.MkdirAll(filepath.Join(path, ".git"), 0o700))
		requireMoveOK(t, os.WriteFile(filepath.Join(path, "README"), []byte("complete"), 0o600))
		if step == "replaced final" {
			wantClones = 1
			foreign = final
		} else {
			requireMoveOK(t, os.WriteFile(filepath.Join(path, ".git", cloneMarker), []byte(row.CloneID), 0o600))
		}
		if step == "occupied name" {
			requireMoveOK(t, os.Mkdir(final, 0o700))
			foreign = final
		}
		if step == "after registration" {
			*registered = final
		}
	}
	if foreign != "" {
		requireMoveOK(t, os.WriteFile(filepath.Join(foreign, "keep"), []byte("user"), 0o600))
	}
	return stage, foreign, wantClones
}
