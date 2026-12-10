package daemon

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/testutil"
)

func TestRefreshActionProgressTreatsOrphanedSessionAsTerminal(t *testing.T) {
	t.Parallel()

	sessions := &fakeSessionManager{infos: []*session.Info{
		{ID: "sess-live", State: session.StateActive},
		{ID: "sess-orphan", State: session.StateOrphaned},
	}}
	runtime := &loopActionRuntime{sessions: sessions, now: time.Now}

	live := newLoopActionUsageState(time.Now, nil)
	live.ReportActionSessionBound("sess-live")
	evidence, err := runtime.refreshActionProgress(testutil.Context(t), live)
	if err != nil || !evidence {
		t.Fatalf("refreshActionProgress(live) = %v, %v, want evidence without error", evidence, err)
	}

	orphan := newLoopActionUsageState(time.Now, nil)
	orphan.ReportActionSessionBound("sess-orphan")
	evidence, err = runtime.refreshActionProgress(testutil.Context(t), orphan)
	if err != nil {
		t.Fatalf("refreshActionProgress(orphaned) error = %v", err)
	}
	if evidence {
		t.Fatal("refreshActionProgress(orphaned) reported progress; a residual row must not keep the Loop node alive")
	}
}
