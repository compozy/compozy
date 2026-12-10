//go:build mage

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestGoLintCacheDir(t *testing.T) {
	t.Parallel()

	t.Run("Should create and absolutize an explicit cache override", func(t *testing.T) {
		t.Parallel()

		want := filepath.Join(t.TempDir(), "isolated-lint-cache")
		got, err := goLintCacheDir("  " + want + "  ")
		if err != nil {
			t.Fatalf("goLintCacheDir() error = %v", err)
		}
		if got != want {
			t.Fatalf("goLintCacheDir() = %q, want %q", got, want)
		}
		if info, err := os.Stat(got); err != nil || !info.IsDir() {
			t.Fatalf("goLintCacheDir() did not create %q: %v", got, err)
		}
	})

	t.Run("Should leave the shared vxlint default cache when unset", func(t *testing.T) {
		t.Parallel()

		got, err := goLintCacheDir(" \t")
		if err != nil {
			t.Fatalf("goLintCacheDir() error = %v", err)
		}
		if got != "" {
			t.Fatalf("goLintCacheDir() = %q, want empty for the vxlint default", got)
		}
	})
}

func TestGoLintScopes(t *testing.T) {
	t.Parallel()

	t.Run("Should lint the whole module when no scopes are set", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			raw  string
		}{
			{name: "Should accept an empty value", raw: ""},
			{name: "Should accept mixed whitespace", raw: "\t\n"},
		}
		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				if got := goLintScopes(testCase.raw); !reflect.DeepEqual(got, []string{"./..."}) {
					t.Fatalf("goLintScopes(%q) = %v, want [./...]", testCase.raw, got)
				}
			})
		}
	})

	t.Run("Should narrow the lint run to the explicit scopes", func(t *testing.T) {
		t.Parallel()

		got := goLintScopes("  ./internal/api/...   ./cmd/... ")
		want := []string{"./internal/api/...", "./cmd/..."}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("goLintScopes() = %v, want %v", got, want)
		}
	})
}

func TestGoLintConcurrencyFor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		effectiveCPU int
		want         int
	}{
		{name: "Should floor at one worker", effectiveCPU: 0, want: 1},
		{name: "Should keep single-core machines at full width", effectiveCPU: 1, want: 1},
		{name: "Should keep small machines at full width", effectiveCPU: 4, want: 4},
		{name: "Should keep eight-core machines at full width", effectiveCPU: 8, want: 8},
		{name: "Should hold the cap just above the threshold", effectiveCPU: 10, want: 8},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			if got := goLintConcurrencyFor(testCase.effectiveCPU); got != testCase.want {
				t.Fatalf(
					"goLintConcurrencyFor(%d) = %d, want %d",
					testCase.effectiveCPU,
					got,
					testCase.want,
				)
			}
		})
	}
}

