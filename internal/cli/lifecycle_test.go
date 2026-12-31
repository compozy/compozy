package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/compozy/compozy/internal/worktree"
)

type stubUpdateManager struct {
	appRunningFn   func() (bool, error)
	checkFn        func(context.Context, compozyupdate.CheckOptions) (compozyupdate.State, *compozyupdate.Release, error)
	checkAllFn     func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error)
	planFn         func(context.Context, compozyupdate.Actor, []compozyupdate.Target, compozyupdate.Holder) (compozyupdate.OperationRequest, error)
	acquireFn      func(context.Context, compozyupdate.OperationRequest) (*compozyupdate.Operation, error)
	resolveFn      func(context.Context, string) (*compozyupdate.Release, error)
	applyFn        func(context.Context, *compozyupdate.Release) (compozyupdate.AppliedBinary, error)
	restoreFn      func(compozyupdate.AppliedBinary) error
	finalizeFn     func(compozyupdate.AppliedBinary) error
	operationStore *compozyupdate.OperationStore
	runtimeTarget  string
}

func (s stubUpdateManager) InstallMethod(context.Context) (string, bool, error) {
	return string(compozyupdate.InstallMethodDirectBinary), false, nil
}

func (s stubUpdateManager) AppRunning() (bool, error) {
	if s.appRunningFn != nil {
		return s.appRunningFn()
	}
	return false, nil
}

func (s stubUpdateManager) CheckAll(
	ctx context.Context,
	opts compozyupdate.CheckOptions,
) (compozyupdate.MultiState, *compozyupdate.Release, error) {
	if s.checkAllFn != nil {
		return s.checkAllFn(ctx, opts)
	}
	if s.checkFn != nil {
		state, release, err := s.checkFn(ctx, opts)
		return compozyupdate.ProjectMultiState(state, nil, nil), release, err
	}
	return compozyupdate.MultiState{}, nil, nil
}

func (s stubUpdateManager) PlanOperation(
	ctx context.Context,
	actor compozyupdate.Actor,
	targets []compozyupdate.Target,
	holder compozyupdate.Holder,
) (compozyupdate.OperationRequest, error) {
	if s.planFn != nil {
		return s.planFn(ctx, actor, targets, holder)
	}
	return compozyupdate.OperationRequest{}, errors.New("stub update plan is not configured")
}

func (s stubUpdateManager) AcquireOperation(
	ctx context.Context,
	request compozyupdate.OperationRequest,
) (*compozyupdate.Operation, error) {
	if s.acquireFn != nil {
		return s.acquireFn(ctx, request)
	}
	if s.operationStore == nil {
		return nil, errors.New("stub update operation store is not configured")
	}
	return s.operationStore.Acquire(ctx, request)
}

func (s stubUpdateManager) OperationStore() *compozyupdate.OperationStore { return s.operationStore }

func (s stubUpdateManager) ResolveReleaseByTag(ctx context.Context, tag string) (*compozyupdate.Release, error) {
	if s.resolveFn != nil {
		return s.resolveFn(ctx, tag)
	}
	return &compozyupdate.Release{Version: tag}, nil
}

func (s stubUpdateManager) ApplyReleaseObserved(
	ctx context.Context,
	release *compozyupdate.Release,
	observer compozyupdate.ApplyObserver,
) (compozyupdate.AppliedBinary, error) {
	if s.applyFn != nil {
		if err := observer(
			ctx,
			compozyupdate.ApplyStep{Phase: compozyupdate.PhaseDownloading, Percent: 0},
		); err != nil {
			return compozyupdate.AppliedBinary{}, err
		}
		return s.applyFn(ctx, release)
	}
	return compozyupdate.AppliedBinary{}, nil
}

func (s stubUpdateManager) RuntimeTargetPath() string { return s.runtimeTarget }

func (s stubUpdateManager) Restore(applied compozyupdate.AppliedBinary) error {
	if s.restoreFn != nil {
		return s.restoreFn(applied)
	}
	return nil
}

