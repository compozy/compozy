//go:build integration && !windows

package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	worktreepkg "github.com/compozy/compozy/internal/worktree"
)

// Canonical integration suite: loop environment binding against real Git-backed roots.
func TestLoopActionEnvironmentRealGitIntegration(t *testing.T) {
	t.Run("Should bind action environments to real Git roots", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		repository := filepath.Join(t.TempDir(), "repository")
		if err := os.MkdirAll(filepath.Join(repository, "packages", "api"), 0o700); err != nil {
			t.Fatalf("MkdirAll(repository) error = %v", err)
		}
		runner, err := worktreepkg.NewRealGitRunner(10 * time.Second)
		if err != nil {
			t.Fatalf("NewRealGitRunner() error = %v", err)
		}
		runLoopEnvironmentGit(t, runner, repository, "init", "-b", "main")
		runLoopEnvironmentGit(t, runner, repository, "config", "user.name", "Compozy Integration")
		runLoopEnvironmentGit(t, runner, repository, "config", "user.email", "integration@compozy.test")
		if err := os.WriteFile(
			filepath.Join(repository, "README.md"),
			[]byte("loop environment\n"),
			0o600,
		); err != nil {
			t.Fatalf("WriteFile(README.md) error = %v", err)
		}
		runLoopEnvironmentGit(t, runner, repository, "add", "README.md")
		runLoopEnvironmentGit(t, runner, repository, "commit", "-m", "initial")

		database, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := database.Close(context.Background()); err != nil {
				t.Errorf("GlobalDB.Close() error = %v", err)
			}
		})
		const workspaceID = "ws-loop-environment"
		now := time.Date(2026, 8, 12, 18, 0, 0, 0, time.UTC)
		if err := database.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID: workspaceID, RootDir: repository, Name: "Loop Environment",
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}
		settings := compozyconfig.DefaultWorktreesConfig()
		worktreesRoot := filepath.Join(t.TempDir(), "worktrees")
		worktrees := worktreepkg.NewService(
			database.WorktreeStore(),
			runner,
			worktreepkg.WithWorkspaceResolver(loopEnvironmentWorkspaceResolver{workspace: worktreepkg.Workspace{
				ID: workspaceID, Name: "Loop Environment", Root: repository,
			}}),
			worktreepkg.WithConfig(settings, worktreesRoot),
		)
		manual, err := worktrees.Create(ctx, workspaceID, worktreepkg.CreateOptions{
			ProfileID: store.DefaultProfileID,
			Name:      "Loop Ref",
		})
		if err != nil {
			t.Fatalf("Create(manual loop worktree) error = %v", err)
		}

		resolvedConfig := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
		resolvedConfig.Defaults.Provider = "mock"

		resolvedConfig.Providers["mock"] = compozyconfig.ProviderConfig{Command: "mock-acp"}

		resolved := workspacepkg.ResolvedWorkspace{
			ID: workspaceID, RootDir: repository,
			WorkspaceID: workspaceID,
			ProfileID:   store.DefaultProfileID,
			Config:      resolvedConfig,
			Agents: []compozyconfig.AgentDef{{
				Name: "task-worker", Provider: "mock", Prompt: "Handle the loop node.",
			}},
		}
		sessions := &loopActionBinderSessionManager{sessionID: "sess-loop-environment"}
		binder := &loopActionSessionBinder{
			sessions:  sessions,
			worktrees: worktrees,
			policyGate: &loopSessionPolicyGate{workspaceResolver: loopActionBinderWorkspaceResolver{
				byID: map[string]workspacepkg.ResolvedWorkspace{workspaceID: resolved},
			}},
		}

		bind := func(environment dsl.EnvironmentSpec, itemIndex int) {
			t.Helper()
			if _, err := binder.BindActionSession(ctx, looppkg.ActionSessionBindRequest{
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspaceID,
				LoopRunID:   "loop-real-environment",
				Generation:  2,
				NodeID:      "review",
				ItemIndex:   itemIndex,
				Agent:       "task-worker",
				Handle:      "review",
				Environment: &environment,
			}); err != nil {
				t.Fatalf("BindActionSession(%#v, item=%d) error = %v", environment, itemIndex, err)
			}
		}

		bind(dsl.EnvironmentSpec{Mode: dsl.EnvironmentWorktree, WorktreeRef: manual.ID}, 0)
		refCall := sessions.allCreateCalls()[0]
		if refCall.Worktree != manual.ID || refCall.CWD != manual.Path {
			t.Fatalf("worktree ref binding = %#v, want %q at %q", refCall, manual.ID, manual.Path)
		}
		if _, err := os.Stat(filepath.Join(manual.Path, ".git")); err != nil {
			t.Fatalf("Stat(manual .git) error = %v", err)
		}

		for itemIndex := range 3 {
			bind(dsl.EnvironmentSpec{Mode: dsl.EnvironmentPerRun}, itemIndex)
		}
		perRunCalls := sessions.allCreateCalls()[1:4]
		seenIDs := make(map[string]struct{}, len(perRunCalls))
		seenPaths := make(map[string]struct{}, len(perRunCalls))
		for itemIndex, call := range perRunCalls {
			if call.Worktree == "" || call.CWD == "" {
				t.Fatalf("per-run binding[%d] = %#v, want worktree and cwd", itemIndex, call)
			}
			seenIDs[call.Worktree] = struct{}{}
			seenPaths[call.CWD] = struct{}{}
			item, err := worktrees.Get(ctx, workspaceID, call.Worktree)
			if err != nil {
				t.Fatalf("Get(per-run %d) error = %v", itemIndex, err)
			}
			wantRunID := "loop:loop-real-environment:2:review:" + strconv.Itoa(itemIndex)
			if item.Origin != worktreepkg.OriginPerRun || item.RunID != wantRunID || item.Path != call.CWD {
				t.Fatalf("per-run worktree[%d] = %#v, want run %q at %q", itemIndex, item, wantRunID, call.CWD)
			}
			if branch := runLoopEnvironmentGit(t, runner, repository, "branch", "--show-current"); branch != "main" {
				t.Fatalf("parent branch = %q, want main", branch)
			}
			if _, err := os.Stat(filepath.Join(call.CWD, ".git")); err != nil {
				t.Fatalf("Stat(per-run %d .git) error = %v", itemIndex, err)
			}
		}
		if len(seenIDs) != 3 || len(seenPaths) != 3 {
			t.Fatalf("per-run isolation ids=%#v paths=%#v, want three distinct roots", seenIDs, seenPaths)
		}

		bind(dsl.EnvironmentSpec{Mode: dsl.EnvironmentDirectory, Directory: "packages/api"}, 0)
		directoryCall := sessions.allCreateCalls()[4]
		resolvedDirectory, err := session.ResolveSessionCWD(repository, directoryCall.CWD)
		if err != nil {
			t.Fatalf("ResolveSessionCWD(directory) error = %v", err)
		}
		wantDirectory, err := filepath.EvalSymlinks(filepath.Join(repository, "packages", "api"))
		if err != nil {
			t.Fatalf("EvalSymlinks(directory) error = %v", err)
		}
		testLoopToolRoots(t, &resolved, worktrees, manual, resolvedDirectory)
		if resolvedDirectory != wantDirectory || directoryCall.Worktree != "" {
			t.Fatalf(
				"directory binding = %#v resolved=%q, want contained %q without worktree",
				directoryCall,
				resolvedDirectory,
				wantDirectory,
			)
		}
	})
}

