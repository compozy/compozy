package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/marketplace"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	compozysdk "github.com/compozy/compozy/sdk/go"
	"golang.org/x/mod/modfile"
)

func TestBuildBundle(t *testing.T) {
	t.Parallel()

	t.Run("Should Reject Node Entry Outside The Generated Bundle", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePackageBuildFixture(t, dir)
		payload := validDescribePayload()
		payload.Subprocess = extensioncontract.DescribeSubprocess{Command: "node", Args: []string{"dist/index.js"}}
		_, err := buildBundle(t.Context(), BuildRequest{SourceDir: dir}, newBuildTestRunner(&payload))
		if err == nil || !strings.Contains(err.Error(), "dist/index.js") {
			t.Fatalf("buildBundle() error = %v, want missing Node entry dist/index.js", err)
		}
	})

	t.Run("Should Detect Package Go And Override Toolchains", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name         string
			prepare      func(*testing.T, string)
			request      func(string) BuildRequest
			wantBuild    []string
			wantDescribe []string
		}{
			{
				name:         "Should Select Bun Package Scripts",
				prepare:      writePackageBuildFixture,
				request:      func(dir string) BuildRequest { return BuildRequest{SourceDir: dir} },
				wantBuild:    []string{"bun", "run", "build"},
				wantDescribe: []string{"bun", "run", "start", "--", "__describe"},
			},
			{
				name:         "Should Select Go Build",
				prepare:      writeGoBuildFixture,
				request:      func(dir string) BuildRequest { return BuildRequest{SourceDir: dir} },
				wantBuild:    []string{"go", "build", "-o", "dist/bin", "."},
				wantDescribe: []string{"./dist/bin", "__describe"},
			},
			{
				name:    "Should Prefer Build Command Override",
				prepare: writeGoBuildFixture,
				request: func(dir string) BuildRequest {
					return BuildRequest{SourceDir: dir, BuildCmd: []string{"make", "extension"}}
				},
				wantBuild:    []string{"make", "extension"},
				wantDescribe: []string{"./dist/bin", "__describe"},
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				testCase.prepare(t, dir)
				runner := newBuildTestRunner(new(validDescribePayload()))
				if _, err := buildBundle(testutil.Context(t), testCase.request(dir), runner); err != nil {
					t.Fatalf("buildBundle() error = %v", err)
				}
				calls := runner.Commands()
				if len(calls) != 2 {
					t.Fatalf("len(commands) = %d, want 2: %#v", len(calls), calls)
				}
				if !reflect.DeepEqual(calls[0], testCase.wantBuild) {
					t.Fatalf("build command = %#v, want %#v", calls[0], testCase.wantBuild)
				}
				if !reflect.DeepEqual(calls[1], testCase.wantDescribe) {
					t.Fatalf("describe command = %#v, want %#v", calls[1], testCase.wantDescribe)
				}
			})
		}
	})

	t.Run("Should publish a programmable view built with the Go toolchain [UT-167]", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		payload := validDescribePayload()
		payload.Provides = []string{"view.provider"}
		payload.Permissions = []string{"view/patch"}
		payload.Resources.CmdPalette = extensioncontract.CmdPaletteConfig{
			Views: []extensioncontract.CmdPaletteView{{
				ID: "browser", Title: "Browser", Kind: "list", Program: true,
			}},
		}
		result, err := buildBundle(
			testutil.Context(t),
			BuildRequest{SourceDir: dir},
			newBuildTestRunner(&payload),
		)
		if err != nil {
			t.Fatalf("buildBundle(program Go) error = %v", err)
		}
		views := result.Manifest.Resources.CmdPalette.Views
		if len(views) != 1 || views[0].ID != "browser" || !views[0].Program {
			t.Fatalf("built views = %#v, want programmable browser view", views)
		}
	})

	t.Run("Should reject live transcript components built with Go [UT-022]", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		payload := validDescribePayload()
		payload.SDK.MinCompozyVersion = transcriptComponentsFloor
		payload.Provides = []string{"transcript.component_provider", "view.provider"}
		payload.Resources.Transcript = transcriptTestManifest().Resources.Transcript
		payload.Resources.Transcript.Components[0].Live = true
		got, err := buildBundle(t.Context(), BuildRequest{SourceDir: dir}, newBuildTestRunner(&payload))
		const want = "resources.transcript.components[0].live: live components require a TypeScript extension this release"
		if got != nil || err == nil || err.Error() != want {
			t.Fatalf("buildBundle(live Go) = %#v, %v; want %s", got, err, want)
		}
	})

	t.Run("Should publish a resource-only generation without running commands", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		skillDir := filepath.Join(dir, "skills", "writer")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(skillDir) error = %v", err)
		}
		writeFile(t, filepath.Join(skillDir, "SKILL.md"), `---
name: writer
description: Write clear release notes.
---

# Writer
`)
		writeFile(t, filepath.Join(dir, manifestTOMLFileName), `[extension]
name = "resource-only"
version = "0.1.0"
min_compozy_version = "0.0.0"

[[resources.skills]]
path = "skills"
`)
		runner := newBuildTestRunner(new(validDescribePayload()))

		result, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, runner)
		if err != nil {
			t.Fatalf("buildBundle() error = %v", err)
		}
		copied, err := os.ReadFile(filepath.Join(result.GenerationDir, "skills", "writer", "SKILL.md"))
		if err != nil {
			t.Fatalf("os.ReadFile(copied skill) error = %v", err)
		}
		if !strings.Contains(string(copied), "# Writer") {
			t.Fatalf("copied skill = %q, want Writer content", copied)
		}
		if len(runner.Commands()) != 0 {
			t.Fatalf("commands = %#v, want none", runner.Commands())
		}
		unchanged, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, runner)
		if err != nil {
			t.Fatalf("buildBundle(unchanged) error = %v", err)
		}
		if unchanged.GenerationHash != result.GenerationHash {
			t.Fatalf(
				"unchanged generation hash = %q, want %q",
				unchanged.GenerationHash,
				result.GenerationHash,
			)
		}
		writeFile(t, filepath.Join(skillDir, "SKILL.md"), `---
name: writer
description: Edit clear release notes.
---

# Editor
`)
		changed, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, runner)
		if err != nil {
			t.Fatalf("buildBundle(changed) error = %v", err)
		}
		if changed.GenerationHash == result.GenerationHash {
			t.Fatalf("changed generation hash = %q, want a new hash", changed.GenerationHash)
		}
		if len(runner.Commands()) != 0 {
			t.Fatalf("commands after rebuild = %#v, want none", runner.Commands())
		}
	})

	t.Run("Should reject resource-only sources that are not passive static kits", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name      string
			manifest  string
			buildCmd  []string
			resources bool
			wantError string
			wantField string
		}{
			{
				name:      "Should explain how to author a source without a manifest or toolchain",
				wantError: "expected package.json or go.mod, or a native extension.toml",
			},
			{
				name: "Should reject a manifest without static resources",
				manifest: `[extension]
name = "empty"
version = "0.1.0"
min_compozy_version = "0.0.0"
`,
				wantError: "must declare at least one skill",
				wantField: manifestResourcesKey,
			},
			{
				name: "Should reject an authored subprocess",
				manifest: `[extension]
name = "executable"
version = "0.1.0"
min_compozy_version = "0.0.0"

[[resources.skills]]
path = "skills"

[subprocess]
command = "./bin/extension"
`,
				resources: true,
				wantError: "requires package.json or go.mod",
				wantField: manifestSubprocessKey,
			},
			{
				name: "Should reject runtime capabilities",
				manifest: `[extension]
name = "capability"
version = "0.1.0"
min_compozy_version = "0.0.0"

[[resources.skills]]
path = "skills"

[capabilities]
provides = ["tool.provider"]
`,
				resources: true,
				wantError: "requires package.json or go.mod",
				wantField: manifestSubprocessKey,
			},
			{
				name: "Should reject executable hooks",
				manifest: `[extension]
name = "hook"
version = "0.1.0"
min_compozy_version = "0.0.0"

[[resources.skills]]
path = "skills"

[[resources.hooks]]
name = "observe"
event = "prompt.post_assemble"
executor.kind = "subprocess"
executor.command = "node"
executor.args = ["hook.js"]
`,
				resources: true,
				wantError: "requires package.json or go.mod",
				wantField: manifestSubprocessKey,
			},
			{
				name: "Should reject static tool backends",
				manifest: `[extension]
name = "tool"
version = "0.1.0"
min_compozy_version = "0.0.0"

[[resources.skills]]
path = "skills"

[resources.tools.lookup]
description = "Look up content"
read_only = true

[resources.tools.lookup.backend]
kind = "extension_host"
handler = "lookup"
`,
				resources: true,
				wantError: "requires package.json or go.mod",
				wantField: manifestSubprocessKey,
			},
			{
				name: "Should reject MCP server declarations",
				manifest: `[extension]
name = "mcp"
version = "0.1.0"
min_compozy_version = "0.0.0"

[[resources.skills]]
path = "skills"

[resources.mcp_servers.local]
command = "mcp-server"
transport = "stdio"
`,
				resources: true,
				wantError: "requires package.json or go.mod",
				wantField: manifestSubprocessKey,
			},
			{
				name: "Should reject a build command override",
				manifest: `[extension]
name = "custom-build"
version = "0.1.0"
min_compozy_version = "0.0.0"

[[resources.skills]]
path = "skills"
`,
				buildCmd:  []string{"make", "extension"},
				resources: true,
				wantError: "requires package.json or go.mod",
				wantField: "build_command",
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				if testCase.resources {
					skillDir := filepath.Join(dir, "skills", "writer")
					if err := os.MkdirAll(skillDir, 0o755); err != nil {
						t.Fatalf("os.MkdirAll(skillDir) error = %v", err)
					}
					writeFile(t, filepath.Join(skillDir, "SKILL.md"), "# Writer\n")
				}
				if testCase.manifest != "" {
					writeFile(t, filepath.Join(dir, manifestTOMLFileName), testCase.manifest)
				}

				result, err := buildBundle(testutil.Context(t), BuildRequest{
					SourceDir: dir,
					BuildCmd:  testCase.buildCmd,
				}, newBuildTestRunner(new(validDescribePayload())))
				if err == nil || result != nil {
					t.Fatalf("buildBundle() = %#v, %v; want rejection", result, err)
				}
				if !strings.Contains(err.Error(), testCase.wantError) {
					t.Fatalf("buildBundle() error = %v, want %q", err, testCase.wantError)
				}
				if testCase.wantField != "" {
					validationErr, ok := errors.AsType[*ManifestValidationError](err)
					if !ok || validationErr.Field != testCase.wantField {
						t.Fatalf("buildBundle() error = %#v, want validation field %q", err, testCase.wantField)
					}
				}
				generations, globErr := filepath.Glob(filepath.Join(dir, "dist", "gen-*"))
				if globErr != nil {
					t.Fatalf("filepath.Glob(generations) error = %v", globErr)
				}
				if len(generations) != 0 {
					t.Fatalf("published generations = %#v, want none", generations)
				}
			})
		}
	})

	t.Run("Should copy declared resources and emit them deterministically", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		skillDir := filepath.Join(dir, "skills", "writer")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(skillDir) error = %v", err)
		}
		writeFile(t, filepath.Join(skillDir, "SKILL.md"), "# Writer\n")
		writeStaticAgentFixture(t, dir, "writer", true)
		writeAutomationResource(t, dir, "automation/main.toml", `
[[jobs]]
name = "daily"
agent = "writer"
prompt = "Write a digest."
[jobs.schedule]
mode = "cron"
expr = "0 * * * *"
`)
		if err := os.MkdirAll(filepath.Join(dir, "layouts"), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(layouts) error = %v", err)
		}
		writeLayoutJSONFile(t, filepath.Join(dir, "layouts", "two-up.json"), testLayoutResource("two-up"))
		payload := validDescribePayload()
		payload.Resources.Agents = describePaths("agents")
		payload.Resources.Skills = describePaths("skills")
		payload.Resources.Automation = describePaths("automation")
		payload.Resources.Layouts = describePaths("layouts/two-up.json")

		first, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, newBuildTestRunner(&payload))
		if err != nil {
			t.Fatalf("buildBundle(first) error = %v", err)
		}
		copied, err := os.ReadFile(filepath.Join(first.GenerationDir, "skills", "writer", "SKILL.md"))
		if err != nil {
			t.Fatalf("os.ReadFile(copied skill) error = %v", err)
		}
		if string(copied) != "# Writer\n" ||
			!reflect.DeepEqual(manifestResourcePaths(first.Manifest.Resources.Skills), []string{"skills"}) {
			t.Fatalf("copied = %q resources = %#v", copied, first.Manifest.Resources.Skills)
		}
		for _, relativePath := range []string{
			"agents/writer/AGENT.md",
			"agents/writer/SOUL.md",
			"agents/writer/HEARTBEAT.md",
			"automation/main.toml",
			"layouts/two-up.json",
		} {
			if _, err := os.Stat(filepath.Join(first.GenerationDir, relativePath)); err != nil {
				t.Fatalf("os.Stat(copied %q) error = %v", relativePath, err)
			}
		}
		firstManifest, err := os.ReadFile(first.ManifestPath)
		if err != nil {
			t.Fatalf("os.ReadFile(first manifest) error = %v", err)
		}
		for _, declaration := range []string{
			"[[resources.agents]]\n    path = \"agents\"",
			"[[resources.skills]]\n    path = \"skills\"",
			"[[resources.automation]]\n    path = \"automation\"",
			"[[resources.layouts]]\n    path = \"layouts/two-up.json\"",
		} {
			if !strings.Contains(string(firstManifest), declaration) {
				t.Fatalf("manifest = %s, want declaration %q", firstManifest, declaration)
			}
		}
		second, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, newBuildTestRunner(&payload))
		if err != nil {
			t.Fatalf("buildBundle(second) error = %v", err)
		}
		if first.GenerationHash != second.GenerationHash || first.GenerationDir != second.GenerationDir {
			t.Fatalf("generation mismatch: first=%#v second=%#v", first, second)
		}
		secondManifest, err := os.ReadFile(second.ManifestPath)
		if err != nil {
			t.Fatalf("os.ReadFile(second manifest) error = %v", err)
		}
		if !slices.Equal(firstManifest, secondManifest) {
			t.Fatal("generated extension.toml bytes differ across identical builds")
		}
	})

	t.Run("Should reject invalid declared automation before publishing a generation", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		if err := os.MkdirAll(filepath.Join(dir, "automation"), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(automation) error = %v", err)
		}
		writeFile(t, filepath.Join(dir, "automation", "jobs.toml"), `
[[jobs]]
name = "daily"
agent = "writer"
prompt = "Write a digest."
[jobs.schedule]
mode = "cron"
expr = "not-a-cron"
`)
		payload := validDescribePayload()
		payload.Resources.Automation = describePaths("automation")
		_, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, newBuildTestRunner(&payload))
		if err == nil || !strings.Contains(err.Error(), "automation/jobs.toml") ||
			!strings.Contains(err.Error(), "expr is invalid") {
			t.Fatalf("buildBundle() error = %v, want positioned automation validation", err)
		}
		generations, globErr := filepath.Glob(filepath.Join(dir, "dist", "gen-*"))
		if globErr != nil {
			t.Fatalf("filepath.Glob(generations) error = %v", globErr)
		}
		if len(generations) != 0 {
			t.Fatalf("published generations = %#v, want none", generations)
		}
	})

	t.Run("Should reject declared resource overlaps and symlinks", func(t *testing.T) {
		t.Parallel()

		t.Run("Should reject overlapping declarations", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writeGoBuildFixture(t, dir)
			if err := os.MkdirAll(filepath.Join(dir, "resources", "nested"), 0o755); err != nil {
				t.Fatalf("os.MkdirAll(resources) error = %v", err)
			}
			payload := validDescribePayload()
			payload.Resources.Skills = describePaths("resources")
			payload.Resources.Loops = describePaths("resources/nested")
			_, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, newBuildTestRunner(&payload))
			if !errors.Is(err, ErrManifestInvalid) || !strings.Contains(err.Error(), "overlap") {
				t.Fatalf("buildBundle() error = %v, want overlap rejection", err)
			}
		})

		t.Run("Should reject symlinks inside declared resources", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writeGoBuildFixture(t, dir)
			resourceDir := filepath.Join(dir, "skills")
			if err := os.MkdirAll(resourceDir, 0o755); err != nil {
				t.Fatalf("os.MkdirAll(skills) error = %v", err)
			}
			outside := filepath.Join(t.TempDir(), "outside.md")
			writeFile(t, outside, "outside")
			if err := os.Symlink(outside, filepath.Join(resourceDir, "escape.md")); err != nil {
				t.Fatalf("os.Symlink() error = %v", err)
			}
			payload := validDescribePayload()
			payload.Resources.Skills = describePaths("skills")
			_, err := buildBundle(testutil.Context(t), BuildRequest{SourceDir: dir}, newBuildTestRunner(&payload))
			if !errors.Is(err, ErrManifestInvalid) || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("buildBundle() error = %v, want symlink rejection", err)
			}
		})
	})

	t.Run("Should Time Out Describe Without Partial Manifest", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		runner := newBuildTestRunner(new(validDescribePayload()))
		runner.blockDescribe = true
		_, err := buildBundle(testutil.Context(t), BuildRequest{
			SourceDir: dir,
			Timeout:   10 * time.Millisecond,
		}, runner)
		if err == nil || !strings.Contains(err.Error(), "describe timed out") {
			t.Fatalf("buildBundle() error = %v, want describe timeout", err)
		}
		matches, globErr := filepath.Glob(filepath.Join(dir, "dist", "**", "extension.toml"))
		if globErr != nil {
			t.Fatalf("filepath.Glob() error = %v", globErr)
		}
		if len(matches) != 0 {
			t.Fatalf("partial manifests = %#v, want none", matches)
		}
	})

	t.Run("Should end a build command that hangs", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		synctest.Test(t, func(t *testing.T) {
			runner := newBuildTestRunner(new(validDescribePayload()))
			runner.blockBuild = true
			_, err := buildBundle(t.Context(), BuildRequest{SourceDir: dir}, runner)
			if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "build timed out") {
				t.Fatalf("buildBundle() error = %v, want build timeout", err)
			}
			if calls := runner.Commands(); len(calls) != 1 {
				t.Fatalf("commands = %#v, want no describe after the timeout", calls)
			}
		})
	})

	t.Run("Should Reject Unknown Provide Before Manifest Write", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		payload := validDescribePayload()
		payload.Provides = []string{"prompt.provider"}
		_, err := buildBundle(
			testutil.Context(t),
			BuildRequest{SourceDir: dir},
			newBuildTestRunner(&payload),
		)
		if err == nil || !strings.Contains(err.Error(), "prompt.provider") {
			t.Fatalf("buildBundle() error = %v, want unknown provide", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "dist", "extension.toml")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("root manifest stat error = %v, want not exist", statErr)
		}
	})

	t.Run("Should Stamp SDK Compatibility And Ignore Authored Manifest", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		writeFile(t, filepath.Join(dir, "extension.toml"), `[extension]
name = "stale"
version = "9.9.9"
min_compozy_version = "9.9.9"
`)
		payload := validDescribePayload()
		payload.SDK.MinCompozyVersion = "0.3.0-beta.1"
		result, err := buildBundle(
			testutil.Context(t),
			BuildRequest{SourceDir: dir},
			newBuildTestRunner(&payload),
		)
		if err != nil {
			t.Fatalf("buildBundle() error = %v", err)
		}
		if result.Manifest.MinCompozyVersion != compozysdk.MinCompozyVersion {
			t.Fatalf(
				"MinCompozyVersion = %q, want SDK floor %q",
				result.Manifest.MinCompozyVersion,
				compozysdk.MinCompozyVersion,
			)
		}
	})

	t.Run("Should Keep The Highest Compatibility Floor", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name     string
			declared string
			want     string
		}{
			{
				name:     "Should Keep A Declared Floor Above The SDK Floor",
				declared: "0.3.0-beta.2",
				want:     "0.3.0-beta.2",
			},
			{
				name:     "Should Raise A Declared Floor Below The SDK Floor",
				declared: "0.0.1",
				want:     compozysdk.MinCompozyVersion,
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				writeGoBuildFixture(t, dir)
				payload := validDescribePayload()
				payload.SDK.MinCompozyVersion = tc.declared
				result, err := buildBundle(
					testutil.Context(t),
					BuildRequest{SourceDir: dir},
					newBuildTestRunner(&payload),
				)
				if err != nil {
					t.Fatalf("buildBundle() error = %v", err)
				}
				if result.Manifest.MinCompozyVersion != tc.want {
					t.Fatalf(
						"MinCompozyVersion = %q, want %q",
						result.Manifest.MinCompozyVersion,
						tc.want,
					)
				}
			})
		}
	})

	t.Run("Should Reject An Invalid Declared Compatibility Floor", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeGoBuildFixture(t, dir)
		payload := validDescribePayload()
		payload.SDK.MinCompozyVersion = "0.7"
		_, err := buildBundle(
			testutil.Context(t),
			BuildRequest{SourceDir: dir},
			newBuildTestRunner(&payload),
		)
		if !errors.Is(err, ErrManifestInvalid) || !strings.Contains(err.Error(), "sdk.min_compozy_version") {
			t.Fatalf("buildBundle() error = %v, want invalid sdk.min_compozy_version", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "dist", "extension.toml")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("manifest stat error = %v, want not exist", statErr)
		}
	})

	t.Run("Should Reject Output Containing Source Without Removing Files", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		sourceDir := filepath.Join(root, "source")
		if err := os.MkdirAll(sourceDir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(source) error = %v", err)
		}
		writeGoBuildFixture(t, sourceDir)
		sentinel := filepath.Join(root, "keep.txt")
		writeFile(t, sentinel, "keep")

		_, err := buildBundle(testutil.Context(t), BuildRequest{
			SourceDir: sourceDir,
			OutputDir: root,
		}, newBuildTestRunner(new(validDescribePayload())))
		if err == nil || !strings.Contains(err.Error(), "must not contain the source") {
			t.Fatalf("buildBundle() error = %v, want overlapping output rejection", err)
		}
		data, readErr := os.ReadFile(sentinel)
		if readErr != nil {
			t.Fatalf("os.ReadFile(sentinel) error = %v", readErr)
		}
		if string(data) != "keep" {
			t.Fatalf("sentinel content = %q, want keep", data)
		}
	})
}

