package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session/contextusage"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	worktreepkg "github.com/compozy/compozy/internal/worktree"
)

func TestManagerListForWorkspace(t *testing.T) {
	t.Parallel()
	t.Run("Should hide persisted and live triage sessions from workspace reads", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 2, 1)
		db, ok := manager.sessionCatalog.(*globaldb.GlobalDB)
		if !ok {
			t.Fatal("expected SQLite catalog fixture")
		}
		if _, err := db.DB().
			ExecContext(t.Context(), "UPDATE sessions SET session_type='triage' WHERE id='sess-read-000'"); err != nil {
			t.Fatal(err)
		}
		manager.sessions["live-triage"] = &Session{
			ID:          "live-triage",
			WorkspaceID: "ws-read-00",
			Type:        SessionTypeTriage,
			State:       StateActive,
		}
		infos, err := manager.ListForWorkspace(t.Context(), "ws-read-00", store.ReadScope{AllProfiles: true})
		if err != nil || len(infos) != 1 || infos[0].ID != "sess-read-001" {
			t.Fatalf("public workspace sessions=%v, %v", infos, err)
		}
	})

	t.Run("Should preserve workspace results without reading unrelated metadata", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 32, 4)
		all, err := manager.ListAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		want := slices.DeleteFunc(all, func(info *Info) bool { return info.WorkspaceID != "ws-read-00" })
		reads := 0
		manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			meta, err := store.ReadSessionMeta(path)
			if err == nil && meta.WorkspaceID != "ws-read-00" {
				t.Fatalf("read unrelated workspace %q", meta.WorkspaceID)
			}
			reads++
			return meta, err
		}
		got, err := manager.ListForWorkspace(t.Context(), "ws-read-00", store.ReadScope{AllProfiles: true})
		if err != nil {
			t.Fatal(err)
		}
		if reads != 0 || !reflect.DeepEqual(got, want) {
			t.Fatalf("ListForWorkspace() = %#v, reads=%d; want %#v, 0 cached reads", got, reads, want)
		}
	})
	// Invariant: an inventory reports the archive time and the annotation that only the catalog keeps.
	t.Run("Should carry the archive time and the annotation of the catalog row", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 3, 1)
		db, ok := manager.sessionCatalog.(*globaldb.GlobalDB)
		if !ok {
			t.Fatal("expected SQLite catalog fixture")
		}
		const workspaceID, archivedID, annotatedID = "ws-read-00", "sess-read-000", "sess-read-001"
		if _, err := db.SetSessionArchived(t.Context(), workspaceID, archivedID, true); err != nil {
			t.Fatal(err)
		}
		annotation := store.SessionAnnotation{Namespace: "ext-swarm", Key: "group", Kind: "member", Name: "worker"}
		if err := db.CompareAndSetSessionAnnotation(t.Context(), store.SessionAnnotationUpdate{
			SessionID: annotatedID, WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID,
			Namespace: annotation.Namespace, Annotation: &annotation,
		}); err != nil {
			t.Fatal(err)
		}
		all, err := manager.ListAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		scoped, err := manager.ListForWorkspace(t.Context(), workspaceID, store.ReadScope{AllProfiles: true})
		if err != nil {
			t.Fatal(err)
		}
		for name, infos := range map[string][]*Info{"ListAll": all, "ListForWorkspace": scoped} {
			if len(infos) != 3 {
				t.Fatalf("%s() returned %d sessions, want 3", name, len(infos))
			}
			for _, info := range infos {
				if (info.ArchivedAt != nil) != (info.ID == archivedID) {
					t.Fatalf("%s() archive time of %s = %v", name, info.ID, info.ArchivedAt)
				}
				if annotated := info.Annotation != nil && *info.Annotation == annotation; annotated !=
					(info.ID == annotatedID) {
					t.Fatalf("%s() annotation of %s = %+v", name, info.ID, info.Annotation)
				}
			}
		}
	})
	t.Run("Should skip other profiles before hydration and honor a newer live owner", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 3, 1)
		const workspaceID = "ws-read-00"
		// The catalog still records the old owner of this live session.
		moved := &Session{ID: "sess-read-001", WorkspaceID: workspaceID, ProfileID: "marketing", State: StateActive}
		manager.sessions[moved.ID] = moved
		var readIDs []string
		manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			readIDs = append(readIDs, filepath.Base(filepath.Dir(path)))
			return store.ReadSessionMeta(path)
		}
		infos, err := manager.ListForWorkspace(t.Context(), workspaceID, store.ReadScope{ProfileID: moved.ProfileID})
		if err != nil || len(infos) != 1 || infos[0].ID != moved.ID || len(readIDs) != 0 {
			t.Fatalf("new owner read %v with metadata %v: %v", infos, readIDs, err)
		}
		infos, err = manager.ListForWorkspace(
			t.Context(),
			workspaceID,
			store.ReadScope{ProfileID: store.DefaultProfileID},
		)
		slices.Sort(readIDs)
		if err != nil || len(infos) != 2 || !slices.Equal(readIDs, []string{"sess-read-000", "sess-read-002"}) {
			t.Fatalf("old owner read %v with metadata %v: %v", infos, readIDs, err)
		}
	})
	t.Run("Should preserve active unpublished sessions and skip deleted or unreadable histories", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 4, 2)
		active := &Session{
			ID: "unpublished", WorkspaceID: "ws-read-00", State: StateStarting,
			CreatedAt: benchmarkSessionTime.Add(time.Hour),
		}
		manager.sessions[active.ID] = active
		published := &Session{
			ID: "sess-read-002", WorkspaceID: "ws-read-00", State: StateActive,
			CreatedAt: benchmarkSessionTime,
		}
		manager.sessions[published.ID] = published
		if err := os.Remove(
			store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, "sess-read-000")),
		); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, "sess-read-002")),
			[]byte("{"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		infos, err := manager.ListForWorkspace(t.Context(), "ws-read-00", store.ReadScope{AllProfiles: true})
		if err != nil || len(infos) != 2 || infos[0].ID != published.ID || infos[0].State != StateActive ||
			infos[1].ID != active.ID || infos[1].State != StateStarting {
			t.Fatalf("ListForWorkspace() = %#v, %v; want both active sessions", infos, err)
		}
	})
	t.Run("Should read shared historical ancestors once and exclude their side family", func(t *testing.T) {
		t.Parallel()
		const count = 32
		manager := newWorkspaceSessionReadFixture(t, count, 1)
		const root = "sess-read-000"
		const side = "sess-read-001"
		// Legacy metadata can carry lineage that the durable row does not yet contain.
		for i := 1; i < count; i++ {
			id := fmt.Sprintf("sess-read-%03d", i)
			path := store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, id))
			meta, err := store.ReadSessionMeta(path)
			if err != nil {
				t.Fatal(err)
			}
			meta.Lineage = &store.SessionLineage{
				ParentSessionID: root, RootSessionID: root, SpawnDepth: 1, Kind: store.LineageKindProvenance,
			}
			if id == side {
				meta.Lineage.Kind = store.LineageKindSide
				meta.Lineage.OriginAgentName = meta.AgentName
				row := sessionCatalogInfoFromRuntime(sessionInfoFromMeta(&meta))
				if err := manager.sessionCatalog.RegisterSession(t.Context(), &row); err != nil {
					t.Fatal(err)
				}
			} else if i%2 == 1 {
				meta.Lineage.ParentSessionID = side
				meta.Lineage.SpawnDepth = 2
			}
			if err := store.WriteSessionMeta(path, &meta); err != nil {
				t.Fatal(err)
			}
		}
		reads := 0
		manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			reads++
			return store.ReadSessionMeta(path)
		}
		for range 2 {
			infos, err := manager.ListForWorkspace(t.Context(), "ws-read-00", store.ReadScope{AllProfiles: true})
			if err != nil || len(infos) != count/2 || reads != count {
				t.Fatalf("listed %d sessions, metadata reads = %d, error = %v", len(infos), reads, err)
			}
			for i, info := range infos {
				if want := fmt.Sprintf("sess-read-%03d", i*2); info.ID != want {
					t.Fatalf("session %d = %s, want %s", i, info.ID, want)
				}
			}
		}
		// Older side chats can retain only a durable, profile-scoped parent record.
		if err := os.Remove(store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, side))); err != nil {
			t.Fatal(err)
		}
		foreign := &Session{
			ID: "foreign-child", ProfileID: "other-profile", WorkspaceID: "ws-read-00", State: StateActive,
			Lineage: &store.SessionLineage{ParentSessionID: side, Kind: store.LineageKindProvenance},
		}
		manager.sessions[foreign.ID] = foreign
		infos, err := manager.ListForWorkspace(t.Context(), foreign.WorkspaceID, store.ReadScope{AllProfiles: true})
		if err != nil || len(infos) != count/2+1 || reads-count != 2 {
			t.Fatalf("scoped fallback listed %d sessions with %d parent reads: %v", len(infos), reads-count, err)
		}
		if !slices.ContainsFunc(infos, func(info *Info) bool { return info.ID == foreign.ID }) {
			t.Fatal("side ancestry from another profile hid its public child")
		}
	})
	t.Run("Should reject an absent context workspace or catalog", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{}
		var nilCtx context.Context
		for _, query := range []struct {
			ctx       context.Context
			workspace string
			want      string
		}{
			{nilCtx, "ws", "list context is required"},
			{t.Context(), " ", "workspace id is required"},
			{t.Context(), "ws", "session catalog is required"},
		} {
			t.Run("Should report that "+query.want, func(t *testing.T) {
				if _, err := manager.ListForWorkspace(
					query.ctx,
					query.workspace,
					store.ReadScope{AllProfiles: true},
				); err == nil ||
					!strings.Contains(err.Error(), query.want) {
					t.Fatalf("ListForWorkspace() error = %v, want %q", err, query.want)
				}
			})
		}
	})
}

func newWorkspaceSessionReadFixture(t testing.TB, count, workspaceCount int) *Manager {
	t.Helper()
	ctx := t.Context()
	database, err := openSessionTestGlobalDB(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	manager := &Manager{
		sessions: make(map[string]*Session), logger: slog.Default(),
		homePaths:      compozyconfig.HomePaths{SessionsDir: t.TempDir()},
		sessionCatalog: database, transcriptEpochStore: database, attentionStore: database,
		now: func() time.Time { return benchmarkSessionTime },
	}
	for index := range workspaceCount {
		id := fmt.Sprintf("ws-read-%02d", index)
		if err := database.InsertWorkspace(
			ctx,
			workspacepkg.Workspace{ID: id, Name: id, RootDir: t.TempDir()},
		); err != nil {
			t.Fatal(err)
		}
	}
	for index := range count {
		target := &Session{
			ID: fmt.Sprintf("sess-read-%03d", index), AgentName: "coder", Provider: "claude",
			ProfileID: store.DefaultProfileID, WorkspaceID: fmt.Sprintf("ws-read-%02d", index%workspaceCount),
			State: StateStopped, RuntimeStatus: store.SessionRuntimeReady, stopReason: store.StopCompleted,
			CreatedAt: benchmarkSessionTime.Add(time.Duration(index) * time.Minute), UpdatedAt: benchmarkSessionTime,
		}
		registerWorkspaceReadSession(t, manager, target)
	}
	return manager
}

func registerWorkspaceReadSession(t testing.TB, manager *Manager, target *Session) {
	t.Helper()
	if err := manager.sessionCatalog.RegisterSession(
		t.Context(),
		new(sessionCatalogInfoFromRuntime(target.Info())),
	); err != nil {
		t.Fatal(err)
	}
	meta := target.Meta()
	path := filepath.Join(manager.homePaths.SessionsDir, target.ID)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteSessionMeta(store.SessionMetaFile(path), &meta); err != nil {
		t.Fatal(err)
	}
}

func execSessionListFixture(ctx context.Context, t *testing.T, db *globaldb.GlobalDB, statement string, args ...any) {
	t.Helper()
	if _, err := db.DB().ExecContext(ctx, statement, args...); err != nil {
		t.Fatal(err)
	}
}

func sessionListFixtureOwners(count int) []any {
	args := make([]any, 0, count*3)
	stamp := store.FormatTimestamp(benchmarkSessionTime)
	for range count {
		args = append(args, store.DefaultProfileID, stamp, stamp)
	}
	return args
}

func sessionListFixtureIDs(rows []*Info) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestManagerListAllRequiresContext(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	var nilCtx context.Context
	if _, err := h.manager.ListAll(nilCtx); err == nil {
		t.Fatal("ListAll(nil) error = nil, want non-nil")
	}
}

func TestManagerQueriesUseWorkspaceRegistration(t *testing.T) {
	t.Parallel()
	t.Run("Should list and inspect stopped sessions without resolving runtime resources", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			outcome, awaitErr := h.manager.AwaitStopped(t.Context(), sess.ID)
			t.Fatalf("Stop() error = %v; outcome = %+v; AwaitStopped() error = %v", err, outcome, awaitErr)
		}
		h.resolver.mu.Lock()
		h.resolver.resolveErr = errors.New("runtime resources are unavailable")
		h.resolver.resolveCalls = nil
		h.resolver.mu.Unlock()
		infos, err := h.manager.ListAll(t.Context())
		if err != nil {
			t.Fatalf("ListAll() error = %v", err)
		}
		if len(infos) != 1 || infos[0].Workspace != h.workspace {
			t.Fatalf("ListAll() = %#v, want stopped session with registered workspace root", infos)
		}
		info, err := h.manager.Status(t.Context(), sess.ID)
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if info.Workspace != h.workspace {
			t.Fatalf("Status().Workspace = %q, want %q", info.Workspace, h.workspace)
		}
		h.resolver.mu.Lock()
		defer h.resolver.mu.Unlock()
		if len(h.resolver.resolveCalls) != 0 {
			t.Fatalf("runtime resolutions = %v, want none", h.resolver.resolveCalls)
		}
	})
}

func TestManagerListAllReturnsActiveWhenSessionsDirMissing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	t.Cleanup(func() {
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
			!errors.Is(err, ErrSessionNotFound) {
			t.Errorf("Stop(%q) error = %v", session.ID, err)
		}
	})

	if err := os.RemoveAll(h.homePaths.SessionsDir); err != nil {
		t.Fatalf("RemoveAll(sessions dir) error = %v", err)
	}

	infos, err := h.manager.ListAll(testutil.Context(t))
	if err != nil {
		t.Fatalf("ListAll() error = %v", err)
	}
	if len(infos) != 1 {
		t.Fatalf("ListAll() = %d sessions, want 1", len(infos))
	}
	if got := infos[0].ID; got != session.ID {
		t.Fatalf("ListAll()[0].ID = %q, want %q", got, session.ID)
	}
	if got := infos[0].State; got != StateActive {
		t.Fatalf("ListAll()[0].State = %q, want %q", got, StateActive)
	}
}

func TestManagerListAllMergesActiveAndStoppedSessions(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	active := createSession(t, h)
	t.Cleanup(func() {
		if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil &&
			!errors.Is(err, ErrSessionNotFound) {
			t.Errorf("Stop(%q) error = %v", active.ID, err)
		}
	})

	stopped, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Name:      "stopped",
		Workspace: h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create(session stopped) error = %v", err)
	}
	if err := h.manager.Stop(testutil.Context(t), stopped.ID); err != nil {
		t.Fatalf("Stop(stopped) error = %v", err)
	}

	orphanDir := filepath.Join(h.homePaths.SessionsDir, "orphan")
	if err := os.MkdirAll(orphanDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(orphan) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(h.homePaths.SessionsDir, "notes.txt"), []byte("skip me"), 0o644); err != nil {
		t.Fatalf("WriteFile(notes) error = %v", err)
	}
	if err := os.WriteFile(active.MetaPath(), []byte("{"), 0o644); err != nil {
		t.Fatalf("WriteFile(corrupt active meta) error = %v", err)
	}

	badStoppedDir := filepath.Join(h.homePaths.SessionsDir, "bad-stopped")
	if err := os.MkdirAll(badStoppedDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(bad-stopped) error = %v", err)
	}
	if err := os.WriteFile(store.SessionMetaFile(badStoppedDir), []byte("{"), 0o644); err != nil {
		t.Fatalf("WriteFile(corrupt stopped meta) error = %v", err)
	}

	infos, err := h.manager.ListAll(testutil.Context(t))
	if err != nil {
		t.Fatalf("ListAll() error = %v", err)
	}
	if len(infos) != 2 {
		t.Fatalf("ListAll() = %d sessions, want 2", len(infos))
	}

	if got := infos[0].ID; got != active.ID {
		t.Fatalf("ListAll()[0].ID = %q, want %q", got, active.ID)
	}
	if got := infos[0].State; got != StateActive {
		t.Fatalf("ListAll()[0].State = %q, want %q", got, StateActive)
	}
	if got := infos[1].ID; got != stopped.ID {
		t.Fatalf("ListAll()[1].ID = %q, want %q", got, stopped.ID)
	}
	if got := infos[1].State; got != StateStopped {
		t.Fatalf("ListAll()[1].State = %q, want %q", got, StateStopped)
	}
}

type catalogPlacementRecorder struct {
	*globaldb.GlobalDB
	ids []string
}

func (r *catalogPlacementRecorder) SessionPlacements(
	ctx context.Context, ids []string,
) (map[string]store.SessionPlacement, error) {
	r.ids = append(r.ids, ids...)
	return r.GlobalDB.SessionPlacements(ctx, ids)
}

func TestManagerListPageOverlaysActiveAndBindsCursor(t *testing.T) {
	t.Parallel()

	t.Run("Should read only displayed placements unless they determine the order", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 4, 1)
		reader := &catalogPlacementRecorder{GlobalDB: manager.sessionCatalog.(*globaldb.GlobalDB)}
		manager.sessionCatalog = reader
		for _, id := range []string{"live-a", "live-b"} {
			manager.sessions[id] = &Session{
				ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: "ws-read-00",
				State: StateActive, CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
			}
		}
		q := ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "ws-read-00",
			Sort: ListSortCreated, Limit: 1,
		}
		page, err := manager.ListPage(t.Context(), q)
		if err != nil || page.Total != 6 || len(page.Sessions) != 1 ||
			!slices.Equal(reader.ids, []string{page.Sessions[0].ID}) {
			t.Fatalf("created page=%+v placements=%v err=%v", page, reader.ids, err)
		}
		reader.ids = nil
		q.Sort = ListSortManual
		page, err = manager.ListPage(t.Context(), q)
		if err != nil || page.Total != 6 || len(page.Sessions) != 1 || len(reader.ids) != 4 ||
			!slices.Contains(reader.ids, "live-a") || !slices.Contains(reader.ids, "live-b") {
			t.Fatalf("manual page=%+v placements=%v err=%v", page, reader.ids, err)
		}
	})

	t.Run("Should omit display authority reads for compact pages and ancestors", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 2, 1)
		db := manager.sessionCatalog.(*globaldb.GlobalDB)
		ctx := t.Context()
		execSessionListFixture(ctx, t, db, `UPDATE sessions SET parent_session_id='sess-read-000',
 root_session_id='sess-read-000', lineage_kind='spawn', spawn_depth=1, spawn_role='worker'
 WHERE id='sess-read-001'`)
		authority := &readModeAuthority{calls: map[string]bool{}}
		manager.SetMCPAuthorityResolver(authority)
		q := ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "ws-read-00",
			Sort: ListSortCreated, Limit: 1, IncludeAncestors: true, AncestorScope: AncestorScopeThread,
			OmitPermissionPolicy: true,
		}
		compact, err := manager.ListPage(ctx, q)
		if err != nil || len(compact.Sessions) != 1 || len(compact.Ancestors) != 1 ||
			compact.Sessions[0].ID != "sess-read-001" || compact.Ancestors[0].ID != "sess-read-000" ||
			len(authority.calls) != 0 || compact.NextCursor == "" {
			t.Fatalf("compact page=%+v calls=%v err=%v", compact, authority.calls, err)
		}
		search, err := manager.SearchResultPage(ctx, q, []string{"sess-read-001"})
		if err != nil || len(search.Sessions) != 1 || len(authority.calls) != 0 {
			t.Fatalf("compact search=%+v calls=%v err=%v", search, authority.calls, err)
		}
		q.OmitPermissionPolicy = false
		full, err := manager.ListPage(ctx, q)
		if err != nil || len(full.Sessions) != 1 || full.NextCursor != compact.NextCursor ||
			!authority.calls["sess-read-001"] || !authority.calls["sess-read-000"] || full.Sessions[0].Lineage == nil ||
			!slices.Equal(full.Sessions[0].Lineage.EffectiveMCPServers, []string{"grafana"}) {
			t.Fatalf("full page=%+v calls=%v err=%v", full, authority.calls, err)
		}
	})

	t.Run("Should apply list facets before counting and paging durable and live sessions", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 0, 2)
		db := manager.sessionCatalog.(*globaldb.GlobalDB)
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO sessions (id, profile_id, name, agent_name, workspace_id, provider, model, selected_provider,
 selected_model, state, lineage_kind, parent_session_id, spawn_role, created_at, updated_at)
VALUES
 ('root-codex', ?, 'facet root', 'writer', 'ws-read-00', 'codex', 'gpt', '', '', 'stopped', '', NULL, NULL, ?, ?),
 ('child-claude', ?, 'facet child', 'reviewer', 'ws-read-00', 'claude', 'opus', 'codex', 'gpt', 'stopped',
  'provenance', 'root-codex', NULL, ?, ?),
 ('subagent-claude', ?, 'facet subagent', 'reviewer', 'ws-read-01', 'claude', 'sonnet', '', '', 'stopped',
  'spawn', 'root-codex', 'subagent', ?, ?),
 ('main-codex', ?, 'facet main', 'operator', 'ws-read-01', 'codex', 'gpt', '', '', 'stopped', '', NULL, NULL, ?, ?),
 ('root-routed', ?, 'facet routed', 'reviewer', 'ws-read-01', 'openrouter', 'vendor/model', '', '', 'stopped',
  'fork', 'main-codex', NULL, ?, ?),
 ('live-child', ?, 'stale child', 'writer', 'ws-read-00', 'codex', 'gpt', '', '', 'stopped', '', NULL, NULL, ?, ?),
 ('off-search', ?, 'other title', 'reviewer', 'ws-read-00', 'claude', 'opus', '', '', 'stopped',
  'provenance', 'root-codex', NULL, ?, ?)
`, sessionListFixtureOwners(7)...)
		stamp := store.FormatTimestamp(benchmarkSessionTime)
		execSessionListFixture(t.Context(), t, db, `
UPDATE sessions SET root_session_id = 'root-codex', spawn_depth = 1
WHERE id IN ('child-claude', 'subagent-claude', 'off-search')
`)
		execSessionListFixture(t.Context(), t, db, `
UPDATE sessions SET root_session_id = 'main-codex', spawn_depth = 1, origin_agent_name = 'operator'
WHERE id = 'root-routed'
`)
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO sessions (id, profile_id, name, agent_name, workspace_id, scope, state, created_at, updated_at)
VALUES ('user-root', ?, 'facet user', 'observer', '', 'global', 'stopped', ?, ?)
`, store.DefaultProfileID, stamp, stamp)
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO agent_instances (id, profile_id, agent_name, workspace_id, state,
 created_by_kind, created_by_id, created_at, updated_at, main_session_id)
VALUES ('instance', ?, 'operator', 'ws-read-01', 'active', 'human', 'operator', ?, ?, 'main-codex')
`, store.DefaultProfileID, stamp, stamp)
		base := ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, AllWorkspaces: true, SkipDecorations: true,
		}
		durableMain := base
		durableMain.Facets = &store.SessionListFacets{Kinds: []string{"always_on"}}
		mainPage, err := manager.ListPage(t.Context(), durableMain)
		if err != nil || mainPage.Total != 1 ||
			!slices.Equal(sessionListFixtureIDs(mainPage.Sessions), []string{"main-codex"}) {
			t.Fatalf("durable always-on mains = %+v, %v", mainPage, err)
		}
		manager.sessions["live-child"] = &Session{
			ID: "live-child", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00", Name: "facet live",
			AgentName: "reviewer", Provider: "claude", Model: "sonnet", State: StateActive,
			CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
			Lineage: &store.SessionLineage{ParentSessionID: "root-codex", Kind: store.LineageKindProvenance},
		}
		manager.sessions["main-codex"] = &Session{
			ID: "main-codex", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-01", Name: "facet main",
			AgentName: "operator", Provider: "codex", Model: "gpt", State: StateActive,
			CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
		}
		for _, tc := range []struct {
			name       string
			facets     store.SessionListFacets
			workspaces []string
			workspace  string
			want       []string
		}{
			{
				name: "Should count the same durable and live children under negative kind and project filters",
				facets: store.SessionListFacets{
					Kinds: []string{"root"}, KindMatch: store.SessionFacetIsNot, WorkspaceMatch: store.SessionFacetIsNot,
				},
				workspaces: []string{"ws-read-01"}, workspace: "ws-read-00",
				want: []string{"child-claude", "live-child", "off-search"},
			},
			{
				name:   "Should count the live always-on main as a main",
				facets: store.SessionListFacets{Kinds: []string{"always_on"}}, workspace: "ws-read-01",
				want: []string{"main-codex"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				query := base
				query.Facets, query.WorkspaceIDs = &tc.facets, tc.workspaces
				page, pageErr := manager.ListPage(t.Context(), query)
				counts, countErr := manager.CatalogFacets(t.Context(), query)
				ids := sessionListFixtureIDs(page.Sessions)
				if pageErr != nil || countErr != nil || !slices.Equal(ids, tc.want) || page.Total != len(tc.want) ||
					counts.Facets.All != page.Total || len(counts.ByWorkspace) != 1 ||
					counts.ByWorkspace[0].WorkspaceID != tc.workspace || counts.ByWorkspace[0].Facets.All != page.Total {
					t.Fatalf(
						"page ids=%v total=%d err=%v; facets=%+v err=%v",
						ids,
						page.Total,
						pageErr,
						counts,
						countErr,
					)
				}
			})
		}
		for _, tc := range []struct {
			name       string
			facets     store.SessionListFacets
			workspaces []string
			want       []string
		}{
			{"Should classify roots, subagents, and live always-on mains",
				store.SessionListFacets{Kinds: []string{"root", "subagent", "always_on"}}, nil,
				[]string{"main-codex", "root-codex", "root-routed", "subagent-claude", "user-root"}},
			{"Should classify forks as roots and exclude current mains from roots",
				store.SessionListFacets{Kinds: []string{"root"}}, nil, []string{"root-codex", "root-routed", "user-root"}},
			{"Should classify subagents by their spawn role",
				store.SessionListFacets{Kinds: []string{"subagent"}}, nil, []string{"subagent-claude"}},
			{"Should negate the selected session kinds",
				store.SessionListFacets{Kinds: []string{"root", "subagent", "always_on"}, KindMatch: store.SessionFacetIsNot},
				nil, []string{"child-claude", "live-child", "off-search"}},
			{"Should match any of the exact agent names",
				store.SessionListFacets{Agents: []string{"reviewer", "observer"}}, nil,
				[]string{"child-claude", "live-child", "off-search", "root-routed", "subagent-claude", "user-root"}},
			{"Should negate multiple exact agent names",
				store.SessionListFacets{Agents: []string{"reviewer", "observer"}, AgentsMatch: store.SessionFacetIsNot},
				nil, []string{"main-codex", "root-codex"}},
			{"Should combine a provider wildcard and an exact model with a slash",
				store.SessionListFacets{Models: []string{"claude/*", "openrouter/vendor/model"}}, nil,
				[]string{"child-claude", "live-child", "off-search", "root-routed", "subagent-claude"}},
			{"Should negate both kinds of model selector",
				store.SessionListFacets{Models: []string{"claude/*", "openrouter/vendor/model"}, ModelMatch: store.SessionFacetIsNot},
				nil, []string{"main-codex", "root-codex", "user-root"}},
			{"Should match only the effective model and not the selected model",
				store.SessionListFacets{Models: []string{"codex/gpt"}}, nil, []string{"main-codex", "root-codex"}},
			{"Should match User and projects in the same facet",
				store.SessionListFacets{}, []string{"@user", "ws-read-01"},
				[]string{"main-codex", "root-routed", "subagent-claude", "user-root"}},
			{"Should negate User and projects in the same facet",
				store.SessionListFacets{WorkspaceMatch: store.SessionFacetIsNot}, []string{"@user", "ws-read-01"},
				[]string{"child-claude", "live-child", "off-search", "root-codex"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				query := base
				query.Facets, query.WorkspaceIDs = &tc.facets, tc.workspaces
				page, err := manager.ListPage(t.Context(), query)
				if err != nil || page.Total != len(tc.want) ||
					!slices.Equal(sessionListFixtureIDs(page.Sessions), tc.want) {
					t.Fatalf(
						"ids=%v total=%d err=%v, want %v",
						sessionListFixtureIDs(page.Sessions),
						page.Total,
						err,
						tc.want,
					)
				}
			})
		}
		query := base
		query.Search, query.Limit = "facet", 1
		query.WorkspaceIDs = []string{"ws-read-01"}
		query.Facets = &store.SessionListFacets{
			Kinds: []string{"child", "subagent"}, Agents: []string{"reviewer"}, Models: []string{"claude/*"},
			WorkspaceMatch: store.SessionFacetIsNot,
		}
		page, err := manager.ListPage(t.Context(), query)
		if err != nil || page.Total != 2 || !page.HasMore || page.NextCursor == "" || len(page.Sessions) != 1 {
			t.Fatalf("first filtered page = %+v, %v", page, err)
		}
		query.Cursor = page.NextCursor
		next, err := manager.ListPage(t.Context(), query)
		all := sessionListFixtureIDs(slices.Concat(page.Sessions, next.Sessions))
		if err != nil || next.Total != 2 || next.HasMore || next.NextCursor != "" ||
			!slices.Equal(all, []string{"child-claude", "live-child"}) {
			t.Fatalf("filtered continuation = %v, %+v, %v", all, next, err)
		}
		query.Facets = &store.SessionListFacets{Models: []string{"claude/opus"}}
		if _, err := manager.ListPage(t.Context(), query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("cross-facet cursor error = %v, want %v", err, ErrListCursorInvalid)
		}
	})

	t.Run("Should add archived threads' authorized context without changing the page", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 0, 2)
		db := manager.sessionCatalog.(*globaldb.GlobalDB)
		stamp := store.FormatTimestamp(benchmarkSessionTime)
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, lineage_kind, parent_session_id,
 archived_at, parked_at, park_reason, pinned_at, created_at, updated_at)
VALUES
 ('foreign-root', ?, 'parent', 'ws-read-01', 'stopped', '', NULL, NULL, NULL, '', NULL, ?, ?),
 ('parent', ?, 'parent', 'ws-read-00', 'stopped', 'provenance', 'foreign-root',
  NULL, '2026-01-01T12:00:00Z', 'manual', '2026-01-01T12:00:00Z', ?, ?),
 ('child-z', ?, 'child', 'ws-read-00', 'stopped', 'provenance', 'parent',
  '2026-01-02T12:00:00Z', NULL, '', NULL, ?, ?),
 ('child-a', ?, 'child', 'ws-read-00', 'stopped', 'provenance', 'parent',
  '2026-01-02T12:00:00Z', NULL, '', NULL, ?, ?)
`, sessionListFixtureOwners(4)...)
		const foreignProfile = "01AAAAAAAAAAAAAAAAAAAAAAAA"
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO profiles (id, name, color, icon, created_at) VALUES (?, 'Foreign profile', 'blue', 'user', ?)
`, foreignProfile, stamp)
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, created_at, updated_at)
VALUES ('foreign-profile-root', ?, 'parent', 'ws-read-00', 'stopped', ?, ?)
`, foreignProfile, stamp, stamp)
		execSessionListFixture(t.Context(), t, db,
			`UPDATE sessions SET parent_session_id='foreign-profile-root', root_session_id='foreign-profile-root',
 spawn_depth=1, lineage_kind='provenance' WHERE id='foreign-root'`,
		)
		execSessionListFixture(t.Context(), t, db, `
UPDATE sessions SET root_session_id='foreign-profile-root',
 spawn_depth=CASE WHEN id='parent' THEN 2 ELSE 3 END
WHERE id IN ('parent', 'child-z', 'child-a')
`)
		query := ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "ws-read-00",
			Archive: ArchiveOnly, Later: LaterExclude, Pinned: PinnedExclude, IncludeAncestors: true, Limit: 1,
			Facets: &store.SessionListFacets{Agents: []string{"child"}},
		}
		matching, err := manager.ListPage(t.Context(), query)
		if err != nil || matching.Total != 2 || matching.NextCursor == "" || len(matching.Ancestors) != 0 {
			t.Fatalf("matching page = %+v, %v", matching, err)
		}
		query.AncestorScope = AncestorScopeThread
		thread, err := manager.ListPage(t.Context(), query)
		if err != nil || thread.Total != matching.Total || thread.NextCursor != matching.NextCursor ||
			len(thread.Ancestors) != 1 || thread.Ancestors[0].ID != "parent" || thread.Ancestors[0].ArchivedAt != nil {
			t.Fatalf("thread page = %+v, %v", thread, err)
		}
		query.WorkspaceID, query.AllWorkspaces = "", true
		aggregate, err := manager.ListPage(t.Context(), query)
		if err != nil || !slices.Equal(sessionListFixtureIDs(aggregate.Ancestors), []string{"foreign-root", "parent"}) {
			t.Fatalf("thread in All projects = %+v, %v", aggregate, err)
		}
		query.WorkspaceIDs = []string{"@user", "ws-read-00"}
		narrowed, err := manager.ListPage(t.Context(), query)
		if err != nil || !slices.Equal(sessionListFixtureIDs(narrowed.Ancestors), []string{"parent"}) {
			t.Fatalf("thread in selected project scope = %+v, %v", narrowed, err)
		}
		query.WorkspaceIDs = []string{"ws-read-01"}
		query.Facets = &store.SessionListFacets{
			Agents: []string{"child"}, WorkspaceMatch: store.SessionFacetIsNot,
			WorkspaceScopeIDs: []string{"@user", "ws-read-00", "ws-read-01"},
		}
		negated, err := manager.ListPage(t.Context(), query)
		if err != nil || !slices.Equal(sessionListFixtureIDs(negated.Ancestors), []string{"parent"}) {
			t.Fatalf("thread with excluded parent project = %+v, %v", negated, err)
		}

		execSessionListFixture(t.Context(), t, db, `
UPDATE sessions SET root_session_id='parent', spawn_depth=1 WHERE parent_session_id='parent'
`)
		execSessionListFixture(t.Context(), t, db, `
UPDATE sessions SET parent_session_id=NULL, root_session_id='parent', spawn_depth=0, lineage_kind='',
 parked_at=NULL, park_reason='', pinned_at=NULL WHERE id='parent'
`)
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO agent_instances (id, profile_id, agent_name, workspace_id, state,
 created_by_kind, created_by_id, created_at, updated_at, main_session_id)
VALUES ('context-instance', ?, 'parent', 'ws-read-00', 'active', 'human', 'operator', ?, ?, 'parent')
`, store.DefaultProfileID, stamp, stamp)
		query.ExcludeInstanceMain, query.InstanceMainIDs = true, []string{"parent"}
		durableMain, err := manager.ListPage(t.Context(), query)
		if err != nil || durableMain.Total != 2 || len(durableMain.Ancestors) != 0 {
			t.Fatalf("thread with a hidden durable main = %+v, %v", durableMain, err)
		}
		manager.sessions["parent"] = &Session{
			ID: "parent", AgentName: "parent", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
			State: StateActive, CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
		}
		liveMain, err := manager.ListPage(t.Context(), query)
		if err != nil || liveMain.Total != 2 || len(liveMain.Ancestors) != 0 {
			t.Fatalf("thread with a hidden live main = %+v, %v", liveMain, err)
		}
	})

	for _, tc := range []struct {
		name      string
		profile   string
		workspace string
	}{
		{"Should exclude stale durable rows and relations after the live workspace changes", store.DefaultProfileID, "ws-read-01"},
		{"Should exclude stale durable rows and relations outside the live profile", "other-profile", "ws-read-00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manager := newWorkspaceSessionReadFixture(t, 4, 2)
			child := &Session{
				ID: "sess-read-000", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
				AgentName: "coder", Provider: "claude", State: StateActive, RuntimeStatus: store.SessionRuntimeReady,
				Lineage: &store.SessionLineage{
					ParentSessionID: "sess-read-002", RootSessionID: "sess-read-002",
					SpawnDepth: 1, Kind: store.LineageKindSpawn,
				},
				CreatedAt: benchmarkSessionTime,
			}
			if err := manager.sessionCatalog.RegisterSession(
				t.Context(),
				new(sessionCatalogInfoFromRuntime(child.Info())),
			); err != nil {
				t.Fatal(err)
			}
			child.ProfileID, child.WorkspaceID = tc.profile, tc.workspace
			manager.sessions[child.ID] = child
			query := ListQuery{
				ReadScope:    store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID:  "ws-read-00",
				HideChildren: true,
			}
			page, err := manager.ListPage(t.Context(), query)
			if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != "sess-read-002" {
				t.Fatalf("scoped page = %#v, %v", page, err)
			}
			if page.Sessions[0].Children != nil {
				t.Fatalf("out-of-scope active child leaked through durable relation: %#v", page.Sessions[0].Children)
			}
			query.HideChildren = false
			page, err = manager.ListPage(t.Context(), query)
			facets, facetErr := manager.CatalogFacets(t.Context(), query)
			if err != nil || facetErr != nil || len(page.Sessions) != 1 || page.Total != 1 || facets.Facets.All != 1 {
				t.Fatalf("scoped union page=%#v/%v facets=%#v/%v", page, err, facets, facetErr)
			}
		})
	}

	// Invariant (#1926): the page's working and needs-you counts join durable and live rows
	// under the total's scope, and are absent where the total is skipped or counts pins.
	t.Run("Should count live running sessions with the page total", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 4, 2)
		manager.sessions["live-starting"] = &Session{
			ID: "live-starting", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
			AgentName: "coder", Provider: "claude", State: StateStarting,
			CreatedAt: benchmarkSessionTime.Add(time.Hour),
		}
		manager.sessions["live-elsewhere"] = &Session{
			ID: "live-elsewhere", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-01",
			AgentName: "coder", Provider: "claude", State: StateStarting,
			CreatedAt: benchmarkSessionTime.Add(time.Hour),
		}
		// One durable row needs you by its unseen failure, one live row by its open question.
		failed := &Session{
			ID: "durable-failed", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
			AgentName: "coder", Provider: "claude", State: StateStopped, RuntimeStatus: store.SessionRuntimeReady,
			failure:   &store.SessionFailure{Kind: store.FailurePrompt},
			CreatedAt: benchmarkSessionTime.Add(2 * time.Hour), UpdatedAt: benchmarkSessionTime,
		}
		if err := manager.sessionCatalog.RegisterSession(
			t.Context(), new(sessionCatalogInfoFromRuntime(failed.Info())),
		); err != nil {
			t.Fatal(err)
		}
		manager.sessions["live-asking"] = &Session{
			ID: "live-asking", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
			AgentName: "coder", Provider: "claude", State: StateActive, PendingClarifyCount: 1,
			CreatedAt: benchmarkSessionTime.Add(3 * time.Hour),
		}
		query := ListQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "ws-read-00"}
		page, err := manager.ListPage(t.Context(), query)
		if err != nil || page.Total != 5 || page.Working == nil || *page.Working != 1 ||
			page.NeedsYou == nil || *page.NeedsYou != 2 {
			t.Fatalf("page total = %d, working = %v, needs-you = %v, err = %v; want 5, 1 and 2",
				page.Total, page.Working, page.NeedsYou, err)
		}
		query.SkipTotal = true
		if page, err = manager.ListPage(t.Context(), query); err != nil || page.Working != nil || page.NeedsYou != nil {
			t.Fatalf("skipped-total working/needs-you = %v/%v, %v; want nil", page.Working, page.NeedsYou, err)
		}
		query.SkipTotal, query.Sort, query.Pinned = false, ListSortPinned, store.SessionPinnedOnly
		if page, err = manager.ListPage(t.Context(), query); err != nil || page.Working != nil || page.NeedsYou != nil {
			t.Fatalf("pinned working/needs-you = %v/%v, %v; want nil", page.Working, page.NeedsYou, err)
		}
	})

	t.Run("Should merge live and durable sessions inside their folder partition only", func(t *testing.T) {
		t.Parallel()
		h, db := newMentionHarness(t)
		ctx := testutil.Context(t)
		parent := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
		child, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeUser,
			Lineage: &store.SessionLineage{
				ParentSessionID: parent.ID, RootSessionID: parent.ID, SpawnDepth: 1, Kind: store.LineageKindProvenance,
			},
		}))
		if err != nil {
			t.Fatalf("create active child: %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
		stopped := createSession(t, h)
		reportSessionStop(t, h, stopped.ID)
		scope := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID}
		folder, err := h.manager.CreateSessionFolder(ctx, scope, "Alpha")
		if err != nil {
			t.Fatalf("create folder: %v", err)
		}
		if err := db.MoveSession(ctx, scope, parent.ID, folder.ID); err != nil {
			t.Fatalf("move live parent: %v", err)
		}
		query := ListQuery{
			ReadScope: store.ReadScope{ProfileID: scope.ProfileID}, WorkspaceID: scope.WorkspaceID,
			Folder: store.SessionCatalogRootFolder,
		}
		root, err := h.manager.ListPage(ctx, query)
		if err != nil || root.Total != 1 || len(root.Sessions) != 1 || root.Sessions[0].ID != stopped.ID {
			t.Fatalf("root page = %#v, %v; want only the stopped session", root, err)
		}
		query.Folder = folder.ID
		filed, err := h.manager.ListPage(ctx, query)
		if err != nil || filed.Total != 2 || len(filed.Sessions) != 2 {
			t.Fatalf("folder page = %#v, %v; want the two live sessions", filed, err)
		}
		got := map[string]State{}
		for _, row := range filed.Sessions {
			got[row.ID] = row.State
		}
		if got[parent.ID] != StateActive || got[child.ID] != StateActive {
			t.Fatalf("folder states = %v; want the live parent and child", got)
		}
	})

	t.Run("Should preserve child folder overrides when only projecting labels", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m := newWorkspaceSessionReadFixture(t, 3, 1)
		const parent = "sess-read-000"
		const other = "sess-read-001"
		const unfiled = "sess-read-002"
		scope := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00"}
		child := &Session{
			ID:            "child",
			ProfileID:     scope.ProfileID,
			WorkspaceID:   scope.WorkspaceID,
			AgentName:     "coder",
			Provider:      "claude",
			State:         StateStopped,
			Type:          SessionTypeUser,
			RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt:     benchmarkSessionTime.Add(time.Hour),
			UpdatedAt:     benchmarkSessionTime,
			Lineage: &store.SessionLineage{
				ParentSessionID: parent,
				RootSessionID:   parent,
				SpawnDepth:      1,
				Kind:            store.LineageKindProvenance,
			},
		}
		registerWorkspaceReadSession(t, m, child)
		file := func(name string, ids ...string) string {
			t.Helper()
			folder, err := m.CreateSessionFolder(ctx, scope, name)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range ids {
				if err := m.MoveSession(ctx, scope, id, folder.ID); err != nil {
					t.Fatal(err)
				}
			}
			return folder.ID
		}
		a, b := file("Alpha", parent), file("Beta", other, child.ID)
		priority, err := m.EditLabelCatalog(ctx, scope.ProfileID, store.SessionLabelEdit{
			Op: "create_group", Name: new("Priority"), Mode: new("single"), ExpectedRevision: "c0",
		})
		if err != nil {
			t.Fatal(err)
		}
		check := func(folder string, labels store.LabelQuery, total int, pages ...[]string) {
			t.Helper()
			q := ListQuery{
				ReadScope: store.ReadScope{ProfileID: scope.ProfileID}, WorkspaceID: scope.WorkspaceID,
				Folder: folder, Sort: ListSortCreated, Limit: 1, Labels: &labels,
			}
			var expected store.SessionCatalogFacets
			for i, want := range pages {
				page, err := m.ListPage(ctx, q)
				if err != nil {
					t.Fatal(err)
				}
				more := i+1 < len(pages)
				if got := sessionListFixtureIDs(page.Sessions); !slices.Equal(got, want) || page.Total != total ||
					page.HasMore != more || (page.NextCursor != "") != more {
					t.Errorf("%s folder %s labels %+v page %d = %v, total %d, more %t, want %v, total %d, more %t",
						child.State, folder, labels, i, got, page.Total, page.HasMore, want, total, more)
					return
				}
				for _, row := range page.Sessions {
					badge := BadgeForInfo(row)
					addSessionFacet(&expected, badge)
					expected.Board.Add(string(BoardColumnFor(badge, "")), 1)
					if row.ID == child.ID &&
						(row.State != child.State || labels.Enabled() && page.Labels.Members[child.ID].RootID != parent) {
						t.Errorf(
							"child state or label projection mismatch: %v, %+v",
							row.State,
							page.Labels.Members[child.ID],
						)
					}
				}
				q.Cursor = page.NextCursor
			}
			facets, err := m.CatalogFacets(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			if facets.Facets != expected ||
				!slices.Equal(
					facets.ByWorkspace,
					[]store.WorkspaceSessionCatalogFacets{{WorkspaceID: scope.WorkspaceID, Facets: expected}},
				) ||
				!slices.Equal(
					facets.ByProfile,
					[]store.ProfileSessionCatalogFacets{{ProfileID: scope.ProfileID, Facets: expected}},
				) {
				t.Errorf("%s folder %s labels %+v facets %+v, workspace %+v, profile %+v, want %+v",
					child.State, folder, labels, facets.Facets, facets.ByWorkspace, facets.ByProfile, expected)
			}
			if labels.GroupBy != "" {
				if buckets := facets.Labels.Buckets; len(buckets) != 1 || buckets[0].LabelID != nil ||
					buckets[0].Total != total {
					t.Errorf("folder %s buckets %+v, want %d threads without priority", folder, buckets, total)
				}
			}
		}
		for _, state := range []State{StateStopped, StateActive} {
			if state == StateActive {
				child.State = state
				m.sessions[child.ID] = child
			}
			for _, threads := range []store.LabelQuery{{View: "threads"}, {View: "threads", GroupBy: priority.Group.ID}} {
				check(a, threads, 1, []string{child.ID, parent})
				check(b, threads, 1, []string{other})
				check(store.SessionCatalogRootFolder, threads, 1, []string{unfiled})
			}
			for _, labels := range []store.LabelQuery{{}, {Include: true}, {View: "rows"}} {
				check(a, labels, 1, []string{parent})
				check(b, labels, 2, []string{child.ID}, []string{other})
				check(store.SessionCatalogRootFolder, labels, 1, []string{unfiled})
			}
		}
	})

	t.Run("Should split live and stopped pinned sessions out of the page in Pinned order", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		h, _ := newMentionHarness(t)
		live := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, live.ID) })
		stopped := createSession(t, h)
		reportSessionStop(t, h, stopped.ID)
		other := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, other.ID) })
		for _, id := range []string{stopped.ID, live.ID} {
			pinned, err := h.manager.Pin(ctx, h.workspaceID, id)
			if err != nil || pinned.PinnedAt == nil {
				t.Fatalf("Pin(%s) = %#v, %v, want a pin", id, pinned, err)
			}
		}
		info, err := h.manager.Status(ctx, live.ID)
		if err != nil || info.PinnedAt == nil || info.State != StateActive {
			t.Fatalf("Status(live pinned) = %#v, %v, want active with its pin", info, err)
		}
		info, err = h.manager.Status(ctx, stopped.ID)
		if err != nil || info.PinnedAt == nil || info.State != StateStopped {
			t.Fatalf("Status(stopped pinned) = %#v, %v, want stopped with its pin", info, err)
		}
		pinnedQuery := ListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: h.workspaceID,
			Pinned:      PinnedOnly,
			Sort:        ListSortPinned,
			Limit:       1,
		}
		first, err := h.manager.ListPage(ctx, pinnedQuery)
		if err != nil || len(first.Sessions) != 1 || first.Sessions[0].ID != live.ID || !first.HasMore ||
			first.Total != 2 {
			t.Fatalf("ListPage(pinned first) = %#v, %v, want the newest pin on top and more", first, err)
		}
		pinnedQuery.Cursor = first.NextCursor
		second, err := h.manager.ListPage(ctx, pinnedQuery)
		if err != nil || len(second.Sessions) != 1 || second.Sessions[0].ID != stopped.ID || second.HasMore {
			t.Fatalf("ListPage(pinned second) = %#v, %v, want the older pin last", second, err)
		}
		layoutScope := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID}
		if err := h.manager.ReorderPinnedSessions(ctx, layoutScope, []string{stopped.ID, live.ID}); err != nil {
			t.Fatalf("ReorderPinnedSessions() error = %v", err)
		}
		pinnedQuery.Cursor, pinnedQuery.Limit = "", 10
		reordered, err := h.manager.ListPage(ctx, pinnedQuery)
		if err != nil || len(reordered.Sessions) != 2 || reordered.Sessions[0].ID != stopped.ID ||
			reordered.Sessions[1].ID != live.ID {
			t.Fatalf("ListPage(pinned reordered) = %#v, %v, want the operator's order", reordered.Sessions, err)
		}
		rest := ListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: h.workspaceID,
			Pinned:      PinnedExclude,
			Limit:       10,
		}
		page, err := h.manager.ListPage(ctx, rest)
		facets, facetsErr := h.manager.CatalogFacets(ctx, rest)
		if err != nil || facetsErr != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != other.ID ||
			facets.Facets.All != 1 {
			t.Fatalf("ListPage(exclude) = %#v, %v facets=%#v, %v, want only the unpinned session",
				page.Sessions, err, facets.Facets, facetsErr)
		}
		if _, err := h.manager.ListPage(ctx, ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, Sort: ListSortPinned,
		}); !errors.Is(err, ErrListQueryInvalid) {
			t.Fatalf("ListPage(sort pinned without only) error = %v, want ErrListQueryInvalid", err)
		}
		unpinned, err := h.manager.Unpin(ctx, h.workspaceID, live.ID)
		if err != nil || unpinned.PinnedAt != nil {
			t.Fatalf("Unpin(live) = %#v, %v, want unpinned", unpinned, err)
		}
		info, err = h.manager.Status(ctx, live.ID)
		if err != nil || info.PinnedAt != nil || info.State != StateActive {
			t.Fatalf("Status(live unpinned) = %#v, %v, want active without a pin", info, err)
		}
		page, err = h.manager.ListPage(ctx, rest)
		if err != nil || len(page.Sessions) != 2 {
			t.Fatalf("ListPage(exclude after unpin) = %#v, %v, want the live session back", page.Sessions, err)
		}
		catalogEvents, cancel, err := h.manager.SubscribeSessionCatalogEvents(
			ctx,
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()
		again, err := h.manager.Unpin(ctx, h.workspaceID, live.ID)
		if err != nil || again.PinnedAt != nil {
			t.Fatalf("Unpin(live again) = %#v, %v, want unpinned", again, err)
		}
		select {
		case event := <-catalogEvents:
			t.Fatalf("unpin of an unpinned session published catalog event %+v", event)
		case <-time.After(200 * time.Millisecond):
		}
	})

	t.Run("Should include the parent of paged workers after unpin", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		const workspace = "ws-read-00"
		const parentID = "sess-read-000"
		for index, state := range []State{StateActive, StateStopped, StateStopped} {
			worker := &Session{
				ID: fmt.Sprintf("worker-%d", index), ProfileID: store.DefaultProfileID,
				WorkspaceID: workspace, AgentName: "coder", Provider: "claude",
				Type: SessionTypeSpawned, State: state, RuntimeStatus: store.SessionRuntimeReady,
				CreatedAt: benchmarkSessionTime.Add(time.Duration(index+1) * time.Minute),
				UpdatedAt: benchmarkSessionTime.Add(time.Duration(index+1) * time.Minute),
				Lineage: &store.SessionLineage{
					ParentSessionID: parentID, RootSessionID: parentID, SpawnDepth: 1,
					Kind: store.LineageKindSpawn, SpawnRole: "worker",
				},
			}
			if err := manager.sessionCatalog.RegisterSession(
				ctx,
				new(sessionCatalogInfoFromRuntime(worker.Info())),
			); err != nil {
				t.Fatal(err)
			}
			if state == StateActive {
				manager.sessions[worker.ID] = worker
			}
		}
		if _, err := manager.Pin(ctx, workspace, parentID); err != nil {
			t.Fatal(err)
		}
		activeQuery := ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: workspace,
			Pinned: PinnedExclude, Sort: ListSortCreated, Limit: 3, IncludeAncestors: true,
		}
		pinnedQuery := activeQuery
		pinnedQuery.Pinned, pinnedQuery.Sort, pinnedQuery.Limit = PinnedOnly, ListSortPinned, 1
		pinnedQuery.IncludeAncestors = false
		pinned, err := manager.ListPage(ctx, pinnedQuery)
		if err != nil || pinned.Total != 1 || len(pinned.Sessions) != 4 || pinned.Sessions[0].ID != parentID {
			t.Fatalf("pinned page = %+v, %v; want one pin with three workers", pinned, err)
		}
		whilePinned, err := manager.ListPage(ctx, activeQuery)
		if err != nil || whilePinned.Total != 0 || len(whilePinned.Sessions) != 0 || len(whilePinned.Ancestors) != 0 {
			t.Fatalf("active page while pinned = %+v, %v; want an empty page", whilePinned, err)
		}
		if _, err := manager.Unpin(ctx, workspace, parentID); err != nil {
			t.Fatal(err)
		}
		active, err := manager.ListPage(ctx, activeQuery)
		if err != nil || active.Total != 4 || len(active.Sessions) != 3 || !active.HasMore || active.NextCursor == "" {
			t.Fatalf("active page after unpin = %+v, %v; want three workers and a continuation", active, err)
		}
		if len(active.Ancestors) != 1 || active.Ancestors[0].ID != parentID || active.Ancestors[0].PinnedAt != nil {
			t.Fatalf("active context = %+v; want the unpinned parent", active.Ancestors)
		}
		for _, row := range active.Sessions {
			if store.HierarchyParentSessionID(row.Lineage) != parentID {
				t.Fatalf("worker %s has lineage %+v; want parent %s", row.ID, row.Lineage, parentID)
			}
		}
		if active.Sessions[2].State != StateActive {
			t.Fatalf("worker %s has state %q; want live overlay", active.Sessions[2].ID, active.Sessions[2].State)
		}
		activeQuery.Cursor = active.NextCursor
		next, err := manager.ListPage(ctx, activeQuery)
		if err != nil || next.HasMore || next.Total != 4 || len(next.Sessions) != 1 ||
			next.Sessions[0].ID != parentID || len(next.Ancestors) != 0 {
			t.Fatalf("next page = %+v, %v; want the parent at its original rank", next, err)
		}
		activeQuery.Cursor, activeQuery.SessionType = "", SessionTypeSpawned
		filtered, err := manager.ListPage(ctx, activeQuery)
		if err != nil || filtered.Total != 3 || len(filtered.Sessions) != 3 || len(filtered.Ancestors) != 0 {
			t.Fatalf("spawned page = %+v, %v; want workers without the filtered parent", filtered, err)
		}
	})

	t.Run("Should drop instance main sessions from the page and its total", func(t *testing.T) {
		t.Parallel()
		catalog := &multiPagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		ordinary, err := h.manager.Create(ctx, new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, ordinary.ID) })
		main, err := h.manager.Create(ctx, new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, main.ID) })
		stoppedAt := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
		catalog.durable = []store.SessionInfo{{
			ID: "stopped-main", ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
			SessionType: "user", State: "stopped", CreatedAt: stoppedAt, UpdatedAt: stoppedAt,
		}}
		query := ListQuery{
			ReadScope:           store.ReadScope{AllProfiles: true},
			WorkspaceID:         h.workspaceID,
			Limit:               MaxListLimit,
			ExcludeInstanceMain: true,
			InstanceMainIDs:     []string{main.ID, "stopped-main"},
		}
		page, err := h.manager.ListPage(ctx, query)
		if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != ordinary.ID {
			t.Fatalf("catalog without mains = %#v, %v", page, err)
		}

		// A non-main root session of the same always-on agent stays visible under
		// HideChildren + ExcludeInstanceMain, while a depth-1 spawned worker stays hidden.
		secondRoot := &Info{
			ID:          "second-always-on-root",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: h.workspaceID,
			AgentName:   main.AgentName,
			Type:        SessionTypeUser,
			State:       StateActive,
		}
		childOfMain := &Info{
			ID:          "child-of-main",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: h.workspaceID,
			AgentName:   "coder",
			Type:        SessionTypeUser,
			State:       StateActive,
			Lineage: &store.SessionLineage{
				Kind:            store.LineageKindSpawn,
				ParentSessionID: main.ID,
				RootSessionID:   main.ID,
				SpawnDepth:      1,
			},
		}
		queryWithHiddenChildren := query
		queryWithHiddenChildren.HideChildren = true
		if !sessionMatchesLineageFilters(secondRoot, &queryWithHiddenChildren) {
			t.Fatal("non-main root session of always-on agent was hidden under HideChildren")
		}
		if sessionMatchesLineageFilters(childOfMain, &queryWithHiddenChildren) {
			t.Fatal("depth-1 child of instance main bypassed HideChildren")
		}
	})

	t.Run("Should drop live automation run sessions from the page and its counts", func(t *testing.T) {
		t.Parallel()
		catalog := &automationRunRecordingSessionCatalog{
			multiPagedRecordingSessionCatalog: &multiPagedRecordingSessionCatalog{
				recordingSessionCatalog: newRecordingSessionCatalog(),
			},
		}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		ordinary, err := h.manager.Create(ctx, new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, ordinary.ID) })
		run, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
			Type:      SessionTypeSystem,
			Origin:    workspaceaccess.Origin{Kind: workspaceaccess.ActorAutomation, ID: "job-1"},
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, run.ID) })
		catalog.hidden = []string{run.ID}
		query := ListQuery{
			ReadScope:         store.ReadScope{AllProfiles: true},
			WorkspaceID:       h.workspaceID,
			Limit:             MaxListLimit,
			ExcludeAutomation: true,
		}
		page, err := h.manager.ListPage(ctx, query)
		if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != ordinary.ID {
			t.Fatalf("default catalog = %#v, %v", page, err)
		}
		facets, err := h.manager.CatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 1 {
			t.Fatalf("default facets = %#v, %v", facets.Facets, err)
		}
		if !slices.Equal(catalog.asked, []string{run.ID}) || !slices.Equal(catalog.initiators, []string{"job-1"}) {
			t.Fatalf(
				"asked = %v with initiators %v, want only the automation-initiated live session and its job",
				catalog.asked,
				catalog.initiators,
			)
		}
		query.ExcludeAutomation = false
		if page, err = h.manager.ListPage(ctx, query); err != nil || page.Total != 2 {
			t.Fatalf("opt-in catalog = %#v, %v", page, err)
		}
	})

	t.Run("Should partition live rows between instance threads and operator rows", func(t *testing.T) {
		t.Parallel()
		catalog := &instanceThreadRecordingSessionCatalog{
			multiPagedRecordingSessionCatalog: &multiPagedRecordingSessionCatalog{
				recordingSessionCatalog: newRecordingSessionCatalog(),
			},
		}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		create := func(parentID string, kind store.LineageKind) string {
			t.Helper()
			opts := CreateOpts{AgentName: "coder", Workspace: h.workspaceID}
			if parentID != "" {
				opts.Lineage = &store.SessionLineage{ParentSessionID: parentID, Kind: kind}
				if kind.Derived() {
					opts.Lineage.OriginAgentName = "coder"
				}
			}
			created, err := h.manager.Create(ctx, &opts)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, created.ID) })
			return created.ID
		}
		main := create("", "")
		ordinary := create("", "")
		fork := create(main, store.LineageKindFork)
		savedChild := create(main, store.LineageKindProvenance)
		// Rows the catalog has not saved yet join through their live thread parent,
		// transitively: a child of the saved child, a continuation of the saved
		// child before its receipt commits, and that continuation's own child.
		unsavedChild := create(savedChild, store.LineageKindProvenance)
		continued := create(savedChild, store.LineageKindContinue)
		grandchild := create(continued, store.LineageKindProvenance)
		catalog.saved = []string{savedChild}
		read := func(mode store.SessionInstanceThreads) ([]string, int) {
			t.Helper()
			query := ListQuery{
				ReadScope:       store.ReadScope{AllProfiles: true},
				WorkspaceID:     h.workspaceID,
				Limit:           MaxListLimit,
				InstanceThreads: mode,
				InstanceMainIDs: []string{main},
			}
			page, err := h.manager.ListPage(ctx, query)
			if err != nil {
				t.Fatalf("%s page: %v", mode, err)
			}
			facets, err := h.manager.CatalogFacets(ctx, query)
			if err != nil {
				t.Fatalf("%s facets: %v", mode, err)
			}
			ids := make([]string, 0, len(page.Sessions))
			for _, info := range page.Sessions {
				ids = append(ids, info.ID)
			}
			if page.Total != len(ids) || facets.Facets.All != len(ids) {
				t.Fatalf("%s total = %d, facets = %d, rows = %v", mode, page.Total, facets.Facets.All, ids)
			}
			slices.Sort(ids)
			return ids, facets.Facets.All
		}
		include, includeAll := read(store.SessionInstanceThreadsInclude)
		only, onlyAll := read(store.SessionInstanceThreadsOnly)
		exclude, excludeAll := read(store.SessionInstanceThreadsExclude)
		wantOnly := []string{main, savedChild, unsavedChild, continued, grandchild}
		wantExclude := []string{ordinary, fork}
		slices.Sort(wantOnly)
		slices.Sort(wantExclude)
		if !slices.Equal(only, wantOnly) || !slices.Equal(exclude, wantExclude) {
			t.Fatalf("only = %v, exclude = %v; want %v and %v", only, exclude, wantOnly, wantExclude)
		}
		union := append(slices.Clone(only), exclude...)
		slices.Sort(union)
		if !slices.Equal(union, include) || onlyAll+excludeAll != includeAll {
			t.Fatalf("only %v + exclude %v do not partition include %v", only, exclude, include)
		}
	})

	t.Run(
		"Should hide verdict-only judges before counting and preserve actionable system sessions",
		func(t *testing.T) {
			t.Parallel()
			catalog := &multiPagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
			h := newHarness(t, WithSessionCatalog(catalog))
			ctx := testutil.Context(t)
			for _, kind := range []Type{SessionTypeUser, SessionTypeSystem} {
				opts := CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Type: kind}
				if kind == SessionTypeSystem {
					opts.RuntimeMode = RuntimeModeVerdictOnly
				}
				created, err := h.manager.Create(ctx, &(opts))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { reportSessionStop(t, h, created.ID) })
			}
			stored := store.SessionInfo{
				ID:            "persisted-judge",
				ProfileID:     store.DefaultProfileID,
				WorkspaceID:   h.workspaceID,
				SessionType:   "system",
				VerdictOnly:   true,
				State:         "stopped",
				StopEscalated: true,
				CreatedAt: time.Date(
					2026,
					10,
					16,
					12,
					0,
					0,
					0,
					time.UTC,
				),
				UpdatedAt: time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC),
			}
			catalog.durable = []store.SessionInfo{stored}
			query := ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID, Limit: 1}
			page, err := h.manager.ListPage(ctx, query)
			if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.HasMore ||
				page.Sessions[0].Type != SessionTypeUser {
				t.Fatalf("default catalog = %#v, %v", page, err)
			}
			summary, err := h.manager.AttentionSummary(ctx, query.ReadScope, nil)
			if err != nil || summary.NeedsYou != 0 || summary.Finished != 0 {
				t.Fatalf("attention = %#v, %v", summary, err)
			}
			actionable, err := h.manager.Create(
				ctx,
				new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem}),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, actionable.ID) })
			query.Limit = MaxListLimit
			visible, err := h.manager.ListPage(ctx, query)
			if err != nil || visible.Total != 2 {
				t.Fatalf("actionable system catalog = %#v, %v", visible, err)
			}
			query.SessionType = SessionTypeSystem
			query.Limit = MaxListLimit
			page, err = h.manager.ListPage(ctx, query)
			if err != nil || page.Total != 3 || len(page.Sessions) != 3 {
				t.Fatalf("audit catalog = %#v, %v", page, err)
			}
		},
	)

	for _, sortKey := range []string{ListSortCreated, ListSortName} {
		t.Run("Should keep "+sortKey+" pages stable across active and durable activity changes", func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			ctx := t.Context()
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			catalog := openManagerInputQueueStore(t)
			registerManagerInputQueueWorkspace(t, catalog, h)
			h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
			cleanupTestManager(t, h.manager)
			active, err := h.manager.Create(
				ctx,
				new(CreateOpts{AgentName: "coder", Name: "Alpha", Workspace: h.workspaceID}),
			)
			if err != nil {
				t.Fatal(err)
			}
			base := active.Info().CreatedAt
			for _, fixture := range []struct {
				id, name string
				offset   time.Duration
			}{
				{"zzz-alpha", "ALPHA", 0}, {"aaa-alpha", "alpha", 0},
				{"unicode-z", "İ", time.Second}, {"unicode-a", "i̇", time.Second},
				{"unnamed", "", 2 * time.Second}, {"zulu", "Zulu", 3 * time.Second},
				{"accent-z", "ÉCLAIR", 4 * time.Second}, {"accent-a", "éclair", 4 * time.Second},
			} {
				info := sessionCatalogInfoFromRuntime(active.Info())
				info.ID, info.Name, info.State = fixture.id, fixture.name, string(StateStopped)
				info.Lineage = nil
				info.CreatedAt = base.Add(fixture.offset)
				info.UpdatedAt = base.Add(-time.Hour)
				if err := catalog.RegisterSession(ctx, &(info)); err != nil {
					t.Fatal(err)
				}
			}
			want := []string{
				"zzz-alpha",
				active.ID,
				"aaa-alpha",
				"unicode-z",
				"unicode-a",
				"unnamed",
				"zulu",
				"accent-z",
				"accent-a",
			}
			if sortKey == ListSortCreated {
				want = []string{
					"accent-z",
					"accent-a",
					"zulu",
					"unnamed",
					"unicode-z",
					"unicode-a",
					"zzz-alpha",
					active.ID,
					"aaa-alpha",
				}
			}
			query := ListQuery{
				ReadScope:   store.ReadScope{AllProfiles: true},
				WorkspaceID: h.workspaceID,
				Sort:        sortKey,
				Limit:       1,
			}
			seen := []string{}
			for index := range want {
				page, err := h.manager.ListPage(ctx, query)
				if err != nil || len(page.Sessions) != 1 || page.Total != len(want) {
					t.Fatalf("page %d = %#v, error=%v", index, page, err)
				}
				seen = append(seen, page.Sessions[0].ID)
				if page.HasMore != (index < len(want)-1) {
					t.Fatalf("page %d has_more=%v", index, page.HasMore)
				}
				query.Cursor = page.NextCursor
				active.mu.Lock()
				active.UpdatedAt = base.Add(time.Duration(index+1) * time.Hour)
				active.PendingClarifyCount = index + 1
				active.mu.Unlock()
				if err := catalog.UpdateSessionState(
					ctx,
					store.SessionStateUpdate{
						ID:        "aaa-alpha",
						State:     string(StateStopped),
						UpdatedAt: base.Add(48 * time.Hour),
					},
				); err != nil {
					t.Fatal(err)
				}
			}
			if !slices.Equal(seen, want) {
				t.Fatalf("stable %s walk = %v, want %v", sortKey, seen, want)
			}
			query.Cursor = ""
			query.WorkspaceID, query.AllWorkspaces = "", true
			query.SearchTitleAgent, query.Search = true, "ALPHA"
			query.Limit = 100
			page, err := h.manager.ListPage(ctx, query)
			if err != nil || page.Total != 3 || len(page.Sessions) != 3 || page.Sessions[0].ID != "zzz-alpha" {
				t.Fatalf("all-workspace search page = %#v, error=%v", page, err)
			}
		})
	}

	t.Run("Should accept pre-upgrade public cursors and fence visible search mode", func(t *testing.T) {
		t.Parallel()
		catalog := &multiPagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		query := ListQuery{
			ReadScope:     store.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			Cursor:        "eyJ2IjoyLCJrIjoic2Vzc2lvbnMiLCJmIjoiWmxPVEdkRkIzaXEzckNZbzhOQTBZeHd2SGZJc3R5Yzd0NWVWTW5sOVdQdyIsInAiOnsiYXR0ZW50aW9uX3JhbmsiOjAsInByaW1hcnlfYXQiOiIyMDI2LTA5LTI5VDEyOjAwOjAwWiIsInNlY29uZGFyeV9hdCI6IjIwMjYtMDktMjlUMTI6MDA6MDBaIiwiY3JlYXRlZF9hdCI6IjIwMjYtMDktMjlUMTI6MDA6MDBaIiwiaWQiOiJsZWdhY3ktc2Vzc2lvbiJ9fQ",
		}
		if _, err := h.manager.ListPage(testutil.Context(t), query); err != nil {
			t.Fatalf("legacy public cursor error=%v", err)
		}
		query.SearchTitleAgent = true
		if _, err := h.manager.ListPage(testutil.Context(t), query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("changed search mode error=%v, want invalid cursor", err)
		}
	})

	t.Run("Should archive only stopped sessions and keep archived sessions directly readable", func(t *testing.T) {
		t.Parallel()

		catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		const attachmentContents = "preserve-on-archive"
		stopped, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder",
			Name:      "archivable",
			Workspace: h.workspaceID,
			Type:      SessionTypeUser,
		}))
		if err != nil {
			t.Fatalf("Create(stopped) error = %v", err)
		}
		if err := h.manager.Stop(ctx, stopped.ID); err != nil {
			t.Fatalf("Stop(stopped) error = %v", err)
		}
		attachmentPath := writeSessionAttachmentFixture(t, h, stopped.ID, attachmentContents)
		catalog.durable = sessionCatalogInfoFromRuntime(stopped.Info())

		archived, err := h.manager.Archive(ctx, h.workspaceID, stopped.ID)
		if err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		if archived.ArchivedAt == nil || archived.State != StateStopped {
			t.Fatalf("Archive() = %#v, want archived stopped session", archived)
		}
		payload, err := os.ReadFile(attachmentPath)
		if err != nil {
			t.Fatalf("ReadFile(attachment after archive) error = %v", err)
		}
		if got := string(payload); got != attachmentContents {
			t.Fatalf("attachment after archive = %q, want %q", got, attachmentContents)
		}
		defaultPage, err := h.manager.ListPage(
			ctx,
			ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID},
		)
		if err != nil {
			t.Fatalf("ListPage(default) error = %v", err)
		}
		if defaultPage.Total != 0 || len(defaultPage.Sessions) != 0 {
			t.Fatalf("ListPage(default) = %#v, want archived session excluded", defaultPage)
		}
		archivedPage, err := h.manager.ListPage(ctx, ListQuery{ReadScope: store.ReadScope{AllProfiles: true},
			WorkspaceID: h.workspaceID,
			Archive:     ArchiveOnly,
		})
		if err != nil {
			t.Fatalf("ListPage(archived) error = %v", err)
		}
		if archivedPage.Total != 1 || len(archivedPage.Sessions) != 1 ||
			archivedPage.Sessions[0].ArchivedAt == nil {
			t.Fatalf("ListPage(archived) = %#v, want archived session", archivedPage)
		}
		status, err := h.manager.Status(ctx, stopped.ID)
		if err != nil || status.ArchivedAt == nil {
			t.Fatalf("Status(archived) = %#v, %v, want direct-readable archive marker", status, err)
		}
		if _, err := h.manager.Resume(ctx, stopped.ID); !errors.Is(err, ErrSessionArchived) {
			t.Fatalf("Resume(archived) error = %v, want ErrSessionArchived", err)
		}
		restored, err := h.manager.Unarchive(ctx, h.workspaceID, stopped.ID)
		if err != nil || restored.ArchivedAt != nil {
			t.Fatalf("Unarchive() = %#v, %v, want restored session", restored, err)
		}

		active := createSession(t, h)
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), active.ID); stopErr != nil &&
				!errors.Is(stopErr, ErrSessionNotFound) {
				t.Errorf("Stop(active cleanup) error = %v", stopErr)
			}
		})
		if _, err := h.manager.Archive(ctx, h.workspaceID, active.ID); !errors.Is(
			err,
			ErrSessionArchiveRequiresStopped,
		) {
			t.Fatalf("Archive(active) error = %v, want ErrSessionArchiveRequiresStopped", err)
		}
	})

	t.Run("Should stop and archive a live session in one archive-with-stop call", func(t *testing.T) {
		t.Parallel()

		catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		active := createSession(t, h)

		archived, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, active.ID)
		if err != nil {
			t.Fatalf("ArchiveWithStop(active) error = %v", err)
		}
		if archived.ArchivedAt == nil || archived.State != StateStopped {
			t.Fatalf("ArchiveWithStop(active) = %#v, want stopped archived session", archived)
		}
		status, err := h.manager.Status(ctx, active.ID)
		if err != nil || status.State != StateStopped || status.ArchivedAt == nil {
			t.Fatalf("Status(after archive-with-stop) = %#v, %v, want stopped archived session", status, err)
		}
		again, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, active.ID)
		if err != nil || again.ArchivedAt == nil {
			t.Fatalf("ArchiveWithStop(archived) = %#v, %v, want idempotent archive", again, err)
		}
	})

	t.Run("Should stop live family members the parent stop leaves running before archiving", func(t *testing.T) {
		t.Parallel()

		paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		catalog := &familyArchiveCatalog{pagedRecordingSessionCatalog: paged, members: map[string][]string{}}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		parent := createSession(t, h)
		// A completed subagent keeps its session live until the reaper stops it;
		// the parent's stop cascade skips it.
		child := createSession(t, h)
		catalog.setMembers(parent.ID, child.ID)

		archived, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, parent.ID)
		if err != nil {
			t.Fatalf("ArchiveWithStop(parent with live member) error = %v", err)
		}
		if archived.ArchivedAt == nil || archived.State != StateStopped {
			t.Fatalf("ArchiveWithStop(parent) = %#v, want stopped archived parent", archived)
		}
		status, err := h.manager.Status(ctx, child.ID)
		if err != nil || status.State != StateStopped {
			t.Fatalf("Status(family member) = %#v, %v, want stopped", status, err)
		}
	})

	t.Run("Should leave the session unarchived when the stop before archiving fails", func(t *testing.T) {
		t.Parallel()

		catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		// A durable live row without a runtime the manager can stop.
		catalog.sessions["sess-orphan-live"] = store.SessionInfo{
			ID: "sess-orphan-live", WorkspaceID: h.workspaceID, AgentName: "coder",
			State: string(StateActive), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}

		_, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, "sess-orphan-live")
		if !errors.Is(err, ErrSessionArchiveStopFailed) {
			t.Fatalf("ArchiveWithStop(unstoppable) error = %v, want ErrSessionArchiveStopFailed", err)
		}
		if row := catalog.sessions["sess-orphan-live"]; row.ArchivedAt != nil {
			t.Fatalf("catalog row after failed stop = %#v, want unarchived", row)
		}
	})

	for _, tc := range []struct {
		name  string
		limit int
		want  int
	}{
		{"Should stop up to four siblings at once and keep children behind parents", 0, 4},
		{"Should apply the selected limit to sibling stops", 2, 2},
		{"Should permit one sibling stop at a time", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				manager := new(Manager)
				WithTreeStopConcurrency(tc.limit)(manager)
				parent := t.Context()
				rows := []store.SessionInfo{
					{ID: "a"},
					{ID: "b"},
					{ID: "c"},
					{ID: "d"},
					{ID: "e"},
					{ID: "grandchild", TreeParentID: "a"},
				}
				levels := deleteStopLevels(rows, nil)
				if len(levels) != 2 || len(levels[0]) != 5 || !slices.Equal(levels[1], []string{"grandchild"}) {
					t.Fatalf("levels=%v", levels)
				}
				entered := make(chan string, len(rows))
				release := make(chan struct{})
				done := make(chan []error, 1)
				failure := errors.New("stop failed")
				go func() {
					done <- manager.stopTreeBatch(parent, levels[0], func(ctx context.Context, id string, committed func()) error {
						if ctx != parent {
							t.Error("the stop callback did not receive the parent context")
						}
						entered <- id
						committed()
						<-release
						if id == "c" {
							return failure
						}
						return nil
					})
				}()
				synctest.Wait()
				if len(entered) != tc.want {
					t.Errorf("concurrent stops=%d, want %d", len(entered), tc.want)
				}
				close(release)
				if results := <-done; len(results) != 5 || !errors.Is(results[2], failure) || len(entered) != 5 {
					t.Fatalf("results=%v", results)
				}
			})
		})
	}
	t.Run("Should drain accepted stops and admit no sibling after a refusal", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			entered := make(chan string, 3)
			release := make(chan struct{})
			done := make(chan []error, 1)
			refusal := errors.New("refused stop")
			go func() {
				stop := func(_ context.Context, id string, committed func()) error {
					entered <- id
					if id == "second" {
						return refusal
					}
					committed()
					<-release
					return nil
				}
				done <- new(Manager).stopTreeBatch(t.Context(), []string{"first", "second", "third"}, stop)
			}()
			synctest.Wait()
			if len(entered) != 2 || <-entered != "first" || <-entered != "second" || len(done) != 0 {
				t.Error("the refusal must leave the third sibling active and wait for the first")
			}
			close(release)
			if results := <-done; len(results) != 2 || results[0] != nil || !errors.Is(results[1], refusal) {
				t.Fatalf("attempted stops = %v, want a success and a refusal", results)
			}
		})
	})

	t.Run("Should select one archive member with a concurrency limit of one", func(t *testing.T) {
		t.Parallel()
		paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: paged, members: map[string][]string{},
		}}
		h := newHarness(t, WithSessionCatalog(catalog), WithTreeStopConcurrency(1))
		parent, child, sibling := createSession(t, h), createSession(t, h), createSession(t, h)
		catalog.setMembers(parent.ID, child.ID, sibling.ID)
		members, err := h.manager.archiveStopBatch(t.Context(), &archiveRequiresStoppedError{
			sessionID: parent.ID, workspaceID: h.workspaceID, tree: catalog, member: child.ID,
		}, nil)
		if err != nil || !slices.Equal(members, []string{child.ID}) {
			t.Fatalf("archive batch = %v, %v, want only %s", members, err, child.ID)
		}
		tree, err := h.manager.ArchiveWithChildren(
			t.Context(),
			h.workspaceID,
			parent.ID,
			ArchiveTreeOptions{Stop: true},
		)
		if err != nil || tree.Root.ArchivedAt == nil || len(tree.Descendants) != 2 {
			t.Fatalf("archive with sequential stops = %#v, %v", tree, err)
		}
	})
	t.Run("Should archive live children with the parent only on the explicit opt-in", func(t *testing.T) {
		t.Parallel()

		paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: paged, members: map[string][]string{},
		}}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		parent := createSession(t, h)
		child := createSession(t, h)
		sibling := createSession(t, h)
		catalog.setMembers(parent.ID, child.ID, sibling.ID)
		other := createSession(t, h)
		lonely, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, other.ID)
		if err != nil || lonely.ArchivedAt == nil {
			t.Fatalf("ArchiveWithStop(no children) = %#v, %v", lonely, err)
		}

		if _, err := h.manager.ArchiveWithChildren(ctx, h.workspaceID, parent.ID, ArchiveTreeOptions{}); !errors.Is(
			err, ErrSessionArchiveRequiresStopped) {
			t.Fatalf("ArchiveWithChildren(no stop) error = %v, want a live refusal", err)
		}
		tree, err := h.manager.ArchiveWithChildren(ctx, h.workspaceID, parent.ID, ArchiveTreeOptions{Stop: true})
		if err != nil {
			t.Fatalf("ArchiveWithChildren(stop) error = %v", err)
		}
		if tree.Root.ArchivedAt == nil || len(tree.Descendants) != 2 || tree.Descendants[0].ArchivedAt == nil ||
			tree.Descendants[1].ArchivedAt == nil {
			t.Fatalf("ArchiveWithChildren(stop) = %#v, want parent and children archived", tree)
		}
		if status, err := h.manager.Status(ctx, sibling.ID); err != nil || status.State != StateStopped {
			t.Fatalf("sibling=%+v err=%v", status, err)
		}
		status, err := h.manager.Status(ctx, child.ID)
		if err != nil || status.State != StateStopped {
			t.Fatalf("Status(child) = %#v, %v, want stopped", status, err)
		}
	})

	t.Run("Should leave later siblings active when an archive stop hook refuses", func(t *testing.T) {
		t.Parallel()
		h, parent, sibling, refusal := newTreeStopRefusalHarness(t)
		_, err := h.manager.ArchiveWithChildren(t.Context(), h.workspaceID, parent.ID, ArchiveTreeOptions{Stop: true})
		if !errors.Is(err, ErrSessionArchiveStopFailed) || !errors.Is(err, refusal) {
			t.Fatalf("archive refusal = %v", err)
		}
		info, err := h.manager.Status(t.Context(), sibling.ID)
		if err != nil || info.State != StateActive || info.ArchivedAt != nil {
			t.Fatalf("later sibling = %#v, %v, want active and unarchived", info, err)
		}
	})

	t.Run("Should archive nothing in the tree when a child stop fails", func(t *testing.T) {
		t.Parallel()

		paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: paged, members: map[string][]string{},
		}}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		parent := createSession(t, h)
		catalog.sessions["sess-orphan-live"] = store.SessionInfo{
			ID: "sess-orphan-live", WorkspaceID: h.workspaceID, AgentName: "coder",
			State: string(StateActive), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		catalog.setMembers(parent.ID, "sess-orphan-live")

		_, err := h.manager.ArchiveWithChildren(ctx, h.workspaceID, parent.ID, ArchiveTreeOptions{Stop: true})
		if !errors.Is(err, ErrSessionArchiveStopFailed) {
			t.Fatalf("ArchiveWithChildren(unstoppable child) error = %v, want ErrSessionArchiveStopFailed", err)
		}
		for _, id := range []string{parent.ID, "sess-orphan-live"} {
			if row := catalog.sessions[id]; row.ArchivedAt != nil {
				t.Fatalf("catalog row %s after failed stop = %#v, want unarchived", id, row)
			}
		}
	})

	t.Run("Should treat onboarding as an ordinary user agent name", func(t *testing.T) {
		t.Parallel()

		catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		resolved, err := h.resolver.Resolve(ctx, h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve(workspace) error = %v", err)
		}
		resolved.Agents = append(resolved.Agents, compozyconfig.AgentDef{
			Name:     "onboarding",
			Provider: "claude",
			Prompt:   "Internal onboarding.",
		})
		h.resolver.upsert(&resolved)

		onboarding, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "onboarding",
			Workspace: h.workspaceID,
			Type:      SessionTypeUser,
		}))
		if err != nil {
			t.Fatalf("Create(onboarding) error = %v", err)
		}
		user, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
			Type:      SessionTypeUser,
		}))
		if err != nil {
			t.Fatalf("Create(user) error = %v", err)
		}
		for _, created := range []*Session{onboarding, user} {
			t.Cleanup(func() {
				if stopErr := h.manager.Stop(testutil.Context(t), created.ID); stopErr != nil &&
					!errors.Is(stopErr, ErrSessionNotFound) {
					t.Errorf("Stop(%q) error = %v", created.ID, stopErr)
				}
			})
		}

		if got, want := onboarding.Info().Type, SessionTypeUser; got != want {
			t.Errorf("onboarding session type = %q, want %q", got, want)
		}
		if got, want := readMeta(t, onboarding.MetaPath()).SessionType, string(SessionTypeUser); got != want {
			t.Errorf("onboarding metadata session type = %q, want %q", got, want)
		}
		if got, want := user.Info().Type, SessionTypeUser; got != want {
			t.Errorf("user session type = %q, want %q", got, want)
		}

		userPage, err := h.manager.ListPage(ctx, ListQuery{ReadScope: store.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			State:         string(StateActive),
			SessionType:   SessionTypeUser,
			Sort:          ListSortRecent,
		})
		if err != nil {
			t.Fatalf("ListPage(user) error = %v", err)
		}
		if userPage.Total != 2 || len(userPage.Sessions) != 2 {
			t.Errorf("ListPage(user) = %#v, want onboarding and coder sessions", userPage)
		}

		allPage, err := h.manager.ListPage(ctx, ListQuery{ReadScope: store.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			State:         string(StateActive),
			Sort:          ListSortRecent,
		})
		if err != nil {
			t.Fatalf("ListPage(all) error = %v", err)
		}
		allIDs := make([]string, 0, len(allPage.Sessions))
		for _, info := range allPage.Sessions {
			allIDs = append(allIDs, info.ID)
		}
		if allPage.Total != 2 || !slices.Contains(allIDs, onboarding.ID) || !slices.Contains(allIDs, user.ID) {
			t.Errorf("ListPage(all) = %#v, want onboarding %q and user %q", allPage, onboarding.ID, user.ID)
		}
	})

	t.Run("Should page the active and durable union from the indexed projection", func(t *testing.T) {
		t.Parallel()

		catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		active, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "catalog active",
			Workspace: h.workspaceID,
			Type:      SessionTypeUser,
		}))
		if err != nil {
			t.Fatalf("Create(active) error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), active.ID); stopErr != nil &&
				!errors.Is(stopErr, ErrSessionNotFound) {
				t.Errorf("Stop(active cleanup) error = %v", stopErr)
			}
		})
		stopped, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "catalog stopped",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create(stopped) error = %v", err)
		}
		if err := h.manager.Stop(testutil.Context(t), stopped.ID); err != nil {
			t.Fatalf("Stop(stopped) error = %v", err)
		}
		internal, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "catalog internal",
			Workspace: h.workspaceID,
			Type:      SessionTypeSystem,
		}))
		if err != nil {
			t.Fatalf("Create(internal) error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), internal.ID); stopErr != nil &&
				!errors.Is(stopErr, ErrSessionNotFound) {
				t.Errorf("Stop(internal cleanup) error = %v", stopErr)
			}
		})
		stoppedInfo := stopped.Info()
		stoppedInfo.ACPOptions = []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}}
		stoppedInfo.SelectedRuntime = &RuntimeSelection{
			Provider:        "cursor",
			Model:           "grok-4.6",
			ReasoningEffort: "xhigh",
			Speed:           speedpkg.SpeedFast,
			ACPOptions: []acp.SessionConfigOptionSelection{{
				ID: "thinking", BoolValue: new(true),
			}},
		}
		stoppedInfo.RuntimeSelectionRevision = 3
		catalog.durable = sessionCatalogInfoFromRuntime(stoppedInfo)
		metaReads := 0
		h.manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			metaReads++
			return store.ReadSessionMeta(path)
		}
		h.resolver.mu.Lock()
		resolverCallsBefore := len(h.resolver.resolveCalls)
		h.resolver.mu.Unlock()

		query := ListQuery{ReadScope: store.ReadScope{AllProfiles: true},
			WorkspaceID: h.workspaceID,
			SessionType: SessionTypeUser,
			AgentName:   "coder",
			Search:      "CATALOG",
			Sort:        ListSortRecent,
			Limit:       1,
		}
		first, err := h.manager.ListPage(testutil.Context(t), query)
		if err != nil {
			t.Fatalf("ListPage(first) error = %v", err)
		}
		if first.Total != 2 || len(first.Sessions) != 1 || !first.HasMore || first.NextCursor == "" {
			t.Fatalf("ListPage(first) = %#v, want one of two sessions with next cursor", first)
		}
		if !slices.Contains(catalog.lastQuery.ExcludeIDs, active.ID) {
			t.Fatalf("PageSessions().ExcludeIDs = %#v, want active id %q", catalog.lastQuery.ExcludeIDs, active.ID)
		}
		if catalog.lastQuery.SessionType != string(SessionTypeUser) {
			t.Fatalf("PageSessions().SessionType = %q, want %q", catalog.lastQuery.SessionType, SessionTypeUser)
		}

		query.Cursor = first.NextCursor
		second, err := h.manager.ListPage(testutil.Context(t), query)
		if err != nil {
			t.Fatalf("ListPage(second) error = %v", err)
		}
		if second.Total != 2 || len(second.Sessions) != 1 || second.HasMore {
			t.Fatalf("ListPage(second) = %#v, want final one-of-two page", second)
		}
		ids := []string{first.Sessions[0].ID, second.Sessions[0].ID}
		if !slices.Contains(ids, active.ID) || !slices.Contains(ids, stopped.ID) {
			t.Fatalf("paged ids = %#v, want active %q and durable %q", ids, active.ID, stopped.ID)
		}
		for _, page := range []ListPage{first, second} {
			for _, info := range page.Sessions {
				if info.ID != stopped.ID {
					continue
				}
				if info.Workspace != "" {
					t.Fatalf("projected stopped info = %#v, want no meta-only workspace path", info)
				}
				if len(info.ACPOptions) != 1 || info.ACPOptions[0].ValueID != "plan" {
					t.Fatalf("projected stopped ACP options = %#v, want mode=plan", info.ACPOptions)
				}
				if info.SelectedRuntime == nil || info.SelectedRuntime.Provider != "cursor" ||
					info.SelectedRuntime.Model != "grok-4.6" ||
					info.SelectedRuntime.ReasoningEffort != "xhigh" ||
					info.SelectedRuntime.Speed != speedpkg.SpeedFast || info.RuntimeSelectionRevision != 3 {
					t.Fatalf(
						"projected stopped selection = %#v revision %d, want Grok 4.6 xhigh fast at revision 3",
						info.SelectedRuntime,
						info.RuntimeSelectionRevision,
					)
				}
				if len(info.SelectedRuntime.ACPOptions) != 1 ||
					info.SelectedRuntime.ACPOptions[0].BoolValue == nil ||
					!*info.SelectedRuntime.ACPOptions[0].BoolValue {
					t.Fatalf("projected stopped selected ACP options = %#v, want thinking=true",
						info.SelectedRuntime.ACPOptions)
				}
			}
		}
		if metaReads != 0 {
			t.Fatalf("session metadata reads = %d, want zero for catalog pages", metaReads)
		}
		h.resolver.mu.Lock()
		resolverCallsAfter := len(h.resolver.resolveCalls)
		h.resolver.mu.Unlock()
		if resolverCallsAfter != resolverCallsBefore {
			t.Fatalf(
				"workspace resolver calls = %d after catalog pages, want unchanged %d",
				resolverCallsAfter,
				resolverCallsBefore,
			)
		}

		callsBeforeMismatch := catalog.calls
		query.Search = "different"
		if _, err := h.manager.ListPage(testutil.Context(t), query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("ListPage(query mismatch) error = %v, want ErrListCursorInvalid", err)
		}
		query.Search = "catalog"
		query.WorkspaceID = "ws-foreign"
		if _, err := h.manager.ListPage(testutil.Context(t), query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("ListPage(workspace mismatch) error = %v, want ErrListCursorInvalid", err)
		}
		query.WorkspaceID = h.workspaceID
		query.WorktreeID = "wt-foreign"
		if _, err := h.manager.ListPage(testutil.Context(t), query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("ListPage(worktree mismatch) error = %v, want ErrListCursorInvalid", err)
		}
		query.WorktreeID = ""
		query.SessionType = SessionTypeSystem
		if _, err := h.manager.ListPage(testutil.Context(t), query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("ListPage(type mismatch) error = %v, want ErrListCursorInvalid", err)
		}
		query.SessionType = SessionTypeUser
		query.Cursor = "not-an-opaque-cursor"
		if _, err := h.manager.ListPage(testutil.Context(t), query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("ListPage(malformed cursor) error = %v, want ErrListCursorInvalid", err)
		}
		if catalog.calls != callsBeforeMismatch {
			t.Fatalf("PageSessions calls after mismatched cursors = %d, want %d", catalog.calls, callsBeforeMismatch)
		}
	})

	t.Run("Should restore active detail health and resumable catalog truth after attach expiry", func(t *testing.T) {
		t.Parallel()

		clock := newSessionHealthTestClock(time.Date(2026, 7, 11, 14, 0, 0, 0, time.UTC))
		catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithNow(clock.Now), WithSessionCatalog(catalog))
		active := createSession(t, h)
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), active.ID); stopErr != nil &&
				!errors.Is(stopErr, ErrSessionNotFound) {
				t.Errorf("Stop(active cleanup) error = %v", stopErr)
			}
		})
		attach, err := h.manager.AttachSession(testutil.Context(t), store.SessionAttachRequest{
			SessionID:  active.ID,
			AttachedTo: "uds:operator",
			Now:        clock.Now(),
			TTL:        time.Minute,
		})
		if err != nil {
			t.Fatalf("AttachSession() error = %v", err)
		}

		locked, err := h.manager.ListPage(testutil.Context(t), ListQuery{ReadScope: store.ReadScope{AllProfiles: true},
			WorkspaceID: h.workspaceID,
			Resumable:   true,
		})
		if err != nil {
			t.Fatalf("ListPage(locked resumable) error = %v", err)
		}
		if locked.Total != 0 || len(locked.Sessions) != 0 {
			t.Fatalf("ListPage(locked resumable) = %#v, want empty", locked)
		}

		clock.Set(attach.AttachExpiresAt.Add(time.Second))
		status, err := h.manager.Status(testutil.Context(t), active.ID)
		if err != nil {
			t.Fatalf("Status(after expiry) error = %v", err)
		}
		if status.AttachedTo != "" || status.AttachExpiresAt != nil || !AttachableForInfo(status, clock.Now()) {
			t.Fatalf("Status(after expiry) = %#v, want normalized attachable session", status)
		}
		resumable, err := h.manager.ListPage(
			testutil.Context(t),
			ListQuery{ReadScope: store.ReadScope{AllProfiles: true},
				WorkspaceID: h.workspaceID,
				Resumable:   true,
			},
		)
		if err != nil {
			t.Fatalf("ListPage(after expiry) error = %v", err)
		}
		if resumable.Total != 1 || len(resumable.Sessions) != 1 || resumable.Sessions[0].ID != active.ID ||
			resumable.Sessions[0].AttachedTo != "" || resumable.Sessions[0].AttachExpiresAt != nil {
			t.Fatalf("ListPage(after expiry) = %#v, want active session unlocked", resumable)
		}
		healthByID, err := h.manager.SessionHealthForPage(testutil.Context(t), resumable.Sessions)
		if err != nil {
			t.Fatalf("SessionHealthForPage(after expiry) error = %v", err)
		}
		if !healthByID[active.ID].Attachable {
			t.Fatalf("SessionHealthForPage(after expiry) = %#v, want attachable", healthByID[active.ID])
		}
	})
}

func TestManagerAggregateSessionsByAgent(t *testing.T) {
	t.Parallel()

	t.Run("Should overlay live sessions onto exact durable workspace metrics", func(t *testing.T) {
		t.Parallel()

		baseAt := time.Date(2026, 7, 12, 14, 0, 0, 0, time.UTC)
		clock := newSessionHealthTestClock(baseAt)
		catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithNow(clock.Now), WithSessionCatalog(catalog))
		active, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "live coder",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create(active) error = %v", err)
		}
		t.Cleanup(func() {
			if stopErr := h.manager.Stop(testutil.Context(t), active.ID); stopErr != nil &&
				!errors.Is(stopErr, ErrSessionNotFound) {
				t.Errorf("Stop(active cleanup) error = %v", stopErr)
			}
		})
		lastActivityAt := baseAt.Add(20 * time.Second)
		catalog.agentMetrics = []store.SessionAgentMetrics{{
			AgentName:      "coder",
			Total:          1,
			Failed:         1,
			RuntimeSeconds: 12,
			LastActivityAt: lastActivityAt,
		}}
		clock.Set(baseAt.Add(30 * time.Second))

		metrics, err := h.manager.AggregateSessionsByAgent(
			testutil.Context(t),
			store.ReadScope{AllProfiles: true},
			h.workspaceID,
		)
		if err != nil {
			t.Fatalf("AggregateSessionsByAgent() error = %v", err)
		}
		coder := metrics["coder"]
		if coder.Total != 2 || coder.Active != 1 || coder.Failed != 1 ||
			coder.RuntimeSeconds != 42 || !coder.LastActivityAt.Equal(lastActivityAt) {
			t.Fatalf(
				"AggregateSessionsByAgent() = %#v, want coder total=2 active=1 failed=1 runtime=42 last=%s",
				metrics,
				lastActivityAt,
			)
		}
		if catalog.lastAgentMetricsQuery.WorkspaceID != h.workspaceID ||
			!slices.Contains(catalog.lastAgentMetricsQuery.ExcludeIDs, active.ID) ||
			!slices.Contains(catalog.lastAgentMetricsQuery.ExcludeSpawnRoles, SpawnRoleAutoTitle) {
			t.Fatalf(
				"AggregateSessionsByAgent() query = %#v, want workspace and live/internal exclusions",
				catalog.lastAgentMetricsQuery,
			)
		}
		globalMetrics, err := h.manager.AggregateSessionsByAgent(t.Context(), store.ReadScope{AllProfiles: true}, "")
		if err != nil || globalMetrics["coder"] != coder || catalog.lastAgentMetricsQuery.WorkspaceID != "" {
			t.Fatalf("Global live overlay = %#v, error %v, want the same exact aggregate", globalMetrics, err)
		}
	})
}

func TestAutomationRunCandidateNamesFamilyMembers(t *testing.T) {
	t.Parallel()

	automation := string(workspaceaccess.ActorAutomation)
	tests := []struct {
		name string
		info store.SessionInfo
		want store.SessionAutomationRunCandidate
		ok   bool
	}{
		{
			name: "root run",
			info: store.SessionInfo{ID: "run", InitiatorKind: automation, InitiatorID: "job-1"},
			want: store.SessionAutomationRunCandidate{ID: "run", InitiatorID: "job-1"},
			ok:   true,
		},
		{
			name: "spawned child",
			info: store.SessionInfo{
				ID: "child", InitiatorKind: automation, InitiatorID: "job-1",
				Lineage: &store.SessionLineage{
					ParentSessionID: "run", RootSessionID: "run", Kind: store.LineageKindSpawn,
				},
			},
			want: store.SessionAutomationRunCandidate{ID: "child", InitiatorID: "job-1", FamilyRootID: "run"},
			ok:   true,
		},
		{
			name: "fork",
			info: store.SessionInfo{
				ID: "fork", InitiatorKind: automation, InitiatorID: "job-1",
				Lineage: &store.SessionLineage{
					ParentSessionID: "run", RootSessionID: "run", Kind: store.LineageKindFork,
				},
			},
		},
		{
			name: "operator session",
			info: store.SessionInfo{ID: "mine", InitiatorKind: string(workspaceaccess.ActorHuman)},
		},
	}
	for _, tt := range tests {
		t.Run("Should classify "+tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := automationRunCandidate(&tt.info)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("candidate = %#v, %v; want %#v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestNormalizeListQueryFinishedAutomationScope(t *testing.T) {
	t.Parallel()

	base := ListQuery{
		ReadScope:                 store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID:               "ws-1",
		ExcludeFinishedAutomation: true,
		ExcludeAutomation:         true,
	}
	tests := []struct {
		name    string
		mutate  func(*ListQuery)
		exclude bool
	}{
		{name: "default list", mutate: func(*ListQuery) {}, exclude: true},
		{name: "attention chip", mutate: func(q *ListQuery) { q.AttentionOnly = true }, exclude: true},
		{name: "board column", mutate: func(q *ListQuery) { q.Columns = []string{"done"} }, exclude: true},
		{name: "search", mutate: func(q *ListQuery) { q.Search = "weekly" }},
		{name: "type", mutate: func(q *ListQuery) { q.SessionType = SessionTypeSystem }},
		{name: "parent", mutate: func(q *ListQuery) { q.ParentSessionID = "sess-parent" }},
		{name: "root", mutate: func(q *ListQuery) { q.RootSessionID = "sess-root" }},
		{name: "archive", mutate: func(q *ListQuery) { q.Archive = ArchiveOnly }},
		{name: "later", mutate: func(q *ListQuery) { q.Later = LaterOnly }},
	}
	for _, tt := range tests {
		t.Run("Should scope the exclusion for "+tt.name, func(t *testing.T) {
			t.Parallel()
			query := base
			tt.mutate(&query)
			normalized, err := normalizeListQuery(query)
			if err != nil {
				t.Fatal(err)
			}
			if normalized.ExcludeFinishedAutomation != tt.exclude || normalized.ExcludeAutomation != tt.exclude {
				t.Fatalf(
					"exclude finished = %v, exclude all = %v, want %v",
					normalized.ExcludeFinishedAutomation,
					normalized.ExcludeAutomation,
					tt.exclude,
				)
			}
		})
	}

	t.Run("Should keep folder cursors within their partition", func(t *testing.T) {
		t.Parallel()
		query := ListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-one",
			Sort:        ListSortCreated,
			Folder:      "sfold-one",
		}
		fingerprint, err := sessionListFingerprintForQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		query.Cursor, err = encodeSessionListCursor(
			fingerprint, store.SessionCatalogPosition{
				ID: "last", CreatedAt: benchmarkSessionTime, PrimaryAt: benchmarkSessionTime,
				SecondaryAt: benchmarkSessionTime,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := sessionListPageCursor(query); err != nil {
			t.Fatalf("cursor rejected by its own folder: %v", err)
		}
		query.Folder = store.SessionCatalogRootFolder
		if _, _, err := sessionListPageCursor(query); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("cursor in a different folder = %v, want ErrListCursorInvalid", err)
		}
	})

	t.Run("Should keep facets on the default population while searching", func(t *testing.T) {
		t.Parallel()
		query := base
		query.Search = "weekly"
		normalized, err := normalizeCatalogFacetQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		if !normalized.ExcludeFinishedAutomation || !normalized.ExcludeAutomation {
			t.Fatal("facets lost the default population")
		}
	})

	t.Run("Should bind the population to the cursor without breaking older cursors", func(t *testing.T) {
		t.Parallel()
		plain := ListQuery{WorkspaceID: "ws-1"}
		older, err := sessionListFingerprintForQuery(plain)
		if err != nil {
			t.Fatal(err)
		}
		excluded, err := sessionListFingerprintForQuery(base)
		if err != nil {
			t.Fatal(err)
		}
		allAutomation, err := sessionListFingerprintForQuery(ListQuery{WorkspaceID: "ws-1", ExcludeAutomation: true})
		if err != nil {
			t.Fatal(err)
		}
		if older == excluded || older == allAutomation || excluded == allAutomation {
			t.Fatal("a cursor must not cross populations")
		}
	})
}

func TestSessionMatchesListQuery(t *testing.T) {
	t.Parallel()
	t.Run("Should keep live remote subagents when the list hides local subagents", func(t *testing.T) {
		t.Parallel()
		q := ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, Subagents: "exclude"}
		row := &Info{
			ID:    "remote",
			Type:  SessionTypeSpawned,
			State: StateActive,
			Lineage: &store.SessionLineage{
				Kind:          store.LineageKindSpawn,
				RootSessionID: "remote",
				SpawnDepth:    1,
				SpawnRole:     store.SubagentSpawnRole,
			},
			StartedBy: store.SessionStartedBy{Kind: "computer", ComputerID: "source"},
		}
		if !sessionMatchesListQuery(row, &q, benchmarkSessionTime) {
			t.Fatal("remote subagent disappeared")
		}
		row.StartedBy.Kind = "session"
		if sessionMatchesListQuery(row, &q, benchmarkSessionTime) {
			t.Fatal("local subagent appeared")
		}
	})

	base := &Info{
		ID:          "sess-visible",
		Name:        "Review launch",
		AgentName:   "coder",
		Provider:    "codex",
		WorkspaceID: "ws-alpha",
		WorktreeID:  "wt-alpha",
		Type:        SessionTypeUser,
		State:       StateActive,
	}
	now := time.Date(2026, 7, 10, 15, 0, 0, 0, time.UTC)

	t.Run("Should match direct work identities and exclude child rollups", func(t *testing.T) {
		t.Parallel()
		info := &Info{
			ID:          "root",
			WorkspaceID: "ws",
			linkedWork: []LinkedWorkItem{
				{Branch: "direct", PRNumber: 42},
				{Branch: "child-work", PRNumber: 73, SourceSessionID: "child"},
			},
		}
		for _, c := range []struct {
			search string
			want   bool
		}{{"direct", true}, {"42", true}, {"#42", true}, {"child-work", false}, {"73", false}, {"#73", false}} {
			if got := sessionMatchesListQuery(
				info,
				&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, Search: c.search},
				benchmarkSessionTime,
			); got != c.want {
				t.Errorf("search=%s matched=%v want=%v", c.search, got, c.want)
			}
		}
	})

	t.Run("Should match visible Unicode casing for active catalog rows", func(t *testing.T) {
		t.Parallel()
		for _, match := range []struct{ title, agent, query string }{
			{title: "ΟΣ", agent: "coder", query: "ος"},
			{title: "Visible", agent: "İ", query: "i̇"},
			{title: "ος", agent: "coder", query: "ΟΣ"},
			{title: "Visible", agent: "i̇", query: "İ"},
		} {
			info := *base
			info.Name = match.title
			info.AgentName = match.agent
			query, err := normalizeListQuery(
				ListQuery{
					ReadScope:        store.ReadScope{AllProfiles: true},
					AllWorkspaces:    true,
					SearchTitleAgent: true,
					Search:           match.query,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if !sessionMatchesListQuery(&info, &query, now) {
				t.Fatalf("visible title=%q agent=%q query=%q did not match", match.title, match.agent, match.query)
			}
		}
	})

	t.Run("Should apply exact workspace state agent and literal search filters", func(t *testing.T) {
		t.Parallel()

		if !sessionMatchesListQuery(base, &ListQuery{ReadScope: store.ReadScope{AllProfiles: true},
			WorkspaceID: "ws-alpha",
			WorktreeID:  "wt-alpha",
			State:       "active",
			SessionType: SessionTypeUser,
			AgentName:   "coder",
			Search:      "review",
		}, now) {
			t.Fatal("sessionMatchesListQuery() = false, want exact filters to match")
		}
		for _, query := range []ListQuery{
			{WorkspaceID: "ws-foreign"},
			{WorktreeID: "wt-foreign"},
			{State: "stopped"},
			{SessionType: SessionTypeSystem},
			{AgentName: "reviewer"},
			{Search: "missing"},
		} {
			query.ReadScope = store.ReadScope{AllProfiles: true}
			if sessionMatchesListQuery(base, &query, now) {
				t.Fatalf("sessionMatchesListQuery(%#v) = true, want false", query)
			}
		}
	})

	t.Run("Should hide daemon-owned internal sessions before the page cut", func(t *testing.T) {
		t.Parallel()

		for _, role := range []string{SpawnRoleAutoTitle} {
			internal := *base
			internal.Lineage = &store.SessionLineage{SpawnRole: role}
			if sessionMatchesListQuery(&internal, &ListQuery{ReadScope: store.ReadScope{AllProfiles: true}}, now) {
				t.Fatalf("sessionMatchesListQuery(%s) = true, want false", role)
			}
		}
	})

	t.Run("Should apply parent and root lineage filters", func(t *testing.T) {
		t.Parallel()

		child := *base
		child.ID = "sess-child"
		child.Lineage = &store.SessionLineage{
			ParentSessionID: "sess-root",
			RootSessionID:   "sess-root",
			SpawnDepth:      1,
		}
		if !sessionMatchesListQuery(
			&child,
			&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, ParentSessionID: "sess-root"},
			now,
		) {
			t.Fatal("sessionMatchesListQuery(parent) = false, want provenance child match")
		}
		if !sessionMatchesListQuery(
			&child,
			&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, RootSessionID: "sess-root"},
			now,
		) {
			t.Fatal("sessionMatchesListQuery(root) = false, want descendant match")
		}
		if sessionMatchesListQuery(
			&child,
			&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, ParentSessionID: "sess-other"},
			now,
		) {
			t.Fatal("sessionMatchesListQuery(foreign parent) = true, want false")
		}
		if !sessionMatchesListQuery(
			base,
			&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, RootSessionID: base.ID},
			now,
		) {
			t.Fatal("sessionMatchesListQuery(own root) = false, want root session to match its own tree")
		}
		if sessionMatchesListQuery(
			base,
			&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, ParentSessionID: "sess-root"},
			now,
		) {
			t.Fatal("sessionMatchesListQuery(rootless parent) = true, want false")
		}
	})

	t.Run("Should leave out a session's own tree before the page cut", func(t *testing.T) {
		t.Parallel()

		scope := store.ReadScope{AllProfiles: true}
		descendant := *base
		descendant.ID = "sess-descendant"
		descendant.Lineage = &store.SessionLineage{
			ParentSessionID: "sess-child", RootSessionID: "sess-root", SpawnDepth: 2,
		}
		root := *base
		root.ID = "sess-root"
		for name, info := range map[string]*Info{"root itself": &root, "descendant": &descendant} {
			if sessionMatchesListQuery(info, &ListQuery{ReadScope: scope, ExcludeRootSessionID: "sess-root"}, now) {
				t.Fatalf("sessionMatchesListQuery(exclude_root, %s) = true, want false", name)
			}
		}
		if !sessionMatchesListQuery(base, &ListQuery{ReadScope: scope, ExcludeRootSessionID: "sess-root"}, now) {
			t.Fatal("sessionMatchesListQuery(exclude_root, unrelated) = false, want a session outside the tree")
		}
	})

	t.Run("Should apply resumable eligibility before the page cut", func(t *testing.T) {
		t.Parallel()

		if !sessionMatchesListQuery(
			base,
			&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, Resumable: true},
			now,
		) {
			t.Fatal("sessionMatchesListQuery(resumable) = false, want attachable active session")
		}
		locked := *base
		locked.AttachedTo = "uds:123"
		expiresAt := now.Add(time.Hour)
		locked.AttachExpiresAt = &expiresAt
		if sessionMatchesListQuery(
			&locked,
			&ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, Resumable: true},
			now,
		) {
			t.Fatal("sessionMatchesListQuery(locked resumable) = true, want false")
		}
	})
}

func TestNormalizeListQuery(t *testing.T) {
	t.Parallel()
	t.Run("Should bind cursors to canonical board columns and child visibility", func(t *testing.T) {
		t.Parallel()
		base := ListQuery{
			ReadScope:     store.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			Columns:       []string{"done", "in_review"},
		}
		query, err := normalizeListQuery(base)
		if err != nil {
			t.Fatal(err)
		}
		fingerprint, err := sessionListFingerprintForQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		cursor, err := encodeSessionListCursor(
			fingerprint,
			store.SessionCatalogPosition{ID: "cursor-row", PrimaryAt: now, SecondaryAt: now, CreatedAt: now},
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name    string
			columns []string
			hide    bool
			reject  bool
		}{
			{"same columns reordered", []string{"in_review", "done"}, false, false},
			{"different column", []string{"working"}, false, true},
			{"children excluded", base.Columns, true, true},
		} {
			changed := base
			changed.Columns, changed.HideChildren = tc.columns, tc.hide
			changed, err = normalizeListQuery(changed)
			if err != nil {
				t.Fatal(err)
			}
			key, err := sessionListFingerprintForQuery(changed)
			if err != nil {
				t.Fatal(err)
			}
			_, err = decodeSessionListCursor(cursor, key, changed.Sort)
			if tc.reject != errors.Is(err, ErrListCursorInvalid) {
				t.Fatalf("%s cursor: %v", tc.name, err)
			}
		}
		base.Columns = []string{"blocked"}
		if _, err := normalizeListQuery(base); !errors.Is(err, ErrListQueryInvalid) {
			t.Fatalf("invalid column: %v", err)
		}
	})

	t.Run("Should normalize defaults and case-insensitive search", func(t *testing.T) {
		t.Parallel()

		query, err := normalizeListQuery(
			ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Search: "  Review  "},
		)
		if err != nil {
			t.Fatalf("normalizeListQuery() error = %v", err)
		}
		if query.Search != "review" || query.Sort != ListSortRecent || query.Limit != DefaultListLimit {
			t.Fatalf("normalizeListQuery() = %#v, want normalized search/sort/limit", query)
		}
	})

	for _, testCase := range []struct {
		name  string
		query ListQuery
		want  string
	}{
		{name: "state", query: ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, State: "unknown"}, want: "unsupported state"},
		{name: "type", query: ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, SessionType: "unknown"}, want: "unsupported type"},
		{name: "sort", query: ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Sort: "oldest"}, want: "unsupported sort"},
		{name: "negative limit", query: ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Limit: -1}, want: "limit must be between"},
		{name: "oversized limit", query: ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Limit: MaxListLimit + 1}, want: "limit must be between"},
		{name: "missing scope", query: ListQuery{ReadScope: store.ReadScope{AllProfiles: true}}, want: "choose exactly one workspace or all workspaces"},
		{name: "conflicting scope", query: ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: "ws-alpha", AllWorkspaces: true}, want: "choose exactly one workspace or all workspaces"},
	} {
		t.Run("Should reject invalid "+testCase.name, func(t *testing.T) {
			t.Parallel()

			_, err := normalizeListQuery(testCase.query)
			if !errors.Is(err, ErrListQueryInvalid) {
				t.Fatalf("normalizeListQuery(%#v) error = %v, want ErrListQueryInvalid", testCase.query, err)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("normalizeListQuery(%#v) error = %v, want %q", testCase.query, err, testCase.want)
			}
		})
	}
}

func TestManagerAttentionCatalogUsesCanonicalBadgesAcrossPages(t *testing.T) {
	t.Parallel()

	t.Run("Should report working profiles across workspaces without counting subagents", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 0, 2)
		db := manager.sessionCatalog.(*globaldb.GlobalDB)
		execSessionListFixture(t.Context(), t, db, `
INSERT INTO sessions (id, profile_id, name, agent_name, workspace_id, state, lineage_kind,
 parent_session_id, spawn_role, created_at, updated_at)
VALUES
 ('root', ?, 'Root', 'coder', 'ws-read-00', 'active', '', NULL, NULL, ?, ?),
 ('child', ?, 'Child', 'coder', 'ws-read-00', 'starting', 'spawn', 'root', 'subagent', ?, ?),
 ('other', ?, 'Other', 'coder', 'ws-read-01', 'starting', '', NULL, NULL, ?, ?)
`, sessionListFixtureOwners(3)...)
		assertWorking := func(signals store.SessionInstanceSignals, want ...string) {
			t.Helper()
			summary, err := manager.AttentionSummary(t.Context(), store.ReadScope{AllProfiles: true}, signals)
			if err != nil || summary.WorkingProfileIDs == nil || !slices.Equal(summary.WorkingProfileIDs, want) {
				t.Fatalf("working profiles = %#v, %v, want %v", summary.WorkingProfileIDs, err, want)
			}
		}
		assertWorking(nil, store.DefaultProfileID)
		execSessionListFixture(t.Context(), t, db, "UPDATE sessions SET state = 'stopped' WHERE id = 'other'")
		assertWorking(nil)
		execSessionListFixture(t.Context(), t, db, "UPDATE sessions SET instance_id = 'inst' WHERE id = 'root'")
		assertWorking(store.SessionInstanceSignals{"root": {
			InstanceID: "inst", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
			AgentName: "coder", Column: string(BoardWorking),
		}}, store.DefaultProfileID)
		manager.sessions["live"] = &Session{
			ID: "live", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-01",
			AgentName: "coder", Provider: "claude", State: StateStarting, CreatedAt: benchmarkSessionTime,
		}
		assertWorking(nil, store.DefaultProfileID)
	})

	t.Run("Should count live attention without reading board data", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 0, 2)
		db := manager.sessionCatalog.(*globaldb.GlobalDB)
		ctx := t.Context()
		execSessionListFixture(ctx, t, db, `
INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, pending_permission_count, created_at, updated_at)
VALUES ('live', ?, 'coder', 'ws-read-00', 'active', 1, ?, ?),
       ('saved', ?, 'coder', 'ws-read-01', 'stopped', 1, ?, ?)`, sessionListFixtureOwners(2)...)
		reader := &pullRequestQueryReader{repositories: map[string]string{"ws-read-00": "example.com/a/b"}}
		branches := &linkedWorkQueryStore{}
		manager.ConfigurePullRequests(reader, branches)
		manager.sessions["live"] = &Session{
			ID: "live", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00", AgentName: "coder",
			State: StateActive, InstanceID: "inst", LastSettledRevision: 2, CreatedAt: benchmarkSessionTime,
		}
		manager.sessions["foreign"] = &Session{
			ID: "foreign", ProfileID: "other", WorkspaceID: "ws-read-01", AgentName: "coder",
			State: StateActive, PendingClarifyCount: 1, CreatedAt: benchmarkSessionTime,
		}
		for i := range MaxListLimit + 1 {
			id := fmt.Sprintf("idle-%d", i)
			manager.sessions[id] = &Session{
				ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-01", AgentName: "coder",
				State: StateActive, CreatedAt: benchmarkSessionTime,
			}
		}
		signals := store.SessionInstanceSignals{"live": {
			InstanceID: "inst", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
			AgentName: "coder", Column: string(BoardWorking),
		}}
		summary, err := manager.AttentionSummary(ctx, store.ReadScope{ProfileID: store.DefaultProfileID}, signals)
		if err != nil {
			t.Fatal(err)
		}
		want := []store.WorkspaceAttentionSummary{
			{WorkspaceID: "ws-read-00", Finished: 1},
			{WorkspaceID: "ws-read-01", NeedsYou: 1},
		}
		if summary.NeedsYou != 1 || summary.Finished != 1 || !slices.Equal(summary.ByWorkspace, want) ||
			!slices.Equal(summary.WorkingProfileIDs, []string{store.DefaultProfileID}) {
			t.Fatalf("attention summary = %+v, want one live finish and one stored approval", summary)
		}
		if reader.repoCalls != 0 || reader.calls != 0 || branches.familyCalls != 0 {
			t.Fatalf("board reads = %d repositories, %d pull requests, %d families, want none",
				reader.repoCalls, reader.calls, branches.familyCalls)
		}
	})

	t.Run("Should return exact summary counts beyond one catalog page", func(t *testing.T) {
		t.Parallel()

		catalog := &multiPagedRecordingSessionCatalog{
			recordingSessionCatalog: newRecordingSessionCatalog(),
			durable:                 attentionCatalogFixtures(105),
		}
		h := newHarness(t, WithSessionCatalog(catalog))

		summary, err := h.manager.AttentionSummary(
			testutil.Context(t),
			store.ReadScope{AllProfiles: true},
			nil,
		)
		if err != nil {
			t.Fatalf("AttentionSummary() error = %v", err)
		}
		if got, want := summary.NeedsYou, 50; got != want {
			t.Fatalf("AttentionSummary().NeedsYou = %d, want %d", got, want)
		}
		if got, want := summary.Finished, 25; got != want {
			t.Fatalf("AttentionSummary().Finished = %d, want %d", got, want)
		}
		if got, want := len(summary.ByWorkspace), 3; got != want {
			t.Fatalf("AttentionSummary().ByWorkspace length = %d, want %d", got, want)
		}
		if catalog.calls != 0 || catalog.facetCalls != 1 {
			t.Fatalf(
				"row calls=%d metadata calls=%d, want zero rows and one metadata query",
				catalog.calls,
				catalog.facetCalls,
			)
		}
		if got := []string{
			summary.ByWorkspace[0].WorkspaceID,
			summary.ByWorkspace[1].WorkspaceID,
			summary.ByWorkspace[2].WorkspaceID,
		}; !slices.Equal(got, []string{"ws-a", "ws-b", "ws-c"}) {
			t.Fatalf("summary workspace order = %#v, want stable workspace order", got)
		}
	})

	t.Run("Should page exact badge matches with a stable attention cursor", func(t *testing.T) {
		t.Parallel()

		catalog := &multiPagedRecordingSessionCatalog{
			recordingSessionCatalog: newRecordingSessionCatalog(),
			durable:                 attentionCatalogFixtures(105),
		}
		h := newHarness(t, WithSessionCatalog(catalog))
		ctx := testutil.Context(t)
		query := ListQuery{
			ReadScope:     store.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			Badges:        []Badge{BadgeDone},
			Limit:         13,
		}
		first, err := h.manager.ListPage(ctx, query)
		if err != nil {
			t.Fatalf("ListPage(first) error = %v", err)
		}
		if first.Total != 25 || len(first.Sessions) != 13 || !first.HasMore || first.NextCursor == "" {
			t.Fatalf("ListPage(first) = %#v, want 13 of 25 with continuation", first)
		}
		query.Cursor = first.NextCursor
		second, err := h.manager.ListPage(ctx, query)
		if err != nil {
			t.Fatalf("ListPage(second) error = %v", err)
		}
		if second.Total != 25 || len(second.Sessions) != 12 || second.HasMore || second.NextCursor != "" {
			t.Fatalf("ListPage(second) = %#v, want remaining 12", second)
		}
		seen := make(map[string]struct{}, 25)
		for _, page := range [][]*Info{first.Sessions, second.Sessions} {
			for _, info := range page {
				if got := BadgeForInfo(info); got != BadgeDone {
					t.Fatalf("BadgeForInfo(%q) = %q, want %q", info.ID, got, BadgeDone)
				}
				if _, duplicate := seen[info.ID]; duplicate {
					t.Fatalf("session %q appeared on both cursor pages", info.ID)
				}
				seen[info.ID] = struct{}{}
			}
		}
	})

	t.Run("Should keep attention classes ordered across cursor pages", func(t *testing.T) {
		t.Parallel()

		base := time.Date(2026, 8, 15, 21, 0, 0, 0, time.UTC)
		changed := func(offset time.Duration) *time.Time {
			return new(base.Add(offset))
		}
		catalog := &multiPagedRecordingSessionCatalog{
			recordingSessionCatalog: newRecordingSessionCatalog(),
			durable: []store.SessionInfo{
				{
					ID: "sess-quiet-newest", AgentName: "coder", WorkspaceID: "ws-a",
					SessionType: string(SessionTypeUser), State: string(StateActive),
					Attention: &store.SessionAttention{AttentionChangedAt: changed(7 * time.Minute)},
					CreatedAt: base, UpdatedAt: base.Add(7 * time.Minute),
				},
				{
					ID:          "sess-prompting-unseen",
					AgentName:   "coder",
					WorkspaceID: "ws-a",
					SessionType: string(SessionTypeUser),
					State:       string(StateActive),
					Liveness: &store.SessionLivenessMeta{
						Activity: &store.SessionActivityMeta{TurnID: "turn-active"},
					},
					Attention: &store.SessionAttention{
						LastSettledRevision: 1,
						AttentionChangedAt:  changed(6 * time.Minute),
					},
					CreatedAt: base,
					UpdatedAt: base.Add(6 * time.Minute),
				},
				{
					ID:          "sess-stalled-unseen",
					AgentName:   "coder",
					WorkspaceID: "ws-a",
					SessionType: string(SessionTypeUser),
					State:       string(StateActive),
					Liveness: &store.SessionLivenessMeta{
						StallState:  store.SessionStallStateDetected,
						StallReason: "stalled",
					},
					Attention: &store.SessionAttention{
						LastSettledRevision: 1,
						AttentionChangedAt:  changed(5 * time.Minute),
					},
					CreatedAt: base,
					UpdatedAt: base.Add(5 * time.Minute),
				},
				{
					ID:          "sess-finished",
					AgentName:   "coder",
					WorkspaceID: "ws-a",
					SessionType: string(SessionTypeUser),
					State:       string(StateActive),
					Attention: &store.SessionAttention{
						LastSettledRevision: 1,
						AttentionChangedAt:  changed(4 * time.Minute),
					},
					CreatedAt: base,
					UpdatedAt: base.Add(4 * time.Minute),
				},
				{
					ID:          "sess-needs-input",
					AgentName:   "coder",
					WorkspaceID: "ws-a",
					SessionType: string(SessionTypeUser),
					State:       string(StateActive),
					Attention: &store.SessionAttention{
						PendingClarifyCount: 1,
						AttentionChangedAt:  changed(3 * time.Minute),
					},
					CreatedAt: base,
					UpdatedAt: base.Add(3 * time.Minute),
				},
				{
					ID:          "sess-needs-auth",
					AgentName:   "coder",
					WorkspaceID: "ws-a",
					SessionType: string(SessionTypeUser),
					State:       string(StateActive),
					Attention: &store.SessionAttention{
						PendingPermissionCount: 1,
						AttentionChangedAt:     changed(2 * time.Minute),
					},
					CreatedAt: base,
					UpdatedAt: base.Add(2 * time.Minute),
				},
				{
					ID: "sess-failed", AgentName: "coder", WorkspaceID: "ws-a",
					SessionType: string(SessionTypeUser), State: string(StateStopped),
					Failure:   &store.SessionFailure{Kind: store.FailurePrompt},
					Attention: &store.SessionAttention{AttentionChangedAt: changed(time.Minute)},
					CreatedAt: base, UpdatedAt: base.Add(time.Minute),
				},
			},
		}
		h := newHarness(t, WithSessionCatalog(catalog))
		query := ListQuery{
			ReadScope:     store.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			Sort:          ListSortAttention,
			Limit:         3,
		}
		ids := func(infos []*Info) []string {
			result := make([]string, 0, len(infos))
			for _, info := range infos {
				result = append(result, info.ID)
			}
			return result
		}

		first, err := h.manager.ListPage(testutil.Context(t), query)
		if err != nil {
			t.Fatalf("ListPage(first) error = %v", err)
		}
		if got, want := ids(
			first.Sessions,
		), []string{
			"sess-needs-input",
			"sess-needs-auth",
			"sess-failed",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("ListPage(first) ids = %#v, want %#v", got, want)
		}
		if !first.HasMore || first.NextCursor == "" {
			t.Fatalf("ListPage(first) = %#v, want continuation", first)
		}

		query.Cursor = first.NextCursor
		second, err := h.manager.ListPage(testutil.Context(t), query)
		if err != nil {
			t.Fatalf("ListPage(second) error = %v", err)
		}
		if got, want := ids(
			second.Sessions,
		), []string{
			"sess-finished",
			"sess-quiet-newest",
			"sess-prompting-unseen",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("ListPage(second) ids = %#v, want %#v", got, want)
		}
		if !second.HasMore || second.NextCursor == "" {
			t.Fatalf("ListPage(second) = %#v, want continuation", second)
		}

		query.Cursor = second.NextCursor
		third, err := h.manager.ListPage(testutil.Context(t), query)
		if err != nil {
			t.Fatalf("ListPage(third) error = %v", err)
		}
		if got, want := ids(third.Sessions), []string{"sess-stalled-unseen"}; !slices.Equal(got, want) {
			t.Fatalf("ListPage(third) ids = %#v, want %#v", got, want)
		}
		if third.HasMore || third.NextCursor != "" {
			t.Fatalf("ListPage(third) = %#v, want final page", third)
		}
	})
}

type multiPagedRecordingSessionCatalog struct {
	*recordingSessionCatalog
	durable    []store.SessionInfo
	calls      int
	facetCalls int
}

// automationRunRecordingSessionCatalog names the live rows the durable
// automation rule hides; the store suite owns the rule itself.
type automationRunRecordingSessionCatalog struct {
	*multiPagedRecordingSessionCatalog
	hidden     []string
	asked      []string
	initiators []string
}

// instanceThreadRecordingSessionCatalog answers thread membership for the rows
// it has saved; the store suite owns the thread walk itself.
type instanceThreadRecordingSessionCatalog struct {
	*multiPagedRecordingSessionCatalog
	saved []string
}

func (c *instanceThreadRecordingSessionCatalog) InstanceThreadMembers(
	_ context.Context, mainIDs []string, candidateIDs []string,
) ([]store.SessionInstanceThreadMember, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	members := make([]store.SessionInstanceThreadMember, 0, len(candidateIDs))
	for _, id := range candidateIDs {
		if slices.Contains(mainIDs, id) || slices.Contains(c.saved, id) {
			info := c.sessions[id]
			members = append(members, store.SessionInstanceThreadMember{
				ID: id, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID,
			})
		}
	}
	return members, nil
}

func (c *automationRunRecordingSessionCatalog) AutomationRunSessionIDs(
	_ context.Context,
	candidates []store.SessionAutomationRunCandidate,
) ([]string, error) {
	hidden := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		id := candidate.ID
		if !slices.Contains(c.asked, id) {
			c.asked = append(c.asked, id)
			c.initiators = append(c.initiators, candidate.InitiatorID)
		}
		if slices.Contains(c.hidden, id) {
			hidden = append(hidden, id)
		}
	}
	return hidden, nil
}

func (c *multiPagedRecordingSessionCatalog) SessionCatalogFacets(
	_ context.Context,
	query store.SessionCatalogPageQuery,
) (store.SessionCatalogFacetResult, error) {
	c.facetCalls++
	result := store.SessionCatalogFacetResult{}
	workspaces := map[string]store.SessionCatalogFacets{}
	for index := range c.durable {
		info := &c.durable[index]
		if slices.Contains(query.ExcludeIDs, info.ID) ||
			query.Overlay != nil && slices.Contains(query.Overlay.FacetIDs, info.ID) {
			continue
		}
		if query.Archive == store.SessionArchiveExclude && info.ArchivedAt != nil ||
			query.Archive == store.SessionArchiveOnly && info.ArchivedAt == nil {
			continue
		}
		if query.WorkspaceID != "" && info.WorkspaceID != query.WorkspaceID {
			continue
		}
		if (query.ExcludeVerdictOnly && info.SessionType == "system" && info.VerdictOnly) ||
			slices.Contains(query.ExcludeSessionTypes, info.SessionType) ||
			(query.SessionType != "" && info.SessionType != query.SessionType) {
			continue
		}
		badge := BadgeForInfo(InfoFromCatalog(info))
		addSessionFacet(&result.Facets, badge)
		counts := workspaces[info.WorkspaceID]
		addSessionFacet(&counts, badge)
		workspaces[info.WorkspaceID] = counts
	}
	for id, counts := range workspaces {
		result.ByWorkspace = append(
			result.ByWorkspace,
			store.WorkspaceSessionCatalogFacets{WorkspaceID: id, Facets: counts},
		)
	}
	return result, nil
}

func (c *multiPagedRecordingSessionCatalog) PageSessions(
	_ context.Context,
	query store.SessionCatalogPageQuery,
) (store.SessionCatalogPage, error) {
	c.calls++
	excluded := make(map[string]struct{}, len(query.ExcludeIDs))
	for _, id := range query.ExcludeIDs {
		excluded[id] = struct{}{}
	}
	candidates := make([]store.SessionInfo, 0, len(c.durable))
	for index := range c.durable {
		info := &c.durable[index]
		if _, skip := excluded[info.ID]; skip {
			continue
		}
		archived := info.ArchivedAt != nil
		if query.Archive == store.SessionArchiveExclude && archived ||
			query.Archive == store.SessionArchiveOnly && !archived {
			continue
		}
		if (query.ExcludeVerdictOnly && info.SessionType == "system" && info.VerdictOnly) ||
			slices.Contains(query.ExcludeSessionTypes, info.SessionType) ||
			(query.SessionType != "" && info.SessionType != query.SessionType) {
			continue
		}
		badge := BadgeForInfo(InfoFromCatalog(info))
		if query.AttentionOnly && ClassForBadge(badge) != AttentionNeedsYou {
			continue
		}
		if len(query.Badges) > 0 && !slices.Contains(query.Badges, string(badge)) {
			continue
		}
		candidates = append(candidates, *info)
	}
	slices.SortFunc(candidates, func(a, b store.SessionInfo) int {
		return compareSessionCatalogPosition(
			sessionCatalogPosition(&a, query.Sort),
			sessionCatalogPosition(&b, query.Sort),
		)
	})
	total := len(candidates)
	if query.After != nil {
		filtered := candidates[:0]
		for index := range candidates {
			info := &candidates[index]
			if compareSessionCatalogPosition(sessionCatalogPosition(info, query.Sort), *query.After) > 0 {
				filtered = append(filtered, *info)
			}
		}
		candidates = filtered
	}
	if len(candidates) > query.Limit {
		candidates = candidates[:query.Limit]
	}
	return store.SessionCatalogPage{Sessions: candidates, Total: total}, nil
}

func attentionCatalogFixtures(count int) []store.SessionInfo {
	base := time.Date(2026, 8, 15, 20, 0, 0, 0, time.UTC)
	infos := make([]store.SessionInfo, 0, count)
	for index := range count {
		workspaceID := []string{"ws-a", "ws-b", "ws-c"}[index%3]
		changedAt := base.Add(time.Duration(index/2) * time.Second)
		info := store.SessionInfo{
			ID:          fmt.Sprintf("sess-attention-%03d", index),
			Name:        fmt.Sprintf("Attention %03d", index),
			AgentName:   "coder",
			WorkspaceID: workspaceID,
			SessionType: string(SessionTypeUser),
			State:       string(StateActive),
			Attention:   &store.SessionAttention{AttentionChangedAt: &changedAt},
			CreatedAt:   base.Add(-time.Duration(index) * time.Minute),
			UpdatedAt:   base.Add(time.Duration(index) * time.Second),
		}
		switch {
		case index < 40:
			info.Attention.PendingPermissionCount = 1
		case index < 50:
			info.Attention.PendingClarifyCount = 1
		case index < 75:
			info.Attention.AttentionRevision = 1
			info.Attention.LastSettledRevision = 1
		}
		infos = append(infos, info)
	}
	return infos
}

type pagedRecordingSessionCatalog struct {
	*recordingSessionCatalog
	durable               store.SessionInfo
	agentMetrics          []store.SessionAgentMetrics
	lastQuery             store.SessionCatalogPageQuery
	lastAgentMetricsQuery store.SessionAgentMetricsQuery
	calls                 int
}

func (c *pagedRecordingSessionCatalog) PageSessions(
	_ context.Context,
	query store.SessionCatalogPageQuery,
) (store.SessionCatalogPage, error) {
	c.calls++
	c.lastQuery = query
	if c.durable.ID == "" {
		return store.SessionCatalogPage{}, nil
	}
	archived := c.durable.ArchivedAt != nil
	if (query.Archive == store.SessionArchiveExclude && archived) ||
		(query.Archive == store.SessionArchiveOnly && !archived) {
		return store.SessionCatalogPage{}, nil
	}
	page := store.SessionCatalogPage{Total: 1}
	position := sessionCatalogPosition(&c.durable, query.Sort)
	if query.After == nil || compareSessionCatalogPosition(position, *query.After) > 0 {
		page.Sessions = []store.SessionInfo{c.durable}
	}
	return page, nil
}

func (c *pagedRecordingSessionCatalog) SetSessionArchived(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	archived bool,
) (store.SessionInfo, error) {
	updated, err := c.recordingSessionCatalog.SetSessionArchived(ctx, workspaceID, sessionID, archived)
	if err != nil {
		return store.SessionInfo{}, err
	}
	if c.durable.ID == sessionID {
		c.durable = updated
	}
	return updated, nil
}

func (c *pagedRecordingSessionCatalog) AggregateSessionsByAgent(
	_ context.Context,
	query store.SessionAgentMetricsQuery,
) ([]store.SessionAgentMetrics, error) {
	c.lastAgentMetricsQuery = query
	return append([]store.SessionAgentMetrics(nil), c.agentMetrics...), nil
}

func TestManagerStatusReturnsActiveAndStoredSessions(t *testing.T) {
	t.Parallel()
	// Invariant: authority reads fail closed; only operational failures warn. Owner: session queries.
	for _, tc := range []struct {
		name string
		err  error
		warn bool
	}{
		{"Should preserve list and status when authority resolution fails", errors.New("workspace config unavailable"), true},
		{"Should preserve list and status without warning for a canceled authority read", fmt.Errorf("workspace read: %w", context.Canceled), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := createSession(t, h)
			var logs bytes.Buffer
			h.manager.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			h.manager.SetMCPAuthorityResolver(
				lineageAuthorityFunc(func(context.Context, string) (store.SessionPermissionPolicy, error) {
					return store.SessionPermissionPolicy{}, tc.err
				}),
			)
			info, err := h.manager.Status(t.Context(), active.ID)
			if err != nil || info.ID != active.ID || len(info.Lineage.EffectiveMCPServers) != 0 {
				t.Fatalf("status=%+v err=%v", info, err)
			}
			infos, err := h.manager.ListAll(t.Context())
			if err != nil || len(infos) != 1 || infos[0].ID != active.ID {
				t.Fatalf("list=%+v err=%v", infos, err)
			}
			if err := h.manager.Stop(t.Context(), active.ID); err != nil {
				t.Fatal(err)
			}
			info, err = h.manager.Status(t.Context(), active.ID)
			if err != nil || info.State != StateStopped {
				t.Fatalf("stopped status=%+v err=%v", info, err)
			}
			if warned := strings.Contains(logs.String(), "session.mcp_authority_unavailable"); warned != tc.warn {
				t.Fatalf("authority warning = %v, want %v: %s", warned, tc.warn, logs.String())
			}
		})
	}

	h := newHarness(t)
	session := createSession(t, h)

	info, err := h.manager.Status(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Status(active) error = %v", err)
	}
	if got := info.State; got != StateActive {
		t.Fatalf("Status(active).State = %q, want %q", got, StateActive)
	}

	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	info, err = h.manager.Status(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Status(stopped) error = %v", err)
	}
	if got := info.State; got != StateStopped {
		t.Fatalf("Status(stopped).State = %q, want %q", got, StateStopped)
	}

	var nilCtx context.Context
	if _, err := h.manager.Status(nilCtx, session.ID); err == nil {
		t.Fatal("Status(nil, id) error = nil, want non-nil")
	}
	if _, err := h.manager.Status(testutil.Context(t), "   "); err == nil {
		t.Fatal("Status(blank id) error = nil, want non-nil")
	}
	if _, err := h.manager.Status(testutil.Context(t), "missing"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("Status(missing) error = %v, want ErrSessionNotFound", err)
	}
}

func TestManagerStatusReturnsDurableAttentionForStoppedSession(t *testing.T) {
	t.Parallel()

	t.Run("Should read retained legacy attention without reconciling during status reads", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		h := newHarness(t)
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown(initial manager) error = %v", err)
		}
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)

		target := createSession(t, h)
		if err := h.manager.Stop(ctx, target.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		if _, err := h.manager.createPendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID:     "interaction-status-restart",
			SessionID:         target.ID,
			Kind:              store.PendingInteractionKindPermission,
			ProviderRequestID: "request-status-restart",
			TurnID:            "turn-status-restart",
			Title:             "Allow the command?",
			CreatedAt:         time.Date(2026, 8, 16, 15, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("createPendingInteraction() error = %v", err)
		}
		info, err := h.manager.Status(ctx, target.ID)
		if err != nil {
			t.Fatalf("Status(stopped with attention) error = %v", err)
		}
		if got := info.PendingPermissionCount; got != 1 {
			t.Fatalf("Status(stopped with attention).PendingPermissionCount = %d, want 1", got)
		}
		if got := BadgeForInfo(info); got != BadgeWaitingForAuth {
			t.Fatalf("BadgeForInfo(Status(stopped with attention)) = %q, want %q", got, BadgeWaitingForAuth)
		}
	})
}

func TestManagerStatusRejectsTraversalSessionID(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	escapedID := createEscapedStoredSession(t, h)

	info, err := h.manager.Status(testutil.Context(t), "../"+escapedID)
	if !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("Status(traversal) error = %v, want ErrSessionNotFound", err)
	}
	if info != nil {
		t.Fatalf("Status(traversal) info = %#v, want nil", info)
	}
}

func TestNormalizeStoredSessionIDRejectsWindowsDriveRelativePath(t *testing.T) {
	t.Parallel()

	if _, err := normalizeStoredSessionID("C:escape"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("normalizeStoredSessionID(windows drive-relative) error = %v, want ErrSessionNotFound", err)
	}
}

func TestManagerStatusReadsDoNotRepublishSettledSessions(t *testing.T) {
	t.Parallel()

	t.Run("Should read a stopped session repeatedly without reprojecting or waking the catalog", func(t *testing.T) {
		t.Parallel()
		// Inactive reads republish only when the durable catalog projection changes.
		catalog := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionCatalog(catalog))
		registerManagerInputQueueWorkspace(t, catalog, h)
		session := createSession(t, h)
		events, err := h.manager.Prompt(testutil.Context(t), session.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, events)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		catalogEvents, cancel, err := h.manager.SubscribeSessionCatalogEvents(
			testutil.Context(t),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()

		for range 3 {
			info, err := h.manager.Status(testutil.Context(t), session.ID)
			if err != nil || info.State != StateStopped {
				t.Fatalf("Status(stopped) = %#v, %v", info, err)
			}
		}
		if _, err := h.manager.ListAll(testutil.Context(t)); err != nil {
			t.Fatalf("ListAll() error = %v", err)
		}
		select {
		case event := <-catalogEvents:
			t.Fatalf("settled session read republished catalog event %+v", event)
		case <-time.After(200 * time.Millisecond):
		}
	})
}

func TestManagerStoredStatusUnlessSettled(t *testing.T) {
	t.Parallel()
	// Invariant: supervision skips re-reading unchanged stopped metadata, and any replaced
	// metadata or live session goes back through the full stored read. Owner: session queries.
	t.Run("Should reuse a stopped proof until the metadata file is replaced", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		session := createSession(t, h)
		if err := h.manager.Stop(t.Context(), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		var reads atomic.Int32
		h.manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			reads.Add(1)
			return store.ReadSessionMeta(path)
		}

		info, settled, err := h.manager.StoredStatusUnlessSettled(t.Context(), session.ID)
		if err != nil || settled || info == nil || info.State != StateStopped || reads.Load() != 1 {
			t.Fatalf("first read info=%+v settled=%v reads=%d err=%v", info, settled, reads.Load(), err)
		}
		info, settled, err = h.manager.StoredStatusUnlessSettled(t.Context(), session.ID)
		if err != nil || !settled || info != nil || reads.Load() != 1 {
			t.Fatalf("unchanged read info=%+v settled=%v reads=%d err=%v", info, settled, reads.Load(), err)
		}

		metaPath := store.SessionMetaFile(filepath.Join(h.manager.homePaths.SessionsDir, session.ID))
		meta, err := store.ReadSessionMeta(metaPath)
		if err != nil {
			t.Fatalf("ReadSessionMeta() error = %v", err)
		}
		if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		info, settled, err = h.manager.StoredStatusUnlessSettled(t.Context(), session.ID)
		if err != nil || settled || info == nil || info.State != StateStopped || reads.Load() != 2 {
			t.Fatalf("replaced read info=%+v settled=%v reads=%d err=%v", info, settled, reads.Load(), err)
		}
		if err := h.manager.Delete(t.Context(), session.ID); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		h.manager.settledStatus.mu.Lock()
		_, kept := h.manager.settledStatus.entries[session.ID]
		h.manager.settledStatus.mu.Unlock()
		if kept {
			t.Fatal("deleted session kept its settled proof")
		}
	})

	t.Run("Should re-read metadata replaced during the full read", func(t *testing.T) {
		t.Parallel()
		// The identity is observed before the read, so a replacement that lands mid-read
		// can never pair the new file with the stopped result read from the old one.
		h := newHarness(t)
		session := createSession(t, h)
		if err := h.manager.Stop(t.Context(), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		var reads atomic.Int32
		h.manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			meta, err := store.ReadSessionMeta(path)
			if err != nil || reads.Add(1) != 1 {
				return meta, err
			}
			active := meta
			active.State = string(StateActive)
			if err := store.WriteSessionMeta(path, &active); err != nil {
				return store.SessionMeta{}, err
			}
			return meta, nil
		}

		info, settled, err := h.manager.StoredStatusUnlessSettled(t.Context(), session.ID)
		if err != nil || settled || info == nil || info.State != StateStopped {
			t.Fatalf("racing read info=%+v settled=%v err=%v", info, settled, err)
		}
		info, settled, err = h.manager.StoredStatusUnlessSettled(t.Context(), session.ID)
		if err != nil || settled || info == nil || info.State != StateActive || reads.Load() != 2 {
			t.Fatalf("next read info=%+v settled=%v reads=%d err=%v", info, settled, reads.Load(), err)
		}
	})

	t.Run("Should drop a settled proof on every committed delete path", func(t *testing.T) {
		t.Parallel()
		// Workspace removal commits staged deletes without deleteSession; both share this hook.
		h := newHarness(t)
		h.manager.settledStatus.remember("sess-batch", metaFileIdentity{size: 1})
		h.manager.publishCommittedSessionDelete(t.Context(), &stagedSessionDelete{info: &Info{ID: "sess-batch"}})
		h.manager.settledStatus.mu.Lock()
		_, kept := h.manager.settledStatus.entries["sess-batch"]
		h.manager.settledStatus.mu.Unlock()
		if kept {
			t.Fatal("committed delete kept its settled proof")
		}
	})

	t.Run("Should always read a live session", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		session := createSession(t, h)
		for range 2 {
			info, settled, err := h.manager.StoredStatusUnlessSettled(t.Context(), session.ID)
			if err != nil || settled || info == nil || info.State != StateActive {
				t.Fatalf("live read info=%+v settled=%v err=%v", info, settled, err)
			}
		}
	})

	t.Run("Should report a missing session like StoredStatus", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		_, _, err := h.manager.StoredStatusUnlessSettled(t.Context(), "missing")
		if !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("missing error = %v, want ErrSessionNotFound", err)
		}
	})
}

// exitedProcessLiveness restores the identity of a process that verifiably
// exited, so an interrupted start is classified from exit proof rather than
// left as an unverifiable process.
func exitedProcessLiveness(proc *AgentProcess) *store.SessionLivenessMeta {
	return &store.SessionLivenessMeta{SubprocessPID: proc.PID, SubprocessStartedAt: new(proc.StartedAt)}
}

func TestManagerReconcileIncompleteStartMetadata(t *testing.T) {
	t.Parallel()

	t.Run("Should retry catalog projection after metadata recovery already committed", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		target := createSession(t, h)
		if err := h.manager.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		meta := readMeta(t, target.MetaPath())
		meta.State, meta.StopDetail, meta.StopReason = string(StateStarting), "", nil
		if err := store.WriteSessionMeta(target.MetaPath(), &meta); err != nil {
			t.Fatal(err)
		}
		projectionErr := errors.New("catalog unavailable")
		catalog.setUpdateErr(projectionErr)
		if err := h.manager.ReconcileInactiveSessions(t.Context()); !errors.Is(err, projectionErr) {
			t.Fatalf("failed projection: %v", err)
		}
		if err := h.manager.ReconcileInactiveSessions(t.Context()); !errors.Is(err, projectionErr) {
			t.Fatalf("session inventory hid incomplete recovery: %v", err)
		}
		// Without recorded process identity the interrupted start cannot prove exit,
		// so the committed recovery is a truthful stopping with startup attribution.
		if meta := readMeta(t, target.MetaPath()); meta.State != string(StateStopping) {
			t.Fatalf("metadata recovery did not commit: %s", meta.State)
		}
		catalog.setUpdateErr(nil)
		if err := h.manager.ReconcileInactiveSessions(t.Context()); err != nil {
			t.Fatal(err)
		}
		info, err := h.manager.Status(t.Context(), target.ID)
		if err != nil || info.StopReason != store.StopError {
			t.Fatalf("recovery retry: %#v, %v", info, err)
		}
		rows, err := catalog.ListSessions(t.Context(), store.SessionListQuery{ID: target.ID})
		if err != nil || len(rows) != 1 || rows[0].StopReason != store.StopError {
			t.Fatalf("retried catalog: %#v, %v", rows, err)
		}
	})
	t.Run("Should persist recovered state consistently in metadata and catalog", func(t *testing.T) {
		t.Parallel()
		catalog := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionCatalog(catalog))
		registerManagerInputQueueWorkspace(t, catalog, h)
		useExitedProcessForHealthRecovery(t, h)
		session := createSession(t, h)
		exited := h.driver.lastProcess().handle
		originalACP := session.Info().ACPSessionID

		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		meta, err := store.ReadSessionMeta(session.MetaPath())
		if err != nil {
			t.Fatalf("ReadSessionMeta() error = %v", err)
		}
		meta.State = string(StateStarting)
		meta.StopReason = nil
		meta.StopDetail = ""
		meta.ACPSessionID = stringPointer(originalACP)
		meta.Liveness = exitedProcessLiveness(exited)
		if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}

		if err := h.manager.ReconcileInactiveSessions(t.Context()); err != nil {
			t.Fatal(err)
		}
		info, err := h.manager.Status(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Status(repaired) error = %v", err)
		}
		if got := info.State; got != StateStopped {
			t.Fatalf("Status(repaired).State = %q, want %q", got, StateStopped)
		}
		if got := info.StopReason; got != store.StopError {
			t.Fatalf("Status(repaired).StopReason = %q, want %q", got, store.StopError)
		}
		if got := info.StopDetail; got != resumeStopDetailStartIncomplete {
			t.Fatalf("Status(repaired).StopDetail = %q, want %q", got, resumeStopDetailStartIncomplete)
		}
		if got := info.ACPSessionID; got != "" {
			t.Fatalf("Status(repaired).ACPSessionID = %q, want empty", got)
		}

		repairedMeta, err := store.ReadSessionMeta(session.MetaPath())
		if err != nil {
			t.Fatalf("ReadSessionMeta(repaired) error = %v", err)
		}
		if got := repairedMeta.State; got != string(StateStopped) {
			t.Fatalf("repaired meta state = %q, want %q", got, StateStopped)
		}
		if repairedMeta.StopReason == nil || *repairedMeta.StopReason != store.StopError {
			t.Fatalf("repaired meta stop reason = %#v, want %q", repairedMeta.StopReason, store.StopError)
		}
		if got := repairedMeta.StopDetail; got != resumeStopDetailStartIncomplete {
			t.Fatalf("repaired meta stop detail = %q, want %q", got, resumeStopDetailStartIncomplete)
		}
		if repairedMeta.ACPSessionID != nil {
			t.Fatalf("repaired meta ACPSessionID = %#v, want nil", repairedMeta.ACPSessionID)
		}
		catalogRows, err := catalog.ListSessions(
			t.Context(),
			store.SessionListQuery{ID: session.ID, ReadScope: store.ReadScope{AllProfiles: true}},
		)
		if err != nil || len(catalogRows) != 1 {
			t.Fatalf("recovered catalog: %#v, %v", catalogRows, err)
		}
		row := catalogRows[0]
		if row.State != string(info.State) || row.StopReason != info.StopReason || row.StopDetail != info.StopDetail ||
			row.ACPSessionID != nil {
			t.Fatalf("catalog disagrees with recovered status: %#v", row)
		}
	})
}

func TestManagerReconcileInterruptedSessionAsStalledWhenLiveSubprocessIsStale(t *testing.T) {
	t.Parallel()

	t.Run("Should retain stalled live process identity and reject resume", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		session := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		meta, err := store.ReadSessionMeta(session.MetaPath())
		if err != nil {
			t.Fatalf("ReadSessionMeta() error = %v", err)
		}
		lastUpdate := time.Now().UTC().Add(-DefaultLivenessStallAfter - time.Minute)
		startedAt, err := procutil.StartedAt(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		meta.State = string(StateActive)
		meta.StopReason = nil
		meta.StopDetail = ""
		meta.Liveness = &store.SessionLivenessMeta{
			SubprocessPID:       os.Getpid(),
			SubprocessStartedAt: &startedAt,
			LastUpdateAt:        &lastUpdate,
		}
		if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}

		if err := h.manager.ReconcileInactiveSessions(t.Context()); err != nil {
			t.Fatal(err)
		}
		info, err := h.manager.Status(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Status(stalled) error = %v", err)
		}
		if got, want := info.State, StateStopping; got != want {
			t.Fatalf("Status(stalled).State = %q, want %q", got, want)
		}
		if got, want := info.StopReason, store.StopAgentCrashed; got != want {
			t.Fatalf("Status(stalled).StopReason = %q, want %q", got, want)
		}
		if got, want := info.StopDetail, resumeStopDetailAgentStalled; got != want {
			t.Fatalf("Status(stalled).StopDetail = %q, want %q", got, want)
		}
		if info.Liveness == nil {
			t.Fatal("Status(stalled).Liveness = nil, want liveness metadata")
		}
		if got, want := info.Liveness.StallState, store.SessionStallStateDetected; got != want {
			t.Fatalf("Status(stalled).Liveness.StallState = %q, want %q", got, want)
		}
		if got, want := info.Liveness.StallReason, store.SessionStallReasonActivityTimeout; got != want {
			t.Fatalf("Status(stalled).Liveness.StallReason = %q, want %q", got, want)
		}
		if _, err := h.manager.Resume(t.Context(), session.ID); !errors.Is(err, ErrStopVerificationFailed) {
			t.Fatalf("resume while old process is alive: %v", err)
		}
	})
}

func TestManagerStatusDoesNotRepairPendingStartMetadata(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sessionID := "sess-pending"
	sessionDir := filepath.Join(h.homePaths.SessionsDir, sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(sessionDir) error = %v", err)
	}

	acpSessionID := "acp-pending"
	meta := store.SessionMeta{
		ID:            sessionID,
		Name:          "pending",
		AgentName:     "coder",
		WorkspaceID:   h.workspaceID,
		State:         string(StateStarting),
		RuntimeStatus: store.SessionRuntimeBinding,
		ACPSessionID:  stringPointer(acpSessionID),
		CreatedAt:     time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, 4, 20, 12, 0, 1, 0, time.UTC),
	}
	metaPath := store.SessionMetaFile(sessionDir)
	if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
		t.Fatalf("WriteSessionMeta() error = %v", err)
	}

	h.manager.mu.Lock()
	h.manager.pending[sessionID] = sessionReservation{workspaceID: h.workspaceID}
	h.manager.mu.Unlock()

	info, err := h.manager.Status(testutil.Context(t), sessionID)
	if err != nil {
		t.Fatalf("Status(pending) error = %v", err)
	}
	if got := info.State; got != StateStarting {
		t.Fatalf("Status(pending).State = %q, want %q", got, StateStarting)
	}
	if got := info.ACPSessionID; got != acpSessionID {
		t.Fatalf("Status(pending).ACPSessionID = %q, want %q", got, acpSessionID)
	}
	if got := info.StopDetail; got != "" {
		t.Fatalf("Status(pending).StopDetail = %q, want empty", got)
	}

	storedMeta, err := store.ReadSessionMeta(metaPath)
	if err != nil {
		t.Fatalf("ReadSessionMeta() error = %v", err)
	}
	if got := storedMeta.State; got != string(StateStarting) {
		t.Fatalf("stored meta state = %q, want %q", got, StateStarting)
	}
	if storedMeta.StopReason != nil {
		t.Fatalf("stored meta stop reason = %#v, want nil", storedMeta.StopReason)
	}
	if got := stringValue(storedMeta.ACPSessionID); got != acpSessionID {
		t.Fatalf("stored meta ACPSessionID = %q, want %q", got, acpSessionID)
	}
}

// contextReadRecorder keeps the event sequences that each context read of a live session loads.
type contextReadRecorder struct {
	*sessiondb.SessionDB
	mu    sync.Mutex
	reads [][]int64
}

func (r *contextReadRecorder) Query(ctx context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	rows, err := r.SessionDB.Query(ctx, query)
	if slices.Contains(query.Types, events.SessionTurnQuiesced) {
		sequences := make([]int64, 0, len(rows))
		for _, row := range rows {
			sequences = append(sequences, row.Sequence)
		}
		r.mu.Lock()
		r.reads = append(r.reads, sequences)
		r.mu.Unlock()
	}
	return rows, err
}

func (r *contextReadRecorder) contextReads() [][]int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.reads)
}

func TestManagerEventsAndHistoryUseStoredEvents(t *testing.T) {
	t.Parallel()
	t.Run("Should sum settled own-turn work across idle gaps and recorder reopen", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		at := time.Date(2026, 10, 23, 10, 0, 0, 0, time.UTC)
		for _, turn := range []struct {
			id              string
			start, duration time.Duration
			terminal        string
		}{
			{"A", 0, 2 * time.Minute, acp.EventTypeDone},
			{"B", time.Hour, 3 * time.Minute, acp.EventTypeError},
			{"C", 2 * time.Hour, time.Minute, events.SessionTurnQuiesced},
			{"running", 3 * time.Hour, 0, ""},
		} {
			start := at.Add(turn.start)
			delivery := acp.AgentEvent{Type: acp.EventTypePromptDelivery, TurnID: turn.id, Timestamp: start}.
				WithDelivery(&acp.DeliveryManifest{TurnID: turn.id, SentAt: start})
			if err := h.manager.recordEvent(t.Context(), sess, delivery); err != nil {
				t.Fatal(err)
			}
			// A recovery delivery belongs to the same turn, not another interval.
			if turn.id == "A" {
				delivery.Timestamp = start.Add(time.Second)
				delivery = delivery.WithDelivery(&acp.DeliveryManifest{TurnID: turn.id, SentAt: delivery.Timestamp})
				if err := h.manager.recordEvent(t.Context(), sess, delivery); err != nil {
					t.Fatal(err)
				}
			}
			if turn.terminal != "" {
				if err := h.manager.recordEvent(t.Context(), sess, acp.AgentEvent{
					Type: turn.terminal, TurnID: turn.id, Timestamp: start.Add(turn.duration),
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		assertWork := func() {
			t.Helper()
			snapshot, err := h.manager.ContextEvents(t.Context(), sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			work := snapshot.WorkTime
			if work.ActiveDurationMS != (6*time.Minute).Milliseconds() ||
				work.TurnCount != 3 || work.LastCompletedTurnID != "C" {
				t.Fatalf("work time = %#v, want six minutes across three settled turns", work)
			}
		}
		assertWork()
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		assertWork()
	})

	t.Run("Should preserve event metadata for active and stopped session reads", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		at := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
		for _, event := range []acp.AgentEvent{
			{Type: acp.EventTypeAgentMessage, TurnID: "A", Timestamp: at, Text: "message"},
			{Type: acp.EventTypeUsage, TurnID: "A", Timestamp: at, Usage: &acp.TokenUsage{TotalTokens: new(int64(25))}},
		} {
			if err := h.manager.recordEvent(t.Context(), sess, event); err != nil {
				t.Fatal(err)
			}
		}
		assertMetadata := func() {
			t.Helper()
			query := store.EventQuery{TurnID: "A", AfterSequence: 1}
			full, err := h.manager.Events(t.Context(), sess.ID, query)
			if err != nil || len(full) == 0 {
				t.Fatalf("Events()=%#v/%v", full, err)
			}
			metadata, err := h.manager.EventMetadata(t.Context(), sess.ID, query)
			if err != nil || len(metadata) != len(full) {
				t.Fatalf("EventMetadata()=%#v/%v", metadata, err)
			}
			for index, event := range full {
				want := store.EventMetadata{ID: event.ID, SessionID: event.SessionID, Sequence: event.Sequence,
					TurnID: event.TurnID, Type: event.Type, AgentName: event.AgentName, Timestamp: event.Timestamp}
				if metadata[index] != want {
					t.Fatalf("metadata[%d]=%#v, want=%#v", index, metadata[index], want)
				}
			}
		}
		assertMetadata()
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		assertMetadata()
	})

	t.Run("Should lend open handles to event window reads only for the exact owner", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		if err := h.manager.recordEvent(t.Context(), sess, acp.AgentEvent{
			Type: acp.EventTypeDone, TurnID: "window", Timestamp: at,
		}); err != nil {
			t.Fatal(err)
		}
		owner := store.SessionDBOwner{SessionID: sess.ID, WorkspaceID: sess.WorkspaceID}
		assertWindow := func() store.EventWindowReader {
			t.Helper()
			reader, release, ok := h.manager.BorrowEventWindowReader(t.Context(), owner)
			if !ok {
				t.Fatal("BorrowEventWindowReader() lent no reader")
			}
			first, last, err := reader.EventWindowSequences(t.Context(), acp.EventTypeDone, at, at.Add(time.Minute))
			if releaseErr := release(); err != nil || releaseErr != nil || first == 0 || first != last {
				t.Fatalf("window = %d..%d, error = %v, release = %v", first, last, err, releaseErr)
			}
			return reader
		}
		assertRefused := func(sessionID, workspaceID string) {
			t.Helper()
			refused := store.SessionDBOwner{SessionID: sessionID, WorkspaceID: workspaceID}
			if _, _, ok := h.manager.BorrowEventWindowReader(t.Context(), refused); ok {
				t.Fatalf("BorrowEventWindowReader(%+v) lent a reader", refused)
			}
		}
		if reader := assertWindow(); any(reader) != any(sess.recorderHandle()) {
			t.Fatalf("live reader = %T, want the session recorder", reader)
		}
		assertRefused(sess.ID, "ws-foreign")
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		opens := 0
		pool := sessiondb.NewReadOnlyPool(sessiondb.ReadOnlyPoolConfig{
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				opens++
				return sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
			},
		})
		t.Cleanup(func() {
			if err := pool.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		h.manager.openQueryStore = pool.Open
		assertWindow()
		assertWindow()
		if opens != 1 {
			t.Fatalf("two windows of a stored session opened %d handles, want 1", opens)
		}
		assertRefused(sess.ID, "ws-foreign")
		assertRefused("sess-missing", sess.WorkspaceID)
	})

	t.Run("Should preserve compaction boundaries across usage updates and a rejected batch", func(t *testing.T) {
		t.Parallel()
		history := newContextHistory()
		event := func(seq int64, e acp.AgentEvent) store.SessionEvent {
			t.Helper()
			content, err := transcript.MarshalAgentEvent(e)
			if err != nil {
				t.Fatal(err)
			}
			return store.SessionEvent{Sequence: seq, Type: e.Type, Content: content}
		}
		fired := event(
			1,
			acp.AgentEvent{
				Type: events.SessionCompactionFired,
				Raw:  []byte(`{"compaction_id":"one","context_used":70}`),
			},
		)
		if result, err := history.extend([]store.SessionEvent{fired}); err != nil || result.Compactions != nil {
			t.Fatalf("fired alone = %+v, error = %v", result, err)
		}
		terminal := func(seq int64, id, status string) store.SessionEvent {
			return event(seq, acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: id, Status: status, Terminal: true,
			}})
		}
		first, err := history.extend([]store.SessionEvent{terminal(2, "one", "completed")})
		if err != nil || len(first.Compactions) != 1 || first.Compactions[0].Payload.ContextUsed == nil {
			t.Fatalf("initial marker = %+v, error = %v", first, err)
		}
		*first.Compactions[0].Payload.ContextUsed = 0
		_, err = history.extend([]store.SessionEvent{
			terminal(3, "one", "failed"),
			{Type: acp.EventTypeCompaction, Sequence: 4, Content: "{"},
		})
		_, malformed := errors.AsType[*json.SyntaxError](err)
		if !malformed || !strings.Contains(err.Error(), "decode compaction event 4:") {
			t.Fatalf("invalid compaction error = %v, want JSON syntax error at event 4", err)
		}
		if got, err := history.extend(nil); err != nil || len(got.Compactions) != 1 ||
			got.Compactions[0].Status != "completed" || got.ClearedBy == nil || got.ClearedBy.Sequence != 2 {
			t.Fatalf("rejected batch changed history = %+v, error = %v", got, err)
		}
		next, err := history.extend([]store.SessionEvent{
			terminal(3, "unattributed", "completed"),
			event(4, acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{ContextUsed: new(int64(10))}}),
			terminal(5, "one", "failed"),
		})
		if err != nil || len(next.Compactions) != 1 || next.Compactions[0].Status != "failed" ||
			next.Compactions[0].ContextAfter != nil || next.ClearedBy == nil || next.ClearedBy.CompactionID != "unattributed" ||
			next.ClearedBy.Sequence != 3 || next.Compactions[0].Payload.ContextUsed == nil || *next.Compactions[0].Payload.ContextUsed != 70 ||
			first.Compactions[0].Status != "completed" {
			t.Fatalf("corrected markers = %+v, error = %v", next, err)
		}
	})
	t.Run("Should read a settled context snapshot through one stopped recorder", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		for _, event := range []acp.AgentEvent{
			{Type: acp.EventTypeUsage, TurnID: "usage", Usage: &acp.TokenUsage{ContextUsed: new(int64(42))}},
			{Type: acp.EventTypeDone, TurnID: "settled"},
		} {
			if err := h.manager.recordEvent(t.Context(), sess, event); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		opens := 0
		open := h.manager.openQueryStore
		h.manager.openQueryStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
			opens++
			return open(ctx, owner, path)
		}
		snapshot, err := h.manager.ContextEvents(t.Context(), sess.ID)
		if err != nil || opens != 1 || len(snapshot.Usage) != 1 || snapshot.Settled.TurnID != "settled" ||
			snapshot.Settled.Sequence <= snapshot.Usage[0].Sequence {
			t.Fatalf("ContextEvents()=%#v, opens=%d, error=%v", snapshot, opens, err)
		}
	})

	t.Run("Should read each context event of a live session once and match the stored history", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		database, ok := sess.recorderHandle().(*sessiondb.SessionDB)
		if !ok {
			t.Fatal("expected a real session DB")
		}
		recorder := &contextReadRecorder{SessionDB: database}
		sess.setRecorder(recorder)
		record := func(turnID string, turnEvents ...acp.AgentEvent) {
			t.Helper()
			for _, event := range turnEvents {
				event.TurnID = turnID
				if err := h.manager.recordEvent(t.Context(), sess, event); err != nil {
					t.Fatal(err)
				}
			}
		}
		read := func() ContextEvents {
			t.Helper()
			snapshot, err := h.manager.ContextEvents(t.Context(), sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			return snapshot
		}

		record(
			"A",
			acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{ContextUsed: new(int64(90))}},
			acp.AgentEvent{
				Type: events.SessionCompactionFired,
				Raw:  []byte(`{"compaction_id":"c1","trigger":"agent"}`),
			},
			acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: "c1", Status: "completed", Terminal: true,
			}},
			acp.AgentEvent{Type: acp.EventTypeDone},
		)
		first := read()
		if len(first.Usage) != 1 || first.Settled.TurnID != "A" || len(first.Compactions) != 1 ||
			first.Compactions[0].ContextAfter != nil {
			t.Fatalf("first context = %+v, want turn A before an occupancy after the compaction", first)
		}
		record("B",
			acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{
				ContextUsed: new(int64(42)), ContextSize: new(int64(200)),
			}},
			acp.AgentEvent{Type: acp.EventTypeDone},
		)
		second := read()
		if len(second.Usage) != 2 || second.Settled.TurnID != "B" || len(second.Compactions) != 1 ||
			second.Compactions[0].ContextAfter == nil || second.Compactions[0].ContextAfter.Used != 42 {
			t.Fatalf("second context = %+v, want turn B and the occupancy after the compaction", second)
		}
		if len(first.Usage) != 1 || first.Compactions[0].ContextAfter != nil {
			t.Fatalf("first context changed after a later read: %+v", first)
		}
		unchanged := read()
		if !reflect.DeepEqual(unchanged, second) {
			t.Fatalf("context without a new event = %+v, want %+v", unchanged, second)
		}

		after := unchanged.Compactions[0].ContextAfter
		if after.Size == nil || *after.Size != 200 || unchanged.ClearedBy == nil {
			t.Fatalf("missing context size or clear boundary: %+v", unchanged)
		}
		after.Used, *after.Size, unchanged.ClearedBy.Sequence = 0, 0, 0
		unchanged.Compactions[0].Status = "failed"
		if got := read(); !reflect.DeepEqual(got, second) || got.Compactions[0].ContextAfter.Used != 42 ||
			*got.Compactions[0].ContextAfter.Size != 200 || got.Compactions[0].Status != "completed" || got.ClearedBy.Sequence == 0 {
			t.Fatalf("a caller changed the next context snapshot: %+v", got)
		}

		seen := make(map[int64]bool)
		for _, sequences := range recorder.contextReads() {
			for _, sequence := range sequences {
				if seen[sequence] {
					t.Fatalf("context reads = %v, want each event once", recorder.contextReads())
				}
				seen[sequence] = true
			}
		}
		if len(seen) == 0 {
			t.Fatal("the live recorder served no context read")
		}
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		if stored := read(); !reflect.DeepEqual(stored, second) {
			t.Fatalf("stored context = %+v, want the live context %+v", stored, second)
		}
	})

	for _, freshBeforeNext := range []bool{false, true} {
		name := "Should leave after absent when the next compaction ends before an occupancy observation"
		if freshBeforeNext {
			name = "Should retain the first same-turn occupancy after the first terminal despite corrections"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			target := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			at := time.Date(2026, 10, 8, 10, 0, 0, 0, time.UTC)
			appendEvent := func(event acp.AgentEvent) int64 {
				t.Helper()
				event.TurnID, event.Timestamp = "A", at
				if err := h.manager.recordEvent(t.Context(), target, event); err != nil {
					t.Fatal(err)
				}
				rows, err := h.manager.Events(t.Context(), target.ID, store.EventQuery{Type: event.Type})
				if err != nil || len(rows) == 0 {
					t.Fatalf("recorded rows=%#v error=%v", rows, err)
				}
				return rows[len(rows)-1].Sequence
			}
			attribute := func(id string) {
				t.Helper()
				payload, err := json.Marshal(
					CompactionFiredPayload{CompactionID: id, Trigger: "agent", ContextUsed: new(int64(100))},
				)
				if err != nil {
					t.Fatal(err)
				}
				appendEvent(acp.AgentEvent{Type: events.SessionCompactionFired, Raw: payload})
			}
			attribute("c1")
			first := appendEvent(acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: "c1", Status: "completed", Terminal: true,
			}})
			appendEvent(acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{TotalTokens: new(int64(999))}})
			pending, err := h.manager.Compactions(t.Context(), target.ID)
			if err != nil || len(pending) != 1 || pending[0].ContextAfter != nil {
				t.Fatalf("counter-only after=%#v error=%v", pending, err)
			}
			var firstAfter int64
			if freshBeforeNext {
				firstAfter = appendEvent(acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{
					ContextUsed: new(int64(25)), ContextSize: new(int64(200)),
				}})
			}
			attribute("c2")
			second := appendEvent(acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: "c2", Status: "failed", Terminal: true,
			}})
			appendEvent(acp.AgentEvent{Type: acp.EventTypeDone, Usage: &acp.TokenUsage{TotalTokens: new(int64(1000))}})
			secondAfter := appendEvent(
				acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{ContextUsed: new(int64(0))}},
			)
			appendEvent(acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{
				ContextUsed: new(int64(40)), ContextSize: new(int64(300)),
			}})
			appendEvent(acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: "c1", Status: "failed", Terminal: true,
			}})
			appendEvent(acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: "c2", Status: "completed", Summary: "corrected summary",
			}})
			assertRead := func() {
				t.Helper()
				markers, err := h.manager.Compactions(t.Context(), target.ID)
				if err != nil || len(markers) != 2 {
					t.Fatalf("markers=%#v error=%v", markers, err)
				}
				byID := make(map[string]CompactionEnvelope)
				for _, marker := range markers {
					byID[marker.Payload.CompactionID] = marker
				}
				one, two := byID["c1"], byID["c2"]
				if one.Status != "failed" || two.Status != "completed" {
					t.Fatalf("latest corrective statuses=%#v", markers)
				}
				if freshBeforeNext {
					if one.ContextAfter == nil || one.ContextAfter.Used != 25 || one.ContextAfter.Size == nil ||
						*one.ContextAfter.Size != 200 || one.ContextAfter.Sequence != firstAfter {
						t.Fatalf("first same-turn after=%#v, boundary=%d", one.ContextAfter, first)
					}
				} else if one.ContextAfter != nil {
					t.Fatalf("earlier compaction borrowed later occupancy=%#v", one.ContextAfter)
				}
				if two.ContextAfter == nil || two.ContextAfter.Used != 0 || two.ContextAfter.Size != nil ||
					two.ContextAfter.Sequence != secondAfter {
					t.Fatalf("zero used-only after=%#v", two.ContextAfter)
				}
				completed, completedErr := h.manager.CompletedCompactionBoundary(t.Context(), target.ID)
				if completedErr != nil || completed == nil || *completed != first {
					t.Fatalf("completed compaction boundary=%v, error=%v", completed, completedErr)
				}
				cause, err := h.manager.CompactionClearBoundary(t.Context(), target.ID)
				if err != nil || cause == nil || cause.CompactionID != "c2" || cause.Sequence != second {
					t.Fatalf("first-terminal cause=%#v error=%v", cause, err)
				}
				boundary, err := h.manager.CompactionBoundary(t.Context(), target.ID)
				if err != nil || boundary == nil || *boundary != second {
					t.Fatalf("legacy boundary=%v error=%v", boundary, err)
				}
				snapshot, err := h.manager.ContextEvents(t.Context(), target.ID)
				if err != nil || !reflect.DeepEqual(snapshot.Compactions, markers) ||
					!reflect.DeepEqual(snapshot.ClearedBy, cause) {
					t.Fatalf(
						"snapshot compactions=%#v, boundary=%#v, error=%v",
						snapshot.Compactions,
						snapshot.ClearedBy,
						err,
					)
				}
			}
			assertRead()
			if err := h.manager.Stop(t.Context(), target.ID); err != nil {
				t.Fatal(err)
			}
			assertRead()
		})
	}
	t.Run("Should find a completed compaction behind many events and a newer failed one", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target := createSession(t, h)
		record := func(event acp.AgentEvent) {
			t.Helper()
			event.TurnID = "A"
			if err := h.manager.recordEvent(t.Context(), target, event); err != nil {
				t.Fatal(err)
			}
		}
		absent, err := h.manager.CompletedCompactionBoundary(t.Context(), target.ID)
		if err != nil || absent != nil {
			t.Fatalf("boundary before compaction=%v, error=%v", absent, err)
		}
		record(acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
			CompactionID: "c1", Status: "completed", Terminal: true,
		}})
		rows, err := h.manager.Events(t.Context(), target.ID, store.EventQuery{Type: acp.EventTypeCompaction})
		if err != nil || len(rows) != 1 {
			t.Fatalf("recorded compaction=%#v error=%v", rows, err)
		}
		for range 2 * recentEventWindow {
			record(acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{ContextUsed: new(int64(5))}})
		}
		record(acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
			CompactionID: "c2", Status: "failed", Terminal: true,
		}})
		assertBoundary := func() {
			t.Helper()
			boundary, err := h.manager.CompletedCompactionBoundary(t.Context(), target.ID)
			if err != nil || boundary == nil || *boundary != rows[0].Sequence {
				t.Fatalf("completed compaction boundary=%v, want %d, error=%v", boundary, rows[0].Sequence, err)
			}
		}
		assertBoundary()
		if err := h.manager.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		assertBoundary()
	})
	t.Run("Should clear incomplete model counts in saved and replayed turns", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		ctx := testutil.Context(t)
		const turn = "model-turn"
		record := func(kind, raw string, usage acp.TokenUsage) {
			t.Helper()
			usage.TurnID = turn
			event := acp.AgentEvent{Type: kind, TurnID: turn, Usage: &usage, Raw: json.RawMessage(raw)}
			if err := h.manager.recordEvent(ctx, sess, event); err != nil {
				t.Fatal(err)
			}
		}
		const first = `{"sessionUpdate":"token_usage","usage":{
			"inputTokens":7,"outputTokens":3,"totalTokens":10,"thoughtTokens":1,"cachedReadTokens":2,"cachedWriteTokens":3
		}}`
		record(acp.EventTypeUsage, first, acp.TokenUsage{
			InputTokens: new(int64(7)), OutputTokens: new(int64(3)), TotalTokens: new(int64(10)),
			ThoughtTokens: new(int64(1)), CacheReadTokens: new(int64(2)), CacheWriteTokens: new(int64(3)),
		})
		record(acp.EventTypeUsage, `{"sessionUpdate":"usage_update","used":30,"size":200}`, acp.TokenUsage{
			ContextUsed: new(int64(30)), ContextSize: new(int64(200)), CostAmount: new(0.5), CostCurrency: new("USD"),
		})
		before, err := h.manager.ContextEvents(ctx, sess.ID)
		if err != nil || len(before.Usage) != 2 {
			t.Fatalf("initial usage = %+v, error = %v", before.Usage, err)
		}
		const next = `{"sessionUpdate":"token_usage","usage":{"totalTokens":9,"outputTokens":0}}`
		record(acp.EventTypeUsage, next, acp.TokenUsage{
			TotalTokens: new(int64(19)), OutputTokens: new(int64(3)),
		})
		record(acp.EventTypeDone, "", acp.TokenUsage{TotalTokens: new(int64(19))})
		assertUsage := func(u *store.TokenUsage) {
			t.Helper()
			if u == nil || u.InputTokens != nil || u.ThoughtTokens != nil || u.CacheReadTokens != nil ||
				u.CacheWriteTokens != nil || u.OutputTokens == nil || *u.OutputTokens != 3 ||
				u.TotalTokens == nil || *u.TotalTokens != 19 || u.ContextUsed == nil || *u.ContextUsed != 30 ||
				u.ContextSize == nil || *u.ContextSize != 200 || u.CostAmount == nil || *u.CostAmount != 0.5 ||
				u.CostCurrency == nil || *u.CostCurrency != "USD" {
				t.Fatalf("turn usage = %+v", u)
			}
		}
		assertRead := func() {
			t.Helper()
			saved, err := h.manager.TokenUsage(ctx, sess.ID)
			if err != nil || len(saved) != 1 {
				t.Fatalf("saved usage = %+v, error = %v", saved, err)
			}
			assertUsage(&saved[0])
			snapshot, err := h.manager.ContextEvents(ctx, sess.ID)
			if err != nil || len(snapshot.Usage) != 4 {
				t.Fatalf("usage history = %+v, error = %v", snapshot.Usage, err)
			}
			var input contextusage.Input
			for _, event := range snapshot.Usage {
				input.UsageEvents = append(input.UsageEvents, event.ContextUsageEvent())
			}
			turns, _ := contextusage.Turns(input)
			if len(turns) != 1 {
				t.Fatalf("turns = %+v", turns)
			}
			assertUsage(turns[0].Usage)
		}
		assertRead()
		if err := h.manager.Stop(ctx, sess.ID); err != nil {
			t.Fatal(err)
		}
		assertRead()
	})
	t.Run(
		"Should read complete usage deliveries and attributed compaction snapshots on active and stopped sessions",
		func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			sess := createSession(t, h)
			ctx := testutil.Context(t)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			at := time.Date(2026, 9, 11, 10, 0, 0, 0, time.UTC)
			input := []acp.AgentEvent{
				acp.AgentEvent{
					Type:      acp.EventTypePromptDelivery,
					TurnID:    "A",
					Timestamp: at,
				}.WithDelivery(&acp.DeliveryManifest{
					TurnID:   "A",
					SentAt:   at.Add(-time.Second),
					Estimate: acp.TextEstimateMethod,
					Spans:    []acp.DeliveredSpan{{Key: "skills", Kind: "text", Bytes: 80, Tokens: new(int64(20))}},
				}),
				{
					Type:      acp.EventTypeUsage,
					TurnID:    "A",
					Timestamp: at,
					Usage: &acp.TokenUsage{
						TurnID:      "A",
						ContextUsed: new(int64(80)),
						ContextSize: new(int64(100)),
						Timestamp:   at,
					},
				},
				{
					Type:      acp.EventTypeDone,
					TurnID:    "A",
					Timestamp: at.Add(-time.Hour),
					Usage:     &acp.TokenUsage{TurnID: "A", InputTokens: new(int64(10)), Timestamp: at},
				},
			}
			for _, event := range input {
				if err := h.manager.recordEvent(ctx, sess, event); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := h.manager.Events(ctx, sess.ID, store.EventQuery{})
			if err != nil {
				t.Fatal(err)
			}
			from, to := rows[0].Sequence, rows[len(rows)-1].Sequence
			raw, err := json.Marshal(CompactionFiredPayload{
				CompactionID: "c1", Trigger: "agent", ContextUsed: new(int64(85)), ContextSize: new(int64(100)),
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.recordEvent(ctx, sess, acp.AgentEvent{
				Type: events.SessionCompactionFired, TurnID: "B", Raw: raw, Timestamp: at,
			}); err != nil {
				t.Fatal(err)
			}
			for _, event := range []acp.AgentEvent{
				{Type: events.SessionCompactionFired, TurnID: "B", Timestamp: at, Raw: []byte(`{"strategy":"summary_archive"}`)},
				{Type: acp.EventTypeCompaction, TurnID: "B", Timestamp: at, Compaction: &acp.CompactionObservation{CompactionID: "c1", Status: "in_progress"}},
				{Type: acp.EventTypeCompaction, TurnID: "B", Timestamp: at, Compaction: &acp.CompactionObservation{CompactionID: "c1", Status: "completed", Terminal: true}},
			} {
				if err := h.manager.recordEvent(ctx, sess, event); err != nil {
					t.Fatal(err)
				}
			}
			markers, err := h.manager.Compactions(ctx, sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(markers) != 1 || markers[0].Status != "completed" || markers[0].Payload.CompactionID != "c1" {
				t.Fatalf("unarchived marker=%#v", markers)
			}
			if _, err := sess.recorderHandle().(store.EventArchiver).ArchiveEvents(
				ctx,
				store.EventArchiveRequest{FromSequence: from, ToSequence: to},
			); err != nil {
				t.Fatal(err)
			}
			assertRead := func() {
				t.Helper()
				usage, err := h.manager.UsageEvents(ctx, sess.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(usage) != 2 || usage[0].Sequence >= usage[1].Sequence || usage[0].Usage.ContextUsed == nil ||
					usage[1].Usage.InputTokens == nil {
					t.Fatalf("usage ledger=%#v", usage)
				}
				deliveries, err := h.manager.Deliveries(ctx, sess.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(deliveries) != 1 || deliveries[0].Manifest.Estimate != acp.TextEstimateMethod ||
					deliveries[0].Manifest.Spans[0].Tokens == nil ||
					*deliveries[0].Manifest.Spans[0].Tokens != 20 {
					t.Fatalf("deliveries=%#v", deliveries)
				}
				settled, err := h.manager.LatestSettledTurn(ctx, sess.ID)
				if err != nil {
					t.Fatal(err)
				}
				if settled.TurnID != "A" || settled.Sequence != usage[1].Sequence {
					t.Fatalf("settled=%#v", settled)
				}
				markers, err := h.manager.Compactions(ctx, sess.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(markers) != 1 || markers[0].Status != "completed" || markers[0].Payload.Trigger != "agent" {
					t.Fatalf("archived marker=%#v", markers)
				}
				snapshot, err := h.manager.ContextEvents(ctx, sess.ID)
				if err != nil || !reflect.DeepEqual(snapshot.Usage, usage) ||
					!reflect.DeepEqual(snapshot.Deliveries, deliveries) ||
					!reflect.DeepEqual(snapshot.Compactions, markers) ||
					snapshot.Settled != settled {
					t.Fatalf("ContextEvents()=%#v, error=%v; want existing context projection", snapshot, err)
				}
			}
			assertRead()
			if err := h.manager.Stop(ctx, sess.ID); err != nil {
				t.Fatal(err)
			}
			assertRead()
			if _, err := h.manager.UsageEvents(ctx, "missing-session"); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("unknown session error=%v", err)
			}
		},
	)

	h := newHarness(t)
	session := createSession(t, h)

	eventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "hello")
	if err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	runtimeEvents := collectEvents(t, eventsCh)
	if len(runtimeEvents) != 2 {
		t.Fatalf("Prompt() events = %d, want 2", len(runtimeEvents))
	}

	activeEvents, err := h.manager.Events(testutil.Context(t), session.ID, store.EventQuery{})
	if err != nil {
		t.Fatalf("Events(active) error = %v", err)
	}
	if len(activeEvents) != 3 {
		t.Fatalf("Events(active) = %d events, want 3", len(activeEvents))
	}
	activeHistory, err := h.manager.History(testutil.Context(t), session.ID, store.EventQuery{})
	if err != nil {
		t.Fatalf("History(active) error = %v", err)
	}
	if len(activeHistory) != 1 {
		t.Fatalf("History(active) = %d turns, want 1", len(activeHistory))
	}

	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	stopOnly, err := h.manager.Events(testutil.Context(t), session.ID, store.EventQuery{
		Type:  EventTypeSessionStopped,
		Limit: 1,
	})
	if err != nil {
		t.Fatalf("Events(stopOnly) error = %v", err)
	}
	if len(stopOnly) != 1 {
		t.Fatalf("Events(stopOnly) = %d events, want 1", len(stopOnly))
	}
	if got := stopOnly[0].Type; got != EventTypeSessionStopped {
		t.Fatalf("Events(stopOnly)[0].Type = %q, want %q", got, EventTypeSessionStopped)
	}
	if got := countEventType(stopOnly, EventTypeSessionStopped); got != 1 {
		t.Fatalf("Events(stopOnly) %q count = %d, want 1", EventTypeSessionStopped, got)
	}

	afterPrompt, err := h.manager.Events(testutil.Context(t), session.ID, store.EventQuery{
		AfterSequence: activeEvents[len(activeEvents)-1].Sequence,
	})
	if err != nil {
		t.Fatalf("Events(after prompt) error = %v", err)
	}
	// The fake process only exits on the forced stop, so the shared ladder records
	// its escalation before the terminal event and its marker.
	wantAfterPrompt := []string{
		events.SessionStopEscalated,
		EventTypeSessionStopped,
		events.TranscriptMarkerCreated,
	}
	if len(afterPrompt) != len(wantAfterPrompt) {
		types := make([]string, 0, len(afterPrompt))
		for _, event := range afterPrompt {
			types = append(types, event.Type)
		}
		t.Fatalf("Events(after prompt) = %d events %v, want %v", len(afterPrompt), types, wantAfterPrompt)
	}
	for index, want := range wantAfterPrompt {
		if got := afterPrompt[index].Type; got != want {
			t.Fatalf("Events(after prompt)[%d].Type = %q, want %q", index, got, want)
		}
	}

	stoppedHistory, err := h.manager.History(testutil.Context(t), session.ID, store.EventQuery{})
	if err != nil {
		t.Fatalf("History(stopped) error = %v", err)
	}
	if len(stoppedHistory) != 2 {
		t.Fatalf("History(stopped) = %d turns, want 2", len(stoppedHistory))
	}
	// The stop's whole footprint shares one history turn: the ladder escalation
	// record precedes the terminal event instead of opening a turn of its own.
	stopTurnTypes := make([]string, 0, len(stoppedHistory[1].Events))
	for _, event := range stoppedHistory[1].Events {
		stopTurnTypes = append(stopTurnTypes, event.Type)
	}
	if got := stopTurnTypes[0]; got != events.SessionStopEscalated {
		t.Fatalf("History(stopped)[1] events = %v, want ladder escalation first", stopTurnTypes)
	}
	if got := countEventType(stoppedHistory[1].Events, EventTypeSessionStopped); got != 1 {
		t.Fatalf("History(stopped)[1] events = %v, want one %q", stopTurnTypes, EventTypeSessionStopped)
	}
}

func TestCompactionMarkersAcrossConcurrentAppends(t *testing.T) {
	t.Parallel()

	t.Run("Should not lend a later compaction's usage to an earlier one appended between reads", func(t *testing.T) {
		t.Parallel()

		row := func(t *testing.T, sequence int64, event acp.AgentEvent) store.SessionEvent {
			t.Helper()
			content, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatalf("MarshalAgentEvent(%d) error = %v", sequence, err)
			}
			return store.SessionEvent{Sequence: sequence, Type: event.Type, TurnID: event.TurnID, Content: content}
		}
		fired := func(t *testing.T, sequence int64, id string) store.SessionEvent {
			t.Helper()
			raw, err := json.Marshal(CompactionFiredPayload{CompactionID: id, Trigger: "agent"})
			if err != nil {
				t.Fatal(err)
			}
			return row(t, sequence, acp.AgentEvent{Type: events.SessionCompactionFired, TurnID: id, Raw: raw})
		}
		terminal := func(t *testing.T, sequence int64, id string) store.SessionEvent {
			t.Helper()
			return row(t, sequence, acp.AgentEvent{Type: acp.EventTypeCompaction, TurnID: id,
				Compaction: &acp.CompactionObservation{CompactionID: id, Status: "completed", Terminal: true}})
		}
		// Compaction A completed with no later usage yet; B completes after the first reads.
		history := []store.SessionEvent{fired(t, 1, "a"), terminal(t, 2, "a")}
		later := []store.SessionEvent{
			fired(t, 3, "b"),
			terminal(t, 4, "b"),
			row(t, 5, acp.AgentEvent{Type: acp.EventTypeUsage, TurnID: "b",
				Usage: &acp.TokenUsage{ContextUsed: new(int64(7)), ContextSize: new(int64(100))}}),
		}
		reads := 0
		read := func(_ context.Context, kind string) ([]store.SessionEvent, error) {
			reads++
			// B lands after the probe and the fired read, before usage is read.
			if reads == 3 {
				history = append(history, later...)
			}
			result := make([]store.SessionEvent, 0)
			for _, event := range history {
				if event.Type == kind {
					result = append(result, event)
				}
			}
			return result, nil
		}

		markers, err := compactionMarkers(t.Context(), read)
		if err != nil {
			t.Fatalf("compactionMarkers() error = %v", err)
		}
		index := slices.IndexFunc(markers, func(marker CompactionEnvelope) bool {
			return marker.Payload.CompactionID == "a"
		})
		if index < 0 {
			t.Fatalf("markers = %#v, want compaction a", markers)
		}
		if after := markers[index].ContextAfter; after != nil {
			t.Fatalf("compaction a ContextAfter = %#v, want none: usage at 5 follows compaction b", after)
		}
		snapshot, err := newContextHistory().extend(history)
		if err != nil || len(snapshot.Compactions) != 2 || snapshot.Compactions[0].ContextAfter != nil ||
			snapshot.Compactions[1].ContextAfter == nil || snapshot.Compactions[1].ContextAfter.Sequence != 5 {
			t.Fatalf("union snapshot borrowed compaction observations: %#v, %v", snapshot.Compactions, err)
		}
	})
}

func TestManagerLatestSessionEventByType(t *testing.T) {
	t.Parallel()

	t.Run("Should return the newest typed event for active and stopped sessions", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := createSession(t, h)
		ctx := testutil.Context(t)
		for revision := 1; revision <= 2; revision++ {
			if err := h.manager.AppendSessionEventIfAbsent(ctx, GoalEvent{
				EventID:         fmt.Sprintf("goal-snapshot-%d", revision),
				SessionID:       sess.ID,
				SyntheticTurnID: "goal-snapshot:" + sess.ID,
				AgentName:       "system",
				Type:            EventTypeGoalSnapshotChanged,
				Content:         json.RawMessage(fmt.Sprintf(`{"revision":%d}`, revision)),
				CreatedAt:       time.Now().UTC().Add(time.Duration(revision) * time.Second),
			}); err != nil {
				t.Fatalf("AppendSessionEventIfAbsent(%d) error = %v", revision, err)
			}
		}

		assertLatest := func(state string) {
			t.Helper()
			event, err := h.manager.LatestSessionEventByType(ctx, sess.ID, EventTypeGoalSnapshotChanged)
			if err != nil {
				t.Fatalf("LatestSessionEventByType(%s) error = %v", state, err)
			}
			if event == nil || event.ID != "goal-snapshot-2" {
				t.Fatalf("LatestSessionEventByType(%s) = %#v, want goal-snapshot-2", state, event)
			}
		}

		assertLatest("active")
		if err := h.manager.Stop(ctx, sess.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		assertLatest("stopped")
	})
}

func TestManagerEventsAndHistoryRetryClosedActiveRecorder(t *testing.T) {
	t.Parallel()

	t.Run("Should retry when finalization closes the active recorder during a query", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		originalRecorder := session.recorderHandle()
		if originalRecorder == nil {
			t.Fatal("recorderHandle() = nil, want active recorder")
		}
		if err := originalRecorder.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(original recorder) error = %v", err)
		}

		wantEvent := store.SessionEvent{
			ID:        "ev-retry",
			SessionID: session.ID,
			Sequence:  1,
			TurnID:    "turn-retry",
			Type:      "agent_message",
			AgentName: "coder",
			Content:   "{}",
		}
		stub := &queryRecorderStub{
			events:       []store.SessionEvent{wantEvent},
			history:      []store.TurnHistory{{TurnID: wantEvent.TurnID, Events: []store.SessionEvent{wantEvent}}},
			usage:        []store.TokenUsage{{TurnID: wantEvent.TurnID}},
			queryErrs:    []error{store.ErrClosed},
			metadataErrs: []error{store.ErrClosed},
			historyErrs: []error{
				store.ErrClosed,
			},
			usageErrs: []error{store.ErrClosed},
		}
		session.setRecorder(stub)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Fatalf("cleanup Stop() error = %v", err)
			}
		})

		events, err := h.manager.Events(testutil.Context(t), session.ID, store.EventQuery{})
		if err != nil {
			t.Fatalf("Events() error = %v", err)
		}
		if len(events) != 1 || events[0].ID != wantEvent.ID {
			t.Fatalf("Events() = %#v, want retry event", events)
		}
		if got := len(stub.queryCalls); got != 2 {
			t.Fatalf("Query() calls = %d, want 2", got)
		}

		metadata, err := h.manager.EventMetadata(t.Context(), session.ID, store.EventQuery{})
		if err != nil || len(metadata) != 1 || metadata[0].ID != wantEvent.ID {
			t.Fatalf("EventMetadata()=%#v/%v", metadata, err)
		}
		if len(stub.metadataCalls) != 2 {
			t.Fatalf("QueryEventMetadata() calls=%d, want 2", len(stub.metadataCalls))
		}

		history, err := h.manager.History(testutil.Context(t), session.ID, store.EventQuery{})
		if err != nil {
			t.Fatalf("History() error = %v", err)
		}
		if len(history) != 1 || history[0].TurnID != wantEvent.TurnID {
			t.Fatalf("History() = %#v, want retry history", history)
		}
		if got := len(stub.historyCall); got != 2 {
			t.Fatalf("History() calls = %d, want 2", got)
		}

		usage, err := h.manager.TokenUsage(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("TokenUsage() error = %v", err)
		}
		if len(usage) != 1 || usage[0].TurnID != wantEvent.TurnID {
			t.Fatalf("TokenUsage() = %#v, want retry usage", usage)
		}
		if got := stub.usageCalls; got != 2 {
			t.Fatalf("ListTokenUsage() calls = %d, want 2", got)
		}
	})
}

func TestManagerEventsRejectTraversalSessionID(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	escapedID := createEscapedStoredSession(t, h)

	events, err := h.manager.Events(testutil.Context(t), "../"+escapedID, store.EventQuery{})
	if !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("Events(traversal) error = %v, want ErrSessionNotFound", err)
	}
	if events != nil {
		t.Fatalf("Events(traversal) = %#v, want nil", events)
	}
}

func TestManagerOpenQueryRecorderValidationAndCleanup(t *testing.T) {
	t.Parallel()

	// The manager resolves migrated Global scope from the catalog while retaining
	// the creation witness's immutable events.db owner, including substitution refusal.
	for _, foreignOwner := range []bool{false, true} {
		name := "Should read migrated Global history through its original database owner"
		if foreignOwner {
			name = "Should refuse substituted metadata and database owners for Global history"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			catalog := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionCatalog(catalog))
			const sessionID = "sess-retained-global"
			const originalWorkspaceID = "ws-retired-home"
			const profileJSON = `{"version":3,"agent_name":"coder","provider":"claude","speed":"normal","workspace_id":"ws-retired-home","cwd":"/retained-home","sandbox_mode":"none","permissions":"approve-all"}`
			const optionsJSON = `{"session_id":"sess-retained-global","network_owner_key":"session:sess-retained-global","network_participation":{"version":"network-participation/v1","mode":"local","source":"built_in_local"},"session_type":"user"}`
			var profile store.SessionCreationProfile
			var options store.SessionCreationOptions
			if err := json.Unmarshal([]byte(profileJSON), &profile); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(optionsJSON), &options); err != nil {
				t.Fatal(err)
			}
			ref, err := catalog.PutSessionCreationProfile(t.Context(), profile)
			if err != nil {
				t.Fatal(err)
			}
			policy, err := profile.PolicySpecDigest()
			if err != nil {
				t.Fatal(err)
			}
			creation, err := profile.CreationDigest(options)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 10, 4, 9, 35, 0, 0, time.UTC)
			_, err = catalog.RegisterSessionWithCreationIdentity(t.Context(), new(store.SessionInfo{
				ID: sessionID, ProfileID: store.DefaultProfileID, AgentName: "coder", Provider: "claude",
				State: string(StateStopped), RuntimeStatus: store.SessionRuntimeReady, CreatedAt: now, UpdatedAt: now,
			}), store.SessionCreationIdentity{CreationProfileRef: ref, PolicySpecDigest: policy, CreationDigest: creation})
			if err != nil {
				t.Fatal(err)
			}
			workspaceID := originalWorkspaceID
			if foreignOwner {
				workspaceID = "ws-substituted"
			}
			sessionDir := filepath.Join(h.homePaths.SessionsDir, sessionID)
			metaPath := store.SessionMetaFile(sessionDir)
			if err := os.MkdirAll(sessionDir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := store.WriteSessionMeta(metaPath, &store.SessionMeta{
				ID: sessionID, AgentName: "coder", Provider: "claude", WorkspaceID: workspaceID,
				State: string(StateStopped), RuntimeStatus: store.SessionRuntimeReady,
				CreationProfile: &profile, CreationOptions: &options, CreationProfileRef: ref,
				PolicySpecDigest: policy, CreationDigest: creation, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				t.Fatal(err)
			}
			database, err := sessiondb.OpenSessionDB(
				t.Context(),
				testSessionDBOwner(sessionID, workspaceID),
				store.SessionDBFile(sessionDir),
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := database.Record(t.Context(), store.SessionEvent{
				TurnID: "turn-retained", Type: acp.EventTypeAgentMessage, AgentName: "coder",
				Content: `{"type":"agent_message","text":"Retained work"}`, Timestamp: now,
			}); err != nil {
				t.Fatal(err)
			}
			if err := database.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(metaPath)
			if err != nil {
				t.Fatal(err)
			}
			owner, ownerErr := h.manager.SessionOwner(t.Context(), sessionID)
			if foreignOwner {
				if !errors.Is(ownerErr, store.ErrSessionWorkspaceMismatch) {
					t.Fatalf("SessionOwner(substituted) = %v, want catalog refusal", ownerErr)
				}
			} else {
				if ownerErr != nil || owner.WorkspaceID != "" {
					t.Fatalf("SessionOwner(global) = %+v, %v", owner, ownerErr)
				}
				info, err := h.manager.Status(t.Context(), sessionID)
				if err != nil || info.WorkspaceID != "" || info.ProfileID != store.DefaultProfileID {
					t.Fatalf("Status(global) = %+v, %v", info, err)
				}
				if err := h.manager.UpgradeSessionDatabase(t.Context(), sessionID); err != nil {
					t.Fatal(err)
				}
			}
			entries, readErr := h.manager.Events(t.Context(), sessionID, store.EventQuery{})
			if foreignOwner {
				if !errors.Is(readErr, store.ErrSessionWorkspaceMismatch) {
					t.Fatalf("Events(substituted) = %v, want catalog refusal", readErr)
				}
			} else if readErr != nil || len(entries) != 1 || !strings.Contains(entries[0].Content, "Retained work") {
				t.Fatalf("Events(global) = %+v, %v", entries, readErr)
			}
			after, err := os.ReadFile(metaPath)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("read changed retained metadata: %v", err)
			}
		})
	}

	// Invariant: unrelated readers can cancel or finish the migration after the first reader disconnects.
	t.Run("Should isolate cancellation between callers of one session database upgrade", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var upgrades sessionDatabaseUpgrades
			var attempts atomic.Int32
			apply := func(ctx context.Context, _ string) error {
				if attempts.Add(1) == 1 {
					<-ctx.Done()
					return ctx.Err()
				}
				return nil
			}
			start := func(ctx context.Context) <-chan error {
				result := make(chan error, 1)
				go func() { result <- upgrades.run(ctx, "session", apply) }()
				synctest.Wait()
				return result
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			leader := start(ctx)
			live := start(t.Context())
			waiterCtx, quit := context.WithCancel(t.Context())
			waiter := start(waiterCtx)
			quit()
			synctest.Wait()
			select {
			case err := <-waiter:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled waiter = %v", err)
				}
			default:
				t.Fatal("waiter blocked after cancellation")
			}
			if got := attempts.Load(); got != 1 {
				t.Fatalf("concurrent writers = %d, want 1", got)
			}
			cancel()
			if err := <-leader; !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled leader = %v", err)
			}
			if err := <-live; err != nil || attempts.Load() != 2 {
				t.Fatalf("live reader = %v, attempts = %d", err, attempts.Load())
			}
		})
	})

	// Invariant: concurrent first reads and background maintenance share one migration of a stopped history.
	t.Run("Should upgrade an older schema once across concurrent history reads", func(t *testing.T) {
		h := newHarness(t)
		sess := createSession(t, h)
		ctx := testutil.Context(t)
		if err := h.manager.Stop(ctx, sess.ID); err != nil {
			t.Fatal(err)
		}
		var writers atomic.Int32
		var current atomic.Bool
		query, writer := h.manager.openQueryStore, h.manager.openStore
		h.manager.openQueryStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
			if !current.Load() {
				return nil, store.ErrSchemaBehind
			}
			return query(ctx, owner, path)
		}
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			writers.Add(1)
			recorder, err := writer(ctx, owner, path)
			current.Store(err == nil)
			return recorder, err
		}
		results := make(chan error, 8)
		for range cap(results) {
			go func() {
				_, err := h.manager.Events(ctx, sess.ID, store.EventQuery{})
				results <- err
			}()
		}
		for range cap(results) {
			if err := <-results; err != nil {
				t.Errorf("Events() = %v", err)
			}
		}
		if writers.Load() != 1 {
			t.Fatalf("writer opens = %d, want 1", writers.Load())
		}
		h.manager.openQueryStore = func(context.Context, store.SessionDBOwner, string) (EventReadCloser, error) {
			return nil, store.ErrSchemaAhead
		}
		if _, err := h.manager.Events(ctx, sess.ID, store.EventQuery{}); !errors.Is(err, store.ErrSchemaAhead) ||
			writers.Load() != 1 {
			t.Fatalf("ahead schema error = %v, writers = %d", err, writers.Load())
		}
	})

	// Invariant: startup upgrades only older owned databases through the writer,
	// including a projection repair that outlasts the reader's open bound while the
	// caller is still live, allows an owned pre-bind session without history, and refuses missing bound
	// histories while incompatible databases remain read-only.
	// Owner: Manager recorder boundary; canonical suite: query_test.go.
	acpID := "acp-1"
	readerBoundExpired := fmt.Errorf("store: open legacy transcript for upgrade: %w", context.DeadlineExceeded)
	for _, tc := range []struct {
		name         string
		readErr      error
		cancelCaller bool
		wantWriter   bool
	}{
		{name: "older schema", readErr: store.ErrSchemaBehind, wantWriter: true},
		{name: "projection outlasting the reader bound", readErr: readerBoundExpired, wantWriter: true},
		{name: "live callers after the reader bound", readErr: readerBoundExpired, cancelCaller: true},
		{name: "ahead schema", readErr: store.ErrSchemaAhead},
		{name: "unreadable schema", readErr: errors.New("unreadable history")},
	} {
		t.Run("Should upgrade only "+tc.name, func(t *testing.T) {
			h := newHarness(t)
			sess := createSession(t, h)
			if err := h.manager.Stop(testutil.Context(t), sess.ID); err != nil {
				t.Fatal(err)
			}
			writerOpens := 0
			original := h.manager.openStore
			callerCtx, cancelCaller := context.WithCancel(testutil.Context(t))
			defer cancelCaller()
			h.manager.openQueryStore = func(context.Context, store.SessionDBOwner, string) (EventReadCloser, error) {
				if tc.cancelCaller {
					cancelCaller()
				}
				return nil, tc.readErr
			}
			h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
				writerOpens++
				return original(ctx, owner, path)
			}
			err := h.manager.UpgradeSessionDatabase(callerCtx, sess.ID)
			if tc.wantWriter && (err != nil || writerOpens != 1) {
				t.Fatalf("upgrade=%v, writers=%d", err, writerOpens)
			}
			if !tc.wantWriter && (!errors.Is(err, tc.readErr) || writerOpens != 0) {
				t.Fatalf("refusal=%v, writers=%d", err, writerOpens)
			}
		})
	}

	t.Run("Should allow an accepted unbound session with no event database at boot", func(t *testing.T) {
		h := newHarness(t)
		accepted, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.UpgradeSessionDatabase(testutil.Context(t), accepted.ID); err != nil {
			t.Fatalf("UpgradeSessionDatabase(unbound) error = %v", err)
		}
	})

	for _, tc := range []struct {
		name       string
		status     store.SessionRuntimeStatus
		transition store.SessionRuntimeTransition
		acpID      *string
	}{
		{"bound session", store.SessionRuntimeReady, store.SessionRuntimeTransitionInitialBind, nil},
		{"previously bound unbound session", store.SessionRuntimeUnbound, store.SessionRuntimeTransitionInitialBind, nil},
		{"unbound session with ACP identity", store.SessionRuntimeUnbound, store.SessionRuntimeTransitionNone, &acpID},
	} {
		t.Run("Should refuse a missing event database for a "+tc.name, func(t *testing.T) {
			h := newHarness(t)
			dbPath := writeStoppedSessionArtifacts(t, h, "stored-no-db", false)
			metaPath := store.SessionMetaFile(filepath.Dir(dbPath))
			meta, err := store.ReadSessionMeta(metaPath)
			if err != nil {
				t.Fatal(err)
			}
			meta.RuntimeStatus = tc.status
			meta.RuntimeTransition = tc.transition
			meta.ACPSessionID = tc.acpID
			if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.UpgradeSessionDatabase(
				testutil.Context(t),
				meta.ID,
			); !errors.Is(
				err,
				ErrSessionNotFound,
			) {
				t.Fatalf("UpgradeSessionDatabase(%s without db) error = %v, want ErrSessionNotFound", tc.name, err)
			}
		})
	}

	t.Run("Should requires context and session id", func(t *testing.T) {
		h := newHarness(t)
		var nilCtx context.Context
		if _, _, err := h.manager.openQueryRecorder(nilCtx, "sess-1"); err == nil {
			t.Fatal("openQueryRecorder(nil, id) error = nil, want non-nil")
		}
		if _, _, err := h.manager.openQueryRecorder(testutil.Context(t), "   "); err == nil {
			t.Fatal("openQueryRecorder(ctx, blank) error = nil, want non-nil")
		}
	})

	t.Run("Should active session with nil recorder falls back to stored events", func(t *testing.T) {
		h := newHarness(t)
		session := createSession(t, h)
		t.Cleanup(func() {
			if session.recorderHandle() == nil {
				recorder, restoreErr := h.manager.openStore(
					testutil.Context(t),
					testSessionDBOwner(session.ID, session.WorkspaceID),
					session.DBPath(),
				)
				if restoreErr != nil {
					t.Errorf("restore recorder for Stop(%q) cleanup error = %v", session.ID, restoreErr)
					return
				}
				session.setRecorder(recorder)
			}
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		eventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		if events := collectEvents(t, eventsCh); len(events) == 0 {
			t.Fatal("Prompt() returned no events, want stored transcript data")
		}
		recorder := session.recorderHandle()
		if recorder == nil {
			t.Fatal("recorderHandle() = nil, want active recorder")
		}
		if err := recorder.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(recorder) error = %v", err)
		}
		session.setRecorder(nil)
		queried, err := h.manager.Events(testutil.Context(t), session.ID, store.EventQuery{})
		if err != nil {
			t.Fatalf("Events(active with nil recorder) error = %v", err)
		}
		if len(queried) == 0 {
			t.Fatal("Events(active with nil recorder) = 0, want persisted events")
		}
		history, err := h.manager.History(testutil.Context(t), session.ID, store.EventQuery{})
		if err != nil {
			t.Fatalf("History(active with nil recorder) error = %v", err)
		}
		if len(history) == 0 {
			t.Fatal("History(active with nil recorder) = 0, want persisted turns")
		}
		page, err := h.manager.TranscriptPage(testutil.Context(t), session.ID, transcript.PageQuery{})
		if err != nil {
			t.Fatalf("TranscriptPage(active with nil recorder) error = %v", err)
		}
		if len(page.Entries) == 0 {
			t.Fatal("TranscriptPage(active with nil recorder) = 0, want persisted entries")
		}
	})

	t.Run("Should wait for finalization before returning active recorder", func(t *testing.T) {
		h := newHarness(t)
		session := createSession(t, h)
		done := make(chan struct{})
		h.manager.mu.Lock()
		h.manager.finalizing[session.ID] = &sessionFinalization{done: done}
		h.manager.mu.Unlock()
		t.Cleanup(func() {
			h.manager.finishFinalization(session.ID, nil)
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})

		ctx, cancel := context.WithCancel(testutil.Context(t))
		cancel()
		if _, _, err := h.manager.openQueryRecorder(ctx, session.ID); !errors.Is(err, context.Canceled) {
			t.Fatalf("openQueryRecorder(finalizing canceled ctx) error = %v, want context.Canceled", err)
		}
	})

	t.Run("Should wait for finalization before reading a closed recorder handle", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)

		eventsCh, err := h.manager.Prompt(testutil.Context(t), session.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		runtimeEvents := collectEvents(t, eventsCh)
		if len(runtimeEvents) == 0 {
			t.Fatal("Prompt() returned no runtime events, want recorded prompt events")
		}

		activeEvents, err := h.manager.Events(testutil.Context(t), session.ID, store.EventQuery{})
		if err != nil {
			t.Fatalf("Events(active) error = %v", err)
		}
		if len(activeEvents) == 0 {
			t.Fatal("Events(active) returned no events, want persisted session events")
		}

		recorder := session.recorderHandle()
		if recorder == nil {
			t.Fatal("recorderHandle() = nil, want active recorder")
		}
		if err := recorder.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(active recorder) error = %v", err)
		}

		done := make(chan struct{})
		h.manager.mu.Lock()
		h.manager.finalizing[session.ID] = &sessionFinalization{done: done}
		h.manager.mu.Unlock()

		type queryResult struct {
			events []store.SessionEvent
			err    error
		}
		started := make(chan struct{})
		resultCh := make(chan queryResult, 1)
		ctx, cancel := context.WithTimeout(testutil.Context(t), 5*time.Second)
		defer cancel()
		go func() {
			close(started)
			got, cleanup, err := h.manager.openQueryRecorder(ctx, session.ID)
			if err != nil {
				resultCh <- queryResult{err: err}
				return
			}
			events, err := got.Query(ctx, store.EventQuery{})
			if cleanupErr := cleanup(); cleanupErr != nil && err == nil {
				err = cleanupErr
			}
			resultCh <- queryResult{events: events, err: err}
		}()

		<-started
		select {
		case result := <-resultCh:
			t.Fatalf(
				"openQueryRecorder returned before finalization finished: events=%d err=%v",
				len(result.events),
				result.err,
			)
		case <-time.After(50 * time.Millisecond):
		}

		now := time.Now().UTC()
		if err := session.beginStopping(now); err != nil {
			t.Fatalf("beginStopping() error = %v", err)
		}
		if err := session.markStopped(now); err != nil {
			t.Fatalf("markStopped() error = %v", err)
		}
		if err := h.manager.persistSessionMetadataOnly(session); err != nil {
			t.Fatalf("writeMeta(stopped) error = %v", err)
		}
		h.manager.removeActive(session.ID)
		h.manager.finishFinalization(session.ID, nil)

		result := <-resultCh
		if result.err != nil {
			t.Fatalf("openQueryRecorder(finalized active) error = %v", result.err)
		}
		if err := compareQueriedSessionEvents(activeEvents, result.events); err != nil {
			t.Fatalf("openQueryRecorder(finalized active) events mismatch: %v", err)
		}
	})

	t.Run("Should missing session metadata", func(t *testing.T) {
		h := newHarness(t)
		if _, _, err := h.manager.openQueryRecorder(
			testutil.Context(t),
			"missing",
		); !errors.Is(
			err,
			ErrSessionNotFound,
		) {
			t.Fatalf("openQueryRecorder(missing) error = %v, want ErrSessionNotFound", err)
		}
	})

	t.Run("Should missing database file", func(t *testing.T) {
		h := newHarness(t)
		writeStoppedSessionArtifacts(t, h, "stored-no-db", false)

		if _, _, err := h.manager.openQueryRecorder(
			testutil.Context(t),
			"stored-no-db",
		); !errors.Is(
			err,
			ErrSessionNotFound,
		) {
			t.Fatalf("openQueryRecorder(no db) error = %v, want ErrSessionNotFound", err)
		}
	})

	t.Run("Should store open failure", func(t *testing.T) {
		openErr := errors.New("boom")
		h := newHarness(t, WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			return nil, openErr
		}))
		writeStoppedSessionArtifacts(t, h, "stored-open-failure", true)

		if _, _, err := h.manager.openQueryRecorder(
			testutil.Context(t),
			"stored-open-failure",
		); !errors.Is(
			err,
			openErr,
		) {
			t.Fatalf("openQueryRecorder(open failure) error = %v, want wrapped %v", err, openErr)
		}
	})

	t.Run("Should hide query pool quiescence behind session absence", func(t *testing.T) {
		h := newHarness(t, WithQueryStore(func(context.Context, store.SessionDBOwner, string) (EventReadCloser, error) {
			return nil, sessiondb.ErrReadOnlyPoolQuiescing
		}))
		writeStoppedSessionArtifacts(t, h, "stored-quiescing", true)

		if _, _, err := h.manager.openQueryRecorder(
			testutil.Context(t),
			"stored-quiescing",
		); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("openQueryRecorder(quiescing) error = %v, want ErrSessionNotFound", err)
		}
	})

	t.Run("Should cleanup closes reopened recorder", func(t *testing.T) {
		recorder := &queryRecorderStub{}
		h := newHarness(t, WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
			return recorder, nil
		}))
		writeStoppedSessionArtifacts(t, h, "stored-cleanup", true)

		got, cleanup, err := h.manager.openQueryRecorder(testutil.Context(t), "stored-cleanup")
		if err != nil {
			t.Fatalf("openQueryRecorder(cleanup) error = %v", err)
		}
		if got != recorder {
			t.Fatalf("openQueryRecorder(cleanup) recorder = %T, want queryRecorderStub", got)
		}
		if cleanup == nil {
			t.Fatal("openQueryRecorder(cleanup) cleanup = nil, want non-nil")
		}
		if err := cleanup(); err != nil {
			t.Fatalf("cleanup() error = %v", err)
		}
		if recorder.closeCalls != 1 {
			t.Fatalf("cleanup() close calls = %d, want 1", recorder.closeCalls)
		}
	})
}

func TestReadMetaAndQueryHelpers(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	if _, err := h.manager.readMetaWithContext(testutil.Context(t), "   "); err == nil {
		t.Fatal("readMeta(blank) error = nil, want non-nil")
	}
	if _, err := h.manager.readMetaWithContext(testutil.Context(t), "missing"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("readMetaWithContext(missing) error = %v, want ErrSessionNotFound", err)
	}

	invalidDir := filepath.Join(h.homePaths.SessionsDir, "invalid")
	if err := os.MkdirAll(invalidDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(invalid) error = %v", err)
	}
	if err := os.WriteFile(store.SessionMetaFile(invalidDir), []byte("{"), 0o644); err != nil {
		t.Fatalf("WriteFile(invalid meta) error = %v", err)
	}
	if _, err := h.manager.readMetaWithContext(testutil.Context(t), "invalid"); err == nil {
		t.Fatal("readMetaWithContext(invalid) error = nil, want non-nil")
	}

	acpID := "  acp-123  "
	stopReason := store.StopTimeout
	createdAt := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(time.Minute)
	info := sessionInfoFromMeta(&store.SessionMeta{
		ID:              "sess-1",
		Name:            "stored",
		AgentName:       "coder",
		Provider:        "codex",
		Model:           "  gpt-4o  ",
		ReasoningEffort: "  high  ",
		WorkspaceID:     "ws-1",
		CreationOptions: &store.SessionCreationOptions{},
		State:           string(StateStopped),
		RuntimeStatus:   store.SessionRuntimeReady,
		StopReason:      &stopReason,
		StopDetail:      "deadline exceeded",
		ACPSessionID:    &acpID,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	})
	if got := info.ACPSessionID; got != "acp-123" {
		t.Fatalf("sessionInfoFromMeta().ACPSessionID = %q, want %q", got, "acp-123")
	}
	if got := info.Provider; got != "codex" {
		t.Fatalf("sessionInfoFromMeta().Provider = %q, want %q", got, "codex")
	}
	if got := info.Model; got != "gpt-4o" {
		t.Fatalf("sessionInfoFromMeta().Model = %q, want %q", got, "gpt-4o")
	}
	if got := info.ReasoningEffort; got != "high" {
		t.Fatalf("sessionInfoFromMeta().ReasoningEffort = %q, want %q", got, "high")
	}
	if got := info.Speed; got != speedpkg.SpeedNormal {
		t.Fatalf("sessionInfoFromMeta().Speed = %q, want %q for legacy metadata", got, speedpkg.SpeedNormal)
	}
	if got := info.State; got != StateStopped {
		t.Fatalf("sessionInfoFromMeta().State = %q, want %q", got, StateStopped)
	}
	if got := info.Type; got != SessionTypeUser {
		t.Fatalf("sessionInfoFromMeta().Type = %q, want %q", got, SessionTypeUser)
	}
	if got := info.StopReason; got != store.StopTimeout {
		t.Fatalf("sessionInfoFromMeta().StopReason = %q, want %q", got, store.StopTimeout)
	}
	if got := info.StopDetail; got != "deadline exceeded" {
		t.Fatalf("sessionInfoFromMeta().StopDetail = %q, want %q", got, "deadline exceeded")
	}

	t.Run("Should keep stop fields empty when omitted", func(t *testing.T) {
		infoWithoutStop := sessionInfoFromMeta(&store.SessionMeta{
			ID:            "sess-legacy",
			AgentName:     "coder",
			WorkspaceID:   "ws-1",
			State:         string(StateStopped),
			RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt:     createdAt,
			UpdatedAt:     updatedAt,
		})
		if got := infoWithoutStop.StopReason; got != "" {
			t.Fatalf("sessionInfoFromMeta().StopReason = %q, want empty", got)
		}
		if got := infoWithoutStop.StopDetail; got != "" {
			t.Fatalf("sessionInfoFromMeta().StopDetail = %q, want empty", got)
		}
	})

	sameTime := time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC)
	sorted := sortSessionInfos([]*Info{
		{ID: "b", CreatedAt: sameTime},
		nil,
		{ID: "a", CreatedAt: sameTime},
		{ID: "c", CreatedAt: sameTime.Add(time.Minute)},
	})
	if got := []string{sorted[0].ID, sorted[1].ID, sorted[2].ID}; strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("sortSessionInfos() ids = %v, want [a b c]", got)
	}

	if got := stringValue(nil); got != "" {
		t.Fatalf("stringValue(nil) = %q, want empty", got)
	}
	if got := stringValue(&acpID); got != "acp-123" {
		t.Fatalf("stringValue(channeld) = %q, want %q", got, "acp-123")
	}
}

func compareQueriedSessionEvents(want []store.SessionEvent, got []store.SessionEvent) error {
	if len(got) != len(want) {
		return fmt.Errorf("count = %d, want %d", len(got), len(want))
	}
	for index := range want {
		if got[index].ID != want[index].ID {
			return fmt.Errorf("event[%d].id = %q, want %q", index, got[index].ID, want[index].ID)
		}
		if got[index].Sequence != want[index].Sequence {
			return fmt.Errorf(
				"event[%d].sequence = %d, want %d",
				index,
				got[index].Sequence,
				want[index].Sequence,
			)
		}
		if got[index].SessionID != want[index].SessionID {
			return fmt.Errorf("event[%d].session_id = %q, want %q", index, got[index].SessionID, want[index].SessionID)
		}
		if got[index].TurnID != want[index].TurnID {
			return fmt.Errorf("event[%d].turn_id = %q, want %q", index, got[index].TurnID, want[index].TurnID)
		}
		if got[index].Type != want[index].Type {
			return fmt.Errorf("event[%d].type = %q, want %q", index, got[index].Type, want[index].Type)
		}
		if got[index].AgentName != want[index].AgentName {
			return fmt.Errorf(
				"event[%d].agent_name = %q, want %q",
				index,
				got[index].AgentName,
				want[index].AgentName,
			)
		}
		if got[index].Content != want[index].Content {
			return fmt.Errorf("event[%d].content = %q, want %q", index, got[index].Content, want[index].Content)
		}
		if !got[index].Timestamp.Equal(want[index].Timestamp) {
			return fmt.Errorf(
				"event[%d].timestamp = %s, want %s",
				index,
				got[index].Timestamp.UTC().Format(time.RFC3339Nano),
				want[index].Timestamp.UTC().Format(time.RFC3339Nano),
			)
		}
	}
	return nil
}

func TestNewAgentProcessDefaultsAndNotifierNoop(t *testing.T) {
	t.Parallel()

	args := []string{"--json"}
	caps := acp.Caps{ConfigOptions: []acp.SessionConfigOption{{
		ID: "model", Values: []acp.SessionConfigOptionValue{{Value: "gpt-5.6"}},
	}}}
	proc := NewAgentProcess(AgentProcessOptions{
		PID:       42,
		AgentName: "coder",
		Args:      args,
		Caps:      caps,
	})
	args[0] = "--changed"
	caps.ConfigOptions[0].Values[0].Value = "mutated input"

	select {
	case <-proc.Done():
	default:
		t.Fatal("Done() channel is not closed by default")
	}
	if err := proc.Wait(); err != nil {
		t.Fatalf("Wait() error = %v, want nil", err)
	}
	if got := proc.Stderr(); got != "" {
		t.Fatalf("Stderr() = %q, want empty", got)
	}
	if got := proc.Args[0]; got != "--json" {
		t.Fatalf("NewAgentProcess() copied args = %q, want %q", got, "--json")
	}
	firstCaps := proc.CapsSnapshot()
	firstCaps.ConfigOptions[0].Values[0].Value = "mutated output"
	if got := proc.CapsSnapshot().ConfigOptions[0].Values[0].Value; got != "gpt-5.6" {
		t.Fatalf("CapsSnapshot() value = %q, want isolated gpt-5.6", got)
	}
}

func writeStoppedSessionArtifacts(t *testing.T, h *harness, id string, withDB bool) string {
	t.Helper()

	sessionDir := filepath.Join(h.homePaths.SessionsDir, id)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", sessionDir, err)
	}

	now := time.Date(2026, 4, 3, 11, 0, 0, 0, time.UTC)
	if err := store.WriteSessionMeta(store.SessionMetaFile(sessionDir), &store.SessionMeta{
		ID:            id,
		Name:          "stored",
		AgentName:     "coder",
		WorkspaceID:   h.workspaceID,
		State:         string(StateStopped),
		RuntimeStatus: store.SessionRuntimeReady,
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("WriteSessionMeta(%q) error = %v", id, err)
	}

	dbPath := store.SessionDBFile(sessionDir)
	if withDB {
		if err := os.WriteFile(dbPath, nil, 0o644); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", dbPath, err)
		}
	}

	return dbPath
}

func createEscapedStoredSession(t *testing.T, h *harness) string {
	t.Helper()

	escapedID := "escaped-session"
	escapedDir := filepath.Join(filepath.Dir(h.homePaths.SessionsDir), escapedID)
	if err := os.MkdirAll(escapedDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", escapedDir, err)
	}

	now := time.Now().UTC()
	if err := store.WriteSessionMeta(store.SessionMetaFile(escapedDir), &store.SessionMeta{
		ID:            escapedID,
		Name:          "escaped",
		AgentName:     "coder",
		WorkspaceID:   h.workspaceID,
		SessionType:   string(SessionTypeUser),
		State:         string(StateStopped),
		RuntimeStatus: store.SessionRuntimeReady,
		CreatedAt:     now.Add(-time.Minute),
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("WriteSessionMeta(%q) error = %v", escapedDir, err)
	}

	recorder, err := h.manager.openStore(
		testutil.Context(t),
		testSessionDBOwner(escapedID, h.workspaceID),
		store.SessionDBFile(escapedDir),
	)
	if err != nil {
		t.Fatalf("openStore(%q) error = %v", escapedID, err)
	}
	t.Cleanup(func() {
		if err := recorder.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close(recorder) error = %v", err)
		}
	})

	if err := recorder.Record(testutil.Context(t), store.SessionEvent{
		TurnID:    "turn-1",
		Type:      acp.EventTypeAgentMessage,
		AgentName: "coder",
		Content:   `{"type":"agent_message","text":"escaped"}`,
		Timestamp: now,
	}); err != nil {
		t.Fatalf("Record() error = %v", err)
	}

	return escapedID
}

type queryRecorderStub struct {
	events        []store.SessionEvent
	history       []store.TurnHistory
	usage         []store.TokenUsage
	queryErr      error
	queryErrs     []error
	metadataErrs  []error
	metadataCalls []store.EventQuery
	historyErr    error
	historyErrs   []error
	usageErrs     []error
	closeCalls    int
	queryCalls    []store.EventQuery
	historyCall   []store.EventQuery
	usageCalls    int
	appendErrs    []error
	appendCalls   int
	onAppend      func()
}

func (s *queryRecorderStub) ListTokenUsage(context.Context) ([]store.TokenUsage, error) {
	s.usageCalls++
	if len(s.usageErrs) > 0 {
		err := s.usageErrs[0]
		s.usageErrs = s.usageErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	return append([]store.TokenUsage(nil), s.usage...), nil
}

func (s *queryRecorderStub) Record(context.Context, store.SessionEvent) error {
	return nil
}

func (s *queryRecorderStub) RecordTokenUsage(context.Context, store.TokenUsage) error {
	return nil
}

func (s *queryRecorderStub) AppendEventIfAbsent(
	_ context.Context,
	event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	s.appendCalls++
	if s.onAppend != nil {
		s.onAppend()
	}
	if len(s.appendErrs) > 0 {
		err := s.appendErrs[0]
		s.appendErrs = s.appendErrs[1:]
		if err != nil {
			return store.SessionEvent{}, false, err
		}
	}
	return event, true, nil
}

func (s *queryRecorderStub) Query(_ context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	s.queryCalls = append(s.queryCalls, query)
	if len(s.queryErrs) > 0 {
		err := s.queryErrs[0]
		s.queryErrs = s.queryErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	if s.queryErr != nil {
		return nil, s.queryErr
	}
	return append([]store.SessionEvent(nil), s.events...), nil
}

func (s *queryRecorderStub) QueryEventMetadata(
	_ context.Context,
	query store.EventQuery,
) ([]store.EventMetadata, error) {
	s.metadataCalls = append(s.metadataCalls, query)
	if len(s.metadataErrs) > 0 {
		err := s.metadataErrs[0]
		s.metadataErrs = s.metadataErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	metadata := make([]store.EventMetadata, 0, len(s.events))
	for _, event := range s.events {
		metadata = append(metadata, store.EventMetadata{
			ID:        event.ID,
			SessionID: event.SessionID,
			Sequence:  event.Sequence,
			TurnID:    event.TurnID,
			Type:      event.Type,
			AgentName: event.AgentName,
			Timestamp: event.Timestamp,
		})
	}
	return metadata, nil
}

func (s *queryRecorderStub) MaxEventSequence(context.Context) (int64, error) {
	var maximum int64
	for _, event := range s.events {
		maximum = max(maximum, event.Sequence)
	}
	return maximum, nil
}

func (s *queryRecorderStub) History(_ context.Context, query store.EventQuery) ([]store.TurnHistory, error) {
	s.historyCall = append(s.historyCall, query)
	if len(s.historyErrs) > 0 {
		err := s.historyErrs[0]
		s.historyErrs = s.historyErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	if s.historyErr != nil {
		return nil, s.historyErr
	}
	return append([]store.TurnHistory(nil), s.history...), nil
}

func (s *queryRecorderStub) Close(context.Context) error {
	s.closeCalls++
	return nil
}

func TestManagerUnreadableMetadataWarnings(t *testing.T) {
	t.Parallel()
	t.Run("Should bound repeated list warnings and report changed failures immediately", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
		h := newHarness(
			t,
			WithLogger(slog.New(slog.NewJSONHandler(&logs, nil))),
			WithNow(func() time.Time { return now }),
		)
		for i := range 8 {
			dir := filepath.Join(h.homePaths.SessionsDir, fmt.Sprintf("bad-%d", i))
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(store.SessionMetaFile(dir), []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		list := func() {
			t.Helper()
			infos, err := h.manager.ListAll(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(infos) != 0 {
				t.Fatal("unreadable sessions returned")
			}
		}
		for range 12 {
			list()
		}
		if count := strings.Count(logs.String(), "session: skip unreadable session metadata"); count != 1 {
			t.Fatalf("warnings = %d, want 1", count)
		}
		checked, failures, err := h.manager.SessionMetadataHealth(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if checked != 8 || failures.Count != 8 || len(failures.Samples) != 5 {
			t.Fatalf("health = %d, %#v", checked, failures)
		}
		if err := os.WriteFile(
			store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, "bad-7")),
			[]byte("[]"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		list()
		if count := strings.Count(logs.String(), "session: skip unreadable session metadata"); count != 2 {
			t.Fatalf("new failure warnings = %d, want 2", count)
		}
		now = now.Add(5 * time.Minute)
		list()
		if count := strings.Count(logs.String(), "session: skip unreadable session metadata"); count != 3 {
			t.Fatalf("backoff warnings = %d, want 3", count)
		}
	})
}

func TestSessionWorkspaceFilter(t *testing.T) {
	t.Run("Should normalize selection and bind cursor identity to the full workspace set", func(t *testing.T) {
		t.Parallel()
		query := ListQuery{
			ReadScope:     store.ReadScope{AllProfiles: true},
			AllWorkspaces: true,
			WorkspaceIDs:  []string{" ws-a ", workspaceaccess.UserSelector, "ws-a"},
		}
		normalized, err := normalizeListQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(normalized.WorkspaceIDs, []string{workspaceaccess.UserSelector, "ws-a"}) {
			t.Fatalf("selection = %v", normalized.WorkspaceIDs)
		}
		fingerprint, err := sessionListFingerprintForQuery(normalized)
		if err != nil {
			t.Fatal(err)
		}
		normalized.WorkspaceIDs = []string{"ws-b"}
		other, err := sessionListFingerprintForQuery(normalized)
		if err != nil {
			t.Fatal(err)
		}
		if fingerprint == other {
			t.Fatal("different selections share cursor identity")
		}
		for _, id := range []string{"", "ws-a"} {
			if !sessionMatchesWorkspaceIDs(id, []string{workspaceaccess.UserSelector, "ws-a"}) {
				t.Fatalf("excluded %q", id)
			}
		}
		if sessionMatchesWorkspaceIDs("ws-b", []string{workspaceaccess.UserSelector, "ws-a"}) {
			t.Fatal("included another project")
		}
	})
	for _, values := range [][]string{{""}, {"global"}} {
		t.Run("Should reject reserved or empty filter "+strings.Join(values, ","), func(t *testing.T) {
			t.Parallel()
			_, err := NormalizeWorkspaceIDs(values, true)
			if !errors.Is(err, ErrListQueryInvalid) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	t.Run("Should reject a filter without aggregate breadth", func(t *testing.T) {
		t.Parallel()
		_, err := NormalizeWorkspaceIDs([]string{"ws-a"}, false)
		if !errors.Is(err, ErrListQueryInvalid) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestSessionInfoFromCatalogKeepsEffectiveWorkspaceAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should project the persisted grant for a session that is not loaded", func(t *testing.T) {
		t.Parallel()
		info := InfoFromCatalog(&store.SessionInfo{ID: "sess-granted", EffectiveWorkspaceAccess: "unrestricted"})
		if info.EffectiveWorkspaceAccess != "unrestricted" {
			t.Fatalf(
				"EffectiveWorkspaceAccess = %q, want the persisted unrestricted grant (USW BR-13)",
				info.EffectiveWorkspaceAccess,
			)
		}
	})
}

// familyArchiveCatalog refuses an archive while a declared family member is
// live, naming that member the way the durable family archive does.
type familyArchiveCatalog struct {
	*pagedRecordingSessionCatalog
	members map[string][]string
}

// sessionTreeCatalog answers the tree store from familyArchiveCatalog's members.
type sessionTreeCatalog struct {
	*familyArchiveCatalog
	failDelete string
}

func (c *sessionTreeCatalog) DeleteSession(ctx context.Context, id string) error {
	if id == c.failDelete {
		return errors.New("injected child delete failure")
	}
	return c.familyArchiveCatalog.DeleteSession(ctx, id)
}

func (c *sessionTreeCatalog) ListSessionDescendants(
	_ context.Context,
	_ string,
	sessionID string,
) ([]store.SessionInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows := make([]store.SessionInfo, 0, len(c.members[sessionID]))
	for _, member := range c.members[sessionID] {
		if row, ok := c.sessions[member]; ok {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (c *sessionTreeCatalog) ArchiveSessionTree(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (store.SessionTreeArchive, error) {
	root, err := c.SetSessionArchived(ctx, workspaceID, sessionID, true)
	if err != nil {
		return store.SessionTreeArchive{}, err
	}
	descendants, err := c.ListSessionDescendants(ctx, workspaceID, sessionID)
	if err != nil {
		return store.SessionTreeArchive{}, err
	}
	now := time.Now().UTC()
	for i := range descendants {
		descendants[i].ArchivedAt = &now
	}
	return store.SessionTreeArchive{Root: root, Descendants: descendants}, nil
}

func (c *familyArchiveCatalog) setMembers(parent string, members ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.members[parent] = members
}

func (c *familyArchiveCatalog) SetSessionArchived(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	archived bool,
) (store.SessionInfo, error) {
	if archived {
		c.mu.Lock()
		for _, member := range c.members[sessionID] {
			if c.sessions[member].State != string(StateStopped) {
				c.mu.Unlock()
				return store.SessionInfo{}, &store.SessionArchiveLiveMemberError{SessionID: member}
			}
		}
		c.mu.Unlock()
	}
	return c.pagedRecordingSessionCatalog.SetSessionArchived(ctx, workspaceID, sessionID, archived)
}

func TestManagerListAllMetadataCache(t *testing.T) {
	t.Parallel()
	t.Run("Should not cache metadata invalidated during a read", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		reads := 0
		manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			reads++
			meta, err := store.ReadSessionMeta(path)
			if err == nil && reads == 1 {
				manager.forgetInventoryMetadata(meta.ID)
			}
			return meta, err
		}
		for attempt := range 3 {
			infos, err := manager.ListAll(t.Context())
			if err != nil || len(infos) != 1 || infos[0].ID != "sess-read-000" {
				t.Fatalf("inventory after attempt %d = %#v, error = %v", attempt, infos, err)
			}
			manager.metadataCacheMu.Lock()
			_, cached := manager.metadataCache[infos[0].ID]
			manager.metadataCacheMu.Unlock()
			if cached != (attempt > 0) {
				t.Fatalf("metadata cached after attempt %d = %v", attempt, cached)
			}
		}
		if reads != 2 {
			t.Fatalf("metadata reads = %d, want an invalidated read and one cached read", reads)
		}
	})
	t.Run("Should skip metadata removed during reading without an unreadable warning", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		var logs bytes.Buffer
		manager.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			meta, err := store.ReadSessionMeta(path)
			if err != nil {
				return meta, err
			}
			return meta, os.Remove(path)
		}
		infos, err := manager.ListAll(t.Context())
		if err != nil || len(infos) != 0 {
			t.Fatalf("removed inventory = %#v, error = %v", infos, err)
		}
		if strings.Contains(logs.String(), "session: skip unreadable session metadata") {
			t.Fatalf("removed metadata reported as unreadable: %s", logs.String())
		}
	})
	t.Run("Should preserve fresh scoped metadata after replacement deletion and caller mutation", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 4, 2)
		reads := 0
		manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			reads++
			return store.ReadSessionMeta(path)
		}
		first, err := manager.ListAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		first[0].Name = "caller mutation"
		second, err := manager.ListAll(t.Context())
		if err != nil || len(second) != 4 || reads != 4 || second[0].Name == first[0].Name {
			t.Fatalf("cached inventory: %#v reads=%d error=%v", second, reads, err)
		}
		path := store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, second[0].ID))
		meta, err := store.ReadSessionMeta(path)
		if err != nil {
			t.Fatal(err)
		}
		meta.Name = "replacement"
		if err := store.WriteSessionMeta(path, &meta); err != nil {
			t.Fatal(err)
		}
		third, err := manager.ListAll(t.Context())
		if err != nil || len(third) != 4 || reads != 5 || third[0].Name != "replacement" {
			t.Fatalf("replaced inventory: %#v reads=%d error=%v", third, reads, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		fourth, err := manager.ListAll(t.Context())
		if err != nil || len(fourth) != 3 || fourth[0].ID == second[0].ID {
			t.Fatalf("deleted inventory: %#v %v", fourth, err)
		}
	})
	t.Run("Should refresh catalog epoch without rereading unchanged metadata", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		if _, err := manager.ListAll(t.Context()); err != nil {
			t.Fatal(err)
		}
		manager.readSessionMeta = func(string) (store.SessionMeta, error) {
			t.Fatal("unchanged metadata reread")
			return store.SessionMeta{}, nil
		}
		epoch, err := manager.transcriptEpochStore.EnsureSessionTranscriptEpoch(
			t.Context(), store.SessionTranscriptEpochUpdate{SessionID: "sess-read-000", Minimum: 7},
		)
		if err != nil {
			t.Fatal(err)
		}
		infos, err := manager.ListAll(t.Context())
		if err != nil || len(infos) != 1 || infos[0].TranscriptEpoch != epoch {
			t.Fatalf("fresh epoch: %#v %v", infos, err)
		}
	})
	t.Run("Should leave interrupted metadata unchanged until explicit reconciliation", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		path := store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, "sess-read-000"))
		meta, err := store.ReadSessionMeta(path)
		if err != nil {
			t.Fatal(err)
		}
		meta.State, meta.StopReason = string(StateStarting), nil
		if err := store.WriteSessionMeta(path, &meta); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			infos, err := manager.ListAll(t.Context())
			if err != nil || len(infos) != 1 || infos[0].State != StateStarting {
				t.Fatalf("read: %#v %v", infos, err)
			}
			if _, err := manager.Status(t.Context(), meta.ID); err != nil {
				t.Fatal(err)
			}
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("read changed metadata: %v", err)
		}
		rows, err := manager.sessionCatalog.ListSessions(t.Context(), store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
		})
		if err != nil || len(rows) != 1 || rows[0].State != string(StateStopped) {
			t.Fatalf("read changed catalog: %#v %v", rows, err)
		}
		if err := manager.ReconcileInactiveSessions(t.Context()); err != nil {
			t.Fatal(err)
		}
		infos, err := manager.ListAll(t.Context())
		if err != nil || len(infos) != 1 || infos[0].State != StateStopping {
			t.Fatalf("reconciled: %#v %v", infos, err)
		}
	})
}

func TestManagerListLive(t *testing.T) {
	t.Parallel()
	t.Run("Should include retained live sessions and exclude stopped history without parsing it", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 279, 1)
		id := "sess-read-278"
		path := store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, id))
		meta, err := store.ReadSessionMeta(path)
		if err != nil {
			t.Fatal(err)
		}
		meta.State = string(StateActive)
		if err := store.WriteSessionMeta(path, &meta); err != nil {
			t.Fatal(err)
		}
		if err := manager.sessionCatalog.UpdateSessionState(t.Context(), store.SessionStateUpdate{
			ID: id, State: string(StateActive),
		}); err != nil {
			t.Fatal(err)
		}
		reads := 0
		manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			reads++
			return store.ReadSessionMeta(path)
		}
		authority := &readModeAuthority{calls: map[string]bool{}}
		manager.SetMCPAuthorityResolver(authority)
		infos, err := manager.ListLive(t.Context())
		if err != nil || len(infos) != 1 || infos[0].ID != id || reads != 1 {
			t.Fatalf("live inventory=%#v reads=%d error=%v", infos, reads, err)
		}
		if len(authority.calls) != 0 {
			t.Fatalf("live inventory resolved MCP authority: %v", authority.calls)
		}
	})
}

// Invariant: a bounded page resolves branches once and deduplicates shared PR lookups.
// Owner: session read-model projection; canonical query suite.
func TestSessionPullRequestProjection(t *testing.T) {
	t.Parallel()
	reader := &pullRequestQueryReader{}
	branches := &pullRequestQueryBranches{values: map[string]string{"one": "topic", "two": "topic", "default": "main"}}
	manager := &Manager{}
	manager.ConfigurePullRequests(reader, branches)
	infos := []*Info{
		{ID: "one", WorkspaceID: "ws"},
		{ID: "two", WorkspaceID: "ws"},
		{ID: "default", WorkspaceID: "ws"},
		{ID: "none", WorkspaceID: "ws"},
	}
	got, err := manager.SessionPullRequests(t.Context(), infos)
	if err != nil || branches.calls != 1 || reader.calls != 1 || len(reader.keys) != 1 || len(got) != 2 ||
		got["one"].Branch != "topic" ||
		got["two"].PullRequest.Number != 42 {
		t.Fatalf(
			"projection=%#v %v branchReads=%d PRReads=%d keys=%#v",
			got,
			err,
			branches.calls,
			reader.calls,
			reader.keys,
		)
	}
}

type pullRequestQueryBranches struct {
	ids    []string
	values map[string]string
	calls  int
}

func (b *pullRequestQueryBranches) SessionBranches(_ context.Context, ids []string) (map[string]string, error) {
	b.calls++
	b.ids = ids
	return b.values, nil
}

type pullRequestQueryReader struct {
	state                   PullRequestState
	repositories            map[string]string
	calls                   int
	keys                    []BranchKey
	views                   map[BranchKey]PullRequestView
	repoCalls, defaultCalls int
}

func (r *pullRequestQueryReader) PullRequests(_ context.Context, keys []BranchKey) map[BranchKey]PullRequestView {
	r.calls++
	r.keys = keys
	if r.views != nil {
		return r.views
	}
	result := make(map[BranchKey]PullRequestView)
	for _, key := range keys {
		result[key] = PullRequestView{
			Lookup:      PullRequestLookup{State: LookupOK},
			PullRequest: &PullRequest{Number: 42, State: r.state},
		}
	}
	return result
}
func (r *pullRequestQueryReader) DefaultBranches(_ context.Context, keys []BranchKey) map[BranchKey]bool {
	r.defaultCalls++
	result := make(map[BranchKey]bool)
	for _, key := range keys {
		result[key] = key.Branch == "main"
	}
	return result
}

func (r *pullRequestQueryReader) RepositoryKeys(context.Context, store.ReadScope, []string) map[string]string {
	r.repoCalls++
	return r.repositories
}

// IT-031 exercises scoped durable descendants and live state through the paged manager.
func testCatalogAnnotationRollup(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	manager := newWorkspaceSessionReadFixture(t, 0, 2)
	catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
	const workspace = "ws-read-00"
	const lead = "annotated-lead"
	for _, fixture := range []struct {
		id, parent, workspace string
		state                 State
		annotated             bool
		depth                 int
	}{
		{id: lead, workspace: workspace, state: StateStopped, annotated: true},
		{id: "working-member", parent: lead, workspace: workspace, state: StateStarting, annotated: true, depth: 1},
		{id: "waiting-member", parent: lead, workspace: workspace, state: StateActive, annotated: true, depth: 1},
		{id: "helper", parent: "waiting-member", workspace: workspace, state: StateActive, annotated: true, depth: 2},
		{id: "archived-member", parent: lead, workspace: workspace, state: StateStopped, annotated: true, depth: 1},
		{id: "unrelated-child", parent: lead, workspace: workspace, state: StateStopped, depth: 1},
		{id: "foreign-child", parent: lead, workspace: "ws-read-01", state: StateStopped, annotated: true, depth: 1},
	} {
		target := &Session{
			ID: fixture.id, AgentName: "coder", Provider: "codex", WorkspaceID: fixture.workspace,
			ProfileID: store.DefaultProfileID, State: fixture.state, Type: SessionTypeUser,
			RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt:     benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
		}
		if fixture.parent != "" {
			target.Lineage = &store.SessionLineage{
				Kind: store.LineageKindProvenance, ParentSessionID: fixture.parent,
				RootSessionID: lead, SpawnDepth: fixture.depth,
			}
		}
		row := sessionCatalogInfoFromRuntime(target.Info())
		if fixture.annotated {
			kind := "member"
			if fixture.id == lead {
				kind = "lead"
			}
			row.Annotation = &store.SessionAnnotation{
				Namespace: "swarm", Key: "group", Kind: kind, Name: fixture.id, Fold: fixture.parent != "",
			}
		}
		if err := catalog.RegisterSession(ctx, &row); err != nil {
			t.Fatalf("register %s: %v", row.ID, err)
		}
		if fixture.id == "waiting-member" {
			target.supervisionState = &SupervisionState{WorkSignals: []WorkSignal{{Kind: WorkSignalActiveMonitor}}}
			manager.sessions[target.ID] = target
		}
	}
	if _, err := catalog.SetSessionArchived(ctx, workspace, "archived-member", true); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "helper-question", SessionID: "helper", Kind: store.PendingInteractionKindClarify,
		ProviderRequestID: "provider-question", CreatedAt: benchmarkSessionTime,
	}); err != nil {
		t.Fatal(err)
	}

	filter := ListQuery{
		ReadScope:        store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID:      workspace,
		Limit:            1,
		HideChildren:     true,
		AnnotationFilter: &store.SessionAnnotationFilter{Namespace: "swarm", Key: "group"},
	}
	page, err := manager.ListPage(ctx, filter)
	if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != lead {
		t.Fatalf("annotated lead page = %+v, %v", page, err)
	}
	parent := page.Sessions[0]
	want := store.SessionBoardCounts{Working: 1, Waiting: 1, NeedsYou: 1}
	if parent.Annotated == nil || *parent.Annotated != want {
		t.Fatalf("annotation rollup = %+v, want %+v", parent.Annotated, want)
	}
	wantChildren := store.SessionBoardCounts{Working: 1, Waiting: 1, Done: 1}
	if parent.Children == nil || *parent.Children != wantChildren {
		t.Fatalf("direct children rollup = %+v, want %+v", parent.Children, wantChildren)
	}

	filter.HideChildren = false
	// The live waiting member must join the same filtered population as the durable rows.
	filter.Limit = 10
	page, err = manager.ListPage(ctx, filter)
	if err != nil || page.Total != 4 || len(page.Sessions) != 4 ||
		!slices.ContainsFunc(page.Sessions, func(info *Info) bool {
			return info.ID == "waiting-member" && info.Annotation != nil && info.Annotation.Fold
		}) {
		t.Fatalf("annotation members page = %+v, %v", page, err)
	}
	filter.Limit = 1
	page, err = manager.ListPage(ctx, filter)
	if err != nil || page.NextCursor == "" {
		t.Fatalf("annotation cursor page = %+v, %v", page, err)
	}
	filter.Cursor = page.NextCursor
	filter.AnnotationFilter = &store.SessionAnnotationFilter{Namespace: "swarm", Key: "other"}
	if _, err := manager.ListPage(ctx, filter); !errors.Is(err, ErrListCursorInvalid) {
		t.Fatalf("cross-group cursor error = %v", err)
	}
}

func TestManagerBoardCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should count the full matching annotation tree outside the requested page", func(t *testing.T) {
		t.Parallel()
		testCatalogAnnotationRollup(t)
	})
	// Invariant: unlink and Undo retain derived worktree identity and original provenance.
	t.Run("Should restore runs here after unlinking derived work", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
		ctx := t.Context()
		if _, err := catalog.DB().
			ExecContext(ctx, `INSERT INTO worktrees(id,profile_id,workspace_id,name,branch,path,state,origin,setup_state,created_at,updated_at) VALUES('undo-tree',?,'ws-read-00','Undo tree','topic',?,'ready','manual','none','2026-11-02T00:00:00Z','2026-11-02T00:00:00Z')`, store.DefaultProfileID, t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.DB().
			ExecContext(ctx, "UPDATE sessions SET worktree_id='undo-tree' WHERE id='sess-read-000'"); err != nil {
			t.Fatal(err)
		}
		manager.ConfigurePullRequests(
			&pullRequestQueryReader{
				repositories: map[string]string{"ws-read-00": "example.com/a/b"},
				views:        map[BranchKey]PullRequestView{},
			},
			catalog,
		)
		if err := manager.UnlinkSessionWork(ctx, "sess-read-000", "", "topic"); err != nil {
			t.Fatal(err)
		}
		if err := manager.LinkSessionWork(
			ctx,
			"sess-read-000",
			store.SessionWorkLink{Branch: "topic"},
			false,
		); err != nil {
			t.Fatal(err)
		}
		info, err := manager.Status(ctx, "sess-read-000")
		if err != nil {
			t.Fatal(err)
		}
		got, err := manager.SessionLinkedWork(ctx, []*Info{info})
		if err != nil {
			t.Fatal(err)
		}
		items := got[info.ID].Items
		if len(items) != 1 || !items[0].RunsHere || items[0].WorktreeName != "Undo tree" ||
			items[0].Provenance != "created" {
			t.Fatalf("undo=%+v", items)
		}
	})
	t.Run("Should retain nested GitLab namespaces when linking and displaying a merge request", func(t *testing.T) {
		t.Parallel()
		const (
			parent = "gitlab.com/team/platform"
			repo   = parent + "/pulls/123/project"
			mr     = "https://" + repo + "/-/merge_requests/7"
		)
		for _, raw := range []string{mr, mr + "/diffs?view=parallel#note"} {
			if n, err := WorkCandidateNumber(raw, repo); err != nil || n != 7 {
				t.Fatalf("number for %q = %d, error = %v", raw, n, err)
			}
			if _, err := WorkCandidateNumber(raw, parent); !errors.Is(err, ErrLinkedWorkRepository) {
				t.Fatalf("namespace prefix accepted for %q, error = %v", raw, err)
			}
		}
		ctx := t.Context()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		reader := &linkedCandidateQueryReader{candidate: WorkCandidate{
			Repository: repo, HeadRepository: repo, Branch: "topic", PRNumber: 7, URL: mr,
		}}
		reader.repositories = map[string]string{"ws-read-00": repo}
		reader.views = map[BranchKey]PullRequestView{
			{WorkspaceID: "ws-read-00", Branch: "topic", OriginOnly: true}: {
				Lookup:      PullRequestLookup{State: LookupOK},
				PullRequest: &PullRequest{Number: 7, URL: mr, State: PullRequestOpen},
			},
		}
		manager.ConfigurePullRequests(reader, manager.sessionCatalog.(*globaldb.GlobalDB))
		if err := manager.LinkSessionWork(ctx, "sess-read-000", store.SessionWorkLink{PRNumber: 7}, false); err != nil {
			t.Fatal(err)
		}
		info, err := manager.Status(ctx, "sess-read-000")
		if err != nil {
			t.Fatal(err)
		}
		got, err := manager.SessionLinkedWork(ctx, []*Info{info})
		view := got[info.ID]
		if err != nil || !view.DirectOpen || len(view.Items) != 1 || view.Items[0].Repository != repo ||
			view.Items[0].PullRequest == nil || view.Items[0].PullRequest.URL != mr || view.Items[0].PRNumber != 7 {
			t.Fatalf("saved merge request = %+v, error = %v", view, err)
		}
	})
	// Invariant: branch status follows the latest manually selected PR; foreign heads cannot be linked.
	t.Run("Should reject fork PRs and replace the selected branch PR", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
		reader := &linkedCandidateQueryReader{
			candidate: WorkCandidate{
				Repository:     "example.com/a/b",
				HeadRepository: "example.com/fork/b",
				Branch:         "topic",
				PRNumber:       17,
			},
		}
		reader.repositories = map[string]string{"ws-read-00": "example.com/a/b"}
		manager.ConfigurePullRequests(reader, catalog)
		link := store.SessionWorkLink{Branch: "topic", PRNumber: 17}
		if err := manager.LinkSessionWork(
			t.Context(),
			"sess-read-000",
			link,
			false,
		); !errors.Is(
			err,
			ErrLinkedWorkForkUnsupported,
		) {
			t.Fatalf("fork error=%v", err)
		}
		reader.candidate.HeadRepository = reader.candidate.Repository
		reader.candidate.URL = "https://example.com/parent/b/pull/17"
		byNumber := store.SessionWorkLink{PRNumber: link.PRNumber}
		if err := manager.LinkSessionWork(
			t.Context(),
			"sess-read-000",
			byNumber,
			false,
		); !errors.Is(
			err,
			ErrLinkedWorkRepository,
		) {
			t.Fatalf("accepted same-head PR from another base: %v", err)
		}
		reader.candidate.URL = "https://example.com/a/b/pull/18"
		if err := manager.LinkSessionWork(
			t.Context(),
			"sess-read-000",
			byNumber,
			false,
		); !errors.Is(
			err,
			ErrLinkedWorkInvalid,
		) {
			t.Fatalf("accepted a different PR number in the URL: %v", err)
		}
		got, err := catalog.SessionWorkLinks(t.Context(), []string{"sess-read-000"})
		if err != nil || len(got["sess-read-000"]) != 0 {
			t.Fatalf("rejected number changed links = %+v, error = %v", got, err)
		}
		reader.candidate.CanonicalOrigin = "example.com/a/renamed"
		reader.candidate.HeadRepository = reader.candidate.CanonicalOrigin
		reader.candidate.URL = "https://example.com/a/renamed/pull/17"
		if err := manager.LinkSessionWork(t.Context(), "sess-read-000", byNumber, false); err != nil {
			t.Fatalf("confirmed rename refused: %v", err)
		}
		got, err = catalog.SessionWorkLinks(t.Context(), []string{"sess-read-000"})
		if err != nil || len(got["sess-read-000"]) != 1 ||
			got["sess-read-000"][0].Repository != reader.candidate.Repository {
			t.Fatalf("rename changed the project key = %+v, error = %v", got, err)
		}
		reader.candidate.CanonicalOrigin = ""
		reader.candidate.HeadRepository = ""
		reader.candidate.URL = ""
		if err := manager.LinkSessionWork(t.Context(), "sess-read-000", link, false); err != nil {
			t.Fatal(err)
		}
		reader.candidate.PRNumber = 18
		link.PRNumber = 18
		if err := manager.LinkSessionWork(t.Context(), "sess-read-000", link, false); err != nil {
			t.Fatal(err)
		}
		got, err = catalog.SessionWorkLinks(t.Context(), []string{"sess-read-000"})
		if err != nil || len(got["sess-read-000"]) != 1 || got["sess-read-000"][0].PRNumber != 18 {
			t.Fatalf("links=%+v err=%v", got, err)
		}
		if err := manager.UnlinkSessionWork(
			t.Context(),
			"sess-read-000",
			"example.com/foreign/b",
			"topic",
		); !errors.Is(
			err,
			ErrLinkedWorkRepository,
		) {
			t.Fatalf("unlink foreign=%v", err)
		}
	})
	t.Run("Should search derived own work consistently across runtime and durable rows", func(t *testing.T) {
		t.Parallel()
		for _, active := range []bool{false, true} {
			manager := newWorkspaceSessionReadFixture(t, 1, 1)
			catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
			const repo = "example.com/a/b"
			if err := catalog.SaveSessionBranch(t.Context(), "ws-read-00", "sess-read-000", "own-find"); err != nil {
				t.Fatal(err)
			}
			if _, err := catalog.DB().
				ExecContext(t.Context(), "INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state,pr_number) VALUES ('ws-read-00',?,'own-find','open',42)", repo); err != nil {
				t.Fatal(err)
			}
			manager.ConfigurePullRequests(
				&pullRequestQueryReader{state: PullRequestOpen, repositories: map[string]string{"ws-read-00": repo}},
				catalog,
			)
			if active {
				manager.sessions["sess-read-000"] = &Session{
					ID:          "sess-read-000",
					WorkspaceID: "ws-read-00",
					ProfileID:   store.DefaultProfileID,
					AgentName:   "coder",
					State:       StateActive,
					CreatedAt:   benchmarkSessionTime,
					UpdatedAt:   benchmarkSessionTime,
				}
			}
			for _, search := range []string{"own-find", "#42", "42"} {
				q := ListQuery{
					ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
					WorkspaceID: "ws-read-00",
					Search:      search,
				}
				page, err := manager.ListPage(t.Context(), q)
				if err != nil || page.Total != 1 {
					t.Fatalf("active=%v search=%s page=%+v err=%v", active, search, page, err)
				}
			}
			link := store.SessionWorkLink{
				SessionID:   "sess-read-000",
				WorkspaceID: "ws-read-00",
				Repository:  repo,
				Branch:      "own-find",
				Provenance:  "user",
			}
			if err := catalog.SaveSessionWorkLink(t.Context(), link, false); err != nil {
				t.Fatal(err)
			}
			if err := catalog.UnlinkSessionWork(t.Context(), link); err != nil {
				t.Fatal(err)
			}
			page, err := manager.ListPage(
				t.Context(),
				ListQuery{
					ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
					WorkspaceID: "ws-read-00",
					Search:      "#42",
				},
			)
			if err != nil || page.Total != 0 {
				t.Fatalf("unlinked active=%v page=%+v err=%v", active, page, err)
			}
		}
	})

	t.Run("Should search direct linked identities before paging active and durable rows", func(t *testing.T) {
		t.Parallel()
		for _, active := range []bool{false, true} {
			manager := newWorkspaceSessionReadFixture(t, 6, 2)
			catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
			const repo = "example.com/a/b"
			reader := &pullRequestQueryReader{
				state:        PullRequestOpen,
				repositories: map[string]string{"ws-read-00": repo, "ws-read-01": repo},
			}
			manager.ConfigurePullRequests(reader, catalog)
			for _, id := range []string{"sess-read-000", "sess-read-002", "sess-read-004", "sess-read-001"} {
				ws := "ws-read-00"
				if id == "sess-read-001" {
					ws = "ws-read-01"
				}
				link := store.SessionWorkLink{
					SessionID:   id,
					WorkspaceID: ws,
					Repository:  repo,
					Branch:      "feature-find",
					PRNumber:    42,
					Provenance:  "user",
				}
				if err := catalog.SaveSessionWorkLink(t.Context(), link, false); err != nil {
					t.Fatal(err)
				}
				if id == "sess-read-004" {
					if err := catalog.UnlinkSessionWork(t.Context(), link); err != nil {
						t.Fatal(err)
					}
				}
			}
			if active {
				manager.sessions["sess-read-000"] = &Session{
					ID:          "sess-read-000",
					WorkspaceID: "ws-read-00",
					ProfileID:   store.DefaultProfileID,
					AgentName:   "coder",
					State:       StateActive,
					CreatedAt:   benchmarkSessionTime,
					UpdatedAt:   benchmarkSessionTime,
				}
			}
			for _, titleAgent := range []bool{false, true} {
				for _, search := range []string{"#42", "42", "feature-find"} {
					q := ListQuery{
						ReadScope:        store.ReadScope{ProfileID: store.DefaultProfileID},
						WorkspaceID:      "ws-read-00",
						SearchTitleAgent: titleAgent,
						Search:           search,
						Limit:            1,
					}
					page, err := manager.ListPage(t.Context(), q)
					if err != nil || page.Total != 2 || len(page.Sessions) != 1 || !page.HasMore {
						t.Fatalf("active=%v search=%s page=%+v err=%v", active, search, page, err)
					}
					q.Cursor = page.NextCursor
					next, err := manager.ListPage(t.Context(), q)
					if err != nil || len(next.Sessions) != 1 || next.Sessions[0].ID == page.Sessions[0].ID ||
						next.HasMore {
						t.Fatalf("next=%+v err=%v", next, err)
					}
				}
			}
		}
	})

	t.Run("Should match a linked branch only in the current repository and by its folded name", func(t *testing.T) {
		t.Parallel()
		for _, active := range []bool{false, true} {
			manager := newWorkspaceSessionReadFixture(t, 4, 1)
			catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
			const repo = "example.com/a/b"
			reader := &pullRequestQueryReader{repositories: map[string]string{"ws-read-00": repo}}
			manager.ConfigurePullRequests(reader, catalog)
			for _, link := range []store.SessionWorkLink{
				{SessionID: "sess-read-000", Repository: repo, Branch: "FÉATURE", PRNumber: 7},
				{SessionID: "sess-read-001", Repository: "example.com/old/repo", Branch: "moved", PRNumber: 88},
			} {
				link.WorkspaceID, link.Provenance = "ws-read-00", "user"
				if err := catalog.SaveSessionWorkLink(t.Context(), link, false); err != nil {
					t.Fatal(err)
				}
			}
			if active {
				for _, id := range []string{"sess-read-000", "sess-read-001"} {
					manager.sessions[id] = &Session{
						ID:          id,
						WorkspaceID: "ws-read-00",
						ProfileID:   store.DefaultProfileID,
						AgentName:   "coder",
						State:       StateActive,
						CreatedAt:   benchmarkSessionTime,
						UpdatedAt:   benchmarkSessionTime,
					}
				}
			}
			for search, want := range map[string]int{"féature": 1, "moved": 0, "#": 0, "#88": 1} {
				page, err := manager.ListPage(t.Context(), ListQuery{
					ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
					WorkspaceID: "ws-read-00",
					Search:      search,
					Limit:       DefaultListLimit,
				})
				if err != nil || page.Total != want {
					t.Fatalf("active=%v search=%q total=%d want=%d err=%v", active, search, page.Total, want, err)
				}
			}
		}
	})

	// Invariant: the same words find the same sessions whether a row is live or stored.
	t.Run("Should match search words equally in active and durable rows", func(t *testing.T) {
		t.Parallel()
		const (
			repo     = "example.com/a/b"
			flaky    = "sess-search-flaky"
			composed = "sess-search-composed"
			split    = "sess-search-split"
			untitled = "sess-search-untitled"
		)
		for _, active := range []bool{false, true} {
			manager := newWorkspaceSessionReadFixture(t, 0, 1)
			catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
			manager.ConfigurePullRequests(
				&pullRequestQueryReader{repositories: map[string]string{"ws-read-00": repo}},
				catalog,
			)
			for _, row := range []struct{ id, name, agent string }{
				{flaky, "Playwright flaky no CI", "Opus"},
				{composed, "Migração do banco SQLite", "Opus"},
				{split, "Migrac\u0327a\u0303o 100% a_b", "Équipe"},
				{untitled, "", "maestro"},
			} {
				target := &Session{
					ID: row.id, Name: row.name, AgentName: row.agent, Provider: "claude",
					ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00",
					State: StateStopped, RuntimeStatus: store.SessionRuntimeReady, stopReason: store.StopCompleted,
					CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
				}
				registerWorkspaceReadSession(t, manager, target)
				if active {
					target.State, target.stopReason = StateActive, ""
					manager.sessions[row.id] = target
				}
			}
			if err := catalog.SaveSessionWorkLink(t.Context(), store.SessionWorkLink{
				SessionID: flaky, WorkspaceID: "ws-read-00", Repository: repo,
				Branch: "fix/Árvore", PRNumber: 731, Provenance: "user",
			}, false); err != nil {
				t.Fatal(err)
			}
			for _, titleAgent := range []bool{false, true} {
				for _, tc := range []struct {
					search string
					want   []string
				}{
					{"flaky playwright", []string{flaky}},
					{"ci arvore #731 opus", []string{flaky}},
					{"#731 migracao", nil},
					{`"flaky no ci"`, []string{flaky}},
					{`"no flaky ci"`, nil},
					{"migracao", []string{composed, split}},
					{"MIGRAÇÃO", []string{composed, split}},
					{"opus sqlite", []string{composed}},
					{"equipe 100%", []string{split}},
					{"a%b", nil},
					{"a_b", []string{split}},
					{"new maestro", map[bool][]string{true: {untitled}}[titleAgent]},
				} {
					page, err := manager.ListPage(t.Context(), ListQuery{
						ReadScope:        store.ReadScope{ProfileID: store.DefaultProfileID},
						WorkspaceID:      "ws-read-00",
						SearchTitleAgent: titleAgent,
						Search:           tc.search,
					})
					if err != nil {
						t.Fatalf("active=%v title_agent=%v search=%q error=%v", active, titleAgent, tc.search, err)
					}
					if got := sessionListFixtureIDs(page.Sessions); !slices.Equal(got, tc.want) ||
						page.Total != len(tc.want) {
						t.Errorf("active=%v title_agent=%v search=%q found %v total=%d, want %v",
							active, titleAgent, tc.search, got, page.Total, tc.want)
					}
				}
			}
		}
	})

	// Invariant: displayed rollups refresh own and child facts, retaining explicit defaults and skipping removed/moved links.
	t.Run("Should refresh all contributing visible work without letting a removed lead hide it", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager := newWorkspaceSessionReadFixture(t, 2, 1)
		catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
		const repo = "github.com/owner/repo"
		reader := &displayPullRequestQueryReader{
			repositories: map[string]string{"ws-read-00": repo},
			views: map[BranchKey]PullRequestView{
				{WorkspaceID: "ws-read-00", Branch: "removed"}: {
					Lookup: PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{
						Number: 42,
						State:  PullRequestOpen,
						Checks: PullRequestChecks{State: ChecksFailing},
					},
				},
			},
		}
		manager.ConfigurePullRequests(reader, catalog)
		if _, err := catalog.DB().
			ExecContext(ctx, "UPDATE sessions SET parent_session_id='sess-read-000',root_session_id='sess-read-000',lineage_kind='provenance',spawn_depth=1 WHERE id='sess-read-001'"); err != nil {
			t.Fatal(err)
		}
		for id, branch := range map[string]string{"sess-read-000": "own", "sess-read-001": "child"} {
			if err := catalog.SaveSessionBranch(ctx, "ws-read-00", id, branch); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := catalog.DB().
			ExecContext(ctx, `INSERT INTO worktrees(id,profile_id,workspace_id,name,branch,path,state,origin,setup_state,created_at,updated_at) VALUES('removed-tree',?,'ws-read-00','Removed','removed',?,'removed','manual','none','2026-11-02T00:00:00Z','2026-11-02T00:00:00Z')`, store.DefaultProfileID, t.TempDir()); err != nil {
			t.Fatal(err)
		}
		for _, link := range []store.SessionWorkLink{
			{Repository: repo, Branch: "main"},
			{Repository: repo, Branch: "removed", WorktreeID: "removed-tree"},
			{Repository: "github.com/old/repo", Branch: "moved"},
		} {
			link.SessionID = "sess-read-000"
			link.WorkspaceID = "ws-read-00"
			link.Provenance = "user"
			if err := catalog.SaveSessionWorkLink(ctx, link, false); err != nil {
				t.Fatal(err)
			}
		}
		// Read the authorized parent explicitly; child work contributes to the same visible projection.
		parent, err := manager.Status(ctx, "sess-read-000")
		if err != nil {
			t.Fatal(err)
		}
		projection, err := manager.SessionDisplayedLinkedWork(ctx, []*Info{parent})
		if err != nil {
			t.Fatal(err)
		}
		if lead := projection[parent.ID].Summary.Lead; lead == nil || !lead.WorktreeRemoved {
			t.Fatalf("removed lead=%+v", lead)
		}
		got := make(map[BranchKey]bool)
		for _, key := range reader.requested {
			got[key] = true
		}
		if len(got) != 3 || !got[BranchKey{WorkspaceID: "ws-read-00", Branch: "own"}] ||
			!got[BranchKey{WorkspaceID: "ws-read-00", Branch: "child"}] ||
			!got[BranchKey{WorkspaceID: "ws-read-00", Branch: "main"}] {
			t.Fatalf("displayed refresh=%v", got)
		}
	})
	// Invariant: only returned session rows request forge freshness; counts and hidden pages use cached facts.
	t.Run("Should refresh only displayed branches and leave facets cached", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager := newWorkspaceSessionReadFixture(t, 122, 2)
		catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
		const repo = "github.com/owner/repo"
		reader := &displayPullRequestQueryReader{
			repositories: map[string]string{"ws-read-00": repo},
		}
		manager.ConfigurePullRequests(reader, catalog)
		for i := range 122 {
			if i%2 == 0 {
				if err := catalog.SaveSessionBranch(
					ctx,
					"ws-read-00",
					fmt.Sprintf("sess-read-%03d", i),
					fmt.Sprintf("branch-%03d", i),
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		query := ListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-read-00",
			Columns:     []string{"in_review"},
			Limit:       1,
		}
		empty, err := manager.ListPage(ctx, query)
		if err != nil || empty.Total != 0 || len(reader.requested) != 0 {
			t.Fatalf("cold filtered page = %+v, requested=%v, err=%v", empty, reader.requested, err)
		}
		query.Columns = nil
		first, err := manager.ListPage(ctx, query)
		if err == nil {
			_, err = manager.SessionDisplayedLinkedWork(ctx, first.Sessions)
		}
		if err != nil || len(first.Sessions) != 1 || len(reader.requested) != 1 || !first.HasMore {
			t.Fatalf("first page = %+v requested=%v err=%v", first, reader.requested, err)
		}
		snapshots, err := catalog.SessionBranches(ctx, []string{first.Sessions[0].ID})
		if err != nil || reader.requested[0].Branch != snapshots[first.Sessions[0].ID] {
			t.Fatalf("wrong visible branch: %v snapshots=%v err=%v", reader.requested, snapshots, err)
		}
		prior := reader.requested[0]
		reader.requested = nil
		query.Cursor = first.NextCursor
		second, err := manager.ListPage(ctx, query)
		if err == nil {
			_, err = manager.SessionDisplayedLinkedWork(ctx, second.Sessions)
		}
		if err != nil || len(second.Sessions) != 1 || len(reader.requested) != 1 || reader.requested[0] == prior {
			t.Fatalf("second page = %+v requested=%v err=%v", second, reader.requested, err)
		}
		reader.requested = nil
		if _, err := manager.CatalogFacets(ctx, query); err != nil {
			t.Fatal(err)
		}
		if len(reader.requested) != 0 {
			t.Fatalf("facets refreshed %v", reader.requested)
		}
	})

	t.Run("Should omit an active instance main without dropping a visible session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t)
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)

		main, err := h.manager.Create(ctx, new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatal(err)
		}
		child, err := h.manager.Create(ctx, new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatal(err)
		}
		query := ListQuery{
			ReadScope:       store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:     h.workspaceID,
			InstanceMainIDs: []string{main.ID},
		}
		before, err := h.manager.CatalogFacets(ctx, query)
		if err != nil || before.Facets.All != 2 {
			t.Fatalf("unfiltered facets = %+v, %v", before, err)
		}
		query.ExcludeInstanceMain = true
		after, err := h.manager.CatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		var want store.SessionCatalogFacets
		badge := BadgeForInfo(child.Info())
		addSessionFacet(&want, badge)
		want.Board.Add(string(BoardColumnFor(badge, "")), 1)
		if after.Facets != want || len(after.ByWorkspace) != 1 || len(after.ByProfile) != 1 ||
			after.ByWorkspace[0].Facets != want || after.ByProfile[0].Facets != want {
			t.Fatalf("filtered facets = %+v, want %+v in every aggregate", after, want)
		}
	})

	t.Run("Should overlay active PR columns and direct children before filtering and counting", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t)
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		parent, err := h.manager.Create(
			ctx,
			new(CreateOpts{AgentName: "coder", Name: "Parent", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatal(err)
		}
		child, err := h.manager.Create(
			ctx,
			new(CreateOpts{
				AgentName: "coder",
				Name:      "Child",
				Workspace: h.workspaceID,
				Type:      SessionTypeSpawned,
				Lineage: &store.SessionLineage{
					ParentSessionID: parent.ID,
					RootSessionID:   parent.ID,
					SpawnDepth:      1,
					SpawnRole:       "worker",
					TTLExpiresAt:    new(time.Now().Add(time.Hour)),
				},
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		child.mu.Lock()
		child.supervisionState = &SupervisionState{WorkSignals: []WorkSignal{{Kind: WorkSignalActiveMonitor}}}
		child.mu.Unlock()
		durable := sessionCatalogInfoFromRuntime(child.Info())
		durable.ID, durable.Name, durable.State = "durable-child", "Durable child", string(StateStopped)
		if err := catalog.RegisterSession(ctx, &(durable)); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{parent.ID, durable.ID} {
			if err := catalog.SaveSessionBranch(ctx, h.workspaceID, id, "topic"); err != nil {
				t.Fatal(err)
			}
		}
		const repo = "github.com/owner/repo"
		if err := catalog.Worktrees.SavePullRequest(ctx, worktreepkg.PullRequestEntry{
			Key: worktreepkg.PullRequestKey{
				WorkspaceID: h.workspaceID,
				RepoKey:     repo,
				Branch:      "topic",
			},
			LookupState: "ok",
			Facts:       &worktreepkg.ForgeStatus{PRState: new("open"), PRNumber: new(42)},
		}); err != nil {
			t.Fatal(err)
		}
		reader := &pullRequestQueryReader{state: PullRequestOpen, repositories: map[string]string{h.workspaceID: repo}}
		h.manager.ConfigurePullRequests(reader, catalog)
		query := ListQuery{
			ReadScope:    store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:  h.workspaceID,
			Columns:      []string{"in_review"},
			HideChildren: true,
		}
		page, err := h.manager.ListPage(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != parent.ID ||
			page.Sessions[0].BoardColumn != BoardInReview {
			t.Fatalf("root board = %#v", page)
		}
		if reader.calls != 1 {
			t.Fatalf("active projection calls = %d, want one batch", reader.calls)
		}
		counts := page.Sessions[0].Children
		// The monitoring child stays in Waiting despite its open pull request.
		if counts == nil || counts.Waiting != 1 || counts.Working != 0 || counts.InReview != 1 || counts.Done != 0 {
			t.Fatalf("children = %#v", counts)
		}
		facets, err := h.manager.CatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Facets.Board.InReview != 1 || facets.Facets.All != 1 {
			t.Fatalf("root facets = %#v", facets)
		}
		query.HideChildren = false
		facets, err = h.manager.CatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Facets.Board.InReview != 2 || facets.Facets.Board.Waiting != 1 ||
			facets.Facets.Board.Working != 0 || facets.Facets.All != 3 {
			t.Fatalf("all facets = %#v", facets)
		}
		query.Columns = []string{"waiting"}
		page, err = h.manager.ListPage(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 1 || page.Sessions[0].ID != child.ID || page.Sessions[0].BoardColumn != BoardWaiting ||
			page.Sessions[0].ParentTitle != "Parent" {
			t.Fatalf("child board = %#v", page)
		}
		// Detail projects only direct children; the parent remains a title lookup.
		snapshots := &pullRequestQueryBranches{values: map[string]string{child.ID: "child-topic", parent.ID: "topic"}}
		h.manager.ConfigurePullRequests(reader, snapshots)
		detail := parent.Info()
		if err := h.manager.PopulateSessionRelations(ctx, detail); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(snapshots.ids, []string{child.ID}) {
			t.Fatalf("detail projection IDs=%v want only direct child", snapshots.ids)
		}
		if detail.Children == nil || *detail.Children != *counts {
			t.Fatalf("detail children = %#v", detail.Children)
		}
		branchReads := snapshots.calls
		childDetail := child.Info()
		if err := h.manager.PopulateSessionRelations(
			ctx,
			childDetail,
		); err != nil ||
			childDetail.ParentTitle != "Parent" {
			t.Fatalf("child detail parent=%q error=%v", childDetail.ParentTitle, err)
		}
		if reads := snapshots.calls - branchReads; reads != 0 {
			t.Fatalf("parent title lookup made %d branch reads, last IDs = %v", reads, snapshots.ids)
		}
		// A parent whose only child is waiting still carries its rollup.
		solo, err := h.manager.Create(ctx, new(CreateOpts{AgentName: "coder", Name: "Solo", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatal(err)
		}
		soloChild, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder",
			Name:      "Solo child",
			Workspace: h.workspaceID,
			Type:      SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				ParentSessionID: solo.ID,
				RootSessionID:   solo.ID,
				SpawnDepth:      1,
				SpawnRole:       "worker",
				TTLExpiresAt:    new(time.Now().Add(time.Hour)),
			},
		}))
		if err != nil {
			t.Fatal(err)
		}
		soloChild.mu.Lock()
		soloChild.supervisionState = &SupervisionState{WorkSignals: []WorkSignal{{Kind: WorkSignalScheduledWait}}}
		soloChild.mu.Unlock()
		soloDetail := solo.Info()
		if err := h.manager.PopulateSessionRelations(ctx, soloDetail); err != nil || soloDetail.Children == nil ||
			soloDetail.Children.Waiting != 1 || soloDetail.Children.Total() != 1 {
			t.Fatalf("waiting-only children = %#v, %v", soloDetail.Children, err)
		}
		h.manager.ConfigurePullRequests(nil, nil)
		query.Columns = []string{"in_review"}
		page, err = h.manager.ListPage(ctx, query)
		if err != nil || page.Total != 0 {
			t.Fatalf("unconfigured reader = %#v, %v", page, err)
		}
	})
	t.Run("Should keep active forks top-level and out of the parent rollup", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t)
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		parent, err := h.manager.Create(
			ctx,
			new(CreateOpts{AgentName: "coder", Name: "Parent", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatal(err)
		}
		child, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder",
			Name:      "Child",
			Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{
				ParentSessionID: parent.ID,
				RootSessionID:   parent.ID,
				SpawnDepth:      1,
				Kind:            store.LineageKindProvenance,
			},
		}))
		if err != nil {
			t.Fatal(err)
		}
		fork, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder",
			Name:      "Fork",
			Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{
				ParentSessionID: parent.ID,
				RootSessionID:   parent.ID,
				SpawnDepth:      1,
				Kind:            store.LineageKindFork,
				OriginAgentName: "coder",
			},
		}))
		if err != nil {
			t.Fatal(err)
		}
		h.manager.ConfigurePullRequests(
			&pullRequestQueryReader{
				state:        PullRequestOpen,
				repositories: map[string]string{h.workspaceID: "example.com/a/b"},
			},
			catalog,
		)
		if err := catalog.SaveSessionWorkLink(
			ctx,
			store.SessionWorkLink{
				SessionID:   child.ID,
				WorkspaceID: h.workspaceID,
				Repository:  "example.com/a/b",
				Branch:      "child-review",
				Provenance:  "agent",
			},
			false,
		); err != nil {
			t.Fatal(err)
		}
		family, err := catalog.SessionWorkFamily(ctx, []string{parent.ID}, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, member := range family {
			if member.ID == fork.ID {
				t.Fatalf("fork rolled up: %+v", family)
			}
		}
		query := ListQuery{
			ReadScope:    store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:  h.workspaceID,
			HideChildren: true,
		}
		page, err := h.manager.ListPage(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]*Info, len(page.Sessions))
		for _, info := range page.Sessions {
			byID[info.ID] = info
		}
		if page.Total != 2 || len(byID) != 2 || byID[parent.ID] == nil || byID[fork.ID] == nil ||
			byID[child.ID] != nil {
			t.Fatalf(
				"hidden-children page = total %d ids %v, want parent and fork",
				page.Total,
				slices.Collect(maps.Keys(byID)),
			)
		}
		if counts := byID[parent.ID].Children; counts == nil ||
			counts.NeedsYou+counts.Working+counts.InReview+counts.Done != 1 {
			t.Fatalf("parent rollup = %#v, want only the provenance child", counts)
		}
		if byID[fork.ID].ParentTitle != "Parent" {
			t.Fatalf("fork origin title = %q, want the source title as provenance", byID[fork.ID].ParentTitle)
		}
		facets, err := h.manager.CatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Facets.All != 2 {
			t.Fatalf("hidden-children facets = %#v", facets.Facets)
		}
		detail := parent.Info()
		if err := h.manager.PopulateSessionRelations(ctx, detail); err != nil {
			t.Fatal(err)
		}
		if detail.Children == nil || detail.Children.InReview != 1 {
			t.Fatalf("linked detail children=%+v", detail.Children)
		}
		if counts := detail.Children; counts == nil || *counts != *byID[parent.ID].Children {
			t.Fatalf("detail rollup = %#v, want the page rollup", counts)
		}
	})
	t.Run(
		"Should keep the same authorized ancestor across a long continuation and a deleted source",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m := newWorkspaceSessionReadFixture(t, 1, 1)
			db, ok := m.sessionCatalog.(*globaldb.GlobalDB)
			if !ok {
				t.Fatal("expected SQLite catalog fixture")
			}
			const root = "sess-read-000"
			const workspace = "ws-read-00"
			source := root
			for i := range 68 {
				id := fmt.Sprintf("link-%02d", i)
				lineage := &store.SessionLineage{
					ParentSessionID: source, RootSessionID: root, SpawnDepth: 1, Kind: store.LineageKindProvenance,
				}
				if i > 0 {
					lineage.Kind, lineage.OriginAgentName = store.LineageKindContinue, "coder"
				}
				row := &Session{
					ID:            id,
					Name:          fmt.Sprintf("Unique marker %02d", i),
					AgentName:     "coder",
					Provider:      "claude",
					WorkspaceID:   workspace,
					ProfileID:     store.DefaultProfileID,
					Type:          SessionTypeUser,
					State:         StateStopped,
					RuntimeStatus: store.SessionRuntimeReady,
					Lineage:       lineage,
					CreatedAt:     benchmarkSessionTime,
					UpdatedAt:     benchmarkSessionTime,
				}
				if err := db.RegisterSession(ctx, new(sessionCatalogInfoFromRuntime(row.Info()))); err != nil {
					t.Fatal(err)
				}
				if i == 67 {
					row.State = StateActive
					m.sessions[id] = row
				}
				source = id
			}
			if _, err := db.PinSession(ctx, workspace, root); err != nil {
				t.Fatal(err)
			}
			check := func() {
				t.Helper()
				for _, i := range []int{65, 66, 67} {
					id := fmt.Sprintf("link-%02d", i)
					q := ListQuery{
						ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
						WorkspaceID: workspace,
						Labels: &store.LabelQuery{
							View: "threads",
						},
						Search:           fmt.Sprintf("Unique marker %02d", i),
						Limit:            1,
						IncludeAncestors: true,
						AncestorScope:    AncestorScopeThread,
					}
					page, err := m.ListPage(ctx, q)
					if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != id ||
						page.Labels.Members[id].RootID != root || page.Sessions[0].TreeParentSessionID != root ||
						!slices.Equal(sessionListFixtureIDs(page.Ancestors), []string{root}) {
						t.Errorf(
							"%s matches %v total %d owner %q ancestors %v, err %v",
							id,
							sessionListFixtureIDs(page.Sessions),
							page.Total,
							page.Labels.Members[id].RootID,
							sessionListFixtureIDs(page.Ancestors),
							err,
						)
					}
					for _, include := range []bool{false, true} {
						q.Labels = &store.LabelQuery{Include: include}
						q.Pinned, q.Sort = PinnedOnly, ListSortPinned
						pins, err := m.ListPage(ctx, q)
						if err != nil || pins.Total != 1 || len(pins.Sessions) != 1 || pins.Sessions[0].ID != id ||
							(pins.Sessions[0].State == StateActive) != (i == 67) ||
							pins.Sessions[0].PinScope == nil || pins.Sessions[0].PinScope.RootID != root ||
							(include && pins.Labels.Members[id].RootID != root) {
							t.Errorf(
								"%s labels=%v pinned %v total %d, err %v",
								id,
								include,
								sessionListFixtureIDs(pins.Sessions),
								pins.Total,
								err,
							)
						}
						q.Pinned, q.Sort = PinnedExclude, ListSortCreated
						regular, err := m.ListPage(ctx, q)
						if err != nil || regular.Total != 0 || len(regular.Sessions) != 0 {
							t.Errorf(
								"%s labels=%v ordinary %v total %d, err %v",
								id,
								include,
								sessionListFixtureIDs(regular.Sessions),
								regular.Total,
								err,
							)
						}
					}
				}
			}
			check()
			execSessionListFixture(ctx, t, db, `INSERT INTO session_derivations
 (workspace_id,idempotency_key,profile_id,request_fingerprint,source_session_id,child_session_id,kind,outcome_json,created_at)
 VALUES (?, 'middle', ?, 'fingerprint', 'link-31', 'link-32', 'continue', '{}', ?)`,
				workspace, store.DefaultProfileID, store.FormatTimestamp(benchmarkSessionTime))
			if err := db.DeleteSession(ctx, "link-32"); err != nil {
				t.Fatal(err)
			}
			check()
		},
	)
	t.Run("Should place continued children under their predecessor's parent in catalog reads", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t)
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		create := func(name, parentID string, kind store.LineageKind) *Session {
			t.Helper()
			opts := CreateOpts{AgentName: "coder", Name: name, Workspace: h.workspaceID}
			if parentID != "" {
				opts.Lineage = &store.SessionLineage{ParentSessionID: parentID, Kind: kind}
				if kind.Derived() {
					opts.Lineage.OriginAgentName = "coder"
				}
			}
			created, err := h.manager.Create(ctx, &opts)
			if err != nil {
				t.Fatal(err)
			}
			return created
		}
		// A conductor's worker interrupted by a daemon restart and continued twice, beside a
		// continued top-level session: lineage keeps naming each predecessor as the source.
		conductor := create("Conductor", "", "")
		worker := create("Worker", conductor.ID, store.LineageKindProvenance)
		continued := create("Worker (continued)", worker.ID, store.LineageKindContinue)
		continuedAgain := create("Worker (continued 2)", continued.ID, store.LineageKindContinue)
		topLevel := create("Top-level (continued)", conductor.ID, store.LineageKindContinue)
		page, err := h.manager.ListPage(ctx, ListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: h.workspaceID,
		})
		if err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]*Info, len(page.Sessions))
		for _, info := range page.Sessions {
			byID[info.ID] = info
		}
		want := map[string]string{
			conductor.ID: "", worker.ID: "", continued.ID: conductor.ID,
			continuedAgain.ID: conductor.ID, topLevel.ID: "",
		}
		for id, parent := range want {
			info := byID[id]
			if info == nil || info.TreeParentSessionID != parent {
				t.Fatalf("session %s tree parent = %#v, want %q", id, info, parent)
			}
		}
		if got := byID[continuedAgain.ID].Lineage.ParentSessionID; got != continued.ID {
			t.Fatalf("continued source = %q, want the predecessor %q", got, continued.ID)
		}
		// Governance is unchanged: continuations never count among the parent's children.
		if counts := byID[conductor.ID].Children; counts == nil || counts.Total() != 1 {
			t.Fatalf("conductor children = %#v, want only the worker", counts)
		}
		detail := continuedAgain.Info()
		if err := h.manager.PopulateSessionRelations(ctx, detail); err != nil ||
			detail.TreeParentSessionID != conductor.ID {
			t.Fatalf("continued detail tree parent = %q, error = %v", detail.TreeParentSessionID, err)
		}
	})
}

func (r *pullRequestQueryReader) CatalogRepositories(
	ctx context.Context, scope store.ReadScope, ids []string,
) (map[string]string, map[string][]string) {
	keys := r.RepositoryKeys(ctx, scope, ids)
	defaults := make(map[string][]string, len(keys))
	for workspace := range keys {
		defaults[workspace] = []string{"main", "master"}
	}
	return keys, defaults
}

type displayPullRequestQueryReader struct {
	pullRequestQueryReader
	requested []BranchKey
}

func (r *displayPullRequestQueryReader) RequestPullRequests(_ context.Context, keys []BranchKey) {
	r.requested = append(r.requested, keys...)
}

// Invariant: lineage roll-up is read-only, deduplicated behind direct work, and never controls the parent board.
// Owner: session projection; canonical pull-request query suite.
func TestUnlinkRolledUpWork(t *testing.T) {
	t.Parallel()
	// Invariant: a rolled-up item belongs to its child, so the parent can't report it unlinked.
	t.Run("Should refuse to unlink an item only a child owns", func(t *testing.T) {
		t.Parallel()
		const repo = "example.com/a/b"
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		reader := &pullRequestQueryReader{
			repositories: map[string]string{"ws-read-00": repo},
			views: map[BranchKey]PullRequestView{
				{WorkspaceID: "ws-read-00", Branch: "child-work"}: {
					PullRequest: &PullRequest{Number: 9, State: PullRequestOpen},
				},
			},
		}
		branches := &linkedWorkQueryStore{
			links: map[string][]store.SessionWorkLink{
				"child": {{SessionID: "child", WorkspaceID: "ws-read-00", Repository: repo, Branch: "child-work"}},
			},
			members: []store.SessionWorkMember{
				{
					RootID:      "sess-read-000",
					ID:          "sess-read-000",
					WorkspaceID: "ws-read-00",
					ProfileID:   store.DefaultProfileID,
				},
				{RootID: "sess-read-000", ID: "child", WorkspaceID: "ws-read-00", ProfileID: store.DefaultProfileID},
			},
		}
		manager.ConfigurePullRequests(reader, branches)
		err := manager.UnlinkSessionWork(t.Context(), "sess-read-000", repo, "child-work")
		if !errors.Is(err, ErrLinkedWorkInvalid) {
			t.Fatalf("UnlinkSessionWork(rolled up) error = %v, want ErrLinkedWorkInvalid", err)
		}
	})
}

func TestUnlinkMovedRepositoryWork(t *testing.T) {
	t.Parallel()
	// Invariant: a link stranded by a remote change can still be removed from the session.
	t.Run("Should unlink under the stored repository", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
		reader := &pullRequestQueryReader{repositories: map[string]string{"ws-read-00": "example.com/new/repo"}}
		manager.ConfigurePullRequests(reader, catalog)
		const old = "example.com/old/repo"
		link := store.SessionWorkLink{
			SessionID: "sess-read-000", WorkspaceID: "ws-read-00", Repository: old, Branch: "topic", Provenance: "user",
		}
		if err := catalog.SaveSessionWorkLink(t.Context(), link, false); err != nil {
			t.Fatal(err)
		}
		if err := manager.UnlinkSessionWork(t.Context(), link.SessionID, old, "topic"); err != nil {
			t.Fatal(err)
		}
		err := manager.UnlinkSessionWork(t.Context(), link.SessionID, old, "never-linked")
		if !errors.Is(err, ErrLinkedWorkRepository) {
			t.Fatalf("unlisted link error = %v, want ErrLinkedWorkRepository", err)
		}
	})
}

func TestRefreshSessionWorkLink(t *testing.T) {
	t.Parallel()
	// Invariant: Refresh reaches the forge for an item the session lists, and only for one.
	manager := newWorkspaceSessionReadFixture(t, 2, 1)
	catalog := manager.sessionCatalog.(*globaldb.GlobalDB)
	const repo = "example.com/a/b"
	reader := &refreshingLinkedWorkReader{}
	reader.repositories = map[string]string{"ws-read-00": repo}
	manager.ConfigurePullRequests(reader, catalog)
	link := store.SessionWorkLink{
		SessionID: "sess-read-000", WorkspaceID: "ws-read-00", Repository: repo, Branch: "topic", Provenance: "user",
	}
	if err := catalog.SaveSessionWorkLink(t.Context(), link, false); err != nil {
		t.Fatal(err)
	}
	t.Run("Should ask the forge about a listed item", func(t *testing.T) {
		if err := manager.RefreshSessionWorkLink(t.Context(), link.SessionID, repo, "topic"); err != nil {
			t.Fatal(err)
		}
		want := BranchKey{WorkspaceID: "ws-read-00", Branch: "topic"}
		if len(reader.refreshed) != 1 || reader.refreshed[0] != want {
			t.Fatalf("refreshed=%v want %v", reader.refreshed, want)
		}
	})
	t.Run("Should refuse a branch the session does not list", func(t *testing.T) {
		err := manager.RefreshSessionWorkLink(t.Context(), link.SessionID, repo, "elsewhere")
		if !errors.Is(err, ErrLinkedWorkInvalid) || len(reader.refreshed) != 1 {
			t.Fatalf("err=%v refreshed=%v", err, reader.refreshed)
		}
	})
	t.Run("Should refresh only the origin when a link has a PR number", func(t *testing.T) {
		link.PRNumber = 42
		if err := catalog.SaveSessionWorkLink(t.Context(), link, false); err != nil {
			t.Fatal(err)
		}
		calls := len(reader.refreshed)
		if err := manager.RefreshSessionWorkLink(t.Context(), link.SessionID, repo, link.Branch); err != nil {
			t.Fatal(err)
		}
		want := BranchKey{WorkspaceID: link.WorkspaceID, Branch: link.Branch, OriginOnly: true}
		if !slices.Equal(reader.refreshed[calls:], []BranchKey{want}) {
			t.Fatalf("numbered refresh = %+v, want %+v", reader.refreshed[calls:], want)
		}
	})
}

type refreshingLinkedWorkReader struct {
	pullRequestQueryReader
	refreshed []BranchKey
}

func (r *refreshingLinkedWorkReader) RefreshBranch(_ context.Context, key BranchKey) (PullRequestView, error) {
	r.refreshed = append(r.refreshed, key)
	return PullRequestView{}, nil
}

func TestSessionLinkedWorkProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should skip linked work only for undecorated pages without board or search filters", func(t *testing.T) {
		t.Parallel()
		m := newWorkspaceSessionReadFixture(t, 1, 1)
		m.sessions["live"] = &Session{
			ID: "live", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-read-00", AgentName: "coder",
			State: StateActive, PendingClarifyCount: 1, CreatedAt: benchmarkSessionTime,
		}
		branches := &linkedWorkQueryStore{}
		m.ConfigurePullRequests(&pullRequestQueryReader{}, branches)
		q := ListQuery{
			ReadScope:       store.ReadScope{AllProfiles: true},
			AllWorkspaces:   true,
			AttentionOnly:   true,
			SkipDecorations: true,
			SkipTotal:       true,
		}
		page, err := m.ListPage(t.Context(), q)
		if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != "live" || branches.familyCalls != 0 {
			t.Fatalf("notification page = %+v, family reads = %d, error = %v", page, branches.familyCalls, err)
		}
		q.AttentionOnly = false
		q.Search = "coder"
		if _, err := m.ListPage(t.Context(), q); err != nil || branches.familyCalls != 1 {
			t.Fatalf("search family reads = %d, error = %v", branches.familyCalls, err)
		}
		q.Search, q.Columns = "", []string{"in_review"}
		if _, err := m.ListPage(t.Context(), q); err != nil || branches.familyCalls != 2 {
			t.Fatalf("board family reads = %d, error = %v", branches.familyCalls, err)
		}
	})
	t.Run("Should skip storage and forge reads for an empty displayed page", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{}
		reader := &displayPullRequestQueryReader{}
		branches := &linkedWorkQueryStore{}
		manager.ConfigurePullRequests(reader, branches)
		rows := []*Info{nil}
		got, err := manager.SessionDisplayedLinkedWork(t.Context(), rows)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("displayed work = %v, error = %v", got, err)
		}
		direct, err := manager.SessionPullRequests(t.Context(), rows)
		if err != nil || direct == nil || len(direct) != 0 {
			t.Fatalf("direct work = %v, error = %v", direct, err)
		}
		if branches.familyCalls != 0 || branches.calls != 0 || reader.calls != 0 || reader.repoCalls != 0 {
			t.Fatal("empty display read queried a session or a repository")
		}
	})
	t.Run("Should keep shared descendants under each root and pending work on its owner", func(t *testing.T) {
		t.Parallel()
		const repo = "example.com/a/b"
		manager := &Manager{}
		reader := &pullRequestQueryReader{repositories: map[string]string{"ws": repo}}
		branches := &linkedWorkQueryStore{
			members: []store.SessionWorkMember{
				{RootID: "parent", ID: "parent", WorkspaceID: "ws"},
				{RootID: "parent", ID: "child", WorkspaceID: "ws"},
				{RootID: "child", ID: "child", WorkspaceID: "ws"},
			},
			pending: map[string]bool{"child": true},
		}
		manager.ConfigurePullRequests(reader, branches)
		infos := []*Info{{ID: "parent", WorkspaceID: "ws"}, {ID: "child", WorkspaceID: "ws"}}
		got, err := manager.SessionDisplayedLinkedWork(t.Context(), infos)
		if err != nil || len(got) != 2 || !got["child"].Pending || got["parent"].Pending ||
			reader.repoCalls != 0 || reader.calls != 0 {
			t.Fatalf("branchless page = %v, error = %v, repository reads = %d, cache reads = %d",
				got, err, reader.repoCalls, reader.calls)
		}
		branches.links = map[string][]store.SessionWorkLink{
			"child": {{Repository: repo, Branch: "topic", PRNumber: 42}},
		}
		got, err = manager.SessionDisplayedLinkedWork(t.Context(), infos)
		if err != nil {
			t.Fatal(err)
		}
		parent, child := got["parent"], got["child"]
		if len(parent.Items) != 1 || len(child.Items) != 1 || parent.Items[0].SourceSessionID != "child" ||
			child.Items[0].SourceSessionID != "" || parent.Pending || !child.Pending {
			t.Fatalf("parent = %+v, child = %+v", parent, child)
		}
		if len(branches.ids) != 2 || len(branches.linkIDs) != 2 ||
			!slices.Contains(branches.linkIDs, "parent") || !slices.Contains(branches.linkIDs, "child") {
			t.Fatalf("branch IDs = %v, link IDs = %v", branches.ids, branches.linkIDs)
		}
	})
	// Invariant: branch-only descendants never contribute to linked-work summaries.
	t.Run("Should keep bound default branch work branch only without cache reads", func(t *testing.T) {
		t.Parallel()
		reader := &pullRequestQueryReader{
			state:        PullRequestOpen,
			repositories: map[string]string{"ws": "example.com/a/b"},
		}
		branches := &linkedWorkQueryStore{
			members: []store.SessionWorkMember{
				{RootID: "root", ID: "root", WorkspaceID: "ws", WorktreeID: "tree", WorktreeName: "Main tree"},
			},
		}
		branches.values = map[string]string{"root": "main"}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		got, err := manager.SessionLinkedWork(t.Context(), []*Info{{ID: "root", WorkspaceID: "ws", WorktreeID: "tree"}})
		if err != nil {
			t.Fatal(err)
		}
		if got["root"].DirectOpen || got["root"].Summary.Total != 1 || len(reader.keys) != 0 ||
			got["root"].Items[0].WorktreeName != "Main tree" {
			t.Fatalf("projection=%+v keys=%v", got["root"], reader.keys)
		}
	})
	t.Run("Should order runs here then direct then rolled up within urgency", func(t *testing.T) {
		t.Parallel()
		reader := &pullRequestQueryReader{
			repositories: map[string]string{"ws": "example.com/a/b"},
			views:        map[BranchKey]PullRequestView{},
		}
		branches := &linkedWorkQueryStore{
			links: map[string][]store.SessionWorkLink{
				"root": {
					{Repository: "example.com/a/b", Branch: "z-here", WorktreeID: "tree"},
					{Repository: "example.com/a/b", Branch: "b-direct"},
				},
				"child": {{Repository: "example.com/a/b", Branch: "a-child", PRNumber: 17}},
			},
		}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		got, err := manager.SessionLinkedWork(t.Context(), []*Info{{ID: "root", WorkspaceID: "ws", WorktreeID: "tree"}})
		if err != nil {
			t.Fatal(err)
		}
		items := got["root"].Items
		if len(items) != 3 || items[0].Branch != "z-here" || items[1].Branch != "b-direct" ||
			items[2].Branch != "a-child" {
			t.Fatalf("items=%+v", items)
		}
	})
	// Invariant: an origin that is not known yet says nothing about a link, so the link stays one pending item.
	t.Run("Should keep a link pending until its origin is known", func(t *testing.T) {
		t.Parallel()
		const repo = "example.com/a/b"
		reader := &pullRequestQueryReader{
			repositories: map[string]string{"ws": ""}, views: map[BranchKey]PullRequestView{},
		}
		branches := &linkedWorkQueryStore{
			links: map[string][]store.SessionWorkLink{"root": {{Repository: repo, Branch: "topic", PRNumber: 17}}},
		}
		branches.values = map[string]string{"root": "topic"}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		for origin, want := range map[string]PullRequestLookup{
			"":                    {State: LookupPending, Stale: true},
			"example.com/a/other": {State: LookupError, Cause: "repository_changed", Stale: true},
		} {
			reader.repositories["ws"] = origin
			got, err := manager.SessionLinkedWork(t.Context(), []*Info{{ID: "root", WorkspaceID: "ws"}})
			if err != nil {
				t.Fatal(err)
			}
			items := got["root"].Items
			index := slices.IndexFunc(items, func(item LinkedWorkItem) bool { return item.Repository == repo })
			if index < 0 || items[index].Lookup != want || origin == "" && len(items) != 1 {
				t.Fatalf("items with origin %q = %+v, want lookup %+v", origin, items, want)
			}
		}
	})
	t.Run("Should omit branch only child work", func(t *testing.T) {
		t.Parallel()
		reader := &pullRequestQueryReader{
			repositories: map[string]string{"ws": "example.com/a/b"},
			views:        map[BranchKey]PullRequestView{},
		}
		branches := &linkedWorkQueryStore{
			links: map[string][]store.SessionWorkLink{"child": {{Repository: "example.com/a/b", Branch: "topic"}}},
		}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		got, err := manager.SessionLinkedWork(t.Context(), []*Info{{ID: "root", WorkspaceID: "ws"}})
		if err != nil {
			t.Fatal(err)
		}
		if got["root"].Summary.Total != 0 {
			t.Fatalf("projection=%+v", got["root"])
		}
	})

	t.Run("Should resolve repositories once per profile and workspace", func(t *testing.T) {
		t.Parallel()
		reader := &pullRequestQueryReader{repositories: map[string]string{"ws": "example.com/a/b"}}
		branches := &linkedWorkQueryStore{}
		branches.values = map[string]string{"root": "topic"}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		_, err := manager.SessionLinkedWork(
			t.Context(),
			[]*Info{
				{ID: "root", WorkspaceID: "ws"},
				{ID: "other", WorkspaceID: "ws"},
				{ID: "third", WorkspaceID: "other"},
				{ID: "fourth", WorkspaceID: "ws", ProfileID: "other"},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if reader.repoCalls != 3 || reader.defaultCalls != 1 || reader.calls != 1 || branches.calls != 1 {
			t.Fatalf(
				"repos=%d defaults=%d cache=%d branches=%d",
				reader.repoCalls,
				reader.defaultCalls,
				reader.calls,
				branches.calls,
			)
		}
		if branches.familyCalls != 1 ||
			!slices.Equal(branches.familyIDs, []string{"root", "other", "third", "fourth"}) {
			t.Fatalf("family calls=%d ids=%v, want one batch with all roots", branches.familyCalls, branches.familyIDs)
		}
	})

	t.Run("Should sort fresh decisions before ready work and unknown lookups", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			view PullRequestView
			rank int
		}{
			{
				"failing",
				PullRequestView{
					Lookup:      PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{State: PullRequestOpen, Checks: PullRequestChecks{State: ChecksFailing}},
				},
				0,
			},
			{
				"changes",
				PullRequestView{
					Lookup:      PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{State: PullRequestOpen, ReviewDecision: ReviewChangesRequested},
				},
				0,
			},
			{
				"conflicts",
				PullRequestView{
					Lookup:      PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{State: PullRequestOpen, Mergeable: MergeableConflicting},
				},
				0,
			},
			{
				"ready",
				PullRequestView{
					Lookup:      PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{State: PullRequestOpen, ReadyToMerge: true, Draft: new(false)},
				},
				1,
			},
			{
				"open",
				PullRequestView{
					Lookup:      PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{State: PullRequestOpen},
				},
				2,
			},
			{"branch", PullRequestView{Lookup: PullRequestLookup{State: LookupOK}}, 2},
			{
				"stale",
				PullRequestView{
					Lookup: PullRequestLookup{State: LookupOK, Stale: true},
					PullRequest: &PullRequest{
						State:        PullRequestOpen,
						Checks:       PullRequestChecks{State: ChecksFailing},
						ReadyToMerge: true,
					},
				},
				3,
			},
			{"error", PullRequestView{Lookup: PullRequestLookup{State: LookupError}}, 3},
			{
				"merged",
				PullRequestView{
					Lookup:      PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{State: PullRequestMerged},
				},
				4,
			},
			{
				"closed",
				PullRequestView{
					Lookup:      PullRequestLookup{State: LookupOK},
					PullRequest: &PullRequest{State: PullRequestClosed},
				},
				4,
			},
		}
		reader := &pullRequestQueryReader{
			repositories: map[string]string{"ws": "example.com/a/b"},
			views:        map[BranchKey]PullRequestView{},
		}
		branches := &linkedWorkQueryStore{links: map[string][]store.SessionWorkLink{}}
		for i, c := range cases {
			if c.view.PullRequest != nil {
				c.view.PullRequest.Number = i + 1
			}
			reader.views[BranchKey{WorkspaceID: "ws", Branch: c.name}] = c.view
			branches.links["root"] = append(
				branches.links["root"],
				store.SessionWorkLink{Repository: "example.com/a/b", Branch: c.name},
			)
			if got := linkedWorkUrgency(LinkedWorkItem{PullRequestView: c.view}); got != c.rank {
				t.Errorf("%s rank=%d want=%d", c.name, got, c.rank)
			}
		}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		got, err := manager.SessionLinkedWork(t.Context(), []*Info{{ID: "root", WorkspaceID: "ws"}})
		if err != nil {
			t.Fatal(err)
		}
		view := got["root"]
		if view.Summary.Total != len(cases) || view.Summary.NeedsYou != 3 || view.Summary.PullRequests != 8 ||
			view.Summary.Lead.Branch != "changes" {
			t.Fatalf("summary=%+v", view.Summary)
		}
		for i := 1; i < len(view.Items); i++ {
			if linkedWorkUrgency(view.Items[i-1]) > linkedWorkUrgency(view.Items[i]) {
				t.Fatalf("items out of order: %+v", view.Items)
			}
		}
	})

	t.Run("Should display the origin PR beside a same-number parent PR on the same branch", func(t *testing.T) {
		t.Parallel()
		const repo = "github.com/alice/project"
		const originURL = "https://" + repo + "/pull/42"
		const parentURL = "https://github.com/acme/project/pull/42"
		branch := BranchKey{WorkspaceID: "ws", Branch: "topic"}
		origin := branch
		origin.OriginOnly = true
		reader := &displayPullRequestQueryReader{
			repositories: map[string]string{"ws": repo},
			views: map[BranchKey]PullRequestView{
				branch: {PullRequest: &PullRequest{Number: 42, URL: parentURL, State: PullRequestClosed}},
				origin: {PullRequest: &PullRequest{Number: 42, URL: originURL, State: PullRequestOpen}},
			},
		}
		branches := &linkedWorkQueryStore{
			links: map[string][]store.SessionWorkLink{
				"root": {{Repository: repo, Branch: "topic", PRNumber: 42, Provenance: "user"}},
			},
		}
		branches.values = map[string]string{"root": "topic"}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		prs, work, err := manager.SessionDisplayedPullRequestsAndLinkedWork(
			t.Context(), []*Info{{ID: "root", WorkspaceID: "ws"}},
		)
		linked := work["root"]
		if err != nil || prs["root"].PullRequest == nil || prs["root"].PullRequest.URL != parentURL ||
			!linked.DirectOpen || len(linked.Items) != 1 || linked.Items[0].PullRequest == nil ||
			linked.Items[0].PullRequest.URL != originURL || linked.Items[0].Repository != repo ||
			len(reader.requested) != 2 || !slices.Contains(reader.requested, origin) ||
			!slices.Contains(reader.requested, branch) {
			t.Fatalf("branch = %+v, linked = %+v, requests = %v, %v", prs, work, reader.requested, err)
		}
	})

	t.Run("Should prefer direct work and exclude rolled up work from board state", func(t *testing.T) {
		t.Parallel()
		reader := &pullRequestQueryReader{
			state:        PullRequestOpen,
			repositories: map[string]string{"ws": "example.com/a/b"},
		}
		branches := &linkedWorkQueryStore{
			links: map[string][]store.SessionWorkLink{
				"root":  {{Repository: "example.com/a/b", Branch: "direct", PRNumber: 42, Provenance: "user"}},
				"child": {{Repository: "example.com/a/b", Branch: "child", PRNumber: 42, Provenance: "agent"}},
			},
		}
		branches.values = map[string]string{}
		manager := &Manager{}
		manager.ConfigurePullRequests(reader, branches)
		infos := []*Info{{ID: "root", WorkspaceID: "ws"}}
		got, err := manager.SessionLinkedWork(t.Context(), infos)
		if err != nil {
			t.Fatal(err)
		}
		view := got["root"]
		if view.Summary.Total != 1 || !view.DirectOpen || view.Items[0].SourceSessionID != "" || reader.calls != 1 {
			t.Fatalf("projection=%+v reads=%d", view, reader.calls)
		}
		reader.views = map[BranchKey]PullRequestView{
			{WorkspaceID: "ws", Branch: "direct", OriginOnly: true}: {
				PullRequest: &PullRequest{
					Number: 42,
					State:  PullRequestOpen,
					URL:    "https://example.com/parent/b/pull/42",
				},
				Lookup: PullRequestLookup{State: LookupOK},
			},
		}
		got, err = manager.SessionLinkedWork(t.Context(), infos)
		view = got["root"]
		if err != nil || view.DirectOpen || view.Summary.Total != 1 ||
			view.Items[0].PullRequest != nil || view.Items[0].Lookup.Cause != "pr_identity_changed" {
			t.Fatalf("wrong base for saved PR = %+v, error = %v", view, err)
		}
		reader.views[BranchKey{WorkspaceID: "ws", Branch: "direct", OriginOnly: true}] = PullRequestView{
			CanonicalOrigin: "example.com/a/renamed",
			PullRequest: &PullRequest{
				Number: 42, State: PullRequestOpen, URL: "https://example.com/a/renamed/pull/42",
				Checks: PullRequestChecks{State: ChecksPassing, Passed: 3},
			},
			Lookup: PullRequestLookup{State: LookupOK},
		}
		got, err = manager.SessionLinkedWork(t.Context(), infos)
		view = got["root"]
		if err != nil || !view.DirectOpen || view.Summary.Total != 1 || view.Items[0].Repository != "example.com/a/b" ||
			view.Items[0].PullRequest == nil || view.Items[0].PullRequest.Checks.Passed != 3 {
			t.Fatalf("confirmed rename lost saved PR details = %+v, error = %v", view, err)
		}
		reader.views = nil
		branches.links["root"][0].Unlinked = true
		got, err = manager.SessionLinkedWork(t.Context(), infos)
		if err != nil {
			t.Fatal(err)
		}
		view = got["root"]
		if view.DirectOpen || view.Summary.Total != 1 || view.Items[0].SourceSessionID != "child" ||
			view.Items[0].SourceSessionTitle != "Child work" {
			t.Fatalf("rollup=%+v", view)
		}
		branches.links["root"][0].Unlinked = false
		branches.links["root"][0].PRNumber = 99
		got, err = manager.SessionLinkedWork(t.Context(), infos)
		if err != nil {
			t.Fatal(err)
		}
		view = got["root"]
		if view.DirectOpen || view.Summary.Total != 2 || view.Items[1].Lookup.Cause != "pr_identity_changed" ||
			view.Items[1].PullRequest != nil {
			t.Fatalf("identity fence=%+v", view)
		}
	})
}

type linkedWorkQueryStore struct {
	pullRequestQueryBranches
	links       map[string][]store.SessionWorkLink
	members     []store.SessionWorkMember
	familyCalls int
	familyIDs   []string
	linkIDs     []string
	pending     map[string]bool
}

func (s *linkedWorkQueryStore) SessionWorkFamily(
	_ context.Context, ids []string, includeDescendants bool,
) ([]store.SessionWorkMember, error) {
	s.familyCalls++
	s.familyIDs = slices.Clone(ids)
	members := s.members
	if members == nil {
		members = []store.SessionWorkMember{
			{RootID: "root", ID: "root", WorkspaceID: "ws"},
			{RootID: "root", ID: "child", WorkspaceID: "ws", Name: "Child work"},
		}
	}
	if !includeDescendants {
		members = slices.DeleteFunc(
			slices.Clone(members),
			func(m store.SessionWorkMember) bool { return m.RootID != m.ID },
		)
	}
	return members, nil
}

func (s *linkedWorkQueryStore) SessionWorkLinks(
	_ context.Context,
	ids []string,
) (map[string][]store.SessionWorkLink, error) {
	s.linkIDs = slices.Clone(ids)
	return s.links, nil
}
func (s *linkedWorkQueryStore) SessionPendingWork(context.Context, []string) (map[string]bool, error) {
	return s.pending, nil
}
func (s *linkedWorkQueryStore) SaveSessionWorkLink(context.Context, store.SessionWorkLink, bool) error {
	return nil
}
func (s *linkedWorkQueryStore) UnlinkSessionWork(context.Context, store.SessionWorkLink) error {
	return nil
}

type linkedCandidateQueryReader struct {
	pullRequestQueryReader
	candidate WorkCandidate
}

func (r *linkedCandidateQueryReader) WorkPR(context.Context, string, int) (WorkCandidate, error) {
	return r.candidate, nil
}

func (*linkedCandidateQueryReader) WorkCandidates(
	context.Context,
	string,
	string,
	string,
	int,
	int,
) (WorkCandidates, error) {
	return WorkCandidates{}, nil
}

type readModeAuthorityKey struct{}

// readModeAuthority records which sessions resolved authority and whether the read mode was on.
type readModeAuthority struct{ calls map[string]bool }

func (a *readModeAuthority) MCPAuthorityReadContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, readModeAuthorityKey{}, true)
}

func (a *readModeAuthority) EffectiveMCPAuthority(
	ctx context.Context,
	id string,
) (store.SessionPermissionPolicy, error) {
	readMode, _ := ctx.Value(readModeAuthorityKey{}).(bool)
	a.calls[id] = readMode
	return store.SessionPermissionPolicy{MCPServers: []string{"grafana"}}, nil
}

func TestManagerListForWorkspaceResolvesAuthorityInReadMode(t *testing.T) {
	t.Parallel()
	t.Run("Should decorate a detail in read mode without weakening enforcement", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		live := createSession(t, h.harness)
		authority := &readModeAuthority{calls: map[string]bool{}}
		h.manager.SetMCPAuthorityResolver(authority)
		info, err := h.manager.StoredStatus(t.Context(), live.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := PopulateEffectiveMCPAuthority(t.Context(), h.manager, info); err != nil {
			t.Fatal(err)
		}
		if !authority.calls[live.ID] || !slices.Equal(info.Lineage.EffectiveMCPServers, []string{"grafana"}) {
			t.Fatalf("detail servers=%v, read mode=%v", info.Lineage.EffectiveMCPServers, authority.calls[live.ID])
		}
		if _, err := h.manager.EffectiveMCPAuthority(t.Context(), live.ID); err != nil {
			t.Fatal(err)
		}
		if authority.calls[live.ID] {
			t.Fatal("display read mode escaped into authority enforcement")
		}
	})
	// Invariant: a workspace listing resolves MCP authority in read mode and skips archived
	// sessions; opening an archived session still resolves it. Owner: session queries.
	t.Run("Should resolve live sessions in read mode and leave archived sessions empty", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		live := createSession(t, h.harness)
		archived := createSession(t, h.harness)
		if err := h.manager.Stop(t.Context(), archived.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, archived.ID); err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		authority := &readModeAuthority{calls: map[string]bool{}}
		h.manager.SetMCPAuthorityResolver(authority)

		infos, err := h.manager.ListForWorkspace(t.Context(), h.workspaceID, store.ReadScope{AllProfiles: true})
		if err != nil {
			t.Fatalf("ListForWorkspace() error = %v", err)
		}
		byID := make(map[string]*Info, len(infos))
		for _, info := range infos {
			byID[info.ID] = info
		}
		if readMode, called := authority.calls[live.ID]; !called || !readMode {
			t.Fatalf("live session authority call = %v, read mode = %v; want a read-mode call", called, readMode)
		}
		if got := byID[live.ID].Lineage.EffectiveMCPServers; !slices.Equal(got, []string{"grafana"}) {
			t.Fatalf("live EffectiveMCPServers = %q, want [grafana]", got)
		}
		if _, called := authority.calls[archived.ID]; called {
			t.Fatal("archived session resolved authority during a listing")
		}
		if got := byID[archived.ID].Lineage.EffectiveMCPServers; got == nil || len(got) != 0 {
			t.Fatalf("archived EffectiveMCPServers = %#v, want empty", got)
		}

		info, err := h.manager.Status(t.Context(), archived.ID)
		if err != nil {
			t.Fatalf("Status(archived) error = %v", err)
		}
		_, called := authority.calls[archived.ID]
		if !called || !slices.Equal(info.Lineage.EffectiveMCPServers, []string{"grafana"}) {
			t.Fatalf(
				"Status(archived) servers = %q, resolved = %v; want resolved",
				info.Lineage.EffectiveMCPServers,
				called,
			)
		}
	})
}

// Invariant: status counts preserve the metadata population and authoritative live badges.
// Owner: session Manager; canonical suite: query_test.go.
func TestManagerStatusSummary(t *testing.T) {
	t.Run("Should preserve the metadata population and live badges", func(t *testing.T) {
		t.Parallel()
		manager := newWorkspaceSessionReadFixture(t, 12, 2)
		manager.sessions["sess-read-001"] = &Session{
			ID:                     "sess-read-001",
			WorkspaceID:            "ws-read-01",
			State:                  StateActive,
			PendingPermissionCount: 1,
		}
		manager.sessions["unpublished"] = &Session{ID: "unpublished", State: StateStarting}
		if err := os.Remove(
			store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, "sess-read-000")),
		); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, "sess-read-002")),
			[]byte("{"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		// Metadata owns persisted state; catalog scope must still prove its ownership.
		manager.pending = map[string]sessionReservation{"sess-read-006": {workspaceID: "ws-read-00"}}
		for _, id := range []string{"sess-read-003", "sess-read-004", "sess-read-005", "sess-read-006"} {
			path := store.SessionMetaFile(filepath.Join(manager.homePaths.SessionsDir, id))
			meta, err := store.ReadSessionMeta(path)
			if err != nil {
				t.Fatal(err)
			}
			switch id {
			case "sess-read-003":
				meta.WorkspaceID = "ws-read-00" // mismatches catalog owner
			case "sess-read-004":
				meta.ProfileID = "another-profile"
			case "sess-read-006":
				meta.WorkspaceID = "ws-read-01" // pending metadata does not require owner binding
			case "sess-read-005":
				meta.State = "active"
				meta.Failure = &store.SessionFailure{Kind: store.FailureProviderAuth}
			}
			if err := store.WriteSessionMeta(path, &meta); err != nil {
				t.Fatal(err)
			}
		}
		infos, err := manager.ListAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		want := store.SessionStatusSummary{ByStatus: map[string]int{}, ByBadge: map[string]int{}}
		for _, info := range infos {
			want.Total++
			want.ByStatus[string(info.State)]++
			want.ByBadge[string(BadgeForInfo(info))]++
			if info.State == StateActive {
				want.Active++
			}
		}
		got, err := manager.StatusSummary(t.Context())
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("StatusSummary=%+v, %v; want %+v", got, err, want)
		}
	})
}

func TestSideVisibilityAndNotifications(t *testing.T) {
	t.Parallel()
	// Invariant: deleting a side chat preserves its child's status by ID and its exclusion from both lists.
	// Owner: session Manager visibility; canonical suite: TestSideVisibilityAndNotifications.
	for _, tc := range []struct {
		name           string
		deletedEarlier bool
	}{
		{name: "Should keep a live child hidden after its side parent is deleted"},
		{name: "Should keep a stored child hidden when its side parent was already deleted", deletedEarlier: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			ctx := t.Context()
			source := h.newDeriveSource(t)
			side := h.openSide(t, source, "deleted-side-parent")
			waitForDeriveConsumption(t, h, side.ID)
			child := createSession(t, h.harness)
			// Older and internal writers could attach a non-derived child to a side.
			child.mu.Lock()
			child.Lineage = &store.SessionLineage{Kind: store.LineageKindProvenance, ParentSessionID: side.ID,
				RootSessionID: source.ID, SpawnDepth: 2}
			child.mu.Unlock()
			if err := h.manager.persistSessionMetadataOnly(child); err != nil {
				t.Fatal(err)
			}
			row := sessionCatalogInfoFromRuntime(child.Info())
			if err := h.db.RegisterSession(ctx, &row); err != nil {
				t.Fatal(err)
			}

			wantState := StateActive
			if tc.deletedEarlier {
				wantState = StateStopped
				for _, id := range []string{child.ID, side.ID} {
					if err := h.manager.Stop(ctx, id); err != nil {
						t.Fatal(err)
					}
				}
				if err := h.db.DeleteSession(ctx, side.ID); err != nil {
					t.Fatal(err)
				}
				if err := os.RemoveAll(filepath.Join(h.manager.homePaths.SessionsDir, side.ID)); err != nil {
					t.Fatal(err)
				}
			} else if err := h.manager.Delete(ctx, side.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.Status(ctx, side.ID); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("deleted side status error = %v", err)
			}
			info, err := h.manager.Status(ctx, child.ID)
			if err != nil || info.ID != child.ID || info.State != wantState {
				t.Fatalf("child status = %+v, %v; want %s in %s", info, err, child.ID, wantState)
			}
			workspace, err := h.manager.ListForWorkspace(ctx, h.workspaceID, store.ReadScope{AllProfiles: true})
			if err != nil || len(workspace) != 1 || workspace[0].ID != source.ID {
				t.Fatalf("workspace list after side delete = %+v, %v; want only %s", workspace, err, source.ID)
			}
			page, err := h.manager.ListPage(ctx, ListQuery{
				ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID,
			})
			if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != source.ID {
				t.Fatalf("catalog after side delete = %+v, %v; want only %s", page.Sessions, err, source.ID)
			}
		})
	}
	// Invariant: fork provenance does not make a live fork depend on its deleted source's metadata.
	// Owner: catalog visibility; canonical suite: TestSideVisibilityAndNotifications.
	t.Run("Should keep a live fork visible after deleting its source", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		fork, err := h.manager.ForkSession(t.Context(), h.forkOpts(source, "visible-orphan-fork"))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Delete(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		page, err := h.manager.ListPage(t.Context(), ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID,
		})
		if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != fork.ChildSessionID {
			t.Fatalf("fork catalog after source deletion = %+v, %v", page.Sessions, err)
		}
		workspace, err := h.manager.ListForWorkspace(t.Context(), h.workspaceID, store.ReadScope{AllProfiles: true})
		if err != nil || len(workspace) != 1 || workspace[0].ID != fork.ChildSessionID {
			t.Fatalf("fork workspace after source deletion = %+v, %v", workspace, err)
		}
	})
	// Invariant: a deleted hierarchy parent ends the side ancestry walk instead of failing the workspace.
	// Owner: catalog visibility; canonical suite: TestSideVisibilityAndNotifications.
	t.Run("Should keep workspace lists available after deleting a nested session's parent", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "still-hidden")
		waitForDeriveConsumption(t, h, side.ID)
		parent, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		child, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{ParentSessionID: parent.ID}})
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Delete(t.Context(), parent.ID); err != nil {
			t.Fatal(err)
		}
		want := []string{child.ID, source.ID}
		workspace, err := h.manager.ListForWorkspace(t.Context(), h.workspaceID, store.ReadScope{AllProfiles: true})
		if err != nil {
			t.Fatalf("workspace list with a deleted parent: %v", err)
		}
		got := make([]string, 0, len(workspace))
		for _, info := range workspace {
			got = append(got, info.ID)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("workspace list with a deleted parent = %v, want %v", got, want)
		}
		page, err := h.manager.ListPage(t.Context(), ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID,
		})
		if err != nil {
			t.Fatal(err)
		}
		got = got[:0]
		for _, info := range page.Sessions {
			got = append(got, info.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("catalog with a deleted parent = %v, want %v", got, want)
		}
	})
	// Invariant: an ancestor whose metadata identity mismatches its directory fails the walk closed.
	// Owner: catalog visibility; canonical suite: TestSideVisibilityAndNotifications.
	t.Run("Should fail side ancestry closed when a parent's metadata identity mismatches", func(t *testing.T) {
		t.Parallel()
		const corruptParent = "corrupt-parent"
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option {
			return func(m *Manager) {
				m.readSessionMeta = func(path string) (store.SessionMeta, error) {
					if filepath.Base(filepath.Dir(path)) == corruptParent {
						return store.SessionMeta{ID: "someone-else"}, nil
					}
					return store.ReadSessionMeta(path)
				}
			}
		})
		lineage := &store.SessionLineage{ParentSessionID: corruptParent}
		hidden, err := h.manager.sideFamilyMembership(
			t.Context(),
			"orphan-child",
			h.workspaceID,
			store.DefaultProfileID,
			lineage,
		)
		if !errors.Is(err, errSessionMetaIdentityMismatch) || hidden {
			t.Fatalf("side ancestry with a mismatched parent = %v, %v; want a mismatch error", hidden, err)
		}
	})
	// Invariant: the root's durable, scoped lineage controls descendant visibility when metadata is unreadable.
	// Owner: public hierarchy reads; canonical suite: TestSideVisibilityAndNotifications.
	t.Run("Should classify unreadable descendant roots from the scoped catalog", func(t *testing.T) {
		t.Parallel()
		var unreadable atomic.Bool
		metadataFailure := errors.New("root metadata unavailable")
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option {
			return func(m *Manager) {
				m.readSessionMeta = func(path string) (store.SessionMeta, error) {
					if unreadable.Load() {
						return store.SessionMeta{}, metadataFailure
					}
					return store.ReadSessionMeta(path)
				}
			}
		})
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "hidden-root")
		waitForDeriveConsumption(t, h, side.ID)
		ordinary, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{ParentSessionID: source.ID}})
		if err != nil {
			t.Fatal(err)
		}
		legacy, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		legacy.mu.Lock()
		legacy.Lineage = &store.SessionLineage{Kind: store.LineageKindProvenance, ParentSessionID: side.ID,
			RootSessionID: source.ID, SpawnDepth: 2}
		legacy.mu.Unlock()
		if err := h.manager.persistSessionMetadataOnly(legacy); err != nil {
			t.Fatal(err)
		}
		row := sessionCatalogInfoFromRuntime(legacy.Info())
		if err := h.db.RegisterSession(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.AwaitStopped(t.Context(), side.ID); err != nil {
			t.Fatal(err)
		}
		unreadable.Store(true)
		defer unreadable.Store(false)
		hidden, err := h.manager.Descendants(t.Context(), h.workspaceID, side.ID)
		if err != nil || len(hidden) != 0 {
			t.Fatalf("side root descendants = %+v, %v", hidden, err)
		}
		padded, err := h.manager.Descendants(t.Context(), h.workspaceID, " "+side.ID+" ")
		if err != nil || len(padded) != 0 {
			t.Fatalf("padded side root descendants = %+v, %v", padded, err)
		}
		visible, err := h.manager.Descendants(t.Context(), h.workspaceID, source.ID)
		if err != nil || len(visible) != 1 || visible[0].ID != ordinary.ID {
			t.Fatalf("public root descendants = %+v, %v", visible, err)
		}
		if _, err := h.manager.Descendants(
			t.Context(),
			"wrong-workspace",
			side.ID,
		); !errors.Is(
			err,
			ErrSessionNotFound,
		) {
			t.Fatalf("foreign-scope descendants = %v", err)
		}
	})

	// Invariant: unreadable side ancestry cannot expose a live legacy descendant.
	// Owner: catalog read model; canonical suite: TestSideVisibilityAndNotifications.
	t.Run("Should exclude unreadable live ancestry from catalog and fail workspace hydration", func(t *testing.T) {
		t.Parallel()
		ancestryFailure := errors.New("side ancestry unavailable")
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option {
			return func(m *Manager) {
				m.readSessionMeta = func(path string) (store.SessionMeta, error) {
					meta, err := store.ReadSessionMeta(path)
					if err == nil && isSideLineage(meta.Lineage) {
						return store.SessionMeta{}, ancestryFailure
					}
					return meta, err
				}
			}
		})
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "unreadable-parent")
		waitForDeriveConsumption(t, h, side.ID)
		legacy, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		live, _ := h.manager.Get(legacy.ID)
		live.mu.Lock()
		live.Lineage = &store.SessionLineage{
			ParentSessionID: side.ID, RootSessionID: source.ID, SpawnDepth: 2, Kind: store.LineageKindProvenance,
		}
		live.mu.Unlock()
		if err := h.manager.persistSessionMetadataOnly(live); err != nil {
			t.Fatal(err)
		}
		row := sessionCatalogInfoFromRuntime(live.Info())
		if err := h.db.RegisterSession(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		// A stopped ancestor forces the live overlay to use the metadata I/O boundary.
		if err := h.manager.Stop(t.Context(), side.ID); err != nil {
			t.Fatal(err)
		}
		page, err := h.manager.ListPage(t.Context(), ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Sessions) != 1 || page.Sessions[0].ID != source.ID {
			t.Fatalf("unreadable ancestry catalog = %+v", page.Sessions)
		}
		if _, err := h.manager.ListForWorkspace(
			t.Context(),
			h.workspaceID,
			store.ReadScope{AllProfiles: true},
		); !errors.Is(
			err,
			ancestryFailure,
		) {
			t.Fatalf("workspace ancestry error = %v", err)
		}
	})

	t.Run(
		"Should count live User sessions and sides in agent metrics while keeping catalog totals public",
		func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			resolved, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			resolved.ID, resolved.WorkspaceID, resolved.Scope = "", "", workspacepkg.ScopeUser
			resolver := &userLifecycleResolver{WorkspaceResolver: h.resolver, resolved: resolved}
			if err := h.manager.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			h.restartManager(t, func(*globaldb.GlobalDB) Option { return WithWorkspaceResolver(resolver) })
			main, err := h.manager.Create(t.Context(), &CreateOpts{Scope: workspacepkg.ScopeUser, AgentName: "coder"})
			if err != nil {
				t.Fatal(err)
			}
			h.promptSource(t, main.ID, "User source work")
			side, err := h.manager.OpenSide(
				t.Context(),
				OpenSideOpts{
					SourceSessionID: main.ID,
					ProfileID:       store.DefaultProfileID,
					Message:         "User side question",
					IdempotencyKey:  "user-side",
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			waitForDeriveConsumption(t, h, side.ChildSessionID)
			scope := store.ReadScope{ProfileID: store.DefaultProfileID}
			metrics, err := h.manager.AggregateSessionsByAgent(t.Context(), scope, "@user")
			if err != nil || metrics["coder"].Total != 2 || metrics["coder"].Active != 2 {
				t.Fatalf("User metrics=%+v %v", metrics, err)
			}
			facets, err := h.manager.CatalogFacets(t.Context(), ListQuery{ReadScope: scope, WorkspaceID: "@user"})
			if err != nil || facets.Facets.All != 1 {
				t.Fatalf("User visible total=%+v %v", facets, err)
			}
		},
	)

	t.Run("Should hide sides from every catalog population while counting their agent usage", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		one := h.openSide(t, source, "hidden-one")
		two := h.openSide(t, source, "hidden-two")
		ordinary, err := h.manager.Create(
			t.Context(),
			&CreateOpts{
				AgentName: "coder",
				Workspace: h.workspaceID,
				Lineage:   &store.SessionLineage{ParentSessionID: source.ID},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		subagent, err := h.manager.Create(
			t.Context(),
			&CreateOpts{
				AgentName: "coder",
				Workspace: h.workspaceID,
				Type:      SessionTypeSpawned,
				Lineage: &store.SessionLineage{
					ParentSessionID: source.ID,
					RootSessionID:   source.ID,
					SpawnDepth:      1,
					Kind:            store.LineageKindSpawn,
					SpawnRole:       store.SubagentSpawnRole,
				},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		legacy, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		// Simulate a descendant retained by an older/internal writer; authored creation now refuses it.
		live, _ := h.manager.Get(legacy.ID)
		live.mu.Lock()
		live.Lineage = &store.SessionLineage{
			ParentSessionID: one.ID,
			RootSessionID:   source.ID,
			SpawnDepth:      2,
			Kind:            store.LineageKindProvenance,
		}
		live.mu.Unlock()
		if err := h.manager.persistSessionMetadataOnly(live); err != nil {
			t.Fatal(err)
		}
		row := sessionCatalogInfoFromRuntime(live.Info())
		if err := h.db.RegisterSession(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{source.ID, one.ID, two.ID, ordinary.ID, subagent.ID, legacy.ID} {
			target, _ := h.manager.Get(id)
			target.mu.Lock()
			target.Name = "VisibilityProbe"
			target.PendingPermissionCount = 1
			target.mu.Unlock()
			current := sessionCatalogInfoFromRuntime(target.Info())
			if err := h.db.RegisterSession(t.Context(), &current); err != nil {
				t.Fatal(err)
			}
			if _, err := h.db.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
				InteractionID: "visibility-" + id, SessionID: id, Kind: store.PendingInteractionKindPermission,
				ProviderRequestID: "permission-" + id, TurnID: "visibility-turn", CreatedAt: time.Now().UTC(),
			}); err != nil {
				t.Fatal(err)
			}
		}
		query := ListQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID}
		// UT-023
		for _, read := range []struct {
			name  string
			query ListQuery
		}{{"catalog", query}, {"search", func() ListQuery { q := query; q.Search = "VisibilityProbe"; return q }()}, {"palette", func() ListQuery { q := query; q.Sort = ListSortRecent; return q }()}, {"attention", func() ListQuery { q := query; q.AttentionOnly = true; return q }()}, {"board", func() ListQuery { q := query; q.Columns = []string{string(BoardNeedsYou)}; return q }()}} {
			t.Run("Should hide side families in "+read.name, func(t *testing.T) {
				page, err := h.manager.ListPage(t.Context(), read.query)
				if err != nil {
					t.Fatalf("%s: %v", read.name, err)
				}
				control := false
				for _, item := range page.Sessions {
					control = control || item.ID == source.ID
				}
				if !control {
					t.Fatalf("%s missed its matching visible control: %+v", read.name, page)
				}
				for _, info := range page.Sessions {
					if info.ID == one.ID || info.ID == two.ID || info.ID == legacy.ID {
						t.Fatalf("%s leaked side %s", read.name, info.ID)
					}
				}
			})
		}
		relations, err := h.db.SessionCatalogRelations(
			t.Context(),
			store.SessionCatalogRelationsQuery{
				ReadScope:   query.ReadScope,
				WorkspaceID: h.workspaceID,
				SessionIDs:  []string{source.ID},
			},
		)
		if err != nil || relations.Children[source.ID].Total() != 2 {
			t.Fatalf("side child counts=%+v %v", relations, err)
		}
		descendants, err := h.manager.Descendants(t.Context(), h.workspaceID, source.ID)
		if err != nil || len(descendants) != 2 {
			t.Fatalf("listed children=%+v %v", descendants, err)
		}
		workspace, err := h.manager.ListForWorkspace(t.Context(), h.workspaceID, store.ReadScope{AllProfiles: true})
		if err != nil || len(workspace) != 3 {
			t.Fatalf("workspace population=%+v %v", workspace, err)
		}
		facets, err := h.manager.CatalogFacets(t.Context(), query)
		if err != nil || facets.Facets.All != 3 || facets.Facets.NeedsYou != 3 || facets.Facets.Board.NeedsYou != 3 {
			t.Fatalf("facets=%+v %v", facets, err)
		}
		board, err := h.db.PageSessions(t.Context(), store.SessionCatalogPageQuery{
			ReadScope:   query.ReadScope,
			WorkspaceID: h.workspaceID,
			Columns:     []string{string(BoardNeedsYou)},
			Sort:        ListSortRecent,
			Archive:     store.SessionArchiveExclude,
			Limit:       100,
		})
		if err != nil || len(board.Sessions) != 3 {
			t.Fatalf("durable board population=%+v %v", board, err)
		}
		// UT-024
		metrics, err := h.manager.AggregateSessionsByAgent(t.Context(), query.ReadScope, h.workspaceID)
		if err != nil || metrics["coder"].Total != 6 {
			t.Fatalf("agent usage omitted side: %+v %v", metrics, err)
		}
		now := time.Now().UTC()
		for index, id := range []string{source.ID, one.ID, two.ID} {
			tokens, cost := int64((index+1)*10), float64(index+1)
			if err := h.db.RecordTokenUsage(
				t.Context(),
				store.TokenStatsUpdate{
					SessionID:    id,
					AgentName:    "coder",
					TotalTokens:  &tokens,
					CostAmount:   &cost,
					CostCurrency: new("USD"),
					CostStatus:   store.TokenCostStatusActual,
					CostSource:   store.TokenCostSourceAgentReported,
					Turns:        1,
					UpdatedAt:    now,
				},
				store.TokenUsageDailyUpdate{
					Day:          store.LocalDay(now),
					ProfileID:    store.DefaultProfileID,
					WorkspaceID:  h.workspaceID,
					AgentName:    "coder",
					TotalTokens:  &tokens,
					CostAmount:   &cost,
					CostCurrency: new("USD"),
					CostStatus:   store.TokenCostStatusActual,
					CostSource:   store.TokenCostSourceAgentReported,
					Turns:        1,
					UpdatedAt:    now,
				},
			); err != nil {
				t.Fatal(err)
			}
		}
		usage, err := h.db.ListTokenStats(t.Context(), store.TokenStatsQuery{AgentName: "coder", Limit: 100})
		if err != nil || len(usage) != 3 {
			t.Fatalf("provider token rows omitted sides: %+v %v", usage, err)
		}
		var tokens int64
		for _, row := range usage {
			if row.TotalTokens == nil {
				t.Fatal("missing recorded usage")
			}
			tokens += *row.TotalTokens
		}
		costs, err := h.db.SumTokenUsageCost(
			t.Context(),
			store.OverviewDayQuery{
				ReadScope:   query.ReadScope,
				WorkspaceID: h.workspaceID,
				SinceDay:    store.LocalDay(now),
			},
		)
		if err != nil || tokens != 60 || len(costs) != 1 || costs[0].TotalCost != 6 {
			t.Fatalf("provider usage/cost=%d %+v %v", tokens, costs, err)
		}
	})
	t.Run("Should list the complete parent-owned side population in update order", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		first := h.openSide(t, source, "order-first")
		second := h.openSide(t, source, "order-second")
		newer := time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC)
		if _, err := h.db.DB().
			ExecContext(t.Context(), "UPDATE sessions SET updated_at=? WHERE id=?", store.FormatTimestamp(newer), first.ID); err != nil {
			t.Fatal(err)
		}
		// UT-058
		sides, err := h.manager.ListSides(t.Context(), h.workspaceID, source.ID, false)
		if err != nil || len(sides) != 2 || sides[0].ID != first.ID {
			t.Fatalf("side order=%+v %v", sides, err)
		}
		if _, err := h.manager.ArchiveWithStop(t.Context(), h.workspaceID, second.ID); err != nil {
			t.Fatal(err)
		}
		open, err := h.manager.ListSides(t.Context(), h.workspaceID, source.ID, false)
		all, allErr := h.manager.ListSides(t.Context(), h.workspaceID, source.ID, true)
		if err != nil || allErr != nil || len(open) != 1 || len(all) != 2 {
			t.Fatalf("side archives=%d/%d %v/%v", len(open), len(all), err, allErr)
		}
	})
	t.Run("Should notify both subscribers only through the side event", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		scope := CatalogScope{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID}
		first, cancel, err := h.manager.SubscribeSessionCatalogEvents(t.Context(), scope)
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		second, cancelSecond, err := h.manager.SubscribeSessionCatalogEvents(t.Context(), scope)
		if err != nil {
			t.Fatal(err)
		}
		defer cancelSecond()
		side := h.openSide(t, source, "notify")
		// UT-079
		for _, subscriber := range []<-chan CatalogEvent{first, second} {
			found, draining := false, true
			for draining {
				select {
				case event := <-subscriber:
					if event.Name != CatalogEventNameSide || event.SessionID != source.ID ||
						event.SideSessionID != side.ID {
						t.Fatalf("side leaked a catalog/attention event: %+v", event)
					}
					found = true
				default:
					draining = false
				}
			}
			if !found {
				t.Fatal("subscriber missed side creation")
			}
		}
		before := side.Info()
		after := side.Info()
		after.PendingPermissionCount = 1
		after.AttentionRevision++
		eventCtx, cancelEvent := context.WithCancel(t.Context())
		cancelEvent()
		h.manager.publishAttentionEdge(eventCtx, before, after, false)
		// UT-080
		for _, subscriber := range []<-chan CatalogEvent{first, second} {
			count := 0
			for {
				select {
				case event := <-subscriber:
					if event.Name != CatalogEventNameSide || event.SideSessionID != side.ID ||
						event.SessionID != source.ID {
						t.Fatalf("permission leaked event=%+v", event)
					}
					count++
				default:
					if count == 0 {
						t.Fatal("permission change missed side event")
					}
					goto drained
				}
			}
		drained:
		}
	})
}

func TestCanceledSessionReads(t *testing.T) {
	t.Parallel()
	for _, read := range []struct {
		name string
		call func(context.Context, *Manager) error
	}{
		{"Should cancel detail before reading metadata", func(ctx context.Context, m *Manager) error {
			_, err := m.Status(ctx, "sess-canceled")
			return err
		}},
		{"Should cancel inventory before snapshotting sessions", func(ctx context.Context, m *Manager) error {
			_, err := m.ListAll(ctx)
			return err
		}},
		{"Should cancel page before preparing catalog decorations", func(ctx context.Context, m *Manager) error {
			_, err := m.ListPage(ctx, ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Limit: 50})
			return err
		}},
	} {
		t.Run(read.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			manager := &Manager{readSessionMeta: func(string) (store.SessionMeta, error) {
				t.Fatal("canceled read accessed metadata")
				return store.SessionMeta{}, nil
			}}
			if err := read.call(ctx, manager); !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
		})
	}
}

func TestCatalogSortProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should rank the same badges as fully hydrated catalog rows", func(t *testing.T) {
		t.Parallel()
		at := benchmarkSessionTime
		rows := []store.SessionInfo{
			{State: "starting"},
			{State: "active", StopVerificationFailed: true},
			{
				State:    "active",
				Liveness: &store.SessionLivenessMeta{Activity: &store.SessionActivityMeta{TurnID: "turn"}},
			},
			{State: "active", Liveness: &store.SessionLivenessMeta{StallState: store.SessionStallStateDetected}},
			{State: "active", Attention: &store.SessionAttention{PendingPermissionCount: 1}},
			{State: "active", Attention: &store.SessionAttention{PendingClarifyCount: 1}},
			{State: "active", Attention: &store.SessionAttention{EndedEarlyTurnID: "turn"}},
			{State: "active", Attention: &store.SessionAttention{LastSettledRevision: 2, LastSeenRevision: 1}},
			{State: "active", Attention: &store.SessionAttention{LastSettledRevision: 2, LastSeenRevision: 2}},
			{State: "stopped", Attention: &store.SessionAttention{LaterReturnedAt: &at}},
			{State: "stopped", Failure: &store.SessionFailure{Kind: store.FailurePrompt}},
			{
				State:     "stopped",
				Failure:   &store.SessionFailure{Kind: store.FailurePrompt},
				Attention: &store.SessionAttention{FailureSeenAt: &at},
			},
			{State: "active"},
		}
		rows[len(rows)-1].SetRuntimeRecovery(
			&store.SessionRuntimeRecovery{Reason: store.SessionRuntimeRecoveryProviderAuth},
		)
		for i := range rows {
			want := BadgeForInfo(InfoFromCatalog(&rows[i]))
			if got := sessionCatalogBadge(&rows[i]); got != want {
				t.Fatalf("row %d: badge=%s, want %s", i, got, want)
			}
		}
	})
}

// failingCatalogReads fails the page read, after an optional cancellation, and the read of the session moves.
type failingCatalogReads struct {
	*globaldb.GlobalDB
	interrupt context.CancelFunc
}

func (c *failingCatalogReads) PageSessions(
	context.Context,
	store.SessionCatalogPageQuery,
) (store.SessionCatalogPage, error) {
	if c.interrupt != nil {
		c.interrupt()
	}
	return store.SessionCatalogPage{}, errors.New("page read failed")
}

func (c *failingCatalogReads) SessionMoveProjections(
	context.Context,
	[]string,
) (map[string]store.SessionMove, map[string]store.SessionMoveRequest, error) {
	return nil, nil, errors.New("move read failed")
}

// Invariant: a failed catalog read names its own cause and does not replace newer live rows.
// Owner: session catalog; canonical suite: query_test.go.
func TestSessionCatalogReadFailures(t *testing.T) {
	t.Parallel()
	const workspace = "ws-read-00"
	scope := store.ReadScope{ProfileID: store.DefaultProfileID}
	newFixture := func(t *testing.T) (*Manager, *failingCatalogReads) {
		t.Helper()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		db, ok := manager.sessionCatalog.(*globaldb.GlobalDB)
		if !ok {
			t.Fatal("expected SQLite catalog fixture")
		}
		catalog := &failingCatalogReads{GlobalDB: db}
		manager.sessionCatalog = catalog
		return manager, catalog
	}

	t.Run("Should separate a canceled label page from a label failure", func(t *testing.T) {
		t.Parallel()
		manager, catalog := newFixture(t)
		query := ListQuery{WorkspaceID: workspace, ReadScope: scope, Labels: &store.LabelQuery{Include: true}}
		_, err := manager.ListPage(t.Context(), query)
		if failure, ok := errors.AsType[*store.LabelError](err); !ok || failure.Code != "session_labels_unavailable" {
			t.Fatalf("failed page read error = %v, want unavailable labels", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		catalog.interrupt = cancel
		_, err = manager.ListPage(ctx, query)
		if _, ok := errors.AsType[*store.LabelError](err); ok || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled page read error = %v, want only the cancellation", err)
		}
	})

	t.Run("Should keep the live rows when the move read fails", func(t *testing.T) {
		t.Parallel()
		manager, _ := newFixture(t)
		live := &Session{
			ID: "sess-read-000", ProfileID: scope.ProfileID, WorkspaceID: workspace, AgentName: "coder",
			Provider: "claude", State: StateActive, CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
		}
		manager.sessions[live.ID] = live
		rows, excluded := manager.activeCatalogSnapshots(
			t.Context(),
			ListQuery{WorkspaceID: workspace, ReadScope: scope},
		)
		if len(rows) != 1 || rows[0].ID != live.ID || rows[0].State != StateActive || len(excluded) != 0 {
			t.Fatalf("live rows = %+v, excluded = %v, want the active session", rows, excluded)
		}
	})
}

func TestSessionLabelThreads(t *testing.T) {
	t.Parallel()
	t.Run("Should sort labeled rows by the live display title when stored titles are stale", func(t *testing.T) {
		t.Parallel()
		m := newWorkspaceSessionReadFixture(t, 3, 1)
		const ws = "ws-read-00"
		for index, name := range []string{"Zulu", "Echo", "coder"} {
			id := fmt.Sprintf("sess-read-%03d", index)
			m.sessions[id] = &Session{
				ID:            id,
				AgentName:     "coder",
				Name:          name,
				Provider:      "claude",
				ProfileID:     store.DefaultProfileID,
				WorkspaceID:   ws,
				State:         StateActive,
				RuntimeStatus: store.SessionRuntimeReady,
				CreatedAt:     benchmarkSessionTime.Add(time.Duration(index) * time.Minute),
				UpdatedAt:     benchmarkSessionTime,
			}
		}
		page, err := m.ListPage(t.Context(), ListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: ws,
			Labels:      &store.LabelQuery{Include: true, View: "rows"},
			Sort:        ListSortName,
			Limit:       3,
		})
		if err != nil {
			t.Fatal(err)
		}
		// The agent name uses the fallback title "New session", between Echo and Zulu.
		want := []string{"sess-read-001", "sess-read-002", "sess-read-000"}
		if len(page.Sessions) != len(want) || page.Total != len(want) || page.HasMore {
			t.Fatalf(
				"got %d rows, total %d, has more %t, want three rows on one page",
				len(page.Sessions),
				page.Total,
				page.HasMore,
			)
		}
		for index, id := range want {
			if got := page.Sessions[index]; got.ID != id || got.State != StateActive {
				t.Fatalf("row %d = %q in state %q, want active session %q", index, got.ID, got.State, id)
			}
		}
	})
	t.Run("Should signal stale labels before issuing an oversized continuation", func(t *testing.T) {
		t.Parallel()
		position := store.SessionCatalogPosition{
			ID: "root", LabelVersion: "c1", CreatedAt: benchmarkSessionTime,
			PrimaryAt: benchmarkSessionTime, SecondaryAt: benchmarkSessionTime,
		}
		for i := range 160 {
			position.LabelDisplaced = append(position.LabelDisplaced, fmt.Sprintf("sess-%016x", i))
		}
		cursor, err := encodeSessionListCursor("threads", position)
		failure, ok := errors.AsType[*store.LabelError](err)
		if !ok || failure.Code != "session_label_stale" || cursor != "" {
			t.Fatalf("got cursor of length %d and error %v, want only a stale label error", len(cursor), err)
		}
	})
	for _, tc := range []struct {
		name      string
		liveChild bool
	}{
		{"Should find a live-only child under a stopped owner throughout independent pin transitions", true},
		{"Should find a stopped child under a live owner throughout independent pin transitions", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkLabelThreadPins(t, tc.liveChild)
		})
	}
	t.Run("Should rank mixed live and durable owners before the cut and preserve child context", func(t *testing.T) {
		t.Parallel()
		m := newWorkspaceSessionReadFixture(t, 3, 1)
		ctx := t.Context()
		const ws = "ws-read-00"
		const profile = store.DefaultProfileID
		const root = "sess-read-000"
		revision := "c0"
		edit := func(e store.SessionLabelEdit) store.SessionLabelResult {
			t.Helper()
			e.ExpectedRevision = revision
			r, err := m.EditLabelCatalog(ctx, profile, e)
			if err != nil {
				t.Fatal(err)
			}
			revision = r.Revision
			return r
		}
		group := edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := edit(store.SessionLabelEdit{Op: "create_label", GroupID: &group.ID, Name: new("High")}).Label
		urgent := edit(store.SessionLabelEdit{Op: "create_label", GroupID: &group.ID, Name: new("Urgent")}).Label
		for id, label := range map[string]string{root: urgent.ID, "sess-read-001": high.ID} {
			if _, err := m.ChangeRootLabels(
				ctx,
				store.LabelOwner{SessionID: id, ProfileID: profile, WorkspaceID: ws},
				store.RootLabelChange{CatalogRevision: revision, ExpectedRevision: "r0", Add: []string{label}},
			); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 8 {
			worker := &Session{
				ID:            fmt.Sprintf("worker-%d", i),
				ProfileID:     profile,
				WorkspaceID:   ws,
				AgentName:     "coder",
				Provider:      "claude",
				Type:          SessionTypeSpawned,
				State:         StateStopped,
				RuntimeStatus: store.SessionRuntimeReady,
				CreatedAt:     benchmarkSessionTime,
				UpdatedAt:     benchmarkSessionTime,
				Lineage: &store.SessionLineage{
					ParentSessionID: root,
					RootSessionID:   root,
					SpawnDepth:      1,
					Kind:            store.LineageKindSpawn,
					SpawnRole:       "worker",
				},
			}
			if err := m.sessionCatalog.RegisterSession(
				ctx,
				new(sessionCatalogInfoFromRuntime(worker.Info())),
			); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				worker.Name = "live needle"
				worker.State = StateActive
				m.sessions[worker.ID] = worker
			}
		}
		q := ListQuery{
			ReadScope:   store.ReadScope{ProfileID: profile},
			WorkspaceID: ws,
			Sort:        "label",
			Limit:       1,
			Labels: &store.LabelQuery{
				SortGroup: group.ID,
				GroupBy:   group.ID,
				Revision:  revision,
				Order:     []string{urgent.ID, high.ID},
			},
		}
		page, err := m.ListPage(ctx, q)
		if err != nil || page.Total != 3 || len(page.Sessions) != 9 || page.Sessions[0].ID != root || !page.HasMore ||
			page.Labels.Unit != "thread" {
			t.Fatalf("first page %+v %v", page, err)
		}
		if b := page.Labels.Buckets; len(b) != 3 || b[0].Total != 1 || b[1].Total != 1 || b[2].Total != 1 {
			t.Fatalf("buckets %+v", b)
		}
		next := q
		next.Cursor = page.NextCursor
		second, err := m.ListPage(ctx, next)
		if err != nil || len(second.Sessions) != 1 || second.Sessions[0].ID != "sess-read-001" {
			t.Fatalf("second %+v %v", second, err)
		}
		next.Labels = new(*q.Labels)
		next.Labels.Order = []string{high.ID, urgent.ID}
		if _, err = m.ListPage(ctx, next); !errors.Is(err, ErrListCursorInvalid) {
			t.Fatalf("swapped cursor: %v", err)
		}
		q.Search = "needle"
		q.Labels.Positive = []string{urgent.ID}
		p, err := m.ListPage(ctx, q)
		if err != nil || p.Total != 1 || len(p.Sessions) != 1 || p.Sessions[0].ID != "worker-0" ||
			len(p.Ancestors) != 1 ||
			p.Ancestors[0].ID != root {
			t.Fatalf("child hit %+v %v", p, err)
		}
		if v := p.Labels.Members["worker-0"]; v.RootID != root || v.Labels != nil || v.Key == nil ||
			v.Key.ValueID == nil ||
			*v.Key.ValueID != urgent.ID {
			t.Fatalf("child projection %+v", v)
		}
		if v := p.Labels.Members[root]; v.Key == nil || v.Key.ValueID == nil || *v.Key.ValueID != urgent.ID ||
			v.Key.CreatedAt.IsZero() ||
			len(v.Labels) != 1 {
			t.Fatalf("context owner missing rank or definition %+v", v)
		}
		facets, err := m.CatalogFacets(ctx, q)
		if err != nil || facets.Facets.All != 9 || len(facets.Labels.Buckets) != 3 ||
			facets.Labels.Buckets[1].Total != 1 {
			t.Fatalf("facets %+v %v", facets, err)
		}
	})
}
func checkLabelThreadPins(t *testing.T, liveChild bool) {
	t.Helper()
	ctx := t.Context()
	m := newWorkspaceSessionReadFixture(t, 3, 1)
	const ws = "ws-read-00"
	const root = "sess-read-000"
	const child = "child"
	const grand = "grand"
	const profile = store.DefaultProfileID
	const needle = "selected child"
	scope := store.SessionLayoutScope{WorkspaceID: ws, ProfileID: profile}
	folder, err := m.CreateSessionFolder(ctx, scope, "Review")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.MoveSession(ctx, scope, root, folder.ID); err != nil {
		t.Fatal(err)
	}
	high, err := m.EditLabelCatalog(
		ctx,
		profile,
		store.SessionLabelEdit{Op: "create_label", Name: new("High"), ExpectedRevision: "c0"},
	)
	if err != nil {
		t.Fatal(err)
	}
	owner := store.LabelOwner{ProfileID: profile, WorkspaceID: ws, SessionID: root}
	if _, err := m.ChangeRootLabels(
		ctx,
		owner,
		store.RootLabelChange{ExpectedRevision: "r0", CatalogRevision: high.Revision, Add: []string{high.Label.ID}},
	); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{child, grand} {
		parent := root
		if i == 1 {
			parent = child
		}
		stamp := benchmarkSessionTime.Add(time.Duration(i+3) * time.Minute)
		worker := &Session{
			ID:            id,
			WorkspaceID:   ws,
			ProfileID:     profile,
			AgentName:     "coder",
			Provider:      "claude",
			State:         StateStopped,
			Type:          SessionTypeSpawned,
			RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt:     stamp,
			UpdatedAt:     stamp,
			Name:          "deep match",
			Lineage: &store.SessionLineage{
				ParentSessionID: parent,
				RootSessionID:   root,
				SpawnDepth:      i + 1,
				Kind:            store.LineageKindSpawn,
				SpawnRole:       "worker",
			},
		}
		if id == child {
			worker.Name = needle
			if liveChild {
				worker.Name = "obsolete"
			}
		}
		registerWorkspaceReadSession(t, m, worker)
		if id == child && liveChild {
			worker.Name, worker.State = needle, StateActive
			m.sessions[id] = worker
		}
	}
	if !liveChild {
		m.sessions[root] = &Session{
			ID:            root,
			WorkspaceID:   ws,
			ProfileID:     profile,
			AgentName:     "coder",
			Provider:      "claude",
			Name:          "live root",
			State:         StateActive,
			RuntimeStatus: store.SessionRuntimeReady,
			CreatedAt:     benchmarkSessionTime,
			UpdatedAt:     benchmarkSessionTime,
		}
	}
	ordinary := ListQuery{
		ReadScope:   store.ReadScope{ProfileID: profile},
		WorkspaceID: ws,
		Limit:       1,
		Sort:        ListSortCreated,
	}
	read := func(q ListQuery) ListPage {
		t.Helper()
		page, err := m.ListPage(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	if page := read(
		ordinary,
	); !page.HasMore || len(page.Sessions) != 1 || page.Sessions[0].ID != grand ||
		page.Total != 5 {
		t.Fatalf("ordinary first cut %+v", page)
	}
	normal := ordinary
	normal.Labels = &store.LabelQuery{View: "threads", Positive: []string{high.Label.ID}}
	normal.Pinned = PinnedExclude
	pinned := normal
	pinned.Labels = new(*normal.Labels)
	pinned.Labels.View = "rows"
	pinned.Sort, pinned.Pinned = ListSortPinned, PinnedOnly
	deep := normal
	deep.Search = "deep match"
	path := read(deep)
	if path.Total != 1 || !slices.Equal(sessionListFixtureIDs(path.Sessions), []string{grand}) ||
		!slices.Equal(sessionListFixtureIDs(path.Ancestors), []string{child, root}) {
		t.Fatalf("deep page %+v", path)
	}
	original := path.Placements[root]
	if original.FolderID != folder.ID {
		t.Fatalf("initial placement %+v", original)
	}
	check := func(q ListQuery, ids ...string) ListPage {
		t.Helper()
		page := read(q)
		if !slices.Equal(sessionListFixtureIDs(page.Sessions), ids) || page.Total != min(1, len(ids)) || page.HasMore ||
			page.NextCursor != "" {
			t.Fatalf(
				"pinned=%s search=%q folder=%s got %v total %d want %v",
				q.Pinned,
				q.Search,
				q.Folder,
				sessionListFixtureIDs(page.Sessions),
				page.Total,
				ids,
			)
		}
		for _, id := range ids {
			v := page.Labels.Members[id]
			if v.RootID != root || id != root && (v.Revision != "" || v.Labels != nil) {
				t.Fatalf("unexpected ownership %s %+v", id, v)
			}
		}
		if len(ids) > 0 {
			v := page.Labels.Members[root]
			if v.Revision != "r1" || len(v.Labels) != 1 || v.Labels[0].ID != high.Label.ID ||
				page.Placements[root] != original {
				t.Fatalf("owner %+v placement %+v", v, page.Placements[root])
			}
		}
		return page
	}
	verify := func(pin string) {
		t.Helper()
		var regular, carried []string
		switch pin {
		case "":
			regular = []string{child, grand, root}
		case child:
			regular = []string{root}
			carried = []string{child, grand}
		case root:
			carried = []string{child, grand, root}
		}
		check(normal, regular...)
		filed := normal
		filed.Folder = folder.ID
		check(filed, regular...)
		filed.Folder = store.SessionCatalogRootFolder
		check(filed)
		pins := check(pinned, carried...)
		if pin != "" && pins.Sessions[0].ID != pin {
			t.Fatalf("outer pin %q got %q", pin, pins.Sessions[0].ID)
		}
		if pins.Working != nil || pins.NeedsYou != nil {
			t.Fatalf("pinned signals %+v", pins)
		}
		facets, err := m.CatalogFacets(ctx, pinned)
		if err != nil || facets.Facets.All != len(carried) {
			t.Fatalf("pin %q activity rows %d want %d err %v", pin, facets.Facets.All, len(carried), err)
		}
		hit, miss := normal, pinned
		if pin != "" {
			hit, miss = pinned, normal
		}
		hit.Search, miss.Search = needle, needle
		check(miss)
		page := check(hit, child)
		if len(page.Ancestors) != 1 || page.Ancestors[0].ID != root || page.Sessions[0].Name != needle ||
			(page.Sessions[0].State == StateActive) != liveChild || (page.Ancestors[0].State == StateActive) == liveChild {
			t.Fatalf("child match %+v and context %+v", page.Sessions, page.Ancestors)
		}
	}
	verify("")
	for _, id := range []string{child, root} {
		if _, err := m.Pin(ctx, ws, id); err != nil {
			t.Fatal(err)
		}
		verify(id)
	}
	if _, err := m.Unpin(ctx, ws, root); err != nil {
		t.Fatal(err)
	}
	verify(child)
	if _, err := m.Unpin(ctx, ws, child); err != nil {
		t.Fatal(err)
	}
	verify("")
}
