package session

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

func TestManagerMetadataCacheBoundedAndCompacted(t *testing.T) {
	t.Parallel()

	sessionsDir := t.TempDir()
	manager := &Manager{
		logger:                  slog.New(slog.DiscardHandler),
		now:                     func() time.Time { return benchmarkSessionTime },
		homePaths:               compozyconfig.HomePaths{SessionsDir: sessionsDir},
		metadataCacheMaxEntries: 4,
	}

	largeCommands := make([]store.SessionAdvertisedCommand, 64)
	for i := range largeCommands {
		largeCommands[i] = store.SessionAdvertisedCommand{
			Name:        fmt.Sprintf("plugin:cmd-%02d", i),
			Description: strings.Repeat("d", 128),
		}
	}

	attachCreationIdentity := func(tb testing.TB, meta *store.SessionMeta) {
		tb.Helper()
		profile := store.NormalizeSessionCreationProfile(*meta.CreationProfile)
		opts := store.SessionCreationOptions{
			SessionID:   meta.ID,
			Name:        meta.Name,
			SessionType: meta.SessionType,
		}
		ref, err := profile.Ref()
		if err != nil {
			tb.Fatal(err)
		}
		policyDigest, err := profile.PolicySpecDigest()
		if err != nil {
			tb.Fatal(err)
		}
		creationDigest, err := profile.CreationDigest(opts)
		if err != nil {
			tb.Fatal(err)
		}
		meta.CreationProfile = &profile
		meta.CreationOptions = &opts
		meta.CreationProfileRef = ref
		meta.PolicySpecDigest = policyDigest
		meta.CreationDigest = creationDigest
	}

	for i := range 10 {
		id := fmt.Sprintf("sess-cap-%02d", i)
		dir := filepath.Join(sessionsDir, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		profile := &store.SessionCreationProfile{
			Version:     store.SessionCreationProfileVersion,
			AgentName:   "coder",
			Provider:    "codex",
			Model:       "gpt-5",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-cap",
			CWD:         "/tmp/workspace",
			Permissions: "default",
			AllowedTools: []string{
				"compozy__tool_a", "compozy__tool_b", "compozy__tool_c",
			},
		}
		if i == 9 {
			profile.RuntimeMode = RuntimeModeVerdictOnly
		}
		meta := &store.SessionMeta{
			ID:              id,
			ProfileID:       store.DefaultProfileID,
			Name:            fmt.Sprintf("Session %02d", i),
			AgentName:       "coder",
			Provider:        "codex",
			WorkspaceID:     "ws-cap",
			SessionType:     string(SessionTypeUser),
			State:           string(StateStopped),
			RuntimeStatus:   store.SessionRuntimeUnbound,
			CreationProfile: profile,
			ImportedContext: &store.SessionImportedContext{
				SourceSessionID: "sess-src",
				MessagesJSON:    strings.Repeat("x", 4096),
				MessageCount:    42,
				Bytes:           4096,
			},
			SessionAdvertisedCommandState: &store.SessionAdvertisedCommandState{
				AdvertisedCommands: largeCommands,
			},
			CreatedAt: benchmarkSessionTime,
			UpdatedAt: benchmarkSessionTime,
		}
		attachCreationIdentity(t, meta)
		if i == 8 {
			// Ensure WorkspaceID preserved from CreationProfile when top-level WorkspaceID is empty.
			meta.WorkspaceID = ""
		}
		if err := store.WriteSessionMeta(store.SessionMetaFile(dir), meta); err != nil {
			t.Fatal(err)
		}
	}

	for i := range 10 {
		id := fmt.Sprintf("sess-cap-%02d", i)
		meta, err := manager.readInventoryMetadata(id)
		if err != nil {
			t.Fatalf("readInventoryMetadata(%q) error = %v", id, err)
		}
		if meta.ImportedContext != nil {
			t.Fatalf("cached meta %q retained ImportedContext", id)
		}
		if meta.SessionAdvertisedCommandState != nil {
			t.Fatalf("cached stopped meta %q retained SessionAdvertisedCommandState", id)
		}
		if i == 8 {
			owner, ownerErr := meta.DatabaseOwner()
			if ownerErr != nil || owner.WorkspaceID != "ws-cap" {
				t.Fatalf("DatabaseOwner() = %+v, %v; want WorkspaceID=ws-cap", owner, ownerErr)
			}
		}
		if i == 9 {
			if meta.CreationProfile == nil || meta.CreationProfile.RuntimeMode != RuntimeModeVerdictOnly {
				t.Fatalf("verdict-only meta lost RuntimeMode: %+v", meta.CreationProfile)
			}
			if len(meta.CreationProfile.AllowedTools) != 0 {
				t.Fatalf("verdict-only meta retained heavy CreationProfile fields: %+v", meta.CreationProfile)
			}
		} else if i != 8 && meta.CreationProfile != nil {
			t.Fatalf("ordinary meta %q retained CreationProfile: %+v", id, meta.CreationProfile)
		}
	}

	manager.metadataCacheMu.Lock()
	cacheLen := len(manager.metadataCache)
	orderLen := manager.metadataCacheOrder.Len()
	manager.metadataCacheMu.Unlock()
	if cacheLen > 4 || orderLen != cacheLen {
		t.Fatalf("metadataCache len=%d order=%d, want <= 4 and matching", cacheLen, orderLen)
	}

	// File replacement invalidates the cached metadata entry.
	updatedPath := store.SessionMetaFile(filepath.Join(sessionsDir, "sess-cap-09"))
	if err := store.WriteSessionMeta(updatedPath, &store.SessionMeta{
		ID:            "sess-cap-09",
		ProfileID:     store.DefaultProfileID,
		Name:          "Renamed 09",
		AgentName:     "coder",
		WorkspaceID:   "ws-cap",
		State:         string(StateStopped),
		RuntimeStatus: store.SessionRuntimeUnbound,
		CreatedAt:     benchmarkSessionTime,
		UpdatedAt:     benchmarkSessionTime.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := manager.readInventoryMetadata("sess-cap-09")
	if err != nil || reloaded.Name != "Renamed 09" {
		t.Fatalf("reloaded meta = %+v, %v; want Name=Renamed 09", reloaded, err)
	}

	// forgetInventoryMetadata clears cache entries and bumps statusSummaryGen.
	genBefore := manager.statusSummaryGen.Load()
	manager.forgetInventoryMetadata("sess-cap-09")
	if manager.statusSummaryGen.Load() == genBefore {
		t.Fatal("forgetInventoryMetadata did not advance statusSummaryGen")
	}
	manager.metadataCacheMu.Lock()
	_, stillCached := manager.metadataCache["sess-cap-09"]
	manager.metadataCacheMu.Unlock()
	if stillCached {
		t.Fatal("forgetInventoryMetadata did not remove cached entry")
	}
}

func TestRecoverPendingStopsSkipsHistoricalStoppedSessions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	manager := newWorkspaceSessionReadFixture(t, 25, 2)
	var metaReads atomic.Int64
	manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
		metaReads.Add(1)
		return store.ReadSessionMeta(path)
	}

	// Clear any caches before boot recovery.
	manager.metadataCacheMu.Lock()
	manager.metadataCache = nil
	manager.metadataCacheOrder = nil
	manager.metadataCacheMu.Unlock()

	if err := manager.RecoverPendingStops(ctx); err != nil {
		t.Fatalf("RecoverPendingStops() error = %v", err)
	}
	if got := metaReads.Load(); got != 0 {
		t.Fatalf("RecoverPendingStops() read %d metadata files with no pending stops, want 0", got)
	}
	manager.metadataCacheMu.Lock()
	cached := len(manager.metadataCache)
	manager.metadataCacheMu.Unlock()
	if cached != 0 {
		t.Fatalf("RecoverPendingStops() pinned %d entries in metadataCache, want 0", cached)
	}
}

func TestManagerStatusSummaryCacheInvalidation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	manager := newWorkspaceSessionReadFixture(t, 12, 2)
	var metaReads atomic.Int64
	manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
		metaReads.Add(1)
		return store.ReadSessionMeta(path)
	}

	first, err := manager.StatusSummary(ctx)
	if err != nil || first.Total != 12 || first.Active != 0 {
		t.Fatalf("first StatusSummary() = %+v, %v", first, err)
	}
	metaReads.Store(0)

	// Second call must hit the summary cache with zero metadata reads.
	second, err := manager.StatusSummary(ctx)
	if err != nil || !reflect.DeepEqual(second, first) {
		t.Fatalf("second StatusSummary() = %+v, %v; want %+v", second, err, first)
	}
	if got := metaReads.Load(); got != 0 {
		t.Fatalf("warm StatusSummary() read %d metadata files, want 0", got)
	}

	// Adding a live session changes live count immediately.
	manager.mu.Lock()
	manager.sessions["sess-read-000"] = &Session{
		ID: "sess-read-000", State: StateActive, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
	}
	manager.mu.Unlock()
	third, err := manager.StatusSummary(ctx)
	if err != nil || third.Total != 12 || third.Active != 1 {
		t.Fatalf("StatusSummary() after live add = %+v, %v; want Total=12 Active=1", third, err)
	}

	// Adding a new session directory on disk invalidates the cached dir stat.
	newDir := filepath.Join(manager.homePaths.SessionsDir, "sess-extra-999")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteSessionMeta(store.SessionMetaFile(newDir), &store.SessionMeta{
		ID: "sess-extra-999", ProfileID: store.DefaultProfileID, AgentName: "coder",
		WorkspaceID: "ws-read-00", State: string(StateStopped), RuntimeStatus: store.SessionRuntimeUnbound,
		CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
	}); err != nil {
		t.Fatal(err)
	}
	if err := manager.sessionCatalog.RegisterSession(ctx, &store.SessionInfo{
		ID: "sess-extra-999", ProfileID: store.DefaultProfileID, AgentName: "coder",
		WorkspaceID: "ws-read-00", State: string(StateStopped), RuntimeStatus: store.SessionRuntimeUnbound,
		CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
	}); err != nil {
		t.Fatal(err)
	}
	// Ensure directory modtime advances on filesystems with coarse mtime granularity.
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(manager.homePaths.SessionsDir, future, future)

	fourth, err := manager.StatusSummary(ctx)
	if err != nil || fourth.Total != 13 || fourth.Active != 1 {
		t.Fatalf("StatusSummary() after new dir = %+v, %v; want Total=13 Active=1", fourth, err)
	}
}

