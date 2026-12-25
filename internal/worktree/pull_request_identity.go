package worktree

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// NormalizeRepoKey strips transport and credentials; identity never contains secrets.
// ErrOriginLookupFailed means git never answered, which says nothing about the repository's origin.
var ErrOriginLookupFailed = errors.New("worktree: origin lookup failed")

func NormalizeRepoKey(remote string) (string, error) {
	remote = strings.TrimSpace(remote)
	if !strings.Contains(remote, "://") {
		if at := strings.LastIndex(remote, "@"); at >= 0 {
			remote = remote[at+1:]
		}
		if colon := strings.Index(remote, ":"); colon > 0 {
			remote = "ssh://" + remote[:colon] + "/" + remote[colon+1:]
		}
	}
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

// RepositoryKey returns the key that computers compare to find the same project. It keeps an SSH host alias,
// because a computer with an earlier version sends and expects the alias.
func (s *Service) RepositoryKey(ctx context.Context, root string) (string, error) {
	if s.pullRequests != nil {
		repo := s.pullRequests.repository(ctx, root)
		return repo.key, repo.err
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

// RepoKey returns the key of the repository on its forge, so an SSH host alias gives the key of the forge.
func (s *PullRequestService) RepoKey(ctx context.Context, root string) (string, error) {
	repo := s.repository(ctx, root)
	return repo.forgeKey, repo.err
}

func (s *PullRequestService) repository(ctx context.Context, root string) repoKeyCache {
	s.mu.Lock()
	cached, ok := s.repos[root]
	s.mu.Unlock()
	if ok && s.now().Before(cached.until) {
		return cached
	}
	out, _, err := s.runner.Run(ctx, root, "remote", "get-url", "origin")
	if _, isExitError := errors.AsType[*exec.ExitError](err); err != nil && !isExitError {
		return repoKeyCache{err: fmt.Errorf("%w: %w", ErrOriginLookupFailed, err)}
	}
	repo := repoKeyCache{err: err}
	if repo.err == nil {
		repo.key, repo.err = NormalizeRepoKey(string(out))
	}
	if repo.err == nil {
		repo.forgeKey, repo.err = NormalizeRepoKey(s.hosts.remote(ctx, string(out)))
	}
	// Cancellation belongs to this reader, not to the repository's identity.
	if ctx.Err() != nil || errors.Is(repo.err, context.Canceled) || errors.Is(repo.err, context.DeadlineExceeded) {
		return repo
	}
	repo.until = s.now().Add(time.Minute)
	s.mu.Lock()
	// Missing/local origins are stable observations too. Otherwise every catalog
	// and detail read starts Git again for a workspace that cannot have a hosted PR.
	s.repos[root] = repo
	s.mu.Unlock()
	return repo
}

// IsDefaultBranch uses the local remote HEAD; absent metadata falls back to the
// conventional names. It never contacts the remote and caches each root briefly.
func (s *PullRequestService) IsDefaultBranch(ctx context.Context, root, branch string) bool {
	return slices.Contains(s.DefaultBranchNames(ctx, root), branch)
}

// DefaultBranchNames shares the cached local remote HEAD with display filtering.
func (s *PullRequestService) DefaultBranchNames(ctx context.Context, root string) []string {
	s.mu.Lock()
	cached, ok := s.defaults[root]
	s.mu.Unlock()
	if !ok || !s.now().Before(cached.until) {
		name := ""
		if remote, known, err := RemoteDefaultBranch(ctx, ReadGitWith(s.runner, root)); err == nil && known {
			name = remote.Branch
		}
		cached = repoKeyCache{key: name, until: s.now().Add(time.Minute)}
		s.mu.Lock()
		s.defaults[root] = cached
		s.mu.Unlock()
	}
	if cached.key == "" {
		return []string{"main", "master"}
	}
	return []string{cached.key}
}
