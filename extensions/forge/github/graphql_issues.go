package github

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

const issuesQuery = `query($owner:String!,$name:String!,$after:String,$since:DateTime){
 repository(owner:$owner,name:$name){
 issues(states:OPEN,filterBy:{since:$since},orderBy:{field:CREATED_AT,direction:ASC},first:50,after:$after){
 nodes{__typename number title url createdAt author{login} labels(first:100){nodes{name}}
 assignees(first:10){nodes{login}}
 closedByPullRequestsReferences(first:5,includeClosedPrs:false){nodes{number title url state}}
 timelineItems(first:10,itemTypes:[CROSS_REFERENCED_EVENT]){nodes{
 ... on CrossReferencedEvent{source{__typename ... on PullRequest{number title url state}}}}}}
 pageInfo{hasNextPage endCursor}}}}`

type issuePull struct {
	Typename string `json:"__typename"`
	Number   int
	Title    string
	URL      string
	State    string
}
type graphIssue struct {
	Typename                       string `json:"__typename"`
	Number                         int
	Title                          string
	Body                           string
	URL                            string
	CreatedAt                      time.Time
	Author                         struct{ Login string }
	Labels                         struct{ Nodes []struct{ Name string } }
	Assignees                      struct{ Nodes []struct{ Login string } }
	ClosedByPullRequestsReferences struct{ Nodes []issuePull }
	TimelineItems                  struct{ Nodes []struct{ Source issuePull } }
}
type graphIssuesPage struct {
	serverDate time.Time
	Nodes      []graphIssue
	PageInfo   struct {
		HasNextPage bool
		EndCursor   string
	}
}
type linkedIssuePR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Closes bool   `json:"closes"`
}

func (i graphIssue) labelNames() []string {
	names := make([]string, 0, len(i.Labels.Nodes))
	for _, label := range i.Labels.Nodes {
		names = append(names, label.Name)
	}
	return names
}
func (i graphIssue) linkedPRs() []linkedIssuePR {
	result := []linkedIssuePR{}
	seen := map[string]bool{}
	appendPR := func(pr issuePull, closes bool) {
		if pr.State != graphStateOpen || pr.URL == "" || seen[pr.URL] {
			return
		}
		seen[pr.URL] = true
		result = append(result, linkedIssuePR{Number: pr.Number, Title: pr.Title, URL: pr.URL, Closes: closes})
	}
	for _, pr := range i.ClosedByPullRequestsReferences.Nodes {
		appendPR(pr, true)
	}
	for _, event := range i.TimelineItems.Nodes {
		if event.Source.Typename == "PullRequest" {
			appendPR(event.Source, false)
		}
	}
	return result
}

func (p *Provider) fetchIssues(
	ctx context.Context,
	repo repository,
	token string,
	state *issuesState,
	baseline bool,
) ([]graphIssue, string, bool, error) {
	after := state.Cursor
	var cursor *string
	if after != "" {
		cursor = new(after)
	}
	query := issuesQuery
	if baseline {
		query = strings.Replace(query, "direction:ASC", "direction:DESC", 1)
	}
	variables := graphPageVariables(repo, cursor)
	since := state.Since
	if !state.BackfillSince.IsZero() {
		since = state.BackfillSince
	}
	if !since.IsZero() {
		variables["since"] = since.UTC().Format(time.RFC3339)
	}
	response, err := p.graphRequest(ctx, token, query, variables)
	if err != nil {
		return nil, "", false, err
	}
	page := response.Data.Repository.Issues
	if page == nil {
		return nil, "", false, errors.New("github issues: missing issue collection")
	}
	if !baseline && page.PageInfo.HasNextPage && (page.PageInfo.EndCursor == "" || page.PageInfo.EndCursor == after) {
		return nil, "", false, errors.New("github issues: pagination did not advance")
	}
	issues := page.newIssues(state, baseline)
	return issues, page.PageInfo.EndCursor, !baseline && page.PageInfo.HasNextPage, nil
}

func (page *graphIssuesPage) newIssues(state *issuesState, baseline bool) []graphIssue {
	watermark := state.startPage(page.serverDate)
	var issues []graphIssue
	for _, issue := range page.Nodes {
		if issue.Typename != "Issue" || issue.Number <= watermark {
			continue
		}
		if baseline || issue.CreatedAt.Before(state.BackfillSince) {
			state.MaxNumber = max(state.MaxNumber, issue.Number)
			continue
		}
		issues = append(issues, issue)
	}
	return issues
}

// A list of fifty bodies can exceed the response budget. Fetch only the issues
// selected for this batch, two at a time, independently of the list cursor.
const issueBodiesQuery = `query($owner:String!,$name:String!,$first:Int!,$second:Int!,$pair:Boolean!){
 repository(owner:$owner,name:$name){
 first:issue(number:$first){number body}
 second:issue(number:$second) @include(if:$pair){number body}}}`

func (p *Provider) readIssueBodies(
	ctx context.Context,
	repo repository,
	token string,
	issues []graphIssue,
	params issuesParams,
	limit int,
) error {
	slices.SortFunc(issues, func(a, b graphIssue) int { return cmp.Compare(a.Number, b.Number) })
	var pending []*graphIssue
	for i := range issues {
		issue := &issues[i]
		if limit <= 0 {
			break
		}
		if !issueMatchesLabels(*issue, params) || !issueMatchesAssignees(*issue, params) {
			continue
		}
		limit--
		if issue.Body == "" {
			pending = append(pending, issue)
		}
	}
	// The list and all body reads share one deadline. Each pair owns distinct issue records.
	group, batchCtx := errgroup.WithContext(ctx)
	group.SetLimit(params.BodyConcurrency)
	for batch := range slices.Chunk(pending, 2) {
		group.Go(func() error {
			if err := batchCtx.Err(); err != nil {
				return issueBodyError(batch, err)
			}
			variables := graphRepositoryVariables(repo)
			variables["first"] = batch[0].Number
			variables["second"] = batch[len(batch)-1].Number
			variables["pair"] = len(batch) == 2
			response, err := p.graphRequest(batchCtx, token, issueBodiesQuery, variables)
			if err != nil {
				return issueBodyError(batch, err)
			}
			rows := []*graphIssue{response.Data.Repository.First, response.Data.Repository.Second}
			for i, item := range batch {
				if rows[i] == nil || rows[i].Number != item.Number {
					return fmt.Errorf("github issues: missing requested issue #%d", item.Number)
				}
				item.Body = rows[i].Body
			}
			return nil
		})
	}
	return group.Wait()
}

func issueBodyError(batch []*graphIssue, err error) error {
	if len(batch) == 1 {
		return fmt.Errorf("github issues: read body for #%d: %w", batch[0].Number, err)
	}
	return fmt.Errorf("github issues: read bodies for #%d and #%d: %w", batch[0].Number, batch[1].Number, err)
}
