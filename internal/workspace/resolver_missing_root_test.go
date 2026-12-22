package workspace

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type capturedLogRecord struct {
	level   slog.Level
	message string
	attrs   map[string]string
}

type testLogCaptureHandler struct {
	mu      sync.Mutex
	records []capturedLogRecord
}

func (h *testLogCaptureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *testLogCaptureHandler) Handle(_ context.Context, record slog.Record) error {
	attrs := make(map[string]string)
	record.Attrs(func(attr slog.Attr) bool {
		attrs[attr.Key] = attr.Value.String()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, capturedLogRecord{
		level:   record.Level,
		message: record.Message,
		attrs:   attrs,
	})
	h.mu.Unlock()
	return nil
}

func (h *testLogCaptureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *testLogCaptureHandler) WithGroup(string) slog.Handler      { return h }

func (h *testLogCaptureHandler) count(level slog.Level, message string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	total := 0
	for _, rec := range h.records {
		if rec.level == level && rec.message == message {
			total++
		}
	}
	return total
}

type countingWorkspaceStore struct {
	*mockWorkspaceStore
	getCalls atomic.Int64
}

func (s *countingWorkspaceStore) GetWorkspace(ctx context.Context, id string) (Workspace, error) {
	s.getCalls.Add(1)
	return s.mockWorkspaceStore.GetWorkspace(ctx, id)
}

func TestResolveMissingRootStatCacheAndImmediateRestoration(t *testing.T) {
	ctx := t.Context()
	homePaths := newTestHomePaths(t)
	rootDir := filepath.Join(t.TempDir(), "vanished-repo")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	ws := Workspace{ID: "ws_missing_cached", RootDir: rootDir, Name: "vanished-repo"}
	store := &countingWorkspaceStore{mockWorkspaceStore: newMockWorkspaceStore(ws)}
	logs := &testLogCaptureHandler{}
	currentTime := time.Unix(1_700_000_000, 0).UTC()
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentTime
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		currentTime = currentTime.Add(d)
		clockMu.Unlock()
	}

	resolver := newTestResolver(t, store,
		WithHomePaths(homePaths),
		WithLogger(slog.New(logs)),
		WithSnapshotTTL(3*time.Second),
		withNow(nowFn),
	)

	// Warm while present.
	if _, err := resolver.Resolve(ctx, ws.ID); err != nil {
		t.Fatalf("Resolve(initial) error = %v", err)
	}

	// Remove the workspace root; first failure transitions available -> missing (1 WARN, 1 store read).
	if err := os.RemoveAll(rootDir); err != nil {
		t.Fatalf("RemoveAll() error = %v", err)
	}
	advance(4 * time.Second)

	callsBefore := store.getCalls.Load()
	if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
		t.Fatalf("Resolve(first missing) error = %v, want ErrWorkspaceRootMissing", err)
	}
	if got := logs.count(slog.LevelWarn, "workspace.resolve.error"); got != 1 {
		t.Fatalf("WARN count after first missing = %d, want 1", got)
	}
	if got := store.getCalls.Load() - callsBefore; got != 1 {
		t.Fatalf("store GetWorkspace calls on first missing = %d, want 1", got)
	}

	// Burst of resolves while still missing: 0 store calls, 0 extra WARN logs (logged at DEBUG).
	callsAfterFirst := store.getCalls.Load()
	for range 10 {
		if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
			t.Fatalf("Resolve(cached missing) error = %v, want ErrWorkspaceRootMissing", err)
		}
	}
	if _, err := resolver.Resolve(ctx, rootDir); !errors.Is(err, ErrWorkspaceRootMissing) {
		t.Fatalf("Resolve(by root path while missing) error = %v, want ErrWorkspaceRootMissing", err)
	}
	if got := store.getCalls.Load() - callsAfterFirst; got != 0 {
		t.Fatalf("store GetWorkspace calls while missing = %d, want 0", got)
	}
	if got := logs.count(slog.LevelWarn, "workspace.resolve.error"); got != 1 {
		t.Fatalf("WARN count while missing = %d, want 1", got)
	}
	if got := logs.count(slog.LevelDebug, "workspace.resolve.error"); got != 11 {
		t.Fatalf("DEBUG count while missing = %d, want 11", got)
	}

	// InvalidateAll (e.g. global skill edit) preserves missing-root negative cache & WARN suppression.
	resolver.InvalidateAll()
	if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
		t.Fatalf("Resolve(after InvalidateAll) error = %v, want ErrWorkspaceRootMissing", err)
	}
	if got := store.getCalls.Load() - callsAfterFirst; got != 0 {
		t.Fatalf("store calls after InvalidateAll = %d, want 0", got)
	}
	if got := logs.count(slog.LevelWarn, "workspace.resolve.error"); got != 1 {
		t.Fatalf("WARN count after InvalidateAll = %d, want 1", got)
	}

	// Skip-warning token fires once per missing transition.
	if !resolver.ConsumeMissingRootSkipWarning(ws.ID) {
		t.Fatal("first ConsumeMissingRootSkipWarning = false, want true")
	}
	if resolver.ConsumeMissingRootSkipWarning(ws.ID) {
		t.Fatal("second ConsumeMissingRootSkipWarning = true, want false")
	}

	// Explicit Invalidate(ws.ID) evicts the cached RootDir so a store root edit takes effect,
	// while still suppressing repeat WARN if the workspace root remains missing.
	resolver.Invalidate(ws.ID)
	if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
		t.Fatalf("Resolve(after Invalidate while still missing) error = %v, want ErrWorkspaceRootMissing", err)
	}
	if got := store.getCalls.Load() - callsAfterFirst; got != 1 {
		t.Fatalf("store calls after explicit Invalidate(ws.ID) = %d, want 1", got)
	}
	if got := logs.count(slog.LevelWarn, "workspace.resolve.error"); got != 1 {
		t.Fatalf("WARN count after explicit Invalidate(ws.ID) while still missing = %d, want 1", got)
	}

	// Restoring the directory is detected IMMEDIATELY (0ms, no clock advance required)!
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(restore) error = %v", err)
	}
	resolved, err := resolver.Resolve(ctx, ws.ID)
	if err != nil {
		t.Fatalf("Resolve(immediately restored) error = %v", err)
	}
	if resolved.ID != ws.ID {
		t.Fatalf("Resolve(restored).ID = %q, want %q", resolved.ID, ws.ID)
	}
	if got := logs.count(slog.LevelInfo, "workspace.root_restored"); got != 1 {
		t.Fatalf("INFO workspace.root_restored count = %d, want 1", got)
	}

	// If root disappears again later, a fresh WARN and skip-warning token fire once.
	if err := os.RemoveAll(rootDir); err != nil {
		t.Fatalf("RemoveAll(second) error = %v", err)
	}
	advance(4 * time.Second)
	if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
		t.Fatalf("Resolve(second missing) error = %v, want ErrWorkspaceRootMissing", err)
	}
	if got := logs.count(slog.LevelWarn, "workspace.resolve.error"); got != 2 {
		t.Fatalf("WARN count after second missing transition = %d, want 2", got)
	}
	if !resolver.ConsumeMissingRootSkipWarning(ws.ID) {
		t.Fatal("ConsumeMissingRootSkipWarning after second missing transition = false, want true")
	}
}

