package session

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

var benchmarkSessionTime = time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)

func BenchmarkManagerCatalog(b *testing.B) {
	manager := newWorkspaceSessionReadFixture(b, 1024, 16)
	for index := range 64 {
		target := &Session{
			ID: fmt.Sprintf("sess-read-%03d", index), AgentName: "coder", Provider: "claude",
			ProfileID: store.DefaultProfileID, WorkspaceID: fmt.Sprintf("ws-read-%02d", index%16),
			State: StateActive, RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt: benchmarkSessionTime.Add(time.Duration(index) * time.Minute), UpdatedAt: benchmarkSessionTime,
		}
		manager.sessions[target.ID] = target
	}
	query := ListQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true,
		Archive: ArchiveExclude, Sort: ListSortNavigator, Limit: 50, SkipTotal: true,
	}
	b.Run("Page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			page, err := manager.ListPage(b.Context(), query)
			if err != nil || len(page.Sessions) != 50 || !page.HasMore {
				b.Fatalf("page rows=%d has_more=%v error=%v", len(page.Sessions), page.HasMore, err)
			}
		}
	})
	b.Run("Facets", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			facets, err := manager.CatalogFacets(b.Context(), query)
			if err != nil || facets.Facets.All != 1024 {
				b.Fatalf("facets total=%d error=%v", facets.Facets.All, err)
			}
		}
	})
	b.Run("DetailRelations", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			info := manager.sessionInfoForRead(manager.sessions["sess-read-000"])
			if err := manager.PopulateSessionRelations(b.Context(), info); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkManagerPersistSessionHealth(b *testing.B) {
	ctx := b.Context()
	database, err := openSessionTestGlobalDB(ctx, filepath.Join(b.TempDir(), store.GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	if err := database.InsertWorkspace(ctx, workspacepkg.Workspace{
		ID: "ws-health-bench", Name: "health-bench", RootDir: b.TempDir(),
	}); err != nil {
		b.Fatal(err)
	}
	target := &Session{
		ID: "sess-health-bench", AgentName: "coder", WorkspaceID: "ws-health-bench", State: StateActive,
	}
	if err := database.RegisterSession(ctx, new(store.SessionInfo{
		ID: target.ID, ProfileID: store.DefaultProfileID, AgentName: target.AgentName,
		Provider: "claude", WorkspaceID: target.WorkspaceID, State: "active",
		RuntimeStatus: store.SessionRuntimeUnbound,
	})); err != nil {
		b.Fatal(err)
	}
	manager := &Manager{sessionHealthStore: database, now: func() time.Time { return benchmarkSessionTime }}
	at := benchmarkSessionTime
	input := sessionHealthInput{activePrompt: true, attachable: true, activityAt: at}
	if _, err := manager.persistSessionHealthForSession(ctx, target, at, input); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		at = at.Add(time.Millisecond)
		input.activityAt = at
		if _, err := manager.persistSessionHealthForSession(ctx, target, at, input); err != nil {
			b.Fatal(err)
		}
	}
	stored, err := database.GetSessionHealth(ctx, target.ID)
	if err != nil || !stored.LastActivityAt.Equal(at) || !stored.ActivePrompt || !stored.Attachable {
		b.Fatalf("persisted health = %#v, %v", stored, err)
	}
}

func BenchmarkManagerListAllLarge(b *testing.B) {
	sessionsDir := b.TempDir()
	manager := &Manager{
		logger: slog.Default(),
		now:    func() time.Time { return benchmarkSessionTime },
		homePaths: compozyconfig.HomePaths{
			SessionsDir: sessionsDir,
		},
	}

	for idx := range 256 {
		sessionDir := filepath.Join(sessionsDir, fmt.Sprintf("sess-%03d", idx))
		if err := os.MkdirAll(sessionDir, 0o755); err != nil {
			b.Fatalf("MkdirAll(%q) error = %v", sessionDir, err)
		}
		if err := store.WriteSessionMeta(store.SessionMetaFile(sessionDir), &store.SessionMeta{
			ID:            fmt.Sprintf("sess-%03d", idx),
			Name:          fmt.Sprintf("Session %03d", idx),
			AgentName:     "coder",
			WorkspaceID:   "ws-bench",
			SessionType:   string(SessionTypeUser),
			State:         string(StateStopped),
			RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt:     benchmarkSessionTime.Add(-time.Duration(idx) * time.Minute),
			UpdatedAt:     benchmarkSessionTime.Add(-time.Duration(idx) * time.Second),
		}); err != nil {
			b.Fatalf("WriteSessionMeta(%d) error = %v", idx, err)
		}
	}

	ctx := b.Context()
	b.ReportAllocs()

	var infos []*Info
	for b.Loop() {
		var err error
		infos, err = manager.ListAll(ctx)
		if err != nil {
			b.Fatalf("ListAll() error = %v", err)
		}
	}

	if got, want := len(infos), 256; got != want {
		b.Fatalf("len(ListAll()) = %d, want %d", got, want)
	}
}

func BenchmarkManagerWorkspaceSessions(b *testing.B) {
	manager := newWorkspaceSessionReadFixture(b, 256, 16)
	for _, scoped := range []bool{false, true} {
		name := "all_then_filter"
		if scoped {
			name = "workspace_catalog"
		}
		b.Run(name, func(b *testing.B) {
			metadataReads := 0
			manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
				metadataReads++
				return store.ReadSessionMeta(path)
			}
			b.ReportAllocs()
			for b.Loop() {
				var infos []*Info
				var err error
				if scoped {
					infos, err = manager.ListForWorkspace(b.Context(), "ws-read-00", store.ReadScope{AllProfiles: true})
				} else {
					infos, err = manager.ListAll(b.Context())
					infos = slices.DeleteFunc(infos, func(info *Info) bool { return info.WorkspaceID != "ws-read-00" })
				}
				if err != nil || len(infos) != 16 {
					b.Fatalf("workspace sessions = %d, %v", len(infos), err)
				}
			}
			b.ReportMetric(float64(metadataReads)/float64(b.N), "metadata_reads/op")
		})
	}
}

func BenchmarkManagerContextEvents(b *testing.B) {
	manager := newWorkspaceSessionReadFixture(b, 1, 1)
	manager.lifecycleCtx = b.Context()
	owner := store.SessionDBOwner{SessionID: "sess-read-000", WorkspaceID: "ws-read-00"}
	path := store.SessionDBFile(filepath.Join(manager.homePaths.SessionsDir, owner.SessionID))
	database, err := sessiondb.OpenSessionDB(b.Context(), owner, path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	for index := range 400 {
		var event acp.AgentEvent
		switch index {
		case 100:
			event = acp.AgentEvent{
				Type: events.SessionCompactionFired,
				Raw:  []byte(`{"compaction_id":"c1","trigger":"agent"}`),
			}
		case 101:
			event = acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: "c1", Status: "completed", Terminal: true,
			}}
		default:
			event = acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{
				ContextUsed: new(int64(index)), ContextSize: new(int64(200000)), TotalTokens: new(int64(100)),
			}}
			if index%10 == 9 {
				event.Type = acp.EventTypeDone
			}
		}
		event.TurnID, event.Timestamp = fmt.Sprintf("turn-%d", index/10), benchmarkSessionTime
		content, err := transcript.MarshalAgentEvent(event)
		if err != nil {
			b.Fatal(err)
		}
		if err := database.Record(b.Context(), store.SessionEvent{
			SessionID: owner.SessionID, TurnID: event.TurnID, Type: event.Type, AgentName: "coder",
			Content: content, Timestamp: event.Timestamp,
		}); err != nil {
			b.Fatal(err)
		}
	}
	if err := database.Close(b.Context()); err != nil {
		b.Fatal(err)
	}
	runtime := newDefaultQueryStoreRuntime(manager.logger)
	b.Cleanup(func() {
		if err := runtime.Shutdown(context.Background()); err != nil {
			b.Error(err)
		}
	})
	manager.openQueryStore = runtime.Open
	want, err := readBenchmarkContextSeparately(b.Context(), manager, owner.SessionID)
	if err != nil {
		b.Fatal(err)
	}
	for _, snapshot := range []bool{false, true} {
		name := "separate_reads"
		if snapshot {
			name = "union_snapshot"
		}
		b.Run(name, func(b *testing.B) {
			queries, rows := 0, 0
			manager.openQueryStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
				reader, err := runtime.Open(ctx, owner, path)
				if err != nil {
					return nil, err
				}
				return &benchmarkContextReader{EventReadCloser: reader, queries: &queries, rows: &rows}, nil
			}
			var got ContextEvents
			b.ReportAllocs()
			for b.Loop() {
				if snapshot {
					got, err = manager.ContextEvents(b.Context(), owner.SessionID)
				} else {
					got, err = readBenchmarkContextSeparately(b.Context(), manager, owner.SessionID)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(queries)/float64(b.N), "queries/op")
			b.ReportMetric(float64(rows)/float64(b.N), "rows/op")
			if !reflect.DeepEqual(got, want) {
				b.Fatal("context snapshot changed the projected history")
			}
		})
	}
}