type countingLinkedWorkFixture struct {
	branches     map[string]string
	family       []store.SessionWorkMember
	links        map[string][]store.SessionWorkLink
	defaults     map[BranchKey]bool
	prs          map[BranchKey]PullRequestView
	branchCalls  int
	familyCalls  int
	linkCalls    int
	prCalls      int
	defaultCalls int
}

func (f *countingLinkedWorkFixture) SessionBranches(_ context.Context, ids []string) (map[string]string, error) {
	f.branchCalls++
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if b, ok := f.branches[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

func (f *countingLinkedWorkFixture) SessionWorkFamily(
	_ context.Context,
	_ []string,
	includeDescendants bool,
) ([]store.SessionWorkMember, error) {
	f.familyCalls++
	members := slices.Clone(f.family)
	if !includeDescendants {
		members = slices.DeleteFunc(members, func(m store.SessionWorkMember) bool { return m.RootID != m.ID })
	}
	return members, nil
}

func (f *countingLinkedWorkFixture) SessionWorkLinks(
	_ context.Context,
	_ []string,
) (map[string][]store.SessionWorkLink, error) {
	f.linkCalls++
	return f.links, nil
}

func (f *countingLinkedWorkFixture) SaveSessionWorkLink(context.Context, store.SessionWorkLink, bool) error {
	return nil
}

func (f *countingLinkedWorkFixture) UnlinkSessionWork(context.Context, store.SessionWorkLink) error {
	return nil
}

func (f *countingLinkedWorkFixture) SessionPendingWork(_ context.Context, _ []string) (map[string]bool, error) {
	return nil, nil
}

func (f *countingLinkedWorkFixture) PullRequests(_ context.Context, keys []BranchKey) map[BranchKey]PullRequestView {
	f.prCalls++
	out := make(map[BranchKey]PullRequestView, len(keys))
	for _, key := range keys {
		if view, ok := f.prs[key]; ok {
			out[key] = view
		}
	}
	return out
}

func (f *countingLinkedWorkFixture) DefaultBranches(_ context.Context, keys []BranchKey) map[BranchKey]bool {
	f.defaultCalls++
	out := make(map[BranchKey]bool, len(keys))
	for _, key := range keys {
		if f.defaults[key] {
			out[key] = true
		}
	}
	return out
}

func TestSessionDisplayedPullRequestsAndLinkedWorkMatchesSeparate(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	prView := PullRequestView{
		Lookup: PullRequestLookup{State: LookupOK, ObservedAt: benchmarkSessionTime},
		PullRequest: &PullRequest{
			Provider: "github",
			Number:   42,
			State:    PullRequestOpen,
			URL:      "https://example.test/pr/42",
		},
	}
	fixture := &countingLinkedWorkFixture{
		branches: map[string]string{
			"sess-feat": "feat/perf",
			"sess-main": "main",
		},
		family: []store.SessionWorkMember{
			{RootID: "sess-feat", ID: "sess-feat", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID},
			{RootID: "sess-main", ID: "sess-main", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID},
		},
		defaults: map[BranchKey]bool{{WorkspaceID: "ws-1", Branch: "main"}: true},
		prs:      map[BranchKey]PullRequestView{{WorkspaceID: "ws-1", Branch: "feat/perf"}: prView},
	}
	manager := &Manager{
		branchSnapshots:   fixture,
		pullRequestReader: fixture,
	}
	infos := []*Info{
		{ID: "sess-feat", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID},
		{ID: "sess-main", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID},
	}

	gotPRs, gotLinked, err := manager.SessionDisplayedPullRequestsAndLinkedWork(ctx, infos)
	if err != nil {
		t.Fatalf("SessionDisplayedPullRequestsAndLinkedWork() error = %v", err)
	}
	if fixture.branchCalls != 1 || fixture.familyCalls != 1 || fixture.prCalls != 1 || fixture.defaultCalls != 1 {
		t.Fatalf(
			"combined call counts = branches:%d family:%d prs:%d defaults:%d, want all 1",
			fixture.branchCalls, fixture.familyCalls, fixture.prCalls, fixture.defaultCalls,
		)
	}

	wantPRs, err := manager.SessionPullRequests(ctx, infos)
	if err != nil {
		t.Fatalf("SessionPullRequests() error = %v", err)
	}
	wantLinked, err := manager.SessionDisplayedLinkedWork(ctx, infos)
	if err != nil {
		t.Fatalf("SessionDisplayedLinkedWork() error = %v", err)
	}
	if !reflect.DeepEqual(gotPRs, wantPRs) {
		t.Fatalf("combined PRs = %#v, want %#v", gotPRs, wantPRs)
	}
	if !reflect.DeepEqual(gotLinked, wantLinked) {
		t.Fatalf("combined linked work = %#v, want %#v", gotLinked, wantLinked)
	}
}

func TestSpawnEffectiveMCPAuthorityDeduplication(t *testing.T) {
	t.Parallel()

	h := newHostedMCPHarness(t)
	parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
		ToolsMode: store.PermissionInherit, MCPServersMode: store.PermissionInherit,
	}, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
	cleanupSessionStop(t, h, parent.ID)

	authority := h.manager.mcpAuthorityResolver()
	var parentCalls, childCalls, totalCalls atomic.Int64
	h.manager.SetMCPAuthorityResolver(lineageAuthorityFunc(func(
		ctx context.Context, id string,
	) (store.SessionPermissionPolicy, error) {
		totalCalls.Add(1)
		if id == parent.ID {
			parentCalls.Add(1)
		} else {
			childCalls.Add(1)
		}
		return authority.EffectiveMCPAuthority(ctx, id)
	}))

	child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
		ParentSessionID:    parent.ID,
		AgentName:          "coder",
		TTL:                time.Minute,
		InheritPermissions: true,
	})
	if err != nil {
		t.Fatalf("Spawn() error = %v", err)
	}
	cleanupSessionStop(t, h, child.ID)

	if got := parentCalls.Load(); got != 1 {
		t.Fatalf("EffectiveMCPAuthority(parent) calls = %d, want 1", got)
	}
	if got := childCalls.Load(); got > 1 {
		t.Fatalf("EffectiveMCPAuthority(child) calls = %d, want <= 1", got)
	}
	if got := totalCalls.Load(); got > 2 {
		t.Fatalf("EffectiveMCPAuthority total calls = %d, want <= 2", got)
	}
}

