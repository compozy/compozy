package terminal

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	grepExecutable   = "grep"
	gitExecutable    = "git"
	headExecutable   = "head"
	tailExecutable   = "tail"
	catExecutable    = "cat"
	uniqExecutable   = "uniq"
	gitBranchCommand = "git branch"
	versionFlag      = "--version"
	bashExecutable   = "bash"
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
	"pwd":          {"LP", "", ""},
	catExecutable:  {"AbEnstTuv", "--number --show-all --squeeze-blank", ""},
	headExecutable: {"qv", "--quiet --verbose", "-n -c --lines --bytes"},
	tailExecutable: {"qv", "--quiet --verbose", "-n -c --lines --bytes"},
	"wc":           {"clLmw", "--lines --words --bytes --chars --max-line-length", ""},
	"stat":         {"Ltx", "--dereference --terse", ""},
	"file":         {"biIhLN", "--brief --mime --mime-type --mime-encoding", ""},
	"which":        {"as", "--all", ""},
	"tree":         {"adfFhilnpqrsu", "--dirsfirst --noreport", "-L"},
	"rg": {
		"aibcFHhIlnNoqSsuvwWx",
		"--files --hidden --no-ignore --line-number --files-with-matches --files-without-match " +
			"--count --fixed-strings --ignore-case --smart-case --no-heading --heading --no-filename " +
			"--with-filename --word-regexp --stats --json --no-config --color=never --sort=path -g " +
			"--glob -t --type -e --regexp",
		"-A -B -C -m --max-count --max-depth --context --before-context --after-context",
	},
	grepExecutable: {
		"abcilnoshvwxEFHIqrz",
		"--recursive --line-number --ignore-case --fixed-strings --extended-regexp --invert-match " +
			"--count --files-with-matches --word-regexp --no-filename --with-filename --color=never -e " +
			"--regexp",
		"-A -B -C -m --max-count --context",
	},
	"find": {
		"",
		"-name -iname -path -ipath -type -size -mtime -mmin -empty -regex -iregex -not -and -or -a -o -print -print0",
		"-maxdepth -mindepth",
	},
	"jq": {
		"cerRsSMaj",
		"--compact-output --exit-status --raw-output --raw-input --slurp --sort-keys --monochrome-output",
		"",
	},
	"sort": {
		"bcdfghinrstuV",
		"--reverse --numeric-sort --unique --ignore-case --human-numeric-sort -k -t",
		"",
	},
	uniqExecutable: {"cdiuz", "--count --repeated --unique --ignore-case", ""},
	"cut":          {"ns", "-b -c -d -f --bytes --characters --delimiter --fields --complement --only-delimited", ""},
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
	"git blame": {"belnsw", "--line-porcelain --porcelain --show-email -L", ""},
	"git ls-files": {
		"cdimostuvz",
		"--cached --deleted --modified --others --ignored --stage --unmerged --exclude-standard --full-name",
		"",
	},
}

var versionExecutables = map[string][]string{
	"-V": {gitExecutable, "rg", grepExecutable, "jq", "python", "python3", "rustc", "cargo"},
	"-v": {"node", "npm", "bun", "ruby"},
	versionFlag: {
		gitExecutable,
		"gh",
		"go",
		"node",
		"bun",
		"python",
		"python3",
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
	case "gh":
		return inspectionGH(argv, extra)
	case "jq":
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
		"gh",
		args[2:],
		inspectionFlags{
			"",
			"--json --state --author --assignee --label --search --repo --comments --log --log-failed " +
				"--status --branch --workflow -R -s -a -l -S",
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
		if (argv[0] == gitExecutable || argv[0] == "gh") &&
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
			if key == "find" {
				return false
			}
			operandsOnly = true
			continue
		}
		if slices.Contains(strings.Fields(flags.exact), arg) {
			continue
		}
		if slices.Contains(strings.Fields(flags.numbers), arg) {
			remaining := args[i+1:]
			i++
			if len(remaining) == 0 || !inspectionNumber(remaining[0]) {
				return false
			}
			continue
		}
		if !inspectionShortOption(key, arg, flags) {
			return false
		}
	}
	return key != uniqExecutable || positional <= 1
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

// Search patterns are literal data, not filenames or shell programs. Keep every
// option and path intact for the normal classification and containment checks.
func inspectionOperands(name string, argv []string) []string {
	if name != "rg" && name != grepExecutable {
		return argv
	}
	flags := inspectionCatalog[name]
	checked := slices.Clone(argv)
	first := 0
	explicit := false
	for i := 1; i < len(argv); i++ {
		arg := argv[i]
		switch {
		case arg == "--files":
			return argv
		case arg == "--":
			if first == 0 && i+1 < len(argv) {
				first = i + 1
			}
			i = len(argv)
		case slices.Contains(strings.Fields(flags.numbers), arg):
			i++
		case slices.Contains([]string{"-g", "--glob", "-t", "--type", "-e", "--regexp"}, arg):
			i++
			if i >= len(argv) || !literalSearchPattern(argv[i]) {
				return argv
			}
			if arg == "-e" || arg == "--regexp" {
				checked[i] = "."
				explicit = true
			}
		case first == 0 && (!strings.HasPrefix(arg, "-") || arg == "-"):
			first = i
		}
	}
	if !explicit && first > 0 && literalSearchPattern(argv[first]) {
		checked[first] = "."
	}
	return checked
}

func literalSearchPattern(value string) bool {
	return !strings.HasPrefix(value, "-") && !strings.ContainsAny(value, "\x00\r\n")
}
