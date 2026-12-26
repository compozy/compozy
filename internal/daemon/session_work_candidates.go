package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	c "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

type forgeDiscoveryRuntime interface {
	ForgeCapabilities(context.Context, []string) (c.ForgeCapabilitiesResponse, error)
	ForgeSearchPRs(context.Context, c.ForgePRSearchRequest) (c.ForgePRSearchResponse, error)
	ForgeReadPR(context.Context, c.ForgePRReadRequest) (c.ForgePRCandidate, error)
}

func (a sessionPullRequestAdapter) candidateRepository(ctx context.Context, workspaceID string) (string, error) {
	root, err := a.workspaceRoot(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	return a.linkRepository(ctx, workspaceID, root)
}

const (
	sessionGitHubPrefix   = "github.com/"
	sessionGitHubProvider = "github"
)

// A stored session link identifies a PR by project origin and number. Only
// branch status and worktree operations can select a different base on a fork.
func sessionLinkRemotes(origin string) []string {
	return []string{"https://" + origin + ".git"}
}

// A confirmed rename retains the original project key. GitHub reports a head
// owner when a configured parent supplied the base, which is a different project.
func canonicalSessionOrigin(project string, caps c.ForgeCapabilitiesResponse) string {
	if !strings.HasPrefix(project, sessionGitHubPrefix) || !caps.Available || !caps.Served ||
		caps.Provider != sessionGitHubProvider || caps.HeadOwner != "" || caps.BaseRepository == "" {
		return ""
	}
	key, err := worktree.NormalizeRepoKey(caps.ServedRemote)
	if err != nil || key == project || !strings.EqualFold(key, sessionGitHubPrefix+caps.BaseRepository) {
		return ""
	}
	return key
}

// Capture rename evidence with the successful observation. A failed or expired
// capability lookup cannot authorize a different URL for an earlier observation.
func observedSessionOrigin(
	ctx context.Context,
	runtime extensionpkg.ForgeRuntime,
	request worktree.ForgeStatusRequest,
	response c.ForgeStatusResponse,
) (string, error) {
	if !request.OriginOnly || response.PRNumber == nil {
		return "", nil
	}
	if len(request.RemoteURLs) != 1 {
		return "", session.ErrLinkedWorkRepository
	}
	project, err := worktree.NormalizeRepoKey(request.RemoteURLs[0])
	if err != nil {
		return "", err
	}
	if err := session.ValidateWorkPR(project, *response.PRNumber, response.PRURL); err == nil {
		return "", nil
	}
	cache, ok := runtime.(interface {
		CachedForgeOrigin(context.Context, string) (c.ForgeCapabilitiesResponse, bool)
	})
	if !ok || response.Provider != sessionGitHubProvider {
		return "", session.ErrLinkedWorkRepository
	}
	caps, ok := cache.CachedForgeOrigin(ctx, request.RemoteURLs[0])
	canonical := canonicalSessionOrigin(project, caps)
	if !ok || canonical == "" || session.ValidateWorkPR(canonical, *response.PRNumber, response.PRURL) != nil {
		return "", session.ErrLinkedWorkRepository
	}
	return canonical, nil
}

type sessionPRTarget struct {
	project   string
	canonical string
}

func (a sessionPullRequestAdapter) WorkPR(
	ctx context.Context,
	workspaceID string,
	number int,
) (session.WorkCandidate, error) {
	repo, err := a.candidateRepository(ctx, workspaceID)
	if err != nil {
		return session.WorkCandidate{}, err
	}
	if number <= 0 || strings.HasPrefix(repo, localRepositoryPrefix) {
		return session.WorkCandidate{}, session.ErrLinkedWorkInvalid
	}
	if a.runtime == nil {
		return session.WorkCandidate{}, errors.New("forge discovery unavailable")
	}
	runtime, ok := a.runtime().(forgeDiscoveryRuntime)
	if !ok {
		return session.WorkCandidate{}, errors.New("forge discovery unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, extensionpkg.ForgeDiscoveryTimeout)
	defer cancel()
	caps, err := runtime.ForgeCapabilities(ctx, sessionLinkRemotes(repo))
	if err != nil {
		return session.WorkCandidate{}, err
	}
	target := sessionPRTarget{project: repo, canonical: canonicalSessionOrigin(repo, caps)}
	return readWorkPR(ctx, runtime, target, number)
}

func readWorkPR(
	ctx context.Context,
	runtime forgeDiscoveryRuntime,
	target sessionPRTarget,
	number int,
) (session.WorkCandidate, error) {
	pr, err := runtime.ForgeReadPR(ctx, c.ForgePRReadRequest{
		RemoteURLs: sessionLinkRemotes(target.project), Number: number,
	})
	if err != nil {
		return session.WorkCandidate{}, err
	}
	if pr.Number != number {
		return session.WorkCandidate{}, session.ErrLinkedWorkInvalid
	}
	return target.candidate(pr)
}

func (target sessionPRTarget) candidate(pr c.ForgePRCandidate) (session.WorkCandidate, error) {
	if err := session.ValidateWorkPR(cmp.Or(target.canonical, target.project), pr.Number, pr.URL); err != nil {
		return session.WorkCandidate{}, err
	}
	return session.WorkCandidate{
		Repository:      target.project,
		CanonicalOrigin: target.canonical,
		HeadRepository:  pr.HeadRepository,
		Branch:          pr.Branch,
		PRNumber:        pr.Number,
		Title:           pr.Title,
		URL:             pr.URL,
		State:           pr.State,
	}, nil
}

func (a sessionPullRequestAdapter) sessionDiscovery(
	ctx context.Context, repo string,
) (forgeDiscoveryRuntime, c.ForgeCapabilitiesResponse) {
	if a.runtime == nil || strings.HasPrefix(repo, localRepositoryPrefix) {
		return nil, c.ForgeCapabilitiesResponse{}
	}
	runtime, ok := a.runtime().(forgeDiscoveryRuntime)
	if !ok {
		return nil, c.ForgeCapabilitiesResponse{}
	}
	caps, err := runtime.ForgeCapabilities(ctx, sessionLinkRemotes(repo))
	if err != nil {
		return nil, c.ForgeCapabilitiesResponse{}
	}
	return runtime, caps
}

func (a sessionPullRequestAdapter) WorkCandidates(
	ctx context.Context,
	workspaceID, query, kind string,
	page, limit int,
) (session.WorkCandidates, error) {
	result := session.WorkCandidates{Items: []session.WorkCandidate{}}
	if kind != "" && kind != "branches" && kind != "pull_requests" {
		return result, fmt.Errorf("%w: candidate kind %q", session.ErrLinkedWorkInvalid, kind)
	}
	repo, err := a.candidateRepository(ctx, workspaceID)
	if err != nil {
		return result, err
	}
	result.Repository = repo
	runtime, caps := a.sessionDiscovery(ctx, repo)
	target := sessionPRTarget{project: repo, canonical: canonicalSessionOrigin(repo, caps)}
	number, err := session.WorkCandidateNumber(query, repo)
	if errors.Is(err, session.ErrLinkedWorkRepository) && target.canonical != "" {
		number, err = session.WorkCandidateNumber(query, target.canonical)
	}
	if err != nil {
		return result, err
	}
	if runtime != nil && caps.Available && caps.SupportsPRDiscovery && kind != "branches" {
		return searchWorkPRs(ctx, runtime, target, number, c.ForgePRSearchRequest{
			RemoteURLs: sessionLinkRemotes(repo), Query: query, Page: page, Limit: limit,
		})
	}
	// Enumerate local refs once; substring filtering must cross branch path separators.
	root, err := a.workspaceRoot(ctx, workspaceID)
	if err != nil {
		return result, err
	}
	if strings.ContainsAny(query, "\x00\r\n") {
		return result, errors.New("invalid branch search")
	}
	runner := a.runner
	output, _, err := runner.Run(
		ctx,
		root,
		"for-each-ref",
		"--format=%(refname:short)",
		"refs/heads/",
	)
	if err != nil {
		return result, err
	}
	branches := []string{}
	for branch := range strings.FieldsSeq(string(output)) {
		if strings.Contains(strings.ToLower(branch), strings.ToLower(query)) {
			branches = append(branches, branch)
		}
	}
	// `page` comes from the caller: compare by division so a huge value can't overflow the product.
	start := len(branches)
	if page-1 <= len(branches)/limit {
		start = min((page-1)*limit, len(branches))
	}
	end := min(start+limit, len(branches))
	for _, branch := range branches[start:end] {
		result.Items = append(result.Items, session.WorkCandidate{Repository: repo, Branch: branch})
	}
	result.HasMore = len(branches) > end
	return result, nil
}

func searchWorkPRs(
	ctx context.Context, runtime forgeDiscoveryRuntime, target sessionPRTarget,
	number int, request c.ForgePRSearchRequest,
) (session.WorkCandidates, error) {
	result := session.WorkCandidates{
		Items:               []session.WorkCandidate{},
		SupportsPRDiscovery: true,
		Repository:          target.project,
	}
	if number > 0 && request.Page == 1 {
		candidate, readErr := readWorkPR(ctx, runtime, target, number)
		if errors.Is(readErr, session.ErrLinkedWorkRepository) || errors.Is(readErr, session.ErrLinkedWorkInvalid) {
			return result, readErr
		}
		// Providers do not share a not-found error; normal search remains the fallback.
		if readErr == nil && candidate.Branch != "" {
			result.Items = append(result.Items, candidate)
		}
	}
	response, err := runtime.ForgeSearchPRs(ctx, request)
	if err != nil {
		if len(result.Items) > 0 {
			return result, nil
		}
		return result, err
	}
	for _, pr := range response.Items {
		if number > 0 && pr.Number == number &&
			(request.Page > 1 || len(result.Items) > 0 && result.Items[0].PRNumber == number) {
			continue
		}
		candidate, err := target.candidate(pr)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, candidate)
	}
	result.HasMore = response.HasMore
	return result, nil
}
