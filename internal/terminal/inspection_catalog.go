package terminal

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	grepExecutable       = "grep"
	gitExecutable        = "git"
	headExecutable       = "head"
	tailExecutable       = "tail"
	catExecutable        = "cat"
	uniqExecutable       = "uniq"
	gitBranchCommand     = "git branch"
	versionFlag          = "--version"
	inspectionRegexpFlag = "--regexp"
	python3Executable    = "python3"
	githubExecutable     = "gh"
	findExecutable       = "find"
	jqExecutable         = "jq"
	gitBlameCommand      = "git blame"
	sortExecutable       = "sort"
	cutExecutable        = "cut"
	whichExecutable      = "which"
	bashExecutable       = "bash"
	zshExecutable        = "zsh"
)

// Only switches with no operand can form a short option group.
type inspectionFlags struct {
	short   string
	exact   string
	numbers string
}

var inspectionCatalog = map[string]inspectionFlags{
	"ls": {
		"aAbBcCdDFghHilLmnpqQrRstTuUX1",
		"--all --almost-all --classify --directory --human-readable --recursive --reverse --color=never --color=auto",
		"",
	},
	"pwd":           {"LP", "", ""},
	catExecutable:   {"AbEnstTuv", "--number --show-all --squeeze-blank", ""},
	headExecutable:  {"qv", "--quiet --verbose", "-n -c --lines --bytes"},
	tailExecutable:  {"qv", "--quiet --verbose", "-n -c --lines --bytes"},
	"wc":            {"clLmw", "--lines --words --bytes --chars --max-line-length", ""},
	"stat":          {"Ltx", "--dereference --terse", ""},
	"file":          {"biIhLN", "--brief --mime --mime-type --mime-encoding", ""},
	whichExecutable: {"as", "--all", ""},
	"tree":          {"adfFhilnpqrsu", "--dirsfirst --noreport", "-L"},
	"rg": {
		"aibcFHhIlnNoqSsuvwWx",
		"--files --hidden --no-ignore --line-number --files-with-matches --files-without-match " +
			"--count --fixed-strings --ignore-case --smart-case --no-heading --heading --no-filename " +
			"--with-filename --word-regexp --stats --json --no-config --color=never --sort=path",
		"-A -B -C -m --max-count --max-depth --context --before-context --after-context",
	},
	grepExecutable: {
		"abcilnoshvwxEFHIqrz",
		"--recursive --line-number --ignore-case --fixed-strings --extended-regexp --invert-match " +
			"--count --files-with-matches --word-regexp --no-filename --with-filename --color=never",
		"-A -B -C -m --max-count --context",
	},
	findExecutable: {
		"",
		"-empty -not -and -or -a -o -print -print0",
		"-maxdepth -mindepth",
	},
	jqExecutable: {
		"cerRsSMaj",
		"--compact-output --exit-status --raw-output --raw-input --slurp --sort-keys --monochrome-output",
		"",
	},
	sortExecutable: {
		"bcdfghinrsuV",
		"--reverse --numeric-sort --unique --ignore-case --human-numeric-sort",
		"",
	},
	uniqExecutable: {"cdiuz", "--count --repeated --unique --ignore-case", ""},
	cutExecutable:  {"ns", "--complement --only-delimited", ""},
	"git status": {
		"sbu",
		"--short --branch --porcelain --porcelain=v1 --porcelain=v2 --ignored --show-stash " +
			"--untracked-files=no --untracked-files=all --untracked-files=normal -uno -uall",
		"",
	},
	"git diff": {
		"bpRw",
		"--stat --shortstat --numstat --name-only --name-status --summary --check --cached --staged " +
			"--patch --no-color --no-ext-diff --no-textconv --color=never --ignore-space-change " +
			"--ignore-all-space --exit-code --quiet",
		"-U --unified",
	},
	"git log": {
		"p",
		"--oneline --graph --all --decorate --no-decorate --stat --shortstat --name-only " +
			"--name-status --no-merges --merges --first-parent --reverse --no-color --patch " +
			"--pretty=oneline --pretty=short --pretty=full --pretty=fuller",
		"-n --max-count --skip",
	},
	"git show": {
		"ps",
		"--stat --shortstat --name-only --name-status --summary --oneline --no-patch --no-color " +
			"--patch --no-ext-diff --no-textconv",
		"",
	},
	gitBranchCommand: {"arv", "--list --all --remotes --verbose --no-color --merged --no-merged --contains", ""},
	"git rev-parse": {
		"q",
		"--short --verify --quiet --show-toplevel --show-prefix --git-dir --abbrev-ref " +
			"--is-inside-work-tree --is-bare-repository --symbolic-full-name",
		"",
	},
	gitBlameCommand: {"belnsw", "--line-porcelain --porcelain --show-email", ""},
	"git ls-files": {
		"cdimostuvz",
		"--cached --deleted --modified --others --ignored --stage --unmerged --exclude-standard --full-name",
		"",
	},
}