type benchmarkContextReader struct {
	EventReadCloser
	queries *int
	rows    *int
}

func (r *benchmarkContextReader) Query(ctx context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	*r.queries++
	rows, err := r.EventReadCloser.Query(ctx, query)
	*r.rows += len(rows)
	return rows, err
}

func readBenchmarkContextSeparately(ctx context.Context, manager *Manager, id string) (ContextEvents, error) {
	var result ContextEvents
	var err error
	result.Usage, err = manager.UsageEvents(ctx, id)
	if err != nil {
		return result, err
	}
	result.Deliveries, err = manager.Deliveries(ctx, id)
	if err != nil {
		return result, err
	}
	result.Compactions, err = manager.Compactions(ctx, id)
	if err != nil {
		return result, err
	}
	result.Settled, err = manager.LatestSettledTurn(ctx, id)
	if err != nil {
		return result, err
	}
	result.ClearedBy, err = manager.CompactionClearBoundary(ctx, id)
	return result, err
}

func BenchmarkManagerListAllActiveCatalog(b *testing.B) {
	ctx := b.Context()
	database, err := openSessionTestGlobalDB(ctx, filepath.Join(b.TempDir(), store.GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	if err := database.InsertWorkspace(ctx, workspacepkg.Workspace{
		ID: "ws-active-bench", Name: "active-bench", RootDir: b.TempDir(),
	}); err != nil {
		b.Fatal(err)
	}
	manager := &Manager{
		sessions: make(map[string]*Session), logger: slog.Default(),
		homePaths:      compozyconfig.HomePaths{SessionsDir: b.TempDir()},
		sessionCatalog: database, transcriptEpochStore: database,
		now: func() time.Time { return benchmarkSessionTime },
	}
	for index := range 64 {
		target := &Session{
			ID: fmt.Sprintf("sess-active-%03d", index), AgentName: "coder", Provider: "claude",
			ProfileID: store.DefaultProfileID, WorkspaceID: "ws-active-bench",
			State: StateActive, RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
		}
		manager.sessions[target.ID] = target
		if err := database.RegisterSession(ctx, new(sessionCatalogInfoFromRuntime(target.Info()))); err != nil {
			b.Fatal(err)
		}
		meta := target.Meta()
		path := filepath.Join(manager.homePaths.SessionsDir, target.ID)
		if err := os.MkdirAll(path, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := store.WriteSessionMeta(store.SessionMetaFile(path), &meta); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		infos, err := manager.ListAll(ctx)
		if err != nil || len(infos) != 64 {
			b.Fatalf("ListAll() = %d sessions, %v", len(infos), err)
		}
	}
}

func BenchmarkSessionInfo(b *testing.B) {
	session := &Session{
		ID:           "sess-bench",
		Name:         "bench",
		AgentName:    "coder",
		WorkspaceID:  "ws-bench",
		Workspace:    "/tmp/workspace",
		Type:         SessionTypeUser,
		State:        StateActive,
		ACPSessionID: "acp-bench",
		ACPCaps: acp.Caps{
			SupportsLoadSession: true,
			SupportedModes:      []string{"chat", "agentic"},
		},
		CreatedAt: benchmarkSessionTime,
		UpdatedAt: benchmarkSessionTime,
	}

	b.ReportAllocs()

	var info *Info
	for b.Loop() {
		info = session.Info()
	}

	if info == nil || info.ID == "" {
		b.Fatalf("Session.Info() = %#v, want populated snapshot", info)
	}
}

func BenchmarkManagerIdleInventory(b *testing.B) {
	for _, live := range []bool{false, true} {
		name := "ListAll"
		if live {
			name = "ReaperInventory"
		}
		b.Run(name, func(b *testing.B) {
			manager := newWorkspaceSessionReadFixture(b, 279, 1)
			counts := &benchmarkInventoryReads{
				SessionCatalog: manager.sessionCatalog, SessionAttentionStore: manager.attentionStore,
				SessionTranscriptEpochStore: manager.transcriptEpochStore,
			}
			manager.sessionCatalog, manager.attentionStore, manager.transcriptEpochStore = counts, counts, counts
			metadataReads := 0
			manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
				metadataReads++
				return store.ReadSessionMeta(path)
			}
			read := manager.ListAll
			want := 279
			if live {
				read, want = manager.ListLive, 0
			}
			if _, err := read(b.Context()); err != nil {
				b.Fatal(err)
			}
			counts.reads, metadataReads = 0, 0
			b.ReportAllocs()
			for b.Loop() {
				infos, err := read(b.Context())
				if err != nil || len(infos) != want {
					b.Fatalf("inventory=%d want=%d error=%v", len(infos), want, err)
				}
			}
			b.ReportMetric(float64(metadataReads)/float64(b.N), "metadata_reads/op")
			b.ReportMetric(float64(counts.reads)/float64(b.N), "catalog_reads/op")
		})
	}
}

type benchmarkInventoryReads struct {
	store.SessionCatalog
	store.SessionAttentionStore
	store.SessionTranscriptEpochStore
	reads int
}

func (s *benchmarkInventoryReads) ListSessions(
	ctx context.Context, query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	s.reads++
	return s.SessionCatalog.ListSessions(ctx, query)
}

func (s *benchmarkInventoryReads) GetSessionAttention(ctx context.Context, id string) (store.SessionAttention, error) {
	s.reads++
	return s.SessionAttentionStore.GetSessionAttention(ctx, id)
}

func (s *benchmarkInventoryReads) SessionTranscriptEpoch(ctx context.Context, id string) (int64, error) {
	s.reads++
	return s.SessionTranscriptEpochStore.SessionTranscriptEpoch(ctx, id)
}

func BenchmarkSessionInfoLiveCapabilities(b *testing.B) {
	caps := benchmarkSessionCapabilities()
	target := &Session{
		ID: "session-live-caps", AgentName: "coder", Provider: "codex", State: StateActive,
		ACPCaps: caps, process: NewAgentProcess(AgentProcessOptions{Caps: caps}),
	}
	b.ReportAllocs()
	for b.Loop() {
		info := target.Info()
		if len(info.ACPCaps.ConfigOptions[0].Values) != 128 {
			b.Fatal("capability snapshot lost model options")
		}
	}
}

// BenchmarkSessionPromptEventReads covers the session reads that prompt delivery repeats for each event.
func BenchmarkSessionPromptEventReads(b *testing.B) {
	caps := benchmarkSessionCapabilities()
	commands := make([]store.SessionAdvertisedCommand, 96)
	for i := range commands {
		commands[i] = store.SessionAdvertisedCommand{
			Name: fmt.Sprintf("command-%02d", i), Description: "Run one project command",
			Input: &store.SessionAdvertisedCommandInput{Hint: "arguments"},
		}
	}
	tools := make([]string, 64)
	for i := range tools {
		tools[i] = fmt.Sprintf("compozy__tool_%02d", i)
	}
	target := &Session{
		ID: "session-prompt-reads", AgentName: "coder", Provider: "codex", State: StateActive,
		ACPSessionID: "acp-prompt-reads", AdvertisedCommands: commands,
		Lineage: &store.SessionLineage{PermissionPolicy: store.SessionPermissionPolicy{Tools: tools}},
		ACPCaps: caps, process: NewAgentProcess(AgentProcessOptions{Caps: caps}),
	}
	manager := &Manager{now: func() time.Time { return benchmarkSessionTime }}
	b.Run("info", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(target.Info().AdvertisedCommands) != len(commands) {
				b.Fatal("snapshot lost commands")
			}
		}
	})
	b.Run("hook_context", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if hookSessionContext(target).SessionID != target.ID {
				b.Fatal("hook context lost the session")
			}
		}
	})
	b.Run("stop_check", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if manager.discardStoppedPromptEvent(b.Context(), target, "turn", acp.EventTypeAgentMessage) {
				b.Fatal("active session discarded an event")
			}
		}
	})
}

