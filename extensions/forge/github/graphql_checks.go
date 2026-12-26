package github

import (
	"context"
	"errors"
	"slices"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
)

// workflowChecksQuery also names the workflow run of each check. It is a separate query because a token can read
// checks and have no access to workflow runs.
const workflowChecksQuery = `query($owner:String!,$name:String!,$oid:GitObjectID!,$after:String){
 repository(owner:$owner,name:$name){object(oid:$oid){... on Commit{oid statusCheckRollup{
 contexts(first:100,after:$after){totalCount nodes{
 ... on CheckRun{name conclusion status checkSuite{workflowRun{event runNumber workflow{id}}}}
 ... on StatusContext{context state}} pageInfo{hasNextPage endCursor}}}}}}}`

type graphCheckNode struct {
	Name, Conclusion, Status, Context, State string
	CheckSuite                               *struct{ WorkflowRun *graphWorkflowRun }
}

type graphWorkflowRun struct {
	Event     string
	RunNumber int
	Workflow  struct{ ID string }
}

type graphWorkflowKey struct{ workflow, event string }

// pullRequestRun returns the workflow run that a pull request event started. Other runs, and checks without a
// workflow, give nil.
func (n *graphCheckNode) pullRequestRun() (graphWorkflowKey, *graphWorkflowRun) {
	if n.CheckSuite == nil || n.CheckSuite.WorkflowRun == nil {
		return graphWorkflowKey{}, nil
	}
	run := n.CheckSuite.WorkflowRun
	if run.Workflow.ID == "" || (run.Event != "pull_request" && run.Event != "pull_request_target") {
		return graphWorkflowKey{}, nil
	}
	return graphWorkflowKey{workflow: run.Workflow.ID, event: run.Event}, run
}

// withoutSupersededChecks leaves out each canceled check whose workflow has a newer run for the same event.
// GitHub keeps the checks of both runs on one commit.
func withoutSupersededChecks(nodes []graphCheckNode) []graphCheckNode {
	newest := make(map[graphWorkflowKey]int)
	for i := range nodes {
		if key, run := nodes[i].pullRequestRun(); run != nil {
			newest[key] = max(newest[key], run.RunNumber)
		}
	}
	current := make([]graphCheckNode, 0, len(nodes))
	for i := range nodes {
		key, run := nodes[i].pullRequestRun()
		if run != nil && nodes[i].Conclusion == graphCheckCancelled && run.RunNumber < newest[key] {
			continue
		}
		current = append(current, nodes[i])
	}
	return current
}

// currentGraphChecks counts the checks again without the superseded ones. It returns nil when it cannot read the
// workflow run of every check, and the caller then keeps the counts of GitHub.
func (p *Provider) currentGraphChecks(
	ctx context.Context,
	repo repository,
	head, token string,
	counted *graphContexts,
) (*extensioncontract.ForgeChecks, error) {
	nodes, err := p.readWorkflowChecks(ctx, repo, head, token)
	if err != nil {
		// A limit or a credential failure applies to the whole read. Every other failure leaves the counts valid.
		if !graphOptionalQueryUnsupported(err) && githubErrorCause(err) != "" {
			return nil, err
		}
		return nil, nil
	}
	// The page limit stopped the read, or the checks changed after the count.
	if len(nodes) != counted.TotalCount {
		return nil, nil
	}
	current := *counted
	current.Nodes = withoutSupersededChecks(nodes)
	current.TotalCount = len(current.Nodes)
	current.CheckRunCountsByState = slices.Clone(counted.CheckRunCountsByState)
	superseded := len(nodes) - len(current.Nodes)
	for i := range current.CheckRunCountsByState {
		count := &current.CheckRunCountsByState[i]
		if count.State != graphCheckCancelled {
			continue
		}
		if count.Count < superseded {
			return nil, nil
		}
		count.Count -= superseded
	}
	checks := aggregateGraphChecks(current)
	appendFailedNames(checks, current)
	return checks, nil
}

func (p *Provider) readWorkflowChecks(
	ctx context.Context,
	repo repository,
	head, token string,
) ([]graphCheckNode, error) {
	var nodes []graphCheckNode
	var cursor *string
	for range maxCheckPages {
		contexts, err := p.readCheckPage(ctx, repo, head, token, workflowChecksQuery, cursor)
		if err != nil || contexts == nil {
			return nodes, err
		}
		nodes = append(nodes, contexts.Nodes...)
		if !contexts.PageInfo.HasNextPage || contexts.PageInfo.EndCursor == "" {
			break
		}
		cursor = &contexts.PageInfo.EndCursor
	}
	return nodes, nil
}

// readCheckPage returns nil when the head has no check.
func (p *Provider) readCheckPage(
	ctx context.Context,
	repo repository,
	head, token, query string,
	cursor *string,
) (*graphContexts, error) {
	variables := graphPageVariables(repo, cursor)
	variables["oid"] = head
	result, err := p.graphRequest(ctx, token, query, variables)
	if err != nil {
		return nil, err
	}
	object := result.Data.Repository.Object
	if object == nil || object.OID != head {
		return nil, errors.New("github forge: checks head mismatch")
	}
	if object.StatusCheckRollup == nil {
		return nil, nil
	}
	return &object.StatusCheckRollup.Contexts, nil
}

func hasCanceledChecks(contexts *graphContexts) bool {
	return slices.ContainsFunc(contexts.CheckRunCountsByState, func(count graphCount) bool {
		return count.State == graphCheckCancelled && count.Count > 0
	})
}
