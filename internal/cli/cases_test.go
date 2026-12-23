package cli

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"testing"

	"github.com/compozy/compozy/internal/cases"
	"github.com/stretchr/testify/require"
)

type caseCommandClient struct {
	*stubClient
	list func(url.Values) (cases.Page, error)
	get  func(string, string) (cases.Case, error)
}

func (c *caseCommandClient) ListCases(_ context.Context, q url.Values) (cases.Page, error) {
	return c.list(q)
}
func (c *caseCommandClient) GetCase(_ context.Context, id, selected string) (cases.Case, error) {
	return c.get(id, selected)
}

func TestCaseCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve repeated filters and return the complete JSON envelope", func(t *testing.T) {
		t.Parallel()
		client := &caseCommandClient{stubClient: &stubClient{}, list: func(q url.Values) (cases.Page, error) {
			require.Equal(t, "ISSUE-42", q.Get("q"))
			require.Equal(t, []string{"failed", "stalled"}, q["state"])
			return cases.Page{
				Cases:           []cases.Summary{{ID: "case-example", State: "failed"}},
				Total:           1,
				NoWorkTotal:     3,
				BackfillPending: true,
			}, nil
		}}
		withWorkspaceResolution(client.stubClient)
		out, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"case",
			"list",
			"--search",
			"ISSUE-42",
			"--state",
			"failed",
			"--state",
			"stalled",
			"-o",
			"json",
		)
		require.NoError(t, err)
		var page cases.Page
		require.NoError(t, json.Unmarshal([]byte(out), &page))
		require.Equal(t, 1, page.Total)
		require.Equal(t, 3, page.NoWorkTotal)
		require.True(t, page.BackfillPending)
	})
	t.Run("Should forward a selected attempt without changing the case payload", func(t *testing.T) {
		t.Parallel()
		client := &caseCommandClient{stubClient: &stubClient{}, get: func(id, selected string) (cases.Case, error) {
			require.Equal(t, "case-example", id)
			require.Equal(t, "attempt-example", selected)
			return cases.Case{Summary: cases.Summary{ID: id}, Steps: []cases.Step{}}, nil
		}}
		withWorkspaceResolution(client.stubClient)
		out, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"case",
			"show",
			"case-example",
			"--attempt",
			"attempt-example",
			"-o",
			"json",
		)
		require.NoError(t, err)
		var value cases.Case
		require.NoError(t, json.Unmarshal([]byte(out), &value))
		require.Equal(t, "case-example", value.ID)
	})
}