func (s stubUpdateManager) Finalize(applied compozyupdate.AppliedBinary) error {
	if s.finalizeFn != nil {
		return s.finalizeFn(applied)
	}
	return nil
}

func TestInstallUpdateAndUninstallReportManagedState(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{})
	deps.getenv = func(key string) string {
		if key == compozyupdate.ManagedEnvName {
			return "homebrew"
		}
		return ""
	}
	deps.runInstallWizard = func(context.Context, installWizardInput) (installWizardSelection, error) {
		return installWizardSelection{Provider: "claude", Model: "claude-sonnet-4-6"}, nil
	}
	deps.newUpdateManager = func(compozyconfig.HomePaths) (updateManager, error) {
		return stubUpdateManager{
			checkFn: func(context.Context, compozyupdate.CheckOptions) (compozyupdate.State, *compozyupdate.Release, error) {
				return compozyupdate.State{
					Managed:        true,
					InstallMethod:  "homebrew",
					CurrentVersion: "v1.0.0",
					LatestVersion:  "v1.1.0",
					Available:      true,
					Status:         compozyupdate.StatusAvailable,
					Recommendation: "Use `brew upgrade compozy`.",
					Message:        "CompozyOS is managed by an external package manager; no local update was performed.",
				}, &compozyupdate.Release{Version: "v1.1.0"}, nil
			},
		}, nil
	}

	installOut, _, err := executeRootCommand(t, deps, "install", "-o", "json")
	if err != nil {
		t.Fatalf("managed install error = %v", err)
	}
	var install installRecord
	if err := json.Unmarshal([]byte(installOut), &install); err != nil {
		t.Fatalf("json.Unmarshal(install) error = %v", err)
	}
	if !install.Managed || install.Manager != "homebrew" {
		t.Fatalf("install managed state = %#v, want homebrew", install)
	}

	updateOut, _, err := executeRootCommand(t, deps, "update", "-o", "json")
	if err != nil {
		t.Fatalf("managed update error = %v", err)
	}
	var update updateRecord
	if err := json.Unmarshal([]byte(updateOut), &update); err != nil {
		t.Fatalf("json.Unmarshal(update) error = %v", err)
	}
	if update.Status != compozyupdate.StatusAvailable || !update.Runtime.Managed ||
		!strings.Contains(update.Runtime.Recommendation, "brew") {
		t.Fatalf("managed update record = %#v, want available brew recommendation", update)
	}

	uninstallOut, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "-o", "json")
	if err != nil {
		t.Fatalf("managed uninstall error = %v", err)
	}
	var uninstall lifecycleRecord
	if err := json.Unmarshal([]byte(uninstallOut), &uninstall); err != nil {
		t.Fatalf("json.Unmarshal(uninstall) error = %v", err)
	}
	if uninstall.Status != lifecycleStatusDeferred || !uninstall.Managed ||
		!strings.Contains(uninstall.Recommendation, "brew") {
		t.Fatalf("managed uninstall record = %#v, want deferred brew recommendation", uninstall)
	}
}

func TestManagedRecommendationReportsNPMCommands(t *testing.T) {
	t.Run("Should report npm lifecycle commands for npm-managed installs", func(t *testing.T) {
		t.Parallel()

		update := managedRecommendation("npm", "update CompozyOS")
		if !strings.Contains(update, "npm install -g @compozy/cli`") {
			t.Fatalf("managedRecommendation(update) = %q, want npm update command", update)
		}

		uninstall := managedRecommendation("nodejs", "uninstall CompozyOS")
		if !strings.Contains(uninstall, "npm uninstall -g @compozy/cli") {
			t.Fatalf("managedRecommendation(uninstall) = %q, want npm uninstall command", uninstall)
		}
	})
}

func TestManagedRecommendationReportsPacmanCommands(t *testing.T) {
	t.Run("Should report pacman lifecycle commands for pacman-managed installs", func(t *testing.T) {
		t.Parallel()

		update := managedRecommendation("archlinux", "update CompozyOS")
		if !strings.Contains(update, "/releases/latest") || !strings.Contains(update, "`sudo pacman -U`") {
			t.Fatalf("managedRecommendation(update) = %q, want release download with pacman -U", update)
		}

		uninstall := managedRecommendation("pacman", "uninstall CompozyOS")
		if !strings.Contains(uninstall, "`sudo pacman -R compozy`") {
			t.Fatalf("managedRecommendation(uninstall) = %q, want pacman remove command", uninstall)
		}
	})
}

