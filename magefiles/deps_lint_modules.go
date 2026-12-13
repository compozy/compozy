//go:build mage

package main

import (
	"context"
	"fmt"
	"go/version"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

var goLintModules = []string{
	"sdk/go",
	"sdk/examples/notes-commands",
	"sdk/examples/clarify-tool",
	"internal/extension/testdata/command-fixture-go",
	"internal/extension/testdata/palette-fixture-go",
}

type goLintTarget struct {
	dir    string
	scopes []string
	tags   string
}

// Repository-relative scopes select nested modules explicitly; ./... selects every target.
func goLintTargets(raw string) []goLintTarget {
	scopes := goLintScopes(raw)
	modules := append(slices.Clone(goLintModules), "magefiles")
	root := goLintTarget{dir: "."}
	var targets []goLintTarget
	for _, scope := range scopes {
		path := strings.TrimPrefix(scope, "./")
		nested := path == "sdk/..." || path == "sdk/examples/..." || path == "internal/extension/testdata/..."
		for _, module := range modules {
			if pathWithin(strings.TrimPrefix(scope, "./"), module) {
				nested = true
				break
			}
		}
		if !nested {
			root.scopes = append(root.scopes, scope)
		}
	}
	if len(root.scopes) > 0 {
		targets = append(targets, root, goLintTarget{dir: ".", scopes: slices.Clone(root.scopes), tags: "integration"})
	}
	for _, module := range modules {
		target := goLintTarget{dir: module}
		for _, scope := range scopes {
			path := strings.TrimPrefix(scope, "./")
			prefix := strings.TrimSuffix(path, "/...")
			switch {
			case path == "..." || (strings.HasSuffix(path, "/...") && pathWithin(module, prefix)):
				target.scopes = []string{"./..."}
			case path == module:
				target.scopes = append(target.scopes, ".")
			case strings.HasPrefix(path, module+"/"):
				target.scopes = append(target.scopes, "./"+strings.TrimPrefix(path, module+"/"))
			}
		}
		if slices.Contains(target.scopes, "./...") {
			target.scopes = []string{"./..."}
		}
		if len(target.scopes) == 0 {
			continue
		}
		if module == "magefiles" {
			target.tags = "mage"
		}
		targets = append(targets, target)
	}
	return targets
}

// goLintIntegrationRules and goLintIntegrationTyped narrow the `integration`
// build-tag pass to the policy linters (depguard, modernize, forbidigo,
// copyloopvar); the default pass already owns every other linter.
const (
	goLintIntegrationRules = "import-policy"
	goLintIntegrationTyped = "modernize,forbidigo,copyloopvar"
)

func runGoLintTarget(root string, cacheDir string, target goLintTarget) error {
	targetEnv, cleanup, err := goLintModuleEnv(root, target.dir, nil)
	if err != nil {
		return err
	}
	defer cleanup()
	fmt.Printf("go-lint module: %s (%s), build tags: %q\n", target.dir, strings.Join(target.scopes, " "), target.tags)
	// vxlint lints one directory tree per run.
	for _, scope := range target.scopes {
		args := vxlintArgs(root, cacheDir, goLintConcurrency(), target.tags, scope)
		if err := runVXC(filepath.Join(root, target.dir), targetEnv, vxlintTool, args...); err != nil {
			return fmt.Errorf("lint %s %s: %w", target.dir, scope, err)
		}
	}
	return nil
}

func vxlintArgs(root, cacheDir, workers, tags, scope string) []string {
	args := []string{
		"-c", filepath.Join(root, vxcConfigPath),
		"-delegate=false",
		"-timeout", goLintTimeout,
		"-workers", workers,
	}
	if cacheDir != "" {
		args = append(args, "-cache-dir", cacheDir)
	}
	if tags != "" {
		args = append(args, "-build-tags", tags)
	}
	if tags == "integration" {
		args = append(args, "-rules", goLintIntegrationRules, "-typed", goLintIntegrationTyped)
	}
	return append(args, vxlintScope(scope))
}

// goLintFmtRoots returns the formatter roots of every lint target. The
// integration pass reads the same files as the default pass, so it adds none.
func goLintFmtRoots(targets []goLintTarget) ([]string, error) {
	var roots []string
	for _, target := range targets {
		if target.tags == "integration" {
			continue
		}
		for _, scope := range target.scopes {
			dirRoots, err := goFmtRoots(filepath.Join(target.dir, vxfmtScope(scope)))
			if err != nil {
				return nil, err
			}
			roots = append(roots, dirRoots...)
		}
	}
	// One vxfmt run checks each file once: drop a root that another root walks.
	var unique []string
	for i, root := range roots {
		if !slices.Contains(roots[:i], root) && !goFmtRootCovered(roots, root) {
			unique = append(unique, root)
		}
	}
	return unique, nil
}

// goFmtRootCovered reports whether vxfmt reaches root from another root: root is
// below it and no directory on the way is one that vxfmt skips.
func goFmtRootCovered(roots []string, root string) bool {
	for _, other := range roots {
		rel, err := filepath.Rel(other, root)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if !slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), vxfmtSkipsDir) {
			return true
		}
	}
	return false
}

