package actiongate

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/terminal"
	"mvdan.cc/sh/v3/syntax"
)

const (
	gitExecutable = "git"
	dynamicWord   = "$dynamic"
)

func classifyTerminal(c Call, input map[string]json.RawMessage) Classification {
	result := Classification{Class: ClassChange, External: c.Outside}
	if c.Inspection {
		result.Class = ClassInspect
	}
	argv := c.Argv
	if len(argv) == 0 && c.Command == "" {
		c.Command = field(input, "command", "cmd")
		if c.Command == "" {
			if json.Unmarshal(input["command"], &argv) != nil {
				argv = nil
			}
		} else if raw, ok := input["args"]; ok {
			var args []string
			if json.Unmarshal(raw, &args) == nil {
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
		call, ok := node.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		stages++
		if stages > 1 || len(call.Assigns) != 0 {
			c.Cwd = ""
		}
		argv := make([]string, len(call.Args))
		for i, word := range call.Args {
			argv[i] = staticWord(word)
		}
		result.Subject = ""
		result = classifyStage(c, result, argv, depth)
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
		c.Cwd = ""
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
		args = gitSubcommand(args)
		if len(args) != len(argv)-1 {
			c.Cwd = ""
			c.TaskBranch = ""
		}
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
	if result.Class == ClassPersonOnly {
		return result
	}
	if classification.Reason == "irreversible" {
		if !terminal.GeneratedRemoval(argv, c.Cwd, c.Roots, c.Owned) {
			result.Class = ClassPersonOnly
		}
	} else {
		result = classifyStageEffect(c, result, exe, verb, args)
	}
	result.External = result.External || result.Class == ClassOutward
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

func pullRequestAction(exe, verb string, args []string, action string) bool {
	return exe == "gh" && verb == "pr" && len(args) > 1 && args[1] == action
}

func mergeNeedsPerson(c Call) bool {
	// HEAD is the destination. The argument names the source of the merge.
	branch, base := c.TaskBranch, c.DefaultBranch
	if c.Repository != nil && c.Cwd != "" {
		_, branch, base = c.Repository("")
	}
	onDefault := branch != "" && (branch == base || base == "" && (branch == "main" || branch == "master"))
	return onDefault || !c.MergeAllowed && (branch == "" || c.Outside)
}

func changesAccess(exe, verb string) bool {
	return slices.Contains([]string{"chown", "chgrp", "setfacl", "passwd", "usermod"}, exe) ||
		exe == gitExecutable && verb == "credential"
}

func sendsData(exe, verb string, args []string) bool {
	return verb == "publish" || verb == "upload" || exe == "scp" || exe == "sftp" || exe == "curl" && curlWrites(args)
}

func classifyStageEffect(c Call, result Classification, exe, verb string, args []string) Classification {
	switch {
	case removesFiles(exe, verb, args):
		if !c.Owned {
			result.Class = ClassPersonOnly
		}
	case exe == gitExecutable && verb == "push":
		result.External = true
		result.Class, result.Target = pushClass(c, args[1:])
	case exe == gitExecutable && verb == "merge":
		if mergeNeedsPerson(c) {
			result.Class = ClassPersonOnly
		}
	case pullRequestAction(exe, verb, args, "merge"):
		result.Class = ClassPersonOnly
		if c.MergeAllowed {
			result.Class = ClassOutward
		}
		result.External = true
		result.Target = repositoryArgument(args[2:])
	case pullRequestAction(exe, verb, args, "create"):
		result.Class = ClassOutward
		result.Target = repositoryArgument(args[2:])
	case exe == "chmod":
		if !workspaceChmod(c, args) {
			result.Class, result.External = ClassPersonOnly, true
		}
	case changesAccess(exe, verb):
		result.Class = ClassPersonOnly
	case sendsData(exe, verb, args):
		result.Class = ClassOutward
	}
	return result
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
		if (arg == "--repo" || arg == "-R") && i+1 < len(args) {
			return normalizeTarget(args[i+1])
		}
		if repo, ok := strings.CutPrefix(arg, "--repo="); ok {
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
