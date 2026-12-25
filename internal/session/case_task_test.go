package session

import (
	"context"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

// Invariant: only a task of a case is told about the tool, before its text.
// Owner: subagent admission; suite: TestSubagentCaseLine.
func TestSubagentCaseLine(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, line, want string }{
		{"Should put the line before a task of a case", "[case line]", "[case line]\n\n"},
		{"Should leave any other task unchanged", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			service := &subagentService{}
			WithSubagentCaseLine(func(context.Context, *store.SessionSubagent) string { return test.line })(service)
			row := &store.SessionSubagent{ID: "delegate"}
			got := service.firstPrompt(t.Context(), row, "Investigate")
			if got != test.want+subagentFirstPrompt(row, "Investigate") || !strings.HasSuffix(got, "Investigate") {
				t.Fatalf("prompt = %q", got)
			}
		})
	}
}
