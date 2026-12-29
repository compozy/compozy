package terminal

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/subprocess"
	"mvdan.cc/sh/v3/syntax"
)

// ClassifyInspection requires every stage to be a literal inspection command.
func ClassifyInspection(command, cwd string, roots []string, extra [][]string) (bool, string) {
	if strings.ContainsAny(command, "\x00\n\r") || len(command) > 64<<10 {
		return false, "inspection_syntax"
	}
	file, err := syntax.NewParser(syntax.KeepComments(true)).Parse(strings.NewReader(command), "")
	if err != nil || len(file.Stmts) != 1 || len(file.Last) > 0 {
		return false, "inspection_syntax"
	}
	pending := []*syntax.Stmt{file.Stmts[0]}
	stages := 0
	for len(pending) > 0 {
		stmt := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if stmt.Semicolon.IsValid() || stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown ||
			len(stmt.Comments) > 0 ||
			!inspectionRedirects(stmt.Redirs) {
			return false, "inspection_syntax"
		}
		switch expr := stmt.Cmd.(type) {
		case *syntax.BinaryCmd:
			if expr.Op != syntax.Pipe && expr.Op != syntax.AndStmt {
				return false, "inspection_syntax"
			}
			pending = append(pending, expr.Y, expr.X)
		case *syntax.CallExpr:
			stages++
			if stages > 32 || len(expr.Assigns) != 0 || len(expr.Args) == 0 {
				return false, "inspection_syntax"
			}
			argv := make([]string, len(expr.Args))
			for i, word := range expr.Args {
				literal, ok := inspectionLiteral(word)
				if !ok {
					return false, "inspection_syntax"
				}
				argv[i] = literal
			}
			if ok, reason := ClassifyInspectionArgv(argv, cwd, roots, extra); !ok {
				return false, reason
			}
		default:
			return false, "inspection_syntax"
		}
	}
	return true, "inspection"
}

func inspectionRedirects(redirs []*syntax.Redirect) bool {
	for _, r := range redirs {
		if r.N == nil || r.N.Value != "2" ||
			!(r.Op == syntax.DplOut && r.Word.Lit() == "1" || r.Op == syntax.RdrOut && r.Word.Lit() == "/dev/null") {
			return false
		}
	}
	return true
}

func inspectionLiteral(word *syntax.Word) (string, bool) {
	var out strings.Builder
	for _, part := range word.Parts {
		switch v := part.(type) {
		case *syntax.Lit:
			if strings.ContainsAny(v.Value, "\\*?[]{}~$") {
				return "", false
			}
			out.WriteString(v.Value)
		case *syntax.SglQuoted:
			if v.Dollar {
				return "", false
			}
			out.WriteString(v.Value)
		case *syntax.DblQuoted:
			if v.Dollar {
				return "", false
			}
			for _, p := range v.Parts {
				lit, ok := p.(*syntax.Lit)
				if !ok || strings.Contains(lit.Value, "\\") {
					return "", false
				}
				out.WriteString(lit.Value)
			}
		default:
			return "", false
		}
	}
	return out.String(), true
}

// ClassifyInspectionArgv keeps structured arguments separate from shell syntax.
func ClassifyInspectionArgv(argv []string, cwd string, roots []string, extra [][]string) (bool, string) {
	if c := ClassifyArgv(argv, nil); c.Reason != commandReasonApprovalRequired {
		return false, c.Reason
	}
	if !filepath.IsAbs(cwd) || len(roots) == 0 {
		return false, "inspection_cwd"
	}
	cwd, err := fileutil.CanonicalExistingDirectoryExact(cwd)
	if err != nil || !inspectionPath(cwd, cwd, roots) {
		return false, "inspection_cwd"
	}
	name := filepath.Base(argv[0])
	if runtime.GOOS == "windows" {
		name = strings.TrimSuffix(name, ".exe")
	}
	if !inspectionShape(name, argv, extra) {
		return false, "inspection_arguments"
	}
	for _, arg := range argv[1:] {
		if !inspectionPath(arg, cwd, roots) {
			return false, "inspection_path"
		}
	}
	path, ok := inspectionExecutable(argv[0], cwd, roots)
	if !ok {
		return false, "inspection_executable"
	}
	if name == "git" || name == "gh" {
		if name == "gh" {
			path, ok = inspectionExecutable("git", cwd, roots)
		}
		if !ok || !inspectionGitConfig(path, cwd) {
			return false, "inspection_git_config"
		}
	}
	return true, "inspection"
}

