//go:build integration

package github

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/heartbeat/source"
)

// IT-011
func TestIssueTemplateReader(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should preserve both issues and their filter fields when one issue closes after the read",
		func(t *testing.T) {
			t.Parallel()
			read := func(state string, issues ...map[string]any) source.Result {
				t.Helper()
				provider := issueTestProvider(t, issues, http.StatusOK)
				batch, err := provider.pollIssues(t.Context(), issueRequest(state, `{"repo":"compozy/compozy"}`))
				if err != nil {
					t.Fatal(err)
				}
				wire, err := json.Marshal(batch)
				if err != nil {
					t.Fatal(err)
				}
				var result source.Result
				if err := json.Unmarshal(wire, &result); err != nil {
					t.Fatal(err)
				}
				limits := source.Limits{MaxItems: 20, MaxOutputBytes: 262144, MaxStateBytes: 16384}
				if err := source.ValidateResult(result, limits); err != nil {
					t.Fatal(err)
				}
				return result
			}
			baseline := read("", issueFixture(20))
			if len(baseline.Items) != 0 {
				t.Fatalf("baseline=%+v", baseline)
			}
			one, two := issueFixture(21), issueFixture(22)
			two["labels"] = map[string]any{"nodes": []any{map[string]string{"name": "docs"}}}
			batch := read(string(baseline.State), two, one, issueFixture(20))
			if len(batch.Items) != 2 || batch.More {
				t.Fatalf("read=%+v", batch)
			}
			pending, err := json.Marshal(batch)
			if err != nil {
				t.Fatal(err)
			}
			// A new provider sees only the first issue. The saved batch must still supply the second.
			fresh := read(string(baseline.State), one)
			if len(fresh.Items) != 1 || fresh.Items[0].Key != batch.Items[0].Key {
				t.Fatalf("new read=%+v", fresh)
			}
			var resumed source.Result
			if err := json.Unmarshal(pending, &resumed); err != nil || len(resumed.Items) != 2 {
				t.Fatalf("pending=%+v err=%v", resumed, err)
			}
			for i, expected := range []string{"bug", "docs"} {
				item := resumed.Items[i]
				var attrs struct {
					Number int      `json:"number"`
					Author string   `json:"author"`
					Labels []string `json:"labels"`
				}
				if err := json.Unmarshal(item.Attributes, &attrs); err != nil {
					t.Fatal(err)
				}
				want := issueFixture(21 + i)
				if attrs.Number != 21+i || attrs.Author != "pedro" || !slices.Equal(attrs.Labels, []string{expected}) ||
					item.Title != want["title"] || item.URL != want["url"] || item.Key != batch.Items[i].Key {
					t.Fatalf("issue %d=%+v attrs=%+v", i, item, attrs)
				}
			}
			if next := read(string(resumed.State), one); len(next.Items) != 0 {
				t.Fatalf("duplicate read=%+v", next)
			}
		},
	)
}