func BenchmarkManagerActiveCatalogScope(b *testing.B) {
	caps := benchmarkSessionCapabilities()
	manager := &Manager{sessions: make(map[string]*Session), now: func() time.Time { return benchmarkSessionTime }}
	for index := range 1024 {
		target := &Session{
			ID: fmt.Sprintf("active-%04d", index), AgentName: "coder", Provider: "codex",
			ProfileID: store.DefaultProfileID, WorkspaceID: fmt.Sprintf("workspace-%02d", index%32),
			State: StateActive, ACPCaps: caps, process: NewAgentProcess(AgentProcessOptions{Caps: caps}),
			CreatedAt: benchmarkSessionTime.Add(time.Duration(index) * time.Second),
		}
		manager.sessions[target.ID] = target
	}
	for _, scoped := range []bool{true, false} {
		name, want := "Workspace", 32
		query := ListQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "workspace-00"}
		if !scoped {
			name, want = "AllWorkspaces", 1024
			query.WorkspaceID, query.AllWorkspaces = "", true
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, ids, matches, err := manager.activeBoardSessionCatalogRows(b.Context(), query)
				if err != nil || len(ids) != 1024 || len(matches) != want {
					b.Fatalf("catalog active=%d matches=%d want=%d error=%v", len(ids), len(matches), want, err)
				}
			}
		})
	}
}

