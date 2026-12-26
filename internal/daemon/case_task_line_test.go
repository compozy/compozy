package daemon

import (
	"context"
	"log/slog"
	"testing"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// caseLineRegistry answers whether one session can call the conclude tool.
type caseLineRegistry struct {
	toolspkg.Registry
	callable bool
	err      error
}

func (r caseLineRegistry) Get(context.Context, toolspkg.Scope, toolspkg.ToolID) (toolspkg.ToolView, error) {
	return toolspkg.ToolView{Decision: toolspkg.EffectiveToolDecision{Callable: r.callable}}, r.err
}

// Invariant: only a task of a case names the conclude tool, and only to a session that can call it [IT-046].
func TestCaseTaskLine(t *testing.T) {
	t.Parallel()
	db := openDaemonTestGlobalDB(t)
	seedNativeCases(t, db, 1)
	if _, err := db.DB().ExecContext(t.Context(),
		`UPDATE case_attempts SET subagent_id='sub-case' WHERE id='case-own-attempt-000'`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, subagent string
		registry       caseLineRegistry
		want           string
	}{
		{"Should give the line to a child of a case", "sub-case", caseLineRegistry{callable: true}, cases.ConcludeLine},
		{"Should give no line outside a case", "sub-other", caseLineRegistry{callable: true}, ""},
		{"Should give no line when the tool is denied", "sub-case", caseLineRegistry{}, ""},
		{"Should give no line when the tool is hidden", "sub-case", caseLineRegistry{err: toolspkg.ErrToolNotFound}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			state := &bootState{
				logger: slog.New(slog.DiscardHandler), registry: db,
				sessions: nativeTestSessionManager("ws-own"), toolRegistry: test.registry,
			}
			child := "sess-reader"
			line := subagentCaseLine(
				state,
			)(
				t.Context(),
				&store.SessionSubagent{ID: test.subagent, ChildSessionID: &child},
			)
			if line != test.want {
				t.Fatalf("line = %q, want %q", line, test.want)
			}
		})
	}
}
