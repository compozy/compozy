package actiongate

import "strings"

type pushRequest struct {
	remote   string
	branches []string
	forced   bool
}

func (p *pushRequest) option(args []string) (skip int, allowed bool) {
	arg := args[0]
	short := !strings.HasPrefix(arg, "--")
	switch {
	case arg == "--mirror" || arg == "--delete" || arg == "--prune" || short && strings.Contains(arg, "d"):
		return 0, false
	case strings.HasPrefix(arg, "--for") && arg != "--force-if-includes" || short && strings.Contains(arg, "f"):
		p.forced = true
	case arg == "-o" || arg == "--push-option" || arg == "--receive-pack" || arg == "--exec":
		return 1, true
	case arg == "--repo" && len(args) > 1:
		p.remote = args[1]
		return 1, true
	case strings.HasPrefix(arg, "--repo="):
		p.remote = strings.TrimPrefix(arg, "--repo=")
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
	target := ""
	if c.Repository != nil && c.Cwd != "" && p.remote != "" {
		target, c.TaskBranch, c.DefaultBranch = c.Repository(p.remote)
	}
	if p.forced {
		if c.TaskBranch == "" || len(p.branches) == 0 {
			return ClassPersonOnly, ""
		}
		for _, branch := range p.branches {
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
