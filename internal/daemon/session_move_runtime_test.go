package daemon

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
)

func TestSessionMoveWriters(t *testing.T) {
	t.Parallel()

	t.Run("Should include a retained child terminal only in the source checkout and owner scope", func(t *testing.T) {
		t.Parallel()
		info := &session.Info{ID: "root", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "topic"}
		now := time.Now()
		children := []store.SessionInfo{
			{ID: "child", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "topic", ArchivedAt: &now},
			{ID: "other", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "independent"},
		}
		process := func(id, profile, workspace string) sessionprocess.Process {
			return sessionprocess.Process{
				Owner: sessionprocess.Owner{SessionID: id, ProfileID: profile, WorkspaceID: workspace},
			}
		}
		terminal := process("child", "personal", "project")
		terminal.TerminalID, terminal.PID, terminal.StartedAt = "term-1", 17, now
		writers := sessionMoveWriters(info, children, []sessionprocess.Process{
			process("root", "personal", "project"), terminal,
			process("other", "personal", "project"), process("unrelated", "personal", "project"),
			process("child", "personal", "elsewhere"), process("child", "office", "project"),
		})
		if len(writers) != 2 || writers[0].OwnerSessionID != info.ID || writers[1].OwnerSessionID != "child" ||
			writers[1].Kind != "terminal" || writers[1].ID != terminal.TerminalID ||
			writers[1].PID != terminal.PID || !writers[1].StartedAt.Equal(now) {
			t.Fatalf("unexpected move writers: %+v", writers)
		}
	})
}