func TestManifestFromDescribeResources(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse a hook declaration without an SDK handler", func(t *testing.T) {
		t.Parallel()
		payload := validDescribePayload()
		payload.HookEvents = []extensioncontract.DescribeHookEvent{{Event: "input.pre_submit"}}
		_, err := manifestFromDescribe(&payload)
		invalid, ok := errors.AsType[*ManifestValidationError](err)
		if !ok || invalid.Field != "hook_events" || invalid.Value != "input.pre_submit" ||
			!strings.Contains(invalid.Message, "one-shot SDK hook handler") {
			t.Fatalf("manifestFromDescribe() error = %v, want handler registration guidance for input.pre_submit", err)
		}
	})

	t.Run("Should add one-shot arguments only to hook commands", func(t *testing.T) {
		t.Parallel()
		payload := validDescribePayload()
		payload.Subprocess.Args = []string{"serve"}
		payload.HookEvents = []extensioncontract.DescribeHookEvent{
			{Event: "prompt.post_assemble", Handler: true},
			{Event: "input.pre_submit", Handler: true},
		}
		manifest, err := manifestFromDescribe(&payload)
		if err != nil {
			t.Fatal(err)
		}
		if len(manifest.Resources.Hooks) != 2 {
			t.Fatalf("hooks = %#v", manifest.Resources.Hooks)
		}
		for _, hook := range manifest.Resources.Hooks {
			want := []string{"serve", "--hook", hook.Event}
			if !slices.Equal(hook.Executor.Args, want) {
				t.Fatalf("hook %s args = %q, want %q", hook.Event, hook.Executor.Args, want)
			}
		}
		if !slices.Equal(manifest.Subprocess.Args, []string{"serve"}) {
			t.Fatalf("server args = %q", manifest.Subprocess.Args)
		}
	})

	fixture := unicodeSeparatorSchemaFixture(t)
	for _, tc := range []struct {
		name         string
		inputDigest  string
		outputDigest string
		wantError    string
	}{
		{"Should accept the published separator digest", fixture.IdentitySHA256, fixture.IdentitySHA256, ""},
		{"Should accept the TypeScript separator digest", fixture.SHA256, fixture.SHA256, ""},
		{"Should reject an unrelated input digest", strings.Repeat("0", 64), fixture.SHA256, "input_schema_digest does not match"},
		{"Should reject an unrelated output digest", fixture.IdentitySHA256, strings.Repeat("0", 64), "output_schema_digest does not match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			payload := validDescribePayload()
			payload.Provides = []string{extensionprotocol.CapabilityToolProvider}
			payload.Tools = []toolspkg.ExtensionToolRuntimeDescriptor{{
				ID: "ext__fixture__search", Handler: "search", ReadOnly: true, Risk: toolspkg.RiskRead,
				InputSchema: fixture.Schema, InputSchemaDigest: tc.inputDigest,
				OutputSchema: fixture.Schema, OutputSchemaDigest: tc.outputDigest,
			}}
			_, err := manifestFromDescribe(&payload)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("manifestFromDescribe() error = %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("manifestFromDescribe() error = %v", err)
			}
		})
	}

	t.Run("Should preserve tool approvals through TOML and reject runtime drift", func(t *testing.T) {
		t.Parallel()
		input := json.RawMessage(
			`{"type":"object","properties":{"memo":{"type":"string"},"request_id":{"type":"string"}}}`,
		)
		digest, err := toolspkg.SchemaDigest(input)
		if err != nil {
			t.Fatal(err)
		}
		payload := validDescribePayload()
		payload.Provides = []string{extensionprotocol.CapabilityToolProvider}
		payload.Tools = []toolspkg.ExtensionToolRuntimeDescriptor{
			{
				ID:                "ext__fixture__pay",
				Handler:           "pay",
				Risk:              toolspkg.RiskMutating,
				InputSchema:       input,
				InputSchemaDigest: digest,
				Approval: &ToolApproval{
					Payment:        true,
					IdempotencyKey: "/request_id",
					Editable:       []toolspkg.EditableField{{Path: "/memo", Kind: "text", Label: "Memo"}},
				},
			},
		}
		manifest, err := manifestFromDescribe(&payload)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := encodeManifestTOML(manifest)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := loadManifestTOMLContent("extension.toml", raw)
		if err != nil {
			t.Fatal(err)
		}
		descriptors, err := ResolveManifestToolDescriptors(loaded)
		if err != nil {
			t.Fatal(err)
		}
		if len(descriptors) != 1 || !runtimeDescriptorMatches(&descriptors[0], payload.Tools[0]) {
			t.Fatalf("Unexpected runtime descriptors: %+v", descriptors)
		}
		payload.Tools[0].Approval.Editable[0].Path = "/request_id"
		if manifest.Resources.Tools["pay"].Approval.Editable[0].Path != "/memo" ||
			runtimeDescriptorMatches(&descriptors[0], payload.Tools[0]) {
			t.Fatal("A runtime declaration changed the approved input fields.")
		}
		if _, err := manifestFromDescribe(&payload); err == nil {
			t.Fatal("The manifest accepted an editable idempotency key.")
		}
	})

	t.Run("Should map every declared resource kind in sorted order", func(t *testing.T) {
		t.Parallel()

		payload := validDescribePayload()
		payload.Resources = extensioncontract.DescribeResources{
			Skills:     describePaths("skills/z", "skills/a"),
			Loops:      describePaths("loops"),
			Agents:     describePaths("agents"),
			Automation: describePaths("automation/z.toml", "automation/a.toml"),
			Layouts:    describePaths("layouts"),
			CmdPalette: extensioncontract.CmdPaletteConfig{
				Commands: []extensioncontract.CmdPaletteCommand{{
					ID: "open", Title: "Open fixture", Icon: "terminal",
					Action: extensioncontract.CmdPaletteAction{Kind: "navigate", App: "sessions"},
				}},
			},
		}
		manifest, err := manifestFromDescribe(&payload)
		if err != nil {
			t.Fatalf("manifestFromDescribe() error = %v", err)
		}
		want := ResourcesConfig{
			Skills:     []ManifestResourcePath{{Path: "skills/a"}, {Path: "skills/z"}},
			Loops:      []ManifestResourcePath{{Path: "loops"}},
			Agents:     []ManifestResourcePath{{Path: "agents"}},
			Automation: []ManifestResourcePath{{Path: "automation/a.toml"}, {Path: "automation/z.toml"}},
			Layouts:    []ManifestResourcePath{{Path: "layouts"}},
			CmdPalette: extensioncontract.CmdPaletteConfig{
				Commands: []extensioncontract.CmdPaletteCommand{{
					ID: "open", Title: "Open fixture", Icon: "terminal",
					Action: extensioncontract.CmdPaletteAction{Kind: "navigate", App: "sessions"},
				}},
			},
		}
		if !reflect.DeepEqual(manifest.Resources, want) {
			t.Fatalf("manifest.Resources = %#v, want %#v", manifest.Resources, want)
		}
	})

	t.Run("Should preserve profile declarations and placed resources", func(t *testing.T) {
		t.Parallel()

		inputSchema := json.RawMessage(`{"type":"object"}`)
		inputDigest, err := toolspkg.SchemaDigest(inputSchema)
		if err != nil {
			t.Fatalf("toolspkg.SchemaDigest() error = %v", err)
		}
		payload := validDescribePayload()
		payload.Provides = []string{extensionprotocol.CapabilityToolProvider}
		payload.Profiles = []extensioncontract.DescribeProfile{{
			Name: " finance ", Color: " #d6a647 ",
			Defaults:    extensioncontract.DescribeProfileDefaults{Agent: " analyst "},
			Credentials: []extensioncontract.DescribeProfileCredential{{Provider: " openai ", Slot: " api_key "}},
		}}
		payload.Resources.Skills = []extensioncontract.DescribeResourcePath{{
			Path: " skills/analyst ", Profile: " finance ",
		}}
		payload.Tools = []toolspkg.ExtensionToolRuntimeDescriptor{{
			Profile: " finance ", ID: "ext__fixture__review", Handler: "review",
			InputSchema: inputSchema, InputSchemaDigest: inputDigest, ReadOnly: true, Risk: toolspkg.RiskRead,
		}}
		payload.HookEvents = []extensioncontract.DescribeHookEvent{{
			Event: " prompt.post_assemble ", Profile: " finance ", Handler: true,
		}}

		manifest, err := manifestFromDescribe(&payload)
		if err != nil {
			t.Fatalf("manifestFromDescribe() error = %v", err)
		}
		if len(manifest.Profiles) != 1 || manifest.Profiles[0].Name != "finance" ||
			manifest.Profiles[0].Defaults.Agent != "analyst" ||
			len(manifest.Profiles[0].Credentials) != 1 || manifest.Profiles[0].Credentials[0].Slot != "api_key" {
			t.Fatalf("manifest.Profiles = %#v, want normalized finance declaration", manifest.Profiles)
		}
		if got := manifest.Resources.Skills; !reflect.DeepEqual(
			got,
			[]ManifestResourcePath{{Path: "skills/analyst", Profile: "finance"}},
		) {
			t.Fatalf("manifest.Resources.Skills = %#v, want profile placement", got)
		}
		if got := manifest.Resources.Tools["review"].Profile; got != "finance" {
			t.Fatalf("manifest.Resources.Tools[review].Profile = %q, want finance", got)
		}
		if got := manifest.Resources.Hooks[0].Profile; got != "finance" {
			t.Fatalf("manifest.Resources.Hooks[0].Profile = %q, want finance", got)
		}
	})
}

