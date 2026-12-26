package github

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	compozysdk "github.com/compozy/compozy/sdk/go"
)

const issuesDescription = "Open issues created since the last check, with linked open pull requests."
const issuesParamsSchema = `{
 "type":"object",
 "properties":{
  "repo":{"type":"string","pattern":"^[\\w.-]+/[\\w.-]+$"},
  "labels":{"type":"array","items":{"type":"string"}},
  "exclude_labels":{"type":"array","items":{"type":"string"}},
  "assignee":{"type":"string","description":"GitHub login to match, or none for unassigned issues."},
  "exclude_assignee":{"type":"string","description":"Skip issues assigned to this GitHub login."},
  "backfill":{"type":"string"},
  "body_concurrency":{"type":"integer","minimum":1,"maximum":25,"default":4}
 },
 "additionalProperties":false
}`

var issueRepoPattern = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

type issuesParams struct {
	Repo            string   `json:"repo"`
	Labels          []string `json:"labels"`
	ExcludeLabels   []string `json:"exclude_labels"`
	Assignee        string   `json:"assignee"`
	ExcludeAssignee string   `json:"exclude_assignee"`
	Backfill        string   `json:"backfill"`
	BodyConcurrency int      `json:"body_concurrency"`
}
type issuesState struct {
	MaxNumber     int       `json:"max_number"`
	Cursor        string    `json:"cursor,omitempty"`
	BackfillSince time.Time `json:"backfill_since,omitzero"`
	Since         time.Time `json:"since,omitzero"`
	DrainStarted  time.Time `json:"drain_started,omitzero"`
	ScanFloor     *int      `json:"scan_floor,omitzero"`
	PageMax       int       `json:"page_max,omitzero"`
}

// A transferred issue can have a higher number than issues created later.
// Keep the pre-scan floor across pages. Only a partial page uses PageMax.
func (state *issuesState) startPage(serverDate time.Time) int {
	if state.ScanFloor == nil {
		state.ScanFloor = new(state.MaxNumber)
		// The snapshot can precede the response Date by up to the request deadline.
		// If GitHub omits Date, retain the previous filter for the entire scan.
		if state.Cursor == "" && state.DrainStarted.IsZero() && !serverDate.IsZero() {
			state.DrainStarted = serverDate.Add(-githubRequestLimit)
		}
	}
	return max(*state.ScanFloor, state.PageMax)
}

func (state *issuesState) consume(number int) {
	state.MaxNumber = max(state.MaxNumber, number)
	state.PageMax = max(state.PageMax, number)
}

func registerIssuesSource(extension *compozysdk.Extension, provider *Provider) error {
	return extension.HeartbeatSource("issues", compozysdk.HeartbeatSourceKind{
		Title: "New GitHub issues", Description: issuesDescription, ParamsSchema: []byte(issuesParamsSchema),
	}, provider.pollIssues)
}

func sourceError(code, message string) error {
	return compozysdk.NewRPCError(-32000, message, map[string]string{"code": code})
}

