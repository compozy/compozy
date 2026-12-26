package worktree

import (
	"context"
	"slices"
	"strings"
)

// Keep origin first, even for a fork. Only the provider can confirm that another
// remote is its parent. Never send credentials, local paths, or a different host.
func forgeRemotes(ctx context.Context, runner GitRunner, hosts *sshHosts, root string, origin []string) []string {
	if len(origin) == 0 || runner == nil || root == "" {
		return origin
	}
	key, err := NormalizeRepoKey(hosts.remote(ctx, origin[0]))
	if err != nil || !strings.HasPrefix(key, gitHubHost+"/") {
		return origin
	}
	raw, _, err := runner.Run(ctx, root, "config", "--get-regexp", `^remote\..*\.(url|gh-resolved)$`)
	if err != nil {
		return origin
	}
	return appendForgeRemotes(ctx, hosts, origin, key, string(raw))
}

func appendForgeRemotes(ctx context.Context, hosts *sshHosts, origin []string, key, config string) []string {
	urls := make(map[string]string)
	var names []string
	base := ""
	for line := range strings.SplitSeq(config, "\n") {
		field, value, ok := strings.Cut(line, " ")
		if !ok || !strings.HasPrefix(field, "remote.") {
			continue
		}
		remote := strings.TrimPrefix(field, "remote.")
		if name, marked := strings.CutSuffix(remote, ".gh-resolved"); marked && strings.TrimSpace(value) == "base" {
			base = name
			continue
		}
		name, ok := strings.CutSuffix(remote, ".url")
		if !ok || name == originRemote || urls[name] != "" {
			continue
		}
		candidate, err := NormalizeRepoKey(hosts.remote(ctx, sanitizeGitRemote(value)))
		if err != nil || candidate == key || !strings.HasPrefix(candidate, gitHubHost+"/") {
			continue
		}
		urls[name] = "https://" + candidate + ".git"
		names = append(names, name)
	}
	if base == originRemote {
		return origin
	}
	if preferred := urls[base]; preferred != "" {
		return append(origin, preferred)
	}
	for _, name := range names {
		if !slices.Contains(origin, urls[name]) {
			origin = append(origin, urls[name])
		}
	}
	return origin
}

// WorkspaceRepoKey retains the local root for forge lookups without changing
// the persisted origin identity used by links and cross-machine sessions.
func (s *PullRequestService) WorkspaceRepoKey(ctx context.Context, workspaceID, root string) (string, error) {
	key, err := s.RepoKey(ctx, root)
	if err == nil {
		s.rememberWorkspaceRoot(workspaceID, root)
	}
	return key, err
}

func (s *PullRequestService) rememberWorkspaceRoot(workspaceID, root string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.forgeRoots == nil {
		s.forgeRoots = make(map[string]string)
	}
	s.forgeRoots[workspaceID] = root
}

// ForgeRemotes resolves optional parent candidates only when a forge request runs.
func (s *PullRequestService) ForgeRemotes(ctx context.Context, workspaceID, key string) []string {
	origin := []string{"https://" + key + ".git"}
	s.mu.Lock()
	root := s.forgeRoots[workspaceID]
	fact := s.repoFacts[repoLookup{root: root}]
	s.mu.Unlock()
	if fact.value != key || root == "" {
		return origin
	}
	return forgeRemotes(ctx, s.runner, s.hosts, root, origin)
}