var versionExecutables = map[string][]string{
	"version": {"go"},
	"-V":      {gitExecutable, "rg", grepExecutable, jqExecutable, "python", python3Executable, "rustc", "cargo"},
	"-v":      {"node", "npm", "bun", "ruby"},
	versionFlag: {
		gitExecutable,
		githubExecutable,
		"go",
		"node",
		"bun",
		"python",
		python3Executable,
		"ruby",
		"rustc",
		"cargo",
		"make",
		"npm",
		"deno",
		"java",
		bashExecutable,
	},
}

var ghSubjects = []string{"pr", "issue", "run"}
var ghActions = []string{"view", "list", "status"}

// InspectionBuiltins lists the command shapes. The classifier still checks options and paths.
func InspectionBuiltins() []string {
	result := slices.Sorted(maps.Keys(inspectionCatalog))
	for i, key := range result {
		if key == gitBranchCommand {
			result[i] = "git branch --list"
		}
		if !strings.Contains(key, " ") {
			result = append(result, key+" --version")
		}
	}
	for flag, names := range versionExecutables {
		for _, name := range names {
			result = append(result, name+" "+flag)
		}
	}
	for _, subject := range ghSubjects {
		for _, action := range ghActions {
			result = append(result, "gh "+subject+" "+action)
		}
	}
	slices.Sort(result)
	return result
}

func inspectionShape(name string, argv []string, extra [][]string) bool {
	args := argv[1:]
	if len(args) == 1 {
		if _, ok := inspectionCatalog[name]; ok && args[0] == versionFlag {
			return true
		}
		if slices.Contains(versionExecutables[args[0]], name) {
			return true
		}
	}
	key := name
	switch name {
	case gitExecutable:
		if len(args) == 0 {
			return false
		}
		key += " " + args[0]
		args = args[1:]
		if key == gitBranchCommand && (len(args) == 0 || args[0] != "--list") {
			return false
		}
	case githubExecutable:
		return inspectionGH(argv, extra)
	case jqExecutable:
		for _, arg := range args {
			if strings.Contains(arg, "import") || strings.Contains(arg, "include") {
				return false
			}
		}
	}
	if flags, ok := inspectionCatalog[key]; ok {
		return inspectionOptions(key, args, flags)
	}
	return matchesExtraInspection(argv, extra)
}

func inspectionGH(argv []string, extra [][]string) bool {
	args := argv[1:]
	if len(args) < 2 || !slices.Contains(ghSubjects, args[0]) ||
		!slices.Contains(ghActions, args[1]) {
		return matchesExtraInspection(argv, extra)
	}
	return inspectionOptions(
		githubExecutable,
		args[2:],
		inspectionFlags{
			"",
			"--comments --log --log-failed",
			"-L --limit",
		},
	)
}

