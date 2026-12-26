package worktree

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrOriginLookupFailed means git never answered, which says nothing about the repository's origin.
var ErrOriginLookupFailed = errors.New("worktree: origin lookup failed")

func normalizeSCPRemote(remote string) string {
	remote = strings.TrimSpace(remote)
	if strings.Contains(remote, "://") {
		return remote
	}
	if at := strings.LastIndex(remote, "@"); at >= 0 {
		remote = remote[at+1:]
	}
	offset := 0
	if strings.HasPrefix(remote, "[") {
		offset = strings.Index(remote, "]") + 1
	}
	if colon := strings.Index(remote[offset:], ":"); colon >= 0 && offset+colon > 0 {
		return "ssh://" + remote[:offset+colon] + "/" + remote[offset+colon+1:]
	}
	return remote
}

// NormalizeRepoKey strips transport and credentials; identity never contains secrets.
func NormalizeRepoKey(remote string) (string, error) {
	remote = normalizeSCPRemote(remote)
	parsed, err := url.Parse(remote)
	if err != nil || parsed.Hostname() == "" ||
		(parsed.Scheme != httpsScheme && parsed.Scheme != httpScheme &&
			parsed.Scheme != sshTransport && parsed.Scheme != "git") ||
		strings.Contains(parsed.EscapedPath(), "%") ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return "", errors.New("worktree: origin repository unavailable")
	}
	path := strings.TrimSuffix(strings.Trim(parsed.Path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return "", errors.New("worktree: invalid origin repository")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", errors.New("worktree: invalid origin repository")
		}
	}
	return strings.ToLower(parsed.Hostname() + "/" + path), nil
}

// A GitLab namespace can contain a path such as pulls/123 before the merge request delimiter.
var gitLabMergeRequestPath = regexp.MustCompile(`^(.+?)/-/merge_requests/([0-9]+)(?:/.*)?$`)

var workCandidatePRPath = regexp.MustCompile(
	`^(.+?)/(?:-/)?(?:pull|pulls|merge_requests|pull-requests)/([0-9]+)(?:/.*)?$`,
)

// PullRequestURLIdentity reads a repository and number from a supported forge URL.
// A recognized but invalid URL returns an empty repository or a zero number.
func PullRequestURLIdentity(raw string) (repository string, number int, recognized bool) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != httpsScheme && parsed.Scheme != httpScheme) {
		return "", 0, false
	}
	match := gitLabMergeRequestPath.FindStringSubmatch(parsed.Path)
	if match == nil {
		match = workCandidatePRPath.FindStringSubmatch(parsed.Path)
	}
	if match == nil {
		return "", 0, false
	}
	parsed.Path, parsed.RawPath, parsed.RawQuery, parsed.Fragment = match[1], "", "", ""
	repository, err = NormalizeRepoKey(parsed.String())
	if err != nil {
		return "", 0, true
	}
	number, err = strconv.Atoi(match[2])
	if err != nil {
		return repository, 0, true
	}
	return repository, number, true
}

// RepositoryKey returns the key that computers compare to find the same project. It keeps an SSH host alias,
// because a computer with an earlier version sends and expects the alias.
func (s *Service) RepositoryKey(ctx context.Context, root string) (string, error) {
	if s.pullRequests != nil {
		fact := s.pullRequests.currentRepoFact(ctx, repoLookup{root: root})
		return fact.originKey, fact.err
	}
	if s.runner == nil {
		return "", ErrGitUnavailable
	}
	out, _, err := s.runner.Run(ctx, root, "remote", "get-url", "origin")
	if err != nil {
		return "", err
	}
	return NormalizeRepoKey(string(out))
}

// RepoKey answers with the current key of the repository on its forge, so an SSH host alias gives the key of
// the forge. It waits for Git when the last answer is old. Reads that store, start or refuse work on the
// key use this one.
func (s *PullRequestService) RepoKey(ctx context.Context, root string) (string, error) {
	fact := s.currentRepoFact(ctx, repoLookup{root: root})
	return fact.value, fact.err
}

// DisplayRepoKey answers a list or detail read with the last known identity at once. The changed
// callback reports workspaceID when a refresh finds another one.
func (s *PullRequestService) DisplayRepoKey(ctx context.Context, workspaceID, root string) (string, error) {
	fact := s.displayRepoFact(ctx, workspaceID, repoLookup{root: root})
	if fact.err == nil {
		s.rememberWorkspaceRoot(workspaceID, root)
	}
	return fact.value, fact.err
}

// IsDefaultBranch uses the local remote HEAD; absent metadata falls back to the
// conventional names. It never contacts the remote and caches each root briefly.
func (s *PullRequestService) IsDefaultBranch(ctx context.Context, root, branch string) bool {
	return slices.Contains(s.DefaultBranchNames(ctx, root), branch)
}

// DefaultBranchNames answers with the current local remote HEAD. When Git does not answer, the last known
// name is better than the conventional names.
func (s *PullRequestService) DefaultBranchNames(ctx context.Context, root string) []string {
	lookup := repoLookup{root: root, defaultBranch: true}
	fact := s.currentRepoFact(ctx, lookup)
	if fact.err != nil {
		s.mu.Lock()
		fact = s.repoFacts[lookup]
		s.mu.Unlock()
	}
	return defaultBranchNames(fact)
}

// DisplayDefaultBranchNames answers a list or detail read under the terms of DisplayRepoKey.
func (s *PullRequestService) DisplayDefaultBranchNames(ctx context.Context, workspaceID, root string) []string {
	return defaultBranchNames(s.displayRepoFact(ctx, workspaceID, repoLookup{root: root, defaultBranch: true}))
}

func defaultBranchNames(fact repoFact) []string {
	if fact.value == "" {
		return []string{"main", "master"}
	}
	return []string{fact.value}
}
