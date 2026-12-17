package session

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func newCheckpointHarness(t *testing.T) (*harness, *Session, string) {
	t.Helper()
	db, err := openSessionTestGlobalDB(t.Context(), filepath.Join(t.TempDir(), store.GlobalDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	h := newHarness(t, WithSessionCheckpoints(CheckpointDependencies{
		Config: config.DefaultSessionCheckpointsConfig(), History: db, Recovery: db,
		LiveProcesses: func(context.Context) (sessionprocess.Snapshot, error) {
			return sessionprocess.Snapshot{Supported: true}, nil
		},
	}))
	checkpointGit(t, h.workspace, "init", "--quiet")
	checkpointWrite(t, h.workspace, "tracked.txt", "initial\n")
	checkpointGit(t, h.workspace, "add", "tracked.txt")
	checkpointGit(t, h.workspace, "-c", "user.name=Checkpoint", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "initial")
	return h, createSession(t, h), h.workspace
}

func checkpointWrite(t *testing.T, root, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkpointGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q failed: %v: %s", args, err, output)
	}
	return string(output)
}
