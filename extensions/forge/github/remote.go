package github

import (
	"net/url"
	"strings"
	"time"
)

type repository struct {
	owner string
	name  string
	url   string
}

func selectRepository(remoteURLs []string) (repository, bool) {
	for _, remoteURL := range remoteURLs {
		if repo, ok := parseRepository(remoteURL); ok {
			return repo, true
		}
	}
	return repository{}, false
}

func parseRepository(raw string) (repository, bool) {
	value := strings.TrimSpace(raw)
	const scpPrefix = "git@github.com:"
	if strings.HasPrefix(strings.ToLower(value), scpPrefix) {
		return repositoryFromPath(value[len(scpPrefix):])
	}
	parsed, err := url.Parse(value)
	if err != nil || !validGitHubRemoteURL(parsed) {
		return repository{}, false
	}
	return repositoryFromPath(parsed.Path)
}

func validGitHubRemoteURL(value *url.URL) bool {
	if value == nil || !strings.EqualFold(value.Hostname(), "github.com") ||
		value.RawQuery != "" || value.Fragment != "" || value.RawPath != "" {
		return false
	}
	switch strings.ToLower(value.Scheme) {
	case "https", "ssh", "git":
		return true
	default:
		return false
	}
}

func repositoryFromPath(path string) (repository, bool) {
	parts := strings.Split(strings.Trim(strings.TrimSuffix(path, ".git"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" ||
		parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." ||
		strings.ContainsAny(parts[0]+parts[1], "?#") {
		return repository{}, false
	}
	return repository{
		owner: parts[0],
		name:  parts[1],
		url:   "https://github.com/" + parts[0] + "/" + parts[1],
	}, true
}

// Cache the exact remote set, including the fork origin, for the lifetime of
// the daemon capability answer. Repositories with the same origin may use different parents.
type repositoryTarget struct {
	base          repository
	headOwner     string
	defaultBranch string
	until         time.Time
}

func (t repositoryTarget) head(branch string) string {
	if t.headOwner != "" && !strings.Contains(branch, ":") {
		return t.headOwner + ":" + branch
	}
	return branch
}

func (p *Provider) rememberTarget(remotes []string, origin repository, details *repositoryPayload) repositoryTarget {
	if canonical, ok := repositoryFromPath(details.FullName); ok {
		origin = canonical
	}
	target := repositoryTarget{base: origin, defaultBranch: strings.TrimSpace(details.DefaultBranch)}
	if details.Fork && details.Parent != nil {
		parent, ok := repositoryFromPath(details.Parent.FullName)
		if ok {
			for _, raw := range remotes[1:] {
				remote, valid := parseRepository(raw)
				if valid && strings.EqualFold(remote.url, parent.url) {
					target.base = parent
					target.defaultBranch = strings.TrimSpace(details.Parent.DefaultBranch)
					target.headOwner = origin.owner
					break
				}
			}
		}
	}
	now := p.now()
	target.until = now.Add(p.targetCacheLifetime)
	p.batchMu.Lock()
	defer p.batchMu.Unlock()
	if p.targets == nil {
		p.targets = make(map[string]repositoryTarget)
	}
	for key, old := range p.targets {
		if !now.Before(old.until) {
			delete(p.targets, key)
		}
	}
	p.targets[strings.Join(remotes, "\x00")] = target
	return target
}

// A single remote and an owner-qualified head designate both sides of a fork PR.
// A cached lookup for the same URL must not replace this explicit selection.
func (p *Provider) pullRequestTarget(remotes []string, head string) (repositoryTarget, bool) {
	if len(remotes) == 1 && strings.Contains(head, ":") {
		base, ok := parseRepository(remotes[0])
		return repositoryTarget{base: base}, ok
	}
	return p.pullTarget(remotes)
}

func (p *Provider) pullTarget(remotes []string) (repositoryTarget, bool) {
	p.batchMu.Lock()
	target, found := p.targets[strings.Join(remotes, "\x00")]
	p.batchMu.Unlock()
	if found && p.now().Before(target.until) {
		return target, true
	}
	origin, ok := selectRepository(remotes)
	return repositoryTarget{base: origin}, ok
}