func TestManifestFromDescribeInputs(t *testing.T) {
	// Serial: the suite stamps daemon 0.6.0, below the floor described inputs must declare.
	withDaemonVersion(t, subprocessInputsFloor)

	describedInputsPayload := func() extensioncontract.DescribePayload {
		payload := validDescribePayload()
		payload.RequiresEnv = []string{"ACME_TOKEN", "ACME_REGION"}
		payload.SDK.MinCompozyVersion = subprocessInputsFloor
		payload.Inputs = []extensioncontract.DescribeInput{
			{
				ID: " api_token ", Prompt: " API token for Acme ", Type: "secret", Required: true,
				Binding: extensioncontract.DescribeInputBinding{Type: "env", Name: " ACME_TOKEN "},
			},
			{
				ID: "region", Prompt: "Acme region", Type: "identifier",
				Binding: extensioncontract.DescribeInputBinding{Type: "env", Name: "ACME_REGION"},
				Default: json.RawMessage(`"us_east"`),
			},
		}
		return payload
	}

	t.Run("Should carry described inputs into the manifest and its generated TOML", func(t *testing.T) {
		t.Parallel()

		payload := describedInputsPayload()
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		decoded, err := decodeDescribePayload(data)
		if err != nil {
			t.Fatalf("decodeDescribePayload() error = %v", err)
		}
		manifest, err := manifestFromDescribe(&decoded)
		if err != nil {
			t.Fatalf("manifestFromDescribe() error = %v", err)
		}
		want := []ManifestInput{
			{
				ID: "api_token", Prompt: "API token for Acme", Type: "secret", Required: true,
				Binding: marketplace.InputBinding{Type: "env", Name: "ACME_TOKEN"},
			},
			{
				ID: "region", Prompt: "Acme region", Type: "identifier",
				Binding: marketplace.InputBinding{Type: "env", Name: "ACME_REGION"},
				Default: json.RawMessage(`"us_east"`),
			},
		}
		if !reflect.DeepEqual(manifest.Inputs, want) {
			t.Fatalf("manifest.Inputs = %#v, want %#v", manifest.Inputs, want)
		}
		if got := manifest.SubprocessInputs(); len(got) != 2 {
			t.Fatalf("SubprocessInputs() = %#v, want both described inputs", got)
		}

		encoded, err := encodeManifestTOML(manifest)
		if err != nil {
			t.Fatalf("encodeManifestTOML() error = %v", err)
		}
		reloaded, err := loadManifestTOMLContent(manifestTOMLFileName, encoded)
		if err != nil {
			t.Fatalf("loadManifestTOMLContent() error = %v\n%s", err, encoded)
		}
		if !reflect.DeepEqual(reloaded.Inputs, want) {
			t.Fatalf("reloaded Inputs = %#v, want %#v", reloaded.Inputs, want)
		}
	})

	t.Run("Should leave a payload without inputs unchanged", func(t *testing.T) {
		t.Parallel()

		payload := validDescribePayload()
		payload.RequiresEnv = []string{"ACME_TOKEN"}
		manifest, err := manifestFromDescribe(&payload)
		if err != nil {
			t.Fatalf("manifestFromDescribe() error = %v", err)
		}
		if manifest.Inputs != nil || !slices.Equal(manifest.RequiresEnv, []string{"ACME_TOKEN"}) {
			t.Fatalf("manifest = Inputs %#v RequiresEnv %#v, want no inputs", manifest.Inputs, manifest.RequiresEnv)
		}
		encoded, err := encodeManifestTOML(manifest)
		if err != nil {
			t.Fatalf("encodeManifestTOML() error = %v", err)
		}
		if strings.Contains(string(encoded), "[[inputs]]") {
			t.Fatalf("generated manifest declares inputs:\n%s", encoded)
		}
	})

	for _, tc := range []struct {
		name   string
		mutate func(*extensioncontract.DescribePayload)
		want   string
	}{
		{
			name: "Should reject a secret input with a default",
			mutate: func(payload *extensioncontract.DescribePayload) {
				payload.Inputs[0].Default = json.RawMessage(`"leaked"`)
			},
			want: "default must not be set for secret inputs",
		},
		{
			name: "Should reject an input bound to an undeclared env name",
			mutate: func(payload *extensioncontract.DescribePayload) {
				payload.Inputs[0].Binding.Name = "OTHER_TOKEN"
			},
			want: "input is not bound to any declared MCP server or requires_env entry",
		},
		{
			name: "Should reject inputs below the subprocess input floor",
			mutate: func(payload *extensioncontract.DescribePayload) {
				payload.SDK.MinCompozyVersion = "0.3.0-beta.1"
			},
			want: "subprocess-bound inputs require min_compozy_version " + subprocessInputsFloor,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			payload := describedInputsPayload()
			tc.mutate(&payload)
			_, err := manifestFromDescribe(&payload)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("manifestFromDescribe() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestValidateBundle(t *testing.T) {
	t.Parallel()

	t.Run("Should validate automation and layout declarations", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "automation"), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(automation) error = %v", err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "layouts"), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(layouts) error = %v", err)
		}
		writeFile(t, filepath.Join(dir, manifestTOMLFileName), `
[extension]
name = "resource-only"
version = "0.1.0"
min_compozy_version = "0.3.0-beta.1"

[[resources.automation]]
path = "automation"

[[resources.layouts]]
path = "layouts"

[subprocess]
command = "./bin"
`)
		manifest, issues, err := ValidateBundle(dir)
		if err != nil {
			t.Fatalf("ValidateBundle() error = %v", err)
		}
		if manifest == nil || len(issues) != 0 {
			t.Fatalf("ValidateBundle() manifest = %#v issues = %#v, want valid", manifest, issues)
		}
	})

	t.Run("Should reject the removed bundles resource field", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, manifestTOMLFileName), `
[extension]
name = "legacy-bundle"
version = "0.1.0"
min_compozy_version = "0.3.0-beta.1"

[resources]
bundles = ["bundles"]

[subprocess]
command = "./bin"
`)
		manifest, issues, err := ValidateBundle(dir)
		if err != nil {
			t.Fatalf("ValidateBundle() error = %v", err)
		}
		if manifest != nil {
			t.Fatalf("ValidateBundle() manifest = %#v, want nil", manifest)
		}
		if len(issues) != 1 {
			t.Fatalf("ValidateBundle() issues = %#v, want one", issues)
		}
		if issues[0].Field != "resources.bundles" ||
			!strings.Contains(issues[0].Message, `unknown manifest field "resources.bundles"`) {
			t.Fatalf(
				"ValidateBundle() issue = %#v, want resources.bundles unknown-field issue",
				issues[0],
			)
		}
	})

	t.Run("Should Return Positioned TOML Syntax Issue", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, manifestTOMLFileName), strings.Join([]string{
			"[extension]",
			`name = "broken"`,
			`version = "0.1.0"`,
			`min_compozy_version = "0.3.0-beta.1"`,
			"[permissions]",
			"requires = []",
			"  @",
		}, "\n"))
		manifest, issues, err := ValidateBundle(dir)
		if err != nil {
			t.Fatalf("ValidateBundle() error = %v", err)
		}
		if manifest != nil {
			t.Fatalf("manifest = %#v, want nil", manifest)
		}
		if len(issues) != 1 {
			t.Fatalf("issues = %#v, want one", issues)
		}
		if issues[0].Line != 7 || issues[0].Column != 3 {
			t.Fatalf("issue position = %d:%d, want 7:3", issues[0].Line, issues[0].Column)
		}
	})

	t.Run("Should clamp JSON offsets before converting them to indexes", func(t *testing.T) {
		t.Parallel()

		data := []byte("a\nb")
		for _, test := range []struct {
			name       string
			offset     int64
			wantLine   int
			wantColumn int
		}{
			{name: "negative", offset: -1, wantLine: 1, wantColumn: 1},
			{name: "start", offset: 1, wantLine: 1, wantColumn: 1},
			{name: "beyond file", offset: int64(^uint64(0) >> 1), wantLine: 2, wantColumn: 2},
		} {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				line, column := sourcePositionFromJSONOffset(data, test.offset)
				if line != test.wantLine || column != test.wantColumn {
					t.Fatalf(
						"sourcePositionFromJSONOffset(%d) = %d:%d, want %d:%d",
						test.offset,
						line,
						column,
						test.wantLine,
						test.wantColumn,
					)
				}
			})
		}
	})

	t.Run("Should Return Derived Consent Areas", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, manifestJSONFileName), `{
  "extension": {
    "name": "consent-fixture",
    "version": "0.1.0",
    "min_compozy_version": "0.3.0-beta.1"
  },
  "permissions": {"requires": ["sessions/create", "logs/list"]},
  "capabilities": {"provides": []},
  "subprocess": {"command": "./bin"}
}`)
		report, err := ValidateBundleReport(dir)
		if err != nil {
			t.Fatalf("ValidateBundleReport() error = %v", err)
		}
		want := []ConsentArea{{Area: "logs", Access: "read"}, {Area: "sessions", Access: "write"}}
		if !reflect.DeepEqual(report.ConsentAreas, want) {
			t.Fatalf("ConsentAreas = %#v, want %#v", report.ConsentAreas, want)
		}
		if len(report.Issues) != 0 || report.Manifest == nil {
			t.Fatalf("report = %#v, want valid manifest without issues", report)
		}
	})
}

