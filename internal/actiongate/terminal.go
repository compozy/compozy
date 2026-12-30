package actiongate

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/terminal"
	"mvdan.cc/sh/v3/syntax"
)

const (
	gitExecutable = "git"
	commandToken  = "command"
	repoFlag      = "--repo"
	deleteVerb    = "delete"
	setVerb       = "set"
	editVerb      = string(ClassEdit)
	repoResource  = "repo"
	mergeVerb     = "merge"
	uploadVerb    = "upload"
	dynamicWord   = "$dynamic"
)

func classifyTerminal(c Call, input map[string]json.RawMessage) Classification {
	result := Classification{Class: ClassChange, External: c.Outside}
	if c.Inspection {
		result.Class = ClassInspect
	}
	argv := c.Argv
	if len(argv) == 0 && c.Command == "" {
		c.Command = field(input, commandToken, "cmd", "CommandLine")
		if c.Command == "" {
			for _, key := range []string{commandToken, "cmd", "CommandLine"} {
				if raw := input[key]; len(raw) > 0 && string(raw) != jsonNull {
					if json.Unmarshal(raw, &argv) != nil {
						argv = nil
					}
					break
				}
			}
		} else if raw, ok := input["args"]; ok {
			var args []string
			if json.Unmarshal(raw, &args) == nil && len(args) > 0 {
				argv = append([]string{c.Command}, args...)
			}
		}
	}
	if len(argv) == 0 {
		return classifyScript(c, result, c.Command, 0)
	}
	return classifyStage(c, result, argv, 0)
}

func classifyScript(c Call, result Classification, script string, depth int) Classification {
	if script == "" || len(script) > 1<<20 || depth > 4 {
		return result
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return result
	}
	stages := 0
	var subjects []string
	syntax.Walk(file, func(node syntax.Node) bool {
		if decl, ok := node.(*syntax.DeclClause); ok && changesLookup(decl.Args) {
			clearLocation(&c)
		}
		call, ok := node.(*syntax.CallExpr)
		if !ok {
			return true
		}
		stage := c
		if changesLookup(call.Assigns) {
			clearLocation(&stage)
			if len(call.Args) == 0 {
				clearLocation(&c)
			}
		}
		if len(call.Args) == 0 {
			return true
		}
		stages++
		argv := make([]string, len(call.Args))
		for i, word := range call.Args {
			argv[i] = staticWord(word)
		}
		result.Subject = ""
		result = classifyStage(stage, result, argv, depth)
		if changesLocation(argv) {
			clearLocation(&c)
		}
		if result.Subject != "" && !slices.Contains(subjects, result.Subject) {
			subjects = append(subjects, result.Subject)
		}
		subjects = append(subjects, result.Subjects...)
		result.Subjects = nil
		return true
	})
	if stages > 1 || len(subjects) > 1 {
		result.Subjects = subjects
		result.Subject = ""
		result.Target = ""
	}
	return result
}

func clearLocation(c *Call) {
	c.Cwd, c.TaskBranch, c.DefaultBranch = "", "", ""
	c.Owned = false
}

func changesLookup(assigns []*syntax.Assign) bool {
	for _, a := range assigns {
		if a.Name == nil || a.Name.Value == "PATH" || strings.HasPrefix(a.Name.Value, "GIT_") {
			return true
		}
	}
	return false
}

// A later stage cannot use repository facts from before a shell or checkout change.
func changesLocation(argv []string) bool {
	args, ok := terminal.UnwrapCommandArgv(argv)
	if !ok || len(args) == 0 {
		return true
	}
	for len(args) > 0 && (args[0] == commandToken || args[0] == "builtin") {
		args = args[1:]
	}
	if len(args) == 0 {
		return false
	}
	switch filepath.Base(args[0]) {
	case "cd", "pushd", "popd", "source", ".", "eval", dynamicWord:
		return true
	case gitExecutable:
		cmd := gitSubcommand(args[1:])
		return len(cmd) > 0 && slices.Contains(
			[]string{"checkout", "switch", "symbolic-ref", "config", "remote", "branch", dynamicWord}, cmd[0],
		)
	case "gh":
		cmd := githubCommand(args[1:])
		return len(cmd) > 1 && cmd[0] == "pr" && cmd[1] == "checkout"
	}
	return false
}

func staticWord(word *syntax.Word) string {
	var b strings.Builder
	for _, part := range word.Parts {
		switch v := part.(type) {
		case *syntax.Lit:
			b.WriteString(strings.ReplaceAll(v.Value, "\\", ""))
		case *syntax.SglQuoted:
			b.WriteString(v.Value)
		case *syntax.DblQuoted:
			for _, p := range v.Parts {
				lit, ok := p.(*syntax.Lit)
				if !ok {
					return dynamicWord
				}
				b.WriteString(lit.Value)
			}
		case *syntax.ParamExp:
			if v.Param.Value == "HOME" {
				return "$HOME"
			}
			return dynamicWord
		default:
			return dynamicWord
		}
	}
	return b.String()
}

