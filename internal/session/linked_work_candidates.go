package session

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type WorkCandidate struct {
	// Only the trusted reader can establish an origin rename. Never accept it from a client.
	CanonicalOrigin string `json:"-"`
	Repository      string `json:"repository"`
	HeadRepository  string `json:"head_repository,omitempty"`
	Branch          string `json:"branch"`
	PRNumber        int    `json:"pr_number,omitempty"`
	Title           string `json:"title,omitempty"`
	URL             string `json:"url,omitempty"`
	State           string `json:"state,omitempty"`
}
type WorkCandidates struct {
	Items               []WorkCandidate `json:"items"`
	HasMore             bool            `json:"has_more"`
	SupportsPRDiscovery bool            `json:"supports_pr_discovery"`
	// Repository names the session's project even when nothing matched the search.
	Repository string `json:"repository,omitempty"`
}
type WorkCandidateReader interface {
	WorkCandidates(context.Context, string, string, string, int, int) (WorkCandidates, error)
	WorkPR(context.Context, string, int) (WorkCandidate, error)
}

func (m *Manager) SessionWorkCandidates(
	ctx context.Context,
	id, query, kind string,
	page, limit int,
) (WorkCandidates, error) {
	info, err := m.Status(ctx, id)
	if err != nil {
		return WorkCandidates{}, err
	}
	if info == nil {
		return WorkCandidates{}, ErrSessionNotFound
	}
	m.mu.RLock()
	reader, ok := m.pullRequestReader.(WorkCandidateReader)
	m.mu.RUnlock()
	if !ok {
		return WorkCandidates{Items: []WorkCandidate{}}, nil
	}
	return reader.WorkCandidates(ctx, info.WorkspaceID, query, kind, max(1, page), min(100, max(1, limit)))
}
func (m *Manager) resolveWorkNumber(ctx context.Context, info *Info, link *store.SessionWorkLink) error {
	if link.PRNumber == 0 {
		return nil
	}
	if link.PRNumber < 0 {
		return ErrLinkedWorkInvalid
	}
	m.mu.RLock()
	reader, ok := m.pullRequestReader.(WorkCandidateReader)
	m.mu.RUnlock()
	if !ok {
		return errors.New("session: pull request discovery unavailable")
	}
	candidate, err := reader.WorkPR(ctx, info.WorkspaceID, link.PRNumber)
	if err != nil {
		return err
	}
	origin := cmp.Or(candidate.CanonicalOrigin, link.Repository)
	if candidate.HeadRepository != "" && candidate.HeadRepository != origin {
		return ErrLinkedWorkForkUnsupported
	}
	if candidate.Repository != link.Repository {
		return ErrLinkedWorkRepository
	}
	if err := ValidateWorkPR(origin, link.PRNumber, candidate.URL); err != nil {
		return err
	}
	if candidate.PRNumber != link.PRNumber || link.Branch != "" && link.Branch != candidate.Branch {
		return ErrLinkedWorkInvalid
	}
	link.Branch = candidate.Branch
	return nil
}

const (
	httpsScheme = "https"
	httpScheme  = "http"
)

var workCandidatePRPath = regexp.MustCompile(
	`^(.+?)/(?:-/)?(?:pull|pulls|merge_requests|pull-requests)/([0-9]+)(?:/.*)?$`,
)

// WorkCandidateNumber binds a pasted pull request URL to the project that owns the link.
func WorkCandidateNumber(query, repository string) (int, error) {
	query = strings.TrimSpace(query)
	if number, err := strconv.Atoi(strings.TrimPrefix(query, "#")); err == nil && number > 0 {
		return number, nil
	}
	return workURLNumber(query, repository)
}

func workURLNumber(query, repository string) (int, error) {
	parsed, err := url.Parse(query)
	if err != nil || (parsed.Scheme != httpsScheme && parsed.Scheme != httpScheme) {
		return 0, nil
	}
	match := workCandidatePRPath.FindStringSubmatch(parsed.Path)
	if match == nil {
		return 0, nil
	}
	parsed.Path, parsed.RawPath, parsed.RawQuery, parsed.Fragment = match[1], "", "", ""
	repo, err := worktree.NormalizeRepoKey(parsed.String())
	if err != nil || repo != repository {
		return 0, ErrLinkedWorkRepository
	}
	number, err := strconv.Atoi(match[2])
	if err != nil || number < 1 {
		return 0, ErrLinkedWorkInvalid
	}
	return number, nil
}

// ValidateWorkPR checks the base repository independently of the head branch.
// Other forges can return links outside the URL formats the picker understands.
func ValidateWorkPR(repository string, number int, rawURL string) error {
	resolved, err := workURLNumber(rawURL, repository)
	if err != nil {
		return err
	}
	if resolved == 0 && strings.HasPrefix(repository, "github.com/") {
		return ErrLinkedWorkRepository
	}
	if number <= 0 || resolved != 0 && resolved != number {
		return ErrLinkedWorkInvalid
	}
	return nil
}