// Invariant: a light read never uses up the only warning of a missing root, and its other failures
// leave the warning to Resolve. Owner: workspace resolver; canonical suite: missing-root logging.
func TestResolveRegistrationFailureLogging(t *testing.T) {
	t.Parallel()
	registration := func(ctx context.Context, r *Resolver, ref string) error {
		_, err := r.ResolveRegistration(ctx, ref)
		return err
	}
	currentConfig := func(ctx context.Context, r *Resolver, ref string) error {
		_, err := r.ResolveCurrentAgentConfig(ctx, ref, "")
		return err
	}
	removeRoot := func(t *testing.T, root string) {
		t.Helper()
		if err := os.RemoveAll(root); err != nil {
			t.Fatalf("RemoveAll(root) error = %v", err)
		}
	}
	for _, tc := range []struct {
		name      string
		read      func(context.Context, *Resolver, string) error
		fail      func(*testing.T, string)
		want      error
		readWarns int
	}{
		{
			name:      "Should warn once when a registration read finds the missing root first",
			read:      registration,
			fail:      removeRoot,
			want:      ErrWorkspaceRootMissing,
			readWarns: 1,
		},
		{
			name:      "Should warn once when a configuration read finds the missing root first",
			read:      currentConfig,
			fail:      removeRoot,
			want:      ErrWorkspaceRootMissing,
			readWarns: 1,
		},
		{
			name: "Should leave the warning of an invalid identity to the full resolution",
			read: registration,
			fail: func(t *testing.T, root string) {
				t.Helper()
				writeFile(t, identityPath(root), `workspace_id = "invalid"`)
			},
			want: ErrWorkspaceIdentityInvalid,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			ws := Workspace{ID: "ws_registration_log", RootDir: root, Name: "repo"}
			logs := &testLogCaptureHandler{}
			resolver := newTestResolver(t, newMockWorkspaceStore(ws),
				WithHomePaths(newTestHomePaths(t)), WithLogger(slog.New(logs)),
			)
			if err := tc.read(t.Context(), resolver, ws.ID); err != nil {
				t.Fatalf("light read of a healthy workspace error = %v", err)
			}
			tc.fail(t, root)
			for range 3 {
				if err := tc.read(t.Context(), resolver, ws.ID); !errors.Is(err, tc.want) {
					t.Fatalf("light read error = %v, want %v", err, tc.want)
				}
			}
			warns := logs.count(slog.LevelWarn, "workspace.resolve.error")
			debugs := logs.count(slog.LevelDebug, "workspace.resolve.error")
			if warns != tc.readWarns || warns+debugs != 3 {
				t.Fatalf("light read failures = %d WARN and %d DEBUG, want %d WARN of 3", warns, debugs, tc.readWarns)
			}
			if _, err := resolver.Resolve(t.Context(), ws.ID); !errors.Is(err, tc.want) {
				t.Fatalf("Resolve(failed) error = %v, want %v", err, tc.want)
			}
			if got := logs.count(slog.LevelWarn, "workspace.resolve.error"); got != 1 {
				t.Fatalf("WARN count after the full resolution = %d, want 1", got)
			}
		})
	}
}