func TestGoLintTargets(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw string
		want      []goLintTarget
	}{
		{name: "Should cover all supported modules by default", want: []goLintTarget{
			{dir: ".", scopes: []string{"./..."}},
			{dir: ".", scopes: []string{"./..."}, tags: "integration"},
			{dir: "sdk/go", scopes: []string{"./..."}},
			{dir: "sdk/examples/notes-commands", scopes: []string{"./..."}},
			{dir: "sdk/examples/clarify-tool", scopes: []string{"./..."}},
			{dir: "internal/extension/testdata/command-fixture-go", scopes: []string{"./..."}},
			{dir: "internal/extension/testdata/palette-fixture-go", scopes: []string{"./..."}},
			{dir: "magefiles", scopes: []string{"./..."}, tags: "mage"},
		}},
		{name: "Should enter example modules without linting their empty parent", raw: "./sdk/examples/...", want: []goLintTarget{
			{dir: "sdk/examples/notes-commands", scopes: []string{"./..."}},
			{dir: "sdk/examples/clarify-tool", scopes: []string{"./..."}},
		}},
		{name: "Should keep a scoped root check narrow", raw: "./internal/config/...", want: []goLintTarget{
			{dir: ".", scopes: []string{"./internal/config/..."}},
			{dir: ".", scopes: []string{"./internal/config/..."}, tags: "integration"},
		}},
		{name: "Should resolve nested scopes relative to their module", raw: "./sdk/go/... ./magefiles/...", want: []goLintTarget{
			{dir: "sdk/go", scopes: []string{"./..."}}, {dir: "magefiles", scopes: []string{"./..."}, tags: "mage"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := goLintTargets(tc.raw); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("targets = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestGoLintFmtRoots(t *testing.T) {
	t.Parallel()

	t.Run("Should add every testdata tree that vxfmt skips under a root", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		for _, dir := range []string{
			"pkg/testdata/nested/testdata",
			"vendor/testdata",
			"web/node_modules/testdata",
			".hidden/testdata",
		} {
			if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
				t.Fatalf("create %s: %v", dir, err)
			}
		}
		got, err := goFmtRoots(root)
		if err != nil {
			t.Fatalf("goFmtRoots() error = %v", err)
		}
		want := []string{
			root,
			filepath.Join(root, "pkg", "testdata"),
			filepath.Join(root, "pkg", "testdata", "nested", "testdata"),
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("goFmtRoots() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should check extension fixtures once per root and skip the integration pass", func(t *testing.T) {
		t.Parallel()

		got, err := goLintFmtRoots(goLintTargets("./internal/extension/..."))
		if err != nil {
			t.Fatalf("goLintFmtRoots() error = %v", err)
		}
		for _, want := range []string{
			"internal/extension",
			"internal/extension/testdata",
			"internal/extension/testdata/command-fixture-go",
			"internal/extension/testdata/palette-fixture-go",
		} {
			if !slices.Contains(got, filepath.FromSlash(want)) {
				t.Fatalf("goLintFmtRoots() = %#v, missing %q", got, want)
			}
		}
		for i, root := range got {
			if slices.Contains(got[i+1:], root) {
				t.Fatalf("goLintFmtRoots() = %#v, duplicate %q", got, root)
			}
		}
	})
}

func TestVXLintArgs(t *testing.T) {
	t.Parallel()

	base := []string{
		"-c", filepath.FromSlash("/repo/vxc.yml"),
		"-delegate=false",
		"-timeout", goLintTimeout,
		"-workers", "8",
		"-cache-dir", "/cache",
	}
	for _, tc := range []struct {
		name, tags, scope string
		defaultCache      bool
		want              []string
	}{
		{name: "Should lint the default build with the root config and no delegation", scope: "./...", want: append(
			slices.Clone(base), "./...",
		)},
		{name: "Should map a recursive package pattern to its directory tree", scope: "./internal/config/...", want: append(
			slices.Clone(base), "./internal/config",
		)},
		{name: "Should keep a single directory scope", scope: ".", want: append(slices.Clone(base), ".")},
		{name: "Should use the vxlint default cache without an override", defaultCache: true, scope: "./...", want: append(
			slices.Clone(base[:len(base)-2]), "./...",
		)},
		{name: "Should pass the mage build tag through", tags: "mage", scope: "./...", want: append(
			slices.Clone(base), "-build-tags", "mage", "./...",
		)},
		{name: "Should narrow the integration pass to the policy linters", tags: "integration", scope: "./...", want: append(
			slices.Clone(base),
			"-build-tags", "integration",
			"-rules", "import-policy",
			"-typed", "modernize,forbidigo,copyloopvar",
			"./...",
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cacheDir := "/cache"
			if tc.defaultCache {
				cacheDir = ""
			}
			if got := vxlintArgs(
				filepath.FromSlash("/repo"),
				cacheDir,
				"8",
				tc.tags,
				tc.scope,
			); !reflect.DeepEqual(
				got,
				tc.want,
			) {
				t.Fatalf("vxlintArgs() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReportsVersion(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, output, tool, want string
		match                    bool
	}{
		{name: "Should accept a vxc tool banner", output: "vxlint v0.4.0\n", tool: "vxlint", want: "v0.4.0", match: true},
		{
			name: "Should accept a version-prefixed banner", output: "gotestsum version v1.13.0\n",
			tool: "gotestsum", want: "v1.13.0", match: true,
		},
		{name: "Should reject another release", output: "vxlint v0.4.1\n", tool: "vxlint", want: "v0.4.0"},
		{name: "Should reject a prerelease of the pin", output: "vxlint v0.4.0-rc1\n", tool: "vxlint", want: "v0.4.0"},
		{name: "Should reject a version named by another tool", output: "vxfmt v0.4.0\n", tool: "vxlint", want: "v0.4.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := reportsVersion([]byte(tc.output), tc.tool, tc.want); got != tc.match {
				t.Fatalf("reportsVersion(%q, %q, %q) = %v, want %v", tc.output, tc.tool, tc.want, got, tc.match)
			}
		})
	}
}

func TestGoLintFixtureWorkspace(t *testing.T) {
	t.Parallel()
	t.Run("Should resolve the local SDK without mutating fixture modules", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		module := "internal/extension/testdata/command-fixture-go"
		original := "module fixture\n\ngo 1.26.4\n\nrequire github.com/compozy/compozy/sdk/go v99.0.0+incompatible\n"
		writeTestFile(t, root, module+"/go.mod", original)
		writeTestFile(t, root, "sdk/go/go.mod", "module github.com/compozy/compozy/sdk/go\n\ngo 1.27.1\n")
		env, cleanup, err := goLintModuleEnv(root, module, map[string]string{goLintCacheEnvVar: "preserved"})
		if err != nil {
			t.Fatal(err)
		}
		defer cleanup()
		command := exec.CommandContext(
			t.Context(),
			"go",
			"list",
			"-m",
			"-f",
			"{{.Dir}}",
			"github.com/compozy/compozy/sdk/go",
		)
		command.Dir = filepath.Join(root, module)
		command.Env = mergeEnvOverrides(os.Environ(), env)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("resolve fixture SDK: %v\n%s", err, output)
		}
		if got, want := strings.TrimSpace(string(output)), filepath.Join(root, "sdk", "go"); got != want {
			t.Fatalf("SDK = %q, want %q", got, want)
		}
		if got := readTestFile(t, root, module+"/go.mod"); got != original {
			t.Fatalf("fixture module changed: %s", got)
		}
		if env[goLintCacheEnvVar] != "preserved" {
			t.Fatal("lint cache override was lost")
		}
		cleanup()
		if _, err := os.Stat(env["GOWORK"]); !os.IsNotExist(err) {
			t.Fatalf("workspace retained after cleanup: %v", err)
		}
	})
}

func TestGoWorkspaceVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, first, second, want string }{
		{"Should select the newer SDK requirement", "1.26.4", "1.27.1", "1.27.1"},
		{"Should select the newer fixture requirement", "1.27.1", "1.26.4", "1.27.1"},
		{"Should compare patch versions numerically", "1.26.9", "1.26.10", "1.26.10"},
		{"Should compare minor versions numerically", "1.9", "1.26.4", "1.26.4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTestFile(t, root, "fixture/go.mod", "module fixture\n\ngo "+tc.first+"\n")
			writeTestFile(t, root, "sdk/go.mod", "module sdk\n\ngo "+tc.second+"\n")
			got, err := goWorkspaceVersion([]string{filepath.Join(root, "fixture"), filepath.Join(root, "sdk")})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("workspace Go version = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGoLintModuleCoverage(t *testing.T) {
	t.Parallel()
	t.Run("Should cover every tracked nested Go module", func(t *testing.T) {
		t.Parallel()
		command := exec.CommandContext(t.Context(), "git", "ls-files", "*go.mod")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("list tracked modules: %v\n%s", err, output)
		}
		var tracked []string
		for path := range strings.FieldsSeq(string(output)) {
			if path != "go.mod" {
				tracked = append(tracked, filepath.ToSlash(filepath.Dir(path)))
			}
		}
		slices.Sort(tracked)
		configured := slices.Clone(goLintModules)
		slices.Sort(configured)
		if !slices.Equal(configured, tracked) {
			t.Fatalf("lint modules = %v, tracked modules = %v; update goLintModules", configured, tracked)
		}
	})
}
