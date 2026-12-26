package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

// displayFailedNames matches the display cache, so a live refresh shows what a cached read does.
const displayFailedNames = 5

type sessionPullRequestAdapter struct {
	service  *worktree.PullRequestService
	resolver worktree.WorkspaceResolver
	runtime  func() extensionRuntime
	runner   worktree.GitRunner
}

// worktreeRootResolver resolves a workspace root without its config, agents, and skills.
type worktreeRootResolver interface {
	ResolveWorktreeWorkspaceRoot(context.Context, string) (string, error)
}

var _ worktreeRootResolver = (*daemonWorktreeWorkspaceResolver)(nil)

// ResolveWorktreeWorkspaceRoot applies the same registration, root, and identity checks as
// ResolveWorktreeWorkspace. Catalog reads repeat it, so it must not load runtime resources.
func (r *daemonWorktreeWorkspaceResolver) ResolveWorktreeWorkspaceRoot(
	ctx context.Context,
	workspaceID string,
) (string, error) {
	registrations, ok := r.resolver.(interface {
		ResolveRegistration(context.Context, string) (workspace.Workspace, error)
	})
	if !ok {
		resolved, err := r.ResolveWorktreeWorkspace(ctx, workspaceID, "")
		return resolved.Root, err
	}
	registered, err := registrations.ResolveRegistration(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("daemon: resolve worktree workspace root: %w", err)
	}
	return registered.RootDir, nil
}

func (a sessionPullRequestAdapter) workspaceRoot(ctx context.Context, workspaceID string) (string, error) {
	if roots, ok := a.resolver.(worktreeRootResolver); ok {
		return roots.ResolveWorktreeWorkspaceRoot(ctx, workspaceID)
	}
	resolved, err := a.resolver.ResolveWorktreeWorkspace(ctx, workspaceID, "")
	return resolved.Root, err
}

func sessionPullRequestKey(key session.BranchKey, repo string) worktree.PullRequestKey {
	return worktree.PullRequestKey{
		WorkspaceID: key.WorkspaceID, RepoKey: repo, Branch: key.Branch, OriginOnly: key.OriginOnly,
	}
}

func (a sessionPullRequestAdapter) PullRequests(
	ctx context.Context,
	keys []session.BranchKey,
) map[session.BranchKey]session.PullRequestView {
	return a.pullRequests(ctx, keys, false)
}

func (a sessionPullRequestAdapter) RequestPullRequests(ctx context.Context, keys []session.BranchKey) {
	a.pullRequests(ctx, keys, true)
}

// PullRequestsWithRefresh reads all keys and queues background refreshes for
// refreshKeys in one workspace/repository resolution pass.
const pullRequestUnsupportedRemoteCause = "unsupported_remote"

func (a sessionPullRequestAdapter) PullRequestsWithRefresh(
	ctx context.Context,
	keys []session.BranchKey,
	refreshKeys map[session.BranchKey]bool,
) map[session.BranchKey]session.PullRequestView {
	resolved := make(map[session.BranchKey]worktree.PullRequestKey, len(keys))
	repos, roots := a.branchRepositories(ctx, keys)
	out := make(map[session.BranchKey]session.PullRequestView, len(keys))
	var peekList, readList []worktree.PullRequestKey
	for _, key := range keys {
		repo := repos[key.WorkspaceID]
		if repo == "" {
			_, found := roots[key.WorkspaceID]
			out[key] = unresolvedRepositoryView(found)
			continue
		}
		if strings.HasPrefix(repo, localRepositoryPrefix) {
			out[key] = session.PullRequestView{
				Lookup: session.PullRequestLookup{State: session.LookupOK},
			}
			continue
		}
		prKey := sessionPullRequestKey(key, repo)
		resolved[key] = prKey
		if refreshKeys[key] {
			readList = append(readList, prKey)
		} else {
			peekList = append(peekList, prKey)
		}
	}
	var readEntries, peekEntries map[worktree.PullRequestKey]worktree.PullRequestEntry
	if len(readList) > 0 {
		readEntries = a.service.Read(ctx, readList)
	}
	if len(peekList) > 0 {
		peekEntries = a.service.Peek(ctx, peekList)
	}
	for branch, key := range resolved {
		entry, ok := readEntries[key]
		if !ok {
			entry, ok = peekEntries[key]
		}
		if !ok {
			entry = worktree.PullRequestEntry{LookupState: hookAgentEventsPendingKey, Stale: true}
		}
		out[branch] = sessionPullRequestView(entry)
	}
	return out
}