func inspectionPath(arg, cwd string, roots []string) bool {
	slash := filepath.ToSlash(arg)
	if arg == "" || strings.TrimSpace(arg) != arg || strings.HasPrefix(arg, "~") ||
		strings.ContainsAny(slash, "\x00\\") {
		return false
	}
	// Only leading parents start from the canonical cwd. A link before a parent can change its destination.
	parts := strings.Split(slash, "/")
	for len(parts) > 0 && (parts[0] == ".." || parts[0] == ".") {
		parts = parts[1:]
	}
	if slices.Contains(parts, "..") {
		return false
	}
	if _, suffix, found := strings.Cut(
		strings.TrimPrefix(arg, filepath.VolumeName(arg)),
		":",
	); found &&
		(fileutil.Sensitive(suffix) || strings.HasPrefix(suffix, "/")) {
		return false
	}
	if _, suffix, found := strings.Cut(
		arg,
		"=",
	); found &&
		(fileutil.Sensitive(suffix) || strings.HasPrefix(suffix, "/")) {
		return false
	}
	target := arg
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	if fileutil.Sensitive(target) {
		return false
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		if resolved, err := fileutil.ResolvePathWithinRoot(root, target); err == nil && !fileutil.Sensitive(resolved) {
			return true
		}
	}
	return false
}

func inspectionExecutable(command, cwd string, roots []string) (string, bool) {
	if filepath.Clean(command) != command || (filepath.Base(command) != command && !filepath.IsAbs(command)) {
		return "", false
	}
	path, err := subprocess.ResolveExecutable(command, nil, cwd)
	if err != nil {
		return "", false
	}
	if !inspectionInstallDir(path) {
		return "", false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.Base(real) != filepath.Base(path) || !inspectionInstallDir(real) {
		return "", false
	}
	for _, root := range roots {
		canonical, err := fileutil.CanonicalPathWithExistingPrefix(root)
		if err != nil {
			return "", false
		}
		for _, candidate := range []string{path, real} {
			inside, err := fileutil.PathWithinRoot(canonical, candidate)
			if err != nil || inside {
				return "", false
			}
		}
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	if runtime.GOOS == "windows" {
		return real, strings.EqualFold(filepath.Ext(real), ".exe")
	}
	for _, dir := range []string{filepath.Dir(path), filepath.Dir(real)} {
		parent, err := os.Stat(dir)
		if err != nil || parent.Mode().Perm()&0o002 != 0 {
			return "", false
		}
	}
	return real, info.Mode().Perm()&0o002 == 0
}

func inspectionInstallDir(path string) bool {
	// Ubuntu links system utilities to same-name rust-coreutils applets.
	// Trust only the inspection applets in that exact package directory.
	if runtime.GOOS == "linux" && filepath.Dir(path) == "/usr/lib/cargo/bin/coreutils" {
		switch filepath.Base(path) {
		case "ls", "pwd", "cat", "head", "tail", "wc", "stat", "sort", "uniq", "cut":
			return true
		default:
			return false
		}
	}
	dirs := []string{
		"/usr/bin",
		"/bin",
		"/usr/local/bin",
		"/usr/local/Cellar",
		"/opt/homebrew/bin",
		"/opt/homebrew/Cellar",
		"/opt/local/bin",
		"/usr/local/go/bin",
		"/usr/lib/git-core",
		"/usr/local/opt",
		"/opt/homebrew/opt",
		"/opt/hostedtoolcache/go",
		"/opt/hostedtoolcache/node",
	}
	if runtime.GOOS == "windows" {
		dirs = []string{os.Getenv("ProgramFiles"), filepath.Join(os.Getenv("SystemRoot"), "System32")}
	}
	for _, dir := range dirs {
		if inside, err := fileutil.PathWithinRoot(dir, path); filepath.IsAbs(dir) && err == nil && inside {
			return true
		}
	}
	return false
}