func benchmarkSessionCapabilities() acp.Caps {
	values := make([]acp.SessionConfigOptionValue, 128)
	for index := range values {
		values[index] = acp.SessionConfigOptionValue{
			Value: fmt.Sprintf("model-%d", index),
			Label: fmt.Sprintf("Model %d", index),
		}
	}
	return acp.Caps{
		SupportedModes: []string{"chat", "agent"},
		ConfigOptions: []acp.SessionConfigOption{
			{ID: "model", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "model-0", Values: values},
		},
	}
}

func BenchmarkManagerProcessDemand(b *testing.B) {
	caps := benchmarkSessionCapabilities()
	manager := &Manager{sessions: make(map[string]*Session)}
	for index := range 256 {
		target := &Session{
			ID: fmt.Sprintf("process-%04d", index), State: StateActive, ACPCaps: caps,
			process: NewAgentProcess(AgentProcessOptions{Caps: caps}),
		}
		manager.sessions[target.ID] = target
	}
	b.ReportAllocs()
	for b.Loop() {
		live, busy := manager.ProcessActivity()
		if !live || busy {
			b.Fatalf("unexpected process demand: live=%v busy=%v", live, busy)
		}
	}
}

// BenchmarkManagerStoredStatusSettledChild measures the per-child read one supervision
// pass repeats for a stopped child whose metadata carries a realistic command catalog.
func BenchmarkManagerStoredStatusSettledChild(b *testing.B) {
	homePaths, err := compozyconfig.ResolveHomePathsFrom(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	commands := make([]store.SessionAdvertisedCommand, 0, 800)
	for index := range 800 {
		commands = append(commands, store.SessionAdvertisedCommand{
			Name:        fmt.Sprintf("plugin:command-%03d", index),
			Description: "Runs a bundled workflow step with the arguments the operator provides to it",
		})
	}
	const id = "sess-settled-child"
	metaPath := store.SessionMetaFile(filepath.Join(homePaths.SessionsDir, id))
	if err := store.WriteSessionMeta(metaPath, &store.SessionMeta{
		ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-bench", AgentName: "coder", Provider: "claude",
		State: string(StateStopped), RuntimeStatus: store.SessionRuntimeUnbound,
		SessionAdvertisedCommandState: &store.SessionAdvertisedCommandState{AdvertisedCommands: commands},
		CreatedAt:                     benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
	}); err != nil {
		b.Fatal(err)
	}
	manager, err := NewManager(WithHomePaths(homePaths), WithLogger(slog.New(slog.DiscardHandler)))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := manager.Shutdown(context.Background()); err != nil {
			b.Error(err)
		}
	})
	b.Run("StoredStatus", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			info, err := manager.StoredStatus(b.Context(), id)
			if err != nil || info.State != StateStopped {
				b.Fatalf("info=%+v error=%v", info, err)
			}
		}
	})
	b.Run("UnlessSettled", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			info, settled, err := manager.StoredStatusUnlessSettled(b.Context(), id)
			if err != nil || (!settled && info.State != StateStopped) {
				b.Fatalf("info=%+v settled=%v error=%v", info, settled, err)
			}
		}
	})
}

