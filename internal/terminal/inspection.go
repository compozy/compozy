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

const inspectionSyntax = "inspection_syntax"

// ClassifyInspection requires every stage to be a literal inspection command.
func ClassifyInspection(command, cwd string, roots []string, extra [][]string) (bool, string) {
	return inspectStages(
		command,
		func(argv []string) (bool, string) { return ClassifyInspectionArgv(argv, cwd, roots, extra) },
	)
}

// MatchesInspectionSyntax recognizes read commands in transcripts. It cannot authorize execution.
func MatchesInspectionSyntax(command string, argv []string) bool {
	matches := func(args []string) (bool, string) {
		return len(args) > 0 && inspectionShape(args[0], args, nil), inspectionSyntax
	}
	if len(argv) > 0 {
		ok, _ := matches(argv)
		return ok
	}
	ok, _ := inspectStages(command, matches)
	return ok
}

func inspectStages(command string, classify func([]string) (bool, string)) (bool, string) {
	if strings.ContainsAny(command, "\x00\n\r") || len(command) > 64<<10 {
		return false, inspectionSyntax
	}
	file, err := syntax.NewParser(syntax.KeepComments(true)).Parse(strings.NewReader(command), "")
	if err != nil || len(file.Stmts) != 1 || len(file.Last) > 0 {
		return false, inspectionSyntax
	}
	pending := []*syntax.Stmt{file.Stmts[0]}
	stages := 0
	for len(pending) > 0 {
		stmt := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if !inspectionStatement(stmt) {
			return false, inspectionSyntax
		}
		switch expr := stmt.Cmd.(type) {
		case *syntax.BinaryCmd:
			if expr.Op != syntax.Pipe && expr.Op != syntax.AndStmt {
				return false, inspectionSyntax
			}
			pending = append(pending, expr.Y, expr.X)
		case *syntax.CallExpr:
			stages++
			if stages > 32 || len(expr.Assigns) != 0 || len(expr.Args) == 0 {
				return false, inspectionSyntax
			}
			argv := make([]string, len(expr.Args))
			for i, word := range expr.Args {
				literal, ok := inspectionLiteral(word)
				if !ok {
					return false, inspectionSyntax
				}
				argv[i] = literal
			}
			if ok, reason := classify(argv); !ok {
				return false, reason
			}
		default:
			return false, inspectionSyntax
		}
	}
	return true, "inspection"
}

func inspectionStatement(stmt *syntax.Stmt) bool {
	return !stmt.Semicolon.IsValid() && !stmt.Negated && !stmt.Background && !stmt.Coprocess &&
		!stmt.Disown && len(stmt.Comments) == 0 && inspectionRedirects(stmt.Redirs)
}