func newPurgeCheckout(t *testing.T, relative string) (commandDeps, compozyconfig.HomePaths, string) {
	t.Helper()
	deps := newWorkspaceTestDeps(t, &stubClient{})
	home, err := deps.resolveHome()
	if err != nil {
		t.Fatal(err)
	}
	if err := compozyconfig.EnsureHomeLayout(home); err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	path := filepath.Join(home.HomeDir, relative)
	git := worktree.NewDeferredGitRunner(0)
	for _, args := range [][]string{
		{"init", "--initial-branch=base"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "base"},
		{"config", "status.showUntrackedFiles", "no"},
		{"worktree", "add", "-b", "draft", path},
	} {
		if _, out, err := git.Run(t.Context(), source, args...); err != nil {
			t.Fatalf("git %v: %s %v", args, out, err)
		}
	}
	return deps, home, path
}

func TestUninstallProtectsManagedWorktrees(t *testing.T) {
	t.Parallel()
	defaultPath := filepath.Join("worktrees", "project", "draft")
	t.Run("Should inspect local files before the worktree registry existed", func(t *testing.T) {
		t.Parallel()
		deps, home, path := newPurgeCheckout(t, defaultPath)
		seedLegacyCLIDatabase(t, home.DatabaseFile)
		draft := filepath.Join(path, "draft.txt")
		writeFile(t, draft, "work")
		_, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force")
		assertErrorContains(t, err, "draft")
		if data, err := os.ReadFile(draft); err != nil || string(data) != "work" {
			t.Fatalf("legacy draft = %q, %v", data, err)
		}
		if err := os.Rename(draft, filepath.Join(t.TempDir(), "rescued.txt")); err != nil {
			t.Fatal(err)
		}
		if _, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(home.HomeDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("purged legacy home: %v", err)
		}
	})
	t.Run("Should refuse a purge when the registry database cannot be read", func(t *testing.T) {
		t.Parallel()
		deps, home, _ := newPurgeCheckout(t, defaultPath)
		writeFile(t, home.DatabaseFile, "broken database")
		_, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force")
		assertErrorContains(t, err, "inspect worktree folder")
		if data, err := os.ReadFile(home.DatabaseFile); err != nil || string(data) != "broken database" {
			t.Fatalf("damaged database = %q, %v", data, err)
		}
	})
	t.Run("Should inspect a placement symlink whose target is in the home", func(t *testing.T) {
		t.Parallel()
		deps, home, path := newPurgeCheckout(t, filepath.Join("previous", "project", "draft"))
		link := filepath.Join(home.HomeDir, "worktrees", "redirect")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Dir(path), link); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(path, "local.txt"), "draft")
		_, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force")
		assertErrorContains(t, err, "draft")
	})
	t.Run("Should leave the target of an external placement symlink alone", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{})
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(home.HomeDir, "worktrees", "redirect")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		project := t.TempDir()
		if err := os.Symlink(project, link); err != nil {
			t.Fatal(err)
		}
		draft := filepath.Join(project, "draft")
		if err := os.Mkdir(draft, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(draft, "local.txt")
		writeFile(t, file, "private")
		if _, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force"); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != "private" {
			t.Fatalf("external file = %q, %v", data, err)
		}
	})
	t.Run("Should keep the service if an agent creates an ignored file during shutdown", func(t *testing.T) {
		t.Parallel()
		deps, home, path := newPurgeCheckout(t, defaultPath)
		git := worktree.NewDeferredGitRunner(0)
		excludes := filepath.Join(t.TempDir(), "ignore")
		writeFile(t, excludes, ".env\n")
		if _, out, err := git.Run(t.Context(), path, "config", "core.excludesFile", excludes); err != nil {
			t.Fatalf("git config: %s %v", out, err)
		}
		file := filepath.Join(path, ".env")
		writeFile(t, home.DaemonInfo, `{"pid":999999,"port":0,"started_at":"2026-04-03T12:00:00Z"}`)
		running := true
		deps.processAlive = func(int) bool { return running }
		manager := &testUserService{enabled: true, mainPID: 999999, onStop: func() {
			writeFile(t, file, "private")
			running = false
		}}
		deps.newUserService = func(compozyconfig.HomePaths, string) (userService, error) { return manager, nil }
		_, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force")
		assertErrorContains(t, err, "draft")
		if manager.uninstalls != 0 || !manager.enabled {
			t.Fatal("uninstall removed the service after a refused purge")
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != "private" {
			t.Fatalf("ignored file = %q, %v", data, err)
		}
	})

	t.Run("Should refuse an untracked file even when Git hides untracked files", func(t *testing.T) {
		t.Parallel()
		deps, _, path := newPurgeCheckout(t, defaultPath)
		draft := filepath.Join(path, "draft.txt")
		writeFile(t, draft, "work")
		if _, _, err := executeRootCommand(
			t,
			deps,
			"uninstall",
			"--purge",
			"--force",
		); err == nil ||
			!strings.Contains(err.Error(), "draft") {
			t.Fatalf("purge error = %v", err)
		}
		if data, err := os.ReadFile(draft); err != nil || string(data) != "work" {
			t.Fatalf("draft = %q, %v", data, err)
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"uninstall",
			"--purge",
			"--force",
			"--discard-worktrees",
		); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(draft); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("explicit discard error = %v", err)
		}
	})
}