// BenchmarkManagerBootHeapAndRecovery measures live heap retention and metadata reads
// across 1,500 realistic historical sessions for boot RecoverPendingStops and bounded ListAll.
func BenchmarkManagerBootHeapAndRecovery(b *testing.B) {
	const total = 1500
	ctx := b.Context()
	database, err := openSessionTestGlobalDB(ctx, filepath.Join(b.TempDir(), store.GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	if err := database.InsertWorkspace(ctx, workspacepkg.Workspace{
		ID: "ws-boot-bench", Name: "boot-bench", RootDir: b.TempDir(),
	}); err != nil {
		b.Fatal(err)
	}
	sessionsDir := b.TempDir()
	commands := make([]store.SessionAdvertisedCommand, 64)
	for i := range commands {
		commands[i] = store.SessionAdvertisedCommand{
			Name:        fmt.Sprintf("plugin:command-%03d", i),
			Description: strings.Repeat("desc ", 16),
		}
	}
	baseProfile := store.NormalizeSessionCreationProfile(store.SessionCreationProfile{
		Version:      store.SessionCreationProfileVersion,
		AgentName:    "coder",
		Provider:     "codex",
		Model:        "gpt-5",
		ProfileID:    store.DefaultProfileID,
		WorkspaceID:  "ws-boot-bench",
		CWD:          "/tmp/workspace",
		Permissions:  "default",
		AllowedTools: []string{"compozy__a", "compozy__b", "compozy__c", "compozy__d"},
	})
	profileRef, err := baseProfile.Ref()
	if err != nil {
		b.Fatal(err)
	}
	policyDigest, err := baseProfile.PolicySpecDigest()
	if err != nil {
		b.Fatal(err)
	}
	for i := range total {
		id := fmt.Sprintf("sess-boot-%04d", i)
		dir := filepath.Join(sessionsDir, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		opts := store.SessionCreationOptions{
			SessionID:   id,
			Name:        fmt.Sprintf("Boot Session %04d", i),
			SessionType: string(SessionTypeUser),
		}
		creationDigest, err := baseProfile.CreationDigest(opts)
		if err != nil {
			b.Fatal(err)
		}
		meta := &store.SessionMeta{
			ID:                 id,
			ProfileID:          store.DefaultProfileID,
			Name:               opts.Name,
			AgentName:          "coder",
			Provider:           "codex",
			WorkspaceID:        "ws-boot-bench",
			SessionType:        string(SessionTypeUser),
			State:              string(StateStopped),
			RuntimeStatus:      store.SessionRuntimeUnbound,
			CreationProfile:    &baseProfile,
			CreationOptions:    &opts,
			CreationProfileRef: profileRef,
			PolicySpecDigest:   policyDigest,
			CreationDigest:     creationDigest,
			ImportedContext: &store.SessionImportedContext{
				SourceSessionID: "sess-parent",
				MessagesJSON:    strings.Repeat("payload", 256),
				MessageCount:    12,
				Bytes:           1792,
			},
			SessionAdvertisedCommandState: &store.SessionAdvertisedCommandState{
				AdvertisedCommands: commands,
			},
			CreatedAt: benchmarkSessionTime.Add(-time.Duration(i) * time.Minute),
			UpdatedAt: benchmarkSessionTime.Add(-time.Duration(i) * time.Second),
		}
		if err := store.WriteSessionMeta(store.SessionMetaFile(dir), meta); err != nil {
			b.Fatal(err)
		}
		if err := database.RegisterSession(ctx, &store.SessionInfo{
			ID: id, ProfileID: store.DefaultProfileID, Name: meta.Name, AgentName: meta.AgentName,
			Provider: meta.Provider, WorkspaceID: meta.WorkspaceID, State: meta.State,
			RuntimeStatus: meta.RuntimeStatus, CreatedAt: meta.CreatedAt, UpdatedAt: meta.UpdatedAt,
		}); err != nil {
			b.Fatal(err)
		}
	}

	b.Run("RecoverPendingStops", func(b *testing.B) {
		var metaReads int
		manager := &Manager{
			sessions:       make(map[string]*Session),
			logger:         slog.New(slog.DiscardHandler),
			now:            func() time.Time { return benchmarkSessionTime },
			homePaths:      compozyconfig.HomePaths{SessionsDir: sessionsDir},
			sessionCatalog: database,
			readSessionMeta: func(path string) (store.SessionMeta, error) {
				metaReads++
				return store.ReadSessionMeta(path)
			},
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if err := manager.RecoverPendingStops(ctx); err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		manager.metadataCacheMu.Lock()
		entries := len(manager.metadataCache)
		manager.metadataCacheMu.Unlock()
		b.ReportMetric(float64(metaReads)/float64(b.N), "meta_reads/op")
		b.ReportMetric(float64(entries), "cache_entries")
		b.ReportMetric(float64(ms.HeapAlloc)/(1024*1024), "heap_MB")
		runtime.KeepAlive(manager)
	})

	b.Run("ListAllBoundedHeap", func(b *testing.B) {
		manager := &Manager{
			sessions:       make(map[string]*Session),
			logger:         slog.New(slog.DiscardHandler),
			now:            func() time.Time { return benchmarkSessionTime },
			homePaths:      compozyconfig.HomePaths{SessionsDir: sessionsDir},
			sessionCatalog: database,
		}
		if infos, err := manager.ListAll(ctx); err != nil || len(infos) != total {
			b.Fatalf("ListAll() = %d, %v", len(infos), err)
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			infos, err := manager.ListAll(ctx)
			if err != nil || len(infos) != total {
				b.Fatalf("ListAll() = %d, %v", len(infos), err)
			}
		}
		b.StopTimer()
		runtime.GC()
		runtime.ReadMemStats(&after)
		manager.metadataCacheMu.Lock()
		entries := len(manager.metadataCache)
		manager.metadataCacheMu.Unlock()
		if entries > defaultMetadataCacheMaxEntries {
			b.Fatalf("metadataCache entries = %d, exceeds cap %d", entries, defaultMetadataCacheMaxEntries)
		}
		b.ReportMetric(float64(entries), "cache_entries")
		b.ReportMetric(float64(after.HeapAlloc)/(1024*1024), "heap_MB")
		runtime.KeepAlive(manager)
	})
}

func BenchmarkExtensionSessionTurn(b *testing.B) {
	ctx := b.Context()
	manager := newWorkspaceSessionReadFixture(b, 1, 1)
	manager.lifecycleCtx = ctx
	owner := store.SessionDBOwner{SessionID: "sess-read-000", WorkspaceID: "ws-read-00"}
	dbPath := store.SessionDBFile(filepath.Join(manager.homePaths.SessionsDir, owner.SessionID))
	database, err := sessiondb.OpenSessionDB(ctx, owner, dbPath)
	if err != nil {
		b.Fatal(err)
	}
	userRaw, err := transcript.MarshalAgentEvent(acp.AgentEvent{
		Type: acp.EventTypeUserMessage, TurnID: "turn-bench", Text: "hi", Timestamp: benchmarkSessionTime,
	})
	if err != nil {
		b.Fatal(err)
	}
	doneRaw, err := transcript.MarshalAgentEvent(acp.AgentEvent{
		Type:             acp.EventTypeDone,
		TurnID:           "turn-bench",
		PromptStopReason: acp.PromptStopReasonEndTurn,
		Timestamp:        benchmarkSessionTime,
	})
	if err != nil {
		b.Fatal(err)
	}
	if err := database.Record(ctx, store.SessionEvent{
		SessionID: owner.SessionID,
		TurnID:    "turn-bench",
		Type:      acp.EventTypeUserMessage,
		AgentName: "coder",
		Content:   userRaw,
		Timestamp: benchmarkSessionTime,
	}); err != nil {
		b.Fatal(err)
	}
	if err := database.Record(ctx, store.SessionEvent{
		SessionID: owner.SessionID,
		TurnID:    "turn-bench",
		Type:      acp.EventTypeDone,
		AgentName: "coder",
		Content:   doneRaw,
		Timestamp: benchmarkSessionTime,
	}); err != nil {
		b.Fatal(err)
	}
	if err := database.Close(ctx); err != nil {
		b.Fatal(err)
	}
	rt := newDefaultQueryStoreRuntime(manager.logger)
	b.Cleanup(func() {
		if err := rt.Shutdown(context.Background()); err != nil {
			b.Error(err)
		}
	})
	manager.openQueryStore = rt.Open
	manager.queryStoreExplicit = false
	info := &Info{ID: owner.SessionID, State: StateStopped}

	b.Run("WarmCached", func(b *testing.B) {
		if _, err := ReadExtensionSessionTurn(ctx, manager, info); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			turn, err := ReadExtensionSessionTurn(ctx, manager, info)
			if err != nil || turn == nil || turn.ID != "turn-bench" {
				b.Fatalf("turn = %+v, %v", turn, err)
			}
		}
	})
	b.Run("ColdSingleOpen", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			manager.forgetExtensionTurn(owner.SessionID)
			turn, err := ReadExtensionSessionTurn(ctx, manager, info)
			if err != nil || turn == nil || turn.ID != "turn-bench" {
				b.Fatalf("turn = %+v, %v", turn, err)
			}
		}
	})
}