func TestExtensionSessionTurnSingleOpenAndCache(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	manager := newWorkspaceSessionReadFixture(t, 1, 1)
	manager.lifecycleCtx = ctx
	owner := store.SessionDBOwner{SessionID: "sess-read-000", WorkspaceID: "ws-read-00"}
	sessionDir := filepath.Join(manager.homePaths.SessionsDir, owner.SessionID)
	dbPath := store.SessionDBFile(sessionDir)

	writeTurn := func(turnID string, stopReason acp.PromptStopReason) {
		t.Helper()
		database, err := sessiondb.OpenSessionDB(ctx, owner, dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = database.Close(ctx) }()
		userRaw, err := transcript.MarshalAgentEvent(acp.AgentEvent{
			Type: acp.EventTypeUserMessage, TurnID: turnID, Text: "hello", Timestamp: benchmarkSessionTime,
		})
		if err != nil {
			t.Fatal(err)
		}
		doneRaw, err := transcript.MarshalAgentEvent(acp.AgentEvent{
			Type:             acp.EventTypeDone,
			TurnID:           turnID,
			PromptStopReason: stopReason,
			Timestamp:        benchmarkSessionTime.Add(time.Second),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := database.Record(ctx, store.SessionEvent{
			SessionID: owner.SessionID,
			TurnID:    turnID,
			Type:      acp.EventTypeUserMessage,
			AgentName: "coder",
			Content:   userRaw,
			Timestamp: benchmarkSessionTime,
		}); err != nil {
			t.Fatal(err)
		}
		if err := database.Record(ctx, store.SessionEvent{
			SessionID: owner.SessionID,
			TurnID:    turnID,
			Type:      acp.EventTypeDone,
			AgentName: "coder",
			Content:   doneRaw,
			Timestamp: benchmarkSessionTime.Add(time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}

	writeTurn("turn-1", acp.PromptStopReasonEndTurn)
	runtime := newDefaultQueryStoreRuntime(manager.logger)
	t.Cleanup(func() {
		if err := runtime.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	var opens atomic.Int64
	manager.openQueryStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
		opens.Add(1)
		return runtime.Open(ctx, owner, path)
	}
	manager.queryStoreExplicit = false

	info := &Info{ID: owner.SessionID, State: StateStopped}
	// Cold read must open the recorder ONCE (not twice for input + terminal).
	turn1, err := ReadExtensionSessionTurn(ctx, manager, info)
	if err != nil || turn1 == nil || turn1.ID != "turn-1" || turn1.State != extensionTurnCompleted {
		t.Fatalf("cold ReadExtensionSessionTurn() = %+v, %v; want turn-1 completed", turn1, err)
	}
	if got := opens.Load(); got != 1 {
		t.Fatalf("cold ReadExtensionSessionTurn() recorder opens = %d, want 1", got)
	}

	// Warm read hits file-stat-validated cache with 0 recorder opens.
	turn2, err := ReadExtensionSessionTurn(ctx, manager, info)
	if err != nil || !reflect.DeepEqual(turn2, turn1) {
		t.Fatalf("warm ReadExtensionSessionTurn() = %+v, %v; want %+v", turn2, err, turn1)
	}
	if got := opens.Load(); got != 1 {
		t.Fatalf("warm ReadExtensionSessionTurn() recorder opens = %d, want still 1", got)
	}

	// Appending a new turn updates events.db/wal and invalidates the cache.
	writeTurn("turn-2", acp.PromptStopReasonCancelled)
	turn3, err := ReadExtensionSessionTurn(ctx, manager, info)
	if err != nil || turn3 == nil || turn3.ID != "turn-2" || turn3.State != "canceled" {
		t.Fatalf("post-write ReadExtensionSessionTurn() = %+v, %v; want turn-2 canceled", turn3, err)
	}
	if got := opens.Load(); got != 2 {
		t.Fatalf("post-write ReadExtensionSessionTurn() recorder opens = %d, want 2", got)
	}

	// Active running turn bypasses DB completely.
	activeTurn, err := ReadExtensionSessionTurn(ctx, manager, &Info{
		ID: owner.SessionID, State: StateActive, ActiveTurnID: "turn-live",
	})
	if err != nil || activeTurn == nil || activeTurn.ID != "turn-live" || activeTurn.State != "running" {
		t.Fatalf("active ReadExtensionSessionTurn() = %+v, %v", activeTurn, err)
	}
	if got := opens.Load(); got != 2 {
		t.Fatalf("active ReadExtensionSessionTurn() recorder opens = %d, want still 2", got)
	}

	// Deleting meta.json invalidates cache and surfaces ErrSessionNotFound.
	if err := os.Remove(store.SessionMetaFile(sessionDir)); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadExtensionSessionTurn(ctx, manager, info); err == nil {
		t.Fatal("ReadExtensionSessionTurn() succeeded after meta.json removal, want error")
	}
}

func TestCommandCatalogSkipsMCPAuthorityAndTracksFingerprint(t *testing.T) {
	t.Parallel()

	var mcpCalls atomic.Int64
	manager := &Manager{
		sessions: map[string]*Session{
			"sess-cmd": {
				ID:          "sess-cmd",
				ProfileID:   store.DefaultProfileID,
				AgentName:   "coder",
				WorkspaceID: "ws-cmd",
				Type:        SessionTypeUser,
				State:       StateActive,
			},
		},
	}
	manager.SetMCPAuthorityResolver(lineageAuthorityFunc(func(
		context.Context, string,
	) (store.SessionPermissionPolicy, error) {
		mcpCalls.Add(1)
		return store.SessionPermissionPolicy{}, nil
	}))

	catalog, err := manager.CommandCatalog(t.Context(), "sess-cmd")
	if err != nil {
		t.Fatalf("CommandCatalog() error = %v", err)
	}
	if catalog.Revision == "" {
		t.Fatal("CommandCatalog() returned empty revision")
	}
	if got := mcpCalls.Load(); got != 0 {
		t.Fatalf("CommandCatalog() invoked EffectiveMCPAuthority %d times, want 0", got)
	}

	fp1, ok := manager.SessionCommandStateFingerprint("sess-cmd")
	if !ok || fp1 == 0 {
		t.Fatalf("SessionCommandStateFingerprint() = (%d, %v), want non-zero true", fp1, ok)
	}

	// Updating advertised commands changes the fingerprint immediately.
	manager.sessions["sess-cmd"].replaceAdvertisedCommands(
		[]store.SessionAdvertisedCommand{{Name: "deploy", Description: "Deploy app"}},
		benchmarkSessionTime,
	)
	fp2, ok := manager.SessionCommandStateFingerprint("sess-cmd")
	if !ok || fp2 == fp1 {
		t.Fatalf("fingerprint after replaceAdvertisedCommands = (%d, %v), want != %d", fp2, ok, fp1)
	}

	// Toggling prompting changes the fingerprint immediately (worktree availability flips).
	manager.sessions["sess-cmd"].mu.Lock()
	manager.sessions["sess-cmd"].currentTurnID = "turn-1"
	manager.sessions["sess-cmd"].mu.Unlock()
	fp3, ok := manager.SessionCommandStateFingerprint("sess-cmd")
	if !ok || fp3 == fp2 {
		t.Fatalf("fingerprint after prompting toggle = (%d, %v), want != %d", fp3, ok, fp2)
	}

	// An active sessionStartRun must project StateStarting on both CommandCatalog and fingerprint.
	manager.sessions["sess-cmd"].mu.Lock()
	manager.sessions["sess-cmd"].currentTurnID = ""
	manager.sessions["sess-cmd"].mu.Unlock()
	fpActive, _ := manager.SessionCommandStateFingerprint("sess-cmd")
	manager.startLifecycle.mu.Lock()
	manager.startLifecycle.runs = map[string]*sessionStartRun{
		"sess-cmd": {done: make(chan struct{})},
	}
	manager.startLifecycle.mu.Unlock()

	fpStarting, ok := manager.SessionCommandStateFingerprint("sess-cmd")
	if !ok || fpStarting == fpActive {
		t.Fatalf("fingerprint during sessionStartRun = (%d, %v), want != active %d", fpStarting, ok, fpActive)
	}
	startingCatalog, err := manager.CommandCatalog(t.Context(), "sess-cmd")
	if err != nil {
		t.Fatalf("CommandCatalog(starting) error = %v", err)
	}
	for _, cmd := range startingCatalog.Commands {
		if cmd.ID == "worktree" && cmd.Available {
			t.Fatalf("worktree command became available during sessionStartRun: %+v", cmd)
		}
	}
}

func TestStatMetaFileIdentityDetectsReplacementBeforeFirstComparison(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "meta.json")
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	if err := os.WriteFile(path, []byte(`{"state":"aaaa"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}
	first, err := statMetaFileIdentity(path)
	if err != nil {
		t.Fatalf("statMetaFileIdentity(first) error = %v", err)
	}

	// Atomically replace with a different file carrying identical size and mtime before calling equal().
	tmp := filepath.Join(dir, "meta.json.tmp")
	if err := os.WriteFile(tmp, []byte(`{"state":"bbbb"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	second, err := statMetaFileIdentity(path)
	if err != nil {
		t.Fatalf("statMetaFileIdentity(second) error = %v", err)
	}
	if first.equal(second) {
		t.Fatalf("statMetaFileIdentity treated atomically replaced file with same size/mtime as identical")
	}
}