func TestPollAgentConfigInvalidatesOnlyAffectedWorkspace(t *testing.T) {
	ctx := t.Context()
	homePaths := newTestHomePaths(t)
	rootA := t.TempDir()
	rootB := t.TempDir()
	agentA := filepath.Join(rootA, ".compozy", "agents", "coder-a", agentDefinitionFile)
	agentB := filepath.Join(rootB, ".compozy", "agents", "coder-b", agentDefinitionFile)
	writeAgentDef(t, agentA, "coder-a", "v1")
	writeAgentDef(t, agentB, "coder-b", "v1")

	wsA := Workspace{ID: "ws_poll_a", RootDir: rootA, Name: "repo-a"}
	wsB := Workspace{ID: "ws_poll_b", RootDir: rootB, Name: "repo-b"}
	store := newMockWorkspaceStore(wsA, wsB)
	resolver := newTestResolver(t, store,
		WithHomePaths(homePaths),
		WithSnapshotTTL(time.Hour),
	)

	firstA, err := resolver.Resolve(ctx, wsA.ID)
	if err != nil {
		t.Fatalf("Resolve(A) error = %v", err)
	}
	firstB, err := resolver.Resolve(ctx, wsB.ID)
	if err != nil {
		t.Fatalf("Resolve(B) error = %v", err)
	}
	if _, err := resolver.ResolveAgentConfig(ctx, wsA.ID, ""); err != nil {
		t.Fatalf("ResolveAgentConfig(A) error = %v", err)
	}
	if _, err := resolver.ResolveAgentConfig(ctx, wsB.ID, ""); err != nil {
		t.Fatalf("ResolveAgentConfig(B) error = %v", err)
	}

	// Edit ONLY workspace A's local agent definition.
	writeAgentDef(t, agentA, "coder-a", "v2")
	changed, err := resolver.PollAgentConfig(ctx)
	if err != nil || !changed {
		t.Fatalf("PollAgentConfig() = %v, %v, want true, nil", changed, err)
	}

	// Workspace A must be invalidated and reload v2; workspace B must remain cached!
	resolver.mu.RLock()
	_, cachedA := resolver.cache[wsA.ID]
	_, cachedB := resolver.cache[wsB.ID]
	resolver.mu.RUnlock()
	if cachedA {
		t.Fatal("workspace A cache entry survived edit, want invalidated")
	}
	if !cachedB {
		t.Fatal("workspace B cache entry was evicted by unrelated workspace A edit, want preserved")
	}

	afterA, err := resolver.Resolve(ctx, wsA.ID)
	if err != nil {
		t.Fatalf("Resolve(A after edit) error = %v", err)
	}
	if afterA.ResolvedAt.Equal(firstA.ResolvedAt) && agentModel(afterA.Agents, "coder-a") != "v2" {
		t.Fatalf("workspace A agent model = %q, want v2", agentModel(afterA.Agents, "coder-a"))
	}
	afterB, err := resolver.Resolve(ctx, wsB.ID)
	if err != nil {
		t.Fatalf("Resolve(B after A edit) error = %v", err)
	}
	if !afterB.ResolvedAt.Equal(firstB.ResolvedAt) {
		t.Fatalf(
			"workspace B ResolvedAt changed from %v to %v, want warm cache reuse",
			firstB.ResolvedAt,
			afterB.ResolvedAt,
		)
	}
}