func inspectionRedirects(redirs []*syntax.Redirect) bool {
	for _, r := range redirs {
		if r.N == nil || r.N.Value != "2" {
			return false
		}
		allowed := r.Op == syntax.DplOut && r.Word.Lit() == "1" ||
			r.Op == syntax.RdrOut && r.Word.Lit() == "/dev/null"
		if !allowed {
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
			if strings.ContainsAny(v.Value, "\\*?[]{}$") || strings.HasPrefix(v.Value, "~") {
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
	// Providers can wrap a literal command in a shell. Inspect the inner stages once.
	if len(argv) == 3 && (argv[1] == "-c" || argv[1] == "-lc") && slices.Contains(
		[]string{bashExecutable, "sh", zshExecutable, "dash"}, filepath.Base(argv[0])) {
		if _, ok := inspectionExecutable(argv[0], cwd, roots); !ok {
			return false, "inspection_executable"
		}
		return inspectStages(argv[2], func(inner []string) (bool, string) {
			return classifyInspectionStage(inner, cwd, roots, extra)
		})
	}
	return classifyInspectionStage(argv, cwd, roots, extra)
}

func classifyInspectionStage(argv []string, cwd string, roots []string, extra [][]string) (bool, string) {
	if len(argv) == 0 || isBlockedIrreversibleArgv(argv) {
		return false, ClassifyArgv(argv, nil).Reason
	}
	name := filepath.Base(argv[0])
	if runtime.GOOS == terminalWindowsOS {
		name = strings.TrimSuffix(name, ".exe")
	}
	checked := inspectionOperands(name, argv)
	if c := ClassifyArgv(checked, nil); c.Reason != commandReasonApprovalRequired {
		return false, c.Reason
	}
	if !filepath.IsAbs(cwd) || len(roots) == 0 {
		return false, "inspection_cwd"
	}
	cwd, err := fileutil.CanonicalExistingDirectoryExact(cwd)
	if err != nil || !inspectionPath(cwd, cwd, roots) {
		return false, "inspection_cwd"
	}
	if !inspectionShape(name, argv, extra) {
		return false, "inspection_arguments"
	}
	for _, arg := range checked[1:] {
		if !inspectionPath(arg, cwd, roots) {
			return false, "inspection_path"
		}
	}
	path, ok := inspectionExecutable(argv[0], cwd, roots)
	if !ok {
		return false, "inspection_executable"
	}
	if name == gitExecutable || name == "gh" {
		if name == "gh" {
			path, ok = inspectionExecutable(gitExecutable, cwd, roots)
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
	if unsafeInspectionSuffix(strings.TrimPrefix(arg, filepath.VolumeName(arg)), ":") ||
		unsafeInspectionSuffix(arg, "=") {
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

func unsafeInspectionSuffix(value, separator string) bool {
	_, suffix, found := strings.Cut(value, separator)
	return found && (fileutil.Sensitive(suffix) || strings.HasPrefix(suffix, "/"))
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
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !inspectionBinaryName(filepath.Base(path), filepath.Base(resolved)) ||
		!inspectionInstallDir(resolved) {
		return "", false
	}
	for _, root := range roots {
		canonical, err := fileutil.CanonicalPathWithExistingPrefix(root)
		if err != nil {
			return "", false
		}
		for _, candidate := range []string{path, resolved} {
			inside, err := fileutil.PathWithinRoot(canonical, candidate)
			if err != nil || inside {
				return "", false
			}
		}
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	if runtime.GOOS == terminalWindowsOS {
		return resolved, strings.EqualFold(filepath.Ext(resolved), ".exe")
	}
	for _, dir := range []string{filepath.Dir(path), filepath.Dir(resolved)} {
		parent, err := os.Stat(dir)
		if err != nil || parent.Mode().Perm()&0o002 != 0 {
			return "", false
		}
	}
	return resolved, info.Mode().Perm()&0o002 == 0
}

func inspectionBinaryName(command, resolved string) bool {
	if command == resolved || command == whichExecutable && resolved == "which.debianutils" {
		return true
	}
	minor, ok := strings.CutPrefix(resolved, python3Executable+".")
	return command == python3Executable && ok && inspectionNumber(minor)
}

func inspectionInstallDir(path string) bool {
	// Ubuntu links system utilities to same-name rust-coreutils applets.
	// Trust only the inspection applets in that exact package directory.
	if runtime.GOOS == "linux" && filepath.Dir(path) == "/usr/lib/cargo/bin/coreutils" {
		switch filepath.Base(path) {
		case "ls",
			"pwd",
			catExecutable,
			headExecutable,
			tailExecutable,
			"wc",
			"stat",
			sortExecutable,
			uniqExecutable,
			cutExecutable:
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
	if runtime.GOOS == terminalWindowsOS {
		dirs = []string{os.Getenv("ProgramFiles"), filepath.Join(os.Getenv("SystemRoot"), "System32")}
	}
	for _, dir := range dirs {
		if inside, err := fileutil.PathWithinRoot(dir, path); filepath.IsAbs(dir) && err == nil && inside {
			return true
		}
	}
	return false
}