func TestUninstallRemovesRuntimeArtifactsIdempotentlyAndRequiresForceForPurge(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{})
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}
	deps.processAlive = func(int) bool { return false }
	for _, path := range []string{homePaths.DaemonSocket, homePaths.DaemonLock} {
		writeFile(t, path, "runtime artifact")
	}
	writeFile(t, homePaths.DaemonInfo, `{"pid":999999,"port":0,"started_at":"2026-04-03T12:00:00Z"}`)

	out, _, err := executeRootCommand(t, deps, "uninstall", "-o", "json")
	if err != nil {
		t.Fatalf("uninstall error = %v", err)
	}
	var record lifecycleRecord
	if err := json.Unmarshal([]byte(out), &record); err != nil {
		t.Fatalf("json.Unmarshal(uninstall) error = %v", err)
	}
	if record.Status != lifecycleStatusUninstalled || record.Purged {
		t.Fatalf("uninstall record = %#v, want uninstalled without purge", record)
	}
	if len(record.Removed) != 3 {
		t.Fatalf("uninstall removed = %#v, want three runtime artifacts", record.Removed)
	}
	for _, path := range []string{homePaths.DaemonSocket, homePaths.DaemonLock, homePaths.DaemonInfo} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("runtime artifact %q still exists or stat error = %v", path, err)
		}
	}
	if _, err := os.Stat(homePaths.HomeDir); err != nil {
		t.Fatalf("home dir stat after uninstall error = %v", err)
	}

	secondOut, _, err := executeRootCommand(t, deps, "uninstall", "-o", "json")
	if err != nil {
		t.Fatalf("second uninstall error = %v", err)
	}
	var second lifecycleRecord
	if err := json.Unmarshal([]byte(secondOut), &second); err != nil {
		t.Fatalf("json.Unmarshal(second uninstall) error = %v", err)
	}
	if second.Status != lifecycleStatusUninstalled || len(second.Removed) != 0 {
		t.Fatalf("second uninstall record = %#v, want idempotent no-op removal", second)
	}

	if _, _, err := executeRootCommand(t, deps, "uninstall", "--purge"); err == nil {
		t.Fatal("uninstall --purge error = nil, want --force requirement")
	}
	purgeOut, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force", "-o", "json")
	if err != nil {
		t.Fatalf("uninstall --purge --force error = %v", err)
	}
	var purge lifecycleRecord
	if err := json.Unmarshal([]byte(purgeOut), &purge); err != nil {
		t.Fatalf("json.Unmarshal(purge) error = %v", err)
	}
	if !purge.Purged {
		t.Fatalf("purge record = %#v, want purged", purge)
	}
	if _, err := os.Stat(homePaths.HomeDir); !os.IsNotExist(err) {
		t.Fatalf("home dir still exists after purge or stat error = %v", err)
	}
}