func matchesExtraInspection(argv []string, extra [][]string) bool {
	for _, pattern := range extra {
		if len(pattern) == 0 || pattern[0] != argv[0] || !matchArgvPattern(argv, pattern) {
			continue
		}
		// A wildcard operand must not select a Git or GitHub command.
		if (argv[0] == gitExecutable || argv[0] == githubExecutable) &&
			(len(pattern) < 2 || strings.HasPrefix(pattern[1], "-") || pattern[1] == "*" ||
				len(pattern) > 2 && pattern[2] == "*") {
			continue
		}
		match := true
		for i, arg := range argv {
			if pattern[i] == "*" && (strings.HasPrefix(arg, "-") || strings.ContainsAny(arg, "=$")) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func inspectionOptions(key string, args []string, flags inspectionFlags) bool {
	positional := 0
	operandsOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if operandsOnly && strings.HasPrefix(arg, "-") {
			return false
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional++
			continue
		}
		if arg == "--" {
			if key == findExecutable {
				return false
			}
			operandsOnly = true
			continue
		}
		size := inspectionOptionSize(key, args[i:], flags)
		if size == 0 {
			return false
		}
		i += size - 1
	}
	return key != uniqExecutable || positional <= 1
}

func inspectionOptionSize(key string, args []string, flags inspectionFlags) int {
	arg := args[0]
	if _, separate, ok := inspectionValue(key, arg); ok {
		if !separate {
			return 1
		}
		if len(args) < 2 || args[1] == "--" {
			return 0
		}
		return 2
	}
	if option, value, ok := strings.Cut(arg, "="); ok && strings.HasPrefix(option, "--") &&
		slices.Contains(strings.Fields(flags.numbers), option) && inspectionNumber(value) {
		return 1
	}
	if slices.Contains(strings.Fields(flags.numbers), arg) {
		if len(args) < 2 || !inspectionNumber(args[1]) {
			return 0
		}
		return 2
	}
	if slices.Contains(strings.Fields(flags.exact), arg) || inspectionShortOption(key, arg, flags) {
		return 1
	}
	return 0
}

func inspectionShortOption(key, arg string, flags inspectionFlags) bool {
	if (key == headExecutable || key == tailExecutable || key == "git log") && inspectionNumber(arg[1:]) {
		return true
	}
	if len(arg) > 2 && slices.Contains(strings.Fields(flags.numbers), arg[:2]) && inspectionNumber(arg[2:]) {
		return true
	}
	return !strings.HasPrefix(arg, "--") && strings.Trim(arg[1:], flags.short) == ""
}

func inspectionNumber(value string) bool {
	_, err := strconv.ParseUint(value, 10, 32)
	return err == nil
}

// These flags take literal data. A file option must never enter this table.
var inspectionValueFlags = map[string][]string{
	"rg":            {"-g", "--glob", "-t", "--type", "-e", inspectionRegexpFlag},
	grepExecutable:  {"-e", inspectionRegexpFlag},
	findExecutable:  {"-name", "-iname", "-path", "-ipath", "-type", "-size", "-mtime", "-mmin", "-regex", "-iregex"},
	sortExecutable:  {"-k", "-t"},
	cutExecutable:   {"-b", "-c", "-d", "-f", "--bytes", "--characters", "--delimiter", "--fields"},
	gitBlameCommand: {"-L"},
	githubExecutable: {
		"--json", "--jq", "--state", "--author", "--assignee", "--label", "--search", "--repo",
		"--status", "--branch", "--workflow", "-R", "-s", "-a", "-l", "-S",
	},
}

func inspectionValue(key, arg string) (flag string, separate, found bool) {
	for _, option := range inspectionValueFlags[key] {
		if arg == option {
			return option, true, true
		}
		if len(option) == 2 && strings.HasPrefix(arg, option) ||
			strings.HasPrefix(option, "--") && strings.HasPrefix(arg, option+"=") {
			return option, false, true
		}
	}
	return "", false, false
}

// Keep paths intact. Shell parsing, blocked commands and option validation still use the original input.
func inspectionOperands(name string, argv []string) []string {
	start := 1
	switch name {
	case gitExecutable:
		if len(argv) < 2 || argv[1] != "blame" {
			return argv
		}
		name, start = gitBlameCommand, 2
	case githubExecutable:
		if len(argv) < 3 || !slices.Contains(ghSubjects, argv[1]) || !slices.Contains(ghActions, argv[2]) {
			return argv
		}
		start = 3
	}
	if inspectionValueFlags[name] == nil && name != jqExecutable {
		return argv
	}
	return literalInspectionOperands(name, argv, start)
}

func skipInspectionLiteral(argv []string, i int, separate bool) (int, bool) {
	if separate {
		i++
	}
	return i, i < len(argv) && !strings.ContainsAny(argv[i], "\x00\r\n")
}

func literalInspectionOperands(name string, argv []string, start int) []string {
	checked := slices.Clone(argv)
	first := 0
	explicit := false
	options := true
	for i := start; i < len(argv); i++ {
		arg := argv[i]
		if strings.ContainsAny(arg, "\x00\r\n") {
			return argv
		}
		if options && len(arg) > 1 && arg[0] == '-' {
			flag, separate, value := inspectionValue(name, arg)
			switch {
			case arg == "--":
				options = false
			case arg == "--files":
				explicit = true
			case value:
				explicit = explicit || flag == "-e" || flag == inspectionRegexpFlag
				var ok bool
				i, ok = skipInspectionLiteral(argv, i, separate)
				if !ok {
					return argv
				}
				checked[i] = "."
			case slices.Contains(strings.Fields(inspectionCatalog[name].numbers), arg):
				i++
			}
			continue
		}
		if first == 0 {
			first = i
		}
		if name == githubExecutable && strings.HasPrefix(arg, "https://github.com/") {
			checked[i] = "."
		}
	}
	if isLiteralPattern(name, first, explicit) {
		checked[first] = "."
	}
	return checked
}

func isLiteralPattern(name string, first int, explicit bool) bool {
	return !explicit && first > 0 && slices.Contains([]string{"rg", grepExecutable, jqExecutable}, name)
}
