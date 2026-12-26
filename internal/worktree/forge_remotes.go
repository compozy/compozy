package worktree

import (
	"context"
	"slices"
	"strings"
)

// The provider selects a repository. Its local remote name belongs to the
// checkout and must not enter the provider's cross-workspace capability cache.
type forgeRemoteSet struct {
	urls    []string
	parents map[string]string
}

func (r forgeRemoteSet) parentName(forge *ForgeCapabilities) string {
	if forge == nil || forge.HeadOwner == "" {
		return ""
	}
	return r.parents[strings.ToLower(strings.TrimSpace(forge.BaseRepository))]
}

// Keep origin first, even for a fork. Only the provider can confirm that another
// remote is its parent. Never send credentials, local paths, or a different host.
func forgeRemotes(ctx context.Context, runner GitRunner, hosts *sshHosts, root string, origin []string) forgeRemoteSet {
	result := forgeRemoteSet{urls: origin}
	if len(origin) == 0 || runner == nil || root == "" {
		return result
	}
	key, err := NormalizeRepoKey(hosts.remote(ctx, origin[0]))
	if err != nil || !strings.HasPrefix(key, gitHubHost+"/") {
		return result
	}
	raw, _, err := runner.Run(ctx, root, "config", "--get-regexp", `^remote\..*\.(url|gh-resolved)$`)
	if err != nil {
		return result
	}
	names, preferred := forgeRemoteNames(string(raw))
	if preferred == originRemote {
		return result
	}
	result.parents = make(map[string]string, len(names))
	for _, name := range names {
		repo := forgeParentRepo(ctx, runner, hosts, root, name)
		if repo == "" || gitHubHost+"/"+repo == key {
			continue
		}
		url := "https://" + gitHubHost + "/" + repo + ".git"
		if name == preferred {
			return forgeRemoteSet{urls: append(origin, url), parents: map[string]string{repo: name}}
		}
		if _, exists := result.parents[repo]; !exists {
			result.parents[repo] = name
			if !slices.Contains(result.urls, url) {
				result.urls = append(result.urls, url)
			}
		}
	}
	return result
}

func forgeRemoteNames(config string) ([]string, string) {
	var names []string
	var preferred string
	for line := range strings.SplitSeq(config, "\n") {
		field, value, ok := strings.Cut(line, " ")
		if !ok || !strings.HasPrefix(field, "remote.") {
			continue
		}
		remote := strings.TrimPrefix(field, "remote.")
		if name, marked := strings.CutSuffix(remote, ".gh-resolved"); marked && strings.TrimSpace(value) == "base" {
			preferred = name
			continue
		}
		name, ok := strings.CutSuffix(remote, ".url")
		if !ok || name == "" || name == originRemote || strings.HasPrefix(name, "-") || slices.Contains(names, name) {
			continue
		}
		names = append(names, name)
	}
	return names, preferred
}

func forgeParentRepo(ctx context.Context, runner GitRunner, hosts *sshHosts, root, name string) string {
	// Git expands url.*.insteadOf here. Raw config values are never provider inputs.
	raw, _, err := runner.Run(ctx, root, "remote", "get-url", name)
	value := strings.TrimSpace(string(raw))
	if err != nil || value == "" || strings.ContainsAny(value, "\r\n\x00") {
		return ""
	}
	key, err := NormalizeRepoKey(hosts.remote(ctx, sanitizeGitRemote(value)))
	if err != nil || !strings.HasPrefix(key, gitHubHost+"/") {
		return ""
	}
	return strings.TrimPrefix(key, gitHubHost+"/")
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

// Only branch observations can select a parent. A numbered link always uses the origin.
func (s *PullRequestService) statusRemotes(ctx context.Context, key PullRequestKey) []string {
	origin := []string{"https://" + key.RepoKey + ".git"}
	if key.OriginOnly {
		return origin
	}
	s.mu.Lock()
	root := s.forgeRoots[key.WorkspaceID]
	fact := s.repoFacts[repoLookup{root: root}]
	s.mu.Unlock()
	if fact.value != key.RepoKey || root == "" {
		return origin
	}
	return forgeRemotes(ctx, s.runner, s.hosts, root, origin).urls
}
