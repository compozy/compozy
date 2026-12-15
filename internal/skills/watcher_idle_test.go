package skills

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type failingOnceRefresher struct {
	failRemaining atomic.Int32
	calls         atomic.Int32
}

func (f *failingOnceRefresher) RefreshGlobal(context.Context) error {
	f.calls.Add(1)
	if f.failRemaining.Add(-1) >= 0 {
		return errors.New("transient refresh failure")
	}
	return nil
}

func TestWatcherIdleFastPathSidecarsMissingAgentRootsAndRetry(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	skillRoot := filepath.Join(base, "skills")
	missingSkillRoot := filepath.Join(base, "missing-skills")
	agentRoot := filepath.Join(base, "missing-agents")

	skillDir := filepath.Join(skillRoot, "alpha")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	skillBody := "---\nname: alpha\ndescription: alpha skill\n---\nbody\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillBody), 0o644); err != nil {
		t.Fatalf("WriteFile(SKILL.md) error = %v", err)
	}

	refresher := &failingOnceRefresher{}
	watcher := newWatcher(refresher, time.Second, []string{skillRoot, missingSkillRoot})
	watcher.SetAgentRootsProvider(func(context.Context) ([]string, error) {
		return []string{agentRoot}, nil
	})

	// Poll 1 initializes snapshots.
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(init) error = %v", err)
	}
	// Poll 2 exercises the idle fast path (including missing skill & agent roots).
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(idle) error = %v", err)
	}
	if got := refresher.calls.Load(); got != 0 {
		t.Fatalf("RefreshGlobal calls on idle = %d, want 0", got)
	}

	// Creating mcp.json sidecar while SKILL.md is unchanged must be detected!
	mcpPath := filepath.Join(skillDir, "mcp.json")
	if err := os.WriteFile(mcpPath, []byte(`{"mcpServers":{}}`), 0o644); err != nil {
		t.Fatalf("WriteFile(mcp.json) error = %v", err)
	}
	// Fail the first RefreshGlobal to prove fast path does not mask uncommitted retry!
	refresher.failRemaining.Store(1)
	if err := watcher.pollOnce(ctx); err == nil {
		t.Fatal("pollOnce(sidecar add with failing refresh) error = nil, want error")
	}
	if got := refresher.calls.Load(); got != 1 {
		t.Fatalf("RefreshGlobal calls after failed refresh = %d, want 1", got)
	}
	// Next poll must retry and succeed even though disk has not changed again.
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(retry) error = %v", err)
	}
	if got := refresher.calls.Load(); got != 2 {
		t.Fatalf("RefreshGlobal calls after retry = %d, want 2", got)
	}
	// Subsequent idle poll triggers no refresh.
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(idle post-retry) error = %v", err)
	}
	if got := refresher.calls.Load(); got != 2 {
		t.Fatalf("RefreshGlobal calls on idle post-retry = %d, want 2", got)
	}

	// Deleting mcp.json sidecar must be detected.
	if err := os.Remove(mcpPath); err != nil {
		t.Fatalf("Remove(mcp.json) error = %v", err)
	}
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(sidecar delete) error = %v", err)
	}
	if got := refresher.calls.Load(); got != 3 {
		t.Fatalf("RefreshGlobal calls after sidecar delete = %d, want 3", got)
	}

	// Creating an AGENT.md inside the previously missing agent root must be detected.
	agentDir := filepath.Join(agentRoot, "coder")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(agentDir) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "AGENT.md"), []byte("---\nname: coder\n---\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(AGENT.md) error = %v", err)
	}
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(agent created) error = %v", err)
	}
	if got := refresher.calls.Load(); got != 4 {
		t.Fatalf("RefreshGlobal calls after agent created = %d, want 4", got)
	}

	// Creating a SKILL.md inside the previously missing skill root must be detected.
	restoredSkillDir := filepath.Join(missingSkillRoot, "beta")
	if err := os.MkdirAll(restoredSkillDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(restoredSkillDir) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(restoredSkillDir, "SKILL.md"),
		[]byte("---\nname: beta\ndescription: beta\n---\n"),
		0o644,
	); err != nil {
		t.Fatalf("WriteFile(beta SKILL.md) error = %v", err)
	}
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(missing skill root populated) error = %v", err)
	}
	if got := refresher.calls.Load(); got != 5 {
		t.Fatalf("RefreshGlobal calls after missing skill root populated = %d, want 5", got)
	}
}
