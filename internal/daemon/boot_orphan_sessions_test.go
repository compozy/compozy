package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type sweepRecordingSessionManager struct {
	*fakeSessionManager
	result session.OrphanedSessionSweepResult
	err    error
	calls  int
}

func (s *sweepRecordingSessionManager) SweepOrphanedSessions(
	context.Context,
) (session.OrphanedSessionSweepResult, error) {
	s.calls++
	return s.result, s.err
}

func TestBootOrphanedSessionsNeverFailsBootForSweepErrors(t *testing.T) {
	t.Parallel()

	manager := &sweepRecordingSessionManager{
		fakeSessionManager: &fakeSessionManager{},
		result: session.OrphanedSessionSweepResult{
			Removed:        []string{"sess-remove"},
			RetainedBudget: []string{"sess-budget"},
		},
		err: errors.New("sweep warehouse offline"),
	}
	state := &bootState{
		sessions: manager,
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := (&Daemon{}).bootOrphanedSessions(t.Context(), state); err != nil {
		t.Fatalf("bootOrphanedSessions() error = %v, want isolated warning", err)
	}
	if manager.calls != 1 {
		t.Fatalf("sweep calls = %d, want 1", manager.calls)
	}
}

type corruptingSessionDatabaseUpgrader struct{}

func (corruptingSessionDatabaseUpgrader) UpgradeSessionDatabase(context.Context, string) error {
	return &store.SQLiteCorruptionError{Path: "/sessions/sess-corrupt/events.db",
		Cause: errors.New("store: session database corruption confirmed by integrity check: malformed (11)")}
}

func TestUpgradeBootSessionDatabaseIsolatesCorruption(t *testing.T) {
	t.Parallel()

	state := &bootState{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	outcome, err := upgradeBootSessionDatabase(t.Context(), state, corruptingSessionDatabaseUpgrader{},
		&session.Info{ID: "sess-corrupt", WorkspaceID: "ws-corrupt"})
	if err != nil {
		t.Fatalf("upgradeBootSessionDatabase() error = %v, want isolated corruption", err)
	}
	if outcome != bootSessionUpgradeRefused {
		t.Fatalf("outcome = %v, want %v", outcome, bootSessionUpgradeRefused)
	}
}