func (a sessionPullRequestAdapter) pullRequests(
	ctx context.Context,
	keys []session.BranchKey,
	refresh bool,
) map[session.BranchKey]session.PullRequestView {
	resolved := make(map[session.BranchKey]worktree.PullRequestKey, len(keys))
	repos, roots := a.branchRepositories(ctx, keys)
	out := make(map[session.BranchKey]session.PullRequestView, len(keys))
	for _, key := range keys {
		repo := repos[key.WorkspaceID]
		if repo == "" {
			_, found := roots[key.WorkspaceID]
			out[key] = unresolvedRepositoryView(found)
			continue
		}
		if strings.HasPrefix(repo, localRepositoryPrefix) {
			out[key] = session.PullRequestView{
				Lookup: session.PullRequestLookup{State: session.LookupOK},
			}
			continue
		}
		resolved[key] = sessionPullRequestKey(key, repo)
	}
	cacheKeys := make([]worktree.PullRequestKey, 0, len(resolved))
	for _, key := range resolved {
		cacheKeys = append(cacheKeys, key)
	}
	read := a.service.Peek
	if refresh {
		read = a.service.Read
	}
	entries := read(ctx, cacheKeys)
	for branch, key := range resolved {
		entry, ok := entries[key]
		if !ok {
			entry = worktree.PullRequestEntry{LookupState: hookAgentEventsPendingKey, Stale: true}
		}
		out[branch] = sessionPullRequestView(entry)
	}
	return out
}

// unresolvedRepositoryView is pending for a workspace with a root, because Git did not tell its
// origin yet.
func unresolvedRepositoryView(rootFound bool) session.PullRequestView {
	if rootFound {
		return sessionPullRequestView(worktree.PullRequestEntry{})
	}
	return session.PullRequestView{
		Lookup: session.PullRequestLookup{
			State: session.LookupError,
			Cause: pullRequestUnsupportedRemoteCause,
			Stale: true,
		},
	}
}

// branchRepositories resolves the display identity and the root of each workspace in keys once. A
// workspace without an identity or a root is absent from that map.
func (a sessionPullRequestAdapter) branchRepositories(
	ctx context.Context,
	keys []session.BranchKey,
) (repos, roots map[string]string) {
	roots = make(map[string]string)
	seen := make(map[string]bool)
	for _, key := range keys {
		if seen[key.WorkspaceID] {
			continue
		}
		seen[key.WorkspaceID] = true
		if root, err := a.workspaceRoot(ctx, key.WorkspaceID); err == nil {
			roots[key.WorkspaceID] = root
		}
	}
	return a.displayRepositories(ctx, roots), roots
}

func (a sessionPullRequestAdapter) RefreshBranch(
	ctx context.Context,
	key session.BranchKey,
) (session.PullRequestView, error) {
	root, err := a.workspaceRoot(ctx, key.WorkspaceID)
	if err != nil {
		return session.PullRequestView{}, err
	}
	repo, err := a.service.WorkspaceRepoKey(ctx, key.WorkspaceID, root)
	if err != nil {
		return session.PullRequestView{
			Lookup: session.PullRequestLookup{
				State: session.LookupError,
				Cause: pullRequestUnsupportedRemoteCause,
				Stale: true,
			},
		}, err
	}
	entry, err := a.service.Refresh(
		ctx,
		sessionPullRequestKey(key, repo),
	)
	return sessionPullRequestView(entry), err
}