func TestScaffoldExtension(t *testing.T) {
	t.Parallel()

	t.Run("Should reject the retired scaffold template", func(t *testing.T) {
		t.Parallel()

		_, err := ScaffoldExtension(ScaffoldRequest{
			Name:      "my-ext",
			Template:  ScaffoldTemplate("memory-backend-ts"),
			Directory: filepath.Join(t.TempDir(), "my-ext"),
		})
		if err == nil || err.Error() != `extension: unknown scaffold template "memory-backend-ts"` {
			t.Fatalf("ScaffoldExtension() error = %v, want unknown scaffold template", err)
		}
	})

	expectedTemplates := []ScaffoldTemplate{

		ScaffoldTemplateHeartbeatSourceGo,
		ScaffoldTemplateLoopWatchSourceGo,
		ScaffoldTemplateToolProviderGo,
		ScaffoldTemplateToolProviderTS,
		ScaffoldTemplateTranscriptComponentGo,
		ScaffoldTemplateTranscriptComponentTS,
		ScaffoldTemplateViewProviderTS,
	}
	if templates := ScaffoldTemplates(); !slices.Equal(templates, expectedTemplates) {
		t.Fatalf("ScaffoldTemplates() = %v, want %v", templates, expectedTemplates)
	}
	releaseReferences, err := resolveScaffoldSDKReferences("v0.3.0-beta.7", t.TempDir())
	if err != nil {
		t.Fatalf("resolveScaffoldSDKReferences(release) error = %v", err)
	}
	if releaseReferences.goVersion != "v0.3.0-beta.7" || releaseReferences.goReplace != "" ||
		releaseReferences.typescript != "0.3.0-beta.7" || releaseReferences.react != releaseReferences.typescript {
		t.Fatalf("release SDK references = %#v, want release-aligned versions", releaseReferences)
	}
	// Development stamps that `semver.IsValid` accepts must still resolve the
	// checkout's SDKs: an all-digit short commit hash and describe suffixes.
	for _, buildVersion := range []string{"42917551", "v0.3.0-4-g1a2b3c4", "v0.3.0-beta.7-dirty", "dev"} {
		t.Run("Should use checkout SDKs for "+buildVersion, func(t *testing.T) {
			t.Parallel()

			developmentReferences, err := resolveScaffoldSDKReferences(buildVersion, "")
			if err != nil {
				t.Fatalf("resolveScaffoldSDKReferences(%q) error = %v", buildVersion, err)
			}
			if developmentReferences.goVersion != "v0.0.0" || developmentReferences.goReplace == "" ||
				!strings.HasPrefix(
					developmentReferences.typescript,
					"file:",
				) || !strings.HasSuffix(developmentReferences.react, "/sdk/react") {
				t.Fatalf(
					"SDK references for %q = %#v, want development checkout references",
					buildVersion,
					developmentReferences,
				)
			}
		})
	}

	for _, template := range expectedTemplates {
		t.Run("Should Render "+string(template)+" Without Dual Declaration", func(t *testing.T) {
			t.Parallel()

			target := filepath.Join(t.TempDir(), "hello-extension")
			result, err := ScaffoldExtension(ScaffoldRequest{
				Name:      "hello-extension",
				Template:  template,
				Directory: target,
			})
			if err != nil {
				t.Fatalf("ScaffoldExtension() error = %v", err)
			}
			if template == ScaffoldTemplateHeartbeatSourceGo {
				repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
				if err != nil {
					t.Fatal(err)
				}
				edit := exec.CommandContext(
					t.Context(),
					"go",
					"mod",
					"edit",
					"-replace",
					"github.com/compozy/compozy/sdk/go="+filepath.Join(repoRoot, "sdk", "go"),
				)
				edit.Dir = target
				if output, err := edit.CombinedOutput(); err != nil {
					t.Fatalf("go mod edit: %v\n%s", err, output)
				}
				build := exec.CommandContext(
					t.Context(),
					"go",
					"build",
					"-o",
					filepath.Join(t.TempDir(), "extension-bin"),
					".",
				)
				build.Dir = target
				build.Env = append(os.Environ(), "CGO_ENABLED=0")
				if output, err := build.CombinedOutput(); err != nil {
					t.Fatalf("build heartbeat scaffold: %v\n%s", err, output)
				}
			}
			if len(result.Files) == 0 || !slices.IsSorted(result.Files) {
				t.Fatalf("Files = %v, want non-empty sorted paths", result.Files)
			}
			for _, relative := range result.Files {
				if relative == manifestTOMLFileName || relative == manifestJSONFileName {
					t.Fatalf("template %q contains hand-authored manifest %q", template, relative)
				}
				data, err := os.ReadFile(filepath.Join(result.Directory, relative))
				if err != nil {
					t.Fatalf("read scaffold file %q: %v", relative, err)
				}
				content := string(data)
				for _, forbidden := range []string{
					"__EXTENSION_NAME__",
					"__COMPOZY_GO_SDK_VERSION__",
					"__COMPOZY_GO_SDK_REPLACE__",
					"__COMPOZY_TS_SDK_REFERENCE__",
					"__COMPOZY_REACT_SDK_REFERENCE__",
					"min_compozy_version",
					`"private": true`,
				} {
					if strings.Contains(content, forbidden) {
						t.Fatalf("template %q file %q contains forbidden %q", template, relative, forbidden)
					}
				}
				if relative == "package.json" && template == ScaffoldTemplateViewProviderTS {
					var pkg struct {
						Dependencies map[string]string `json:"dependencies"`
					}
					if err := json.Unmarshal(data, &pkg); err != nil {
						t.Fatal(err)
					}
					react := pkg.Dependencies["@compozy/extension-react"]
					if react == "" || (strings.HasPrefix(react, "file:") && !strings.HasSuffix(react, "/sdk/react")) {
						t.Fatalf("React SDK reference = %q", react)
					}
				}
				if relative == "go.mod" {
					parsed, err := modfile.Parse(relative, data, nil)
					if err != nil {
						t.Fatalf("modfile.Parse(%q) error = %v", relative, err)
					}
					const sdkModulePath = "github.com/compozy/compozy/sdk/go"
					var sdkVersion string
					for _, requirement := range parsed.Require {
						if requirement.Mod.Path == sdkModulePath {
							sdkVersion = requirement.Mod.Version
							break
						}
					}
					if sdkVersion == "" {
						t.Fatalf(
							"template %q go.mod SDK version = %q, want a resolved version",
							template,
							sdkVersion,
						)
					}
				}
			}
		})
	}

	t.Run("Should Preserve A Non Empty Target", func(t *testing.T) {
		t.Parallel()

		target := filepath.Join(t.TempDir(), "occupied")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatalf("create occupied target: %v", err)
		}
		sentinel := filepath.Join(target, "keep.txt")
		writeFile(t, sentinel, "keep")
		_, err := ScaffoldExtension(ScaffoldRequest{
			Name:      "occupied",
			Template:  ScaffoldTemplateToolProviderGo,
			Directory: target,
		})
		if err == nil || !strings.Contains(err.Error(), "not empty") {
			t.Fatalf("ScaffoldExtension() error = %v, want non-empty target rejection", err)
		}
		data, err := os.ReadFile(sentinel)
		if err != nil {
			t.Fatalf("read preserved target: %v", err)
		}
		if string(data) != "keep" {
			t.Fatalf("preserved target content = %q, want keep", data)
		}
	})
}

