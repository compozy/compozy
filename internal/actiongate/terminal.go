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
					return "$dynamic"
				}
				b.WriteString(lit.Value)
			}
		case *syntax.ParamExp:
			if v.Param.Value == "HOME" {
				return "$HOME"
			}
			return "$dynamic"
		default:
			return "$dynamic"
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
	if slices.Contains([]string{"bash", "sh", "zsh", "dash", "fish", "ksh"}, exe) {
		for i, arg := range args {
			if !strings.HasPrefix(arg, "-") {
				break
			}
			if strings.Contains(arg, "c") && i+1 < len(args) {
				return classifyScript(c, result, args[i+1], depth+1)
			}
		}
	}
	if exe == "git" {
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
	subject := "command:" + exe
	if slices.Contains(
		[]string{"git", "gh", "go", "cargo", "npm", "pnpm", "yarn", "bun", "docker", "kubectl", "pip", "uv", "compozy"},
		exe,
	) &&
		verb != "" &&
		!strings.HasPrefix(verb, "-") {
		subject += " " + verb
	}
	if ValidSubject(subject) {
		result.Subject = subject
	}
	if c.OwnsPath != nil && (exe == "rm" || exe == "unlink" || exe == "rmdir") {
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
	switch {
	case classification.Reason == "irreversible":
		if !terminal.GeneratedRemoval(argv, c.Cwd, c.Roots, c.Owned) {
			result.Class = ClassPersonOnly
		}
	case exe == "git" && (verb == "rm" || verb == "clean") || exe == "rm" || exe == "rmdir" || exe == "unlink" || exe == "find" && slices.Contains(args, "-delete"):
		if !c.Owned {
			result.Class = ClassPersonOnly
		}
	case exe == "git" && verb == "push":
		result.External = true
		result.Class, result.Target = pushClass(c, args[1:])
	case exe == "git" && verb == "merge":
		// HEAD is the destination. The argument names the source of the merge.
		branch, base := c.TaskBranch, c.DefaultBranch
		if c.Repository != nil && c.Cwd != "" {
			_, branch, base = c.Repository("")
		}
		onDefault := branch != "" && (branch == base || base == "" && (branch == "main" || branch == "master"))
		if onDefault || !c.MergeAllowed && (branch == "" || c.Outside) {
			result.Class = ClassPersonOnly
		}
	case exe == "gh" && verb == "pr" && len(args) > 1 && args[1] == "merge":
		result.Class = ClassPersonOnly
		if c.MergeAllowed {
			result.Class = ClassOutward
		}
		result.External = true
		result.Target = repositoryArgument(args[2:])
	case exe == "gh" && verb == "pr" && len(args) > 1 && args[1] == "create":
		result.Class = ClassOutward
		result.Target = repositoryArgument(args[2:])
	case exe == "chmod":
		if !workspaceChmod(c, args) {
			result.Class, result.External = ClassPersonOnly, true
		}
	case slices.Contains([]string{"chown", "chgrp", "setfacl", "passwd", "usermod"}, exe) || exe == "git" && verb == "credential":
		result.Class = ClassPersonOnly
	case verb == "publish" || verb == "upload" || exe == "scp" || exe == "sftp" || exe == "curl" && curlWrites(args):
		result.Class = ClassOutward
	}
	result.External = result.External || result.Class == ClassOutward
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

func pushClass(c Call, args []string) (Class, string) {
	var remote string
	var branches []string
	forced, options := false, true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if options && arg == "--" {
			options = false
			continue
		}
		if options && strings.HasPrefix(arg, "-") {
			switch {
			case arg == "--mirror" || arg == "--delete" || arg == "--prune" || strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "d"):
				return ClassPersonOnly, ""
			case strings.HasPrefix(arg, "--for") && arg != "--force-if-includes" || !strings.HasPrefix(arg, "--") && strings.Contains(arg, "f"):
				forced = true
			case arg == "-o" || arg == "--push-option" || arg == "--receive-pack" || arg == "--exec":
				i++
			case arg == "--repo" && i+1 < len(args):
				i++
				remote = args[i]
			case strings.HasPrefix(arg, "--repo="):
				remote = strings.TrimPrefix(arg, "--repo=")
			}
			continue
		}
		if remote == "" {
			remote = arg
			continue
		}
		if strings.HasPrefix(arg, "+") {
			forced = true
			arg = strings.TrimPrefix(arg, "+")
		}
		src, dest, refspec := strings.Cut(arg, ":")
		if src == "" || refspec && dest == "" {
			return ClassPersonOnly, ""
		}
		if !refspec {
			dest = src
			if dest == "HEAD" {
				dest = ""
			}
		}
		branches = append(branches, strings.TrimPrefix(dest, "refs/heads/"))
	}
	target := ""
	if c.Repository != nil && c.Cwd != "" && remote != "" {
		target, c.TaskBranch, c.DefaultBranch = c.Repository(remote)
	}
	if forced {
		if c.TaskBranch == "" || len(branches) == 0 {
			return ClassPersonOnly, ""
		}
		for _, branch := range branches {
			if branch == "" {
				branch = c.TaskBranch
			}
			if branch != c.TaskBranch || branch == c.DefaultBranch ||
				c.DefaultBranch == "" && (branch == "main" || branch == "master") {
				return ClassPersonOnly, ""
			}
		}
	}
	return ClassOutward, target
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
		if arg == "" || strings.ContainsAny(arg, "$*?[]{}") || strings.HasPrefix(arg, "~") {
			return false
		}
		if !filepath.IsAbs(arg) {
			if !filepath.IsAbs(c.Cwd) {
				return false
			}
			arg = filepath.Join(c.Cwd, arg)
		}
		if !slices.ContainsFunc(c.Roots, func(root string) bool {
			if !filepath.IsAbs(root) {
				return false
			}
			_, err := fileutil.ResolvePathWithinRoot(root, arg)
			return err == nil
		}) {
			return false
		}
		targets++
	}
	return targets > 0
}
