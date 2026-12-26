package github

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

const issuesQuery = `query($owner:String!,$name:String!,$after:String,$since:DateTime){
 repository(owner:$owner,name:$name){
 latest:issues(states:OPEN,orderBy:{field:CREATED_AT,direction:DESC},first:1){nodes{number}}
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
	Nodes    []graphIssue
	PageInfo struct {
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
	state issuesState,
	initial bool,
	backfill time.Duration,
	now time.Time,
) ([]graphIssue, int, string, bool, error) {
	watermark, after := state.MaxNumber, state.Cursor
	var cursor *string
	if after != "" {
		cursor = new(after)
	}
	query := issuesQuery
	if initial && backfill == 0 {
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
		return nil, watermark, "", false, err
	}
	page := response.Data.Repository.Issues
	if page == nil {
		return nil, watermark, "", false, errors.New("github issues: missing issue collection")
	}
	issues, baseline := page.newIssues(watermark, initial, backfill, now)
	if initial && backfill == 0 {
		return issues, baseline, "", false, nil
	}
	if page.PageInfo.HasNextPage && (page.PageInfo.EndCursor == "" || page.PageInfo.EndCursor == after) {
		return nil, baseline, "", false, errors.New("github issues: pagination did not advance")
	}
	more := page.PageInfo.HasNextPage
	if latest := response.Data.Repository.Latest; latest != nil && len(latest.Nodes) > 0 {
		highest := baseline
		for i := range issues {
			highest = max(highest, issues[i].Number)
		}
		more = more && latest.Nodes[0].Number > highest
	}
	return issues, baseline, page.PageInfo.EndCursor, more, nil
}

func (page *graphIssuesPage) newIssues(
	watermark int, initial bool, backfill time.Duration, now time.Time,
) ([]graphIssue, int) {
	var issues []graphIssue
	baseline := watermark
	for _, issue := range page.Nodes {
		if issue.Typename != "Issue" {
			continue
		}
		if initial && backfill == 0 {
			baseline = max(baseline, issue.Number)
			continue
		}
		if issue.Number <= watermark {
			continue
		}
		if initial && issue.CreatedAt.Before(now.Add(-backfill)) {
			baseline = max(baseline, issue.Number)
			continue
		}
		issues = append(issues, issue)
	}
	return issues, baseline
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
	group.SetLimit(4)
	for batch := range slices.Chunk(pending, 2) {
		group.Go(func() error {
			if err := batchCtx.Err(); err != nil {
				return err
			}
			variables := graphRepositoryVariables(repo)
			variables["first"] = batch[0].Number
			variables["second"] = batch[len(batch)-1].Number
			variables["pair"] = len(batch) == 2
			response, err := p.graphRequest(batchCtx, token, issueBodiesQuery, variables)
			if err != nil {
				return err
			}
			rows := []*graphIssue{response.Data.Repository.First, response.Data.Repository.Second}
			for i, item := range batch {
				if rows[i] == nil || rows[i].Number != item.Number {
					return errors.New("github issues: missing requested issue")
				}
				item.Body = rows[i].Body
			}
			return nil
		})
	}
	return group.Wait()
}
