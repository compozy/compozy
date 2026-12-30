package actiongate

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// A Git directory option changes the repository for this stage only.
func boundGitCommand(c *Call, args []string) []string {
	command := gitSubcommand(args)
	options := args[:len(args)-len(command)]
	for len(options) > 0 {
		option := options[0]
		options = options[1:]
		switch {
		case option == "--no-pager":
			continue
		case option == "-C" && len(options) > 0:
			if !bindGitDirectory(c, options[0]) {
				clearLocation(c)
				return command
			}
			options = options[1:]
		default:
			clearLocation(c)
			return command
		}
	}
	return command
}

func bindGitDirectory(c *Call, path string) bool {
	if c.Cwd == "" || strings.ContainsAny(path, "$*?[]{}~") ||
		slices.Contains(strings.Split(filepath.ToSlash(path), "/"), "..") {
		return false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.Cwd, path)
	}
	resolved, err := fileutil.CanonicalExistingDirectoryExact(path)
	if err != nil || fileutil.Sensitive(resolved) {
		return false
	}
	for _, root := range c.Roots {
		if !filepath.IsAbs(root) {
			continue
		}
		if _, err := fileutil.ResolvePathWithinRoot(root, resolved); err == nil {
			c.Cwd, c.TaskBranch, c.DefaultBranch = resolved, "", ""
			return true
		}
	}
	return false
}

type pushRequest struct {
	remote   string
	branches []string
	forced   bool
	multiple bool
}

func multiplePushRefs(arg string) bool {
	if !strings.HasPrefix(arg, "--") || len(arg) < 3 {
		return false
	}
	for _, option := range []string{"--all", "--branches", "--tags", "--follow-tags", "--mirror", "--prune"} {
		if strings.HasPrefix(option, arg) {
			return true
		}
	}
	return false
}

func (p *pushRequest) option(args []string) (skip int, allowed bool) {
	arg := args[0]
	short := !strings.HasPrefix(arg, "--")
	switch {
	case arg == "--mirror" || arg == "--delete" || arg == "--prune" || short && strings.Contains(arg, "d"):
		return 0, false
	case multiplePushRefs(arg):
		p.multiple = true
	case strings.HasPrefix(arg, "--for") && arg != "--force-if-includes" || short && strings.Contains(arg, "f"):
		p.forced = true
	case arg == "-o" || arg == "--push-option" || arg == "--receive-pack" || arg == "--exec":
		return 1, true
	case arg == repoFlag && len(args) > 1:
		p.remote = args[1]
		return 1, true
	case strings.HasPrefix(arg, repoFlag+"="):
		p.remote = strings.TrimPrefix(arg, repoFlag+"=")
	}
	return 0, true
}

func (p *pushRequest) parse(args []string) bool {
	options := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if options && arg == "--" {
			options = false
			continue
		}
		if options && strings.HasPrefix(arg, "-") {
			skip, ok := p.option(args[i:])
			if !ok {
				return false
			}
			i += skip
			continue
		}
		if p.remote == "" {
			p.remote = arg
			continue
		}
		if strings.HasPrefix(arg, "+") {
			p.forced = true
			arg = strings.TrimPrefix(arg, "+")
		}
		src, dest, refspec := strings.Cut(arg, ":")
		if src == "" || refspec && dest == "" {
			return false
		}
		if !refspec {
			dest = src
			if dest == "HEAD" {
				dest = ""
			}
		}
		p.branches = append(p.branches, strings.TrimPrefix(dest, "refs/heads/"))
	}
	return true
}

func pushClass(c Call, args []string) (Class, string) {
	var p pushRequest
	if !p.parse(args) {
		return ClassPersonOnly, ""
	}
	target := p.resolve(&c)
	if p.forced && !p.singleTaskBranch(c.TaskBranch, c.DefaultBranch) {
		return ClassPersonOnly, target
	}
	return ClassOutward, target
}

func (p *pushRequest) resolve(c *Call) string {
	target := ""
	if c.PushDefaults != nil && c.Cwd != "" && len(p.branches) == 0 && !p.multiple {
		target, c.TaskBranch, c.DefaultBranch = c.PushDefaults(c.Cwd, p.remote)
		if c.TaskBranch != "" {
			p.branches = []string{c.TaskBranch}
		}
	} else if c.Repository != nil && c.Cwd != "" && p.remote != "" {
		target, c.TaskBranch, c.DefaultBranch = c.Repository(c.Cwd, p.remote)
	}
	return target
}

func (p *pushRequest) singleTaskBranch(taskBranch, defaultBranch string) bool {
	if p.multiple || taskBranch == "" || len(p.branches) == 0 {
		return false
	}
	for _, branch := range p.branches {
		if branch == "" {
			branch = taskBranch
		}
		if branch != taskBranch || branch == defaultBranch ||
			defaultBranch == "" && (branch == "main" || branch == "master") {
			return false
		}
	}
	return true
}

