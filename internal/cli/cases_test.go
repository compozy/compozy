package cli

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/cases"
)

type caseCommandClient struct {
	*stubClient
	scope url.Values
	list  func(url.Values) (cases.Page, error)
	get   func(string, string) (cases.Case, error)
}

func (c *caseCommandClient) ListCases(ctx context.Context, q url.Values) (cases.Page, error) {
	c.scope = profileQueryValues(ctx, nil)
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
			if actual := q.Get("q"); actual != "ISSUE-42" {
				t.Fatalf("q.Get(\"q\") = %#v, want %#v", actual, "ISSUE-42")
			}
			if actual := q["state"]; !reflect.DeepEqual(actual, []string{"failed", "stalled"}) {
				t.Fatalf("q[\"state\"] = %#v, want %#v", actual, []string{"failed", "stalled"})
			}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		var page cases.Page
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			t.Fatalf("json.Unmarshal error = %v, want nil", err)
		}
		if actual := page.Total; actual != 1 {
			t.Fatalf("page.Total = %#v, want %#v", actual, 1)
		}
		if actual := page.NoWorkTotal; actual != 3 {
			t.Fatalf("page.NoWorkTotal = %#v, want %#v", actual, 3)
		}
		if actual := page.BackfillPending; !actual {
			t.Fatalf("page.BackfillPending = %v, want true", actual)
		}
	})
	for name, tc := range map[string]struct {
		args  []string
		scope url.Values
		want  string
	}{
		"Should read the selected profile": {
			args: []string{"--profile", "marketing"}, scope: url.Values{"profile": {"marketing"}},
			want: "case-example\tFailed\t",
		},
		"Should filter by several workspaces in the default profile": {
			args: []string{"--workspace", "first", "--workspace", "second"}, scope: url.Values{"profile": {"default"}},
			want: "case-example\tFailed\t",
		},
		"Should read every profile and name the owner of each case": {
			args: []string{"--all-profiles"}, scope: url.Values{"all_profiles": {"true"}},
			want: "case-example\tmarketing\tFailed\t",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := &caseCommandClient{
				stubClient: &stubClient{listProfilesFn: caseProfiles},
				list: func(url.Values) (cases.Page, error) {
					return cases.Page{Total: 1, Cases: []cases.Summary{{
						ID: "case-example", State: "failed", Worked: true, Owner: cases.Owner{ProfileName: "marketing"},
					}}}, nil
				},
			}
			withWorkspaceResolution(client.stubClient)
			out, _, err := executeRootCommand(
				t, newWorkspaceTestDeps(t, client), append([]string{"case", "list"}, tc.args...)...,
			)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(client.scope, tc.scope) || !strings.Contains(out, tc.want) {
				t.Fatalf("scope=%v out=%q, want scope %v and %q", client.scope, out, tc.scope, tc.want)
			}
		})
	}
	t.Run("Should forward a selected attempt without changing the case payload", func(t *testing.T) {
		t.Parallel()
		client := &caseCommandClient{stubClient: &stubClient{}, get: func(id, selected string) (cases.Case, error) {
			if actual := id; actual != "case-example" {
				t.Fatalf("id = %#v, want %#v", actual, "case-example")
			}
			if actual := selected; actual != "attempt-example" {
				t.Fatalf("selected = %#v, want %#v", actual, "attempt-example")
			}
			return cases.Case{ID: id, Steps: []cases.Step{}}, nil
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		var value cases.Case
		if err := json.Unmarshal([]byte(out), &value); err != nil {
			t.Fatalf("json.Unmarshal error = %v, want nil", err)
		}
		if actual := value.ID; actual != "case-example" {
			t.Fatalf("value.ID = %#v, want %#v", actual, "case-example")
		}
	})
}
