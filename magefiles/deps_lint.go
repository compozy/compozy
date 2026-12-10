//go:build mage

package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/magefile/mage/sh"
)

const (
	goLintScopesEnvVar      = "COMPOZY_GO_LINT_SCOPES"
	goLintConcurrencyEnvVar = "COMPOZY_GO_LINT_CONCURRENCY"
	goLintCacheEnvVar       = "COMPOZY_GO_LINT_CACHE"
	goLintMaxConcurrency    = 8
	vxcConfigPath           = "vxc.yml"
)

// vxcTool is one binary of the pinned vxc release: the PATH binary when it
// reports vxcVersion, else `go run <pkg>@vxcVersion`.
type vxcTool struct {
	name string
	pkg  string
}

var (
	vxlintTool = vxcTool{name: "vxlint", pkg: "github.com/versatile-sh/vxc/lint/cmd/vxlint"}
	vxfmtTool  = vxcTool{name: "vxfmt", pkg: "github.com/versatile-sh/vxc/fmt/cmd/vxfmt"}
)

func Deps() error {
	return sh.RunV("go", "mod", "tidy")
}

// DepsCheck verifies that the module graph is tidy and its downloaded content is intact.
func DepsCheck() error {
	if err := sh.RunV("go", "mod", "tidy", "-diff"); err != nil {
		return fmt.Errorf("check tidy module graph: %w", err)
	}
	if err := sh.RunV("go", "mod", "verify"); err != nil {
		return fmt.Errorf("verify module graph: %w", err)
	}
	return nil
}

// Fmt applies the vxc.yml formatters (gofmt, goimports, golines) to every Go file.
func Fmt() error {
	roots, err := goFmtRoots(".")
	if err != nil {
		return err
	}
	return runVXC(".", nil, vxfmtTool, vxfmtArgs("-w", roots)...)
}

// FmtCheck verifies that every Go source file is formatted without mutating the worktree.
func FmtCheck() error {
	roots, err := goFmtRoots(".")
	if err != nil {
		return err
	}
	return goFmtCheck(".", roots)
}

func goFmtCheck(dir string, roots []string) error {
	if err := runVXC(dir, nil, vxfmtTool, vxfmtArgs("-check", roots)...); err != nil {
		return fmt.Errorf("vxfmt check failed; if it listed files, apply with `make fmt`: %w", err)
	}
	return nil
}

func vxfmtArgs(mode string, roots []string) []string {
	return append([]string{"-config", vxcConfigPath, mode}, roots...)
}

// vxfmtSkipsDir reports whether the vxfmt walker skips a directory below a root.
func vxfmtSkipsDir(name string) bool {
	return strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "testdata"
}

// goFmtRoots returns dir and every testdata directory below it. vxfmt skips
// testdata, vendor, node_modules and dot directories under a root, so each
// testdata tree must be a root of its own to keep its fixtures formatted.
func goFmtRoots(dir string) ([]string, error) {
	roots := []string{dir}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() || path == dir {
			return nil
		}
		if d.Name() == "testdata" {
			roots = append(roots, path)
			return nil
		}
		if vxfmtSkipsDir(d.Name()) {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list go formatter roots under %s: %w", dir, err)
	}
	return roots, nil
}

func Lint() error {
	if err := SourceSize(); err != nil {
		return err
	}
	if err := GoLint(); err != nil {
		return err
	}
	return BunLint()
}

// GoLint runs the complete Go-only static analysis gate.
func GoLint() error {
	if err := SourcePolicy(); err != nil {
		return err
	}
	return runGoLint()
}

func runGoLint() error {
	projectRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve go-lint project root: %w", err)
	}
	cacheDir, err := goLintCacheDir(os.Getenv(goLintCacheEnvVar))
	if err != nil {
		return err
	}
	targets := goLintTargets(os.Getenv(goLintScopesEnvVar))
	roots, err := goLintFmtRoots(targets)
	if err != nil {
		return err
	}
	if err := goFmtCheck(projectRoot, roots); err != nil {
		return err
	}
	for _, target := range targets {
		if err := runGoLintTarget(projectRoot, cacheDir, target); err != nil {
			return err
		}
	}
	return nil
}

func runVXC(dir string, env map[string]string, tool vxcTool, args ...string) error {
	if hasPinnedTool(tool.name, vxcVersion, "-version") {
		return runCommandInDirWithEnv(context.Background(), dir, env, tool.name, args...)
	}
	goArgs := append([]string{"run", tool.pkg + "@" + vxcVersion}, args...)
	return runCommandInDirWithEnv(context.Background(), dir, env, "go", goArgs...)
}

// goLintScopes returns the package patterns to lint: explicit
// space-separated scopes, or the whole module when unset.
func goLintScopes(raw string) []string {
	scopes := strings.Fields(raw)
	if len(scopes) == 0 {
		return []string{"./..."}
	}
	return scopes
}

func goLintConcurrency() string {
	if raw := strings.TrimSpace(os.Getenv(goLintConcurrencyEnvVar)); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			return strconv.Itoa(value)
		}
		fmt.Printf("Warning: ignoring invalid %s=%q; using derived cap\n", goLintConcurrencyEnvVar, raw)
	}
	return strconv.Itoa(goLintConcurrencyFor(runtime.GOMAXPROCS(0)))
}

// goLintConcurrencyFor keeps small machines at full width and caps larger
// hosts: a full-width run pins every core, and past the performance cores Apple
// Silicon runs slower, not faster.
func goLintConcurrencyFor(effectiveCPU int) int {
	if effectiveCPU < 1 {
		return 1
	}
	if effectiveCPU <= goLintMaxConcurrency {
		return effectiveCPU
	}
	return goLintMaxConcurrency
}

// goLintCacheDir returns the explicit cache override as an absolute path, or
// "" for vxlint's default user cache directory. Every checkout shares that
// default: typed entries are keyed by file content and build context, and
// writes are atomic renames, so concurrent runs and worktrees cannot collide.
func goLintCacheDir(explicit string) (string, error) {
	cacheDir := strings.TrimSpace(explicit)
	if cacheDir == "" {
		return "", nil
	}
	cacheDir, err := filepath.Abs(cacheDir)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", goLintCacheEnvVar, err)
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", fmt.Errorf("create vxlint cache directory: %w", err)
	}
	return cacheDir, nil
}

func hasPinnedTool(name string, wantVersion string, versionArgs ...string) bool {
	path, err := exec.LookPath(name)
	if err != nil {
		return false
	}
	output, err := exec.CommandContext(context.Background(), path, versionArgs...).CombinedOutput()
	if err != nil {
		return false
	}
	return reportsVersion(output, name, wantVersion)
}

// reportsVersion accepts `<name> vX`, `version X` and `version vX`, the
// forms the vxc tools and gotestsum print.
func reportsVersion(output []byte, name string, wantVersion string) bool {
	version := strings.TrimPrefix(wantVersion, "v")
	fields := bytes.Fields(output)
	for i := 1; i < len(fields); i++ {
		// Build metadata (`+dirty` on a goreleaser build) does not change the release.
		token, _, _ := strings.Cut(strings.TrimPrefix(string(fields[i]), "v"), "+")
		if token != version {
			continue
		}
		if previous := string(fields[i-1]); previous == "version" || previous == name {
			return true
		}
	}
	return false
}