func (p *Provider) pollIssues(
	ctx context.Context,
	req compozysdk.HeartbeatSourceRequest,
) (compozysdk.HeartbeatSourceResult, error) {
	ctx = context.WithValue(ctx, forgeSourceKey{}, "heartbeat/issues")
	ctx, cancel := context.WithTimeout(ctx, githubRequestLimit)
	defer cancel()
	params, repo, err := resolveIssuesParams(ctx, req)
	if err != nil {
		return compozysdk.HeartbeatSourceResult{}, err
	}
	var state issuesState
	initial := len(req.State) == 0 || string(req.State) == "null"
	if !initial && (json.Unmarshal(req.State, &state) != nil || state.MaxNumber < 0) {
		return compozysdk.HeartbeatSourceResult{}, sourceError(
			"source_output_invalid",
			"invalid GitHub issue watermark",
		)
	}
	credential, err := p.sharedCredential(ctx)
	if err != nil {
		return compozysdk.HeartbeatSourceResult{}, err
	}
	if credential.token == "" {
		return compozysdk.HeartbeatSourceResult{}, sourceError(
			"source_credential_absent",
			"GitHub sign-in missing; run gh auth login or bind GITHUB_TOKEN",
		)
	}
	backfill, err := time.ParseDuration(params.Backfill)
	if params.Backfill == "" {
		backfill, err = 0, nil
	}
	if err != nil || backfill < 0 {
		return compozysdk.HeartbeatSourceResult{}, sourceError(
			"source_params_invalid",
			"backfill must be a non-negative duration such as 24h",
		)
	}
	if initial && backfill > 0 {
		now := req.Now
		if now.IsZero() {
			now = p.now()
		}
		state.BackfillSince = now.Add(-backfill)
	}
	issues, cursor, more, err := p.fetchIssues(ctx, repo, credential.token, &state, initial && backfill == 0)
	if err != nil {
		return compozysdk.HeartbeatSourceResult{}, issueSourceError(err)
	}
	if err := p.readIssueBodies(ctx, repo, credential.token, issues, params, req.Limits.MaxItems); err != nil {
		return compozysdk.HeartbeatSourceResult{}, issueSourceError(err)
	}
	result, err := issueBatch(issues, params, repo, state, req.Limits)
	if err != nil {
		return result, err
	}
	return finishIssuesPage(result, cursor, more)
}

func finishIssuesPage(
	result compozysdk.HeartbeatSourceResult,
	cursor string,
	more bool,
) (compozysdk.HeartbeatSourceResult, error) {
	var state issuesState
	var err error
	if err := json.Unmarshal(result.State, &state); err != nil {
		return result, err
	}
	if !result.More {
		state.PageMax = 0
		state.Cursor = ""
		if more {
			state.Cursor = cursor
		}
	}
	if !more && !result.More {
		state.BackfillSince = time.Time{}
		state.ScanFloor = nil
		if !state.DrainStarted.IsZero() {
			state.Since = state.DrainStarted
		}
		state.DrainStarted = time.Time{}
	}
	result.More = result.More || more
	result.State, err = json.Marshal(state)
	return result, err
}

func resolveIssuesParams(ctx context.Context, req compozysdk.HeartbeatSourceRequest) (issuesParams, repository, error) {
	params := issuesParams{BodyConcurrency: 4}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &params, json.RejectUnknownMembers(true)); err != nil {
			return params, repository{}, sourceError("source_params_invalid", "invalid GitHub issue parameters")
		}
	}
	// A page has at most 50 issues and each body request reads a pair.
	if params.BodyConcurrency < 1 || params.BodyConcurrency > 25 {
		return params, repository{}, sourceError("source_params_invalid", "body_concurrency must be between 1 and 25")
	}
	if params.Repo != "" {
		repo, ok := repositoryFromPath(params.Repo)
		if !ok || !issueRepoPattern.MatchString(params.Repo) {
			return params, repository{}, sourceError("source_params_invalid", "set with.repo to owner/repo")
		}
		return params, repo, nil
	}
	if req.Workspace.RootDir != "" {
		command := exec.CommandContext(ctx, "git", "remote", "get-url", "origin")
		command.Dir = req.Workspace.RootDir
		if output, err := command.Output(); err == nil {
			if repo, ok := parseRepository(strings.TrimSpace(string(output))); ok {
				return params, repo, nil
			}
		}
	}
	return params, repository{}, sourceError(
		"source_params_invalid",
		"GitHub origin unavailable; set with.repo to owner/repo",
	)
}

func issueSourceError(err error) error {
	switch githubErrorCause(err) {
	case "credential_expired":
		return sourceError(
			"source_credential_expired",
			"GitHub sign-in expired; run gh auth login or update GITHUB_TOKEN",
		)
	case "rate_limited":
		return sourceError("source_rate_limited", "GitHub rate limit reached; retry later")
	default:
		return err
	}
}