func TestConfigEditUsesEditorAndValidatesResult(t *testing.T) {
	t.Parallel()

	deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	editorPath := filepath.Join(t.TempDir(), "editor with spaces.sh")
	writeFile(
		t,
		editorPath,
		"#!/bin/sh\nfor target do :; done\nprintf '\\n[defaults]\\nprovider = \"claude\"\\n' >> \"$target\"\n",
	)
	if err := os.Chmod(editorPath, 0o700); err != nil {
		t.Fatalf("chmod editor error = %v", err)
	}
	deps.getenv = func(key string) string {
		if key == "EDITOR" {
			return "'" + editorPath + "' --append"
		}
		return ""
	}

	if _, _, err := executeRootCommand(t, deps, "config", "edit", "-o", "json"); err != nil {
		t.Fatalf("config edit error = %v", err)
	}
	cfg, err := compozyconfig.LoadGlobalConfig(homePaths)
	if err != nil {
		t.Fatalf("LoadGlobalConfig(after edit) error = %v", err)
	}
	if cfg.Defaults.Provider != "claude" {
		t.Fatalf("Defaults.Provider after edit = %q, want claude", cfg.Defaults.Provider)
	}
}

func TestUninstallContinuesWhenRunningDaemonAlreadyExited(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{})
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}
	for _, path := range []string{homePaths.DaemonSocket, homePaths.DaemonLock} {
		writeFile(t, path, "runtime artifact")
	}
	writeFile(t, homePaths.DaemonInfo, `{"pid":999999,"port":0,"started_at":"2026-04-03T12:00:00Z"}`)
	deps.processAlive = func(int) bool { return true }
	deps.signalProcess = func(int, syscall.Signal) error { return os.ErrProcessDone }

	out, _, err := executeRootCommand(t, deps, "uninstall", "-o", "json")
	if err != nil {
		t.Fatalf("uninstall after already-exited daemon error = %v", err)
	}
	var record lifecycleRecord
	if err := json.Unmarshal([]byte(out), &record); err != nil {
		t.Fatalf("json.Unmarshal(uninstall) error = %v", err)
	}
	if record.Status != lifecycleStatusUninstalled || !record.DaemonStopped || len(record.Removed) != 3 {
		t.Fatalf("uninstall record = %#v, want stopped uninstall with artifacts removed", record)
	}
}

func TestUninstallIgnoresReusedPIDFromDaemonInfo(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should remove runtime artifacts without signaling when daemon info points to a reused PID",
		func(t *testing.T) {
			t.Parallel()

			deps := newWorkspaceTestDeps(t, &stubClient{})
			homePaths, err := deps.resolveHome()
			if err != nil {
				t.Fatalf("resolveHome() error = %v", err)
			}
			if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
				t.Fatalf("EnsureHomeLayout() error = %v", err)
			}
			for _, path := range []string{homePaths.DaemonSocket, homePaths.DaemonLock} {
				writeFile(t, path, "runtime artifact")
			}
			writeFile(t, homePaths.DaemonInfo, `{"pid":999999,"port":0,"started_at":"2026-04-03T12:00:00Z"}`)

			deps.processAlive = func(int) bool { return true }
			deps.processMatchesStartTime = func(int, time.Time) bool { return false }

			signalCalled := false
			deps.signalProcess = func(int, syscall.Signal) error {
				signalCalled = true
				return nil
			}

			out, _, err := executeRootCommand(t, deps, "uninstall", "-o", "json")
			if err != nil {
				t.Fatalf("uninstall error = %v", err)
			}
			if signalCalled {
				t.Fatal("signalProcess() called for reused PID, want no signal")
			}

			var record lifecycleRecord
			if err := json.Unmarshal([]byte(out), &record); err != nil {
				t.Fatalf("json.Unmarshal(uninstall) error = %v", err)
			}
			if record.Status != lifecycleStatusUninstalled || record.DaemonStopped || len(record.Removed) != 3 {
				t.Fatalf(
					"uninstall record = %#v, want uninstalled without daemon stop and with artifacts removed",
					record,
				)
			}
		},
	)
}