// vxfmtScope maps a Go package pattern to the directory tree vxfmt reads.
func vxfmtScope(scope string) string {
	if scope == "./..." || scope == "..." {
		return "."
	}
	return vxlintScope(scope)
}

// vxlintScope maps a Go package pattern to the directory tree vxlint reads:
// `./x/...` and `./x` both lint the tree rooted at ./x.
func vxlintScope(scope string) string {
	if scope == "./..." || scope == "..." {
		return "./..."
	}
	trimmed := strings.TrimSuffix(scope, "/...")
	if trimmed == "" {
		return "."
	}
	return trimmed
}

// A disposable workspace resolves fixtures against the same local SDK used by authoring tests.
func goLintModuleEnv(root, dir string, env map[string]string) (map[string]string, func(), error) {
	noop := func() {}
	if !strings.HasPrefix(dir, "internal/extension/testdata/") {
		return env, noop, nil
	}
	members := []string{filepath.Join(root, dir), filepath.Join(root, "sdk", "go")}
	goVersion, err := goWorkspaceVersion(members)
	if err != nil {
		return nil, noop, err
	}
	temp, err := os.MkdirTemp("", "compozy-lint-module-")
	if err != nil {
		return nil, noop, err
	}
	cleanup := func() {
		if err := os.RemoveAll(temp); err != nil {
			fmt.Fprintf(os.Stderr, "remove lint workspace: %v\n", err)
		}
	}
	workspace := filepath.Join(temp, "go.work")
	data := fmt.Sprintf("go %s\n\nuse (\n%q\n%q\n)\n", goVersion, members[0], members[1])
	if err := os.WriteFile(workspace, []byte(data), 0o600); err != nil {
		cleanup()
		return nil, noop, err
	}
	targetEnv := make(map[string]string, len(env)+1)
	maps.Copy(targetEnv, env)
	targetEnv["GOWORK"] = workspace
	return targetEnv, cleanup, nil
}

// A workspace must meet the highest Go requirement of all its members.
func goWorkspaceVersion(members []string) (string, error) {
	selected := "1.18"
	for _, member := range members {
		path := filepath.Join(member, "go.mod")
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		module, err := modfile.ParseLax(path, data, nil)
		if err != nil {
			return "", err
		}
		if module.Go != nil && version.Compare("go"+module.Go.Version, "go"+selected) > 0 {
			selected = module.Go.Version
		}
	}
	return selected, nil
}

// GoFixtureCheck builds and vets an extension fixture against the local SDK.
func GoFixtureCheck(module string) error {
	if !slices.Contains(goLintModules, module) || !strings.HasPrefix(module, "internal/extension/testdata/") {
		return fmt.Errorf("unsupported Go fixture module %q", module)
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	env, cleanup, err := goLintModuleEnv(root, module, nil)
	if err != nil {
		return err
	}
	defer cleanup()
	output := filepath.Join(filepath.Dir(env["GOWORK"]), "fixture")
	for _, args := range [][]string{
		{"build", "-p", "2", "-o", output, "./..."},
		{"vet", "-p", "2", "./..."},
	} {
		if err := runCommandInDirWithEnv(
			context.Background(), filepath.Join(root, module), env, "go", args...,
		); err != nil {
			return fmt.Errorf("%s fixture %s: %w", args[0], module, err)
		}
	}
	return nil
}