type buildTestRunner struct {
	mu            sync.Mutex
	commands      [][]string
	payload       extensioncontract.DescribePayload
	blockBuild    bool
	blockDescribe bool
}

func newBuildTestRunner(payload *extensioncontract.DescribePayload) *buildTestRunner {
	return &buildTestRunner{payload: *payload}
}

func (r *buildTestRunner) LookPath(file string) (string, error) {
	if file == "bun" {
		return "/test/bin/bun", nil
	}
	return "", os.ErrNotExist
}

func (r *buildTestRunner) Run(
	ctx context.Context,
	_ string,
	argv []string,
) (buildCommandOutput, error) {
	r.mu.Lock()
	r.commands = append(r.commands, slices.Clone(argv))
	r.mu.Unlock()
	if !slices.Contains(argv, "__describe") {
		if r.blockBuild {
			<-ctx.Done()
			return buildCommandOutput{}, ctx.Err()
		}
		return buildCommandOutput{}, nil
	}
	if r.blockDescribe {
		<-ctx.Done()
		return buildCommandOutput{}, ctx.Err()
	}
	data, err := json.Marshal(r.payload)
	if err != nil {
		return buildCommandOutput{}, err
	}
	return buildCommandOutput{Stdout: data}, nil
}

func (r *buildTestRunner) Commands() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	commands := make([][]string, 0, len(r.commands))
	for _, command := range r.commands {
		commands = append(commands, slices.Clone(command))
	}
	return commands
}