func sessionPullRequestView(entry worktree.PullRequestEntry) session.PullRequestView {
	view := session.PullRequestView{
		Lookup: session.PullRequestLookup{
			State: session.LookupState(entry.LookupState),
			Cause: entry.LookupCause,
			Stale: entry.Stale,
		},
	}
	if view.Lookup.State == "" {
		view.Lookup.State = session.LookupPending
		view.Lookup.Stale = true
	}
	if entry.LookupCause == extensioncontract.ForgeCauseRateLimited && entry.RetryAfter != nil {
		view.Lookup.RetryAfter = new(*entry.RetryAfter)
	}
	facts := entry.Facts
	if facts == nil {
		return view
	}
	if entry.Key.OriginOnly {
		view.CanonicalOrigin = facts.CanonicalOrigin
		view.Lookup.Stale = view.Lookup.Stale || view.Lookup.State == session.LookupError
	}
	if facts.FetchedAt != nil {
		view.Lookup.ObservedAt = *facts.FetchedAt
	}
	if facts.PRNumber == nil || facts.PRState == nil {
		return view
	}
	checks := session.PullRequestChecks{State: session.ChecksUnknown, FailedNames: []string{}}
	if facts.Checks != nil {
		names := facts.Checks.FailedNames[:min(len(facts.Checks.FailedNames), displayFailedNames)]
		checks = session.PullRequestChecks{
			State:       session.ChecksState(facts.Checks.State),
			Passed:      facts.Checks.Passed,
			Failed:      facts.Checks.Failed,
			Pending:     facts.Checks.Pending,
			FailedNames: append([]string{}, names...),
		}
	}
	review, mergeable := session.ReviewDecision(facts.ReviewDecision), session.Mergeable(facts.Mergeable)
	if review == "" {
		review = session.ReviewUnknown
	}
	if mergeable == "" {
		mergeable = session.MergeableUnknown
	}
	pr := &session.PullRequest{
		Provider:       facts.Provider,
		Number:         *facts.PRNumber,
		URL:            facts.PRURL,
		Title:          facts.Title,
		State:          session.PullRequestState(*facts.PRState),
		Draft:          facts.Draft,
		HeadSHA:        facts.HeadSHA,
		Checks:         checks,
		ReviewDecision: review,
		Mergeable:      mergeable,
	}
	pr.ReadyToMerge = sessionPullRequestReady(pr, &view.Lookup)
	view.PullRequest = pr
	return view
}

func sessionPullRequestReady(pr *session.PullRequest, lookup *session.PullRequestLookup) bool {
	return lookup.State == session.LookupOK && !lookup.Stale &&
		pr.State == session.PullRequestOpen && pr.Draft != nil && !*pr.Draft &&
		(pr.Checks.State == session.ChecksPassing || pr.Checks.State == session.ChecksNone) &&
		(pr.ReviewDecision == session.ReviewApproved || pr.ReviewDecision == session.ReviewNone) &&
		pr.Mergeable == session.MergeableYes
}

type sessionBranchAdapter struct{ runner worktree.GitRunner }

func (a sessionBranchAdapter) CurrentBranch(ctx context.Context, root string) (string, error) {
	head, _, err := a.runner.Run(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", nil
	} // Detached HEAD and non-repositories have no branch.
	branch := strings.TrimSpace(string(head))
	remote, known, err := worktree.RemoteDefaultBranch(ctx, worktree.ReadGitWith(a.runner, root))
	isDefault := branch == "main" || branch == "master"
	if err == nil && known {
		isDefault = branch == remote.Branch
	}
	if isDefault {
		return "", nil
	}
	return branch, nil
}

// RepositoryKeys resolves the current workspace origins for writes, so it waits for Git when the
// last answer is old. The caller applies profile ownership before it saves the identities.
func (a sessionPullRequestAdapter) RepositoryKeys(
	ctx context.Context,
	scope store.ReadScope,
	workspaceIDs []string,
) map[string]string {
	roots := a.workspaceRoots(ctx, scope, workspaceIDs, false)
	result := make(map[string]string, len(roots))
	for id, root := range roots {
		if key, err := a.linkRepository(ctx, id, root); err == nil {
			result[id] = key
		}
	}
	return result
}

