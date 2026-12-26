//go:build mage

package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/e2elane"
)

func TestShouldEnsureWebBundle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		plan e2elane.Plan
		want bool
	}{
		{
			name: "Should require the bundle for runtime Go suites",
			plan: e2elane.Plan{
				GoSuites: []e2elane.GoSuite{{Packages: []string{"./internal/daemon"}}},
			},
			want: true,
		},
		{
			name: "Should require the bundle for daemon-served browser suites",
			plan: e2elane.Plan{
				ScriptSuites:                []e2elane.ScriptSuite{{Dir: "web", Script: "test:e2e:daemon-served"}},
				RequiresDaemonServedBrowser: true,
			},
			want: true,
		},
		{
			name: "Should require the bundle for the nightly-only lane",
			plan: e2elane.Plan{
				ScriptSuites: []e2elane.ScriptSuite{{
					Dir:    e2elane.WebDir,
					Script: e2elane.NightlyWebScript,
				}},
				RequiresDaemonServedBrowser: true,
			},
			want: true,
		},
		{
			name: "Should skip the bundle for non-browser script suites alone",
			plan: e2elane.Plan{
				ScriptSuites: []e2elane.ScriptSuite{{Dir: "scripts", Script: "echo"}},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := shouldEnsureWebBundle(tt.plan); got != tt.want {
				t.Fatalf("shouldEnsureWebBundle() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEnsureE2EAssetsAlwaysBuildsCurrentSources(t *testing.T) {
	t.Parallel()

	t.Run("Should check codegen and rebuild every fixture dependency", func(t *testing.T) {
		t.Parallel()

		calls := make([]string, 0, 3)
		err := ensureE2EAssetsWith(
			func() error {
				calls = append(calls, "codegen-check")
				return nil
			},
			func() error {
				calls = append(calls, "extension-sdk-build")
				return nil
			},
			func() error {
				calls = append(calls, "web-build")
				return nil
			},
		)
		if err != nil {
			t.Fatalf("ensureE2EAssetsWith() error = %v", err)
		}
		if got, want := strings.Join(calls, ","), "codegen-check,extension-sdk-build,web-build"; got != want {
			t.Fatalf("ensureE2EAssetsWith() calls = %q, want %q", got, want)
		}
	})
}

func TestIntegrationEnsureE2EAssetsRespectsCodegenChecked(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		checked string
		want    string
	}{
		{
			name:    "Should run codegen check when marker is unset",
			checked: "",
			want:    "codegen-check,extension-sdk-build,web-build",
		},
		{
			name:    "Should run codegen check when marker is disabled",
			checked: "0",
			want:    "codegen-check,extension-sdk-build,web-build",
		},
		{
			name:    "Should skip only codegen check when marker is set",
			checked: "1",
			want:    "extension-sdk-build,web-build",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calls := make([]string, 0, 3)
			err := ensureE2EAssetsWith(
				e2eCodegenCheckForEnv(tc.checked, func() error {
					calls = append(calls, "codegen-check")
					return nil
				}),
				func() error {
					calls = append(calls, "extension-sdk-build")
					return nil
				},
				func() error {
					calls = append(calls, "web-build")
					return nil
				},
			)
			if err != nil {
				t.Fatalf("ensureE2EAssetsWith() error = %v", err)
			}
			if got := strings.Join(calls, ","); got != tc.want {
				t.Fatalf("ensureE2EAssetsWith() calls = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIntegrationSuiteReceipt(t *testing.T) {
	t.Parallel()

	suite := e2elane.GoSuite{Packages: []string{"./internal/daemon"}, Run: "^TestDaemonE2E"}
	for _, tt := range []struct {
		name      string
		receipt   string
		wantError string
	}{
		{"Should reject an empty file", "", "no E2E test started"},
		{"Should reject a package pass without tests", `{"Action":"start"}
{"Action":"pass","Package":"daemon"}`, "no E2E test started"},
		{"Should reject an event without a test name", `{"Action":"run"}`, "no E2E test started"},
		{"Should reject invalid JSON", `{"Action":`, "decode E2E receipt"},
		{"Should accept a named test start", `{"Action":"start"}
{"Action":"run","Test":"TestDaemonE2EContract"}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeTestFile(t, dir, "receipt.json", tt.receipt)
			err := requireIntegrationTestRun(filepath.Join(dir, "receipt.json"), suite)
			if tt.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("requireIntegrationTestRun() error = %v, want %q", err, tt.wantError)
			}
		})
	}
}

func TestIntegrationE2ENightlyOnlyLanePlan(t *testing.T) {
	t.Parallel()

	t.Run("Should require the web bundle for the nightly-only lane plan", func(t *testing.T) {
		t.Parallel()

		nightlyOnly, err := e2elane.PlanForLane(e2elane.LaneNightlyOnly)
		if err != nil {
			t.Fatalf("PlanForLane(%q) error = %v", e2elane.LaneNightlyOnly, err)
		}
		if !shouldEnsureWebBundle(nightlyOnly) {
			t.Fatal("shouldEnsureWebBundle(LaneNightlyOnly) = false, want true")
		}
	})
}

// not parallel: t.Setenv mutates process-wide state.
func TestIntegrationAddLaneBinaryPropagatesContext(t *testing.T) {
	t.Run("Should prepare one shared daemon binary only for an active daemon group", func(t *testing.T) {
		t.Setenv(daemonBinaryEnvVar, "")
		var paths []string
		runGo := func(ctx context.Context, _ map[string]string, args ...string) error {
			if ctx != t.Context() || len(args) != 4 || args[0] != "build" || args[1] != "-o" ||
				args[3] != "./cmd/compozy" {
				t.Fatalf("unexpected fixture build: %v", args)
			}
			paths = append(paths, args[2])
			writeExecutableFile(t, args[2])
			return nil
		}
		for _, plan := range []struct {
			group   string
			hasWork bool
		}{
			{"other", true}, {"globaldb", true}, {"", true}, {"daemon", false},
		} {
			fixture, err := prepareDaemonIntegrationFixture(t.Context(), plan.group, plan.hasWork, runGo)
			if err != nil || len(fixture.Values) != 0 || len(paths) != 0 {
				t.Fatalf("unrelated or empty group %q prepared a fixture: %v, %v", plan.group, paths, err)
			}
		}
		fixture, err := prepareDaemonIntegrationFixture(t.Context(), "daemon", true, runGo)
		if err != nil {
			t.Fatal(err)
		}
		if len(paths) != 1 || fixture.Values[daemonBinaryEnvVar] != paths[0] {
			t.Fatalf("prepared binaries = %v, environment = %v", paths, fixture.Values)
		}
		if err := fixture.Cleanup(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(paths[0]); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("fixture cleanup: %v", err)
		}
	})

	t.Run("Should preserve a daemon override and report fixture build failures", func(t *testing.T) {
		override := filepath.Join(t.TempDir(), laneBinaryName(cliBinary))
		writeExecutableFile(t, override)
		t.Setenv(daemonBinaryEnvVar, override)
		failure := errors.New("daemon fixture compile failed")
		runGo := func(context.Context, map[string]string, ...string) error { return failure }
		fixture, err := prepareDaemonIntegrationFixture(t.Context(), "daemon", true, runGo)
		if err != nil || fixture.Values[daemonBinaryEnvVar] != override {
			t.Fatalf("override = %v, %v", fixture.Values, err)
		}
		if err := fixture.Cleanup(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(override); err != nil {
			t.Fatalf("operator binary: %v", err)
		}
		t.Setenv(daemonBinaryEnvVar, "")
		failed, err := prepareDaemonIntegrationFixture(t.Context(), "daemon", true, runGo)
		if !errors.Is(err, failure) || len(failed.Values) != 0 {
			t.Fatalf("failed build = %v, %v", failed.Values, err)
		}
	})

	t.Run("Should pass the caller context to the lane binary builder", func(t *testing.T) {
		const envVar = "COMPOZY_TEST_E2E_LANE_CTX_BIN"
		t.Setenv(envVar, "")

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		values := map[string]string{}
		var receivedCtx context.Context
		_, err := addLaneBinary(
			ctx,
			values,
			nil,
			envVar,
			"fixture",
			func(buildCtx context.Context, _ string) error {
				receivedCtx = buildCtx
				return buildCtx.Err()
			},
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("addLaneBinary() error = %v, want context.Canceled", err)
		}
		if receivedCtx != ctx {
			t.Fatal("addLaneBinary() did not propagate the caller context")
		}
		if _, exists := values[envVar]; exists {
			t.Fatalf("addLaneBinary() exported %s on build failure", envVar)
		}
	})
}

func TestFilesImporting(t *testing.T) {
	t.Parallel()

	t.Run("Should match only the exact decoded Go import path", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeTestFile(
			t,
			root,
			"exact.go",
			"package fixture\nimport _ \"github.com/compozy/compozy/internal/session\"\n",
		)
		writeTestFile(
			t,
			root,
			"prefix.go",
			"package fixture\nimport _ \"github.com/compozy/compozy/internal/session/contextusage\"\n",
		)
		files, err := filesImporting(root, "github.com/compozy/compozy/internal/session")
		if err != nil {
			t.Fatalf("filesImporting() error = %v", err)
		}
		want := []string{filepath.Join(root, "exact.go")}
		if len(files) != len(want) || files[0] != want[0] {
			t.Fatalf("filesImporting() = %#v, want %#v", files, want)
		}
	})

	t.Run("Should fail closed when the import tree cannot be scanned", func(t *testing.T) {
		t.Parallel()

		missing := filepath.Join(t.TempDir(), "missing")
		if _, err := filesImporting(missing, "github.com/compozy/compozy/internal/session"); err == nil {
			t.Fatal("filesImporting(missing) error = nil, want scan failure")
		}
	})

	t.Run("Should fail closed when a Go import declaration is malformed", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeTestFile(t, root, "broken.go", "package fixture\nimport (\n")
		if _, err := filesImporting(root, "github.com/compozy/compozy/internal/session"); err == nil {
			t.Fatal("filesImporting(malformed) error = nil, want parse failure")
		}
	})

	t.Run("Should match an imported package and its subpackages by prefix", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeTestFile(
			t,
			root,
			"root.go",
			"package fixture\nimport _ \"github.com/compozy/compozy/internal/extension\"\n",
		)
		writeTestFile(
			t,
			root,
			"child.go",
			"package fixture\nimport _ \"github.com/compozy/compozy/internal/extension/contract\"\n",
		)
		writeTestFile(
			t,
			root,
			"neighbor.go",
			"package fixture\nimport _ \"github.com/compozy/compozy/internal/extensionprotocol\"\n",
		)

		files, err := filesImportingPrefix(root, "github.com/compozy/compozy/internal/extension")
		if err != nil {
			t.Fatalf("filesImportingPrefix() error = %v", err)
		}
		want := []string{filepath.Join(root, "child.go"), filepath.Join(root, "root.go")}
		if !slices.Equal(files, want) {
			t.Fatalf("filesImportingPrefix() = %#v, want %#v", files, want)
		}
	})
}

func TestProductionSourceLineLimit(t *testing.T) {
	t.Parallel()

	t.Run("Should classify handwritten product sources and explicit exclusions", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			path string
			want bool
		}{
			{name: "Should include Go runtime source", path: "internal/store/sqlite.go", want: true},
			{name: "Should include Web source", path: "web/src/systems/session/view.tsx", want: true},
			{name: "Should include site stylesheet source", path: "packages/site/app/global.css", want: true},
			{name: "Should include Storybook source", path: "web/src/system.stories.tsx", want: true},
			{name: "Should exclude Go tests", path: "internal/store/sqlite_test.go", want: false},
			{name: "Should exclude Web tests", path: "web/src/__tests__/view.test.tsx", want: false},
			{
				name: "Should exclude generated contracts",
				path: "sdk/typescript/src/generated/contracts.ts",
				want: false,
			},
			{name: "Should exclude sqlc output", path: "internal/store/sqlcgen/query.sql.go", want: false},
			{name: "Should exclude fixtures", path: "web/src/system/fixtures/data.ts", want: false},
			{name: "Should exclude reference slides", path: "packages/slides/slides/demo/index.tsx", want: false},
			{name: "Should exclude declarative tokens", path: "packages/ui/src/tokens.css", want: false},
			{name: "Should exclude workflow governance", path: ".agents/skills/tool/scripts/check.py", want: false},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if got := isProductionSourcePath(tt.path); got != tt.want {
					t.Fatalf("isProductionSourcePath(%q) = %v, want %v", tt.path, got, tt.want)
				}
			})
		}
	})

	t.Run("Should report only handwritten production files above the hard cap", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		oversized := strings.Repeat("package fixture\n", maxProductionSourceLines+1)
		writeTestFile(t, root, "internal/runtime/oversized.go", oversized)
		writeTestFile(
			t,
			root,
			"packages/site/app/oversized.css",
			strings.Repeat(".fixture {}\n", maxProductionSourceLines+1),
		)
		writeTestFile(
			t,
			root,
			"internal/runtime/within_limit.go",
			strings.Repeat("package fixture\n", maxProductionSourceLines),
		)
		writeTestFile(
			t,
			root,
			"internal/runtime/generated.go",
			"// Code generated by fixture. DO NOT EDIT.\n"+oversized,
		)
		writeTestFile(t, root, "internal/runtime/oversized_test.go", oversized)

		violations, err := inspectTrackedProductionSources(root, []string{
			"internal/runtime/oversized.go",
			"internal/runtime/within_limit.go",
			"internal/runtime/generated.go",
			"internal/runtime/oversized_test.go",
			"packages/site/app/oversized.css",
		})
		if err != nil {
			t.Fatalf("inspectTrackedProductionSources() error = %v", err)
		}
		want := []productionSourceSizeViolation{{
			path:  "internal/runtime/oversized.go",
			lines: maxProductionSourceLines + 1,
		}, {
			path:  "packages/site/app/oversized.css",
			lines: maxProductionSourceLines + 1,
		}}
		if !slices.Equal(violations, want) {
			t.Fatalf("inspectTrackedProductionSources() = %#v, want %#v", violations, want)
		}
	})
}

func TestDependencyClosureBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("Should reject forbidden exact and transitive package families", func(t *testing.T) {
		t.Parallel()

		rules := []dependencyClosureRule{{
			root:            "./fixture",
			allowedPrefixes: []string{compozyModulePath + "internal/remotehost/contract"},
			forbiddenPrefixes: []string{
				compozyModulePath + "internal/remotehost",
				compozyModulePath + "internal/store",
				compozyModulePath + "internal/extension",
			},
		}}
		listDependencies := func(_ context.Context, root string) ([]string, error) {
			if root != "./fixture" {
				t.Fatalf("dependency root = %q, want ./fixture", root)
			}
			return []string{
				"fmt",
				compozyModulePath + "internal/remotehost/contract",
				compozyModulePath + "internal/extensionprotocol",
				compozyModulePath + "internal/store/globaldb",
				compozyModulePath + "internal/extension/contract",
				compozyModulePath + "internal/remotehost",
				compozyModulePath + "internal/remotehost/experimental",
			}, nil
		}
		violations, err := inspectDependencyClosures(t.Context(), rules, listDependencies)
		if err != nil {
			t.Fatalf("inspectDependencyClosures() error = %v", err)
		}
		want := []dependencyClosureViolation{
			{root: "./fixture", dependency: compozyModulePath + "internal/extension/contract"},
			{root: "./fixture", dependency: compozyModulePath + "internal/remotehost"},
			{root: "./fixture", dependency: compozyModulePath + "internal/remotehost/experimental"},
			{root: "./fixture", dependency: compozyModulePath + "internal/store/globaldb"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("inspectDependencyClosures() = %#v, want %#v", violations, want)
		}
	})

	t.Run("Should fail closed when dependency listing fails", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		_, err := inspectDependencyClosures(
			ctx,
			[]dependencyClosureRule{{root: "./fixture"}},
			func(listingCtx context.Context, _ string) ([]string, error) {
				cancel()
				if !errors.Is(listingCtx.Err(), context.Canceled) {
					t.Fatalf("dependency listing context error = %v, want %v", listingCtx.Err(), context.Canceled)
				}
				return nil, errors.New("go list failed")
			},
		)
		if err == nil || !strings.Contains(err.Error(), "go list failed") {
			t.Fatalf("inspectDependencyClosures() error = %v, want go list failure", err)
		}
	})
}

func TestBuildGitMetadata(t *testing.T) {
	t.Parallel()

	t.Run("Should use source-build fallbacks when Git metadata is unavailable", func(t *testing.T) {
		t.Parallel()

		version, commit := buildGitMetadata(func(...string) (string, error) {
			return "", errors.New("git unavailable")
		})
		if version != "dev" || commit != "unknown" {
			t.Fatalf("buildGitMetadata() = (%q, %q), want (dev, unknown)", version, commit)
		}
	})

	t.Run("Should resolve versions only from root release tags", func(t *testing.T) {
		t.Parallel()

		responses := []string{"v1.2.3", "abc1234"}
		var calls [][]string
		version, commit := buildGitMetadata(func(args ...string) (string, error) {
			calls = append(calls, slices.Clone(args))
			value := responses[0]
			responses = responses[1:]
			return value, nil
		})
		if version != "v1.2.3" || commit != "abc1234" {
			t.Fatalf("buildGitMetadata() = (%q, %q), want (v1.2.3, abc1234)", version, commit)
		}
		wantDescribe := []string{"describe", "--tags", "--match", "v*", "--always", "--dirty"}
		if len(calls) != 2 || !slices.Equal(calls[0], wantDescribe) {
			t.Fatalf("buildGitMetadata() Git calls = %#v, want describe args %#v", calls, wantDescribe)
		}
	})
}

func TestWorktreeScriptRejectsMissingFlagValues(t *testing.T) {
	t.Parallel()

	for _, flag := range []string{"--branch", "--base", "--dir"} {
		t.Run("Should report a missing value for "+flag, func(t *testing.T) {
			t.Parallel()

			cmd := exec.CommandContext(t.Context(), "bash", "scripts/worktree.sh", "new", "test-worktree", flag)
			output, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("worktree.sh new %s error = nil, want usage failure", flag)
			}
			want := "worktree: " + flag + " requires a value"
			if !strings.Contains(string(output), want) {
				t.Fatalf("worktree.sh new %s output = %q, want %q", flag, output, want)
			}
			if strings.Contains(string(output), "unbound variable") {
				t.Fatalf("worktree.sh new %s leaked raw shell failure: %q", flag, output)
			}
		})
	}
}

func TestWorktreeScriptSharesResources(t *testing.T) {
	t.Parallel()

	t.Run("Should link resources from the main checkout", func(t *testing.T) {
		t.Parallel()

		mainDir, worktreeDir := createWorktreeScriptFixture(t, true)
		resourcesPath := filepath.Join(worktreeDir, ".resources")
		info, err := os.Lstat(resourcesPath)
		if err != nil {
			t.Fatalf("os.Lstat(%s) error = %v", resourcesPath, err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("worktree .resources mode = %v, want symlink", info.Mode())
		}

		target, err := os.Readlink(resourcesPath)
		if err != nil {
			t.Fatalf("os.Readlink(%s) error = %v", resourcesPath, err)
		}
		if !filepath.IsAbs(target) {
			t.Fatalf("worktree .resources target = %q, want absolute path", target)
		}
		wantTarget := filepath.Join(mainDir, ".resources")
		gotInfo, err := os.Stat(resourcesPath)
		if err != nil {
			t.Fatalf("os.Stat(%s) error = %v", resourcesPath, err)
		}
		wantInfo, err := os.Stat(wantTarget)
		if err != nil {
			t.Fatalf("os.Stat(%s) error = %v", wantTarget, err)
		}
		if !os.SameFile(gotInfo, wantInfo) {
			t.Fatalf("worktree .resources target = %q, want same directory as %q", target, wantTarget)
		}

		writeTestFile(t, wantTarget, "added-after-worktree.txt", "shared")
		if got := readTestFile(t, resourcesPath, "added-after-worktree.txt"); got != "shared" {
			t.Fatalf("worktree resource content = %q, want %q", got, "shared")
		}
	})

	t.Run("Should omit absent resources and copy active specs without archived evidence", func(t *testing.T) {
		t.Parallel()

		_, worktreeDir := createWorktreeScriptFixture(t, false)
		resourcesPath := filepath.Join(worktreeDir, ".resources")
		if _, err := os.Lstat(resourcesPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Lstat(%s) error = %v, want os.ErrNotExist", resourcesPath, err)
		}
		if got := readTestFile(t, worktreeDir, ".compozy/tasks/active/task.md"); got != "active" {
			t.Fatalf("active task content = %q, want active", got)
		}
		if _, err := os.Stat(
			filepath.Join(worktreeDir, ".compozy", "tasks", "_archived", "old", "evidence.bin"),
		); !errors.Is(
			err,
			os.ErrNotExist,
		) {
			t.Fatalf("archived evidence os.Stat() error = %v, want os.ErrNotExist", err)
		}
		if got := readTestFile(t, worktreeDir, "docs/prompts/current.md"); got != "prompt" {
			t.Fatalf("prompt content = %q, want prompt", got)
		}
		if got := readTestFile(t, worktreeDir, "README.md"); got != "fixture" {
			t.Fatalf("tracked README content = %q, want fixture", got)
		}
	})
}

func TestDirectoryDigest(t *testing.T) {
	t.Parallel()

	t.Run("Should be stable for the same relative paths and bytes", func(t *testing.T) {
		t.Parallel()

		first := t.TempDir()
		writeTestFile(t, first, "b.txt", "two")
		writeTestFile(t, first, "nested/a.txt", "one")
		firstDigest, err := directoryDigest(first)
		if err != nil {
			t.Fatalf("directoryDigest(first) error = %v", err)
		}

		second := t.TempDir()
		writeTestFile(t, second, "nested/a.txt", "one")
		writeTestFile(t, second, "b.txt", "two")
		secondDigest, err := directoryDigest(second)
		if err != nil {
			t.Fatalf("directoryDigest(second) error = %v", err)
		}

		if firstDigest != secondDigest {
			t.Fatalf("directoryDigest() = %s and %s, want stable digest", firstDigest, secondDigest)
		}
	})

	t.Run("Should change when file contents change", func(t *testing.T) {
		t.Parallel()

		first := t.TempDir()
		writeTestFile(t, first, "index.html", "one")
		firstDigest, err := directoryDigest(first)
		if err != nil {
			t.Fatalf("directoryDigest(first) error = %v", err)
		}

		second := t.TempDir()
		writeTestFile(t, second, "index.html", "two")
		secondDigest, err := directoryDigest(second)
		if err != nil {
			t.Fatalf("directoryDigest(second) error = %v", err)
		}
		if firstDigest == secondDigest {
			t.Fatalf("directoryDigest() = %s for different contents", firstDigest)
		}
	})
}

func TestThirdPartyNotices(t *testing.T) {
	t.Parallel()
	t.Run("Should use the source of each linked module once and fail if its license is missing", func(t *testing.T) {
		t.Parallel()
		modules := map[string]noticeModule{}
		listing := `{"Module":{"Main":true}}
{"Module":{"Path":"a.io/module","Replace":{"Path":"b.io/module","Version":"v1.0.0","Dir":"b"}}}
{"Module":{"Path":"x.io/module","Version":"v1.2.3","Dir":"x"}}
{"Module":{"Path":"x.io/module","Version":"v1.2.3","Dir":"x"}}`
		if err := readNoticeModules(strings.NewReader(listing), modules); err != nil {
			t.Fatal(err)
		}
		if len(modules) != 2 {
			t.Fatalf("linked modules = %#v", modules)
		}
		for key, m := range modules {
			m.Dir = t.TempDir()
			modules[key] = m
			if err := os.WriteFile(filepath.Join(m.Dir, "NOTICE"), []byte("NOTICE "+key), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := renderGoNotices(modules); err == nil || !strings.Contains(err.Error(), "b.io/module") {
			t.Fatalf("missing license = %v", err)
		}
		for key, m := range modules {
			if err := os.WriteFile(filepath.Join(m.Dir, "LICENSE.txt"), []byte("LICENSE "+key), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		data, err := renderGoNotices(modules)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Index(text, "b.io/module") >= strings.Index(text, "x.io/module") ||
			strings.Count(text, "NOTICE x.io/module") != 1 || !strings.Contains(text, "LICENSE b.io/module") ||
			!strings.Contains(text, "https://proxy.golang.org/b.io/module/@v/v1.0.0.zip") {
			t.Fatalf("notices = %q", text)
		}
	})
}

func TestWebAssetsMetadata(t *testing.T) {
	t.Parallel()

	t.Run("Should write deterministic metadata without timestamps", func(t *testing.T) {
		t.Parallel()

		repoDir := t.TempDir()
		metadata := webAssetsMetadata{
			BuildDigest:      "digest-123",
			SourceRepository: webAssetsSourceRepository,
			SourceCommit:     "abcdef123456",
		}
		if err := writeWebAssetsMetadata(repoDir, metadata); err != nil {
			t.Fatalf("writeWebAssetsMetadata(first) error = %v", err)
		}
		first := readTestFile(t, repoDir, webAssetsMetadataFile)
		if err := writeWebAssetsMetadata(repoDir, metadata); err != nil {
			t.Fatalf("writeWebAssetsMetadata(second) error = %v", err)
		}
		second := readTestFile(t, repoDir, webAssetsMetadataFile)
		if first != second {
			t.Fatalf("metadata changed between identical writes")
		}
		for _, forbidden := range []string{"GeneratedAt", "generated_at", "timestamp", "time.Now"} {
			if strings.Contains(first, forbidden) {
				t.Fatalf("metadata contains %q: %s", forbidden, first)
			}
		}

		parsed, err := readWebAssetsMetadata(repoDir)
		if err != nil {
			t.Fatalf("readWebAssetsMetadata() error = %v", err)
		}
		if parsed != metadata {
			t.Fatalf("readWebAssetsMetadata() = %#v, want %#v", parsed, metadata)
		}
	})
}

func TestWebAssetsNextTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tags []string
		want string
	}{
		{
			name: "Should start at v0.0.1 when no semver tags exist",
			tags: []string{"latest", "assets"},
			want: "v0.0.1",
		},
		{
			name: "Should increment the highest semver patch",
			tags: []string{"v0.0.2", "v0.0.10", "v1.2.3", "not-a-tag"},
			want: "v1.2.4",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := nextWebAssetsTag(tt.tags)
			if err != nil {
				t.Fatalf("nextWebAssetsTag() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("nextWebAssetsTag() = %q, want %q", got, tt.want)
			}
		})
	}
}

// not parallel: t.Setenv mutates process-wide state.
func TestWebAssetsReleaseSyncHelpers(t *testing.T) {
	t.Run("Should prefer the dedicated web assets token over the release token", func(t *testing.T) {
		t.Setenv(webAssetsTokenEnvVar, "assets-token")
		t.Setenv(releaseTokenEnvVar, "release-token")

		if got := webAssetsPublishToken(); got != "assets-token" {
			t.Fatalf("webAssetsPublishToken() = %q, want dedicated token", got)
		}
	})

	t.Run("Should fall back to the release token", func(t *testing.T) {
		t.Setenv(webAssetsTokenEnvVar, "")
		t.Setenv(releaseTokenEnvVar, "release-token")

		if got := webAssetsPublishToken(); got != "release-token" {
			t.Fatalf("webAssetsPublishToken() = %q, want release token", got)
		}
	})

	t.Run("Should keep Git credentials executable without writing the token to disk", func(t *testing.T) {
		t.Parallel()

		credentials, err := newWebAssetsGitCredentials("secret-token")
		if err != nil {
			t.Fatalf("newWebAssetsGitCredentials() error = %v", err)
		}
		t.Cleanup(credentials.cleanup)

		if got := credentials.env["COMPOZY_WEB_ASSETS_GIT_TOKEN"]; got != "secret-token" {
			t.Fatalf("COMPOZY_WEB_ASSETS_GIT_TOKEN = %q, want secret token", got)
		}
		if got := credentials.env["GIT_TERMINAL_PROMPT"]; got != "0" {
			t.Fatalf("GIT_TERMINAL_PROMPT = %q, want 0", got)
		}
		askpassPath := credentials.env["GIT_ASKPASS"]
		if askpassPath == "" {
			t.Fatal("GIT_ASKPASS is empty")
		}
		info, err := os.Stat(askpassPath)
		if err != nil {
			t.Fatalf("stat askpass helper: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o700 {
			t.Fatalf("askpass helper mode = %v, want 0700", got)
		}
		askpassSource := readTestFile(t, filepath.Dir(askpassPath), filepath.Base(askpassPath))
		if strings.Contains(askpassSource, "secret-token") {
			t.Fatal("askpass helper wrote the token to disk")
		}

		assertAskpassOutput(t, credentials.env, askpassPath, "Username for https://github.com", "x-access-token")
		assertAskpassOutput(t, credentials.env, askpassPath, "Password for https://github.com", "secret-token")
	})

	t.Run("Should bypass operator credential helpers", func(t *testing.T) {
		t.Parallel()

		credentials, err := newWebAssetsGitCredentials("secret-token")
		if err != nil {
			t.Fatalf("newWebAssetsGitCredentials() error = %v", err)
		}
		t.Cleanup(credentials.cleanup)

		testDir := t.TempDir()
		helperPath := filepath.Join(testDir, "operator-credential-helper.sh")
		markerPath := filepath.Join(testDir, "operator-helper-called")
		helperSource := "#!/bin/sh\nprintf 'called\\n' > \"$WEB_ASSETS_HELPER_MARKER\"\n"
		if err := os.WriteFile(helperPath, []byte(helperSource), 0o700); err != nil {
			t.Fatalf("write operator credential helper: %v", err)
		}
		configPath := filepath.Join(testDir, "gitconfig")
		configSource := "[credential]\n\thelper = " + helperPath + "\n"
		if err := os.WriteFile(configPath, []byte(configSource), 0o600); err != nil {
			t.Fatalf("write Git config: %v", err)
		}

		env := make(map[string]string, len(credentials.env)+3)
		maps.Copy(env, credentials.env)
		env["GIT_CONFIG_GLOBAL"] = configPath
		env["GIT_CONFIG_NOSYSTEM"] = "1"
		env["WEB_ASSETS_HELPER_MARKER"] = markerPath

		cmd := exec.CommandContext(t.Context(), "git", "credential", "fill")
		cmd.Env = mergeCommandEnv(env)
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git credential fill error = %v\n%s", err, output)
		}
		for _, want := range []string{"username=x-access-token", "password=secret-token"} {
			if !strings.Contains(string(output), want) {
				t.Fatalf("git credential fill output = %q, want %q", output, want)
			}
		}
		if _, err := os.Stat(markerPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("operator credential helper was invoked: %v", err)
		}
	})

	t.Run("Should force public module resolution through the Go proxy", func(t *testing.T) {
		t.Parallel()

		cacheRoot := t.TempDir()
		env := webAssetsPublicModuleEnv(cacheRoot)
		want := map[string]string{
			"GO111MODULE": "on",
			"GOFLAGS":     "-mod=mod",
			"GONOPROXY":   "",
			"GONOSUMDB":   "",
			"GOPRIVATE":   "",
			"GOPROXY":     "https://proxy.golang.org,direct",
			"GOSUMDB":     "sum.golang.org",
			"GOMODCACHE":  filepath.Join(cacheRoot, "mod"),
			"GOPATH":      filepath.Join(cacheRoot, "gopath"),
		}
		for key, value := range want {
			if env[key] != value {
				t.Fatalf("webAssetsPublicModuleEnv() %s = %q, want %q", key, env[key], value)
			}
		}
	})

	t.Run("Should parse generated assets metadata from a tag", func(t *testing.T) {
		t.Parallel()

		source := strings.Join([]string{
			"package webassets",
			"const (",
			"\tBuildDigest = \"digest-123\"",
			"\tSourceRepository = \"github.com/compozy/compozy\"",
			"\tSourceCommit = \"abcdef123456\"",
			")",
		}, "\n")
		got := parseWebAssetsMetadataSource(source)
		want := webAssetsMetadata{
			BuildDigest:      "digest-123",
			SourceRepository: webAssetsSourceRepository,
			SourceCommit:     "abcdef123456",
		}
		if got != want {
			t.Fatalf("parseWebAssetsMetadataSource() = %#v, want %#v", got, want)
		}
	})
}

func TestWebAssetsPrepare(t *testing.T) {
	t.Parallel()

	t.Run("Should be a no-op for the same BuildDigest and SourceCommit", func(t *testing.T) {
		t.Parallel()

		srcDist := t.TempDir()
		writeTestFile(t, srcDist, "index.html", "<!doctype html><div id=\"app\"></div>")
		writeTestFile(t, srcDist, "assets/app.js", "console.log('app');")
		buildDigest, err := directoryDigest(srcDist)
		if err != nil {
			t.Fatalf("directoryDigest(srcDist) error = %v", err)
		}
		metadata := webAssetsMetadata{
			BuildDigest:      buildDigest,
			SourceRepository: webAssetsSourceRepository,
			SourceCommit:     "source-commit-1",
		}

		repoDir := t.TempDir()
		if err := prepareWebAssetsRepo(srcDist, repoDir, metadata); err != nil {
			t.Fatalf("prepareWebAssetsRepo(first) error = %v", err)
		}
		firstDigest, err := directoryDigest(repoDir)
		if err != nil {
			t.Fatalf("directoryDigest(repo first) error = %v", err)
		}

		if err := prepareWebAssetsRepo(srcDist, repoDir, metadata); err != nil {
			t.Fatalf("prepareWebAssetsRepo(second) error = %v", err)
		}
		secondDigest, err := directoryDigest(repoDir)
		if err != nil {
			t.Fatalf("directoryDigest(repo second) error = %v", err)
		}
		if firstDigest != secondDigest {
			t.Fatalf("repo digest changed for identical metadata: %s != %s", firstDigest, secondDigest)
		}
	})

	t.Run("Should reject bundle paths omitted from Go modules", func(t *testing.T) {
		t.Parallel()

		srcDist := t.TempDir()
		writeTestFile(t, srcDist, "index.html", "<!doctype html><div id=\"app\"></div>")
		writeTestFile(t, srcDist, "vendor/emojibase/en/data.json", "{}")
		buildDigest, err := directoryDigest(srcDist)
		if err != nil {
			t.Fatalf("directoryDigest(srcDist) error = %v", err)
		}
		metadata := webAssetsMetadata{
			BuildDigest:      buildDigest,
			SourceRepository: webAssetsSourceRepository,
			SourceCommit:     "source-commit-1",
		}

		repoDir := t.TempDir()
		writeTestFile(t, repoDir, "go.mod", "module example.com/webassets\n\ngo 1.26.4\n")
		err = prepareWebAssetsRepo(srcDist, repoDir, metadata)
		if err == nil {
			t.Fatal("prepareWebAssetsRepo() error = nil, want omitted bundle path error")
		}
	})
}

func TestWebAssetsDeterminismCheck(t *testing.T) {
	t.Parallel()

	t.Run("Should require two clean builds with matching digests", func(t *testing.T) {
		t.Parallel()

		cleanCount := 0
		buildCount := 0
		err := webAssetsDeterminismCheck(
			func() error {
				buildCount++
				return nil
			},
			func() error {
				cleanCount++
				return nil
			},
			func() (string, error) {
				return "same-digest", nil
			},
		)
		if err != nil {
			t.Fatalf("webAssetsDeterminismCheck() error = %v", err)
		}
		if cleanCount != 2 || buildCount != 2 {
			t.Fatalf("clean/build counts = %d/%d, want 2/2", cleanCount, buildCount)
		}
	})

	t.Run("Should fail when clean builds produce different digests", func(t *testing.T) {
		t.Parallel()

		digests := []string{"first", "second"}
		err := webAssetsDeterminismCheck(
			func() error { return nil },
			func() error { return nil },
			func() (string, error) {
				next := digests[0]
				digests = digests[1:]
				return next, nil
			},
		)
		if err == nil {
			t.Fatal("webAssetsDeterminismCheck() error = nil, want mismatch error")
		}
		if !strings.Contains(err.Error(), "not deterministic") {
			t.Fatalf("webAssetsDeterminismCheck() error = %v, want determinism message", err)
		}
	})
}

func TestInstallerCheck(t *testing.T) {
	t.Parallel()

	t.Run("Should validate the installer script in dry-run mode", func(t *testing.T) {
		t.Parallel()

		if err := InstallerCheck(); err != nil {
			t.Fatalf("InstallerCheck() error = %v", err)
		}
	})
}

func writeTestFile(t *testing.T, root string, rel string, body string) {
	t.Helper()

	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%s) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("os.WriteFile(%s) error = %v", rel, err)
	}
}

func readTestFile(t *testing.T, root string, rel string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("os.ReadFile(%s) error = %v", rel, err)
	}
	return string(data)
}

func createWorktreeScriptFixture(t *testing.T, withResources bool) (string, string) {
	t.Helper()

	repoRoot, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd() error = %v", err)
	}
	testRoot := t.TempDir()
	mainDir := filepath.Join(testRoot, "main")
	worktreeDir := filepath.Join(testRoot, "worktree")
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%s) error = %v", mainDir, err)
	}

	runTestCommand(t, "", "git", "init", "-b", "main", mainDir)
	writeTestFile(t, mainDir, "README.md", "fixture")
	writeTestFile(t, mainDir, ".compozy/tasks/active/task.md", "active")
	writeTestFile(t, mainDir, ".compozy/tasks/_archived/old/evidence.bin", "archive")
	writeTestFile(t, mainDir, "docs/prompts/current.md", "prompt")
	runTestCommand(t, mainDir, "git", "add", "README.md")
	runTestCommand(
		t,
		mainDir,
		"git",
		"-c",
		"user.name=CompozyOS Test",
		"-c",
		"user.email=test@compozy.local",
		"-c",
		"commit.gpgsign=false",
		"commit",
		"-m",
		"test fixture",
	)
	if withResources {
		writeTestFile(t, filepath.Join(mainDir, ".resources"), "existing.txt", "existing")
	}

	binDir := filepath.Join(testRoot, "bin")
	writeTestFile(t, binDir, "mise", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(binDir, "mise"), 0o755); err != nil {
		t.Fatalf("os.Chmod(mise) error = %v", err)
	}

	cmd := exec.CommandContext(t.Context(),
		"bash",
		filepath.Join(repoRoot, "scripts", "worktree.sh"),
		"new",
		"linked-resources",
		"--dir",
		worktreeDir,
		"--skip-install",
	)
	cmd.Dir = mainDir
	cmd.Env = mergeCommandEnv(map[string]string{
		"PATH": binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
	})
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("worktree.sh new error = %v\n%s", err, output)
	}
	return mainDir, worktreeDir
}

func runTestCommand(t *testing.T, dir string, name string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s error = %v\n%s", name, strings.Join(args, " "), err, output)
	}
}

func assertAskpassOutput(t *testing.T, env map[string]string, askpassPath string, prompt string, want string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), askpassPath, prompt)
	cmd.Env = mergeCommandEnv(env)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("askpass %q error = %v\n%s", prompt, err, output)
	}
	if got := strings.TrimSpace(string(output)); got != want {
		t.Fatalf("askpass %q output = %q, want %q", prompt, got, want)
	}
}
