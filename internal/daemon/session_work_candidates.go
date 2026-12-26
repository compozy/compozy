package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	c "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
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

// A stored session link identifies a PR by project origin and number. Only
// branch status and worktree operations can select a different base on a fork.
func sessionLinkRemotes(origin string) []string {
	return []string{"https://" + origin + ".git"}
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
	if number <= 0 || strings.HasPrefix(repo, "local:") {
		return session.WorkCandidate{}, session.ErrLinkedWorkInvalid
	}
	if a.runtime == nil {
		return session.WorkCandidate{}, errors.New("forge discovery unavailable")
	}
	runtime, ok := a.runtime().(forgeDiscoveryRuntime)
	if !ok {
		return session.WorkCandidate{}, errors.New("forge discovery unavailable")
	}
	return readWorkPR(ctx, runtime, repo, number)
}

func readWorkPR(
	ctx context.Context,
	runtime forgeDiscoveryRuntime,
	repo string,
	number int,
) (session.WorkCandidate, error) {
	pr, err := runtime.ForgeReadPR(ctx, c.ForgePRReadRequest{RemoteURLs: sessionLinkRemotes(repo), Number: number})
	if err != nil {
		return session.WorkCandidate{}, err
	}
	if pr.Number != number {
		return session.WorkCandidate{}, session.ErrLinkedWorkInvalid
	}
	return linkedPRCandidate(repo, pr)
}

func linkedPRCandidate(repo string, pr c.ForgePRCandidate) (session.WorkCandidate, error) {
	if err := session.ValidateWorkPR(repo, pr.Number, pr.URL); err != nil {
		return session.WorkCandidate{}, err
	}
	return session.WorkCandidate{
		Repository:     repo,
		HeadRepository: pr.HeadRepository,
		Branch:         pr.Branch,
		PRNumber:       pr.Number,
		Title:          pr.Title,
		URL:            pr.URL,
		State:          pr.State,
	}, nil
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
	number, err := session.WorkCandidateNumber(query, repo)
	if err != nil {
		return result, err
	}
	if a.runtime != nil && !strings.HasPrefix(repo, "local:") {
		if runtime, ok := a.runtime().(forgeDiscoveryRuntime); ok {
			remotes := sessionLinkRemotes(repo)
			capabilities, err := runtime.ForgeCapabilities(ctx, remotes)
			if err == nil && capabilities.Available && capabilities.SupportsPRDiscovery && kind != "branches" {
				return searchWorkPRs(ctx, runtime, repo, number, c.ForgePRSearchRequest{
					RemoteURLs: remotes, Query: query, Page: page, Limit: limit,
				})
			}
		}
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
	ctx context.Context, runtime forgeDiscoveryRuntime, repo string,
	number int, request c.ForgePRSearchRequest,
) (session.WorkCandidates, error) {
	result := session.WorkCandidates{
		Items:               []session.WorkCandidate{},
		SupportsPRDiscovery: true,
		Repository:          repo,
	}
	if number > 0 && request.Page == 1 {
		candidate, readErr := readWorkPR(ctx, runtime, repo, number)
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
		candidate, err := linkedPRCandidate(repo, pr)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, candidate)
	}
	result.HasMore = response.HasMore
	return result, nil
}