// CatalogRepositories takes one root snapshot per read and answers with the last known facts, so a
// list does not wait for Git. A failed origin lookup cannot disable default-branch suppression for
// that workspace.
func (a sessionPullRequestAdapter) CatalogRepositories(
	ctx context.Context,
	scope store.ReadScope,
	workspaceIDs []string,
) (map[string]string, map[string][]string) {
	roots := a.workspaceRoots(ctx, scope, workspaceIDs, true)
	keys := a.displayRepositories(ctx, roots)
	defaults := make(map[string][]string, len(roots))
	for id, root := range roots {
		defaults[id] = a.service.DisplayDefaultBranchNames(ctx, id, root)
	}
	return keys, defaults
}

func (a sessionPullRequestAdapter) displayRepositories(ctx context.Context, roots map[string]string) map[string]string {
	a.service.PrepareDisplay(roots)
	result := make(map[string]string, len(roots))
	for id, root := range roots {
		key, lookupErr := a.service.DisplayRepoKey(ctx, id, root)
		if identity, err := repositoryIdentity(ctx, id, key, lookupErr); err == nil {
			result[id] = identity
		}
	}
	return result
}

// Catalog reads previously made two independent probes. Keep the second
// attempt for transient errors, never for a confirmed missing root.
func (a sessionPullRequestAdapter) workspaceRoots(
	ctx context.Context,
	scope store.ReadScope,
	workspaceIDs []string,
	retryTransient bool,
) map[string]string {
	if scope.Validate() != nil {
		return nil
	}
	if workspaceIDs == nil {
		workspaces, err := a.resolver.ListWorktreeWorkspaces(ctx)
		if err != nil && retryTransient && ctx.Err() == nil {
			workspaces, err = a.resolver.ListWorktreeWorkspaces(ctx)
		}
		if err != nil {
			return nil
		}
		roots := make(map[string]string, len(workspaces))
		for _, ws := range workspaces {
			if ws.ID != "" && ws.ID != workspaceaccess.UserSelector {
				roots[ws.ID] = ws.Root
			}
		}
		return roots
	}
	roots := make(map[string]string, len(workspaceIDs))
	for _, id := range workspaceIDs {
		if id == "" || id == workspaceaccess.UserSelector {
			continue
		}
		if _, ok := roots[id]; ok {
			continue
		}
		root, err := a.workspaceRoot(ctx, id)
		if err != nil && retryTransient && ctx.Err() == nil && !errors.Is(err, workspace.ErrWorkspaceRootMissing) {
			root, err = a.workspaceRoot(ctx, id)
		}
		if err == nil {
			roots[id] = root
		}
	}
	return roots
}

func (a sessionPullRequestAdapter) DefaultBranches(
	ctx context.Context,
	keys []session.BranchKey,
) map[session.BranchKey]bool {
	result := make(map[session.BranchKey]bool, len(keys))
	defaultsByWorkspace := make(map[string][]string)
	for _, key := range keys {
		names, ok := defaultsByWorkspace[key.WorkspaceID]
		if !ok {
			root, err := a.workspaceRoot(ctx, key.WorkspaceID)
			if err != nil {
				defaultsByWorkspace[key.WorkspaceID] = nil
				continue
			}
			names = a.service.DisplayDefaultBranchNames(ctx, key.WorkspaceID, root)
			defaultsByWorkspace[key.WorkspaceID] = names
		}
		if len(names) == 0 {
			continue
		}
		result[key] = slices.Contains(names, strings.TrimSpace(key.Branch))
	}
	return result
}

// Local identities are workspace-scoped and never passed to forge providers.
const localRepositoryPrefix = "local:"

// linkRepository resolves the current identity that a link is saved under.
func (a sessionPullRequestAdapter) linkRepository(ctx context.Context, workspaceID, root string) (string, error) {
	key, err := a.service.WorkspaceRepoKey(ctx, workspaceID, root)
	return repositoryIdentity(ctx, workspaceID, key, err)
}

// repositoryIdentity answers local only when git said there is no usable origin. A lookup that failed
// or timed out must not save a link under an identity the real origin would then refuse.
func repositoryIdentity(ctx context.Context, workspaceID, key string, err error) (string, error) {
	if err == nil && key != "" {
		return key, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if errors.Is(err, worktree.ErrOriginLookupFailed) || errors.Is(err, context.DeadlineExceeded) {
		return "", err
	}
	return localRepositoryPrefix + workspaceID, nil
}