// Drive the Loop registry and hosted dispatch against the same Git-backed roots as agent nodes.
func testLoopToolRoots(
	t *testing.T,
	ws *workspacepkg.ResolvedWorkspace,
	worktrees *worktreepkg.Service,
	tree *worktreepkg.Worktree,
	directory string,
) {
	t.Helper()
	ctx := t.Context()
	lookup := &daemonExtensionWorkspaceResolverStub{resolved: *ws}
	inner := &daemonExtensionProviderStub{handle: &daemonExtensionHandleStub{}}
	registry, err := tools.NewRegistry(
		tools.WithProviders(newDaemonScopedExtensionToolProvider(inner, worktrees, lookup)),
		tools.WithPolicyInputs(tools.PolicyInputs{
			SystemPermissionMode: tools.PermissionModeApproveAll, ExternalDefault: tools.ExternalDefaultEnabled,
		}, tools.ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	roots := &loopActionToolWorkspaceRootResolver{workspaces: lookup, worktrees: worktrees}
	actions, err := looppkg.NewActionRegistry(registry, looppkg.WithActionToolWorkspaceRootResolver(roots))
	if err != nil {
		t.Fatal(err)
	}
	scope := tools.Scope{WorkspaceID: ws.ID, ProfileID: ws.ProfileID}
	executor, err := actions.Resolve(ctx, scope, fixtureExtensionToolID.String())
	if err != nil {
		t.Fatal(err)
	}
	const artifact = "docs/design/example/index.html"
	for _, root := range []string{tree.Path, directory} {
		file := filepath.Join(root, artifact)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(root), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	verify := func(t *testing.T, want string) {
		t.Helper()
		if !inner.handle.called {
			t.Fatal("the extension tool did not run")
		}
		request := inner.handle.request
		if request.WorkspaceID != ws.ID || request.TrustedWorkspaceRoot != want {
			t.Fatalf(
				"tool got workspace %q root %q, want %q at %q",
				request.WorkspaceID,
				request.TrustedWorkspaceRoot,
				ws.ID,
				want,
			)
		}
		content, err := os.ReadFile(filepath.Join(request.TrustedWorkspaceRoot, artifact))
		if err != nil || string(content) != want {
			t.Fatalf("tool read the wrong artifact: %q, %v", content, err)
		}
	}
	for _, tc := range []struct {
		environment dsl.EnvironmentSpec
		root        string
	}{
		{dsl.EnvironmentSpec{Mode: dsl.EnvironmentWorktree, WorktreeRef: tree.ID}, tree.Path},
		{dsl.EnvironmentSpec{Mode: dsl.EnvironmentDirectory, Directory: "packages/api"}, directory},
	} {
		t.Run("Should read the artifact from the Loop "+string(tc.environment.Mode), func(t *testing.T) {
			inner.handle.called = false
			_, err := executor.Execute(t.Context(), dsl.Node{
				ID: "lint", Class: dsl.NodeClassAction, Kind: fixtureExtensionToolID.String(),
			}, looppkg.ActionExecutionInput{
				WorkspaceID: looppkg.WorkspaceID(ws.ID), Environment: &tc.environment, ToolScope: scope,
			})
			if err != nil {
				t.Fatal(err)
			}
			verify(t, tc.root)
		})
	}
	t.Run("Should dispatch a hosted session call in the selected worktree", func(t *testing.T) {
		inner.handle.called = false
		hosted := scope
		hosted.SessionID = "hosted-session"
		if _, err := registry.BootstrapSessionCall(t.Context(), hosted, tools.CallRequest{
			ToolID: fixtureExtensionToolID, TrustedWorktreeID: tree.ID,
		}); err != nil {
			t.Fatal(err)
		}
		verify(t, tree.Path)
	})
	t.Run("Should reject a directory outside the workspace", func(t *testing.T) {
		_, _, err := roots.AcquireActionToolWorkspaceRoot(t.Context(), looppkg.ActionToolWorkspaceRootRequest{
			WorkspaceID: looppkg.WorkspaceID(ws.ID),
			Environment: dsl.EnvironmentSpec{Mode: dsl.EnvironmentDirectory, Directory: ".."},
		})
		if !errors.Is(err, session.ErrValidation) || !strings.Contains(err.Error(), "session cwd escapes root") {
			t.Fatalf("parent directory returned %v, want workspace containment error", err)
		}
	})
}

type loopEnvironmentWorkspaceResolver struct {
	workspace worktreepkg.Workspace
}

func (r loopEnvironmentWorkspaceResolver) ResolveWorktreeWorkspace(
	_ context.Context,
	workspaceID string,
	_ string,
) (worktreepkg.Workspace, error) {
	if strings.TrimSpace(workspaceID) != r.workspace.ID {
		return worktreepkg.Workspace{}, worktreepkg.ErrNotFound
	}
	return r.workspace, nil
}

func (r loopEnvironmentWorkspaceResolver) ListWorktreeWorkspaces(
	context.Context,
) ([]worktreepkg.Workspace, error) {
	return []worktreepkg.Workspace{r.workspace}, nil
}

func runLoopEnvironmentGit(
	t *testing.T,
	runner worktreepkg.GitRunner,
	dir string,
	args ...string,
) string {
	t.Helper()
	stdout, stderr, err := runner.Run(t.Context(), dir, args...)
	if err != nil {
		t.Fatalf("git %s error = %v; stderr=%q", strings.Join(args, " "), err, strings.TrimSpace(string(stderr)))
	}
	return strings.TrimSpace(string(stdout))
}
