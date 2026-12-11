package daemon

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/testutil"
)

func TestRefreshActionProgressTreatsOrphanedSessionAsTerminal(t *testing.T) {
	t.Parallel()

	// Invariant: a residual catalog row has no process and no runtime, so it
	// cannot keep the Loop node alive. Owner: daemon loop liveness; canonical
	// suite: loop action liveness.
	for _, testCase := range []struct {
		name         string
		sessionID    string
		wantEvidence bool
	}{
		{name: "Should report progress for a live session", sessionID: "sess-live", wantEvidence: true},
		{name: "Should report no progress for an orphaned session", sessionID: "sess-orphan"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			sessions := &fakeSessionManager{infos: []*session.Info{
				{ID: "sess-live", State: session.StateActive},
				{ID: "sess-orphan", State: session.StateOrphaned},
			}}
			runtime := &loopActionRuntime{sessions: sessions, now: time.Now}

			usage := newLoopActionUsageState(time.Now, nil)
			usage.ReportActionSessionBound(testCase.sessionID)
			evidence, err := runtime.refreshActionProgress(testutil.Context(t), usage)
			if err != nil {
				t.Fatalf("refreshActionProgress(%s) error = %v", testCase.sessionID, err)
			}
			if evidence != testCase.wantEvidence {
				t.Fatalf("refreshActionProgress(%s) = %v, want %v", testCase.sessionID, evidence, testCase.wantEvidence)
			}
		})
	}
}
