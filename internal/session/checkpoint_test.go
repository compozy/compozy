package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func newCheckpointHarness(t *testing.T, extra ...Option) (*harness, *Session, string) {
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
	opts := []Option{
		WithTranscriptEpochStore(newFakeTranscriptEpochStore()),
		WithSessionCheckpoints(CheckpointDependencies{
			Config: config.DefaultSessionCheckpointsConfig(), History: db, Recovery: db,
			LiveProcesses: emptyCheckoutProcesses,
		}),
	}
	h := newHarness(t, append(opts, extra...)...)
	initIsolationCheckout(t, h.workspace)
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

func checkpointPrompts(t *testing.T, h *harness, id string, prompts ...string) {
	t.Helper()
	for _, text := range prompts {
		output, err := h.manager.Prompt(t.Context(), id, text)
		if err != nil {
			t.Fatalf("prompt %q: %v", text, err)
		}
		collectEvents(t, output)
		requireTurnRecord(t, h.manager, id)
	}
}

// requireTurnRecord joins the snapshot that follows the end of a turn.
func requireTurnRecord(t *testing.T, m *Manager, id string) {
	t.Helper()
	if err := m.awaitTurnRecord(t.Context(), id); err != nil {
		t.Fatal(err)
	}
}

func checkpointPage(t *testing.T, m *Manager, id string, want int) CheckpointsResult {
	t.Helper()
	page, err := m.ListCheckpoints(t.Context(), id, ListCheckpointsOptions{})
	if err != nil || len(page.Checkpoints) != want {
		t.Fatalf("list checkpoints = %+v, %v, want %d", page, err, want)
	}
	return page
}

func checkpointPreviewFor(t *testing.T, m *Manager, id, mid string) RewindPreview {
	t.Helper()
	p, err := m.PreviewRewind(t.Context(), id, PreviewRewindOptions{MessageID: mid})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func checkpointRequest(p RewindPreview, key string) ConversationRewindOptions {
	return ConversationRewindOptions{
		MessageID:           p.TargetMessageID,
		IdempotencyKey:      key,
		ExpectedEpoch:       p.TranscriptEpoch,
		ExpectedGeneration:  p.Generation,
		ExpectedMaxSequence: p.MaxSequence,
	}
}

func checkpointRestoreRequest(p RewindPreview, key string) ConversationRewindOptions {
	req := checkpointRequest(p, key)
	req.RestoreFiles = true
	req.ExpectedRestorePlanDigest = p.RestorePlanDigest
	return req
}

func stopCheckpointHarness(t *testing.T, h *harness, id string) {
	t.Helper()
	t.Cleanup(func() {
		if _, ok := h.manager.Get(id); ok {
			reportSessionStop(t, h, id)
		}
	})
}

func requireCheckpointFile(t *testing.T, root, name, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, name))
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q, %v, want %q", name, got, err, want)
	}
}