func classifyStage(c Call, result Classification, argv []string, depth int) Classification {
	original := len(argv)
	argv, ok := terminal.UnwrapCommandArgv(argv)
	if len(argv) != original {
		clearLocation(&c)
	}
	if !ok || len(argv) == 0 {
		return result
	}
	exe := strings.TrimSuffix(strings.ToLower(filepath.Base(argv[0])), ".exe")
	args := argv[1:]
	if script, ok := shellScript(exe, args); ok {
		return classifyScript(c, result, script, depth+1)
	}
	if exe == gitExecutable {
		args = boundGitCommand(&c, args)
	}
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	subject := stageSubject(exe, verb)
	if ValidSubject(subject) {
		result.Subject = subject
	}
	if c.OwnsPath != nil && removalCommand(exe) {
		c.Owned = ownedRemoval(c, args)
	}
	classification := terminal.ClassifyArgv(argv, nil)
	if classification.Verdict == terminal.CommandVerdictDenied {
		result.Denied = true
		result.Class = ClassPersonOnly
		return result
	}
	prior := result.Class
	if classification.Reason == "irreversible" {
		if !terminal.GeneratedRemoval(argv, c.Cwd, c.Roots, c.Owned) {
			result.Class = ClassPersonOnly
		}
	} else {
		result = classifyStageEffect(c, result, exe, verb, args)
	}
	result.External = result.External || result.Class == ClassOutward
	if prior == ClassPersonOnly || prior == ClassOutward && result.Class == ClassChange {
		result.Class = prior
	}
	return result
}

func shellScript(exe string, args []string) (string, bool) {
	if slices.Contains([]string{"bash", "sh", "zsh", "dash", "fish", "ksh"}, exe) {
		for i, arg := range args {
			if !strings.HasPrefix(arg, "-") {
				break
			}
			if strings.Contains(arg, "c") && i+1 < len(args) {
				return args[i+1], true
			}
		}
	}
	return "", false
}

func stageSubject(exe, verb string) string {
	subject := "command:" + exe
	if slices.Contains(
		[]string{
			gitExecutable, "gh", "go", "cargo", "npm", "pnpm", "yarn", "bun",
			"docker", "kubectl", "pip", "uv", "compozy",
		},
		exe,
	) &&
		verb != "" &&
		!strings.HasPrefix(verb, "-") {
		subject += " " + verb
	}
	return subject
}

func removalCommand(exe string) bool {
	return exe == "rm" || exe == "unlink" || exe == "rmdir"
}

func removesFiles(exe, verb string, args []string) bool {
	return exe == gitExecutable && (verb == "rm" || verb == "clean") ||
		exe == "rm" || exe == "rmdir" || exe == "unlink" ||
		exe == "find" && slices.Contains(args, "-delete")
}

func mergeNeedsPerson(c Call) bool {
	// HEAD is the destination. The argument names the source of the merge.
	branch, base := c.TaskBranch, c.DefaultBranch
	if c.Repository != nil && c.Cwd != "" {
		_, branch, base = c.Repository(c.Cwd, "")
	}
	onDefault := branch != "" && (branch == base || base == "" && (branch == "main" || branch == "master"))
	return onDefault || !c.MergeAllowed && (branch == "" || c.Outside)
}

func changesAccess(exe, verb string) bool {
	return slices.Contains([]string{"chown", "chgrp", "setfacl", "passwd", "usermod"}, exe) ||
		exe == gitExecutable && verb == "credential"
}

func sendsData(exe, verb string, args []string) bool {
	return verb == "publish" || verb == uploadVerb || exe == "scp" || exe == "sftp" || exe == "curl" && curlWrites(args)
}

func classifyStageEffect(c Call, result Classification, exe, verb string, args []string) Classification {
	switch {
	case removesFiles(exe, verb, args):
		if c.Owned || exe == "rm" && terminal.GeneratedRemoval(append([]string{exe}, args...), c.Cwd, c.Roots, false) {
			return result
		}
		result.Class = ClassPersonOnly
	case exe == gitExecutable && verb == "push":
		result.External = true
		result.Class, result.Target = pushClass(c, args[1:])
	case exe == gitExecutable && verb == mergeVerb:
		if mergeNeedsPerson(c) {
			result.Class = ClassPersonOnly
		}
	case exe == "gh":
		result = githubAction(c, result, args)
	case infrastructureDeletion(exe, args):
		result.Class, result.External = ClassPersonOnly, true
	case exe == "chmod":
		if !workspaceChmod(c, args) {
			result.Class, result.External = ClassPersonOnly, true
		}
	case changesAccess(exe, verb), exe == "compozy" && compozyAccessMutation(args):
		result.Class = ClassPersonOnly
	case sendsData(exe, verb, args):
		result.Class = ClassOutward
	}
	return result
}