func issueBatch(
	issues []graphIssue,
	params issuesParams,
	repo repository,
	state issuesState,
	limits compozysdk.HeartbeatSourceLimits,
) (compozysdk.HeartbeatSourceResult, error) {
	slices.SortFunc(issues, func(a, b graphIssue) int { return a.Number - b.Number })
	result := compozysdk.HeartbeatSourceResult{Items: []compozysdk.HeartbeatSourceItem{}}
	budget := max(0, limits.MaxSummaryBytes)
	for _, issue := range issues {
		if !issueMatchesLabels(issue, params) || !issueMatchesAssignees(issue, params) {
			state.consume(issue.Number)
			continue
		}
		if len(result.Items) >= max(0, limits.MaxItems) {
			result.More = true
			break
		}
		excerpt := []rune(issue.Body)
		excerpt = excerpt[:min(400, len(excerpt))]
		summary := string(excerpt)
		summary = issueBoundBytes(summary, min(budget, 1024))
		budget -= len(summary)
		attributes, err := issueAttributes(issue, string(excerpt))
		if err != nil {
			return compozysdk.HeartbeatSourceResult{}, err
		}
		result.Items = append(result.Items, compozysdk.HeartbeatSourceItem{
			Key: fmt.Sprintf(
				"%s/%s#%d",
				repo.owner,
				repo.name,
				issue.Number,
			),
			Title:      string([]rune(issue.Title)[:min(200, utf8.RuneCountInString(issue.Title))]),
			Summary:    summary,
			URL:        issue.URL,
			Attributes: attributes,
		})
		state.consume(issue.Number)
	}
	var err error
	result.State, err = json.Marshal(state)
	return result, err
}

func issueMatchesLabels(issue graphIssue, params issuesParams) bool {
	labels := issue.labelNames()
	for _, label := range params.ExcludeLabels {
		if slices.ContainsFunc(labels, func(value string) bool { return strings.EqualFold(label, value) }) {
			return false
		}
	}
	for _, label := range params.Labels {
		if !slices.ContainsFunc(labels, func(value string) bool { return strings.EqualFold(label, value) }) {
			return false
		}
	}
	return true
}

func issueMatchesAssignees(issue graphIssue, params issuesParams) bool {
	assignees := issue.Assignees.Nodes
	matchesLogin := func(login string) bool {
		return slices.ContainsFunc(assignees, func(assignee struct{ Login string }) bool {
			return strings.EqualFold(assignee.Login, login)
		})
	}
	if params.ExcludeAssignee != "" && matchesLogin(params.ExcludeAssignee) {
		return false
	}
	if params.Assignee == "none" {
		return len(assignees) == 0
	}
	return params.Assignee == "" || matchesLogin(params.Assignee)
}

func issueBoundBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	text = text[:limit]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text
}

func issueAttributes(issue graphIssue, excerpt string) ([]byte, error) {
	labels, prs := issue.labelNames(), issue.linkedPRs()
	omitted := 0
	for {
		attrs := map[string]any{
			"number":          issue.Number,
			"author":          issueBoundBytes(issue.Author.Login, 200),
			"labels":          labels,
			"body_excerpt":    excerpt,
			"linked_open_prs": prs,
			"omitted":         omitted,
		}
		data, err := json.Marshal(attrs, json.Deterministic(true))
		if err != nil {
			return nil, fmt.Errorf("github issues: encode attributes: %w", err)
		}
		if len(data) <= 2048 {
			return data, nil
		}
		switch {
		case len(prs) > 0:
			prs = prs[:len(prs)-1]
			omitted++
		case len(labels) > 0:
			labels = labels[:len(labels)-1]
			omitted++
		default:
			excerpt = issueBoundBytes(excerpt, len(excerpt)/2)
		}
	}
}
