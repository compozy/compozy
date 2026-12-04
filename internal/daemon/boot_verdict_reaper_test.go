package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/session"
)

type verdictReaperTestManager struct {
	SessionManager
	infos []*session.Info
	calls []string
}

func (m *verdictReaperTestManager) StopWithCause(
	_ context.Context,
	id string,
	cause session.StopCause,
	detail string,
) error {
	m.calls = append(m.calls, "stop:"+id)
	if cause != session.CauseFailed || detail != "verdict session interrupted by daemon restart" {
		return errors.New("wrong stop cause")
	}
	if id == "failure" {
		return errors.New("stop failed")
	}
	for _, info := range m.infos {
		if info.ID == id {
			info.State = session.StateStopped
		}
	}
	return nil
}
func (m *verdictReaperTestManager) Archive(_ context.Context, workspace, id string) (*session.Info, error) {
	m.calls = append(m.calls, "archive:"+id)
	for _, info := range m.infos {
		if info.ID == id && info.WorkspaceID == workspace {
			info.ArchivedAt = new(time.Time)
			return info, nil
		}
	}
	return nil, errors.New("missing session")
}
func TestReapBootVerdictSessions(t *testing.T) {
	m := &verdictReaperTestManager{infos: []*session.Info{
		{ID: "failure", VerdictOnly: true, State: session.StateActive},
		{ID: "active", WorkspaceID: "ws", VerdictOnly: true, State: session.StateActive},
		{ID: "stopped", WorkspaceID: "ws", VerdictOnly: true, State: session.StateStopped},
		// Boot reconciliation stops an interrupted session through the shutdown path,
		// which persists a different detail than this sweep writes itself.
		{
			ID: "shutdown-stopped", WorkspaceID: "ws", VerdictOnly: true, State: session.StateStopped,
			StopDetail: shutdownRestartDetailForTest(),
		},
		// Persisted metadata keeps the detail and drops the cause, so this mirrors a
		// restart that stopped the session but could not archive it.
		{
			ID: "unarchived", WorkspaceID: "ws", VerdictOnly: true, State: session.StateStopped,
			StopDetail: verdictReaperStopDetail,
		},
		{
			ID:          "completed-judge",
			WorkspaceID: "ws",
			VerdictOnly: true,
			State:       session.StateStopped,
			StopDetail:  "loop judge completed",
		},
		// Boot reconciliation runs before this sweep and turns a verdict session
		// whose start never completed into a stopped session with the
		// "start did not complete" detail. Without that recognition the record
		// stays unarchived on every later boot.
		{
			ID: "start-incomplete", WorkspaceID: "ws", VerdictOnly: true, State: session.StateStopped,
			StopDetail: session.ResumeStopDetailStartIncomplete,
		},
		{ID: "other", State: session.StateActive},
		{ID: "terminal", VerdictOnly: true, State: "failed"},
	}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reapBootVerdictSessions(t.Context(), m, logger, m.infos)
	want := []string{
		"stop:failure", "stop:active", "archive:active", "archive:shutdown-stopped", "archive:unarchived",
		"archive:start-incomplete",
	}
	if !reflect.DeepEqual(m.calls, want) {
		t.Fatalf("calls = %v, want %v", m.calls, want)
	}
	// A failed stop is retried; successfully archived sessions are not touched again.
	m.calls = nil
	reapBootVerdictSessions(t.Context(), m, logger, m.infos)
	if !reflect.DeepEqual(m.calls, []string{"stop:failure"}) {
		t.Fatalf("second pass calls = %v", m.calls)
	}
}

// shutdownRestartDetailForTest reads the detail boot reconciliation persists for a
// session it stopped during a restart.
func shutdownRestartDetailForTest() string {
	_, detail := session.DaemonShutdownStopCause(true)
	return detail
}