func TestUninstallUserService(t *testing.T) {
	t.Parallel()

	newFixture := func(t *testing.T) (commandDeps, compozyconfig.HomePaths) {
		t.Helper()
		deps := newWorkspaceTestDeps(t, &stubClient{})
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		deps.pollInterval = time.Millisecond
		return deps, homePaths
	}

	// Invariant: uninstall leaves no service that starts the removed daemon again.
	t.Run("Should remove the service of this home before its files", func(t *testing.T) {
		t.Parallel()
		deps, _ := newFixture(t)
		manager := &testUserService{enabled: true}
		deps.newUserService = func(compozyconfig.HomePaths, string) (userService, error) { return manager, nil }

		out, _, err := executeRootCommand(t, deps, "uninstall", "-o", "json")
		if err != nil {
			t.Fatalf("uninstall error = %v", err)
		}
		var record lifecycleRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(uninstall) error = %v", err)
		}
		if manager.uninstalls != 1 || !record.ServiceRemoved {
			t.Fatalf("service removals = %d, record = %#v; want one reported removal", manager.uninstalls, record)
		}
	})

	t.Run("Should keep the service that runs another home", func(t *testing.T) {
		t.Parallel()
		deps, _ := newFixture(t)
		manager := &testUserService{}
		deps.newUserService = func(compozyconfig.HomePaths, string) (userService, error) { return manager, nil }

		out, _, err := executeRootCommand(t, deps, "uninstall", "-o", "json")
		if err != nil {
			t.Fatalf("uninstall error = %v", err)
		}
		var record lifecycleRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(uninstall) error = %v", err)
		}
		if manager.uninstalls != 0 || record.ServiceRemoved {
			t.Fatalf("service removals = %d, record = %#v; want the service kept", manager.uninstalls, record)
		}
	})

	// Invariant: a purge never deletes the database of a daemon that still runs.
	t.Run("Should refuse to purge while a daemon holds the home lock", func(t *testing.T) {
		t.Parallel()
		deps, homePaths := newFixture(t)
		deps.stopTimeout = 20 * time.Millisecond
		deps.inspectDaemonLock = func(string) (compozydaemon.LockOwner, error) {
			return compozydaemon.LockOwner{PID: 42, Held: true}, nil
		}

		_, _, err := executeRootCommand(t, deps, "uninstall", "--purge", "--force", "-o", "json")
		assertErrorContains(t, err, "a daemon still uses this CompozyOS home")
		if _, err := os.Stat(homePaths.HomeDir); err != nil {
			t.Fatalf("home dir after refused purge error = %v", err)
		}
	})
}

func TestUninstallLanguage(t *testing.T) {
	t.Run("Should preserve both confirmation flags and the original refusal", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newWorkspaceTestDeps(t, &stubClient{})
		deps.getenv = func(string) string { return "" }
		_, _, err := executeRootCommand(t, deps, "uninstall", "--purge")
		assertErrorContains(t, err, "--purge requires --force")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "--purge exige --force") {
			t.Fatalf("human refusal = %q", got)
		}
	})

	t.Run("Should preserve the path and the file system error on failed removal", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		path := t.TempDir()
		writeFile(t, filepath.Join(path, "active"), "running")
		removed, err := removeFileIfExists(path)
		cause, ok := errors.AsType[*os.PathError](err)
		if removed || !ok || cause.Path != path || !strings.Contains(err.Error(), "remove runtime artifact") {
			t.Fatalf("removed = %t, err = %v", removed, err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "falha ao remover o arquivo de runtime") ||
			!strings.Contains(got, path) || !strings.Contains(got, cause.Error()) {
			t.Fatalf("human removal error = %q", got)
		}
	})
}
