package cli

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cases"
)

// caseProfiles is what the scoped case commands resolve a name against.
func caseProfiles(context.Context) ([]contract.Profile, error) {
	return []contract.Profile{
		{ID: "profile-default", Name: "default", State: "active"},
		{ID: "profile-marketing", Name: "marketing", State: "active"},
	}, nil
}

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

type caseOutcomeCommandClient struct {
	*stubClient
	profile   string
	request   cases.OutcomeRequest
	withdrawn string
}

var _ caseOutcomeClient = (*caseOutcomeCommandClient)(nil)

func (c *caseOutcomeCommandClient) StateCaseOutcome(
	ctx context.Context,
	_ string,
	request cases.OutcomeRequest,
) (cases.StatedResult, error) {
	c.profile = profileQueryValues(ctx, nil).Get(profileFlagName)
	c.request = request
	return cases.StatedResult{
		Created: true,
		Outcome: &cases.Outcome{Kind: request.Kind, StatedBy: "operator"},
		Case:    cases.CaseState{ID: "case-example", State: "resolved", WorkingSessions: 2},
	}, nil
}

func (c *caseOutcomeCommandClient) WithdrawCaseOutcome(
	_ context.Context,
	id string,
) (cases.WithdrawnResult, error) {
	c.withdrawn = id
	return cases.WithdrawnResult{
		Withdrawn: true,
		Outcome:   &cases.Outcome{Kind: "resolved"},
		Case:      cases.CaseState{ID: id, State: "in_progress"},
	}, nil
}

// Invariant: the CLI sends one operator statement or one withdrawal and says who stated it [IT-040].
// Owner: CLI adapter; suite: TestCaseCommands.
func TestCaseConcludeCommand(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, args ...string) (*caseOutcomeCommandClient, string, error) {
		t.Helper()
		client := &caseOutcomeCommandClient{stubClient: &stubClient{listProfilesFn: caseProfiles}}
		withWorkspaceResolution(client.stubClient)
		out, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			append([]string{"case", "conclude", "case-example"}, args...)...)
		return client, out, err
	}
	t.Run("Should state a result and warn about live work", func(t *testing.T) {
		t.Parallel()
		client, out, err := run(t, "--as", "resolved", "--note", "Confirmed")
		if err != nil {
			t.Fatal(err)
		}
		if client.request.Kind != "resolved" || client.request.Note != "Confirmed" ||
			!strings.Contains(out, "Resolved. Stated by you.") || !strings.Contains(out, "Sessions still working: 2") {
			t.Fatalf("request=%+v out=%q", client.request, out)
		}
	})
	t.Run("Should state the result in the selected profile", func(t *testing.T) {
		t.Parallel()
		client, _, err := run(t, "--as", "resolved", "--profile", "marketing")
		if err != nil {
			t.Fatal(err)
		}
		if client.profile != "marketing" {
			t.Fatalf("profile = %q, want marketing", client.profile)
		}
	})
	t.Run("Should withdraw the statement", func(t *testing.T) {
		t.Parallel()
		client, out, err := run(t, "--withdraw")
		if err != nil {
			t.Fatal(err)
		}
		if client.withdrawn != "case-example" || !strings.Contains(out, "Withdrawn: Resolved.") {
			t.Fatalf("withdrawn=%q out=%q", client.withdrawn, out)
		}
	})
	t.Run("Should refuse both or neither of the two actions", func(t *testing.T) {
		t.Parallel()
		if _, _, err := run(t); err == nil {
			t.Fatal("err = nil, want a usage error")
		}
		if _, _, err := run(t, "--as", "resolved", "--withdraw"); err == nil {
			t.Fatal("err = nil, want a usage error")
		}
	})
}
