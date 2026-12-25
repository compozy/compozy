package skills

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// Invariant: a marketplace skill keeps the idle check of all roots, and a change of its payload refreshes the registry.
// Owner: skills watcher; canonical suite: idle watcher.
func TestWatcherChecksMarketplacePayloadsWhenIdle(t *testing.T) {
	t.Run("Should keep the idle check with a marketplace skill", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		base := t.TempDir()
		roots := []string{filepath.Join(base, "installed"), filepath.Join(base, "local")}
		for _, root := range roots {
			skillDir := filepath.Join(root, "alpha")
			if err := os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			body := []byte("---\nname: alpha\ndescription: alpha skill\n---\nbody\n")
			if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		installed := filepath.Join(roots[0], "alpha")
		if err := WriteSidecar(installed, testProvenance()); err != nil {
			t.Fatal(err)
		}
		payload := filepath.Join(installed, "scripts", "run.sh")
		if err := os.WriteFile(payload, []byte("echo one\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		refresher := &failingOnceRefresher{}
		watcher := newWatcher(refresher, time.Second, roots)
		if err := watcher.pollOnce(ctx); err != nil {
			t.Fatalf("pollOnce(init) error = %v", err)
		}
		if unchanged, err := watcher.allRootsUnchanged(ctx, watcher.roots, nil); err != nil || !unchanged {
			t.Fatalf("allRootsUnchanged() = %t, %v, want an idle check without a full snapshot", unchanged, err)
		}

		if err := os.WriteFile(payload, []byte("echo two, longer\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := watcher.pollOnce(ctx); err != nil {
			t.Fatalf("pollOnce(payload change) error = %v", err)
		}
		if err := watcher.pollOnce(ctx); err != nil {
			t.Fatalf("pollOnce(idle) error = %v", err)
		}
		if got := refresher.calls.Load(); got != 1 {
			t.Fatalf("RefreshGlobal calls = %d, want 1 for one payload change", got)
		}
	})
}

func TestWatcherPartialScanFailureDoesNotMaskRootChange(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 000 does not deny reads for root or on Windows")
	}
	ctx := t.Context()
	base := t.TempDir()
	rootA := filepath.Join(base, "a-skills")
	rootB := filepath.Join(base, "b-agents")
	skillADir := filepath.Join(rootA, "alpha")
	agentBDir := filepath.Join(rootB, "beta")
	if err := os.MkdirAll(skillADir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(agentBDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillAPath := filepath.Join(skillADir, "SKILL.md")
	if err := os.WriteFile(skillAPath, []byte("---\nname: alpha\ndescription: v1\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(agentBDir, "AGENT.md"),
		[]byte("---\nname: beta\n---\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	refresher := &failingOnceRefresher{}
	watcher := newWatcher(refresher, time.Second, []string{rootA})
	watcher.SetAgentRootsProvider(func(context.Context) ([]string, error) {
		return []string{rootB}, nil
	})
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(init) error = %v", err)
	}

	// Mutate root A while making agent root B temporarily unreadable.
	if err := os.WriteFile(skillAPath, []byte("---\nname: alpha\ndescription: v2-updated\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(agentBDir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(agentBDir, 0o755) })
	if _, err := os.ReadDir(agentBDir); err == nil {
		t.Skip("filesystem allows reading mode-000 directory")
	}

	err := watcher.pollOnce(ctx)
	if err == nil || !strings.Contains(err.Error(), rootB) {
		t.Fatalf("pollOnce(with unreadable rootB) error = %v, want error mentioning %q", err, rootB)
	}
	if got := refresher.calls.Load(); got != 0 {
		t.Fatalf("RefreshGlobal calls on failed partial scan = %d, want 0", got)
	}

	// Restore root B without touching root A again; the next poll must still detect root A's change.
	if err := os.Chmod(agentBDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := watcher.pollOnce(ctx); err != nil {
		t.Fatalf("pollOnce(after recovery) error = %v", err)
	}
	if got := refresher.calls.Load(); got != 1 {
		t.Fatalf("RefreshGlobal calls after recovery = %d, want 1", got)
	}
}