func validDescribePayload() extensioncontract.DescribePayload {
	return extensioncontract.DescribePayload{
		Name:        "fixture",
		Version:     "0.1.0",
		Description: "Build fixture",
		Provides:    []string{},
		Permissions: []string{},
		Subprocess:  extensioncontract.DescribeSubprocess{Command: "./bin"},
		SDK: extensioncontract.DescribeSDKInfo{
			Name:              "test-sdk",
			Version:           "0.1.0",
			ProtocolVersion:   "1",
			MinCompozyVersion: "0.3.0-beta.1",
		},
	}
}

func describePaths(paths ...string) []extensioncontract.DescribeResourcePath {
	resources := make([]extensioncontract.DescribeResourcePath, 0, len(paths))
	for _, path := range paths {
		resources = append(resources, extensioncontract.DescribeResourcePath{Path: path})
	}
	return resources
}

func writeGoBuildFixture(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/build-fixture\n\ngo 1.26.4\n")
}

func writePackageBuildFixture(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "package.json"), `{
  "scripts": {"build": "tsc", "start": "node dist/index.js"}
}`)
}

func TestManifestlessValidationReport(t *testing.T) {
	for _, component := range []string{"skills", "mcp.json"} {
		t.Run("Should report unreadable nested manifest before data resolution with "+component, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			manifestPath := filepath.Join(root, ".claude-plugin", "plugin.json")
			if err := os.MkdirAll(manifestPath, 0o700); err != nil {
				t.Fatal(err)
			}
			if component == "skills" {
				if err := os.MkdirAll(filepath.Join(root, component), 0o700); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFile(t, filepath.Join(root, component), `{}`)
			}
			report, err := ValidateBundleReport(root)
			if !errors.Is(err, fileutil.ErrDirectory) || !strings.Contains(err.Error(), manifestPath) {
				t.Fatalf("report = %+v, error = %v; want nested manifest directory error", report, err)
			}
		})
	}

	t.Run("Should report discovered inputs and components for manifestless plugins", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "manifestless")
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, "mcp.json"), `{"mcpServers":{"remote":{"url":"https://${HOST}/mcp"}}}`)
		report, err := ValidateBundleReport(root)
		if err != nil || report.Format != string(FormatAgentPlugin) || len(report.Inputs) != 1 ||
			len(report.WouldIngest) != 1 {
			t.Fatalf("report=%+v %v", report, err)
		}
	})
	t.Run("Should resolve relative directories before deriving plugin identity", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "client")
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, "mcp.json"), `{"mcpServers":{"remote":{"url":"https://example.com/mcp"}}}`)
		writeFile(t, filepath.Join(root, "plugin.json"), `{"name":"Client Display Name"}`)
		t.Chdir(root)
		report, err := ValidateBundleReport(".")
		if err != nil || report.Status != "valid" || report.Name != "client" || len(report.WouldIngest) != 1 {
			t.Fatalf("relative report = %+v, %v", report, err)
		}
	})
}
