package daemon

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

	"github.com/compozy/compozy/internal/filesnap"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type stubLoopWatcherPublisher struct {
	failNext atomic.Bool
	syncs    atomic.Int32
}

func (p *stubLoopWatcherPublisher) Sync(context.Context) error {
	p.syncs.Add(1)
	if p.failNext.Swap(false) {
		return errors.New("transient loop sync failure")
	}
	return nil
}

func TestWorkspaceLoopWatcherRootsSkipsArchivedAndMissingWorkspaces(t *testing.T) {
	t.Parallel()

	home := testHomePaths(t)
	activeRoot := t.TempDir()
	archivedRoot := t.TempDir()
	missingRoot := filepath.Join(t.TempDir(), "missing-workspace")
	archivedAt := time.Unix(1_700_000_000, 0).UTC()

	registry := stubHookWorkspaceRegistry{
		workspaces: []workspacepkg.Workspace{
			{ID: "ws_active", Name: "active", RootDir: activeRoot},
			{ID: "ws_archived", Name: "archived", RootDir: archivedRoot, ArchivedAt: &archivedAt},
			{ID: "ws_missing", Name: "missing", RootDir: missingRoot},
		},
	}

	provider := workspaceLoopWatcherRoots(home, registry)
	roots, err := provider(t.Context())
	if err != nil {
		t.Fatalf("workspaceLoopWatcherRoots() error = %v", err)
	}
	if len(roots) != 1 || !strings.HasPrefix(roots[0], activeRoot) {
		t.Fatalf("roots = %v, want only activeRoot loops dir under %q", roots, activeRoot)
	}
}

func TestLoopWatcherIdleFastPathAndTransitions(t *testing.T) {
	t.Parallel()

	loopsDir := filepath.Join(t.TempDir(), ".compozy", "loops")
	pub := &stubLoopWatcherPublisher{}
	w := &loopWatcher{
		interval:   time.Second,
		roots:      normalizeLoopWatcherRoots([]string{loopsDir}),
		publisher:  pub,
		logger:     discardLogger(),
		snapshots:  map[string]filesnap.Snapshot{},
		rootStates: map[string]*loopWatcherRootState{},
	}

	// Initial poll with missing loops dir + idle poll should not trigger Sync.
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(init) error = %v", err)
	}
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(idle missing) error = %v", err)
	}
	if got := pub.syncs.Load(); got != 0 {
		t.Fatalf("Sync calls on idle = %d, want 0", got)
	}

	// Creating a loop definition triggers Sync; transient failure must retry on next poll.
	loopFile := filepath.Join(loopsDir, "nightly", "loop.yaml")
	if err := os.MkdirAll(filepath.Dir(loopFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(loopFile, []byte("name: nightly\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pub.failNext.Store(true)
	if err := w.pollOnce(t.Context()); err == nil {
		t.Fatal("pollOnce(create with transient failure) error = nil, want error")
	}
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(retry) error = %v", err)
	}
	if got := pub.syncs.Load(); got != 2 {
		t.Fatalf("Sync calls after retry = %d, want 2", got)
	}

	// Subsequent idle poll stays cached and does not trigger Sync.
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(idle populated) error = %v", err)
	}
	if got := pub.syncs.Load(); got != 2 {
		t.Fatalf("Sync calls after idle populated = %d, want 2", got)
	}

	// Deleting the loop definition triggers Sync.
	if err := os.Remove(loopFile); err != nil {
		t.Fatal(err)
	}
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(delete) error = %v", err)
	}
	if got := pub.syncs.Load(); got != 3 {
		t.Fatalf("Sync calls after delete = %d, want 3", got)
	}
}

func TestLoopWatcherPartialScanFailureDoesNotMaskRootChange(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 000 does not deny reads for root or on Windows")
	}

	base := t.TempDir()
	rootA := filepath.Join(base, "a", ".compozy", "loops")
	rootB := filepath.Join(base, "b", ".compozy", "loops")
	fileA := filepath.Join(rootA, "nightly", "loop.yaml")
	dirB := filepath.Join(rootB, "daily")
	if err := os.MkdirAll(filepath.Dir(fileA), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileA, []byte("name: nightly\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "loop.yaml"), []byte("name: daily\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	pub := &stubLoopWatcherPublisher{}
	w := &loopWatcher{
		interval:   time.Second,
		roots:      normalizeLoopWatcherRoots([]string{rootA, rootB}),
		publisher:  pub,
		logger:     discardLogger(),
		snapshots:  map[string]filesnap.Snapshot{},
		rootStates: map[string]*loopWatcherRootState{},
	}
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(init) error = %v", err)
	}

	if err := os.WriteFile(fileA, []byte("name: nightly-v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dirB, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dirB, 0o755) })

	if err := w.pollOnce(t.Context()); err == nil {
		t.Fatal("pollOnce(with unreadable rootB) error = nil, want error")
	}
	if got := pub.syncs.Load(); got != 0 {
		t.Fatalf("Sync calls on failed partial scan = %d, want 0", got)
	}
	// A folder that stays unreadable must not stop the reload of the other projects.
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(rootB still unreadable) error = %v, want the other root to reload", err)
	}
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(idle with unreadable rootB) error = %v", err)
	}
	if got := pub.syncs.Load(); got != 1 {
		t.Fatalf("Sync calls with an unreadable root = %d, want 1", got)
	}

	if err := os.Chmod(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := w.pollOnce(t.Context()); err != nil {
		t.Fatalf("pollOnce(after recovery) error = %v", err)
	}
	if got := pub.syncs.Load(); got != 2 {
		t.Fatalf("Sync calls after recovery = %d, want 2", got)
	}
}