// Identify the remote operation before looking at positional data such as a comment body.
func githubAction(c Call, result Classification, args []string) Classification {
	cmd := githubCommand(args)
	if len(cmd) < 2 {
		return result
	}
	resource := cmd[0]
	action := githubCommand(cmd[1:])
	if len(action) == 0 {
		return result
	}
	verb := action[0]
	class := ClassOutward
	target := repositoryArgument(args)
	switch {
	case resource == "api":
		var writes bool
		class, target, writes = githubAPI(c, cmd[1:])
		if !writes {
			return result
		}
	case verb == deleteVerb, verb == "delete-asset", verb == mergeVerb && resource == "pr" && !c.MergeAllowed:
		class = ClassPersonOnly
	case verb == "comment" && slices.Contains(action, "--delete-last"):
		class = ClassPersonOnly
	case githubAccess(resource, verb, action[1:]):
		class = ClassPersonOnly
	case !githubPublication(resource, verb):
		return result
	}
	result.Class, result.Target, result.External = class, target, true
	return result
}

func githubCommand(args []string) []string {
	for len(args) > 0 {
		switch {
		case (args[0] == "-R" || args[0] == repoFlag) && len(args) > 1:
			args = args[2:]
		case strings.HasPrefix(args[0], repoFlag+"="), strings.HasPrefix(args[0], "-R"):
			args = args[1:]
		default:
			return args
		}
	}
	return args
}

func githubAccess(resource, verb string, args []string) bool {
	switch resource {
	case "auth":
		return slices.Contains([]string{"login", "logout", "refresh", "switch", "token", "setup-git"}, verb)
	case "secret", "ssh-key", "gpg-key":
		return verb == setVerb || verb == "add"
	case repoResource:
		return verb == "transfer" || verb == editVerb && slices.ContainsFunc(args, func(arg string) bool {
			return arg == "--visibility" || strings.HasPrefix(arg, "--visibility=")
		})
	}
	return false
}

func githubPublication(resource, verb string) bool {
	switch resource {
	case "pr", "issue", "release", "gist", repoResource, "project", "discussion":
		return slices.Contains([]string{"comment", "create", editVerb, "review", uploadVerb, mergeVerb, "fork"}, verb)
	}
	return false
}

func githubAPI(c Call, args []string) (Class, string, bool) {
	method, endpoint, body := apiRequest(args)
	path := strings.Trim(normalizeTarget(endpoint), "/")
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodHead:
		return "", "", false
	case "":
		if !body {
			return "", "", false
		}
	case "DELETE":
		return ClassPersonOnly, path, true
	}
	if strings.Contains(path, "/pulls/") && strings.HasSuffix(path, "/merge") && !c.MergeAllowed {
		return ClassPersonOnly, path, true
	}
	parts := strings.Split(path, "/")
	// Repository owner and name are identifiers, not API resources.
	if len(parts) >= 3 && parts[0] == "repos" {
		parts = parts[3:]
	}
	for _, part := range parts {
		if slices.Contains([]string{"collaborators", "permissions", "secrets", "keys", "memberships"}, part) {
			return ClassPersonOnly, path, true
		}
	}
	return ClassOutward, path, true
}

func apiRequest(args []string) (string, string, bool) {
	method, endpoint := "", ""
	body := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case (arg == "-X" || arg == "--method") && i+1 < len(args):
			i++
			method = args[i]
		case strings.HasPrefix(arg, "-X"):
			method = strings.TrimPrefix(arg, "-X")
		case strings.HasPrefix(arg, "--method="):
			method = strings.TrimPrefix(arg, "--method=")
		case arg == "-f" || arg == "-F" || arg == "--field" || arg == "--raw-field" || arg == "--input":
			body = true
			i++
		case strings.HasPrefix(arg, "-f"), strings.HasPrefix(arg, "-F"), strings.HasPrefix(arg, "--field="),
			strings.HasPrefix(arg, "--raw-field="), strings.HasPrefix(arg, "--input="):
			body = true
		case slices.Contains([]string{
			"--hostname", "--cache", "-H", "--header", "-q", "--jq", "-t", "--template", "-p", "--preview",
		}, arg):
			i++
		case !strings.HasPrefix(arg, "-"):
			endpoint, _, _ = strings.Cut(arg, "?")
		}
	}
	return method, endpoint, body
}

func infrastructureDeletion(exe string, args []string) bool {
	switch exe {
	case "kubectl":
		for i := 0; i < len(args); i++ {
			switch args[i] {
			case "-n", "--namespace", "--context", "--cluster", "--kubeconfig", "--user", "--server", "-s":
				i++
			default:
				if !strings.HasPrefix(args[i], "-") {
					return args[i] == deleteVerb
				}
			}
		}
	case "terraform":
		if len(args) > 0 && strings.HasPrefix(args[0], "-chdir=") {
			args = args[1:]
		}
		return len(args) > 0 && args[0] == "destroy"
	}
	return false
}
