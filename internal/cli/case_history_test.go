package cli

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"reflect"
	"testing"

	"github.com/compozy/compozy/internal/cases"
)

type caseHistoryCommandClient struct {
	*stubClient
	query url.Values
	id    string
}

var _ caseHistoryClient = (*caseHistoryCommandClient)(nil)

func (c *caseHistoryCommandClient) GetCaseAttempts(
	_ context.Context,
	id string,
	q url.Values,
) (cases.AttemptsPage, error) {
	c.id, c.query = id, q
	return cases.AttemptsPage{Attempts: []cases.Attempt{{ID: "selected"}}, Total: 128, NextCursor: "next"}, nil
}
func (c *caseHistoryCommandClient) GetCaseEvents(_ context.Context, id string, q url.Values) (cases.EventsPage, error) {
	c.id, c.query = id, q
	return cases.EventsPage{Events: []cases.Event{{ID: "event", Kind: "failed"}}, Total: 1, TotalUnfiltered: 9}, nil
}

// Invariant: CLI preserves selected attempts, repeated kinds and page metadata.
// Owner: CLI adapter; suite: TestCaseCommands.
func TestCaseHistoryCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should forward selected attempt pagination unchanged", func(t *testing.T) {
		t.Parallel()
		client := &caseHistoryCommandClient{stubClient: &stubClient{}}
		withWorkspaceResolution(client.stubClient)
		out, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"case",
			"attempts",
			"case-example",
			"--step",
			"step",
			"--attempt",
			"selected",
			"--limit",
			"20",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var page cases.AttemptsPage
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total != 128 || page.NextCursor != "next" || client.query.Get("attempt_id") != "selected" ||
			client.query.Get("step_id") != "step" {
			t.Fatalf("page=%+v query=%v", page, client.query)
		}
	})
	t.Run("Should forward repeated event kinds and newest page", func(t *testing.T) {
		t.Parallel()
		client := &caseHistoryCommandClient{stubClient: &stubClient{}}
		withWorkspaceResolution(client.stubClient)
		out, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"case",
			"events",
			"case-example",
			"--kind",
			"failed",
			"--kind",
			"retried",
			"--from",
			"end",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var page cases.EventsPage
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			t.Fatal(err)
		}
		if page.TotalUnfiltered != 9 || client.query.Get("from") != "end" ||
			!reflect.DeepEqual(client.query["kind"], []string{"failed", "retried"}) {
			t.Fatalf("page=%+v query=%v", page, client.query)
		}
	})
}