func compozyAccessMutation(args []string) bool {
	var group string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") {
			switch arg {
			case "--profile", "--workspace", "--computer", "--config", "--home", "--output", "-o", "--socket":
				i++
			}
			continue
		}
		if group == "" {
			group = arg
			continue
		}
		switch group {
		case "config":
			return arg == setVerb || arg == "unset" || arg == editVerb || arg == "reload"
		case "mcp":
			return arg == string(DecisionAllow) || arg == "import" || arg == "enable"
		case "extension":
			return extensionAccessMutation(arg, args[i+1:])
		default:
			return false
		}
	}
	return false
}

func extensionAccessMutation(verb string, args []string) bool {
	switch verb {
	case "enable":
		return true
	case "install":
		return slices.ContainsFunc(args, func(arg string) bool {
			value, ok := strings.CutPrefix(arg, "--enable=")
			if !ok {
				return arg == "--enable"
			}
			enabled, err := strconv.ParseBool(value)
			return err == nil && enabled
		})
	case "secrets":
		return len(args) > 0 && (args[0] == setVerb || args[0] == "bind")
	}
	return false
}

func gitSubcommand(args []string) []string {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		option := args[0]
		args = args[1:]
		switch option {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--exec-path":
			if len(args) > 0 {
				args = args[1:]
			}
		}
	}
	return args
}

func repositoryArgument(args []string) string {
	for i, arg := range args {
		if (arg == repoFlag || arg == "-R") && i+1 < len(args) {
			return normalizeTarget(args[i+1])
		}
		if repo, ok := strings.CutPrefix(arg, repoFlag+"="); ok {
			return normalizeTarget(repo)
		}
	}
	return ""
}

func curlWrites(args []string) bool {
	for _, arg := range args {
		if strings.HasPrefix(arg, "--data") || strings.HasPrefix(arg, "--upload-file") ||
			strings.HasPrefix(arg, "--form") ||
			strings.HasPrefix(arg, "--request") ||
			strings.HasPrefix(arg, "--json") ||
			strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.ContainsAny(arg, "dTFX") {
			return true
		}
	}
	return false
}

func ownedRemoval(c Call, args []string) bool {
	if !filepath.IsAbs(c.Cwd) {
		return false
	}
	count, options := 0, true
	for _, arg := range args {
		if options && arg == "--" {
			options = false
			continue
		}
		if options && strings.HasPrefix(arg, "-") {
			if strings.Trim(arg[1:], "rRf") != "" && arg != "--recursive" && arg != "--force" {
				return false
			}
			continue
		}
		if arg == "" || strings.ContainsAny(arg, "*?[]{}$\\") ||
			slices.Contains(strings.Split(filepath.ToSlash(arg), "/"), "..") {
			return false
		}
		if !filepath.IsAbs(arg) {
			arg = filepath.Join(c.Cwd, arg)
		}
		if !c.OwnsPath(arg) {
			return false
		}
		count++
	}
	return count > 0
}

// workspaceChmod checks each target, including symlink destinations, against the caller's roots.
func workspaceChmod(c Call, args []string) bool {
	if c.Outside || len(c.Roots) == 0 {
		return false
	}
	options, mode, targets := true, false, 0
	for _, arg := range args {
		if options && arg == "--" {
			options = false
			continue
		}
		if options && strings.HasPrefix(arg, "--reference=") {
			mode = true
			continue
		}
		if options && strings.HasPrefix(arg, "-") {
			if strings.TrimPrefix(arg, "-") != "" && strings.Trim(arg[1:], "RvfchHP") == "" ||
				slices.Contains(
					[]string{
						"--recursive",
						"--verbose",
						"--quiet",
						"--silent",
						"--changes",
						"--preserve-root",
						"--no-preserve-root",
					},
					arg,
				) {
				continue
			}
			if mode || strings.Trim(arg[1:], "rwxXstugo") != "" {
				return false
			}
		}
		if !mode {
			mode = true
			continue
		}
		if !workspaceChmodTarget(c, arg) {
			return false
		}
		targets++
	}
	return targets > 0
}

func workspaceChmodTarget(c Call, arg string) bool {
	if arg == "" || strings.ContainsAny(arg, "$*?[]{}") || strings.HasPrefix(arg, "~") {
		return false
	}
	if !filepath.IsAbs(arg) {
		if !filepath.IsAbs(c.Cwd) {
			return false
		}
		arg = filepath.Join(c.Cwd, arg)
	}
	return slices.ContainsFunc(c.Roots, func(root string) bool {
		if !filepath.IsAbs(root) {
			return false
		}
		_, err := fileutil.ResolvePathWithinRoot(root, arg)
		return err == nil
	})
}