func TestMissingRootClearedByListAndSetArchivedChangeHook(t *testing.T) {
	ctx := t.Context()
	homePaths := newTestHomePaths(t)
	rootDir := filepath.Join(t.TempDir(), "restored-via-list")

	ws := Workspace{ID: "ws_list_restore", RootDir: rootDir, Name: "restored-via-list"}
	store := newMockWorkspaceStore(ws)
	logs := &testLogCaptureHandler{}
	var changeCalls atomic.Int64
	resolver := newTestResolver(t, store,
		WithHomePaths(homePaths),
		WithLogger(slog.New(logs)),
		WithSnapshotTTL(10*time.Second),
		WithChangeHook(func(context.Context) error {
			changeCalls.Add(1)
			return nil
		}),
	)

	// Mark missing.
	if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
		t.Fatalf("Resolve(missing) error = %v, want ErrWorkspaceRootMissing", err)
	}

	// Recreate folder and call List: withRootAvailability clears the missing entry immediately.
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	listed, err := resolver.List(ctx)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(listed) != 1 || listed[0].RootMissing {
		t.Fatalf("List() = %+v, want RootMissing=false", listed)
	}
	if got := logs.count(slog.LevelInfo, "workspace.root_restored"); got != 1 {
		t.Fatalf("workspace.root_restored count = %d, want 1", got)
	}
	if _, err := resolver.Resolve(ctx, ws.ID); err != nil {
		t.Fatalf("Resolve(after List restoration) error = %v", err)
	}

	// SetArchived triggers changeHook and clears negative cache.
	if err := os.RemoveAll(rootDir); err != nil {
		t.Fatalf("RemoveAll() error = %v", err)
	}
	resolver.Invalidate(ws.ID)
	if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
		t.Fatalf("Resolve(missing before archive) error = %v, want ErrWorkspaceRootMissing", err)
	}
	if _, err := resolver.SetArchived(ctx, ws.ID, true); err != nil {
		t.Fatalf("SetArchived(true) error = %v", err)
	}
	if got := changeCalls.Load(); got != 1 {
		t.Fatalf("changeHook calls after SetArchived(true) = %d, want 1", got)
	}
}

func TestResolveMissingRootConcurrentSafety(t *testing.T) {
	ctx := t.Context()
	homePaths := newTestHomePaths(t)
	rootDir := filepath.Join(t.TempDir(), "concurrent-missing")
	ws := Workspace{ID: "ws_concurrent_missing", RootDir: rootDir, Name: "concurrent-missing"}
	store := newMockWorkspaceStore(ws)
	logs := &testLogCaptureHandler{}
	resolver := newTestResolver(t, store,
		WithHomePaths(homePaths),
		WithLogger(slog.New(logs)),
		WithSnapshotTTL(3*time.Second),
	)

	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 10 {
				_, err := resolver.Resolve(ctx, ws.ID)
				if !errors.Is(err, ErrWorkspaceRootMissing) {
					t.Errorf("Resolve(concurrent missing) error = %v, want ErrWorkspaceRootMissing", err)
					return
				}
			}
		})
	}
	wg.Wait()

	if got := logs.count(slog.LevelWarn, "workspace.resolve.error"); got != 1 {
		t.Fatalf("concurrent WARN count = %d, want 1", got)
	}
}

func BenchmarkResolveMissingRootCached(b *testing.B) {
	ctx := b.Context()
	homePaths := newTestHomePaths(b)
	ws := Workspace{
		ID:      "ws_bench_missing",
		RootDir: filepath.Join(b.TempDir(), "missing-root"),
		Name:    "missing-root",
	}
	store := newMockWorkspaceStore(ws)
	resolver := newTestResolver(b, store,
		WithHomePaths(homePaths),
		WithSnapshotTTL(3*time.Second),
	)
	if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
		b.Fatalf("Resolve(prewarm missing) error = %v, want ErrWorkspaceRootMissing", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := resolver.Resolve(ctx, ws.ID); !errors.Is(err, ErrWorkspaceRootMissing) {
			b.Fatalf("Resolve(missing) error = %v, want ErrWorkspaceRootMissing", err)
		}
	}
}
