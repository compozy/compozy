package core_test

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/credential/onepassword"

	"github.com/compozy/compozy/internal/apptoken"
	loggerpkg "github.com/compozy/compozy/internal/logger"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/backgroundmodel"
	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/firsttask"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/operations"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/session/contextusage"
	"github.com/compozy/compozy/internal/sessionprocess"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/telemetry"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

type sessionCommandCatalogManagerStub struct {
	testutil.StubSessionManager
	catalog   commandpkg.Catalog
	sessionID string
	calls     *atomic.Int32
}

type sessionStopManagerStub struct {
	treeTarget string
	testutil.StubSessionManager
	request               func(context.Context, string, session.StopCause) error
	await                 func(context.Context, string) (session.StopOutcome, error)
	cancelStoppedQuota    func(context.Context, string) error
	hasActiveResumeOrLive func(string) bool
}

func (s *sessionStopManagerStub) RequestStopDescendants(_ context.Context, workspace, id string) {
	s.treeTarget = workspace + "/" + id
}

func (s *sessionStopManagerStub) RequestStop(ctx context.Context, id string, cause session.StopCause) error {
	return s.request(ctx, id, cause)
}

func (s *sessionStopManagerStub) AwaitStopped(ctx context.Context, id string) (session.StopOutcome, error) {
	return s.await(ctx, id)
}

func (s *sessionStopManagerStub) CancelStoppedSessionQuotaWaits(ctx context.Context, id string) error {
	if s.cancelStoppedQuota != nil {
		return s.cancelStoppedQuota(ctx, id)
	}
	return nil
}

func (s *sessionStopManagerStub) HasActiveResumeOrLive(id string) bool {
	if s.hasActiveResumeOrLive != nil {
		return s.hasActiveResumeOrLive(id)
	}
	return false
}

type sessionProfileServiceStub struct {
	core.ProfileService
}

type workspaceHintProfileServiceStub struct {
	core.ProfileService
	profiles []profilepkg.WithCounts
}

func (s *workspaceHintProfileServiceStub) List(context.Context) ([]profilepkg.WithCounts, error) {
	return append([]profilepkg.WithCounts(nil), s.profiles...), nil
}

func (s *workspaceHintProfileServiceStub) ListNames(context.Context) ([]string, error) {
	names := make([]string, 0, len(s.profiles))
	for _, profile := range s.profiles {
		names = append(names, profile.Name)
	}
	return names, nil
}

func (sessionProfileServiceStub) Resolve(
	_ context.Context,
	in profilepkg.ResolveInput,
) (profilepkg.Resolution, error) {
	if in.Flag == "marketing" {
		return profilepkg.Resolution{
			Profile: profilepkg.Profile{
				ID: "profile-marketing", Name: "marketing", Color: "#E8572A", Icon: "megaphone",
				State: profilepkg.StateActive,
			},
			Source: profilepkg.ResolutionSourceFlag,
		}, nil
	}
	return profilepkg.Resolution{
		Profile: profilepkg.Profile{
			ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive,
		},
		Source: profilepkg.ResolutionSourceDefault,
	}, nil
}

func (sessionProfileServiceStub) List(context.Context) ([]profilepkg.WithCounts, error) {
	return []profilepkg.WithCounts{
		{
			ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive},
		{
			ID: "profile-marketing", Name: "marketing", Color: "#E8572A", Icon: "megaphone", Emoji: "📣",
			State: profilepkg.StateArchived},
	}, nil
}

func (s *sessionCommandCatalogManagerStub) CommandCatalog(
	ctx context.Context,
	id string,
) (commandpkg.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return commandpkg.Catalog{}, err
	}
	if id != cmp.Or(s.sessionID, "sess-command") {
		return commandpkg.Catalog{}, fmt.Errorf("command catalog session = %q", id)
	}
	if s.calls != nil {
		s.calls.Add(1)
	}
	return s.catalog, nil
}

func TestBaseHandlersSessionCommandsUseWorkspaceFenceAndUnifiedCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should return a workspace-fenced command catalog", func(t *testing.T) {
		t.Parallel()

		catalog, err := commandpkg.BuildCatalog(
			commandpkg.DefaultBuiltins(),
			[]commandpkg.AgentSpec{{Name: "compact", Description: "Compact context", SourceID: "coder"}},
			[]commandpkg.SkillSpec{{
				Name: "review", Description: "Review carefully", Available: true,
				Source: commandpkg.Source{Kind: "workspace", Scope: "workspace"},
			}},
		)
		if err != nil {
			t.Fatalf("BuildCatalog() error = %v", err)
		}
		catalog = commandpkg.SetBuiltinAvailability(
			catalog,
			"worktree",
			false,
			"Wait for the current turn to finish.",
		)
		var calls atomic.Int32
		manager := &sessionCommandCatalogManagerStub{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, WorkspaceID: "ws-command", AgentName: "coder"}, nil
			},
			catalog: catalog,
			calls:   &calls,
		}
		workspaces := testutil.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{
					ID: ref, Name: ref,
					WorkspaceID: ref,
				}, nil
			},
		}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName: "api-core-test", Sessions: manager, Workspaces: workspaces,
			Logger: testutil.DiscardLogger(),
		})
		engine := gin.New()
		engine.GET("/workspaces/:workspace_id/sessions/:session_id/commands", handlers.GetSessionCommands)

		response := performRequest(
			t,
			engine,
			http.MethodGet,
			"/workspaces/ws-command/sessions/sess-command/commands",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("commands status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.SessionCommandsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(commands) error = %v", err)
		}
		if payload.Revision != catalog.Revision || len(payload.Commands) != 6 ||
			payload.Commands[0].ID != "builtin:btw" || payload.Commands[0].CanonicalToken != "/btw" ||
			payload.Commands[3].CanonicalToken != "/worktree" || payload.Commands[3].Available ||
			payload.Commands[3].UnavailableReason != "Wait for the current turn to finish." ||
			payload.Commands[5].CanonicalToken != "/review" || payload.Commands[5].Source.Key != "" {
			t.Fatalf("commands payload = %#v, want unified path-free catalog", payload)
		}

		wrongWorkspace := performRequest(
			t,
			engine,
			http.MethodGet,
			"/workspaces/ws-other/sessions/sess-command/commands",
			nil,
		)
		if wrongWorkspace.Code != http.StatusNotFound {
			t.Fatalf("wrong-workspace status = %d, want %d", wrongWorkspace.Code, http.StatusNotFound)
		}
		if got, want := calls.Load(), int32(1); got != want {
			t.Fatalf("CommandCatalog() calls = %d, want %d after workspace fence", got, want)
		}
	})
}

// treeProcessService records the sessions that each process policy operation reached.
type treeProcessService struct {
	core.SessionProcessService
	operations [][]string
	misscoped  []string
}

func (s *treeProcessService) Refresh(context.Context) (sessionprocess.Snapshot, error) {
	return sessionprocess.Snapshot{Supported: true}, nil
}

func (s *treeProcessService) TerminateSessions(
	_ context.Context,
	ids []string,
	allowed func(sessionprocess.Owner) bool,
) ([]sessionprocess.Result, error) {
	s.operations = append(s.operations, slices.Clone(ids))
	for _, id := range ids {
		if !allowed(
			sessionprocess.Owner{SessionID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-workspace"},
		) ||
			allowed(sessionprocess.Owner{SessionID: id, ProfileID: "foreign", WorkspaceID: "ws-workspace"}) ||
			allowed(sessionprocess.Owner{SessionID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "foreign"}) {
			s.misscoped = append(s.misscoped, id)
		}
	}
	return nil, errors.New("terminate failed")
}

// treeSessionManager adds the tree operations to the session stub.
type treeSessionManager struct {
	testutil.StubSessionManager
	descendants func(context.Context, string, string) ([]*session.Info, error)
	archive     func(context.Context, string, string, session.ArchiveTreeOptions) (*session.Tree, error)
	remove      func(context.Context, string, string) ([]string, error)
}

func (m *treeSessionManager) Descendants(ctx context.Context, ws, id string) ([]*session.Info, error) {
	if m.descendants != nil {
		return m.descendants(ctx, ws, id)
	}
	return nil, nil
}

func (m *treeSessionManager) ArchiveWithChildren(
	ctx context.Context, ws, id string, opts session.ArchiveTreeOptions,
) (*session.Tree, error) {
	return m.archive(ctx, ws, id, opts)
}

func (m *treeSessionManager) DeleteWithChildren(ctx context.Context, ws, id string) ([]string, error) {
	return m.remove(ctx, ws, id)
}

func newReplacedRouteManager(
	t *testing.T, workspaceID, sourceID string,
) (*session.Manager, *globaldb.GlobalDB, compozyconfig.HomePaths) {
	t.Helper()
	ctx := t.Context()
	home := testutil.NewTestHomePaths(t)
	db, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	if err := db.InsertWorkspace(
		ctx,
		workspacepkg.Workspace{ID: workspaceID, Name: "project", RootDir: t.TempDir()},
	); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{sourceID, "sess-current"} {
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID, AgentName: "coder",
			Provider: "claude", State: "stopped", RuntimeStatus: store.SessionRuntimeUnbound,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DB().
		ExecContext(ctx, `INSERT INTO session_replacements VALUES (?, 'sess-current')`, sourceID); err != nil {
		t.Fatal(err)
	}
	manager, err := session.NewManager(session.WithHomePaths(home), session.WithSessionCatalog(db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	return manager, db, home
}

func assertReplacedRouteResponse(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	var payload contract.ErrorPayload
	testutil.DecodeJSONResponse(t, response, &payload)
	if response.Code != http.StatusConflict || payload.Code != "session_replaced" ||
		payload.Details["successor_session_id"] != "sess-current" {
		t.Fatalf("replacement refusal = %d %s", response.Code, response.Body.String())
	}
}

func TestBaseHandlersSessionTree(t *testing.T) {
	t.Parallel()

	// Invariant: with_children routes through the tree operations and its absence
	// keeps the single-session paths existing callers rely on.
	treeFixture := func(t *testing.T, manager *treeSessionManager) handlerFixture {
		t.Helper()
		manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			info := testutil.NewSessionInfo(id)
			info.ProfileID = store.DefaultProfileID
			info.WorkspaceID = "ws-workspace"
			info.State = session.StateStopped
			return info, nil
		}
		fixture := newHandlerFixture(
			t, &manager.StubSessionManager, testutil.StubObserver{}, testutil.StubWorkspaceService{
				GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
					return workspacepkg.Workspace{ID: "ws-workspace"}, nil
				},
			},
		)
		fixture.Handlers.Sessions = manager
		return fixture
	}
	child := &session.Info{ID: "sess-child", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-workspace"}

	t.Run("Should list descendants from the daemon", func(t *testing.T) {
		t.Parallel()
		fixture := treeFixture(t, &treeSessionManager{
			descendants: func(_ context.Context, workspaceID, id string) ([]*session.Info, error) {
				if workspaceID != "ws-workspace" || id != "sess-a" {
					t.Fatalf("Descendants target = %q/%q", workspaceID, id)
				}
				return []*session.Info{child}, nil
			},
		})
		response := performRequest(
			t, fixture.Engine, http.MethodGet, "/workspaces/ws-workspace/sessions/sess-a/descendants", nil,
		)
		var body contract.SessionsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s (%v)", response.Code, response.Body.String(), err)
		}
		if len(body.Sessions) != 1 || body.Sessions[0].ID != "sess-child" {
			t.Fatalf("descendants = %#v", body.Sessions)
		}
	})

	t.Run("Should archive the tree only with the opt-in and pass the stop choice", func(t *testing.T) {
		t.Parallel()
		var stops []bool
		root := &session.Info{ID: "sess-a", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-workspace"}
		fixture := treeFixture(t, &treeSessionManager{
			ArchiveFn: func(_ context.Context, _, id string) (*session.Info, error) {
				return &session.Info{ID: id, ProfileID: store.DefaultProfileID}, nil
			},
			archive: func(_ context.Context, _, _ string, opts session.ArchiveTreeOptions) (*session.Tree, error) {
				stops = append(stops, opts.Stop)
				return &session.Tree{Root: root, Descendants: []*session.Info{child}}, nil
			},
		})
		for _, query := range []string{"", "?with_children=true", "?with_children=true&stop=true"} {
			response := performRequest(
				t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/archive"+query, nil,
			)
			if response.Code != http.StatusOK {
				t.Fatalf("archive%s status = %d body = %s", query, response.Code, response.Body.String())
			}
		}
		if !slices.Equal(stops, []bool{false, true}) {
			t.Fatalf("tree archive stops = %v, want [false true] and none without the opt-in", stops)
		}
		invalid := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/archive?with_children=maybe",
			nil,
		)
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("invalid with_children status = %d, want 400", invalid.Code)
		}
	})

	t.Run("Should clean up the processes of every member in one operation and report its failure", func(t *testing.T) {
		t.Parallel()
		root := &session.Info{ID: "sess-a", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-workspace"}
		fixture := treeFixture(t, &treeSessionManager{
			archive: func(context.Context, string, string, session.ArchiveTreeOptions) (*session.Tree, error) {
				return &session.Tree{Root: root, Descendants: []*session.Info{child}}, nil
			},
			remove: func(context.Context, string, string) ([]string, error) {
				return []string{"sess-grandchild", "sess-child"}, errors.New("root delete failed")
			},
			descendants: func(context.Context, string, string) ([]*session.Info, error) {
				return []*session.Info{child}, nil
			},
		})
		processes := &treeProcessService{}
		fixture.Handlers.SessionProcesses = processes
		archive := performRequest(
			t, fixture.Engine, http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/archive?with_children=true&processes=terminate", nil,
		)
		if archive.Code != http.StatusInternalServerError {
			t.Fatalf("archive status = %d body = %s", archive.Code, archive.Body.String())
		}
		if len(processes.operations) != 1 || !slices.Equal(processes.operations[0], []string{"sess-a", "sess-child"}) {
			t.Fatalf("archive operations = %v, want one for every member", processes.operations)
		}
		remove := performRequest(
			t, fixture.Engine, http.MethodDelete,
			"/workspaces/ws-workspace/sessions/sess-a?with_children=true&processes=terminate", nil,
		)
		if remove.Code != http.StatusInternalServerError {
			t.Fatalf("delete status = %d body = %s", remove.Code, remove.Body.String())
		}
		if len(processes.operations) != 2 ||
			!slices.Equal(processes.operations[1], []string{"sess-grandchild", "sess-child"}) {
			t.Fatalf("delete operations = %v, want one more for every deleted member", processes.operations)
		}
		if len(processes.misscoped) != 0 {
			t.Fatalf("members outside their profile and workspace scope = %v", processes.misscoped)
		}
	})

	// Invariant: the daemon finishes an accepted tree change after its client disconnects.
	for _, tc := range []struct{ name, method, path string }{
		{"Should finish a tree archive after the caller disconnects", http.MethodPost, "/archive?with_children=true"},
		{"Should finish a tree delete after the caller disconnects", http.MethodDelete, "?with_children=true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			var changeErr error
			change := func(ctx context.Context) {
				cancel()
				calls++
				changeErr = ctx.Err()
			}
			root := &session.Info{ID: "sess-a", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-workspace"}
			fixture := treeFixture(t, &treeSessionManager{
				archive: func(ctx context.Context, _, _ string, _ session.ArchiveTreeOptions) (*session.Tree, error) {
					change(ctx)
					return &session.Tree{Root: root}, nil
				},
				remove: func(ctx context.Context, _, _ string) ([]string, error) {
					change(ctx)
					return []string{"sess-a"}, nil
				},
			})
			request := httptest.NewRequestWithContext(
				ctx, tc.method, "/workspaces/ws-workspace/sessions/sess-a"+tc.path, http.NoBody,
			)
			fixture.Engine.ServeHTTP(httptest.NewRecorder(), request)
			if calls != 1 || changeErr != nil {
				t.Fatalf("calls=%d ctxErr=%v", calls, changeErr)
			}
		})
	}

	t.Run("Should report a failed tree stop as the archive stop failure", func(t *testing.T) {
		t.Parallel()
		fixture := treeFixture(t, &treeSessionManager{
			archive: func(context.Context, string, string, session.ArchiveTreeOptions) (*session.Tree, error) {
				return nil, fmt.Errorf("%w: sess-a", session.ErrSessionArchiveStopFailed)
			},
		})
		response := performRequest(
			t, fixture.Engine, http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/archive?with_children=true&stop=true", nil,
		)
		if response.Code != http.StatusConflict ||
			!strings.Contains(response.Body.String(), "session_archive_stop_failed") {
			t.Fatalf("status = %d body = %s, want session_archive_stop_failed", response.Code, response.Body.String())
		}
	})

	// Invariant: recursive deletion refuses a frozen root before stopping or deleting a child.
	// Owner: HTTP tree delete with the daemon Manager. Suite: TestBaseHandlersSessionTree.
	t.Run("Should preserve a carried worker when recursive deletion targets the predecessor", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		const workspaceID = "ws-workspace"
		runtime, db, home := newReplacedRouteManager(t, workspaceID, "sess-a")
		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		lineage := &store.SessionLineage{
			Kind: store.LineageKindProvenance, ParentSessionID: "sess-a", RootSessionID: "sess-a", SpawnDepth: 1,
		}
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID: child.ID, WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID, AgentName: "coder",
			Provider: "claude", SessionType: "user", State: "stopped", RuntimeStatus: store.SessionRuntimeUnbound,
			Lineage: lineage, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(home.SessionsDir, child.ID)
		if err := store.WriteSessionMeta(store.SessionMetaFile(dir), &store.SessionMeta{
			ID: child.ID, WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID, AgentName: "coder",
			Provider: "claude", SessionType: "user", State: "stopped", RuntimeStatus: store.SessionRuntimeUnbound,
			Lineage: lineage, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		owner := store.SessionDBOwner{SessionID: child.ID, WorkspaceID: workspaceID}
		dbPath := store.SessionDBFile(dir)
		history, err := sessiondb.OpenSessionDB(ctx, owner, dbPath)
		if err != nil {
			t.Fatal(err)
		}
		recordErr := history.Record(ctx, store.SessionEvent{
			ID: "worker-message", TurnID: "worker-turn", Type: acp.EventTypeUserMessage, AgentName: "coder",
			Content: `{"text":"Worker history"}`, Timestamp: now,
		})
		if err := errors.Join(recordErr, history.Close(ctx)); err != nil {
			t.Fatal(err)
		}
		fixture := treeFixture(t, &treeSessionManager{remove: runtime.DeleteWithChildren})
		response := performRequest(t, fixture.Engine, http.MethodDelete,
			"/workspaces/ws-workspace/sessions/sess-a?with_children=true", nil)
		assertReplacedRouteResponse(t, response)
		retained, err := runtime.Events(ctx, child.ID, store.EventQuery{})
		if err != nil ||
			!slices.ContainsFunc(
				retained,
				func(event store.SessionEvent) bool { return event.ID == "worker-message" },
			) {
			t.Fatalf("worker history after refusal = %+v, %v", retained, err)
		}
	})

	t.Run("Should delete the tree only with the opt-in", func(t *testing.T) {
		t.Parallel()
		single, tree := 0, 0
		fixture := treeFixture(t, &treeSessionManager{
			DeleteFn: func(context.Context, string) error {
				single++
				return nil
			},
			remove: func(context.Context, string, string) ([]string, error) {
				tree++
				return []string{"sess-child", "sess-a"}, nil
			},
		})
		for _, query := range []string{"", "?with_children=true"} {
			response := performRequest(
				t, fixture.Engine, http.MethodDelete, "/workspaces/ws-workspace/sessions/sess-a"+query, nil,
			)
			if response.Code != http.StatusNoContent {
				t.Fatalf("delete%s status = %d body = %s", query, response.Code, response.Body.String())
			}
		}
		if single != 1 || tree != 1 {
			t.Fatalf("delete calls single=%d tree=%d, want one of each", single, tree)
		}
	})
}

func TestBaseHandlersSessionEndpoints(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		workspaceID string
		profileID   string
		wantStatus  int
	}{
		{"Should read retained Global history", "", store.DefaultProfileID, http.StatusOK},
		{"Should refuse project history on the Global route", "ws-project", store.DefaultProfileID, http.StatusNotFound},
		{"Should refuse another profile on the Global route", "", "profile-other", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, endpoint := range []struct {
				path string
				body string
			}{
				{"transcript?limit=2", `"max_sequence":12`},
				{"status", `"session_id":"sess-global"`},
				{"events?limit=2", `"id":"ev-global"`},
				{"history?limit=2", `"id":"ev-global"`},
				{"stream?frames=raw&limit=2", `"id":"ev-global"`},
			} {
				t.Run("Should authorize "+endpoint.path, func(t *testing.T) {
					t.Parallel()
					var reads atomic.Int32
					event := store.SessionEvent{
						ID: "ev-global", SessionID: "sess-global", Sequence: 12,
						Type: session.EventTypeSessionStopped,
					}
					manager := &testutil.StubSessionManager{
						StatusFn: func(_ context.Context, id string) (*session.Info, error) {
							info := testutil.NewSessionInfo(id)
							info.WorkspaceID, info.ProfileID, info.State = tc.workspaceID, tc.profileID, session.StateStopped
							return info, nil
						},
						TranscriptPageFn: func(_ context.Context, id string, query transcript.PageQuery) (transcript.Page, error) {
							reads.Add(1)
							if id != "sess-global" || query.Limit != 2 {
								t.Fatalf("transcript request = %s %+v", id, query)
							}
							return transcript.Page{Generation: 7, MaxSequence: 12}, nil
						},
						EventsFn: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
							reads.Add(1)
							return []store.SessionEvent{event}, nil
						},
						HistoryFn: func(context.Context, string, store.EventQuery) ([]store.TurnHistory, error) {
							reads.Add(1)
							return []store.TurnHistory{
								{TurnID: "turn-global", Events: []store.SessionEvent{event}},
							}, nil
						},
					}
					fixture := newHandlerFixture(
						t,
						manager,
						testutil.StubObserver{},
						testutil.StubWorkspaceService{},
					)
					fixture.Handlers.SessionHealth = sessionHealthReaderFunc(
						func(context.Context, string) (heartbeat.SessionHealth, error) {
							reads.Add(1)
							return heartbeat.SessionHealth{
								SessionID: "sess-global", WorkspaceID: tc.workspaceID,
								State: heartbeat.SessionHealthStateStopped, Health: heartbeat.SessionHealthDead,
							}, nil
						},
					)
					statusSpy := &heartbeatStatusSpy{
						err: errors.New("project Heartbeat must not run for Global history"),
					}
					fixture.Handlers.HeartbeatStatus = statusSpy
					response := performRequest(
						t,
						fixture.Engine,
						http.MethodGet,
						"/sessions/sess-global/"+endpoint.path,
						nil,
					)
					if response.Code != tc.wantStatus {
						t.Fatalf(
							"Global %s = %d %s, want %d",
							endpoint.path,
							response.Code,
							response.Body,
							tc.wantStatus,
						)
					}
					if statusSpy.calls != 0 || strings.Contains(response.Body.String(), "wake_state") {
						t.Fatalf(
							"Global read attempted project wake enrichment: calls=%d body=%s",
							statusSpy.calls,
							response.Body,
						)
					}
					if tc.wantStatus == http.StatusOK {
						if reads.Load() == 0 || !strings.Contains(response.Body.String(), endpoint.body) {
							t.Fatalf("Global read = %d reader calls, body=%s", reads.Load(), response.Body)
						}
					} else if reads.Load() != 0 || !strings.Contains(response.Body.String(), "not found") {
						t.Fatalf("unauthorized read = %d reader calls, body=%s", reads.Load(), response.Body)
					}
				})
			}
		})
	}

	now := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	var createCalled atomic.Bool
	var attachCalls atomic.Int32
	var archiveWithStopCalls atomic.Int32
	var attachResult store.SessionAttach
	var attachTTL time.Duration
	var repairSeen session.RepairOpts
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			defaultSession := testutil.NewSessionInfo("sess-a")
			defaultSession.ProfileID = store.DefaultProfileID
			marketingSession := testutil.NewSessionInfo("sess-marketing")
			marketingSession.ProfileID = "profile-marketing"
			return []*session.Info{defaultSession, marketingSession}, nil
		},
		CreateAcceptedFn: func(_ context.Context, acceptedOptsInput *session.CreateAcceptedOpts) (*session.Info, error) {
			acceptedOpts := *acceptedOptsInput

			createCalled.Store(true)
			opts := acceptedOpts.Session
			if opts.AgentName != "coder" ||
				opts.Name != "investigation" ||
				opts.Workspace != "alpha" ||
				opts.Type != session.SessionTypeUser {
				t.Fatalf("CreateAccepted opts = %#v", opts)
			}
			created := testutil.NewSessionInfo("sess-created")
			created.AgentName = opts.AgentName
			created.ProfileID = opts.ProfileID
			created.State = session.StateActive
			created.RuntimeStatus = session.RuntimeStatusUnbound
			return created, nil
		},
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id == "missing" {
				return nil, session.ErrSessionNotFound
			}
			info := testutil.NewSessionInfo(id)
			info.CreatedAt = now
			info.UpdatedAt = now
			info.TranscriptEpoch = 1
			info.ProfileID = store.DefaultProfileID
			if id == "sess-marketing" {
				info.ProfileID = "profile-marketing"
			}
			if attachResult.SessionID == id {
				info.AttachedTo = attachResult.AttachedTo
				info.AttachExpiresAt = &attachResult.AttachExpiresAt
				info.UpdatedAt = attachResult.AttachedAt
			}
			return info, nil
		},
		DeleteFn: func(_ context.Context, id string) error {
			if id != "sess-a" {
				t.Fatalf("Delete id = %q, want sess-a", id)
			}
			return nil
		},
		StopFn: func(_ context.Context, id string) error {
			if id != "sess-a" {
				t.Fatalf("Stop id = %q, want sess-a", id)
			}
			return nil
		},
		ArchiveFn: func(_ context.Context, workspaceID string, id string) (*session.Info, error) {
			if workspaceID != "ws-workspace" || id != "sess-a" {
				t.Fatalf("Archive target = %q/%q, want ws-workspace/sess-a", workspaceID, id)
			}
			info := testutil.NewSessionInfo(id)
			info.ProfileID = store.DefaultProfileID
			info.State = session.StateStopped
			archivedAt := now.Add(time.Minute)
			info.ArchivedAt = &archivedAt
			return info, nil
		},
		ArchiveWithStopFn: func(_ context.Context, workspaceID string, id string) (*session.Info, error) {
			archiveWithStopCalls.Add(1)
			if workspaceID != "ws-workspace" || id != "sess-a" {
				t.Fatalf("ArchiveWithStop target = %q/%q, want ws-workspace/sess-a", workspaceID, id)
			}
			info := testutil.NewSessionInfo(id)
			info.ProfileID = store.DefaultProfileID
			info.State = session.StateStopped
			archivedAt := now.Add(time.Minute)
			info.ArchivedAt = &archivedAt
			return info, nil
		},
		UnarchiveFn: func(_ context.Context, workspaceID string, id string) (*session.Info, error) {
			if workspaceID != "ws-workspace" || id != "sess-a" {
				t.Fatalf("Unarchive target = %q/%q, want ws-workspace/sess-a", workspaceID, id)
			}
			info := testutil.NewSessionInfo(id)
			info.ProfileID = store.DefaultProfileID
			info.State = session.StateStopped
			return info, nil
		},
		AttachSessionFn: func(_ context.Context, req store.SessionAttachRequest) (store.SessionAttach, error) {
			attachCalls.Add(1)
			attachTTL = req.TTL
			if req.SessionID != "sess-a" {
				t.Fatalf("AttachSession() session id = %q, want sess-a", req.SessionID)
			}
			attachResult = store.SessionAttach{
				SessionID:       req.SessionID,
				AttachedTo:      req.AttachedTo,
				AttachedAt:      req.Now,
				AttachExpiresAt: req.Now.Add(req.TTL),
			}
			return attachResult, nil
		},
		RepairFn: func(_ context.Context, opts session.RepairOpts) (*session.RepairResult, error) {
			repairSeen = opts
			return &session.RepairResult{
				SessionID: opts.SessionID,
				Actions: []session.RepairAction{{
					Code:      session.RepairActionAppendTerminalError,
					TurnID:    "turn-1",
					Persisted: !opts.DryRun,
				}},
				Persisted: !opts.DryRun,
			}, nil
		},
		EventsFn: func(_ context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error) {
			if id != "sess-a" || query.Limit != 10 || query.AfterSequence != 5 {
				t.Fatalf("Events call = %q %#v", id, query)
			}
			return []store.SessionEvent{{
				ID:        "ev-1",
				SessionID: id,
				Sequence:  6,
				TurnID:    "turn-1",
				Type:      "agent_message",
				AgentName: "coder",
				Content:   `{"text":"hello"}`,
				Timestamp: now,
			}}, nil
		},
		HistoryFn: func(_ context.Context, id string, _ store.EventQuery) ([]store.TurnHistory, error) {
			return []store.TurnHistory{{
				TurnID: "turn-1",
				Events: []store.SessionEvent{{
					ID:        "ev-1",
					SessionID: id,
					Sequence:  1,
					TurnID:    "turn-1",
					Type:      "agent_message",
					AgentName: "coder",
					Content:   `{"text":"hello"}`,
					Timestamp: now,
				}},
			}}, nil
		},
		TranscriptPageFn: func(_ context.Context, id string, query transcript.PageQuery) (transcript.Page, error) {
			if id != "sess-a" || query.Limit != 2 || query.BeforeSequence != 9 {
				t.Fatalf("TranscriptPage() call = %q %#v, want bounded backward page", id, query)
			}
			return transcript.Page{Epoch: 1, Entries: []transcript.Entry{{
				StartSequence: 1,
				Sequence:      1,
				Message: transcript.UIMessage{
					ID:   "msg-1",
					Role: transcript.UIRoleUser,
					Parts: []transcript.UIMessagePart{{
						Type:  "text",
						Text:  "hello",
						State: "done",
					}},
				},
			}}, Generation: 4, MaxSequence: 12, HasOlder: true, NextBeforeSequence: 1}, nil
		},
	}

	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
		GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
			if ref != "ws-workspace" {
				t.Fatalf("workspace Get ref = %q, want ws-workspace", ref)
			}
			return workspacepkg.Workspace{ID: "ws-workspace", Name: "Primary workspace"}, nil
		},
	})
	fixture.Handlers.Profiles = sessionProfileServiceStub{}

	t.Run("Should list sessions", func(t *testing.T) {
		listResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions?all_workspaces=true&all_profiles=true",
			nil,
		)
		if listResp.Code != http.StatusOK {
			t.Fatalf(
				"list status = %d, want %d; body=%s",
				listResp.Code,
				http.StatusOK,
				listResp.Body.String(),
			)
		}
		var payload contract.SessionsResponse
		if err := json.Unmarshal(listResp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(list sessions) error = %v", err)
		}
		if len(payload.Sessions) != 2 {
			t.Fatalf("list sessions count = %d, want 2", len(payload.Sessions))
		}
		marketingIndex := slices.IndexFunc(payload.Sessions, func(session contract.SessionPayload) bool {
			return session.ProfileID == "profile-marketing"
		})
		if marketingIndex < 0 {
			t.Fatalf("list sessions = %#v, want marketing owner", payload.Sessions)
		}
		marketing := payload.Sessions[marketingIndex]
		if marketing.ProfileID != "profile-marketing" ||
			marketing.ProfileName != "marketing" ||
			marketing.ProfileColor != "#E8572A" ||
			marketing.ProfileEmoji != "📣" ||
			!marketing.ProfileArchived {
			t.Fatalf("marketing session owner = %#v, want archived marketing identity", marketing)
		}
	})

	t.Run("Should create sessions", func(t *testing.T) {
		createResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/sessions",
			[]byte(`{
				"agent_name":"coder",
				"name":"investigation",
				"workspace":"alpha"
			}`),
		)
		if createResp.Code != http.StatusCreated || !createCalled.Load() {
			t.Fatalf("create status = %d, called=%v", createResp.Code, createCalled.Load())
		}
		var payload contract.SessionResponse
		if err := json.Unmarshal(createResp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(create response) error = %v", err)
		}
		if payload.Session.Runtime.Status != session.RuntimeStatusUnbound ||
			payload.Session.Runtime.Effective != nil {
			t.Fatalf(
				"created session runtime = %#v, want unbound without an effective selection",
				payload.Session.Runtime,
			)
		}
		if payload.Session.State != session.StateActive {
			t.Fatalf("created session state = %q, want %q", payload.Session.State, session.StateActive)
		}
		if payload.Session.ProfileID != store.DefaultProfileID || payload.Session.ProfileName != "default" {
			t.Fatalf(
				"created session profile owner = %q/%q, want %q/default",
				payload.Session.ProfileID,
				payload.Session.ProfileName,
				store.DefaultProfileID,
			)
		}
	})

	t.Run("Should reject a parent session owned by another profile", func(t *testing.T) {
		createCalled.Store(false)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/sessions?profile=marketing",
			[]byte(`{"agent_name":"coder","workspace":"alpha","parent_session_id":"sess-a"}`),
		)
		if response.Code != http.StatusNotFound {
			t.Fatalf(
				"cross-profile parent status = %d, want %d; body=%s",
				response.Code,
				http.StatusNotFound,
				response.Body.String(),
			)
		}
		if createCalled.Load() {
			t.Fatal("CreateAccepted() called for a cross-profile parent")
		}
	})

	t.Run("Should reject legacy runtime and prompt fields at session creation", func(t *testing.T) {
		tests := []struct {
			field string
			value string
		}{
			{field: "provider", value: `"codex"`},
			{field: "model", value: `"gpt-5.6"`},
			{field: "reasoning_effort", value: `"high"`},
			{field: "speed", value: `"fast"`},
			{field: "prompt", value: `"legacy"`},
		}
		for _, tt := range tests {
			t.Run("Should reject retired "+tt.field+" field", func(t *testing.T) {
				createCalled.Store(false)
				body := []byte(`{"agent_name":"coder","workspace":"alpha","` + tt.field + `":` + tt.value + `}`)
				createResp := performRequest(t, fixture.Engine, http.MethodPost, "/sessions", body)
				if createResp.Code != http.StatusBadRequest {
					t.Fatalf(
						"create status = %d, want %d; body=%s",
						createResp.Code,
						http.StatusBadRequest,
						createResp.Body.String(),
					)
				}
				if !strings.Contains(createResp.Body.String(), "unknown_field") ||
					!strings.Contains(createResp.Body.String(), tt.field) {
					t.Fatalf(
						"create error body = %s, want normalized unknown_field naming %q",
						createResp.Body.String(),
						tt.field,
					)
				}
				if createCalled.Load() {
					t.Fatal("CreateAccepted() called for a request with deleted fields")
				}
			})
		}
	})

	t.Run(
		"Should reject session creation without durable acceptance and never call synchronous create",
		func(t *testing.T) {
			fixture.Handlers.SessionAcceptance = nil
			createCalled.Store(false)
			resp := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/sessions",
				[]byte(`{"agent_name":"coder","workspace":"alpha"}`),
			)
			fixture.Handlers.SessionAcceptance = manager
			if resp.Code != http.StatusServiceUnavailable {
				t.Fatalf(
					"create status = %d, want %d; body=%s",
					resp.Code,
					http.StatusServiceUnavailable,
					resp.Body.String(),
				)
			}
			if createCalled.Load() {
				t.Fatal("synchronous Create() called when durable acceptance was unavailable")
			}
		},
	)

	t.Run("Should get session details", func(t *testing.T) {
		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/ws-workspace/sessions/sess-a", nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("get status = %d, want %d", getResp.Code, http.StatusOK)
		}
	})

	t.Run("Should scope workspace session details by profile", func(t *testing.T) {
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		foreignResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-marketing",
			nil,
		)
		assertAPIErrorResponse(t, foreignResp, http.StatusNotFound, "workspace-scoped resource not found")

		aggregateResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-marketing?all_profiles=true",
			nil,
		)
		if aggregateResp.Code != http.StatusOK {
			t.Fatalf(
				"aggregate get status = %d, want %d; body=%s",
				aggregateResp.Code,
				http.StatusOK,
				aggregateResp.Body.String(),
			)
		}
	})

	t.Run("Should return only the minimal session owner projection", func(t *testing.T) {
		ownerResp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/sess-a/owner", nil)
		if ownerResp.Code != http.StatusOK {
			t.Fatalf("owner status = %d, want %d; body=%s", ownerResp.Code, http.StatusOK, ownerResp.Body.String())
		}

		var fields map[string]json.RawMessage
		if err := json.Unmarshal(ownerResp.Body.Bytes(), &fields); err != nil {
			t.Fatalf("json.Unmarshal(owner fields) error = %v", err)
		}
		if len(fields) != 3 || fields["session_id"] == nil || fields["workspace_id"] == nil ||
			fields["workspace_name"] == nil {
			t.Fatalf("owner fields = %v, want exactly session_id workspace_id workspace_name", fields)
		}

		var owner contract.SessionOwner
		if err := json.Unmarshal(ownerResp.Body.Bytes(), &owner); err != nil {
			t.Fatalf("json.Unmarshal(owner) error = %v", err)
		}
		want := contract.SessionOwner{
			SessionID:     "sess-a",
			WorkspaceID:   "ws-workspace",
			WorkspaceName: "Primary workspace",
		}
		if owner != want {
			t.Fatalf("owner = %#v, want %#v", owner, want)
		}
	})

	t.Run("Should return not found for a missing session owner", func(t *testing.T) {
		ownerResp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/missing/owner", nil)
		assertAPIErrorResponse(t, ownerResp, http.StatusNotFound, "session not found")
	})

	t.Run("Should identify missing and out-of-scope sessions on operator reads", func(t *testing.T) {
		for _, route := range []struct{ method, path, body string }{
			{http.MethodGet, "/sessions/missing?all_profiles=true", ""},
			{http.MethodGet, "/sessions/missing/owner", ""},
			{http.MethodGet, "/sessions/sess-marketing?profile=default", ""},
			{http.MethodGet, "/workspaces/ws-workspace/sessions/missing", ""},
			{http.MethodGet, "/workspaces/ws-workspace/sessions/missing/transcript", ""},
			{http.MethodPost, "/workspaces/ws-workspace/sessions/missing/presence", `{"visible":true}`},
		} {
			t.Run("Should return session_not_found for "+route.method+" "+route.path, func(t *testing.T) {
				response := performRequest(t, fixture.Engine, route.method, route.path, []byte(route.body))
				var payload contract.ErrorPayload
				testutil.DecodeJSONResponse(t, response, &payload)
				if response.Code != http.StatusNotFound || payload.Code != "session_not_found" {
					t.Fatalf("response = %d %s, want 404 session_not_found", response.Code, response.Body)
				}
			})
		}
	})

	t.Run("Should delete sessions", func(t *testing.T) {
		deleteResp := performRequest(
			t,
			fixture.Engine,
			http.MethodDelete,
			"/workspaces/ws-workspace/sessions/sess-a",
			nil,
		)
		if deleteResp.Code != http.StatusNoContent {
			t.Fatalf("delete status = %d, want %d", deleteResp.Code, http.StatusNoContent)
		}
		if got := deleteResp.Body.String(); got != "" {
			t.Fatalf("delete body = %q, want empty", got)
		}
	})

	t.Run("Should reject a stop without a wait choice", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/stop",
			nil,
		)
		assertAPIErrorResponse(t, response, http.StatusBadRequest, "set wait to true or false")
	})

	t.Run("Should distinguish stop acceptance from verified and unverified outcomes", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name            string
			body            string
			state           session.State
			resuming        bool
			outcome         session.StopOutcome
			err             error
			status          int
			wantState       session.State
			requests, waits int
			wantCancels     int
			treeTarget      string
			attention       string
		}{
			{
				name:       "also stop descendants",
				body:       `{"wait":false,"include_children":true}`,
				state:      session.StateActive,
				status:     http.StatusAccepted,
				wantState:  session.StateStopping,
				requests:   1,
				treeTarget: "ws-workspace/sess-a",
			},
			{
				name:        "stop descendants of a stopped parent",
				body:        `{"wait":false,"include_children":true}`,
				state:       session.StateStopped,
				status:      http.StatusOK,
				wantState:   session.StateStopped,
				wantCancels: 1,
				treeTarget:  "ws-workspace/sess-a",
			},
			{name: "accept without waiting", body: `{"wait":false}`, state: session.StateActive,
				status: http.StatusAccepted, wantState: session.StateStopping, requests: 1},
			{name: "return verified escalation", body: `{"wait":true}`, state: session.StateActive,
				outcome: session.StopOutcome{
					FinalState: session.StateStopped,
					Verified:   true,
					Escalated:  true,
					Cause:      session.CauseUserRequested,
					Phase:      session.StopPhaseKilled,
					Elapsed:    4200 * time.Millisecond,
				},
				status: http.StatusOK, wantState: session.StateStopped, requests: 1, waits: 1},
			{name: "retain stopping when verification fails", body: `{"wait":true}`, state: session.StateActive,
				outcome: session.StopOutcome{FinalState: session.StateStopping, Escalated: true,
					Cause: session.CauseUserRequested, Phase: session.StopPhaseKilled},
				err: session.ErrStopVerificationFailed, status: http.StatusOK, wantState: session.StateStopping,
				requests: 1, waits: 1, attention: "stop_verification_failed"},
			{name: "avoid restarting an already completed stop", body: `{"wait":true}`, state: session.StateStopped,
				status: http.StatusOK, wantState: session.StateStopped, wantCancels: 1},
			{
				name:     "stop a stopped session whose quota reopen resume is active",
				body:     `{"wait":true}`,
				state:    session.StateStopped,
				resuming: true,
				outcome: session.StopOutcome{
					FinalState: session.StateStopped,
					Verified:   true,
					Cause:      session.CauseUserRequested,
					Phase:      session.StopPhaseCooperative,
					Elapsed:    200 * time.Millisecond,
				},
				status:      http.StatusOK,
				wantState:   session.StateStopped,
				requests:    1,
				waits:       1,
				wantCancels: 1,
			},
			{name: "reject null wait", body: `{"wait":null}`, state: session.StateActive,
				status: http.StatusBadRequest},
			{name: "reject invalid wait type", body: `{"wait":"yes"}`, state: session.StateActive,
				status: http.StatusBadRequest},
			{name: "retain operational wait errors", body: `{"wait":true}`, state: session.StateActive,
				err: errors.New("catalog unavailable"), status: http.StatusInternalServerError, requests: 1, waits: 1},
		}
		for _, tt := range tests {
			t.Run("Should "+tt.name, func(t *testing.T) {
				t.Parallel()
				requests, waits, cancels := 0, 0, 0
				base := &testutil.StubSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						info := testutil.NewSessionInfo(id)
						info.State = tt.state
						return info, nil
					},
				}
				fixture := newHandlerFixture(
					t,
					base,
					testutil.StubObserver{},
					testutil.StubWorkspaceService{},
				)
				fixture.Handlers.Sessions = &sessionStopManagerStub{StubSessionManager: *base,
					request: func(_ context.Context, id string, cause session.StopCause) error {
						requests++
						if id != "sess-a" || cause != session.CauseUserRequested {
							t.Fatalf("stop request = %s/%v", id, cause)
						}
						return nil
					},
					await: func(_ context.Context, id string) (session.StopOutcome, error) {
						waits++
						if id != "sess-a" {
							t.Fatalf("stop wait = %s", id)
						}
						return tt.outcome, tt.err
					},
					cancelStoppedQuota: func(_ context.Context, id string) error {
						cancels++
						if id != "sess-a" {
							t.Fatalf("cancel stopped quota wait = %s", id)
						}
						return nil
					},
					hasActiveResumeOrLive: func(id string) bool {
						return tt.resuming && id == "sess-a"
					},
				}
				response := performRequest(t, fixture.Engine, http.MethodPost,
					"/workspaces/ws-workspace/sessions/sess-a/stop", []byte(tt.body))
				if response.Code != tt.status {
					t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
				}
				if got := fixture.Handlers.Sessions.(*sessionStopManagerStub).treeTarget; got != tt.treeTarget {
					t.Fatalf("tree target=%q, want %q", got, tt.treeTarget)
				}
				if requests != tt.requests || waits != tt.waits || cancels != tt.wantCancels {
					t.Fatalf("stop calls = req:%d wait:%d cancel:%d, want %d/%d/%d",
						requests, waits, cancels, tt.requests, tt.waits, tt.wantCancels)
				}
				if tt.status >= 400 {
					return
				}
				var payload contract.SessionStopPayload
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if payload.State != tt.wantState || payload.Verified != (tt.wantState == session.StateStopped) ||
					payload.Attention != tt.attention || payload.SessionID != "sess-a" {
					t.Fatalf("stop payload = %#v", payload)
				}
				if tt.waits == 1 && (payload.Escalated != tt.outcome.Escalated || payload.Phase != tt.outcome.Phase ||
					payload.StoppedAfter != tt.outcome.Elapsed.String() || payload.StopCause != "user_requested") {
					t.Fatalf("stop outcome projection = %#v", payload)
				}
			})
		}
	})

	t.Run("Should archive and restore stopped sessions", func(t *testing.T) {
		archiveResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/archive",
			nil,
		)
		if archiveResp.Code != http.StatusOK {
			t.Fatalf("archive status = %d body=%s, want %d", archiveResp.Code, archiveResp.Body.String(), http.StatusOK)
		}
		var archived contract.SessionResponse
		if err := json.Unmarshal(archiveResp.Body.Bytes(), &archived); err != nil {
			t.Fatalf("json.Unmarshal(archive response) error = %v", err)
		}
		if archived.Session.ArchivedAt == nil || archived.Session.State != session.StateStopped {
			t.Fatalf("archive response = %#v, want archived stopped session", archived.Session)
		}

		unarchiveResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/unarchive",
			nil,
		)
		if unarchiveResp.Code != http.StatusOK {
			t.Fatalf(
				"unarchive status = %d body=%s, want %d",
				unarchiveResp.Code,
				unarchiveResp.Body.String(),
				http.StatusOK,
			)
		}
		var restored contract.SessionResponse
		if err := json.Unmarshal(unarchiveResp.Body.Bytes(), &restored); err != nil {
			t.Fatalf("json.Unmarshal(unarchive response) error = %v", err)
		}
		if restored.Session.ArchivedAt != nil {
			t.Fatalf("unarchive response = %#v, want archive marker cleared", restored.Session)
		}
		if got := archiveWithStopCalls.Load(); got != 0 {
			t.Fatalf("archive without stop opt-in used ArchiveWithStop %d times, want 0", got)
		}
	})

	t.Run("Should stop and archive a live session when the archive request opts in", func(t *testing.T) {
		before := archiveWithStopCalls.Load()
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/archive?stop=true",
			nil,
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("archive(stop) status = %d body=%s, want %d", resp.Code, resp.Body.String(), http.StatusOK)
		}
		var archived contract.SessionResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &archived); err != nil {
			t.Fatalf("json.Unmarshal(archive stop response) error = %v", err)
		}
		if archiveWithStopCalls.Load() != before+1 || archived.Session.ArchivedAt == nil ||
			archived.Session.State != session.StateStopped {
			t.Fatalf(
				"archive(stop) = %#v, calls=%d, want one stopped archive",
				archived.Session,
				archiveWithStopCalls.Load(),
			)
		}
	})

	t.Run("Should move a session to Later and bring it back with its request fields", func(t *testing.T) {
		previous := fixture.Handlers.Sessions
		later := &laterHandlerSessionManager{StubSessionManager: *manager, now: now}
		fixture.Handlers.Sessions = later
		defer func() { fixture.Handlers.Sessions = previous }()
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/later",
			[]byte(`{"reason":"after billing","return_at":"2026-11-03T09:00:00Z"}`),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("later status = %d body=%s, want %d", resp.Code, resp.Body.String(), http.StatusOK)
		}
		var parked contract.SessionResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &parked); err != nil {
			t.Fatalf("json.Unmarshal(later response) error = %v", err)
		}
		if parked.Session.Later == nil || parked.Session.Later.Reason != "after billing" ||
			parked.Session.Later.ReturnAt == nil ||
			!parked.Session.Later.ReturnAt.Equal(time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)) {
			t.Fatalf("later response = %#v, want reason and return time", parked.Session.Later)
		}
		invalid := performRequest(
			t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/later",
			[]byte(`{"reason":"invalid"}`),
		)
		if invalid.Code != http.StatusBadRequest || !strings.Contains(invalid.Body.String(), "session_later_invalid") {
			t.Fatalf("later(invalid) = %d %s, want 400 session_later_invalid", invalid.Code, invalid.Body.String())
		}
		refused := performRequest(
			t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/later",
			[]byte(`{"reason":"subagent"}`),
		)
		if refused.Code != http.StatusConflict ||
			!strings.Contains(refused.Body.String(), "subagent_later_follows_parent") {
			t.Fatalf(
				"later(subagent) = %d %s, want 409 subagent_later_follows_parent",
				refused.Code,
				refused.Body.String(),
			)
		}
		main := performRequest(t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/later",
			[]byte(`{"reason":"instance"}`))
		if main.Code != http.StatusConflict || !strings.Contains(main.Body.String(), "session_later_instance_main") {
			t.Fatalf("Later(main) = %d %s", main.Code, main.Body.String())
		}
		for _, body := range [][]byte{nil, []byte(`{"with_children":true}`)} {
			back := performRequest(
				t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/resume-later", body,
			)
			if back.Code != http.StatusOK || strings.Contains(back.Body.String(), `"later"`) {
				t.Fatalf("resume-later(%s) = %d %s, want 200 without Later", body, back.Code, back.Body.String())
			}
		}
		if got := later.withChildren; len(got) != 2 || got[0] || !got[1] {
			t.Fatalf("resume-later with_children = %v, want [false true]", got)
		}
	})

	t.Run("Should pin and unpin a main and identify its successor after rotation", func(t *testing.T) {
		previous := fixture.Handlers.Sessions
		fixture.Handlers.Sessions = &laterHandlerSessionManager{StubSessionManager: *manager, now: now}
		defer func() { fixture.Handlers.Sessions = previous }()
		pinned := performRequest(
			t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-main/pin", nil,
		)
		var body contract.SessionResponse
		if pinned.Code != http.StatusOK || json.Unmarshal(pinned.Body.Bytes(), &body) != nil ||
			body.Session.PinnedAt == nil || !body.Session.PinnedAt.Equal(now) {
			t.Fatalf("pin = %d %s, want 200 with pinned_at", pinned.Code, pinned.Body.String())
		}
		unpinned := performRequest(
			t, fixture.Engine, http.MethodDelete, "/workspaces/ws-workspace/sessions/sess-main/pin", nil,
		)
		if unpinned.Code != http.StatusOK || strings.Contains(unpinned.Body.String(), `"pinned_at"`) {
			t.Fatalf("unpin = %d %s, want 200 without pinned_at", unpinned.Code, unpinned.Body.String())
		}
		child := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-child/pin",
			nil,
		)
		if child.Code != http.StatusConflict || !strings.Contains(child.Body.String(), "subagent_pin_follows_parent") {
			t.Fatalf("pin(child) = %d %s", child.Code, child.Body.String())
		}
		for _, method := range []string{http.MethodPost, http.MethodDelete} {
			stale := performRequest(t, fixture.Engine, method, "/workspaces/ws-workspace/sessions/sess-old/pin", nil)
			var payload contract.ErrorPayload
			decodeJSON(t, stale.Body.Bytes(), &payload)
			if stale.Code != http.StatusConflict || payload.Code != "session_superseded" ||
				payload.Details["current_main_session_id"] != "sess-main" {
				t.Fatalf("%s stale pin = %d %s", method, stale.Code, stale.Body.String())
			}
		}
	})

	t.Run("Should preview, acknowledge and report conflicts for each session in scope", func(t *testing.T) {
		previous := fixture.Handlers.Sessions
		batch := &batchSeenManager{StubSessionManager: *manager, now: now}
		fixture.Handlers.Sessions = batch
		defer func() { fixture.Handlers.Sessions = previous }()
		for _, input := range []string{`{}`, `{"session_ids":[]}`, `{"root_session_id":"sess-a","all_workspaces":true}`, `{"session_ids":[" "]}`} {
			response := performRequest(t, fixture.Engine, http.MethodPost, "/sessions/mark-seen", []byte(input))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("scope %s: %d %s", input, response.Code, response.Body)
			}
		}
		for _, dryRun := range []bool{true, false} {
			body := fmt.Sprintf(`{"all_workspaces":true,"acknowledge_blockers":true,"dry_run":%t}`, dryRun)
			response := performRequest(t, fixture.Engine, http.MethodPost, "/sessions/mark-seen", []byte(body))
			var result contract.SessionMarkSeenBatchResponse
			decodeJSON(t, response.Body.Bytes(), &result)
			if response.Code != http.StatusOK || result.DryRun != dryRun || result.Matched != 3 || result.Marked != 1 ||
				result.Acknowledged != 1 || result.Skipped != 1 || result.Unchanged != 1 || result.SkipCounts["attention_changed"] != 1 ||
				len(
					result.Failures,
				) != 1 || result.Failures[0].SessionID != "changed" || (batch.writes == 0) != dryRun {
				t.Fatalf("preview %t: %d %s writes %d", dryRun, response.Code, response.Body, batch.writes)
			}
		}
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/mark-seen",
			[]byte(`{"acknowledge_blockers":true}`),
		)
		if response.Code != http.StatusOK || batch.writes != 2 {
			t.Fatalf("single opt-in: %d %s writes %d", response.Code, response.Body, batch.writes)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var markErrs []error
		batch.onMark = func(ctx context.Context) {
			cancel()
			markErrs = append(markErrs, ctx.Err())
		}
		fixture.Engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(
			ctx, http.MethodPost, "/sessions/mark-seen",
			strings.NewReader(`{"all_workspaces":true,"acknowledge_blockers":true}`),
		))
		if len(markErrs) == 0 || errors.Join(markErrs...) != nil || batch.writes != 3 {
			t.Fatalf("disconnected batch marks = %v writes %d", markErrs, batch.writes)
		}
	})
	t.Run("Should mark Needs you as seen and refuse a session waiting on an answer", func(t *testing.T) {
		previous := fixture.Handlers.Sessions
		later := &laterHandlerSessionManager{StubSessionManager: *manager, now: now}
		fixture.Handlers.Sessions = later
		defer func() { fixture.Handlers.Sessions = previous }()
		seen := performRequest(
			t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/mark-seen", nil,
		)
		if seen.Code != http.StatusOK {
			t.Fatalf("mark-seen status = %d body=%s, want %d", seen.Code, seen.Body.String(), http.StatusOK)
		}
		var marked contract.SessionResponse
		if err := json.Unmarshal(seen.Body.Bytes(), &marked); err != nil {
			t.Fatalf("json.Unmarshal(mark-seen response) error = %v", err)
		}
		if marked.Session.Badge != session.BadgeStopped || marked.Session.AttentionDismissible {
			t.Fatalf("mark-seen session = %#v, want a stopped session with nothing left to dismiss", marked.Session)
		}
		if marked.Session.Failure == nil || marked.Session.Failure.Kind != store.FailureProcess {
			t.Fatalf("mark-seen failure = %#v, want the retained process failure", marked.Session.Failure)
		}
		later.seenRefusal = session.AttentionBlockerPendingClarify
		refused := performRequest(
			t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/mark-seen", nil,
		)
		if refused.Code != http.StatusConflict ||
			!strings.Contains(refused.Body.String(), "attention_requires_action") ||
			!strings.Contains(refused.Body.String(), "answer its question") {
			t.Fatalf("mark-seen(refused) = %d %s, want 409 attention_requires_action", refused.Code, refused.Body)
		}
		later.seenRefusal = session.AttentionBlockerNone
		later.seenErr = fmt.Errorf("%w: sess-a", session.ErrAttentionChanged)
		changed := performRequest(
			t, fixture.Engine, http.MethodPost, "/workspaces/ws-workspace/sessions/sess-a/mark-seen", nil,
		)
		if changed.Code != http.StatusConflict || !strings.Contains(changed.Body.String(), "attention_changed") {
			t.Fatalf("mark-seen(changed) = %d %s, want 409 attention_changed", changed.Code, changed.Body)
		}
	})

	t.Run("Should attach sessions", func(t *testing.T) {
		attachResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/attach",
			nil,
		)
		if attachResp.Code != http.StatusOK {
			t.Fatalf("attach status = %d, want %d", attachResp.Code, http.StatusOK)
		}
		var payload contract.SessionAttachResponse
		if err := json.Unmarshal(attachResp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(attach response) error = %v", err)
		}
		if payload.Attach.SessionID != "sess-a" {
			t.Fatalf("attach session id = %q, want %q", payload.Attach.SessionID, "sess-a")
		}
		if payload.Attach.AttachedAt.IsZero() {
			t.Fatal("attach attached_at = zero, want populated timestamp")
		}
		if !payload.Attach.AttachExpiresAt.After(payload.Attach.AttachedAt) {
			t.Fatalf(
				"attach expires_at = %v, attached_at = %v; want expires after attached",
				payload.Attach.AttachExpiresAt,
				payload.Attach.AttachedAt,
			)
		}
		wantTTL := time.Duration(contract.SessionAttachDefaultTTLSeconds) * time.Second
		if got := payload.Attach.AttachExpiresAt.Sub(payload.Attach.AttachedAt); got != wantTTL {
			t.Fatalf("attach lease duration = %v, want %v", got, wantTTL)
		}
		if attachTTL != wantTTL {
			t.Fatalf("AttachSession() TTL = %v, want %v", attachTTL, wantTTL)
		}
		if payload.Session.ID != "sess-a" {
			t.Fatalf("session id = %q, want %q", payload.Session.ID, "sess-a")
		}
		if payload.Session.AttachedTo != payload.Attach.AttachedTo {
			t.Fatalf(
				"session attached_to = %q, attach attached_to = %q; want match",
				payload.Session.AttachedTo,
				payload.Attach.AttachedTo,
			)
		}
		if payload.Session.AttachExpiresAt == nil ||
			!payload.Session.AttachExpiresAt.Equal(payload.Attach.AttachExpiresAt) {
			t.Fatalf(
				"session attach_expires_at = %#v, attach attach_expires_at = %v; want match",
				payload.Session.AttachExpiresAt,
				payload.Attach.AttachExpiresAt,
			)
		}
		if payload.Session.Attachable {
			t.Fatal("session attachable = true after successful attach, want false")
		}
		if !payload.Session.UpdatedAt.Equal(payload.Attach.AttachedAt) {
			t.Fatalf(
				"session updated_at = %v, want attach time %v",
				payload.Session.UpdatedAt,
				payload.Attach.AttachedAt,
			)
		}
	})

	t.Run("Should normalize non-positive attach TTLs and accept the public maximum", func(t *testing.T) {
		testCases := []struct {
			name       string
			ttlSeconds int
			wantTTL    time.Duration
		}{
			{
				name:       "Should use the default for zero",
				ttlSeconds: 0,
				wantTTL:    time.Duration(contract.SessionAttachDefaultTTLSeconds) * time.Second,
			},
			{
				name:       "Should use the default for a negative value",
				ttlSeconds: -1,
				wantTTL:    time.Duration(contract.SessionAttachDefaultTTLSeconds) * time.Second,
			},
			{
				name:       "Should accept the public maximum",
				ttlSeconds: contract.SessionAttachMaxTTLSeconds,
				wantTTL:    time.Duration(contract.SessionAttachMaxTTLSeconds) * time.Second,
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				body, err := json.Marshal(contract.AttachSessionRequest{TTLSeconds: testCase.ttlSeconds})
				if err != nil {
					t.Fatalf("json.Marshal(attach request) error = %v", err)
				}
				resp := performRequest(
					t,
					fixture.Engine,
					http.MethodPost,
					"/workspaces/ws-workspace/sessions/sess-a/attach",
					body,
				)
				if resp.Code != http.StatusOK {
					t.Fatalf("attach status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
				}
				var payload contract.SessionAttachResponse
				if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
					t.Fatalf("json.Unmarshal(attach response) error = %v", err)
				}
				if got := payload.Attach.AttachExpiresAt.Sub(payload.Attach.AttachedAt); got != testCase.wantTTL {
					t.Fatalf("attach lease duration = %v, want %v", got, testCase.wantTTL)
				}
				if attachTTL != testCase.wantTTL {
					t.Fatalf("AttachSession() TTL = %v, want %v", attachTTL, testCase.wantTTL)
				}
			})
		}
	})

	t.Run("Should reject attach leases above the public maximum before the Manager CAS", func(t *testing.T) {
		testCases := []struct {
			name       string
			ttlSeconds int
		}{
			{name: "Should reject maximum plus one", ttlSeconds: contract.SessionAttachMaxTTLSeconds + 1},
			{name: "Should reject the largest integer", ttlSeconds: int(^uint(0) >> 1)},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				before := attachCalls.Load()
				body, err := json.Marshal(contract.AttachSessionRequest{TTLSeconds: testCase.ttlSeconds})
				if err != nil {
					t.Fatalf("json.Marshal(attach request) error = %v", err)
				}
				resp := performRequest(
					t,
					fixture.Engine,
					http.MethodPost,
					"/workspaces/ws-workspace/sessions/sess-a/attach",
					body,
				)
				if resp.Code != http.StatusBadRequest {
					t.Fatalf(
						"over-limit attach status = %d, want %d; body=%s",
						resp.Code,
						http.StatusBadRequest,
						resp.Body.String(),
					)
				}
				var payload contract.ErrorPayload
				if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
					t.Fatalf("json.Unmarshal(attach error) error = %v", err)
				}
				wantError := "attach ttl must be <= " +
					(time.Duration(contract.SessionAttachMaxTTLSeconds) * time.Second).String()
				if payload.Error != wantError {
					t.Fatalf("over-limit attach error = %q, want %q", payload.Error, wantError)
				}
				if attachCalls.Load() != before {
					t.Fatalf(
						"AttachSession() calls = %d after over-limit request, want %d",
						attachCalls.Load(),
						before,
					)
				}
			})
		}
	})

	t.Run("Should reject cross workspace attach before the Manager CAS", func(t *testing.T) {
		before := attachCalls.Load()
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-other/sessions/sess-a/attach",
			nil,
		)
		if resp.Code != http.StatusNotFound {
			t.Fatalf(
				"cross-workspace attach status = %d, want %d; body=%s",
				resp.Code,
				http.StatusNotFound,
				resp.Body.String(),
			)
		}
		if attachCalls.Load() != before {
			t.Fatalf("AttachSession() calls = %d after cross-workspace request, want %d", attachCalls.Load(), before)
		}
	})

	t.Run("Should repair sessions", func(t *testing.T) {
		repairResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/repair?dry_run=true&force=true",
			nil,
		)
		if repairResp.Code != http.StatusOK {
			t.Fatalf("repair status = %d, want %d", repairResp.Code, http.StatusOK)
		}
		if repairSeen.SessionID != "sess-a" || !repairSeen.DryRun || !repairSeen.Force {
			t.Fatalf("repair opts = %#v, want sess-a dry-run force", repairSeen)
		}
		var payload contract.SessionRepairResponse
		if err := json.Unmarshal(repairResp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(repair response) error = %v", err)
		}
		if payload.Repair.SessionID != "sess-a" {
			t.Fatalf("repair session id = %q, want sess-a", payload.Repair.SessionID)
		}
		if payload.Repair.Persisted {
			t.Fatalf("repair persisted = %v, want false for dry-run", payload.Repair.Persisted)
		}
		if got, want := len(payload.Repair.Actions), 1; got != want {
			t.Fatalf("repair actions len = %d, want %d", got, want)
		}
		action := payload.Repair.Actions[0]
		if got, want := action.Code, session.RepairActionAppendTerminalError; got != want {
			t.Fatalf("repair action code = %q, want %q", got, want)
		}
		if got, want := action.TurnID, "turn-1"; got != want {
			t.Fatalf("repair action turn id = %q, want %q", got, want)
		}
		if action.Persisted {
			t.Fatalf("repair action persisted = %v, want false for dry-run", action.Persisted)
		}
	})

	t.Run("Should reject conflicting repair query aliases", func(t *testing.T) {
		repairResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/repair?dry_run=true&dry-run=false",
			nil,
		)
		if repairResp.Code != http.StatusBadRequest {
			t.Fatalf("repair conflicting alias status = %d, want %d", repairResp.Code, http.StatusBadRequest)
		}
		if !strings.Contains(repairResp.Body.String(), "conflicting boolean query values for dry_run, dry-run") {
			t.Fatalf("repair conflicting alias body = %q, want conflict message", repairResp.Body.String())
		}
	})

	t.Run("Should return session events", func(t *testing.T) {
		eventsResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/events?limit=10&after_sequence=5",
			nil,
		)
		if eventsResp.Code != http.StatusOK {
			t.Fatalf("events status = %d, want %d", eventsResp.Code, http.StatusOK)
		}
	})

	// Invariant: missing project files cannot prevent reads of daemon-owned session history.
	t.Run("Should read retained history while the project folder is missing", func(t *testing.T) {
		missing := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceRootMissing
			},
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspacepkg.Workspace{ID: "ws-workspace", RootMissing: true}, nil
			},
		})
		response := performRequest(t, missing.Engine, http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/history", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("missing-root history = %d: %s", response.Code, response.Body)
		}
		var payload contract.SessionHistoryResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.History) != 1 || payload.History[0].TurnID != "turn-1" ||
			len(payload.History[0].Events) != 1 || payload.History[0].Events[0].ID != "ev-1" {
			t.Fatalf("retained history = %#v", payload.History)
		}
		// Recovery permits stopping existing work, but never starting new work.
		missing.Handlers.Sessions = &sessionStopManagerStub{StubSessionManager: *manager,
			request: func(context.Context, string, session.StopCause) error { return nil },
		}
		stop := performRequest(t, missing.Engine, http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/stop", []byte(`{"wait":false}`))
		if stop.Code != http.StatusAccepted {
			t.Fatalf("missing-root stop = %d: %s", stop.Code, stop.Body)
		}
		attach := performRequest(t, missing.Engine, http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-a/attach", nil)
		if attach.Code != core.StatusForWorkspaceError(workspacepkg.ErrWorkspaceRootMissing) {
			t.Fatalf("missing-root attach = %d: %s", attach.Code, attach.Body)
		}
	})

	t.Run("Should return session history", func(t *testing.T) {
		historyResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/history",
			nil,
		)
		if historyResp.Code != http.StatusOK {
			t.Fatalf("history status = %d, want %d", historyResp.Code, http.StatusOK)
		}
	})

	t.Run("Should return session transcript", func(t *testing.T) {
		transcriptResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/transcript?before_sequence=9&limit=2",
			nil,
		)
		if transcriptResp.Code != http.StatusOK {
			t.Fatalf("transcript status = %d, want %d", transcriptResp.Code, http.StatusOK)
		}
		var payload struct {
			Entries            []transcript.Entry `json:"entries"`
			Epoch              int64              `json:"epoch"`
			Generation         int64              `json:"generation"`
			MaxSequence        int64              `json:"max_sequence"`
			HasOlder           bool               `json:"has_older"`
			NextBeforeSequence int64              `json:"next_before_sequence"`
			Limit              int                `json:"limit"`
		}
		if err := json.Unmarshal(transcriptResp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(transcript response) error = %v", err)
		}
		if payload.Epoch != 1 || payload.Generation != 4 || payload.MaxSequence != 12 ||
			!payload.HasOlder || payload.NextBeforeSequence != 1 || payload.Limit != 2 ||
			len(payload.Entries) != 1 {
			t.Fatalf("transcript payload = %#v, want complete page envelope", payload)
		}
	})

	t.Run("Should reject forward cursors on the backward transcript page endpoint", func(t *testing.T) {
		transcriptResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/transcript?after_sequence=1",
			nil,
		)
		if transcriptResp.Code != http.StatusBadRequest {
			t.Fatalf("transcript status = %d, want %d", transcriptResp.Code, http.StatusBadRequest)
		}
		if !strings.Contains(transcriptResp.Body.String(), "after_sequence is not supported") {
			t.Fatalf("transcript body = %q, want hard-cut cursor error", transcriptResp.Body.String())
		}
	})

	t.Run("Should reject a transcript page outside the session workspace", func(t *testing.T) {
		transcriptResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-other/sessions/sess-a/transcript?before_sequence=9&limit=2",
			nil,
		)
		if transcriptResp.Code != http.StatusNotFound {
			t.Fatalf("foreign transcript status = %d, want %d", transcriptResp.Code, http.StatusNotFound)
		}
	})
}

// Invariant: a phone gets no bytes of inline tool images on any session read, and every other
// caller still gets them from the same shared entries and events.
func TestBaseHandlersSessionReadsOmitToolImagesForPhones(t *testing.T) {
	t.Parallel()

	const (
		imageBytes = "c2NyZWVuc2hvdC1ieXRlcw=="
		keptBlock  = `"media_type":"image/png"`
		rawOutput  = `[{"type":"text","text":"captured"},{"type":"image","source":` +
			`{"type":"base64","media_type":"image/png","data":"` + imageBytes + `"}}]`
	)
	entries := []transcript.Entry{{
		StartSequence: 4,
		Sequence:      6,
		Message: transcript.UIMessage{
			ID:   "turn-1",
			Role: transcript.UIRoleAssistant,
			Parts: []transcript.UIMessagePart{{
				Type:       "tool-Read",
				ToolCallID: "call-1",
				State:      "output-available",
				Output:     json.RawMessage(`{"type":"tool_result","raw":{"raw_output":` + rawOutput + `}}`),
			}},
		},
	}}
	events := []store.SessionEvent{{
		ID: "ev-6", SessionID: "sess-a", Sequence: 6, TurnID: "turn-1", Type: acp.EventTypeToolResult,
		Content: `{"schema":"` + transcript.CanonicalSchema + `","type":"tool_result","tool_call_id":"call-1",` +
			`"tool_name":"Read","tool_result":{"raw_output":` + rawOutput + `}}`,
	}}
	manager := &testutil.StubSessionManager{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			info := testutil.NewSessionInfo(id)
			info.State, info.TranscriptEpoch = session.StateStopped, 2
			return info, nil
		},
		EventsFn: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
			return events, nil
		},
		HistoryFn: func(context.Context, string, store.EventQuery) ([]store.TurnHistory, error) {
			return []store.TurnHistory{{TurnID: "turn-1", Events: events}}, nil
		},
		TranscriptPageFn: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
			return transcript.Page{Epoch: 2, Entries: entries, Generation: 4, MaxSequence: 6}, nil
		},
		TranscriptChangesFn: func(context.Context, string, transcript.ChangeQuery) (transcript.ChangePage, error) {
			return transcript.ChangePage{Epoch: 2, Entries: entries, Generation: 4, MaxSequence: 6, NextAfter: 6}, nil
		},
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
	desktop := testutil.RemoteRequestContext(t, remoteproto.ScopeSessions)
	phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)

	for _, tc := range []struct{ name, path, frame string }{
		{"Should filter the transcript page", "transcript?limit=20", `"entries":[`},
		{"Should filter the turn history", "history?limit=20", `"history":[`},
		{"Should filter the snapshot frame", "stream?limit=20", "event: transcript_snapshot"},
		{
			"Should filter the delta frame",
			"stream?limit=20&after_sequence=3&epoch=2&generation=4",
			"event: transcript_delta",
		},
		{"Should filter the raw frames", "stream?frames=raw&limit=20", "event: tool_result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			read := func(ctx context.Context) string {
				t.Helper()
				reply := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(reply, httptest.NewRequestWithContext(
					ctx, http.MethodGet, "/workspaces/ws-workspace/sessions/sess-a/"+tc.path, http.NoBody,
				))
				body := reply.Body.String()
				if reply.Code != http.StatusOK || !strings.Contains(body, tc.frame) {
					t.Fatalf("GET %s = %d %s, want %s", tc.path, reply.Code, body, tc.frame)
				}
				return body
			}
			local := read(t.Context())
			if !strings.Contains(local, imageBytes) {
				t.Fatalf("local read lost the image bytes: %s", local)
			}
			filtered := read(phone)
			if strings.Contains(filtered, imageBytes) {
				t.Fatalf("phone read holds the image bytes: %s", filtered)
			}
			for _, kept := range []string{keptBlock, `"type":"image"`, "captured"} {
				if !strings.Contains(filtered, kept) {
					t.Fatalf("phone read lost %s: %s", kept, filtered)
				}
			}
			if after := read(desktop); after != local {
				t.Fatalf("desktop read after the phone read = %s, want %s", after, local)
			}
			if !strings.HasPrefix(tc.path, "transcript") && !strings.HasPrefix(tc.path, "stream?limit") {
				return
			}
			// A caller that asks for references gets one address for each image, on a phone too.
			reference := fmt.Sprintf(`"tool_images":[{"mime":"image/png","digest":"%x","bytes":16}]`,
				sha256.Sum256([]byte("screenshot-bytes")))
			tc.path += "&tool_images=reference"
			for _, ctx := range []context.Context{t.Context(), phone} {
				body := read(ctx)
				if strings.Contains(body, imageBytes) || !strings.Contains(body, reference) ||
					!strings.Contains(body, "captured") {
					t.Fatalf("referenced read = %s, want %s and no image bytes", body, reference)
				}
			}
		})
	}

	for _, path := range []string{
		"transcript?tool_images=other",
		"stream?tool_images=other",
		"stream?frames=raw&limit=20&tool_images=reference",
	} {
		t.Run("Should refuse "+path, func(t *testing.T) {
			t.Parallel()
			reply := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(reply, httptest.NewRequestWithContext(
				t.Context(), http.MethodGet, "/workspaces/ws-workspace/sessions/sess-a/"+path, http.NoBody,
			))
			if reply.Code != http.StatusBadRequest || !strings.Contains(reply.Body.String(), "tool_images") {
				t.Fatalf("GET %s = %d %s, want 400 for tool_images", path, reply.Code, reply.Body)
			}
		})
	}
}

// The routed session's profile is authoritative on every workspace session route (#1193).
func TestWorkspaceSessionRoutesFollowTheSessionProfile(t *testing.T) {
	t.Parallel()

	const route = "/workspaces/ws-workspace/sessions/sess-marketing"
	const fenced = "workspace-scoped resource not found"
	type runtimeWrite struct {
		id       string
		revision int64
	}
	newFixture := func(t *testing.T) (handlerFixture, *[]runtimeWrite) {
		t.Helper()
		writes := &[]runtimeWrite{}
		infoFor := func(id string) *session.Info {
			info := testutil.NewSessionInfo(id)
			if id == "sess-marketing" {
				info.ProfileID = "profile-marketing"
			}
			return info
		}
		manager := &sessionCommandCatalogManagerStub{
			sessionID: "sess-marketing",

			StatusFn: func(_ context.Context, id string) (*session.Info, error) { return infoFor(id), nil },
			DerivePreviewFn: func(context.Context, string, string, string) (session.DerivePreview, error) {
				return session.DerivePreview{}, nil
			},
			AttachSessionFn: func(_ context.Context, req store.SessionAttachRequest) (store.SessionAttach, error) {
				return store.SessionAttach{SessionID: req.SessionID}, nil
			},
			SetRuntimeSelectionFn: func(
				_ context.Context, id string, _ session.RuntimeSelection, revision int64,
			) (*session.Info, error) {
				*writes = append(*writes, runtimeWrite{id: id, revision: revision})
				return infoFor(id), nil
			},
			ClearRuntimeSelectionFn: func(_ context.Context, id string, revision int64) (*session.Info, error) {
				*writes = append(*writes, runtimeWrite{id: id, revision: revision})
				return infoFor(id), nil
			},
			RenameFn: func(_ context.Context, _, id, _ string) (*session.Info, error) { return infoFor(id), nil },
			Attention: testutil.StubSessionAttention{
				WaitFn: func(context.Context, session.WaitRequest) (session.WaitOutcome, error) {
					return session.WaitOutcome{}, nil
				},
			},
		}
		fixture := newHandlerFixture(
			t,
			&manager.StubSessionManager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
					return workspacepkg.Workspace{ID: "ws-workspace", Name: "Primary workspace"}, nil
				},
			},
		)
		fixture.Engine.GET(
			"/workspaces/:workspace_id/sessions/:session_id/derive/preview",
			fixture.Handlers.PreviewSessionDerive,
		)
		fixture.Handlers.Sessions = manager
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		return fixture, writes
	}
	serve := func(t *testing.T, fixture handlerFixture, method, path string, agent bool) *httptest.ResponseRecorder {
		t.Helper()
		body := "{}"
		if strings.Contains(path, "/runtime") {
			body = `{"runtime":{"provider":"codex"},"expected_revision":0}`
			if method == http.MethodDelete {
				separator := "?"
				if strings.Contains(path, "?") {
					separator = "&"
				}
				path += separator + "expected_revision=0"
			}
		}
		if method == http.MethodPatch {
			body = `{"name":"renamed"}`
		}
		if strings.Contains(path, "/stop") {
			body = `{"wait":false}`
		}
		if strings.Contains(path, "/wait") {
			body = `{"timeout_ms":1,"until":["idle"]}`
		}
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if agent {
			// An agent session bound to the default profile.
			req.Header.Set(agentidentity.HeaderSessionID, "sess-caller")
			req.Header.Set(agentidentity.HeaderAgent, "coder")
		}
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, req)
		return response
	}
	// A write under the read-only aggregate lens answers the typed profile selection conflict.
	refusedAggregateWrite := func(t *testing.T, response *httptest.ResponseRecorder) {
		t.Helper()
		var payload struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(
			response.Body.Bytes(),
			&payload,
		); err != nil ||
			response.Code != http.StatusBadRequest ||
			payload.Error.Code != "profile_selection_conflict" ||
			payload.Error.Message != "all_profiles is only available for reads" {
			t.Fatalf("aggregate write = %d %s (%v), want the read-only lens refusal", response.Code, response.Body, err)
		}
	}
	passedFence := func(t *testing.T, label string, response *httptest.ResponseRecorder, want int) {
		t.Helper()
		if response.Code != want {
			t.Fatalf("%s = %d %s, want %d", label, response.Code, response.Body, want)
		}
	}

	for _, family := range []struct {
		method, path string
		write        bool
	}{
		{http.MethodGet, route + "/derive/preview", false},
		{http.MethodGet, route + "/events", false},
		{http.MethodGet, route + "/history", false},
		{http.MethodGet, route + "/recap", false},
		{http.MethodGet, route + "/usage", false},
		{http.MethodGet, route + "/commands", false},
		{http.MethodGet, route + "/interactions", false},
		{http.MethodPost, route + "/prompt/cancel", true},
		{http.MethodPost, route + "/quota-wait/cancel", true},
		{http.MethodPost, route + "/wait", true},
		{http.MethodPost, route + "/attach", true},
		{http.MethodPost, route + "/repair", true},
		{http.MethodPut, route + "/runtime", true},
		{http.MethodDelete, route + "/runtime", true},
	} {
		name := family.method + " " + strings.TrimPrefix(family.path, route)
		t.Run("Should fence "+name+" by the session's profile", func(t *testing.T) {
			t.Parallel()
			fixture, writes := newFixture(t)
			passedFence(
				t,
				"owner profile",
				serve(t, fixture, family.method, family.path+"?profile=marketing", false),
				http.StatusOK,
			)
			if strings.HasSuffix(family.path, "/runtime") &&
				(len(*writes) != 1 || (*writes)[0] != (runtimeWrite{id: "sess-marketing", revision: 0})) {
				t.Fatalf("owner profile runtime writes = %+v, want one write to sess-marketing at revision 0", *writes)
			}
			passedFence(
				t,
				"operator without a selection",
				serve(t, fixture, family.method, family.path, false),
				http.StatusOK,
			)
			passedFence(
				t,
				"explicitly disabled aggregate",
				serve(t, fixture, family.method, family.path+"?all_profiles=false", false),
				http.StatusOK,
			)
			assertAPIErrorResponse(
				t, serve(t, fixture, family.method, family.path+"?profile=default", false), http.StatusNotFound, fenced,
			)
			assertAPIErrorResponse(
				t, serve(t, fixture, family.method, family.path, true), http.StatusNotFound, fenced,
			)
			aggregate := serve(t, fixture, family.method, family.path+"?all_profiles=true", false)
			if family.write {
				refusedAggregateWrite(t, aggregate)
				return
			}
			passedFence(t, "all profiles read", aggregate, http.StatusOK)
		})
	}

	t.Run(
		"Should keep scoped detail and lifecycle routes in the default profile without a selection",
		func(t *testing.T) {
			t.Parallel()
			fixture, _ := newFixture(t)
			manager, ok := fixture.Handlers.Sessions.(*sessionCommandCatalogManagerStub)
			if !ok {
				t.Fatal("missing scoped session manager")
			}
			requests := 0
			fixture.Handlers.Sessions = &sessionStopManagerStub{
				StubSessionManager: manager.StubSessionManager,
				request: func(_ context.Context, id string, cause session.StopCause) error {
					requests++
					if id != "sess-marketing" || cause != session.CauseUserRequested {
						t.Fatalf("stop request = %q, cause = %v", id, cause)
					}
					return nil
				},
			}
			for _, scoped := range []struct{ method, path string }{
				{http.MethodPost, route + "/stop"},
				{http.MethodPatch, route},
			} {
				assertAPIErrorResponse(
					t,
					serve(t, fixture, scoped.method, scoped.path, false),
					http.StatusNotFound,
					fenced,
				)
				want := http.StatusOK
				if scoped.method == http.MethodPost {
					want = http.StatusAccepted
				}
				passedFence(
					t,
					scoped.method+" owner",
					serve(t, fixture, scoped.method, scoped.path+"?profile=marketing", false), want,
				)
				refusedAggregateWrite(t, serve(t, fixture, scoped.method, scoped.path+"?all_profiles=true", false))
			}
			if requests != 1 {
				t.Fatalf("owner stop requests = %d, want 1", requests)
			}
		},
	)

	t.Run("Should hide another profile's session owner from a scoped lookup", func(t *testing.T) {
		t.Parallel()
		fixture, _ := newFixture(t)
		const owner = "/sessions/sess-marketing/owner"
		for _, admitted := range []string{owner, owner + "?profile=marketing", owner + "?all_profiles=true"} {
			if response := serve(t, fixture, http.MethodGet, admitted, false); response.Code != http.StatusOK {
				t.Fatalf("owner %s = %d %s, want 200", admitted, response.Code, response.Body)
			}
		}
		assertAPIErrorResponse(
			t,
			serve(t, fixture, http.MethodGet, owner+"?profile=default", false),
			http.StatusNotFound,
			"session not found",
		)
		assertAPIErrorResponse(
			t,
			serve(t, fixture, http.MethodGet, owner, true),
			http.StatusNotFound,
			"session not found",
		)
	})

	t.Run("Should keep the management of a phone inside the default profile", func(t *testing.T) {
		t.Parallel()
		fixture, writes := newFixture(t)
		fixture.Engine.PUT(
			"/api/workspaces/:workspace_id/sessions/:session_id/runtime",
			fixture.Handlers.SetSessionRuntime,
		)
		const managed = "/api" + route + "/runtime"
		passedFence(t, "desktop", serve(t, fixture, http.MethodPut, managed, false), http.StatusOK)
		if len(*writes) != 1 {
			t.Fatalf("desktop runtime writes = %+v, want one", *writes)
		}
		request := httptest.NewRequestWithContext(
			testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions), http.MethodPut, managed,
			strings.NewReader(`{"runtime":{"provider":"codex"},"expected_revision":0}`),
		)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)
		assertAPIErrorResponse(t, response, http.StatusNotFound, fenced)
	})
}

// A phone never sees the ACP options of a session, so its runtime change must not replace them.
func TestPhoneRuntimeSelectionIsRestricted(t *testing.T) {
	t.Parallel()
	const route = "/workspaces/ws-workspace/sessions/sess-a/runtime"
	for _, tc := range []struct {
		name, method, path, body string
		phone                    bool
		restrictedErr            error
		wantStatus               int
		wantCode, wantCall       string
	}{
		{
			name: "Should select a runtime for a phone with the restricted rule", method: http.MethodPut, path: route,
			body: `{"runtime":{"provider":"codex"},"expected_revision":3}`, phone: true,
			wantStatus: http.StatusOK, wantCall: "restricted set codex 3",
		},
		{
			name: "Should clear a runtime for a phone with the restricted rule", method: http.MethodDelete,
			path: route + "?expected_revision=3", phone: true,
			wantStatus: http.StatusOK, wantCall: "restricted clear 3",
		},
		{
			name: "Should name the refusal of a change that widens permissions", method: http.MethodPut, path: route,
			body: `{"runtime":{"provider":"codex"},"expected_revision":3}`, phone: true,
			restrictedErr: session.ErrRuntimeSelectionWidensPermissions,
			wantStatus:    http.StatusForbidden, wantCode: "runtime_change_widens_permissions",
			wantCall: "restricted set codex 3",
		},
		{
			name: "Should replace the runtime for a desktop caller", method: http.MethodPut, path: route,
			body: `{"runtime":{"provider":"codex"},"expected_revision":3}`,
			// The desktop path must not reach the restricted rule.
			restrictedErr: session.ErrRuntimeSelectionWidensPermissions,
			wantStatus:    http.StatusOK, wantCall: "set codex 3",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls []string
			answer := func(call string, err error) (*session.Info, error) {
				calls = append(calls, call)
				if err != nil {
					return nil, err
				}
				return testutil.NewSessionInfo("sess-a"), nil
			}
			type selection = session.RuntimeSelection
			manager := &testutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return testutil.NewSessionInfo(id), nil
				},
				SetRuntimeSelectionFn: func(
					_ context.Context, _ string, next selection, revision int64,
				) (*session.Info, error) {
					return answer(fmt.Sprintf("set %s %d", next.Provider, revision), nil)
				},
				SetRestrictedRuntimeSelectionFn: func(
					_ context.Context, _ string, next selection, revision int64,
				) (*session.Info, error) {
					return answer(fmt.Sprintf("restricted set %s %d", next.Provider, revision), tc.restrictedErr)
				},
				ClearRestrictedRuntimeSelectionFn: func(
					_ context.Context, _ string, revision int64,
				) (*session.Info, error) {
					return answer(fmt.Sprintf("restricted clear %d", revision), tc.restrictedErr)
				},
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
				GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
					return workspacepkg.Workspace{ID: "ws-workspace", Name: "Primary workspace"}, nil
				},
			})
			fixture.Handlers.Profiles = sessionProfileServiceStub{}
			ctx := t.Context()
			if tc.phone {
				ctx = testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
			}
			request := httptest.NewRequestWithContext(ctx, tc.method, tc.path, strings.NewReader(tc.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, request)
			if response.Code != tc.wantStatus || !slices.Equal(calls, []string{tc.wantCall}) {
				t.Fatalf("runtime change = %d %s after %v, want %d after %q",
					response.Code, response.Body, calls, tc.wantStatus, tc.wantCall)
			}
			if tc.wantCode == "" {
				return
			}
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, response, &payload)
			if payload.Code != tc.wantCode {
				t.Fatalf("error code = %q, want %q", payload.Code, tc.wantCode)
			}
		})
	}
}

func TestGetSessionOwnerNeverRepairsTheSession(t *testing.T) {
	t.Parallel()

	t.Run("Should return Global ownership without resolving a removed project", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				t.Fatal("owner lookup must not repair the session")
				return nil, nil
			},
			SessionOwnerFn: func(_ context.Context, id string) (store.SessionOwner, error) {
				return store.SessionOwner{SessionID: id, ProfileID: store.DefaultProfileID}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspacepkg.Workspace{}, errors.New("Global has no workspace to resolve")
			},
		})
		response := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/sess-global/owner", nil)
		var owner contract.SessionOwner
		if err := json.Unmarshal(response.Body.Bytes(), &owner); err != nil || response.Code != http.StatusOK {
			t.Fatalf("Global owner status = %d body = %s (%v), want 200", response.Code, response.Body.String(), err)
		}
		if owner.SessionID != "sess-global" || owner.WorkspaceID != "" || owner.WorkspaceName != "User" {
			t.Fatalf("Global owner = %+v", owner)
		}
	})

	t.Run("Should resolve the owner through the non-repairing owner read", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				t.Fatal("Status() called: an owner lookup must not repair the session")
				return nil, nil
			},
			SessionOwnerFn: func(_ context.Context, id string) (store.SessionOwner, error) {
				return store.SessionOwner{SessionID: id, WorkspaceID: "ws-workspace"}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspacepkg.Workspace{ID: "ws-workspace", Name: "Primary workspace"}, nil
			},
		})
		ownerResp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/sess-stale/owner", nil)
		var owner contract.SessionOwner
		if err := json.Unmarshal(ownerResp.Body.Bytes(), &owner); err != nil || ownerResp.Code != http.StatusOK {
			t.Fatalf("owner status = %d body = %s (%v), want 200", ownerResp.Code, ownerResp.Body.String(), err)
		}
		if owner.SessionID != "sess-stale" || owner.WorkspaceID != "ws-workspace" {
			t.Fatalf("owner = %#v, want sess-stale in ws-workspace", owner)
		}
	})
}

func TestSessionRuntimeSelectionHandlers(t *testing.T) {
	t.Parallel()

	base := testutil.NewSessionInfo("sess-runtime")
	base.WorkspaceID = "ws-runtime"
	base.State = session.StateStopped
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			return []*session.Info{base}, nil
		},
		SetRuntimeSelectionFn: func(
			_ context.Context,
			id string,
			selection session.RuntimeSelection,
			expectedRevision int64,
		) (*session.Info, error) {
			if id != base.ID || expectedRevision != 0 || selection.Provider != "claude" ||
				selection.Model != "claude-fable-5" || selection.ReasoningEffort != "max" ||
				len(selection.ACPOptions) != 2 || selection.ACPOptions[0].ID != "context" ||
				selection.ACPOptions[0].ValueID != "1m" || selection.ACPOptions[1].ID != "thinking" ||
				selection.ACPOptions[1].BoolValue == nil || !*selection.ACPOptions[1].BoolValue {
				t.Fatalf("SetRuntimeSelection() = id %q selection %#v revision %d", id, selection, expectedRevision)
			}
			updated := *base
			updated.SelectedRuntime = &selection
			updated.RuntimeSelectionRevision = 1
			return &updated, nil
		},
		ClearRuntimeSelectionFn: func(_ context.Context, id string, expectedRevision int64) (*session.Info, error) {
			if id != base.ID || expectedRevision != 0 {
				t.Fatalf("ClearRuntimeSelection() = id %q revision %d", id, expectedRevision)
			}
			return nil, session.ErrRuntimeSelectionConflict
		},
	}
	fixture := newHandlerFixture(
		t,
		manager,
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)

	t.Run("Should set a durable runtime selection", func(t *testing.T) {
		body := []byte(
			`{"runtime":{"provider":"claude","model":"claude-fable-5","reasoning_effort":"max","acp_options":[{"id":"context","value_id":"1m"},{"id":"thinking","bool_value":true}]},"expected_revision":0}`,
		)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/workspaces/ws-runtime/sessions/sess-runtime/runtime",
			body,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.SessionResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if payload.Session.Runtime.Selected == nil || payload.Session.Runtime.Selected.Model != "claude-fable-5" ||
			payload.Session.Runtime.SelectionRevision != 1 {
			t.Fatalf("runtime payload = %#v, want selected runtime revision 1", payload.Session.Runtime)
		}
	})

	t.Run("Should require a compare-and-set revision", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/workspaces/ws-runtime/sessions/sess-runtime/runtime",
			[]byte(`{"runtime":{"provider":"claude"}}`),
		)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body.String())
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(runtime revision error) error = %v", err)
		}
		if payload.Error != "expected_revision is required and must not be negative" {
			t.Fatalf("runtime revision error = %q, want missing revision contract", payload.Error)
		}
	})

	t.Run("Should reject a stale clear revision", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodDelete,
			"/workspaces/ws-runtime/sessions/sess-runtime/runtime?expected_revision=0",
			nil,
		)
		if response.Code != http.StatusConflict {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusConflict, response.Body.String())
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(runtime conflict error) error = %v", err)
		}
		if payload.Error != session.ErrRuntimeSelectionConflict.Error() {
			t.Fatalf("runtime conflict error = %q, want %q", payload.Error, session.ErrRuntimeSelectionConflict)
		}
	})
}

// Lifecycle mutations must select the session owner before reaching the manager.
// TestSessionLifecycleProfileScope verifies owner access and wrong-profile mutation refusal.
func TestSessionLifecycleProfileScope(t *testing.T) {
	t.Parallel()
	t.Run("Should scope phone batch marks to the profile of single session marks", func(t *testing.T) {
		t.Parallel()
		other := testutil.NewSessionInfo("foreign")
		other.ProfileID = "profile-marketing"
		other.WorkspaceID = "ws-workspace"
		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) { return other, nil },
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		batch := &batchSeenManager{StubSessionManager: *manager}
		fixture.Handlers.Sessions = batch
		phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		for _, tc := range []struct {
			path, body string
			want       int
		}{
			{"/workspaces/ws-workspace/sessions/foreign/mark-seen", `{"acknowledge_blockers":true}`, http.StatusNotFound},
			{"/sessions/mark-seen", `{"root_session_id":"foreign","acknowledge_blockers":true}`, http.StatusNotFound},
			{"/sessions/mark-seen", `{"all_workspaces":true,"acknowledge_blockers":true}`, http.StatusOK},
		} {
			req := httptest.NewRequestWithContext(phone, http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, req)
			if response.Code != tc.want || strings.Contains(response.Body.String(), `"session_id":"foreign"`) {
				t.Fatalf("phone %s: %d %s", tc.body, response.Code, response.Body)
			}
		}
		if batch.writes != 1 {
			t.Fatalf("writes %d, want one local session", batch.writes)
		}
	})

	for _, action := range []string{"archive", "unarchive", "rename", "adopt", "detach", "mark-seen"} {
		for _, selector := range []string{"", "?profile=default", "?profile=marketing", "?all_profiles=true"} {
			t.Run("Should scope "+action+" with "+selector, func(t *testing.T) {
				t.Parallel()
				info := testutil.NewSessionInfo("sess-profile")
				info.ProfileID = "profile-marketing"
				info.WorkspaceID = "ws-workspace"
				info.State = session.StateStopped
				calls := 0
				mutate := func(_ context.Context, workspaceID, id string) (*session.Info, error) {
					calls++
					if workspaceID != info.WorkspaceID || id != info.ID {
						t.Fatalf("mutation target = %s/%s", workspaceID, id)
					}
					updated := *info
					updated.Name = "Renamed"
					if action == "archive" {
						updated.ArchivedAt = new(time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC))
					}
					return &updated, nil
				}
				manager := &testutil.StubSessionManager{
					StatusFn:  func(context.Context, string) (*session.Info, error) { return info, nil },
					ArchiveFn: mutate, UnarchiveFn: mutate,
					RenameFn: func(ctx context.Context, workspaceID, id, _ string) (*session.Info, error) {
						return mutate(ctx, workspaceID, id)
					},
					AdoptSessionFn: func(ctx context.Context, workspaceID, id, _ string) (*session.Info, error) {
						return mutate(ctx, workspaceID, id)
					},
					DetachSessionFn: mutate,
				}
				fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
				fixture.Handlers.Profiles = sessionProfileServiceStub{}
				if action == "mark-seen" {
					fixture.Handlers.Sessions = &laterHandlerSessionManager{
						StubSessionManager: *manager,
						seenFn: func(ctx context.Context, id string) (*session.Info, error) {
							return mutate(ctx, info.WorkspaceID, id)
						},
					}
				}
				path := "/workspaces/ws-workspace/sessions/sess-profile/" + action
				method := http.MethodPost
				var body []byte
				switch action {
				case "rename":
					path, method, body = "/workspaces/ws-workspace/sessions/sess-profile", http.MethodPatch, []byte(
						`{"name":"Renamed"}`,
					)
				case "adopt":
					path, method, body = "/workspaces/ws-workspace/sessions/sess-profile/parent", http.MethodPut, []byte(
						`{"parent_session_id":"sess-parent"}`,
					)
				case "detach":
					path, method = "/workspaces/ws-workspace/sessions/sess-profile/parent", http.MethodDelete
				}
				response := performRequest(t, fixture.Engine, method, path+selector, body)
				if selector != "?profile=marketing" {
					status := http.StatusNotFound
					if selector == "?all_profiles=true" {
						status = http.StatusBadRequest
					}
					if response.Code != status || !strings.Contains(response.Body.String(), "error") || calls != 0 {
						t.Fatalf("refusal = %d %s, mutation calls=%d", response.Code, response.Body, calls)
					}
					return
				}
				var payload contract.SessionResponse
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if response.Code != http.StatusOK || calls != 1 || payload.Session.ProfileName != "marketing" ||
					payload.Session.ID != info.ID {
					t.Fatalf("result = %d %s, calls=%d", response.Code, response.Body, calls)
				}
				if (payload.Session.ArchivedAt != nil) != (action == "archive") {
					t.Fatalf("archive marker = %v", payload.Session.ArchivedAt)
				}
				if action == "rename" && payload.Session.Name != "Renamed" {
					t.Fatalf("renamed session = %q", payload.Session.Name)
				}
			})
		}
	}
}

func TestSubagentChildSessionMutationAuthority(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		action, method, suffix string
		operatorStatus         int
	}{
		{"archive", http.MethodPost, "/archive", http.StatusOK},
		{"archive and stop", http.MethodPost, "/archive?stop=true", http.StatusOK},
		{"unarchive", http.MethodPost, "/unarchive", http.StatusOK},
		{"delete", http.MethodDelete, "", http.StatusNoContent},
		{"stop", http.MethodPost, "/stop", http.StatusAccepted},
	} {
		t.Run("Should restrict "+tc.action+" to the delegator and operator", func(t *testing.T) {
			t.Parallel()
			child := testutil.NewSessionInfo("sess-child")
			child.WorkspaceID = "ws-workspace"
			child.ProfileID = store.DefaultProfileID
			child.State = session.StateActive
			child.Lineage = &store.SessionLineage{SpawnRole: store.SubagentSpawnRole, ParentSessionID: "sess-parent"}
			var calls int
			mutate := func(context.Context, string) error {
				calls++
				return nil
			}
			archive := func(_ context.Context, _, _ string) (*session.Info, error) {
				calls++
				stopped := *child
				stopped.State = session.StateStopped
				return &stopped, nil
			}
			manager := &testutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					if id == child.ID {
						return child, nil
					}
					caller := *child
					caller.ID, caller.AgentName, caller.Lineage = id, "coder", nil
					return &caller, nil
				},
				ArchiveWithStopFn: archive, UnarchiveFn: archive, DeleteFn: mutate,
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			path := "/workspaces/ws-workspace/sessions/" + child.ID + tc.suffix
			var body []byte
			if tc.suffix == "/stop" {
				body = []byte(`{"wait":false}`)
				fixture.Handlers.Sessions = &sessionStopManagerStub{
					StubSessionManager: *manager,
					request: func(ctx context.Context, id string, cause session.StopCause) error {
						if id != child.ID || cause != session.CauseUserRequested {
							t.Fatalf("unexpected stop %q: %v", id, cause)
						}
						return mutate(ctx, id)
					},
				}
			}
			serveAgent := func(id string) *httptest.ResponseRecorder {
				request := httptest.NewRequestWithContext(t.Context(), tc.method, path, bytes.NewReader(body))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set(agentidentity.HeaderSessionID, id)
				request.Header.Set(agentidentity.HeaderAgent, "coder")
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, request)
				return response
			}
			response := serveAgent("sess-other-parent")
			if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "not found") ||
				calls != 0 {
				t.Fatalf("foreign caller = %d %s, calls=%d", response.Code, response.Body, calls)
			}
			response = serveAgent(child.Lineage.ParentSessionID)
			if response.Code != tc.operatorStatus || calls != 1 {
				t.Fatalf("delegator = %d %s, calls=%d", response.Code, response.Body, calls)
			}
			response = performRequest(t, fixture.Engine, tc.method, path, body)
			if response.Code != tc.operatorStatus || calls != 2 {
				t.Fatalf("operator = %d %s, calls=%d", response.Code, response.Body, calls)
			}
		})
	}
}

func TestRenameSessionHandler(t *testing.T) {
	t.Parallel()

	base := testutil.NewSessionInfo("sess-rename")
	base.ProfileID = store.DefaultProfileID
	base.WorkspaceID = "ws-rename"
	base.Type = session.SessionTypeUser
	renameCalls := 0
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			return []*session.Info{base}, nil
		},
		RenameFn: func(
			_ context.Context,
			workspaceID string,
			sessionID string,
			name string,
		) (*session.Info, error) {
			renameCalls++
			if workspaceID != base.WorkspaceID || sessionID != base.ID || name != "Checkout retries" {
				t.Fatalf("Rename() = workspace %q session %q name %q", workspaceID, sessionID, name)
			}
			updated := *base
			updated.Name = name
			return &updated, nil
		},
	}
	fixture := newHandlerFixture(
		t,
		manager,
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)

	t.Run("Should rename the workspace-scoped session", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/workspaces/ws-rename/sessions/sess-rename",
			[]byte(`{"name":"Checkout retries"}`),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.SessionResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if payload.Session.Name != "Checkout retries" || renameCalls != 1 {
			t.Fatalf("rename response = %#v calls=%d", payload.Session, renameCalls)
		}
	})

	t.Run("Should reject unknown request fields", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/workspaces/ws-rename/sessions/sess-rename",
			[]byte(`{"name":"Checkout retries","legacy_name":"old"}`),
		)
		assertAPIErrorResponse(t, response, http.StatusBadRequest, "legacy_name")
		if renameCalls != 1 {
			t.Fatalf("Rename() calls = %d, want 1", renameCalls)
		}
	})

	t.Run("Should hide a session outside the route workspace", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/workspaces/ws-foreign/sessions/sess-rename",
			[]byte(`{"name":"Checkout retries"}`),
		)
		assertAPIErrorResponse(t, response, http.StatusNotFound, "workspace-scoped resource not found")
		if renameCalls != 1 {
			t.Fatalf("Rename() calls = %d, want 1", renameCalls)
		}
	})
}

// Invariant (#1769): both single-session detail reads carry the folder that holds the session,
// like catalog rows. An omitted folder_id means the workspace root only: a failed placement read
// fails the read, as it fails a catalog page. Owner: BaseHandlers session detail decoration.
func TestSessionDetailFolder(t *testing.T) {
	t.Parallel()

	newUserSession := func(id string) *session.Info {
		info := testutil.NewSessionInfo(id)
		info.ProfileID = store.DefaultProfileID
		info.WorkspaceID = "ws-folder"
		info.Type = session.SessionTypeUser
		return info
	}
	placed, root, unknown := newUserSession("sess-placed"), newUserSession("sess-root"), newUserSession("sess-unknown")
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			return []*session.Info{placed, root, unknown}, nil
		},
		SessionFolderFn: func(_ context.Context, id string) (string, error) {
			switch id {
			case placed.ID:
				return "folder-reviews", nil
			case root.ID:
				return "", nil
			default:
				return "", errors.New("session: read placement: database is locked")
			}
		},
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})

	sessionFields := func(t *testing.T, path string) map[string]json.RawMessage {
		t.Helper()
		response := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var envelope struct {
			Session map[string]json.RawMessage `json:"session"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		return envelope.Session
	}

	for _, prefix := range []string{"/sessions/", "/workspaces/ws-folder/sessions/"} {
		t.Run("Should return the session folder on GET "+prefix, func(t *testing.T) {
			t.Parallel()
			if got := string(sessionFields(t, prefix+placed.ID)["folder_id"]); got != `"folder-reviews"` {
				t.Fatalf("folder_id = %s, want \"folder-reviews\"", got)
			}
		})
		t.Run("Should omit folder_id for a session at the root on GET "+prefix, func(t *testing.T) {
			t.Parallel()
			if raw, ok := sessionFields(t, prefix+root.ID)["folder_id"]; ok {
				t.Fatalf("folder_id = %s, want omitted", raw)
			}
		})
		t.Run("Should fail the read when the placement is unknown on GET "+prefix, func(t *testing.T) {
			t.Parallel()
			response := performRequest(t, fixture.Engine, http.MethodGet, prefix+unknown.ID, nil)
			if response.Code != http.StatusInternalServerError {
				t.Fatalf(
					"status = %d, want %d; body=%s",
					response.Code,
					http.StatusInternalServerError,
					response.Body.String(),
				)
			}
			// The fixture does not mask internal errors: the cause names this session's placement read.
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal(placement error) error = %v", err)
			}
			want := `api: read folder for session "sess-unknown": session: read placement: database is locked`
			if payload.Error != want {
				t.Fatalf("placement error = %q, want %q", payload.Error, want)
			}
		})
	}
}

// IT-002 invariant: only the two single-session detail reads carry the daemon-resolved
// working_dir; lists and PATCH responses omit it, and a resolution failure omits the
// field without failing the read. Owner: BaseHandlers session detail decoration.
func TestSessionDetailWorkingDirIT002(t *testing.T) {
	t.Parallel()

	missing := testutil.NewSessionInfo("sess-missing")
	missing.ProfileID = store.DefaultProfileID
	missing.WorkspaceID = "ws-wd"
	missing.WorktreeID = "wt-gone"
	missing.Type = session.SessionTypeUser
	bound := testutil.NewSessionInfo("sess-wt")
	bound.ProfileID = store.DefaultProfileID
	bound.WorkspaceID = "ws-wd"
	bound.Type = session.SessionTypeUser
	broken := testutil.NewSessionInfo("sess-broken")
	broken.ProfileID = store.DefaultProfileID
	broken.WorkspaceID = "ws-wd"
	broken.Type = session.SessionTypeUser
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			return []*session.Info{bound, broken, missing}, nil
		},
		RenameFn: func(_ context.Context, _ string, sessionID string, name string) (*session.Info, error) {
			if sessionID != bound.ID {
				return nil, session.ErrSessionNotFound
			}
			updated := *bound
			updated.Name = name
			return &updated, nil
		},
		WorkingDirFn: func(_ context.Context, id string) (string, error) {
			if id == bound.ID {
				return "/wt/web", nil
			}
			if id == missing.ID {
				return "", fmt.Errorf("resolve worktree: %w", worktree.ErrMissing)
			}
			return "", fmt.Errorf("session: resolve working-directory worktree for %q: %w", id, fs.ErrNotExist)
		},
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})

	fixture.Handlers.Worktrees = missingDetailWorktrees{}
	sessionFields := func(t *testing.T, response *httptest.ResponseRecorder) map[string]json.RawMessage {
		t.Helper()
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var envelope struct {
			Session map[string]json.RawMessage `json:"session"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		return envelope.Session
	}

	t.Run("Should report the missing worktree by name without a working directory", func(t *testing.T) {
		t.Parallel()
		fields := sessionFields(
			t,
			performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/ws-wd/sessions/sess-missing", nil),
		)
		if string(fields["worktree_missing"]) != "true" || string(fields["worktree_name"]) != `"topic"` ||
			string(fields["worktree_id"]) != `"wt-gone"` || fields["working_dir"] != nil {
			t.Fatalf("unexpected missing worktree detail: %s", fields)
		}
	})

	for _, path := range []string{"/sessions/sess-wt", "/workspaces/ws-wd/sessions/sess-wt"} {
		t.Run("Should return the resolved working_dir on GET "+path, func(t *testing.T) {
			t.Parallel()
			fields := sessionFields(t, performRequest(t, fixture.Engine, http.MethodGet, path, nil))
			if got := string(fields["working_dir"]); got != `"/wt/web"` {
				t.Fatalf("working_dir = %s, want \"/wt/web\"", got)
			}
		})
	}

	for _, path := range []string{"/sessions/sess-broken", "/workspaces/ws-wd/sessions/sess-broken"} {
		t.Run("Should omit working_dir and keep 200 when resolution fails on GET "+path, func(t *testing.T) {
			t.Parallel()
			fields := sessionFields(t, performRequest(t, fixture.Engine, http.MethodGet, path, nil))
			if fields["worktree_missing"] != nil {
				t.Fatal("an unrelated directory error must not report a missing worktree")
			}
			if raw, ok := fields["working_dir"]; ok {
				t.Fatalf("working_dir = %s, want omitted", raw)
			}
		})
	}

	t.Run("Should omit working_dir from the PATCH response", func(t *testing.T) {
		t.Parallel()
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/workspaces/ws-wd/sessions/sess-wt",
			[]byte(`{"name":"Renamed"}`),
		)
		if raw, ok := sessionFields(t, response)["working_dir"]; ok {
			t.Fatalf("PATCH working_dir = %s, want omitted", raw)
		}
	})

	t.Run("Should omit working_dir from session lists", func(t *testing.T) {
		t.Parallel()
		response := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("list status = %d; body=%s", response.Code, response.Body.String())
		}
		var list struct {
			Sessions []map[string]json.RawMessage `json:"sessions"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil {
			t.Fatalf("json.Unmarshal(list) error = %v", err)
		}
		if len(list.Sessions) == 0 {
			t.Fatalf("list sessions = empty; body=%s", response.Body.String())
		}
		for _, item := range list.Sessions {
			if raw, ok := item["working_dir"]; ok {
				t.Fatalf("list working_dir = %s, want omitted", raw)
			}
		}
	})
}

type missingDetailWorktrees struct{ core.WorktreeService }

func (missingDetailWorktrees) Resolve(_ context.Context, workspaceID, id string) (*worktree.Worktree, error) {
	if workspaceID != "ws-wd" || id != "wt-gone" {
		return nil, worktree.ErrNotFound
	}
	return &worktree.Worktree{ID: id, ProfileID: store.DefaultProfileID, Name: "topic"}, nil
}

type mobileBindingSessions struct{ *testutil.StubSessionManager }

func (m mobileBindingSessions) ChangeWorktreeBinding(
	ctx context.Context, id, _ string, _ *string,
) (*session.Info, error) {
	return m.Status(ctx, id)
}

// Invariant: phone reads and unbind responses omit permission atoms and provider capabilities.
// Detail and unbind keep the command catalog. A list gives the same small rows to a reader that
// declines the capabilities. Every other caller keeps every field.
func TestSessionReadsLeaveOutCatalogs(t *testing.T) {
	t.Parallel()

	info := testutil.NewSessionInfo("sess-phone")
	info.WorkspaceID = "ws-phone"
	info.Type = session.SessionTypeUser
	info.AdvertisedCommands = []store.SessionAdvertisedCommand{{Name: "compact", Description: "Compact"}}
	info.ACPCapsKnown = true
	info.ACPCaps = acp.Caps{SupportsLoadSession: true}
	info.Lineage = &store.SessionLineage{
		RootSessionID: "sess-root", ParentSessionID: "sess-root", SpawnDepth: 1,
		PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
			Tools: []string{"read_file"}, Skills: []string{"review"},
			MCPServers: []string{"docs"}, WorkspacePaths: []string{"/workspace"},
		}),
	}
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) { return []*session.Info{info}, nil },
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
	fixture.Handlers.Sessions = mobileBindingSessions{defaultCoreSessionManager(manager)}
	fixture.Engine.DELETE(
		"/api/workspaces/:workspace_id/sessions/:session_id/worktree",
		fixture.Handlers.UnbindSessionWorktree,
	)
	desktop := testutil.RemoteRequestContext(t, remoteproto.ScopeSessions)
	phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)

	list := func(t *testing.T, body []byte) contract.SessionPayload {
		t.Helper()
		var payload contract.SessionsResponse
		if err := json.Unmarshal(body, &payload); err != nil || len(payload.Sessions) != 1 {
			t.Fatalf("list = %s, error %v, want one session", body, err)
		}
		return payload.Sessions[0]
	}
	detail := func(t *testing.T, body []byte) contract.SessionPayload {
		t.Helper()
		var payload contract.SessionResponse
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("json.Unmarshal(detail) error = %v", err)
		}
		return payload.Session
	}

	for _, tc := range []struct {
		name, method, path string
		decode             func(*testing.T, []byte) contract.SessionPayload
		phoneCommands      int
	}{
		{"Should slim the session list", http.MethodGet, "/sessions?all_workspaces=true", list, 0},
		{"Should keep the commands on the detail read", http.MethodGet, "/workspaces/ws-phone/sessions/sess-phone", detail, 1},
		{"Should slim the phone unbind response", http.MethodDelete, "/api/workspaces/ws-phone/sessions/sess-phone/worktree?expected_worktree_id=wt-old", detail, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			read := func(ctx context.Context) (string, contract.SessionPayload) {
				t.Helper()
				reply := httptest.NewRecorder()
				request := httptest.NewRequestWithContext(ctx, tc.method, tc.path, http.NoBody)
				fixture.Engine.ServeHTTP(reply, request)
				if reply.Code != http.StatusOK {
					t.Fatalf("%s %s = %d %s, want 200", tc.method, tc.path, reply.Code, reply.Body)
				}
				return reply.Body.String(), tc.decode(t, reply.Body.Bytes())
			}
			_, before := read(desktop)
			body, slim := read(phone)
			_, after := read(desktop)
			for _, full := range []contract.SessionPayload{before, after} {
				if len(full.AvailableCommands) != 1 || full.Runtime.ACPCaps == nil || full.Lineage == nil ||
					!slices.Equal(full.Lineage.PermissionPolicy.Tools, []string{"read_file"}) {
					t.Fatalf("desktop session = %#v, want every field", full)
				}
			}
			if len(slim.AvailableCommands) != tc.phoneCommands || slim.Runtime.ACPCaps != nil {
				t.Fatalf("phone session = %s, want %d commands and no capabilities", body, tc.phoneCommands)
			}
			if slim.Lineage == nil || slim.Lineage.ParentSessionID != "sess-root" ||
				!strings.Contains(
					body, `"permission_policy":{"tools":[],"skills":[],"mcp_servers":[],"workspace_paths":[]}`,
				) {
				t.Fatalf("phone lineage = %s, want the parent and an empty policy", body)
			}
			if tc.phoneCommands == 0 && !strings.Contains(body, `"available_commands":[]`) {
				t.Fatalf("phone list = %s, want an empty command array", body)
			}
		})
	}

	t.Run("Should keep negotiated runtime values when the client omits catalogs", func(t *testing.T) {
		t.Parallel()
		row := *info
		row.Provider, row.RuntimeStatus, row.ReasoningEffort = "claude", session.RuntimeStatusReady, "low"
		row.ACPCaps.ConfigOptions = []acp.SessionConfigOption{{
			ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "high",
		}}
		row.Lineage = store.CloneSessionLineage(info.Lineage)
		row.Lineage.EffectiveMCPServers = []string{"effective"}
		omit := false
		catalog := newHandlerFixture(t, &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				omit = query.OmitPermissionPolicy
				return session.ListPage{Sessions: []*session.Info{&row}, Total: 1, Limit: 1}, nil
			},
		}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		reply := performRequest(
			t, catalog.Engine, http.MethodGet, "/sessions?all_workspaces=true&include_capabilities=false", nil,
		)
		if reply.Code != http.StatusOK {
			t.Fatalf("compact page status=%d body=%s", reply.Code, reply.Body)
		}
		got := list(t, reply.Body.Bytes())
		if !omit || got.Runtime.Effective == nil || got.Runtime.Effective.ReasoningEffort != "high" ||
			got.Runtime.ACPCaps != nil || got.Lineage == nil || len(got.Lineage.PermissionPolicy.MCPServers) != 0 ||
			!slices.Equal(row.Lineage.EffectiveMCPServers, []string{"effective"}) {
			t.Fatalf("compact row=%+v omit=%t", got, omit)
		}
	})

	t.Run("Should slim the rows and the ancestors only when a reader declines the capabilities", func(t *testing.T) {
		t.Parallel()
		catalog := newHandlerFixture(t, &testutil.StubSessionManager{
			ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
				return session.ListPage{
					Sessions: []*session.Info{info}, Ancestors: []*session.Info{info}, Total: 1, Limit: 1,
				}, nil
			},
		}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		for query, slim := range map[string]bool{
			"": false, "&include_capabilities=true": false, "&include_capabilities=false": true,
		} {
			reply := performRequest(
				t, catalog.Engine, http.MethodGet, "/sessions?all_workspaces=true"+query, nil,
			)
			var page contract.SessionCatalogResponse
			if err := json.Unmarshal(reply.Body.Bytes(), &page); err != nil {
				t.Fatalf("json.Unmarshal(list%s) error = %v", query, err)
			}
			if reply.Code != http.StatusOK || len(page.Sessions) != 1 || len(page.Ancestors) != 1 {
				t.Fatalf("list%s = %d %s, want one row and one ancestor", query, reply.Code, reply.Body)
			}
			for _, row := range []contract.SessionPayload{page.Sessions[0], page.Ancestors[0]} {
				if row.Lineage == nil || row.Lineage.ParentSessionID != "sess-root" {
					t.Fatalf("list%s row = %#v, want its parent", query, row)
				}
				if left := len(row.AvailableCommands) == 0 && row.Runtime.ACPCaps == nil &&
					len(row.Lineage.PermissionPolicy.Tools) == 0; left != slim {
					t.Fatalf("list%s row = %#v, want a small row = %t", query, row, slim)
				}
			}
		}
		refused := performRequest(
			t, catalog.Engine, http.MethodGet, "/sessions?all_workspaces=true&include_capabilities=maybe", nil,
		)
		if refused.Code != http.StatusBadRequest {
			t.Fatalf("invalid include_capabilities = %d %s, want 400", refused.Code, refused.Body)
		}
	})
}

func TestSessionParentHandlers(t *testing.T) {
	t.Parallel()

	base := testutil.NewSessionInfo("sess-child")
	base.ProfileID = store.DefaultProfileID
	base.WorkspaceID = "ws-parent"
	base.Type = session.SessionTypeUser
	adoptCalls := 0
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			return []*session.Info{base}, nil
		},
		AdoptSessionFn: func(_ context.Context, workspaceID, sessionID, parentID string) (*session.Info, error) {
			adoptCalls++
			if workspaceID != base.WorkspaceID || sessionID != base.ID {
				t.Fatalf("AdoptSession() target = %s/%s", workspaceID, sessionID)
			}
			if parentID == "sess-descendant" {
				return nil, &session.ReparentError{
					Reason: session.ReparentRefusalCycle, SessionID: parentID, Detail: "descendant",
				}
			}
			updated := *base
			updated.Lineage = &store.SessionLineage{
				ParentSessionID: parentID, RootSessionID: parentID, SpawnDepth: 1, Kind: store.LineageKindProvenance,
			}
			return &updated, nil
		},
		DetachSessionFn: func(context.Context, string, string) (*session.Info, error) {
			return nil, &session.ReparentError{
				Reason: session.ReparentRefusalNotDetachable, SessionID: base.ID, Detail: "root",
			}
		},
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
	const path = "/workspaces/ws-parent/sessions/sess-child/parent"

	t.Run("Should adopt the session and return its new lineage", func(t *testing.T) {
		response := performRequest(t, fixture.Engine, http.MethodPut, path, []byte(`{"parent_session_id":"sess-top"}`))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.SessionResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if payload.Session.Lineage == nil || payload.Session.Lineage.ParentSessionID != "sess-top" || adoptCalls != 1 {
			t.Fatalf("adopt response = %#v calls=%d", payload.Session, adoptCalls)
		}
	})

	t.Run("Should map a lineage refusal to a coded conflict", func(t *testing.T) {
		for _, test := range []struct {
			name     string
			method   string
			body     []byte
			wantCode string
		}{
			{
				name: "cycle", method: http.MethodPut, body: []byte(`{"parent_session_id":"sess-descendant"}`),
				wantCode: "session_reparent_cycle",
			},
			{name: "not detachable", method: http.MethodDelete, wantCode: "session_reparent_not_detachable"},
		} {
			t.Run("Should code "+test.name, func(t *testing.T) {
				response := performRequest(t, fixture.Engine, test.method, path, test.body)
				var payload contract.ErrorPayload
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
					t.Fatalf("json.Unmarshal() error = %v", err)
				}
				if response.Code != http.StatusConflict || payload.Code != test.wantCode {
					t.Fatalf("refusal = %d %#v, want 409 code %q", response.Code, payload, test.wantCode)
				}
			})
		}
	})

	t.Run("Should reject unknown request fields before adopting", func(t *testing.T) {
		before := adoptCalls
		response := performRequest(
			t, fixture.Engine, http.MethodPut, path, []byte(`{"parent_session_id":"sess-top","parent":"x"}`),
		)
		assertAPIErrorResponse(t, response, http.StatusBadRequest, "parent")
		if adoptCalls != before {
			t.Fatalf("AdoptSession() calls = %d, want %d", adoptCalls, before)
		}
	})
}

func TestSessionMoveToProfileHandler(t *testing.T) {
	t.Parallel()

	base := testutil.NewSessionInfo("sess-move")
	base.ProfileID = store.DefaultProfileID
	base.WorkspaceID = "ws-move"
	base.Type = session.SessionTypeUser
	moveCalls := 0
	manager := &testutil.StubSessionManager{
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			return []*session.Info{base}, nil
		},
		MoveToProfileFn: func(_ context.Context, opts session.MoveToProfileOpts) (session.MoveToProfileResult, error) {
			moveCalls++
			if opts.WorkspaceID != base.WorkspaceID || opts.SessionID != base.ID ||
				opts.ProfileID != store.DefaultProfileID || opts.TargetProfileID != "profile-marketing" {
				t.Fatalf("MoveToProfile() opts = %#v", opts)
			}
			if moveCalls == 2 {
				return session.MoveToProfileResult{}, &session.ProfileMoveError{
					Reason: session.ProfileMoveRefusalHasChildren, Message: "session has 1 child session(s)",
				}
			}
			copied := *base
			copied.ID, copied.ProfileID, copied.WorktreeID = "sess-copy", "profile-marketing", "wt-new"
			original := *base
			original.ArchivedAt = new(time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC))
			return session.MoveToProfileResult{
				Copy: &copied, Original: &original, WorktreeID: "wt-new", Branch: "feat/move",
			}, nil
		},
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
	fixture.Handlers.Profiles = sessionProfileServiceStub{}
	const path = "/workspaces/ws-move/sessions/sess-move/move-to-profile"

	t.Run("Should return the copy in the target profile and the archived original", func(t *testing.T) {
		response := performRequest(t, fixture.Engine, http.MethodPost, path, []byte(`{"target_profile":"marketing"}`))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.MoveSessionToProfileResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if payload.Session.ID != "sess-copy" || payload.Original.ID != base.ID ||
			payload.Original.ArchivedAt == nil || payload.WorktreeID != "wt-new" || payload.Branch != "feat/move" {
			t.Fatalf("move response = %#v", payload)
		}
	})

	t.Run("Should map a move refusal to a coded conflict", func(t *testing.T) {
		response := performRequest(t, fixture.Engine, http.MethodPost, path, []byte(`{"target_profile":"marketing"}`))
		var payload contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if response.Code != http.StatusConflict || payload.Code != "session_move_to_profile_has_children" {
			t.Fatalf("refusal = %d %#v, want 409 session_move_to_profile_has_children", response.Code, payload)
		}
	})

	t.Run("Should reject unknown request fields before moving", func(t *testing.T) {
		before := moveCalls
		response := performRequest(
			t, fixture.Engine, http.MethodPost, path, []byte(`{"target_profile":"marketing","profile":"x"}`),
		)
		assertAPIErrorResponse(t, response, http.StatusBadRequest, "profile")
		if moveCalls != before {
			t.Fatalf("MoveToProfile() calls = %d, want %d", moveCalls, before)
		}
	})

	t.Run("Should report the committed move when payload enrichment fails", func(t *testing.T) {
		enrichmentFails := &testutil.StubSessionManager{
			ListAllFn: manager.ListAllFn,
			MoveToProfileFn: func(context.Context, session.MoveToProfileOpts) (session.MoveToProfileResult, error) {
				copied := *base
				copied.ID, copied.ProfileID = "sess-copy", "profile-marketing"
				original := *base
				original.ArchivedAt = new(time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC))
				return session.MoveToProfileResult{Copy: &copied, Original: &original}, nil
			},
			InputQueueFn: func(context.Context, string) (session.InputQueueSummary, error) {
				return session.InputQueueSummary{}, errors.New("input queue unavailable")
			},
		}
		enrichFixture := newHandlerFixture(t, enrichmentFails, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		enrichFixture.Handlers.Profiles = sessionProfileServiceStub{}
		response := performRequest(
			t, enrichFixture.Engine, http.MethodPost, path, []byte(`{"target_profile":"marketing"}`),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.MoveSessionToProfileResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if payload.Session.ID != "sess-copy" || payload.Original.ID != base.ID || payload.Original.ArchivedAt == nil {
			t.Fatalf("move response = %#v, want the committed copy and archived original", payload)
		}
	})
}

func TestSessionRecapUsesSingleBoundedTranscriptRead(t *testing.T) {
	t.Parallel()

	t.Run("Should serve recap from one bounded transcript read", func(t *testing.T) {
		t.Parallel()

		occurredAt := time.Date(2026, 4, 3, 12, 0, 2, 0, time.UTC)
		marker, err := transcript.NewMarker(
			transcript.MarkerPromptInterrupted,
			"Prompt interrupted",
			occurredAt,
			map[string]any{"reason": "operator"},
		)
		if err != nil {
			t.Fatalf("transcript.NewMarker() error = %v", err)
		}
		openMarker, err := transcript.NewMarker(
			transcript.MarkerSessionUnhealthy,
			"Runtime health check failed.",
			occurredAt.Add(-500*time.Millisecond),
			map[string]any{"stall_reason": store.SessionStallReasonProcessUnhealthy},
		)
		if err != nil {
			t.Fatalf("transcript.NewMarker(open) error = %v", err)
		}
		recoveredMarker, err := transcript.NewMarker(
			transcript.MarkerSessionRecovered,
			"Runtime activity recovered.",
			occurredAt.Add(-250*time.Millisecond),
			map[string]any{"stall_reason": store.SessionStallReasonProcessUnhealthy},
		)
		if err != nil {
			t.Fatalf("transcript.NewMarker(recovered) error = %v", err)
		}
		providerMarker, err := transcript.NewMarker(
			transcript.MarkerProviderFailure,
			"Provider failed.",
			occurredAt.Add(250*time.Millisecond),
			map[string]any{"failure_kind": string(store.FailurePrompt)},
		)
		if err != nil {
			t.Fatalf("transcript.NewMarker(provider) error = %v", err)
		}
		preRecoveryProviderMarker, err := transcript.NewMarker(
			transcript.MarkerProviderFailure,
			"Provider auth failed before runtime recovery.",
			occurredAt.Add(-750*time.Millisecond),
			map[string]any{"failure_kind": string(store.FailureProviderAuth)},
		)
		if err != nil {
			t.Fatalf("transcript.NewMarker(preRecoveryProvider) error = %v", err)
		}
		markerEntry := func(id string, sequence int64, eventType string, marker transcript.Marker) transcript.Entry {
			t.Helper()
			normalized := marker.Normalize()
			return transcript.Entry{
				Message: transcript.UIMessage{
					ID:   id,
					Role: transcript.UIRoleSystem,
					Parts: []transcript.UIMessagePart{{
						Type:  "text",
						Text:  normalized.Summary,
						State: "done",
					}},
				},
				Sequence:  sequence,
				EventType: eventType,
				Marker:    &normalized,
			}
		}

		var transcriptPageCalls atomic.Int64
		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return testutil.NewSessionInfo("sess-a"), nil
			},
			TranscriptPageFn: func(
				_ context.Context,
				id string,
				query transcript.PageQuery,
			) (transcript.Page, error) {
				transcriptPageCalls.Add(1)
				if id != "sess-a" {
					t.Fatalf("TranscriptPage() id = %q, want sess-a", id)
				}
				if query.Limit != 500 {
					t.Fatalf("TranscriptPage() query = %#v, want single bounded recap read limit 500", query)
				}
				return transcript.Page{Entries: []transcript.Entry{
					markerEntry(
						"marker-provider-before-recovery",
						1,
						events.TranscriptMarkerCreated,
						preRecoveryProviderMarker,
					),
					markerEntry("marker-open", 2, events.TranscriptMarkerCreated, openMarker),
					markerEntry("marker-recovered", 3, events.TranscriptMarkerCreated, recoveredMarker),
					markerEntry("marker-provider", 4, events.TranscriptMarkerCreated, providerMarker),
					markerEntry("marker-redacted", 5, events.TranscriptMarkerRedacted, marker),
					{
						Message: transcript.UIMessage{
							ID:   "msg-1",
							Role: "assistant",
							Parts: []transcript.UIMessagePart{{
								Type:  "text",
								Text:  "hello",
								State: "done",
							}},
						},
						Sequence: 10,
					},
				}, Generation: 2, MaxSequence: 12}, nil
			},
			EventsFn: func(_ context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error) {
				t.Fatalf("Events() called with id=%q query=%#v; recap must use one transcript read", id, query)
				return nil, nil
			},
			InputQueueFn: func(_ context.Context, id string) (session.InputQueueSummary, error) {
				if id != "sess-a" {
					t.Fatalf("InputQueueSummary() id = %q, want sess-a", id)
				}
				return session.InputQueueSummary{QueueGeneration: 7, PendingInputs: 2}, nil
			},
		}
		observer := testutil.StubObserver{
			QueryEventsFn: func(_ context.Context, query store.EventSummaryQuery) ([]store.EventSummary, error) {
				t.Fatalf("QueryEvents() called with query=%#v; recap markers must come from transcript entries", query)
				return nil, nil
			},
		}

		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/recap?limit=1",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("recap status = %d body=%s, want %d", response.Code, response.Body.String(), http.StatusOK)
		}

		var payload contract.SessionRecapResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(recap response) error = %v", err)
		}
		if got, want := len(payload.Recap.RecentMarkers), 5; got != want {
			t.Fatalf("len(recent_markers) = %d, want %d", got, want)
		}
		wantMarkerKinds := []string{
			transcript.MarkerPromptInterrupted,
			transcript.MarkerProviderFailure,
			transcript.MarkerSessionRecovered,
			transcript.MarkerSessionUnhealthy,
			transcript.MarkerProviderFailure,
		}
		for index, want := range wantMarkerKinds {
			if got := payload.Recap.RecentMarkers[index].Kind; got != want {
				t.Fatalf("recent_markers[%d].Kind = %q, want %q", index, got, want)
			}
		}
		if got, want := payload.Recap.PendingInputs, 2; got != want {
			t.Fatalf("pending_inputs = %d, want %d", got, want)
		}
		if got, want := payload.Recap.PendingMarkers, 2; got != want {
			t.Fatalf("pending_markers = %d, want %d", got, want)
		}
		if got, want := len(payload.Recap.RecentMessages), 1; got != want {
			t.Fatalf("len(recent_messages) = %d, want %d", got, want)
		}
		if got, want := payload.Recap.RecentMessages[0].Parts[0].Text, "hello"; got != want {
			t.Fatalf("recent_messages[0].parts[0].text = %q, want %q", got, want)
		}
		if got, want := payload.Recap.Snapshot.QueueGeneration, int64(7); got != want {
			t.Fatalf("snapshot.queue_generation = %d, want %d", got, want)
		}
		if got, want := payload.Recap.Snapshot.EventCursor, int64(12); got != want {
			t.Fatalf("snapshot.event_cursor = %d, want %d", got, want)
		}
		if got, want := payload.Recap.Snapshot.Consistency, "persisted_reads"; got != want {
			t.Fatalf("snapshot.consistency = %q, want %q", got, want)
		}
		if got, want := transcriptPageCalls.Load(), int64(1); got != want {
			t.Fatalf("TranscriptPage() calls = %d, want %d", got, want)
		}
	})
}

func TestSessionUsageEndpoint(t *testing.T) {
	t.Parallel()
	t.Run("Should read context through one snapshot per usage request", func(t *testing.T) {
		t.Parallel()
		reads := 0
		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) { return testutil.NewSessionInfo("sess-a"), nil },
			ContextEventsFn: func(_ context.Context, id string) (session.ContextEvents, error) {
				if id != "sess-a" {
					t.Fatalf("context session=%q", id)
				}
				reads++
				return session.ContextEvents{
					WorkTime: contextusage.WorkTime{
						ActiveDurationMS: 120000, TurnCount: 2, LastCompletedTurnID: "turn-a",
					},
					Usage: []session.UsageEventEnvelope{{
						Sequence: 7, TurnID: "turn-a", Usage: acp.TokenUsage{ContextUsed: new(int64(42))},
					}},
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		for _, suffix := range []string{"usage", "usage/turns"} {
			response := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/workspaces/ws-workspace/sessions/sess-a/"+suffix,
				nil,
			)
			if suffix == "usage" && !strings.Contains(response.Body.String(), `"active_duration_ms":120000`) {
				t.Fatalf("work time missing from usage: %s", response.Body.String())
			}
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "42") {
				t.Fatalf("%s status=%d, body=%s", suffix, response.Code, response.Body.String())
			}
		}
		if reads != 2 {
			t.Fatalf("context snapshot reads=%d, want one per request", reads)
		}
	})
	t.Run(
		"Should expose freshness cause only until a same-turn occupancy report and optional marker after",
		func(t *testing.T) {
			t.Parallel()
			for _, fresh := range []bool{false, true} {
				t.Run(fmt.Sprintf("Should preserve optional fields when fresh=%t", fresh), func(t *testing.T) {
					t.Parallel()
					manager := &usageBoundarySessionManager{
						StatusFn: func(context.Context, string) (*session.Info, error) { return testutil.NewSessionInfo("sess-a"), nil },
						UsageEventsFn: func(context.Context, string) ([]session.UsageEventEnvelope, error) {
							rows := []session.UsageEventEnvelope{
								{Sequence: 10, TurnID: "A", Usage: acp.TokenUsage{ContextUsed: new(int64(80))}},
								{Sequence: 13, TurnID: "A", Usage: acp.TokenUsage{TotalTokens: new(int64(10))}},
							}
							if fresh {
								rows = append(
									rows,
									session.UsageEventEnvelope{
										Sequence: 14,
										TurnID:   "A",
										Usage:    acp.TokenUsage{ContextUsed: new(int64(0))},
									},
								)
							}
							return rows, nil
						},
						CompactionsFn: func(context.Context, string) ([]session.CompactionEnvelope, error) {
							marker := session.CompactionEnvelope{
								Sequence: 20,
								TurnID:   "A",
								Status:   "failed",
								Payload:  session.CompactionFiredPayload{CompactionID: "c1"},
							}
							if fresh {
								marker.ContextAfter = &contextusage.ContextAfter{Used: 0, Sequence: 14}
							}
							return []session.CompactionEnvelope{marker}, nil
						},
					}
					fixture := newHandlerFixture(
						t,
						&manager.StubSessionManager,
						testutil.StubObserver{},
						testutil.StubWorkspaceService{},
					)
					fixture.Handlers.Sessions = manager
					response := performRequest(
						t,
						fixture.Engine,
						http.MethodGet,
						"/workspaces/ws-workspace/sessions/sess-a/usage",
						nil,
					)
					if response.Code != http.StatusOK {
						t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
					}
					var payload contract.SessionUsageResponse
					if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
						t.Fatal(err)
					}
					c := payload.Usage.Context
					if fresh {
						if c.State != contract.SessionContextStateReported || c.ClearedBy != nil || c.Used == nil ||
							*c.Used != 0 ||
							strings.Contains(response.Body.String(), "cleared_by") {
							t.Fatalf("fresh context=%#v body=%s", c, response.Body.String())
						}
					} else if c.State != contract.SessionContextStateUnknown || c.ClearedBy == nil || c.ClearedBy.CompactionID != "c1" || c.ClearedBy.Sequence != 12 {
						t.Fatalf("cleared context=%#v", c)
					}
					response = performRequest(
						t,
						fixture.Engine,
						http.MethodGet,
						"/workspaces/ws-workspace/sessions/sess-a/usage/turns",
						nil,
					)
					if response.Code != http.StatusOK {
						t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
					}
					var turns contract.SessionUsageTurnsResponse
					if err := json.Unmarshal(response.Body.Bytes(), &turns); err != nil {
						t.Fatal(err)
					}
					if len(turns.Compactions) != 1 {
						t.Fatalf("markers=%#v", turns.Compactions)
					}
					after := turns.Compactions[0].ContextAfter
					if fresh {
						if after == nil || after.Used != 0 || after.Sequence != 14 || after.Size != nil {
							t.Fatalf("after=%#v", after)
						}
						var body struct {
							Compactions []map[string]json.RawMessage `json:"compactions"`
						}
						if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
							t.Fatal(err)
						}
						var fields map[string]json.RawMessage
						if err := json.Unmarshal(body.Compactions[0]["context_after"], &fields); err != nil {
							t.Fatal(err)
						}
						if _, exists := fields["size"]; exists {
							t.Fatalf("unknown after size serialized: %s", response.Body.String())
						}
					} else if after != nil || strings.Contains(response.Body.String(), "context_after") {
						t.Fatalf("absent after fabricated: %s", response.Body.String())
					}
				})
			}
		},
	)

	t.Run(
		"Should distinguish reported unknown and unavailable context while retaining aggregate cache counts",
		func(t *testing.T) {
			t.Parallel()
			at := time.Date(2026, 9, 11, 10, 0, 0, 0, time.UTC)
			for _, tc := range []struct {
				name, golden string
				usage        []session.UsageEventEnvelope
				failure      error
			}{
				{name: "Should serve unknown context without invented numbers", golden: "usage-unknown.json"},
				{name: "Should retain aggregate on a failed ledger read", golden: "usage-unavailable.json", failure: errors.New("ledger unavailable")},
				{name: "Should report the current ledger observation", golden: "usage.json", usage: []session.UsageEventEnvelope{{Sequence: 10, At: at, TurnID: "turn-A", Usage: acp.TokenUsage{ContextUsed: new(int64(80)), ContextSize: new(int64(100))}}}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					manager := &testutil.StubSessionManager{
						StatusFn:      func(context.Context, string) (*session.Info, error) { return testutil.NewSessionInfo("sess-a"), nil },
						UsageEventsFn: func(context.Context, string) ([]session.UsageEventEnvelope, error) { return tc.usage, tc.failure },
					}
					observer := testutil.StubObserver{
						QueryTokenStatsFn: func(context.Context, store.TokenStatsQuery) ([]store.TokenStats, error) {
							return []store.TokenStats{
								{
									InputTokens:      new(int64(10)),
									CacheReadTokens:  new(int64(4)),
									CacheWriteTokens: new(int64(5)),
									TurnCount:        1,
									CostStatus:       "unknown",
									CostSource:       "none",
								},
							}, nil
						},
					}
					fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
					response := performRequest(
						t,
						fixture.Engine,
						http.MethodGet,
						"/workspaces/ws-workspace/sessions/sess-a/usage",
						nil,
					)
					if response.Code != http.StatusOK {
						t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
					}
					assertSessionContextGolden(t, tc.golden, response.Body.Bytes())
					if tc.failure != nil {
						turns := performRequest(
							t,
							fixture.Engine,
							http.MethodGet,
							"/workspaces/ws-workspace/sessions/sess-a/usage/turns",
							nil,
						)
						if turns.Code != http.StatusInternalServerError ||
							!strings.Contains(turns.Body.String(), "ledger unavailable") {
							t.Fatalf("turns failure=%d %s", turns.Code, turns.Body.String())
						}
					}
				})
			}
		},
	)
	t.Run("Should fill only the missing window from the catalog without enabling compaction", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
			info := testutil.NewSessionInfo("sess-a")
			info.Provider = "claude"
			info.Model = "model-a"
			return info, nil
		}, UsageEventsFn: func(context.Context, string) ([]session.UsageEventEnvelope, error) {
			return []session.UsageEventEnvelope{
				{Sequence: 10, TurnID: "A", Usage: acp.TokenUsage{ContextUsed: new(int64(80))}},
			}, nil
		}}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.ContextWindowResolver = sessionContextWindowFunc(
			func(_ context.Context, provider, model string) (*int64, error) {
				if provider != "claude" || model != "model-a" {
					t.Fatalf("catalog identity = %s/%s", provider, model)
				}
				return new(int64(100)), nil
			},
		)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/usage",
			nil,
		)
		var payload contract.SessionUsageResponse
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		c := payload.Usage.Context
		if c.State != contract.SessionContextStateEstimatedSize || c.Size == nil || *c.Size != 100 ||
			c.SizeSource != "catalog" {
			t.Fatalf("catalog context=%#v", c)
		}
	})
	t.Run("Should expose usage and delivery turn union with native compaction lifecycle facts", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 9, 11, 10, 0, 0, 0, time.UTC)
		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				info := testutil.NewSessionInfo("sess-a")
				info.State = session.StateStopped
				return info, nil
			},
			UsageEventsFn: func(context.Context, string) ([]session.UsageEventEnvelope, error) {
				return []session.UsageEventEnvelope{
					{
						Sequence: 9,
						At:       at,
						TurnID:   "A",
						Usage:    acp.TokenUsage{ContextUsed: new(int64(80)), Timestamp: at},
					},
					{
						Sequence: 77,
						At:       at,
						TurnID:   "D",
						Usage:    acp.TokenUsage{InputTokens: new(int64(10)), Timestamp: at},
					},
				}, nil
			},
			DeliveriesFn: func(context.Context, string) ([]session.DeliveryEventEnvelope, error) {
				return []session.DeliveryEventEnvelope{
					{
						Sequence: 3,
						At:       at,
						Manifest: acp.DeliveryManifest{
							TurnID:   "A",
							SentAt:   at,
							Estimate: "bytes_div_4",
							Spans: []acp.DeliveredSpan{
								{Key: "skills", Kind: "text", Bytes: 80, Tokens: new(int64(20))},
							},
						},
					},
					{
						Sequence: 58,
						At:       at,
						Manifest: acp.DeliveryManifest{
							TurnID:   "C",
							SentAt:   at,
							Estimate: "bytes_div_4",
							Spans: []acp.DeliveredSpan{
								{
									Key:          "skills",
									Kind:         "text",
									Bytes:        32,
									Tokens:       new(int64(8)),
									Unchanged:    true,
									StartupDedup: true,
								},
								{Key: "attachment", Kind: "binary", Bytes: 1024, Name: "screenshot.png"},
							},
						},
					},
				}, nil
			},
			CompactionsFn: func(context.Context, string) ([]session.CompactionEnvelope, error) {
				return []session.CompactionEnvelope{
					{
						Sequence: 40,
						At:       at,
						TurnID:   "B",
						Status:   "completed",
						Payload: session.CompactionFiredPayload{
							CompactionID: "compact-B", Trigger: "agent",
							ContextUsed: new(int64(85)), ContextSize: new(int64(100)),
						},
					},
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/usage/turns",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		assertSessionContextGolden(t, "usage-turns.json", response.Body.Bytes())
		response = performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/wrong-workspace/sessions/sess-a/usage/turns",
			nil,
		)
		if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "not found") {
			t.Fatalf("cross-workspace status=%d body=%s", response.Code, response.Body.String())
		}
	})

	int64Ptr := func(v int64) *int64 { return &v }
	float64Ptr := func(v float64) *float64 { return &v }
	stringPtr := func(v string) *string { return &v }

	t.Run("Should return aggregated token usage summed across agent rows", func(t *testing.T) {
		t.Parallel()

		var usageCalls atomic.Int64
		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return testutil.NewSessionInfo("sess-a"), nil
			},
		}
		observer := testutil.StubObserver{
			QueryTokenStatsFn: func(_ context.Context, query store.TokenStatsQuery) ([]store.TokenStats, error) {
				usageCalls.Add(1)
				if query.SessionID != "sess-a" {
					t.Fatalf("QueryTokenStats() session id = %q, want sess-a", query.SessionID)
				}
				return []store.TokenStats{
					{
						SessionID:    "sess-a",
						AgentName:    "coder",
						InputTokens:  int64Ptr(100),
						OutputTokens: int64Ptr(40),
						TotalTokens:  int64Ptr(140),
						TotalCost:    float64Ptr(0.02),
						CostCurrency: stringPtr("USD"),
						CostStatus:   "estimated",
						CostSource:   "catalog_config",
						TurnCount:    2,
					},
					{
						SessionID:    "sess-a",
						AgentName:    "helper",
						InputTokens:  int64Ptr(10),
						OutputTokens: int64Ptr(5),
						TotalTokens:  int64Ptr(15),
						TotalCost:    float64Ptr(0.01),
						CostCurrency: stringPtr("USD"),
						CostStatus:   "estimated",
						CostSource:   "catalog_config",
						TurnCount:    1,
					},
				}, nil
			},
		}

		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/usage",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("usage status = %d body=%s, want %d", response.Code, response.Body.String(), http.StatusOK)
		}

		var payload contract.SessionUsageResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(usage response) error = %v", err)
		}
		if got := payload.Usage.InputTokens; got == nil || *got != 110 {
			t.Fatalf("usage.input_tokens = %v, want 110", got)
		}
		if got := payload.Usage.OutputTokens; got == nil || *got != 45 {
			t.Fatalf("usage.output_tokens = %v, want 45", got)
		}
		if got := payload.Usage.TotalTokens; got == nil || *got != 155 {
			t.Fatalf("usage.total_tokens = %v, want 155", got)
		}
		if got := payload.Usage.TotalCost; got == nil || *got < 0.0299 || *got > 0.0301 {
			t.Fatalf("usage.total_cost = %v, want ~0.03", got)
		}
		if got, want := payload.Usage.CostCurrency, "USD"; got != want {
			t.Fatalf("usage.cost_currency = %q, want %q", got, want)
		}
		if payload.Usage.CostStatus != "estimated" || payload.Usage.CostSource != "catalog_config" {
			t.Fatalf(
				"usage cost provenance = %q/%q, want estimated/catalog_config",
				payload.Usage.CostStatus,
				payload.Usage.CostSource,
			)
		}
		if got, want := payload.Usage.TurnCount, int64(3); got != want {
			t.Fatalf("usage.turn_count = %d, want %d", got, want)
		}
		wantPayload := contract.SessionUsagePayload{
			InputTokens: int64Ptr(110), OutputTokens: int64Ptr(45), TotalTokens: int64Ptr(155),
			TotalCost: float64Ptr(0.03), CostCurrency: "USD", CostStatus: "estimated", CostSource: "catalog_config",
			TurnCount: 3, Context: payload.Usage.Context, WorkTime: payload.Usage.WorkTime,
		}
		// The existing context and work-time derivation is independent of token aggregation.
		if payload.Usage.TotalCost != nil {
			wantPayload.TotalCost = payload.Usage.TotalCost
		}
		if !reflect.DeepEqual(payload.Usage, wantPayload) {
			t.Fatalf("usage payload = %#v, want %#v", payload.Usage, wantPayload)
		}
		if got, want := usageCalls.Load(), int64(1); got != want {
			t.Fatalf("QueryTokenStats() calls = %d, want %d", got, want)
		}
	})

	t.Run("Should omit aggregate cost when token stats use mixed currencies", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return testutil.NewSessionInfo("sess-a"), nil
			},
		}
		observer := testutil.StubObserver{
			QueryTokenStatsFn: func(_ context.Context, query store.TokenStatsQuery) ([]store.TokenStats, error) {
				if query.SessionID != "sess-a" {
					t.Fatalf("QueryTokenStats() session id = %q, want sess-a", query.SessionID)
				}
				return []store.TokenStats{
					{
						SessionID:    "sess-a",
						AgentName:    "coder",
						InputTokens:  int64Ptr(100),
						TotalTokens:  int64Ptr(100),
						TotalCost:    float64Ptr(0.02),
						CostCurrency: stringPtr("USD"),
						CostStatus:   "actual",
						CostSource:   "agent_reported",
						TurnCount:    2,
					},
					{
						SessionID:    "sess-a",
						AgentName:    "helper",
						OutputTokens: int64Ptr(25),
						TotalTokens:  int64Ptr(25),
						TotalCost:    float64Ptr(0.03),
						CostCurrency: stringPtr("EUR"),
						CostStatus:   "actual",
						CostSource:   "agent_reported",
						TurnCount:    1,
					},
				}, nil
			},
		}

		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/usage",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("usage status = %d body=%s, want %d", response.Code, response.Body.String(), http.StatusOK)
		}

		var payload contract.SessionUsageResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(usage response) error = %v", err)
		}
		if got := payload.Usage.TotalTokens; got == nil || *got != 125 {
			t.Fatalf("usage.total_tokens = %v, want 125", got)
		}
		if got := payload.Usage.TotalCost; got != nil {
			t.Fatalf("usage.total_cost = %v, want nil for mixed currencies", got)
		}
		if got := payload.Usage.CostCurrency; got != "" {
			t.Fatalf("usage.cost_currency = %q, want empty for mixed currencies", got)
		}
		if payload.Usage.CostStatus != "unknown" || payload.Usage.CostSource != "none" {
			t.Fatalf(
				"usage cost provenance = %q/%q, want fail-closed unknown/none",
				payload.Usage.CostStatus,
				payload.Usage.CostSource,
			)
		}
		if got, want := payload.Usage.TurnCount, int64(3); got != want {
			t.Fatalf("usage.turn_count = %d, want %d", got, want)
		}
	})

	t.Run("Should return included without fabricating an amount for native CLI usage", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return testutil.NewSessionInfo("sess-a"), nil
			},
		}
		observer := testutil.StubObserver{
			QueryTokenStatsFn: func(context.Context, store.TokenStatsQuery) ([]store.TokenStats, error) {
				return []store.TokenStats{{
					SessionID:   "sess-a",
					AgentName:   "coder",
					TotalTokens: int64Ptr(25),
					CostStatus:  "included",
					CostSource:  "none",
					TurnCount:   1,
				}}, nil
			},
		}

		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/usage",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("usage status = %d body=%s, want %d", response.Code, response.Body.String(), http.StatusOK)
		}

		var payload contract.SessionUsageResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(usage response) error = %v", err)
		}
		if payload.Usage.TotalCost != nil || payload.Usage.CostCurrency != "" ||
			payload.Usage.CostStatus != "included" || payload.Usage.CostSource != "none" {
			t.Fatalf("included usage = %#v, want included/none without amount", payload.Usage)
		}
	})

	t.Run("Should return an empty usage summary when no token stats exist", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return testutil.NewSessionInfo("sess-a"), nil
			},
		}
		observer := testutil.StubObserver{
			QueryTokenStatsFn: func(context.Context, store.TokenStatsQuery) ([]store.TokenStats, error) {
				return nil, nil
			},
		}

		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/usage",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("usage status = %d body=%s, want %d", response.Code, response.Body.String(), http.StatusOK)
		}

		var payload contract.SessionUsageResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(usage response) error = %v", err)
		}
		if payload.Usage.InputTokens != nil || payload.Usage.OutputTokens != nil ||
			payload.Usage.TotalTokens != nil || payload.Usage.TotalCost != nil {
			t.Fatalf("empty usage carried token/cost values: %#v", payload.Usage)
		}
		if got, want := payload.Usage.TurnCount, int64(0); got != want {
			t.Fatalf("usage.turn_count = %d, want %d", got, want)
		}
	})

	t.Run("Should return 404 for an unknown session", func(t *testing.T) {
		t.Parallel()

		var usageCalls atomic.Int64
		manager := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return nil, session.ErrSessionNotFound
			},
		}
		observer := testutil.StubObserver{
			QueryTokenStatsFn: func(context.Context, store.TokenStatsQuery) ([]store.TokenStats, error) {
				usageCalls.Add(1)
				return nil, nil
			},
		}

		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/does-not-exist/usage",
			nil,
		)
		if response.Code != http.StatusNotFound {
			t.Fatalf("usage status = %d body=%s, want %d", response.Code, response.Body.String(), http.StatusNotFound)
		}
		if got := usageCalls.Load(); got != 0 {
			t.Fatalf("QueryTokenStats() calls = %d, want 0 for unknown session", got)
		}
	})
}

func TestLogsEndpointsRequireObserver(t *testing.T) {
	t.Parallel()

	t.Run("Should return service unavailable when observer is missing", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Observer = nil

		for _, path := range []string{
			"/logs?workspace_id=ws-workspace",
			"/logs/stream?workspace_id=ws-workspace",
		} {
			response := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
			if response.Code != http.StatusServiceUnavailable {
				t.Fatalf(
					"%s status = %d, want %d; body=%s",
					path,
					response.Code,
					http.StatusServiceUnavailable,
					response.Body.String(),
				)
			}
			if !strings.Contains(response.Body.String(), "observer is required") {
				t.Fatalf("%s body = %q, want observer error", path, response.Body.String())
			}
		}
	})
}

func TestBaseHandlersStreamingAndObserveEndpoints(t *testing.T) {
	t.Parallel()

	t.Run("Should stream a durable instance report through the HTTP route", func(t *testing.T) {
		t.Parallel()
		done := make(chan struct{})
		var calls atomic.Int32
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) { return testutil.NewSessionInfo(id), nil },
			EventsFn: func(_ context.Context, id string, _ store.EventQuery) ([]store.SessionEvent, error) {
				if calls.Add(1) != 1 {
					close(done)
					return nil, nil
				}
				return []store.SessionEvent{
					{
						ID:        "report:arpt-http",
						SessionID: id,
						Sequence:  1,
						TurnID:    "report:arpt-http",
						Type:      "session.report",
						AgentName: "coder",
						Content:   `{"report_id":"arpt-http","instance_id":"ainst-http","kind":"failure","payload":{"reason":"failed","detail":"triage failed"},"created_at":"2026-11-01T00:00:00Z"}`,
						Timestamp: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
					},
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.SetStreamDone(done)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream?frames=raw&limit=200",
			nil,
		)
		if response.Code != http.StatusOK ||
			!strings.Contains(response.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatalf("HTTP stream: %d %v", response.Code, response.Header())
		}
		body := response.Body.String()
		if !strings.Contains(body, "session.report") || !strings.Contains(body, "arpt-http") ||
			!strings.Contains(body, "ainst-http") {
			t.Fatalf("missing report in SSE: %s", body)
		}
	})

	t.Run("Should stream session events and expose observe endpoints", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		var sessionCalls atomic.Int32
		var observeCalls atomic.Int32
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return testutil.NewSessionInfo(id), nil
			},
			EventsFn: func(_ context.Context, id string, _ store.EventQuery) ([]store.SessionEvent, error) {
				switch sessionCalls.Add(1) {
				case 1:
					return []store.SessionEvent{{
						ID:        "ev-1",
						SessionID: id,
						Sequence:  1,
						TurnID:    "turn-1",
						Type:      "agent_message",
						AgentName: "coder",
						Content:   `{"text":"hello"}`,
						Timestamp: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
					}}, nil
				case 2:
					close(done)
					return []store.SessionEvent{{
						ID:        "ev-2",
						SessionID: id,
						Sequence:  2,
						TurnID:    "turn-1",
						Type:      "done",
						AgentName: "coder",
						Content:   `{"stop_reason":"end_turn"}`,
						Timestamp: time.Date(2026, 4, 3, 12, 0, 1, 0, time.UTC),
					}}, nil
				default:
					return nil, nil
				}
			},
			ListAllFn: func(context.Context) ([]*session.Info, error) {
				return []*session.Info{testutil.NewSessionInfo("sess-a")}, nil
			},
		}
		observer := testutil.StubObserver{
			QueryEventsFn: func(_ context.Context, _ store.EventSummaryQuery) ([]store.EventSummary, error) {
				call := observeCalls.Add(1)
				ts := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
				switch call {
				case 1:
					return []store.EventSummary{
						{ID: "sum-1", SessionID: "sess-a", Type: "agent_message", AgentName: "coder", Timestamp: ts},
					}, nil
				case 2:
					return []store.EventSummary{
						{
							ID:        "sum-2",
							SessionID: "sess-a",
							Type:      "done",
							AgentName: "coder",
							Timestamp: ts.Add(time.Second),
						},
					}, nil
				default:
					return nil, nil
				}
			},
			HealthFn: func(context.Context) (observe.Health, error) {
				return observe.Health{Status: "ok", ActiveSessions: 1, Version: "dev"}, nil
			},
		}

		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		fixture.Handlers.SetStreamDone(done)

		streamResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream?frames=raw&limit=200",
			nil,
		)
		if streamResp.Code != http.StatusOK {
			t.Fatalf("stream status = %d, want %d", streamResp.Code, http.StatusOK)
		}
		if records := testutil.ParseSSE(t, streamResp.Body.String()); len(records) < 2 {
			t.Fatalf("stream records = %d, want at least 2", len(records))
		}

		observeResp := performRequest(t, fixture.Engine, http.MethodGet, "/logs?workspace_id=ws-workspace", nil)
		if observeResp.Code != http.StatusOK {
			t.Fatalf("observe status = %d, want %d", observeResp.Code, http.StatusOK)
		}

		statusResp := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
		if statusResp.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", statusResp.Code, http.StatusOK)
		}

		doctorResp := performRequest(t, fixture.Engine, http.MethodGet, "/doctor", nil)
		if doctorResp.Code != http.StatusOK {
			t.Fatalf("doctor = %d, want %d", doctorResp.Code, http.StatusOK)
		}
	})

	t.Run("Should log stream lifecycle and catch-up metrics", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		close(done)
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return testutil.NewSessionInfo(id), nil
			},
			EventsFn: func(_ context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error) {
				if id != "sess-a" {
					t.Fatalf("Events() id = %q, want sess-a", id)
				}
				if query.AfterSequence != 3 {
					t.Fatalf("Events() AfterSequence = %d, want 3", query.AfterSequence)
				}
				return []store.SessionEvent{{
					ID:        "event-4",
					SessionID: "sess-a",
					Sequence:  4,
					TurnID:    "turn-4",
					Type:      events.ACPAgentMessage,
					AgentName: "coder",
					Content:   `{"type":"agent_message","content":"hello"}`,
					Timestamp: time.Date(2026, 4, 3, 12, 0, 2, 0, time.UTC),
				}}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		var logs bytes.Buffer
		fixture.Handlers.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{
			Level: slog.LevelDebug,
		}))
		fixture.Handlers.SetStreamDone(done)

		streamResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream?frames=raw&after_sequence=3",
			nil,
		)
		if streamResp.Code != http.StatusOK {
			t.Fatalf("stream status = %d, want %d; body=%s", streamResp.Code, http.StatusOK, streamResp.Body.String())
		}
		records := testutil.ParseSSE(t, streamResp.Body.String())
		if got := len(records); got == 0 {
			t.Fatal("stream records = 0, want raw catch-up event")
		}
		logOutput := logs.String()
		for _, want := range []string{
			`"msg":"api: session stream opened"`,
			`"msg":"api: session stream closed"`,
			`"session_id":"sess-a"`,
			`"workspace_id":"ws-workspace"`,
			`"frame_mode":"raw"`,
			`"cursor":3`,
			`"catch_up_batch_size":1`,
			`"active_streams":1`,
		} {
			if !strings.Contains(logOutput, want) {
				t.Fatalf("stream logs missing %s in %s", want, logOutput)
			}
		}
	})

	t.Run("Should skip unused raw event read for transcript snapshot streams", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		close(done)
		var eventsCalls atomic.Int32
		emitted := make([]acp.AgentEvent, 0, 1)
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				info := testutil.NewSessionInfo(id)
				info.TranscriptEpoch = 3
				return info, nil
			},
			EventsFn: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
				eventsCalls.Add(1)
				return nil, nil
			},
			TranscriptPageFn: func(_ context.Context, id string, query transcript.PageQuery) (transcript.Page, error) {
				if id != "sess-a" || query.Limit <= 0 || query.BeforeSequence != 0 {
					t.Fatalf("TranscriptPage() call = %q %#v, want bounded tail read", id, query)
				}
				return transcript.Page{Epoch: 3,
					Entries: []transcript.Entry{{
						StartSequence: 7,
						Sequence:      7,
						Message: transcript.UIMessage{
							ID:   "msg-7",
							Role: transcript.UIRoleAssistant,
							Parts: []transcript.UIMessagePart{{
								Type:  "text",
								Text:  "snapshot",
								State: "done",
							}},
						},
					}},
					Generation:         4,
					MaxSequence:        7,
					HasOlder:           true,
					NextBeforeSequence: 7,
				}, nil
			},
		}
		observer := testutil.StubObserver{
			OnAgentEventFn: func(_ context.Context, sessionID string, event acp.AgentEvent) {
				if sessionID != "sess-a" {
					t.Fatalf("OnAgentEvent() session id = %q, want sess-a", sessionID)
				}
				emitted = append(emitted, event)
			},
		}
		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		fixture.Handlers.SetStreamDone(done)

		streamResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream?frames=transcript",
			nil,
		)
		if streamResp.Code != http.StatusOK {
			t.Fatalf("stream status = %d, want %d; body=%s", streamResp.Code, http.StatusOK, streamResp.Body.String())
		}
		if got := eventsCalls.Load(); got != 0 {
			t.Fatalf("Events() calls = %d, want 0 for transcript snapshot mode", got)
		}
		records := testutil.ParseSSE(t, streamResp.Body.String())
		if got := len(records); got == 0 {
			t.Fatal("stream records = 0, want snapshot")
		}
		if got := records[0].Event; got != contract.SessionStreamEventTranscriptSnapshot {
			t.Fatalf("first stream event = %q, want %q", got, contract.SessionStreamEventTranscriptSnapshot)
		}
		if got, want := len(emitted), 1; got != want {
			t.Fatalf("emitted events len = %d, want %d", got, want)
		}
		if got := emitted[0].Type; got != events.SessionStreamSnapshotServed {
			t.Fatalf("emitted event type = %q, want %q", got, events.SessionStreamSnapshotServed)
		}
		var eventPayload struct {
			WorkspaceID        string `json:"workspace_id"`
			SessionID          string `json:"session_id"`
			Epoch              int64  `json:"epoch"`
			Generation         int64  `json:"generation"`
			Reset              bool   `json:"reset"`
			Reason             string `json:"reason"`
			MaxSequence        int64  `json:"max_sequence"`
			HasOlder           bool   `json:"has_older"`
			NextBeforeSequence int64  `json:"next_before_sequence"`
		}
		if err := json.Unmarshal(emitted[0].Raw, &eventPayload); err != nil {
			t.Fatalf("json.Unmarshal(snapshot event raw) error = %v raw=%s", err, string(emitted[0].Raw))
		}
		if eventPayload.WorkspaceID != "ws-workspace" ||
			eventPayload.SessionID != "sess-a" ||
			eventPayload.Epoch != 3 ||
			eventPayload.Generation != 4 ||
			eventPayload.Reason != "" ||
			eventPayload.MaxSequence != 7 ||
			!eventPayload.HasOlder ||
			eventPayload.NextBeforeSequence != 7 ||
			eventPayload.Reset {
			t.Fatalf("snapshot served event payload = %#v", eventPayload)
		}
	})

	t.Run("Should drain materialized changes on a valid fenced reconnect", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		close(done)
		var eventsCalls atomic.Int32
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				// Idle background session: still active, no in-flight turn.
				info := testutil.NewSessionInfo(id)
				info.TranscriptEpoch = 2
				return info, nil
			},
			EventsFn: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
				// The stale cursor's incremental catch-up is empty for an idle session; snapshot
				// mode must not depend on it, so Events must never be read for the initial frame.
				eventsCalls.Add(1)
				return nil, nil
			},
			TranscriptPageFn: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
				t.Fatal("TranscriptPage() should not be called for a valid reconnect")
				return transcript.Page{}, nil
			},
			TranscriptChangesFn: func(
				_ context.Context,
				id string,
				query transcript.ChangeQuery,
			) (transcript.ChangePage, error) {
				if id != "sess-a" || query.AfterSequence != 3 || query.Limit <= 0 {
					t.Fatalf("TranscriptChanges() call = %q %#v, want changes after 3", id, query)
				}
				return transcript.ChangePage{Epoch: 2,
					Entries: []transcript.Entry{{
						StartSequence: 2,
						Sequence:      6,
						Message: transcript.UIMessage{
							ID:   "repaired-entry",
							Role: transcript.UIRoleAssistant,
						},
					}},
					Generation:  4,
					MaxSequence: 6,
					NextAfter:   6,
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.SetStreamDone(done)

		streamResp := testutil.PerformRequestWithHeaders(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream?frames=transcript&epoch=2&generation=4",
			nil,
			map[string]string{"Last-Event-ID": "3"},
		)
		if streamResp.Code != http.StatusOK {
			t.Fatalf("stream status = %d, want %d; body=%s", streamResp.Code, http.StatusOK, streamResp.Body.String())
		}
		records := testutil.ParseSSE(t, streamResp.Body.String())
		if len(records) == 0 {
			t.Fatal("stream records = 0, want a transcript delta on reconnect")
		}
		if got := records[0].Event; got != contract.SessionStreamEventTranscriptDelta {
			t.Fatalf("first stream event = %q, want %q", got, contract.SessionStreamEventTranscriptDelta)
		}
		var delta contract.TranscriptDeltaPayload
		testutil.DecodeSSEData(t, records[0], &delta)
		if len(delta.Entries) != 1 || delta.Entries[0].StartSequence != 2 {
			t.Fatalf("delta entries = %#v, want repaired historical entry", delta.Entries)
		}
		if delta.Epoch != 2 || delta.Generation != 4 || delta.Cursor != 6 || delta.MaxSequence != 6 {
			t.Fatalf("delta fence/cursor = %#v", delta)
		}
		if records[0].ID != "6" {
			t.Fatalf("delta frame id = %q, want \"6\"", records[0].ID)
		}
		if got := eventsCalls.Load(); got != 0 {
			t.Fatalf("Events() calls = %d, want 0 — snapshot must not depend on incremental catch-up", got)
		}
	})

	t.Run("Should reject negative transcript stream query cursors", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return testutil.NewSessionInfo(id), nil
			},
			EventsFn: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
				t.Fatal("Events() should not be called for invalid cursor")
				return nil, nil
			},
			TranscriptPageFn: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
				t.Fatal("TranscriptPage() should not be called for invalid cursor")
				return transcript.Page{}, nil
			},
			TranscriptChangesFn: func(context.Context, string, transcript.ChangeQuery) (transcript.ChangePage, error) {
				t.Fatal("TranscriptChanges() should not be called for invalid cursor")
				return transcript.ChangePage{}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})

		streamResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream?after_sequence=-1",
			nil,
		)
		if streamResp.Code != http.StatusBadRequest {
			t.Fatalf(
				"stream negative cursor status = %d, want %d; body=%s",
				streamResp.Code,
				http.StatusBadRequest,
				streamResp.Body.String(),
			)
		}
		if !strings.Contains(streamResp.Body.String(), "invalid event after sequence -1") {
			t.Fatalf("stream negative cursor body = %q, want invalid cursor message", streamResp.Body.String())
		}
	})

	t.Run("Should reject negative transcript stream last event ids", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return testutil.NewSessionInfo(id), nil
			},
			EventsFn: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
				t.Fatal("Events() should not be called for invalid Last-Event-ID")
				return nil, nil
			},
			TranscriptPageFn: func(context.Context, string, transcript.PageQuery) (transcript.Page, error) {
				t.Fatal("TranscriptPage() should not be called for invalid Last-Event-ID")
				return transcript.Page{}, nil
			},
			TranscriptChangesFn: func(context.Context, string, transcript.ChangeQuery) (transcript.ChangePage, error) {
				t.Fatal("TranscriptChanges() should not be called for invalid Last-Event-ID")
				return transcript.ChangePage{}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})

		streamResp := testutil.PerformRequestWithHeaders(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream",
			nil,
			map[string]string{"Last-Event-ID": "-1"},
		)
		if streamResp.Code != http.StatusBadRequest {
			t.Fatalf(
				"stream negative Last-Event-ID status = %d, want %d; body=%s",
				streamResp.Code,
				http.StatusBadRequest,
				streamResp.Body.String(),
			)
		}
		if !strings.Contains(streamResp.Body.String(), "Last-Event-ID") {
			t.Fatalf("stream negative Last-Event-ID body = %q, want header message", streamResp.Body.String())
		}
	})

	t.Run("Should reject the removed transcript replay query", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, query := range []string{"replay=snapshot", "replay="} {
			streamResp := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/workspaces/ws-workspace/sessions/sess-a/stream?frames=transcript&"+query,
				nil,
			)
			if streamResp.Code != http.StatusBadRequest {
				t.Fatalf("stream %s status = %d, want %d", query, streamResp.Code, http.StatusBadRequest)
			}
			if !strings.Contains(streamResp.Body.String(), "replay query is no longer supported") {
				t.Fatalf("stream %s body = %q, want removed-query error", query, streamResp.Body.String())
			}
		}
	})

	t.Run("Should reject empty transcript reconnect fences", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, name := range []string{"epoch", "generation"} {
			streamResp := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/workspaces/ws-workspace/sessions/sess-a/stream?frames=transcript&"+name+"=",
				nil,
			)
			if streamResp.Code != http.StatusBadRequest {
				t.Fatalf("empty %s status = %d, want %d", name, streamResp.Code, http.StatusBadRequest)
			}
			if !strings.Contains(streamResp.Body.String(), "value is required when supplied") {
				t.Fatalf("empty %s body = %q, want required-value error", name, streamResp.Body.String())
			}
		}
	})

	t.Run("Should preserve raw stream initial replay limit and bound forward polling", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		var calls atomic.Int32
		initialSeen := make(chan store.EventQuery, 1)
		pollSeen := make(chan store.EventQuery, 1)
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return testutil.NewSessionInfo(id), nil
			},
			EventsFn: func(_ context.Context, _ string, query store.EventQuery) ([]store.SessionEvent, error) {
				switch calls.Add(1) {
				case 1:
					initialSeen <- query
					return []store.SessionEvent{{
						Sequence:  11,
						Type:      "agent_message",
						TurnID:    "turn-1",
						AgentName: "coder",
						Content:   "initial",
					}}, nil
				default:
					pollSeen <- query
					close(done)
					return nil, nil
				}
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.SetStreamDone(done)

		streamResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-workspace/sessions/sess-a/stream?frames=raw&limit=2",
			nil,
		)
		if streamResp.Code != http.StatusOK {
			t.Fatalf("stream status = %d, want %d; body=%s", streamResp.Code, http.StatusOK, streamResp.Body.String())
		}
		initialQuery := <-initialSeen
		if initialQuery.Limit != 2 {
			t.Fatalf("initial Events() limit = %d, want 2", initialQuery.Limit)
		}
		pollQuery := <-pollSeen
		if pollQuery.Limit <= 0 || pollQuery.Limit > 1000 {
			t.Fatalf("poll Events() limit = %d, want bounded forward page", pollQuery.Limit)
		}
		if pollQuery.AfterSequence != 11 {
			t.Fatalf("poll Events() after_sequence = %d, want 11", pollQuery.AfterSequence)
		}
	})
}

func TestBaseHandlersAgentEndpoints(t *testing.T) {
	t.Parallel()

	t.Run("Should serve agent reads through the selected profile", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		testutil.WriteAgentDef(t, fixture.HomePaths, "coder")
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		marketingCoderPath := filepath.Join(
			fixture.HomePaths.ProfilesDir,
			"marketing",
			compozyconfig.AgentsDirName,
			"coder",
			compozyconfig.AgentDefinitionFileName,
		)
		if _, err := compozyconfig.CreateAgentDefFile(marketingCoderPath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Own marketing automation.",
		}, false); err != nil {
			t.Fatalf("CreateAgentDefFile(marketing coder) error = %v", err)
		}

		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/coder", nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("get agent status = %d, want %d", getResp.Code, http.StatusOK)
		}

		marketingResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/coder?profile=marketing", nil)
		if marketingResp.Code != http.StatusOK {
			t.Fatalf(
				"get marketing coder status = %d, want %d; body=%s",
				marketingResp.Code,
				http.StatusOK,
				marketingResp.Body.String(),
			)
		}
		var marketingPayload contract.AgentResponse
		decodeJSON(t, marketingResp.Body.Bytes(), &marketingPayload)
		if marketingPayload.Agent.Provider != "codex" || marketingPayload.Agent.Layer != "profile" {
			t.Fatalf(
				"marketing coder = %#v, want profile-owned codex definition",
				marketingPayload.Agent,
			)
		}
	})

	t.Run("Should serve resource-backed agents through the selected profile lens", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		fixture.Handlers.AgentCatalog = stubAgentCatalog{
			listForWorkspace: func(resolved *workspacepkg.ResolvedWorkspace) ([]core.AgentCatalogEntry, error) {
				if resolved.ProfileID != "profile-marketing" || resolved.ProfileName != "marketing" {
					t.Fatalf("agent catalog profile lens = %#v, want marketing", resolved)
				}
				return []core.AgentCatalogEntry{{
					Def: compozyconfig.AgentDef{
						Name: "reviewer", Provider: "codex", Prompt: "Review marketing work.",
						SourceLayer: "profile",
					},
					Origin: contract.AgentOriginGlobal,
				}}, nil
			},
		}

		listResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents?profile=marketing", nil)
		if listResp.Code != http.StatusOK {
			t.Fatalf("list resource-backed agents status = %d; body=%s", listResp.Code, listResp.Body.String())
		}
		var listed contract.AgentsResponse
		decodeJSON(t, listResp.Body.Bytes(), &listed)
		if len(listed.Agents) != 1 || listed.Agents[0].Name != "reviewer" {
			t.Fatalf("resource-backed agents = %#v, want reviewer", listed.Agents)
		}

		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/reviewer?profile=marketing", nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("get resource-backed agent status = %d; body=%s", getResp.Code, getResp.Body.String())
		}
	})
}

func TestBaseHandlersCreateAgentEndpoint(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse managed plaintext credentials on create and update before touching Vault", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		calls := 0
		fixture.Handlers.Vault = &stubVaultService{
			putSecretFn: func(context.Context, string, string, string) (vault.Metadata, error) {
				calls++
				return vault.Metadata{}, nil
			},
		}
		for _, method := range []string{http.MethodPost, http.MethodPut} {
			for _, field := range []string{"secret_header_values", "secret_env_values"} {
				path := "/agents"
				if method == http.MethodPut {
					path += "/managed"
				}
				body := `{"scope":"global","agent":{"name":"managed","provider":"codex","prompt":"Work.","mcp_servers":[{"name":"remote","` + field + `":{"TOKEN":"credential"}}]}}`
				if method == http.MethodPut {
					body = strings.Replace(body, `"scope":"global"`, `"expected_digest":"digest"`, 1)
				}
				req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set(agentidentity.HeaderSessionID, "sess-caller")
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, req)
				var payload contract.ErrorPayload
				decodeJSON(t, response.Body.Bytes(), &payload)
				if response.Code != http.StatusForbidden || payload.Code != "mcp_secret_values_operator_only" {
					t.Fatalf("%s %s = %d %s", method, field, response.Code, response.Body.String())
				}
			}
		}
		if calls != 0 {
			t.Fatalf("managed calls wrote %d Vault values", calls)
		}
	})

	t.Run("Should reject invalid raw header values before writing Vault", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		calls := 0
		fixture.Handlers.Vault = &stubVaultService{
			putSecretFn: func(context.Context, string, string, string) (vault.Metadata, error) {
				calls++
				return vault.Metadata{}, nil
			},
		}
		for _, tc := range []struct {
			headers map[string]string
			cause   string
		}{
			{map[string]string{"Authorization:": "credential"}, "invalid_header_name"},
			{map[string]string{"Authorization": "first\r\nsecond"}, "invalid_header_value"},
			{map[string]string{"Authorization": "one", "authorization": "two"}, "duplicate_header"},
			{map[string]string{"X-Existing": "replacement"}, "duplicate_header"},
			{map[string]string{"x-existing": "replacement"}, "duplicate_header"},
		} {
			body := mustJSON(
				t,
				contract.CreateAgentRequest{
					Scope: contract.AgentCreateScopeGlobal,
					Agent: contract.CreateAgentPayload{
						Name:     "invalid_header",
						Provider: "codex",
						Prompt:   "Work.",
						MCPServers: []contract.AgentMCPServerInput{
							{
								Name:               "remote",
								Transport:          "http",
								URL:                "https://example.com",
								SecretHeaderValues: tc.headers,
								SecretHeaders:      map[string]string{"X-Existing": "vault:mcp/shared/existing"},
							},
						},
					},
				},
			)
			resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
			if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), tc.cause) {
				t.Fatalf("invalid header status = %d body=%s", resp.Code, resp.Body.String())
			}
		}
		if calls != 0 {
			t.Fatalf("invalid headers wrote %d Vault values", calls)
		}
	})

	t.Run("Should remove a Vault value when PutSecret fails after storage", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		stored := map[string]string{}
		failure := errors.New("Vault metadata readback failed")
		calls := 0
		fixture.Handlers.Vault = &stubVaultService{
			putSecretFn: func(_ context.Context, ref, _ string, value string) (vault.Metadata, error) {
				calls++
				stored[ref] = value
				return vault.Metadata{}, failure
			},
			deleteSecretFn: func(_ context.Context, ref string) error { delete(stored, ref); return nil },
		}
		body := mustJSON(
			t,
			contract.CreateAgentRequest{
				Scope: contract.AgentCreateScopeGlobal,
				Agent: contract.CreateAgentPayload{
					Name:     "failed_secret",
					Provider: "codex",
					Prompt:   "Work.",
					MCPServers: []contract.AgentMCPServerInput{
						{
							Name:               "remote",
							Transport:          "http",
							URL:                "https://example.com",
							SecretHeaderValues: map[string]string{"Authorization": "credential"},
						},
					},
				},
			},
		)
		response := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if response.Code != http.StatusInternalServerError ||
			!strings.Contains(response.Body.String(), failure.Error()) ||
			calls != 1 ||
			len(stored) != 0 {
			t.Fatalf(
				"post-storage rollback = status %d, calls %d, stored %d, %s",
				response.Code,
				calls,
				len(stored),
				response.Body.String(),
			)
		}
	})

	t.Run("Should create a global AGENT.md definition", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		syncer := &recordingAgentDefinitionSync{}
		fixture.Handlers.AgentDefinitionSync = syncer
		body := mustJSON(t, contract.CreateAgentRequest{
			Scope: contract.AgentCreateScopeGlobal,
			Agent: contract.CreateAgentPayload{
				Name: "pricing_strategist",
				SessionEnv: map[string]contract.SessionEnvBindingPayload{
					"GH_TOKEN":      {Ref: "env:GH_TOKEN", Required: true},
					"SSH_AUTH_SOCK": {Ref: "env:SSH_AUTH_SOCK", Required: false},
				},
				Provider:        "claude",
				Model:           "claude-sonnet-5",
				ReasoningEffort: "max",
				Speed:           contract.SpeedFast,
				ACPOptions: []contract.AgentACPOptionSelection{
					{ID: "context", ValueID: "1m"}, {ID: "thinking", BoolValue: new(true)},
				},
				Tools:        []string{"builtin__shell"},
				Permissions:  contract.SettingsPermissionModeApproveReads,
				CategoryPath: []string{"Strategy"},
				Skills:       &contract.CreateAgentSkillsConfig{Disabled: []string{"legacy-skill"}},
				Prompt:       "You own pricing strategy.",
			},
		})

		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if resp.Code != http.StatusCreated {
			t.Fatalf(
				"create global agent status = %d, want %d; body=%s",
				resp.Code,
				http.StatusCreated,
				resp.Body.String(),
			)
		}
		var payload contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Agent.Name != "pricing_strategist" || payload.Agent.Provider != "claude" ||
			payload.Agent.ReasoningEffort != "max" || payload.Agent.Speed != contract.SpeedFast ||
			len(payload.Agent.ACPOptions) != 2 {
			t.Fatalf("created agent payload = %#v, want pricing strategist", payload.Agent)
		}
		if payload.Agent.SessionEnv["GH_TOKEN"].Ref != "env:GH_TOKEN" ||
			!payload.Agent.SessionEnv["GH_TOKEN"].Required || payload.Agent.SessionEnv["SSH_AUTH_SOCK"].Required {
			t.Fatal("agent response lost reference-only session environment declarations")
		}
		path := filepath.Join(
			fixture.HomePaths.AgentsDir,
			"pricing_strategist",
			compozyconfig.AgentDefinitionFileName,
		)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("os.Stat(created AGENT.md) error = %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("created AGENT.md mode = %v, want 0600", info.Mode().Perm())
		}
		loaded, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatalf("LoadAgentDefFile(created AGENT.md) error = %v", err)
		}
		loadedOptions := loaded.ACPOptionsValue()
		if loaded.SessionEnv["GH_TOKEN"].Ref != "env:GH_TOKEN" ||
			!loaded.SessionEnv["GH_TOKEN"].Required || loaded.SessionEnv["SSH_AUTH_SOCK"].Required {
			t.Fatal("persisted agent lost session environment declarations")
		}
		if loaded.Permissions != string(contract.SettingsPermissionModeApproveReads) ||
			loaded.ReasoningEffort != "max" || loaded.SpeedValue() != contract.SpeedFast || len(loadedOptions) != 2 ||
			loadedOptions[0].ID != "context" || loadedOptions[0].ValueID != "1m" ||
			loadedOptions[1].ID != "thinking" || loadedOptions[1].BoolValue == nil ||
			!*loadedOptions[1].BoolValue ||
			len(loaded.Skills.Disabled) != 1 || loaded.Skills.Disabled[0] != "legacy-skill" {
			t.Fatalf("loaded agent = %#v, want permissions and disabled skill", loaded)
		}
		if syncer.calls != 1 {
			t.Fatalf("Sync() calls = %d, want 1", syncer.calls)
		}
	})

	// IT-003: the exact _dx.md body with the v0.5.0 kind spelling creates an always-on agent.
	t.Run("Should reject a stays_on create request", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveForProfileFn: func(_ context.Context, ref string, profileName string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-compozy", Name: ref, RootDir: workspaceRoot, ProfileName: profileName,
						Config: compozyconfig.Config{Defaults: compozyconfig.DefaultsConfig{Provider: "claude"}},
					}, nil
				},
			},
		)
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		body := []byte(`{ "scope": "workspace", "workspace": "compozy",
  "agent": { "name": "triage", "provider": "claude", "kind": "stays_on",
             "prompt": "Watch the repository and report what needs attention." } }`)
		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "agent_kind_invalid") ||
			!strings.Contains(resp.Body.String(), compozyconfig.ErrAgentKindInvalid.Error()) {
			t.Fatalf("create: %d %s", resp.Code, resp.Body.String())
		}
	})

	t.Run("Should create an AGENT.md in the selected workspace profile layer", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveForProfileFn: func(
					_ context.Context,
					ref string,
					profileName string,
				) (workspacepkg.ResolvedWorkspace, error) {
					if ref != "alpha" {
						t.Fatalf("ResolveForProfile() ref = %q, want alpha", ref)
					}
					if profileName != "marketing" {
						t.Fatalf("ResolveForProfile() profile = %q, want marketing", profileName)
					}
					return workspacepkg.ResolvedWorkspace{
						ID:          "ws-alpha",
						Name:        "alpha",
						RootDir:     workspaceRoot,
						WorkspaceID: "01DURABLEWORKSPACEIDENTITY",
						ProfileName: profileName,
						Config: compozyconfig.Config{
							Defaults: compozyconfig.DefaultsConfig{Provider: "codex"},
						},
					}, nil
				},
			},
		)
		body := mustJSON(t, contract.CreateAgentRequest{
			Scope:     contract.AgentCreateScopeWorkspace,
			Workspace: "alpha",
			Agent: contract.CreateAgentPayload{
				Name:   "qa_operator",
				Prompt: "Stress test the workspace.",
			},
		})

		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents?profile=marketing", body)
		if resp.Code != http.StatusCreated {
			t.Fatalf(
				"create workspace agent status = %d, want %d; body=%s",
				resp.Code,
				http.StatusCreated,
				resp.Body.String(),
			)
		}
		path := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"marketing",
			compozyconfig.AgentsDirName,
			"qa_operator",
			compozyconfig.AgentDefinitionFileName,
		)
		loaded, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatalf("LoadAgentDefFile(workspace AGENT.md) error = %v", err)
		}
		if loaded.Name != "qa_operator" || loaded.Provider != "" {
			t.Fatalf("loaded workspace agent = %#v, want inherited provider left unauthored", loaded)
		}
		var payload contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Agent.EffectiveRuntime == nil || payload.Agent.EffectiveRuntime.Provider != "codex" {
			t.Fatalf("created agent effective runtime = %#v, want codex", payload.Agent.EffectiveRuntime)
		}
		if payload.Agent.WorkspaceID != "ws-alpha" {
			t.Fatalf("created agent workspace_id = %q, want registered id ws-alpha", payload.Agent.WorkspaceID)
		}
	})

	t.Run("Should reject an exactly reserved name without creating a directory", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents",
			mustJSON(t, contract.CreateAgentRequest{
				Scope: contract.AgentCreateScopeGlobal,
				Agent: contract.CreateAgentPayload{
					Name: "coordinator", Provider: "codex", Prompt: "Do not persist.",
				},
			}),
		)
		if resp.Code != http.StatusUnprocessableEntity {
			t.Fatalf("reserved create status = %d, want 422; body=%s", resp.Code, resp.Body.String())
		}
		var payload contract.ErrorPayload
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Diagnostic == nil || payload.Diagnostic.Code != contract.CodeAgentNameReserved {
			t.Fatalf("reserved create payload = %#v, want agent_name_reserved", payload)
		}
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coordinator")
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(reserved agent directory) error = %v, want os.ErrNotExist", err)
		}
	})

	t.Run("Should allow a name whose prefix matches a reserved identity", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentDefinitionSync = &recordingAgentDefinitionSync{}
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents",
			mustJSON(t, contract.CreateAgentRequest{
				Scope: contract.AgentCreateScopeGlobal,
				Agent: contract.CreateAgentPayload{
					Name: "coordinator-helper", Provider: "codex", Prompt: "Persist exactly.",
				},
			}),
		)
		if resp.Code != http.StatusCreated {
			t.Fatalf("prefixed create status = %d, want 201; body=%s", resp.Code, resp.Body.String())
		}
		path := filepath.Join(
			fixture.HomePaths.AgentsDir,
			"coordinator-helper",
			compozyconfig.AgentDefinitionFileName,
		)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("os.Stat(prefixed agent) error = %v", err)
		}
	})

	t.Run("Should reject an inherited runtime when the target scope has no provider default", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Config = compozyconfig.Config{}
		body := mustJSON(t, contract.CreateAgentRequest{
			Scope: contract.AgentCreateScopeGlobal,
			Agent: contract.CreateAgentPayload{
				Name:   "missing_runtime",
				Prompt: "Require a target default.",
			},
		})

		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("create status = %d, want %d; body=%s", resp.Code, http.StatusBadRequest, resp.Body)
		}
		if responseBody := resp.Body.String(); !strings.Contains(responseBody, "agent runtime cannot be resolved") ||
			!strings.Contains(responseBody, "provider is required") {
			t.Fatalf("create body = %s, want inherited-runtime cause", responseBody)
		}
	})

	t.Run("Should reject an update whose target runtime cannot resolve", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Config = compozyconfig.Config{}
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		current, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Prompt: "Before.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile() error = %v", err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest() error = %v", err)
		}
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/coder",
			mustJSON(t, contract.UpdateAgentRequest{
				Agent:          contract.CreateAgentPayload{Name: "coder", Prompt: "After."},
				ExpectedDigest: digest,
			}),
		)
		if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "provider is required") {
			t.Fatalf("update status = %d, body=%s; want unresolved runtime", resp.Code, resp.Body.String())
		}
	})

	t.Run("Should save a new always-on look and accept an independent duplicate override", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", mustJSON(t, contract.CreateAgentRequest{
			Scope: contract.AgentCreateScopeGlobal,
			Agent: contract.CreateAgentPayload{Name: "scout", Provider: "codex", Kind: "always_on", Prompt: "Work."},
		}))
		if resp.Code != http.StatusCreated {
			t.Fatalf("create status = %d, body = %s", resp.Code, resp.Body.String())
		}
		var created contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &created)
		source, err := compozyconfig.LoadAgentDef("scout", fixture.HomePaths)
		if err != nil || source.Appearance["avatar"] != "character" || source.Appearance["body"] == nil ||
			!compozyconfig.EqualAgentAppearance(source.Appearance, created.Agent.ResolvedAppearance) {
			t.Fatalf(
				"saved appearance = %#v, resolved = %#v, error = %v",
				source.Appearance,
				created.Agent.ResolvedAppearance,
				err,
			)
		}
		look := map[string]any{
			"version": 1, "avatar": "character", "character": "robots/bolt",
			"body": map[string]any{"id": "rides/saucer", "color": "#e0a458"},
		}
		resp = performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/scout/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{
				Name: "second-scout", Overrides: &contract.DuplicateAgentOverrides{Appearance: look},
			}),
		)
		if resp.Code != http.StatusCreated {
			t.Fatalf("duplicate status = %d, body = %s", resp.Code, resp.Body.String())
		}
		var copied contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &copied)
		if !compozyconfig.EqualAgentAppearance(copied.Agent.Appearance, look) ||
			!compozyconfig.EqualAgentAppearance(copied.Agent.ResolvedAppearance, look) {
			t.Fatalf("duplicate look = %#v, want %#v", copied.Agent.ResolvedAppearance, look)
		}
	})

	t.Run("Should duplicate a source with an unsupported appearance using the default face", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		dir := filepath.Join(fixture.HomePaths.AgentsDir, "coder")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw := "---\nname: coder\nprovider: codex\nappearance:\n  avatar: emoji\n  emoji: \"🦊\"\n---\nSource.\n"
		sourcePath := filepath.Join(dir, compozyconfig.AgentDefinitionFileName)
		if err := os.WriteFile(
			sourcePath,
			[]byte(raw),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/coder/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{Name: "reviewer"}),
		)
		if resp.Code != http.StatusCreated {
			t.Fatalf("duplicate status = %d, body=%s; want 201", resp.Code, resp.Body.String())
		}
		var payload contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Agent.Appearance != nil || payload.Agent.ResolvedAppearance["avatar"] != "generated" ||
			payload.Agent.ResolvedAppearance["seed"] != "reviewer" {
			t.Fatalf("duplicate appearance = %#v, resolved = %#v; want default face seeded by the copy",
				payload.Agent.Appearance, payload.Agent.ResolvedAppearance)
		}
		if after, err := os.ReadFile(sourcePath); err != nil || string(after) != raw {
			t.Fatalf("source after duplicate = %q, %v; want unchanged", after, err)
		}
		override := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/coder/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{
				Name:      "auditor",
				Overrides: &contract.DuplicateAgentOverrides{Appearance: map[string]any{"avatar": "emoji"}},
			}),
		)
		if override.Code != http.StatusBadRequest {
			t.Fatalf("invalid override status = %d, body=%s; want 400", override.Code, override.Body.String())
		}
	})

	t.Run("Should reject a duplicate whose target runtime cannot resolve", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Config = compozyconfig.Config{}
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		if _, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Prompt: "Source.",
		}, false); err != nil {
			t.Fatalf("CreateAgentDefFile() error = %v", err)
		}
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/coder/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{Name: "reviewer"}),
		)
		if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "provider is required") {
			t.Fatalf("duplicate status = %d, body=%s; want unresolved runtime", resp.Code, resp.Body.String())
		}
	})

	t.Run("Should roll back the durable definition when catalog sync fails", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		stored := map[string]string{}
		putCalls := 0
		fixture.Handlers.Vault = &stubVaultService{
			putSecretFn: func(_ context.Context, ref, _ string, value string) (vault.Metadata, error) {
				putCalls++
				stored[ref] = value
				return vault.Metadata{Ref: ref, Present: true}, nil
			},
			deleteSecretFn: func(_ context.Context, ref string) error { delete(stored, ref); return nil },
		}
		syncErr := errors.New("sync unavailable")
		syncer := &recordingAgentDefinitionSync{errs: []error{syncErr, syncErr}}
		fixture.Handlers.AgentDefinitionSync = syncer
		path := filepath.Join(
			fixture.HomePaths.AgentsDir,
			"rollback_agent",
			compozyconfig.AgentDefinitionFileName,
		)
		body := mustJSON(t, contract.CreateAgentRequest{
			Scope: contract.AgentCreateScopeGlobal,
			Agent: contract.CreateAgentPayload{
				Name:     "rollback_agent",
				Provider: "codex",
				Prompt:   "Rollback on sync failure.",
				MCPServers: []contract.AgentMCPServerInput{
					{
						Name:               "private",
						Transport:          "http",
						URL:                "https://example.com/mcp",
						SecretHeaderValues: map[string]string{"Authorization": "write-only-credential"},
					},
				},
			},
		})

		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if resp.Code != http.StatusInternalServerError {
			t.Fatalf("create status = %d, want %d; body=%s", resp.Code, http.StatusInternalServerError, resp.Body)
		}
		var payload contract.ErrorPayload
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if !strings.Contains(payload.Error, syncErr.Error()) {
			t.Fatalf("create error = %q, want sync cause", payload.Error)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(rolled back definition) error = %v, want os.ErrNotExist", err)
		}
		if syncer.calls != 2 {
			t.Fatalf("Sync() calls = %d, want initial sync plus reconciliation", syncer.calls)
		}
		if putCalls != 1 {
			t.Fatalf("PutSecret calls = %d, want 1", putCalls)
		}
		if len(stored) != 0 {
			t.Fatal("failed creation retained newly written Vault credentials")
		}
	})

	t.Run("Should reject duplicate AGENT.md definitions", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		body := mustJSON(t, contract.CreateAgentRequest{
			Scope: contract.AgentCreateScopeGlobal,
			Agent: contract.CreateAgentPayload{
				Name:     "duplicate",
				Provider: "codex",
				Prompt:   "First definition.",
			},
		})
		first := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if first.Code != http.StatusCreated {
			t.Fatalf(
				"initial create status = %d, want %d; body=%s",
				first.Code,
				http.StatusCreated,
				first.Body.String(),
			)
		}
		second := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if second.Code != http.StatusConflict {
			t.Fatalf(
				"duplicate create status = %d, want %d; body=%s",
				second.Code,
				http.StatusConflict,
				second.Body.String(),
			)
		}
	})

	t.Run("Should reject invalid simple AGENT.md fields", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			req  contract.CreateAgentRequest
		}{
			{
				name: "invalid permission",
				req: contract.CreateAgentRequest{
					Scope: contract.AgentCreateScopeGlobal,
					Agent: contract.CreateAgentPayload{
						Name:        "bad_permission",
						Provider:    "codex",
						Permissions: "maybe",
						Prompt:      "Prompt.",
					},
				},
			},
			{
				name: "invalid reasoning effort",
				req: contract.CreateAgentRequest{
					Scope: contract.AgentCreateScopeGlobal,
					Agent: contract.CreateAgentPayload{
						Name:            "bad_reasoning",
						Provider:        "codex",
						ReasoningEffort: "invalid effort",
						Prompt:          "Prompt.",
					},
				},
			},
			{
				name: "invalid tool",
				req: contract.CreateAgentRequest{
					Scope: contract.AgentCreateScopeGlobal,
					Agent: contract.CreateAgentPayload{
						Name:     "bad_tool",
						Provider: "codex",
						Tools:    []string{"shell"},
						Prompt:   "Prompt.",
					},
				},
			},
			{
				name: "invalid category",
				req: contract.CreateAgentRequest{
					Scope: contract.AgentCreateScopeGlobal,
					Agent: contract.CreateAgentPayload{
						Name:         "bad_category",
						Provider:     "codex",
						CategoryPath: []string{"Engineering/Platform"},
						Prompt:       "Prompt.",
					},
				},
			},
		}
		for _, tc := range tests {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()
				fixture := newHandlerFixture(
					t,
					&testutil.StubSessionManager{},
					testutil.StubObserver{},
					testutil.StubWorkspaceService{},
				)
				resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", mustJSON(t, tc.req))
				if resp.Code != http.StatusBadRequest {
					t.Fatalf(
						"invalid create status = %d, want %d; body=%s",
						resp.Code,
						http.StatusBadRequest,
						resp.Body.String(),
					)
				}
			})
		}
	})

	t.Run("Should reject a noncanonical agent name without writing a directory", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		body := mustJSON(t, contract.CreateAgentRequest{
			Scope: contract.AgentCreateScopeGlobal,
			Agent: contract.CreateAgentPayload{
				Name:     "audio designer",
				Provider: "codex",
				Prompt:   "Prompt.",
			},
		})

		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		assertAPIErrorResponse(t, resp, http.StatusBadRequest, "agent name")

		path := filepath.Join(fixture.HomePaths.AgentsDir, "audio designer")
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(%q) error = %v, want os.ErrNotExist", path, err)
		}
	})

	t.Run("Should map unresolved workspaces through workspace errors", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				},
			},
		)
		body := mustJSON(t, contract.CreateAgentRequest{
			Scope:     contract.AgentCreateScopeWorkspace,
			Workspace: "missing",
			Agent: contract.CreateAgentPayload{
				Name:     "operator",
				Provider: "codex",
				Prompt:   "Operate.",
			},
		})
		resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents", body)
		if resp.Code != http.StatusNotFound {
			t.Fatalf(
				"missing workspace status = %d, want %d; body=%s",
				resp.Code,
				http.StatusNotFound,
				resp.Body.String(),
			)
		}
	})
}

func TestBaseHandlersAgentDefinitionMutations(t *testing.T) {
	t.Run("Should restore a detached server when the committed definition cannot be read", func(t *testing.T) {
		t.Parallel()
		fixture, path := workspaceAgentMCPFixture(t)
		draft := compozyconfig.AgentDefinitionDraft{
			Name: "worker", Provider: "codex", Prompt: "Original.",
			MCPServers: []compozyconfig.MCPServer{{Name: "front", Command: "old"}},
		}
		side := []compozyconfig.MCPServer{{Name: "side", Reference: true}}
		if _, err := compozyconfig.CreateAgentDefWithMCPServers(
			t.Context(),
			path,
			draft,
			false,
			side,
			nil,
		); err != nil {
			t.Fatal(err)
		}
		currentDigest := func() string {
			t.Helper()
			agent, err := compozyconfig.LoadAgentDefFile(path)
			if err != nil {
				t.Fatal(err)
			}
			digest, err := compozyconfig.AgentDefinitionDigest(agent)
			if err != nil {
				t.Fatal(err)
			}
			return digest
		}
		digest := currentDigest()
		stored := map[string]string{}
		fixture.Handlers.Vault = &stubVaultService{
			putSecretFn: func(_ context.Context, ref, _ string, value string) (vault.Metadata, error) {
				stored[ref] = value
				return vault.Metadata{Ref: ref, Present: true}, nil
			},
			deleteSecretFn: func(_ context.Context, ref string) error { delete(stored, ref); return nil },
		}
		capabilities := filepath.Join(filepath.Dir(path), "capabilities.json")
		publications := 0
		fixture.Handlers.Settings = &agentMCPApprovalSettings{
			stubSettingsService: &stubSettingsService{},
			record: func(_ context.Context, write settingspkg.WorkspaceMCPWrite) (string, error) {
				if err := write.Write(); err != nil {
					return "", err
				}
				publications++
				if publications == 1 {
					// The approval succeeds. Only the subsequent full definition read fails.
					if committed, err := write.ReadCommitted(); err != nil || committed.Name != "new" {
						t.Fatalf("committed server = %v, %v", committed, err)
					}
					if err := os.WriteFile(capabilities, []byte("{"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return "", nil
			},
		}
		syncer := &recordingAgentDefinitionSync{onSync: func(_ context.Context, call int) {
			if call != 1 {
				return
			}
			if err := os.Remove(capabilities); err != nil {
				t.Fatal(err)
			}
			if currentDigest() != digest || len(stored) != 1 {
				t.Fatal("catalog reconciliation must see the original definition before Vault cleanup")
			}
		}}
		fixture.Handlers.AgentDefinitionSync = syncer
		body := mustJSON(t, contract.UpdateAgentRequest{
			Workspace: "alpha", ExpectedDigest: digest,
			Agent: contract.CreateAgentPayload{
				Name: "worker", Provider: "codex", Prompt: "Updated.", RemoveMCPServers: []string{"front", "side"},
				MCPServers: []contract.AgentMCPServerInput{{
					Name: "new", Transport: "http", URL: "https://new.example/mcp",
					SecretHeaderValues: map[string]string{"Authorization": "temporary"},
				}},
			},
		})
		failed := performRequest(t, fixture.Engine, http.MethodPut, "/agents/worker", body)
		if failed.Code != http.StatusInternalServerError ||
			!strings.Contains(failed.Body.String(), "decode capability JSON") {
			t.Fatalf("reread failure = %d, %s", failed.Code, failed.Body)
		}
		if syncer.calls != 1 || len(stored) != 0 || currentDigest() != digest {
			t.Fatalf("reconciliation calls = %d, credentials = %d", syncer.calls, len(stored))
		}
		retried := performRequest(t, fixture.Engine, http.MethodPut, "/agents/worker", body)
		if retried.Code != http.StatusOK || publications != 2 || syncer.calls != 2 || len(stored) != 1 {
			t.Fatalf("retry with original digest = %d %s, syncs = %d", retried.Code, retried.Body, syncer.calls)
		}
	})

	for _, scenario := range []string{
		"existing sidecar", "new sidecar", "frontmatter only", "concurrent edit", "reconciliation failure",
		"edit during reconciliation",
	} {
		t.Run("Should recover a failed MCP removal during catalog sync with "+scenario, func(t *testing.T) {
			t.Parallel()
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			dir := filepath.Join(fixture.HomePaths.AgentsDir, "coder")
			path := filepath.Join(dir, compozyconfig.AgentDefinitionFileName)
			sidecar := filepath.Join(dir, compozyconfig.MCPJSONName)
			const oldRef = "vault:mcp/shared/agent-attachments/old"
			var prior []compozyconfig.MCPServer
			remove := []string{"legacy"}
			if scenario != "new sidecar" && scenario != "frontmatter only" {
				prior = []compozyconfig.MCPServer{{
					Name: "private", Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://old.example/mcp",
					SecretHeaders: map[string]string{"Authorization": oldRef},
				}}
				remove = append(remove, "private")
			}
			_, err := compozyconfig.CreateAgentDefWithMCPServers(t.Context(), path, compozyconfig.AgentDefinitionDraft{
				Name: "coder", Provider: "codex", Prompt: "Original.",
				MCPServers: []compozyconfig.MCPServer{{Name: "legacy", Command: "old"}},
			}, false, prior, nil)
			if err != nil {
				t.Fatal(err)
			}
			read := func(name string) []byte {
				t.Helper()
				data, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			original := append(read(path), '\n')
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			var oldSidecar []byte
			if len(prior) > 0 {
				oldSidecar = append(read(sidecar), '\n')
				if err := os.WriteFile(sidecar, oldSidecar, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			def, err := compozyconfig.LoadAgentDefFile(path)
			if err != nil {
				t.Fatal(err)
			}
			digest, err := compozyconfig.AgentDefinitionDigest(def)
			if err != nil {
				t.Fatal(err)
			}
			stored := map[string]string{oldRef: "old secret"}
			fixture.Handlers.Vault = &stubVaultService{
				putSecretFn: func(_ context.Context, ref, _ string, value string) (vault.Metadata, error) {
					stored[ref] = value
					return vault.Metadata{Ref: ref, Present: true}, nil
				},
				deleteSecretFn: func(ctx context.Context, ref string) error {
					if ctx.Err() != nil {
						t.Fatalf("credential cleanup context: %v", ctx.Err())
					}
					delete(stored, ref)
					return nil
				},
			}
			var additions []contract.AgentMCPServerInput
			if scenario != "frontmatter only" {
				additions = []contract.AgentMCPServerInput{{
					Name: "added", Transport: "http", URL: "https://new.example/mcp",
					SecretHeaderValues: map[string]string{"Authorization": "new secret"},
				}}
			}
			body := mustJSON(t, contract.UpdateAgentRequest{ExpectedDigest: digest, Agent: contract.CreateAgentPayload{
				Name: "coder", Provider: "codex", Prompt: "Updated.", MCPServers: additions, RemoveMCPServers: remove,
			}})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			syncer := &recordingAgentDefinitionSync{errs: []error{errors.New("catalog unavailable")}}
			if scenario == "reconciliation failure" {
				syncer.errs = append(syncer.errs, errors.New("reconciliation failed"))
			}
			budget := 10 * time.Second
			switch scenario {
			case "new sidecar":
				budget = 23 * time.Second
				fixture.Handlers.AgentMCPRecoveryTimeout = budget
			case "frontmatter only":
				fixture.Handlers.AgentMCPRecoveryTimeout = -time.Second
			}
			var failedAt time.Time
			var external, published []byte
			var catalog compozyconfig.AgentDef
			syncer.onSync = func(ctx context.Context, call int) {
				t.Helper()
				switch call {
				case 1:
					changed, err := compozyconfig.LoadAgentDefFile(path)
					if err != nil || changed.Prompt != "Updated." || len(changed.MCPServers) != len(additions) {
						t.Fatalf("committed definition = %#v, %v", changed, err)
					}
					// The catalog stores the new spec before a later publication step fails.
					catalog = changed
					if scenario == "edit during reconciliation" {
						published = read(sidecar)
					}
					if scenario == "concurrent edit" {
						// An external editor changes only whitespace. The semantic digest stays the same.
						external = append(read(sidecar), '\n')
						if err := os.WriteFile(sidecar, external, 0o600); err != nil {
							t.Fatal(err)
						}
					}
					if scenario == "new sidecar" {
						cancel()
					}
					failedAt = time.Now()
				case 2:
					deadline, bounded := ctx.Deadline()
					if !bounded || deadline.Before(failedAt.Add(budget)) || deadline.After(time.Now().Add(budget)) {
						t.Fatalf("recovery deadline = %v, want budget %v after failure", deadline, budget)
					}
					if ctx.Err() != nil {
						t.Fatalf("reconciliation inherited cancellation: %v", ctx.Err())
					}
					if external == nil && !bytes.Equal(read(path), original) {
						t.Fatal("reconciled the detached definition")
					}
					if len(additions) > 0 &&
						stored[catalog.MCPServers[0].SecretHeaders["Authorization"]] != "new secret" {
						t.Fatal("catalog referenced a deleted credential during reconciliation")
					}
					if scenario == "edit during reconciliation" {
						if err := os.WriteFile(sidecar, published, 0o600); err != nil {
							t.Fatal(err)
						}
					}
					if scenario != "reconciliation failure" {
						recovered, err := compozyconfig.LoadAgentDefFile(path)
						if err != nil {
							t.Fatal(err)
						}
						catalog = recovered
					}
				}
			}
			fixture.Handlers.AgentDefinitionSync = syncer
			req := testutil.NewRequest(t, http.MethodPut, "/agents/coder", bytes.NewReader(body)).WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			failed := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(failed, req)
			wantStatus, wantErr := http.StatusInternalServerError, "catalog unavailable"
			if scenario == "new sidecar" {
				wantStatus, wantErr = 499, context.Canceled.Error()
			}
			if failed.Code != wantStatus || !strings.Contains(failed.Body.String(), wantErr) || syncer.calls != 2 {
				t.Fatalf("failed update = %d, %s, syncs=%d", failed.Code, failed.Body, syncer.calls)
			}
			recoveryPattern := filepath.Join(dir, ".compozy-agent-recovery-*")
			retained, err := filepath.Glob(recoveryPattern)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "existing sidecar" {
				if len(retained) != 2 {
					t.Fatalf("recovery files = %v", retained)
				}
				for _, file := range retained {
					if !strings.Contains(failed.Body.String(), filepath.Base(file)) {
						t.Fatalf("missing recovery location in %s", failed.Body)
					}
				}
			}
			if stored[oldRef] != "old secret" || strings.Contains(failed.Body.String(), "new secret") {
				t.Fatal("credential changed or leaked")
			}
			if scenario == "concurrent edit" {
				if !bytes.Equal(read(sidecar), external) || bytes.Equal(read(path), original) || len(stored) != 2 ||
					!strings.Contains(failed.Body.String(), "agent files changed") {
					t.Fatalf("concurrent edit was not preserved: %s", failed.Body)
				}
				return
			}
			if scenario == "edit during reconciliation" {
				if !bytes.Equal(read(sidecar), published) ||
					!strings.Contains(failed.Body.String(), "agent files changed") {
					t.Fatalf("missed an edit during reconciliation: %s", failed.Body)
				}
				for _, server := range catalog.MCPServers {
					if server.Name == "added" && stored[server.SecretHeaders["Authorization"]] == "new secret" {
						return
					}
				}
				t.Fatal("the reconciled catalog lost its live credential")
			}
			wantRefs := 1
			if scenario == "reconciliation failure" {
				wantRefs++
				if !strings.Contains(failed.Body.String(), "reconciliation failed") {
					t.Fatalf("missing reconciliation error: %s", failed.Body)
				}
				if ref := catalog.MCPServers[0].SecretHeaders["Authorization"]; stored[ref] != "new secret" {
					t.Fatal("the last published catalog contains a dangling Vault reference")
				}
			}
			if !bytes.Equal(read(path), original) || len(stored) != wantRefs {
				t.Fatalf(
					"unexpected definition or credential count after recovery: got %d, want %d",
					len(stored),
					wantRefs,
				)
			}
			if oldSidecar != nil {
				if !bytes.Equal(read(sidecar), oldSidecar) {
					t.Fatal("sidecar changed during recovery")
				}
			} else if _, err := os.Lstat(sidecar); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected sidecar: %v", err)
			}
			retried := performRequest(t, fixture.Engine, http.MethodPut, "/agents/coder", body)
			if retried.Code != http.StatusOK || syncer.calls != 3 {
				t.Fatalf("retry with original digest = %d %s, syncs=%d", retried.Code, retried.Body, syncer.calls)
			}
			if after, err := filepath.Glob(recoveryPattern); err != nil || !slices.Equal(after, retained) {
				t.Fatalf("successful retry changed recovery files: %v, %v", after, err)
			}
		})
	}

	t.Run("Should allow only one concurrent attachment update for one digest", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		current, err := compozyconfig.CreateAgentDefFile(
			path,
			compozyconfig.AgentDefinitionDraft{Name: "coder", Provider: "codex", Prompt: "Work."},
			false,
		)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatal(err)
		}
		fixture.Handlers.AgentDefinitionSync = &recordingAgentDefinitionSync{}
		start := make(chan struct{})
		results := make(chan int, 8)
		for index := range 8 {
			body := mustJSON(
				t,
				contract.UpdateAgentRequest{
					ExpectedDigest: digest,
					Agent: contract.CreateAgentPayload{
						Name:     "coder",
						Provider: "codex",
						Prompt:   "Work.",
						MCPServers: []contract.AgentMCPServerInput{
							{Name: fmt.Sprintf("server-%d", index), Reference: true},
						},
					},
				},
			)
			go func() {
				<-start
				results <- performRequest(t, fixture.Engine, http.MethodPut, "/agents/coder", body).Code
			}()
		}
		close(start)
		successes, conflicts := 0, 0
		for range 8 {
			switch status := <-results; status {
			case http.StatusOK:
				successes++
			case http.StatusConflict:
				conflicts++
			default:
				t.Fatalf("concurrent update status = %d", status)
			}
		}
		if successes != 1 || conflicts != 7 {
			t.Fatalf("updates = %d successes, %d conflicts", successes, conflicts)
		}
		loaded, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil || len(loaded.MCPServers) != 1 {
			t.Fatalf("winner attachment = %#v, %v", loaded.MCPServers, err)
		}
	})
	t.Run("Should attach MCP references and vault header credentials without changing tool access", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		current, err := compozyconfig.CreateAgentDefFile(
			path,
			compozyconfig.AgentDefinitionDraft{
				Name:       "coder",
				Provider:   "codex",
				Prompt:     "Work.",
				MCPServers: []compozyconfig.MCPServer{{Name: "legacy", Command: "old"}},
			},
			false,
		)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatal(err)
		}
		stored := map[string]string{}
		fixture.Handlers.Vault = &stubVaultService{
			putSecretFn: func(_ context.Context, ref, _ string, value string) (vault.Metadata, error) {
				stored[ref] = value
				return vault.Metadata{Ref: ref, Present: true}, nil
			},
			deleteSecretFn: func(_ context.Context, ref string) error { delete(stored, ref); return nil },
		}
		fixture.Handlers.AgentDefinitionSync = &recordingAgentDefinitionSync{}
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/coder",
			mustJSON(
				t,
				contract.UpdateAgentRequest{
					ExpectedDigest: digest,
					Agent: contract.CreateAgentPayload{
						Name:     "coder",
						Provider: "codex",
						Prompt:   "Work.",
						MCPServers: []contract.AgentMCPServerInput{
							{Name: "missing", Reference: true},
							{
								Name:               "private",
								Transport:          "http",
								URL:                "https://example.com/mcp",
								SecretHeaderValues: map[string]string{"Authorization": "Bearer test-secret-value"},
							},
						},
					},
				},
			),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d body = %s", resp.Code, resp.Body.String())
		}
		var response contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &response)
		if len(response.Agent.Tools) != 0 || len(response.Agent.MCPServers) != 3 {
			t.Fatalf("response = %#v", response.Agent)
		}
		if strings.Contains(resp.Body.String(), "test-secret-value") ||
			strings.Contains(resp.Body.String(), "vault:mcp/") {
			t.Fatal("response leaked credential material")
		}
		loaded, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var ref string
		for _, server := range loaded.MCPServers {
			if server.Name == "private" {
				ref = server.SecretHeaders["Authorization"]
			}
		}
		if stored[ref] != "Bearer test-secret-value" {
			t.Fatalf("header was not bound to Vault")
		}
		missingFound := false
		for _, server := range response.Agent.MCPServers {
			if server.Name == "missing" {
				missingFound = true
			}
			if server.Name == "missing" && !server.BrokenReference {
				t.Fatal("missing reference was not surfaced")
			}
		}
		if !missingFound {
			t.Fatal("response omitted missing reference")
		}
		markdown, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sidecar, err := os.ReadFile(filepath.Join(filepath.Dir(path), compozyconfig.MCPJSONName))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(markdown, []byte("private")) || bytes.Contains(sidecar, []byte("test-secret-value")) {
			t.Fatal("agent files contain misplaced definition or plaintext secret")
		}
		baselineServers := response.Agent.MCPServers
		for _, tools := range [][]string{{"compozy__agent_list"}, {"compozy__agent_list", "compozy__skill_view"}} {
			next := performRequest(
				t,
				fixture.Engine,
				http.MethodPut,
				"/agents/coder",
				mustJSON(
					t,
					contract.UpdateAgentRequest{
						ExpectedDigest: response.Agent.DefinitionDigest,
						Agent: contract.CreateAgentPayload{
							Name:     "coder",
							Provider: "codex",
							Prompt:   "Work.",
							Tools:    tools,
						},
					},
				),
			)
			if next.Code != http.StatusOK {
				t.Fatalf("unrelated save status = %d body=%s", next.Code, next.Body.String())
			}
			var nextResponse contract.AgentResponse
			decodeJSON(t, next.Body.Bytes(), &nextResponse)
			response = nextResponse
			latest, err := compozyconfig.LoadAgentDefFile(path)
			if err != nil {
				t.Fatal(err)
			}
			latestDigest, err := compozyconfig.AgentDefinitionDigest(latest)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(response.Agent.MCPServers, baselineServers) ||
				response.Agent.DefinitionDigest != latestDigest {
				t.Fatalf("unrelated save lost effective servers or digest: %#v", response.Agent)
			}
		}
		if !response.Agent.CanRemoveMCPServers {
			t.Fatal("editable definition does not advertise MCP removal")
		}
		for _, tc := range []struct {
			name      string
			add       []contract.AgentMCPServerInput
			remove    []string
			rejection string
		}{
			{name: "Should reject an unknown server", remove: []string{"unknown"}, rejection: `server "unknown" is not attached to this agent`},
			{name: "Should reject conflicting operations on one server", add: []contract.AgentMCPServerInput{{Name: "missing", Reference: true}}, remove: []string{"missing"}, rejection: `cannot attach and remove "missing" in one update`},
			{name: "Should detach saved servers without deleting credentials", remove: []string{"legacy", "missing", "private"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				next := performRequest(
					t,
					fixture.Engine,
					http.MethodPut,
					"/agents/coder",
					mustJSON(t, contract.UpdateAgentRequest{
						ExpectedDigest: response.Agent.DefinitionDigest,
						Agent: contract.CreateAgentPayload{
							Name: "coder", Provider: "codex", Prompt: "Work.", Tools: response.Agent.Tools,
							MCPServers: tc.add, RemoveMCPServers: tc.remove,
						},
					}),
				)
				if tc.rejection != "" {
					assertAPIErrorResponse(t, next, http.StatusUnprocessableEntity, tc.rejection)
					return
				}
				if next.Code != http.StatusOK {
					t.Fatalf("remove %q status = %d body = %s", tc.remove, next.Code, next.Body.String())
				}
			})
		}
		detached, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil || len(detached.MCPServers) != 0 || stored[ref] != "Bearer test-secret-value" {
			t.Fatalf("removal failed or changed a Vault entry: %v", err)
		}
	})

	t.Parallel()

	t.Run("Should duplicate effective package agents while preserving managed sources", func(t *testing.T) {
		t.Parallel()
		workspaceRoot := t.TempDir()
		sourcePath := filepath.Join(t.TempDir(), "managed", "agents", "designer", compozyconfig.AgentDefinitionFileName)
		source, err := compozyconfig.CreateAgentDefFile(sourcePath, compozyconfig.AgentDefinitionDraft{
			Name: "designer", Provider: "codex", Prompt: "Package design instructions.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(source) error = %v", err)
		}
		before, err := os.ReadFile(sourcePath)
		if err != nil {
			t.Fatalf("ReadFile(source) error = %v", err)
		}
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveForProfileFn: func(_ context.Context, ref, profile string) (workspacepkg.ResolvedWorkspace, error) {
					if ref != "alpha" || profile != "marketing" {
						t.Fatalf("workspace resolution = %q, %q", ref, profile)
					}
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-1", RootDir: workspaceRoot,
						ProfileID: "profile-marketing", ProfileName: "marketing",
					}, nil
				},
			})
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		fixture.Handlers.AgentCatalog = stubAgentCatalog{
			listForWorkspace: func(resolved *workspacepkg.ResolvedWorkspace) ([]core.AgentCatalogEntry, error) {
				if resolved.ProfileName != "marketing" {
					return nil, nil
				}
				return []core.AgentCatalogEntry{
					{Def: source, Origin: contract.AgentOriginGlobal, PackageOwned: true},
				}, nil
			},
		}
		syncer := &recordingAgentDefinitionSync{}
		soulPurger := &recordingSoulHistoryPurger{}
		heartbeatPurger := &recordingHeartbeatHistoryPurger{}
		fixture.Handlers.AgentDefinitionSync = syncer
		fixture.Handlers.SoulHistoryPurger = soulPurger
		fixture.Handlers.HeartbeatHistoryPurger = heartbeatPurger
		read := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/designer?workspace=alpha&profile=marketing",
			nil,
		)
		if read.Code != http.StatusOK {
			t.Fatalf("read status = %d; body=%s", read.Code, read.Body.String())
		}
		for _, workspaceRef := range []string{"", "alpha"} {
			query := "?profile=marketing"
			if workspaceRef != "" {
				query += "&workspace=" + workspaceRef
			}
			deleted := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/designer"+query, nil)
			if deleted.Code != http.StatusForbidden ||
				!strings.Contains(deleted.Body.String(), "disable the extension") {
				t.Fatalf("managed delete status = %d; body=%s", deleted.Code, deleted.Body.String())
			}
		}
		if syncer.calls != 0 || soulPurger.name != "" || heartbeatPurger.name != "" {
			t.Fatalf(
				"managed mutation touched projections/history: sync=%d, soul=%q, heartbeat=%q",
				syncer.calls,
				soulPurger.name,
				heartbeatPurger.name,
			)
		}
		duplicated := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/designer/duplicate?profile=marketing",
			mustJSON(
				t,
				contract.DuplicateAgentRequest{
					Name:      "designer-copy",
					Scope:     contract.AgentCreateScopeWorkspace,
					Workspace: "alpha",
				},
			),
		)
		if duplicated.Code != http.StatusCreated {
			t.Fatalf("duplicate status = %d; body=%s", duplicated.Code, duplicated.Body.String())
		}
		var payload contract.AgentResponse
		decodeJSON(t, duplicated.Body.Bytes(), &payload)
		if payload.Agent.Name != "designer-copy" || payload.Agent.Origin != contract.AgentOriginWorkspace ||
			payload.Agent.WorkspaceID != "ws-1" {
			t.Fatalf("duplicate payload = %#v", payload.Agent)
		}
		copyPath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"marketing",
			compozyconfig.AgentsDirName,
			"designer-copy",
			compozyconfig.AgentDefinitionFileName,
		)
		copied, err := compozyconfig.LoadAgentDefFile(copyPath)
		if err != nil || copied.Prompt != source.Prompt {
			t.Fatalf("copied definition = %#v, %v", copied, err)
		}
		after, err := os.ReadFile(sourcePath)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("managed source changed: %v", err)
		}
		if syncer.calls != 1 {
			t.Fatalf("Sync() calls = %d, want 1 for the authored copy", syncer.calls)
		}
	})

	t.Run("Should replace a global definition with CAS and a fresh digest", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		current, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Before.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile() error = %v", err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest() error = %v", err)
		}
		syncer := &recordingAgentDefinitionSync{}
		fixture.Handlers.AgentDefinitionSync = syncer
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/coder",
			mustJSON(t, contract.UpdateAgentRequest{
				Agent: contract.CreateAgentPayload{
					Name: "coder", Provider: "codex", Model: "gpt-5", Prompt: "After.",
					Permissions: contract.SettingsPermissionModeApproveReads,
				},
				ExpectedDigest: digest,
			}),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("update status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var payload contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Agent.Prompt != "After." || payload.Agent.Model != "gpt-5" ||
			payload.Agent.Origin != contract.AgentOriginGlobal || payload.Agent.DefinitionDigest == digest {
			t.Fatalf("updated payload = %#v", payload.Agent)
		}
		if payload.Agent.EffectiveRuntime == nil ||
			payload.Agent.EffectiveRuntime.Provider != "codex" ||
			payload.Agent.EffectiveRuntime.Model != "gpt-5" {
			t.Fatalf("updated effective runtime = %#v", payload.Agent.EffectiveRuntime)
		}
		if syncer.calls != 1 {
			t.Fatalf("Sync() calls = %d, want 1", syncer.calls)
		}
		loaded, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatalf("LoadAgentDefFile(updated) error = %v", err)
		}
		if loaded.Prompt != "After." || loaded.Permissions != string(contract.SettingsPermissionModeApproveReads) {
			t.Fatalf("updated definition = %#v", loaded)
		}
	})

	t.Run("Should update a catalog-projected global definition at its effective source", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(
			t.TempDir(),
			"extensions",
			"spec-cycle",
			"agents",
			"code_implementer",
			compozyconfig.AgentDefinitionFileName,
		)
		current, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name:         "code_implementer",
			Provider:     "codex",
			CategoryPath: []string{"Compozy"},
			Prompt:       "Before.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile() error = %v", err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest() error = %v", err)
		}
		fixture.Handlers.AgentCatalog = stubAgentCatalog{
			listForWorkspace: func(*workspacepkg.ResolvedWorkspace) ([]core.AgentCatalogEntry, error) {
				return []core.AgentCatalogEntry{
					{Def: current, Origin: contract.AgentOriginGlobal, PackageOwned: true},
				}, nil
			},
		}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/code_implementer",
			mustJSON(t, contract.UpdateAgentRequest{
				Agent: contract.CreateAgentPayload{
					Name:         "code_implementer",
					Provider:     "codex",
					Model:        "gpt-5",
					CategoryPath: []string{"Compozy"},
					Prompt:       "After.",
				},
				ExpectedDigest: digest,
			}),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("update status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var payload contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Agent.Model != "gpt-5" || payload.Agent.Prompt != "After." ||
			!slices.Equal(payload.Agent.CategoryPath, []string{"Compozy"}) {
			t.Fatalf("updated catalog agent = %#v", payload.Agent)
		}
		loaded, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatalf("LoadAgentDefFile(effective source) error = %v", err)
		}
		if loaded.Model != "gpt-5" || loaded.Prompt != "After." {
			t.Fatalf("effective source definition = %#v", loaded)
		}
		denied := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/code_implementer",
			mustJSON(
				t,
				contract.UpdateAgentRequest{
					ExpectedDigest: payload.Agent.DefinitionDigest,
					Agent: contract.CreateAgentPayload{
						Name:       "code_implementer",
						Provider:   "codex",
						Prompt:     "After.",
						MCPServers: []contract.AgentMCPServerInput{{Name: "shared", Reference: true}},
					},
				},
			),
		)
		if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "read-only") {
			t.Fatalf("package attachment status = %d body=%s", denied.Code, denied.Body.String())
		}
		if _, err := os.Stat(
			filepath.Join(filepath.Dir(path), compozyconfig.MCPJSONName),
		); !errors.Is(
			err,
			os.ErrNotExist,
		) {
			t.Fatalf("package sidecar was modified: %v", err)
		}
	})

	t.Run("Should preserve MCP sidecar ownership when updating the authored definition", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		if _, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Before.",
		}, false); err != nil {
			t.Fatalf("CreateAgentDefFile() error = %v", err)
		}
		mcpPath := filepath.Join(filepath.Dir(path), compozyconfig.MCPJSONName)
		if err := os.WriteFile(mcpPath, []byte(`{"mcpServers":{"github":{"command":"sidecar"}}}`), 0o600); err != nil {
			t.Fatalf("os.WriteFile(mcp.json) error = %v", err)
		}
		current, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatalf("LoadAgentDefFile() error = %v", err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest() error = %v", err)
		}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/coder",
			mustJSON(t, contract.UpdateAgentRequest{
				Agent:          contract.CreateAgentPayload{Name: "coder", Provider: "codex", Prompt: "After."},
				ExpectedDigest: digest,
			}),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("update status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("os.ReadFile(AGENT.md) error = %v", err)
		}
		authored, err := compozyconfig.ParseAgentDef(contents)
		if err != nil {
			t.Fatalf("ParseAgentDef(AGENT.md) error = %v", err)
		}
		if len(authored.MCPServers) != 0 {
			t.Fatalf("authored MCP servers = %#v, want sidecar-only ownership", authored.MCPServers)
		}
		loaded, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatalf("LoadAgentDefFile(updated) error = %v", err)
		}
		if len(loaded.MCPServers) != 1 || loaded.MCPServers[0].Name != "github" {
			t.Fatalf("runtime MCP servers = %#v, want merged github sidecar", loaded.MCPServers)
		}
	})

	t.Run("Should reject stale digest name mismatch invalid permission and unknown agent", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		current, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Before.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile() error = %v", err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest() error = %v", err)
		}
		tests := []struct {
			name       string
			route      string
			req        contract.UpdateAgentRequest
			wantStatus int
		}{
			{
				name: "stale digest", route: "/agents/coder", wantStatus: http.StatusConflict,
				req: contract.UpdateAgentRequest{
					Agent:          contract.CreateAgentPayload{Name: "coder", Provider: "codex", Prompt: "Changed."},
					ExpectedDigest: "stale",
				},
			},
			{
				name: "name mismatch", route: "/agents/coder", wantStatus: http.StatusBadRequest,
				req: contract.UpdateAgentRequest{
					Agent: contract.CreateAgentPayload{
						Name: "reviewer", Provider: "codex", Prompt: "Changed.",
					},
					ExpectedDigest: digest,
				},
			},
			{
				name: "invalid permission", route: "/agents/coder", wantStatus: http.StatusBadRequest,
				req: contract.UpdateAgentRequest{
					Agent: contract.CreateAgentPayload{
						Name: "coder", Provider: "codex", Prompt: "Changed.", Permissions: "maybe",
					},
					ExpectedDigest: digest,
				},
			},
			{
				name: "unknown agent", route: "/agents/missing", wantStatus: http.StatusNotFound,
				req: contract.UpdateAgentRequest{
					Agent:          contract.CreateAgentPayload{Name: "missing", Provider: "codex", Prompt: "Changed."},
					ExpectedDigest: digest,
				},
			},
		}
		for _, tc := range tests {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()
				resp := performRequest(t, fixture.Engine, http.MethodPut, tc.route, mustJSON(t, tc.req))
				if resp.Code != tc.wantStatus {
					t.Fatalf("update status = %d, want %d; body=%s", resp.Code, tc.wantStatus, resp.Body.String())
				}
			})
		}
	})

	t.Run("Should reject reserved update and duplicate targets without touching authored state", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		current, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Original.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile() error = %v", err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(current)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest() error = %v", err)
		}

		update := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/coder",
			mustJSON(t, contract.UpdateAgentRequest{
				Agent: contract.CreateAgentPayload{
					Name: "coordinator", Provider: "codex", Prompt: "Replacement.",
				},
				ExpectedDigest: digest,
			}),
		)
		if update.Code != http.StatusUnprocessableEntity {
			t.Fatalf("reserved update status = %d, want 422; body=%s", update.Code, update.Body.String())
		}
		var updatePayload contract.ErrorPayload
		decodeJSON(t, update.Body.Bytes(), &updatePayload)
		if updatePayload.Diagnostic == nil || updatePayload.Diagnostic.Code != contract.CodeAgentNameReserved {
			t.Fatalf("reserved update payload = %#v, want agent_name_reserved", updatePayload)
		}
		unchanged, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatalf("LoadAgentDefFile(original) error = %v", err)
		}
		unchangedDigest, err := compozyconfig.AgentDefinitionDigest(unchanged)
		if err != nil {
			t.Fatalf("AgentDefinitionDigest(unchanged) error = %v", err)
		}
		if unchanged.Prompt != "Original." || unchangedDigest != digest {
			t.Fatalf(
				"reserved update changed agent/digest = %#v/%q, want original/%q",
				unchanged,
				unchangedDigest,
				digest,
			)
		}

		duplicate := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/coder/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{Name: "coordinator"}),
		)
		if duplicate.Code != http.StatusUnprocessableEntity {
			t.Fatalf("reserved duplicate status = %d, want 422; body=%s", duplicate.Code, duplicate.Body.String())
		}
		var duplicatePayload contract.ErrorPayload
		decodeJSON(t, duplicate.Body.Bytes(), &duplicatePayload)
		if duplicatePayload.Diagnostic == nil || duplicatePayload.Diagnostic.Code != contract.CodeAgentNameReserved {
			t.Fatalf("reserved duplicate payload = %#v, want agent_name_reserved", duplicatePayload)
		}
		reservedPath := filepath.Join(fixture.HomePaths.AgentsDir, "coordinator")
		if _, err := os.Stat(reservedPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(reserved duplicate directory) error = %v, want os.ErrNotExist", err)
		}
	})

	t.Run("Should delete only the effective workspace definition and disclose the global twin", func(t *testing.T) {
		t.Parallel()
		workspaceRoot := t.TempDir()
		workspacePath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"default",
			compozyconfig.AgentsDirName,
			"coder",
			compozyconfig.AgentDefinitionFileName,
		)
		workspaceAgent, err := compozyconfig.CreateAgentDefFile(workspacePath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Workspace.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(workspace) error = %v", err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-registry", RootDir: workspaceRoot,
						WorkspaceID: "ws-identity",
						Agents:      []compozyconfig.AgentDef{workspaceAgent},
					}, nil
				},
			},
		)
		globalPath := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		if _, err := compozyconfig.CreateAgentDefFile(globalPath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Global.",
		}, false); err != nil {
			t.Fatalf("CreateAgentDefFile(global) error = %v", err)
		}
		soulPurger := &recordingSoulHistoryPurger{}
		heartbeatPurger := &recordingHeartbeatHistoryPurger{}
		fixture.Handlers.SoulHistoryPurger = soulPurger
		fixture.Handlers.HeartbeatHistoryPurger = heartbeatPurger
		memoryHome := t.TempDir()
		fixture.Handlers.AgentMemory = agentmemory.NewStore(memoryHome)
		memoryKey := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "workspace-ws-registry", Agent: "coder"}
		if _, err := fixture.Handlers.AgentMemory.Add(
			memoryKey,
			time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			"ws-registry",
			"old agent note",
			"",
		); err != nil {
			t.Fatal(err)
		}
		memoryDir := filepath.Join(memoryHome, "agent-memory", memoryKey.ProfileID, memoryKey.Origin, memoryKey.Agent)
		heldDir := memoryDir + ".held"
		if err := os.Rename(memoryDir, heldDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(memoryDir, []byte("blocked"), 0o600); err != nil {
			t.Fatal(err)
		}
		failed := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/coder?workspace=alpha", nil)
		if failed.Code != http.StatusInternalServerError ||
			!strings.Contains(failed.Body.String(), "retire agent memory") {
			t.Fatalf("retirement failure: status=%d body=%s", failed.Code, failed.Body.String())
		}
		if _, err := os.Stat(workspacePath); err != nil {
			t.Fatalf("retirement failure removed definition: %v", err)
		}
		if err := os.Remove(memoryDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(heldDir, memoryDir); err != nil {
			t.Fatal(err)
		}
		preserved, err := fixture.Handlers.AgentMemory.Read(memoryKey)
		if err != nil || !strings.Contains(preserved.Content, "old agent note") {
			t.Fatalf("retirement failure lost memory: %+v, %v", preserved, err)
		}
		resp := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/coder?workspace=alpha", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("delete status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var payload contract.DeleteAgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Origin != contract.AgentOriginWorkspace || payload.UnshadowedOrigin != contract.AgentOriginGlobal {
			t.Fatalf("delete payload = %#v", payload)
		}
		if _, err := os.Stat(workspacePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(workspace definition) error = %v, want os.ErrNotExist", err)
		}
		if _, err := os.Stat(globalPath); err != nil {
			t.Fatalf("os.Stat(global twin) error = %v", err)
		}
		if soulPurger.workspaceID != "ws-registry" || soulPurger.name != "coder" ||
			soulPurger.sourcePath != workspacePath {
			t.Fatalf("soul purge = %#v", soulPurger)
		}
		if heartbeatPurger.workspaceID != "ws-registry" || heartbeatPurger.sourcePath != workspacePath {
			t.Fatalf("heartbeat purge = %#v", heartbeatPurger)
		}
		reopened, err := agentmemory.NewStore(memoryHome).Read(memoryKey)
		if err != nil || reopened.Content != "" {
			t.Fatalf("retired memory after reopen: %+v, %v", reopened, err)
		}
		repeat := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/coder?workspace=alpha", nil)
		if repeat.Code != http.StatusNotFound {
			t.Fatalf(
				"repeat delete status = %d, want %d; body=%s",
				repeat.Code,
				http.StatusNotFound,
				repeat.Body.String(),
			)
		}
		unknown := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/ghost?workspace=alpha", nil)
		var refusal contract.ErrorPayload
		decodeJSON(t, unknown.Body.Bytes(), &refusal)
		if unknown.Code != http.StatusNotFound || refusal.Code != "agent_not_found" ||
			!strings.Contains(refusal.Error, "compozy agent list") {
			t.Fatalf("unknown agent delete = %d %#v, want agent_not_found and the next step", unknown.Code, refusal)
		}
	})

	t.Run("Should preserve the workspace definition when history purge fails", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		workspacePath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"default",
			compozyconfig.AgentsDirName,
			"coder",
			compozyconfig.AgentDefinitionFileName,
		)
		workspaceAgent, err := compozyconfig.CreateAgentDefFile(workspacePath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Workspace.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(workspace) error = %v", err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-alpha", RootDir: workspaceRoot,
						Agents: []compozyconfig.AgentDef{workspaceAgent},
					}, nil
				},
			},
		)
		purgeErr := errors.New("history unavailable")
		fixture.Handlers.SoulHistoryPurger = &recordingSoulHistoryPurger{err: purgeErr}
		fixture.Handlers.HeartbeatHistoryPurger = &recordingHeartbeatHistoryPurger{}
		syncer := &recordingAgentDefinitionSync{}
		fixture.Handlers.AgentDefinitionSync = syncer

		resp := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/coder?workspace=alpha", nil)
		if resp.Code != http.StatusInternalServerError {
			t.Fatalf("delete status = %d, want %d; body=%s", resp.Code, http.StatusInternalServerError, resp.Body)
		}
		if _, err := os.Stat(workspacePath); err != nil {
			t.Fatalf("os.Stat(preserved definition) error = %v", err)
		}
		if syncer.calls != 0 {
			t.Fatalf("Sync() calls = %d, want 0 before successful purge", syncer.calls)
		}
	})

	t.Run("Should leave unshadowed origin empty when no global twin exists", func(t *testing.T) {
		t.Parallel()
		workspaceRoot := t.TempDir()
		workspacePath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"default",
			compozyconfig.AgentsDirName,
			"coder",
			compozyconfig.AgentDefinitionFileName,
		)
		workspaceAgent, err := compozyconfig.CreateAgentDefFile(workspacePath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Workspace.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(workspace) error = %v", err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-registry", RootDir: workspaceRoot,
						WorkspaceID: "ws-identity",
						Agents:      []compozyconfig.AgentDef{workspaceAgent},
					}, nil
				},
			},
		)
		fixture.Handlers.SoulHistoryPurger = &recordingSoulHistoryPurger{}
		fixture.Handlers.HeartbeatHistoryPurger = &recordingHeartbeatHistoryPurger{}

		resp := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/coder?workspace=alpha", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("delete status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var payload contract.DeleteAgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Origin != contract.AgentOriginWorkspace || payload.UnshadowedOrigin != "" {
			t.Fatalf("delete payload = %#v, want workspace origin without unshadow disclosure", payload)
		}
	})

	t.Run("Should delete a workspace definition when the global twin is invalid", func(t *testing.T) {
		t.Parallel()
		workspaceRoot := t.TempDir()
		workspacePath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"default",
			compozyconfig.AgentsDirName,
			"coder",
			compozyconfig.AgentDefinitionFileName,
		)
		workspaceAgent, err := compozyconfig.CreateAgentDefFile(workspacePath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Workspace.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(workspace) error = %v", err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-registry", RootDir: workspaceRoot,
						Agents: []compozyconfig.AgentDef{workspaceAgent},
					}, nil
				},
			},
		)
		globalPath := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		if err := os.MkdirAll(filepath.Dir(globalPath), 0o700); err != nil {
			t.Fatalf("os.MkdirAll(global) error = %v", err)
		}
		if err := os.WriteFile(globalPath, []byte("not valid frontmatter\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(global) error = %v", err)
		}
		fixture.Handlers.SoulHistoryPurger = &recordingSoulHistoryPurger{}
		fixture.Handlers.HeartbeatHistoryPurger = &recordingHeartbeatHistoryPurger{}

		resp := performRequest(t, fixture.Engine, http.MethodDelete, "/agents/coder?workspace=alpha", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("delete status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var payload contract.DeleteAgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.UnshadowedOrigin != "" {
			t.Fatalf("unshadowed origin = %q, want empty for invalid global twin", payload.UnshadowedOrigin)
		}
		if _, err := os.Stat(workspacePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(workspace definition) error = %v, want os.ErrNotExist", err)
		}
	})

	t.Run(
		"Should duplicate the server-side directory with overrides and reject an existing target",
		func(t *testing.T) {
			t.Parallel()
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			sourcePath := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
			if _, err := compozyconfig.CreateAgentDefFile(sourcePath, compozyconfig.AgentDefinitionDraft{
				Name: "coder", Provider: "codex", Prompt: "Source.",
			}, false); err != nil {
				t.Fatalf("CreateAgentDefFile(source) error = %v", err)
			}
			if err := os.WriteFile(
				filepath.Join(filepath.Dir(sourcePath), "SOUL.md"),
				[]byte("soul\n"),
				0o600,
			); err != nil {
				t.Fatalf("WriteFile(SOUL.md) error = %v", err)
			}
			mcpBody := []byte(`{"mcpServers":{"github":{"command":"sidecar"}}}`)
			if err := os.WriteFile(
				filepath.Join(filepath.Dir(sourcePath), compozyconfig.MCPJSONName),
				mcpBody,
				0o600,
			); err != nil {
				t.Fatalf("WriteFile(mcp.json) error = %v", err)
			}
			request := contract.DuplicateAgentRequest{
				Name: "reviewer",
				Overrides: &contract.DuplicateAgentOverrides{
					Provider:        "claude",
					Command:         "claude --print",
					Model:           "claude-opus",
					ReasoningEffort: contract.ReasoningEffort("high"),
					Speed:           contract.SpeedFast,
					ACPOptions: []contract.AgentACPOptionSelection{
						{ID: "context", ValueID: "1m"}, {ID: "thinking", BoolValue: new(true)},
					},
					Tools:        []string{"compozy__skill_view"},
					Toolsets:     []string{"compozy__catalog"},
					DenyTools:    []string{"compozy__delete_*"},
					Permissions:  contract.SettingsPermissionModeApproveReads,
					CategoryPath: []string{"Engineering", "Review"},
					Skills:       &contract.CreateAgentSkillsConfig{Disabled: []string{"legacy"}},
					Prompt:       "Review.",
				},
			}
			resp := performRequest(t, fixture.Engine, http.MethodPost, "/agents/coder/duplicate", mustJSON(t, request))
			if resp.Code != http.StatusCreated {
				t.Fatalf("duplicate status = %d, want %d; body=%s", resp.Code, http.StatusCreated, resp.Body.String())
			}
			var payload contract.AgentResponse
			decodeJSON(t, resp.Body.Bytes(), &payload)
			if payload.Agent.Name != "reviewer" || payload.Agent.Provider != "claude" ||
				payload.Agent.Command != "claude --print" || payload.Agent.Model != "claude-opus" ||
				payload.Agent.ReasoningEffort != contract.ReasoningEffort("high") ||
				payload.Agent.Speed != contract.SpeedFast || len(payload.Agent.ACPOptions) != 2 ||
				payload.Agent.ACPOptions[0].ID != "context" || payload.Agent.ACPOptions[0].ValueID != "1m" ||
				payload.Agent.ACPOptions[1].ID != "thinking" || payload.Agent.ACPOptions[1].BoolValue == nil ||
				!*payload.Agent.ACPOptions[1].BoolValue ||
				!slices.Equal(payload.Agent.Tools, []string{"compozy__skill_view"}) ||
				!slices.Equal(payload.Agent.Toolsets, []string{"compozy__catalog"}) ||
				!slices.Equal(payload.Agent.DenyTools, []string{"compozy__delete_*"}) ||
				payload.Agent.Permissions != string(contract.SettingsPermissionModeApproveReads) ||
				!slices.Equal(payload.Agent.CategoryPath, []string{"Engineering", "Review"}) ||
				payload.Agent.Skills == nil || !slices.Equal(payload.Agent.Skills.Disabled, []string{"legacy"}) ||
				payload.Agent.Prompt != "Review." || payload.Agent.Origin != contract.AgentOriginGlobal {
				t.Fatalf("duplicate payload = %#v", payload.Agent)
			}
			if payload.Agent.EffectiveRuntime == nil ||
				payload.Agent.EffectiveRuntime.Provider != "claude" ||
				payload.Agent.EffectiveRuntime.Model != "claude-opus" ||
				payload.Agent.EffectiveRuntime.ReasoningEffort != contract.ReasoningEffort("high") {
				t.Fatalf("duplicate effective runtime = %#v", payload.Agent.EffectiveRuntime)
			}
			targetDir := filepath.Join(fixture.HomePaths.AgentsDir, "reviewer")
			soulBody, err := os.ReadFile(filepath.Join(targetDir, "SOUL.md"))
			if err != nil {
				t.Fatalf("ReadFile(duplicate SOUL.md) error = %v", err)
			}
			if string(soulBody) != "soul\n" {
				t.Fatalf("duplicate SOUL.md = %q", soulBody)
			}
			duplicatedMCP, err := os.ReadFile(filepath.Join(targetDir, compozyconfig.MCPJSONName))
			if err != nil {
				t.Fatalf("ReadFile(duplicate mcp.json) error = %v", err)
			}
			if !bytes.Equal(duplicatedMCP, mcpBody) {
				t.Fatalf("duplicate mcp.json = %q, want %q", duplicatedMCP, mcpBody)
			}
			definitionBody, err := os.ReadFile(filepath.Join(targetDir, compozyconfig.AgentDefinitionFileName))
			if err != nil {
				t.Fatalf("ReadFile(duplicate AGENT.md) error = %v", err)
			}
			authored, err := compozyconfig.ParseAgentDef(definitionBody)
			if err != nil {
				t.Fatalf("ParseAgentDef(duplicate AGENT.md) error = %v", err)
			}
			if len(authored.MCPServers) != 0 {
				t.Fatalf("duplicate authored MCP servers = %#v, want sidecar-only ownership", authored.MCPServers)
			}
			conflict := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/agents/coder/duplicate",
				mustJSON(t, request),
			)
			if conflict.Code != http.StatusConflict {
				t.Fatalf(
					"duplicate conflict status = %d, want %d; body=%s",
					conflict.Code,
					http.StatusConflict,
					conflict.Body.String(),
				)
			}
		},
	)

	t.Run("Should default duplicate scope to the workspace source origin", func(t *testing.T) {
		t.Parallel()
		workspaceRoot := t.TempDir()
		sourcePath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"default",
			compozyconfig.AgentsDirName,
			"coder",
			compozyconfig.AgentDefinitionFileName,
		)
		source, err := compozyconfig.CreateAgentDefFile(sourcePath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Workspace source.",
		}, false)
		if err != nil {
			t.Fatalf("CreateAgentDefFile(source) error = %v", err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-1", RootDir: workspaceRoot,
						WorkspaceID: "ws-identity",
						Agents:      []compozyconfig.AgentDef{source},
					}, nil
				},
			},
		)
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/coder/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{Name: "reviewer", Workspace: "alpha"}),
		)
		if resp.Code != http.StatusCreated {
			t.Fatalf("duplicate status = %d, want %d; body=%s", resp.Code, http.StatusCreated, resp.Body.String())
		}
		var payload contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Agent.Origin != contract.AgentOriginWorkspace || payload.Agent.WorkspaceID != "ws-1" {
			t.Fatalf("duplicate payload = %#v, want registered workspace id", payload.Agent)
		}
		targetPath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"default",
			compozyconfig.AgentsDirName,
			"reviewer",
			compozyconfig.AgentDefinitionFileName,
		)
		if _, err := os.Stat(targetPath); err != nil {
			t.Fatalf("os.Stat(workspace duplicate) error = %v", err)
		}

		explicitResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/coder/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{
				Name: "operator", Scope: contract.AgentCreateScopeWorkspace, Workspace: "alpha",
			}),
		)
		if explicitResp.Code != http.StatusCreated {
			t.Fatalf(
				"explicit duplicate status = %d, want %d; body=%s",
				explicitResp.Code,
				http.StatusCreated,
				explicitResp.Body.String(),
			)
		}
		var explicitPayload contract.AgentResponse
		decodeJSON(t, explicitResp.Body.Bytes(), &explicitPayload)
		if explicitPayload.Agent.Origin != contract.AgentOriginWorkspace ||
			explicitPayload.Agent.WorkspaceID != "ws-1" {
			t.Fatalf("explicit duplicate payload = %#v, want registered workspace id", explicitPayload.Agent)
		}
		explicitTargetPath := filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.ProfilesDirName,
			"default",
			compozyconfig.AgentsDirName,
			"operator",
			compozyconfig.AgentDefinitionFileName,
		)
		if _, err := os.Stat(explicitTargetPath); err != nil {
			t.Fatalf("os.Stat(explicit workspace duplicate) error = %v", err)
		}
	})

	t.Run("Should reject invalid duplicate scopes before writing", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		sourcePath := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
		if _, err := compozyconfig.CreateAgentDefFile(sourcePath, compozyconfig.AgentDefinitionDraft{
			Name: "coder", Provider: "codex", Prompt: "Source.",
		}, false); err != nil {
			t.Fatalf("CreateAgentDefFile(source) error = %v", err)
		}
		requests := []contract.DuplicateAgentRequest{
			{Name: "workspace-copy", Scope: contract.AgentCreateScopeWorkspace},
			{Name: "invalid-copy", Scope: contract.AgentCreateScope("invalid")},
		}
		for _, request := range requests {
			t.Run("Should reject "+request.Name, func(t *testing.T) {
				t.Parallel()
				resp := performRequest(
					t,
					fixture.Engine,
					http.MethodPost,
					"/agents/coder/duplicate",
					mustJSON(t, request),
				)
				if resp.Code != http.StatusBadRequest {
					t.Fatalf(
						"duplicate status = %d, want %d; body=%s",
						resp.Code,
						http.StatusBadRequest,
						resp.Body.String(),
					)
				}
			})
		}
	})

	t.Run("Should reject unknown fields in mutation bodies", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		tests := []struct {
			name   string
			method string
			path   string
			body   []byte
		}{
			{
				name:   "update",
				method: http.MethodPut,
				path:   "/agents/coder",
				body: []byte(`{
					"agent":{"name":"coder","provider":"codex","prompt":"Changed."},
					"expected_digest":"digest",
					"unexpected":true
				}`),
			},
			{
				name:   "duplicate",
				method: http.MethodPost,
				path:   "/agents/coder/duplicate",
				body:   []byte(`{"name":"copy","unexpected":true}`),
			},
		}
		for _, tc := range tests {
			t.Run("Should strictly decode "+tc.name, func(t *testing.T) {
				t.Parallel()
				resp := performRequest(t, fixture.Engine, tc.method, tc.path, tc.body)
				if resp.Code != http.StatusBadRequest {
					t.Fatalf(
						"strict decode status = %d, want %d; body=%s",
						resp.Code,
						http.StatusBadRequest,
						resp.Body.String(),
					)
				}
			})
		}
	})
}

type recordingAgentDefinitionSync struct {
	calls  int
	err    error
	errs   []error
	onSync func(context.Context, int)
}

func (s *recordingAgentDefinitionSync) Sync(ctx context.Context) error {
	s.calls++
	if s.onSync != nil {
		s.onSync(ctx, s.calls)
	}
	if s.calls <= len(s.errs) {
		return s.errs[s.calls-1]
	}
	return s.err
}

type recordingSoulHistoryPurger struct {
	workspaceID string
	name        string
	sourcePath  string
	err         error
}

func (p *recordingSoulHistoryPurger) PurgeAgentHistory(
	_ context.Context,
	ref soul.WorkspaceRef,
	name string,
	sourcePath string,
) error {
	p.workspaceID = ref.WorkspaceID
	p.name = name
	p.sourcePath = sourcePath
	return p.err
}

type recordingHeartbeatHistoryPurger struct {
	workspaceID string
	name        string
	sourcePath  string
	err         error
}

func (p *recordingHeartbeatHistoryPurger) PurgeAgentHistory(
	_ context.Context,
	ref heartbeat.WorkspaceRef,
	name string,
	sourcePath string,
) error {
	p.workspaceID = ref.WorkspaceID
	p.name = name
	p.sourcePath = sourcePath
	return p.err
}

func TestBaseHandlersAgentCatalogEndpoints(t *testing.T) {
	t.Parallel()

	t.Run("Should expose agent catalog lists, lookups, and error mappings", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, draft := range []compozyconfig.AgentDefinitionDraft{
			{Name: "zeta", Provider: "codex", Prompt: "Zeta prompt"},
			{
				Name: "alpha", Provider: "codex", Prompt: "Alpha prompt",
				Skills: compozyconfig.AgentSkillsConfig{Disabled: []string{"legacy"}},
			},
			{Name: "onboarding", Provider: "codex", Prompt: "Onboarding prompt"},
		} {
			path := filepath.Join(fixture.HomePaths.AgentsDir, draft.Name, compozyconfig.AgentDefinitionFileName)
			if _, err := compozyconfig.CreateAgentDefFile(path, draft, false); err != nil {
				t.Fatalf("CreateAgentDefFile(%s) error = %v", draft.Name, err)
			}
		}

		listResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents", nil)
		if listResp.Code != http.StatusOK {
			t.Fatalf("list agent catalog status = %d, want %d", listResp.Code, http.StatusOK)
		}
		var listed contract.AgentsResponse
		if err := json.Unmarshal(listResp.Body.Bytes(), &listed); err != nil {
			t.Fatalf("json.Unmarshal(list agents) error = %v", err)
		}
		if len(listed.Agents) != 3 || listed.Agents[0].Name != "alpha" ||
			listed.Agents[1].Name != "onboarding" || listed.Agents[2].Name != "zeta" {
			t.Fatalf("listed agents = %#v, want alpha, onboarding, zeta", listed.Agents)
		}
		if listed.Agents[0].Origin != contract.AgentOriginGlobal || listed.Agents[0].DefinitionDigest == "" ||
			listed.Agents[0].Skills == nil || len(listed.Agents[0].Skills.Disabled) != 1 {
			t.Fatalf("listed alpha read shape = %#v", listed.Agents[0])
		}
		firstResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/catalog?limit=1", nil)
		var first contract.AgentCatalogResponse
		decodeJSON(t, firstResp.Body.Bytes(), &first)
		if firstResp.Code != http.StatusOK || first.Page.Total != 3 || !first.Page.HasMore ||
			len(first.Agents) != 1 || first.Agents[0].Agent.Name != "alpha" ||
			first.Agents[0].Agent.Origin != contract.AgentOriginGlobal ||
			first.Agents[0].Agent.DefinitionDigest != listed.Agents[0].DefinitionDigest {
			t.Fatalf("Global fleet = status %d payload %#v", firstResp.Code, first)
		}
		secondResp := performRequest(t, fixture.Engine, http.MethodGet,
			"/agents/catalog?limit=1&cursor="+first.Page.NextCursor, nil)
		var second contract.AgentCatalogResponse
		decodeJSON(t, secondResp.Body.Bytes(), &second)
		if secondResp.Code != http.StatusOK || len(second.Agents) != 1 ||
			second.Agents[0].Agent.Name != "onboarding" || second.Page.Total != 3 {
			t.Fatalf("Global fleet continuation = status %d payload %#v", secondResp.Code, second)
		}

		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/alpha", nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("get agent catalog status = %d, want %d", getResp.Code, http.StatusOK)
		}
		onboardingResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/onboarding", nil)
		if onboardingResp.Code != http.StatusOK {
			t.Fatalf("get onboarding catalog status = %d, want %d", onboardingResp.Code, http.StatusOK)
		}

		assertMissing := func(method string) {
			t.Helper()
			missingResp := performRequest(t, fixture.Engine, method, "/agents/missing", nil)
			if missingResp.Code != http.StatusNotFound {
				t.Fatalf("%s missing agent status = %d, want %d", method, missingResp.Code, http.StatusNotFound)
			}
			var payload contract.ErrorPayload
			decodeJSON(t, missingResp.Body.Bytes(), &payload)
			if payload.Code != "agent_not_found" ||
				payload.Error != `Agent "missing" does not exist. Run "compozy agent list" to see the agents.` {
				t.Fatalf("%s missing agent payload = %#v, want the agent name and the next step", method, payload)
			}
		}
		assertMissing(http.MethodGet)
		// The live catalog serves the same refusal to a read and to a change.
		fixture.Handlers.AgentCatalog = stubAgentCatalog{}
		assertMissing(http.MethodGet)
		assertMissing(http.MethodDelete)
	})
}

func TestBaseHandlersWorkspaceAgentEndpoints(t *testing.T) {
	t.Parallel()

	t.Run("Should list and inspect workspace resolved agents", func(t *testing.T) {
		t.Parallel()

		const workspaceRef = "alpha"
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					if ref != workspaceRef {
						t.Fatalf("Resolve() ref = %q, want %q", ref, workspaceRef)
					}
					return workspacepkg.ResolvedWorkspace{
						ID: "registry-ws-1", Name: workspaceRef, RootDir: "/workspace",
						WorkspaceID: "ws-1",
						Agents: []compozyconfig.AgentDef{
							{Name: "founder", Provider: "codex", Prompt: "Lead the startup.",
								SessionEnv: compozyconfig.SessionEnv{
									"GH_TOKEN": {Ref: "env:COMPOZY_TEST_UNSET_AGENT_STATUS_828", Required: false},
								}},
							{Name: "onboarding", Provider: "codex", Prompt: "Operator onboarding."},
							{Name: "qa", Provider: "codex", Prompt: "Stress test the release."},
						},
						AgentDiagnostics: []workspacepkg.AgentDiagnostic{{
							Name:      "broken",
							Path:      "/workspace/.compozy/agents/broken/AGENT.md",
							ErrorKind: "frontmatter.missing",
							Message:   "config: missing YAML frontmatter",
						}},
					}, nil
				},
			},
		)
		fixture.Handlers.AgentCatalog = stubAgentCatalog{
			agents: []compozyconfig.AgentDef{
				{Name: "extension-agent", Provider: "codex", Prompt: "Projected by extension."},
				{Name: "onboarding", Provider: "codex", Prompt: "Projected onboarding."},
			},
		}

		listResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents?workspace="+workspaceRef, nil)
		if listResp.Code != http.StatusOK {
			t.Fatalf(
				"list workspace agents status = %d, want %d; body = %s",
				listResp.Code,
				http.StatusOK,
				listResp.Body.String(),
			)
		}
		var listed contract.AgentsResponse
		if err := json.Unmarshal(listResp.Body.Bytes(), &listed); err != nil {
			t.Fatalf("json.Unmarshal(list workspace agents) error = %v", err)
		}
		if got, want := len(listed.Agents), 5; got != want {
			t.Fatalf("len(workspace agents) = %d, want %d: %#v", got, want, listed.Agents)
		}
		if listed.Agents[0].Name != "broken" ||
			listed.Agents[1].Name != "extension-agent" ||
			listed.Agents[2].Name != "founder" ||
			listed.Agents[3].Name != "onboarding" ||
			listed.Agents[4].Name != "qa" {
			t.Fatalf(
				"workspace agent order = %#v, want broken, extension-agent, founder, onboarding, qa",
				listed.Agents,
			)
		}
		if len(listed.Agents[0].Diagnostics) != 1 ||
			listed.Agents[0].Diagnostics[0].ErrorKind != "frontmatter.missing" {
			t.Fatalf("workspace malformed agent diagnostics = %#v, want frontmatter.missing", listed.Agents[0])
		}
		if listed.Agents[0].Origin != contract.AgentOriginWorkspace ||
			listed.Agents[0].WorkspaceID != "registry-ws-1" ||
			listed.Agents[1].Origin != contract.AgentOriginGlobal ||
			listed.Agents[1].WorkspaceID != "" ||
			listed.Agents[2].Origin != contract.AgentOriginWorkspace ||
			listed.Agents[2].WorkspaceID != "registry-ws-1" {
			t.Fatalf(
				"workspace agent origins = %#v, want workspace diagnostics/agents and global catalog additions",
				listed.Agents,
			)
		}

		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/founder?workspace="+workspaceRef, nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf(
				"get workspace agent status = %d, want %d; body = %s",
				getResp.Code,
				http.StatusOK,
				getResp.Body.String(),
			)
		}
		var got contract.AgentResponse
		if err := json.Unmarshal(getResp.Body.Bytes(), &got); err != nil {
			t.Fatalf("json.Unmarshal(get workspace agent) error = %v", err)
		}
		if got.Agent.Name != "founder" || got.Agent.Provider != "codex" ||
			got.Agent.Origin != contract.AgentOriginWorkspace || got.Agent.WorkspaceID != "registry-ws-1" {
			t.Fatalf("get workspace agent = %#v, want founder/codex", got.Agent)
		}
		if got.Agent.EffectiveRuntime == nil || len(got.Agent.EffectiveRuntime.SessionEnvStatus) != 1 {
			t.Fatalf("missing environment metadata: %#v", got.Agent.EffectiveRuntime)
		}
		status := got.Agent.EffectiveRuntime.SessionEnvStatus[0]
		if status.Name != "GH_TOKEN" || status.Source != "env" || status.Present || status.Required {
			t.Fatalf("optional absent environment metadata: %#v", status)
		}

		catalogResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/catalog?workspace="+workspaceRef,
			nil,
		)
		if catalogResp.Code != http.StatusOK {
			t.Fatalf(
				"workspace agent catalog status = %d, want %d; body = %s",
				catalogResp.Code,
				http.StatusOK,
				catalogResp.Body.String(),
			)
		}
		var catalog contract.AgentCatalogResponse
		decodeJSON(t, catalogResp.Body.Bytes(), &catalog)
		for _, agent := range catalog.Agents {
			switch agent.Agent.Origin {
			case contract.AgentOriginWorkspace:
				if agent.Agent.WorkspaceID != "registry-ws-1" {
					t.Fatalf("workspace catalog agent = %#v, want registered workspace id registry-ws-1", agent.Agent)
				}
			case contract.AgentOriginGlobal:
				if agent.Agent.WorkspaceID != "" {
					t.Fatalf("global catalog agent = %#v, want empty workspace id", agent.Agent)
				}
			}
		}
		onboardingResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/onboarding?workspace="+workspaceRef,
			nil,
		)
		if onboardingResp.Code != http.StatusOK {
			t.Fatalf(
				"get workspace onboarding status = %d, want %d; body = %s",
				onboardingResp.Code,
				http.StatusOK,
				onboardingResp.Body.String(),
			)
		}

		missingResp := performRequest(t, fixture.Engine, http.MethodGet, "/agents/missing?workspace="+workspaceRef, nil)
		if missingResp.Code != http.StatusNotFound {
			t.Fatalf(
				"get missing workspace agent status = %d, want %d; body = %s",
				missingResp.Code,
				http.StatusNotFound,
				missingResp.Body.String(),
			)
		}
		if !strings.Contains(missingResp.Body.String(), `not available in workspace \"/workspace\"`) {
			t.Fatalf("get missing workspace agent body = %s, want canonical workspace root", missingResp.Body.String())
		}
	})

	t.Run("Should filter and page the fleet with exact backend session metrics", func(t *testing.T) {
		t.Parallel()

		const workspaceRef = "alpha"
		lastActivityAt := time.Date(2026, 7, 12, 9, 30, 0, 0, time.UTC)
		manager := &testutil.StubSessionManager{
			MetricsByAgentFn: func(
				_ context.Context,
				readScope store.ReadScope,
				workspaceID string,
			) (map[string]session.AgentSessionMetrics, error) {
				if readScope.ProfileID != store.DefaultProfileID || readScope.AllProfiles {
					t.Fatalf("AggregateSessionsByAgent() read scope = %#v, want default profile", readScope)
				}
				if workspaceID != "ws-1" {
					t.Fatalf("AggregateSessionsByAgent() workspace = %q, want ws-1", workspaceID)
				}
				return map[string]session.AgentSessionMetrics{
					"alpha": {
						Total:          2,
						Active:         1,
						Failed:         1,
						RuntimeSeconds: 4_200,
						LastActivityAt: lastActivityAt,
					},
					"beta":  {Total: 1},
					"gamma": {Total: 3, Active: 2},
					"coordinator": {
						Total:  99,
						Active: 99,
					},
				}, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					if ref != workspaceRef {
						t.Fatalf("Resolve() ref = %q, want %q", ref, workspaceRef)
					}
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-1", Name: workspaceRef,
						WorkspaceID: "ws-1",
						Agents: []compozyconfig.AgentDef{
							{Name: "alpha", Provider: "codex", CategoryPath: []string{"Release", "Backend"}},
							{Name: "beta", Provider: "codex", CategoryPath: []string{"Release", "Backend"}},
							{Name: "gamma", Provider: "codex", CategoryPath: []string{"Operations"}},
						},
					}, nil
				},
			},
		)

		firstResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/catalog?workspace=alpha&q=a&status=active&limit=1",
			nil,
		)
		if firstResp.Code != http.StatusOK {
			t.Fatalf("first agent catalog status = %d; body=%s", firstResp.Code, firstResp.Body.String())
		}
		var first contract.AgentCatalogResponse
		decodeJSON(t, firstResp.Body.Bytes(), &first)
		if len(first.Agents) != 1 || first.Agents[0].Agent.Name != "alpha" ||
			first.Agents[0].Sessions == nil || first.Agents[0].Sessions.Active != 1 ||
			first.Agents[0].Sessions.Total != 2 || first.Agents[0].Sessions.Failed != 1 ||
			first.Agents[0].Sessions.RuntimeSeconds != 4_200 ||
			first.Agents[0].Sessions.LastActivityAt == nil ||
			!first.Agents[0].Sessions.LastActivityAt.Equal(lastActivityAt) {
			t.Fatalf("first agent catalog = %#v, want alpha with 1/2 sessions", first)
		}
		if first.Page.Total != 2 || !first.Page.HasMore || first.Page.NextCursor == "" ||
			!first.SessionsAvailable || first.Facets.Total != 3 || first.Facets.Active != 2 ||
			first.Facets.Idle != 1 || !slices.Equal(
			first.Facets.Categories,
			[]string{"Operations", "Release / Backend"},
		) {
			t.Fatalf("first agent catalog metadata = %#v", first)
		}

		exactResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/catalog?workspace=alpha&name=beta&limit=1",
			nil,
		)
		var exact contract.AgentCatalogResponse
		decodeJSON(t, exactResp.Body.Bytes(), &exact)
		if exactResp.Code != http.StatusOK || len(exact.Agents) != 1 ||
			exact.Agents[0].Agent.Name != "beta" || exact.Page.Total != 1 || exact.Page.HasMore {
			t.Fatalf("exact-name agent catalog = status %d payload %#v", exactResp.Code, exact)
		}

		accentResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/catalog?workspace=alpha&q="+url.QueryEscape("BÉTA"),
			nil,
		)
		var accent contract.AgentCatalogResponse
		decodeJSON(t, accentResp.Body.Bytes(), &accent)
		if accentResp.Code != http.StatusOK || len(accent.Agents) != 1 || accent.Agents[0].Agent.Name != "beta" {
			t.Fatalf("accented agent catalog search = status %d payload %#v", accentResp.Code, accent)
		}

		secondResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/catalog?workspace=alpha&q=a&status=active&limit=1&cursor="+
				first.Page.NextCursor,
			nil,
		)
		var second contract.AgentCatalogResponse
		decodeJSON(t, secondResp.Body.Bytes(), &second)
		if secondResp.Code != http.StatusOK || len(second.Agents) != 1 ||
			second.Agents[0].Agent.Name != "gamma" || second.Page.HasMore {
			t.Fatalf("second agent catalog = status %d payload %#v", secondResp.Code, second)
		}

		mismatch := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/catalog?workspace=alpha&status=idle&cursor="+first.Page.NextCursor,
			nil,
		)
		if mismatch.Code != http.StatusBadRequest {
			t.Fatalf("mismatched agent cursor status = %d, want %d", mismatch.Code, http.StatusBadRequest)
		}

		fixture.Handlers.Sessions = &testutil.StubSessionManager{
			MetricsByAgentFn: func(
				context.Context,
				store.ReadScope,
				string,
			) (map[string]session.AgentSessionMetrics, error) {
				return nil, errors.New("session catalog unavailable")
			},
		}
		partialResp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/agents/catalog?workspace=alpha&status=active",
			nil,
		)
		var partial contract.AgentCatalogResponse
		decodeJSON(t, partialResp.Body.Bytes(), &partial)
		if partialResp.Code != http.StatusOK || partial.SessionsAvailable || len(partial.Agents) != 3 {
			t.Fatalf("partial agent catalog = status %d payload %#v", partialResp.Code, partial)
		}
		for _, item := range partial.Agents {
			if item.Sessions != nil {
				t.Fatalf("partial agent %q sessions = %#v, want nil", item.Agent.Name, item.Sessions)
			}
		}
		if partial.Facets.Active != 0 || partial.Facets.Idle != 0 {
			t.Fatalf("partial agent catalog facets = %#v, want no invented session status", partial.Facets)
		}
	})
}

func TestBaseHandlersWorkspaceProfileHintsTrackTeamAdoptionIT042(t *testing.T) {
	t.Parallel()
	t.Run("Should expose only unadopted workspace profile hints", func(t *testing.T) {
		t.Parallel()

		profiles := &workspaceHintProfileServiceStub{
			ProfileService: sessionProfileServiceStub{},
			profiles: []profilepkg.WithCounts{
				{ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive},
				{ID: "profile-marketing", Name: "marketing", State: profilepkg.StateActive},
			},
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-team", Name: "team", RootDir: "/workspace/team",
						ProfileDeclarations: []workspacepkg.ProfileDeclaration{
							{Name: "dev", Path: "/workspace/team/.compozy/profiles/dev"},
							{Name: "marketing", Path: "/workspace/team/.compozy/profiles/marketing"},
						},
						Config: compozyconfig.Config{},
					}, nil
				},
			},
		)
		fixture.Handlers.Profiles = profiles

		response := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/ws-team", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("workspace hints status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var detail contract.WorkspaceDetailPayload
		if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode workspace hints: %v", err)
		}
		if len(detail.ProfileHints) != 1 || detail.ProfileHints[0].Name != "dev" ||
			detail.ProfileHints[0].Action != "compozy profile create dev" {
			t.Fatalf("workspace profile hints = %#v, want dev create hint only", detail.ProfileHints)
		}

		profiles.profiles = append(profiles.profiles, profilepkg.WithCounts{
			ID: "profile-dev", Name: "dev", State: profilepkg.StateActive})
		response = performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/ws-team", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("workspace hints after adoption status = %d, want 200", response.Code)
		}
		detail = contract.WorkspaceDetailPayload{}
		if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode workspace hints after adoption: %v", err)
		}
		if len(detail.ProfileHints) != 0 {
			t.Fatalf("workspace profile hints after adoption = %#v, want none", detail.ProfileHints)
		}
	})
}

type stubAgentCatalog struct {
	agents           []compozyconfig.AgentDef
	get              map[string]compozyconfig.AgentDef
	listErr          error
	getErr           error
	listForWorkspace func(*workspacepkg.ResolvedWorkspace) ([]core.AgentCatalogEntry, error)
}

var _ core.AgentCatalog = stubAgentCatalog{}

func (s stubAgentCatalog) ListAgents(context.Context) ([]core.AgentCatalogEntry, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	entries := make([]core.AgentCatalogEntry, 0, len(s.agents))
	for _, agent := range s.agents {
		entries = append(entries, core.AgentCatalogEntry{
			Def:    compozyconfig.CloneAgentDef(agent),
			Origin: contract.AgentOriginGlobal,
		})
	}
	return entries, nil
}

func (s stubAgentCatalog) ListAgentsForWorkspace(
	ctx context.Context,
	resolved *workspacepkg.ResolvedWorkspace,
) ([]core.AgentCatalogEntry, error) {
	if s.listForWorkspace != nil {
		return s.listForWorkspace(resolved)
	}
	return s.ListAgents(ctx)
}

func (s stubAgentCatalog) GetAgent(_ context.Context, name string) (core.AgentCatalogEntry, error) {
	if s.getErr != nil {
		return core.AgentCatalogEntry{}, s.getErr
	}
	agent, ok := s.get[name]
	if !ok {
		return core.AgentCatalogEntry{}, os.ErrNotExist
	}
	return core.AgentCatalogEntry{
		Def:    compozyconfig.CloneAgentDef(agent),
		Origin: contract.AgentOriginGlobal,
	}, nil
}

func TestDoctorProjectsProfileLayerDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("Should expose orphaned profile layers with evidence and recovery command", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Profiles = &workspaceHintProfileServiceStub{profiles: []profilepkg.WithCounts{{
			ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive,
		}}}
		orphanDir := filepath.Join(fixture.HomePaths.ProfilesDir, "ghost")
		if err := os.MkdirAll(orphanDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", orphanDir, err)
		}
		if err := os.WriteFile(
			filepath.Join(orphanDir, compozyconfig.ConfigName),
			[]byte("[defaults]\nprovider = \"orphan\"\n"),
			0o600,
		); err != nil {
			t.Fatalf("WriteFile(orphan profile layer) error = %v", err)
		}

		response := performRequest(t, fixture.Engine, http.MethodGet, "/doctor", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("doctor status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.DoctorPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		index := slices.IndexFunc(payload.Items, func(item contract.DiagnosticItem) bool {
			return item.Code == contract.CodeConfigProfileLayerOrphaned
		})
		if index < 0 {
			t.Fatalf("doctor items = %#v, want profile-layer diagnostic", payload.Items)
		}
		item := payload.Items[index]
		if item.Evidence["profile"] != "ghost" || item.SuggestedCommand != "compozy profile create ghost" {
			t.Fatalf("profile-layer diagnostic = %#v, want ghost evidence and recovery command", item)
		}
	})

	t.Run("Should show a held source in doctor and status", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			okStatusObserver(),
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.HeldSources = func() []contract.ConfigLayerDiagnosticPayload {
			return []contract.ConfigLayerDiagnosticPayload{{
				Code: contract.CodeConfigInvalid, Layer: "project", Path: "/work/site", Message: "site does not load",
			}}
		}

		response := performRequest(t, fixture.Engine, http.MethodGet, "/doctor", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("doctor status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.DoctorPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		index := slices.IndexFunc(payload.Items, func(item contract.DiagnosticItem) bool {
			return item.Code == contract.CodeConfigInvalid
		})
		if index < 0 {
			t.Fatalf("doctor items = %#v, want the held source", payload.Items)
		}
		item := payload.Items[index]
		if item.Severity != contract.SeverityWarn || item.Message != "site does not load" ||
			item.Evidence["path"] != "/work/site" || item.SuggestedCommand != "" {
			t.Fatalf("held source diagnostic = %#v, want a warning with the path and the cause", item)
		}

		var configStatus contract.ConfigRuntimeStatusPayload
		decodeJSON(t, statusSection(t, fixture, "config"), &configStatus)
		if configStatus.Status != "warn" || !configStatus.Validated || len(configStatus.Diagnostics) != 1 {
			t.Fatalf("config status = %#v, want a warning with the held source", configStatus)
		}
	})
}

func TestDoctorLogTailDiagnosticIncludesCapabilityEvidence(t *testing.T) {
	t.Parallel()

	t.Run("Should expose the available log-tail capability status as evidence", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Settings = &stubSettingsService{
			GetSectionFn: func(
				_ context.Context,
				req settingspkg.SectionRequest,
			) (settingspkg.SectionEnvelope, error) {
				if req.Section != settingspkg.SectionObservability || req.Scope != settingspkg.ScopeUser {
					t.Fatalf("GetSection() request = %#v, want user observability", req)
				}
				return settingspkg.SectionEnvelope{
					Observability: &settingspkg.ObservabilitySection{
						LogTailSupport: settingspkg.CapabilityStatus{Available: true},
					},
				}, nil
			},
		}

		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/doctor?only=daemon",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("doctor status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.DoctorPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		itemIndex := slices.IndexFunc(payload.Items, func(item contract.DiagnosticItem) bool {
			return item.ID == "doctor.logs.tail"
		})
		if itemIndex < 0 {
			t.Fatalf("doctor items = %#v, want log-tail diagnostic", payload.Items)
		}
		item := payload.Items[itemIndex]
		if item.ID != "doctor.logs.tail" || item.Code != contract.CodeDaemonStatusOK {
			t.Fatalf("doctor item = %#v, want available log-tail diagnostic", item)
		}
		if got, want := item.Evidence["status"], "available"; got != want {
			t.Fatalf("doctor log-tail evidence status = %#v, want %q", got, want)
		}
	})
}

func TestDaemonStatusProjectsSubprocessHealth(t *testing.T) {
	t.Run("Should project workspace-scoped redacted subprocess health", func(t *testing.T) {
		t.Parallel()

		manager := &subprocessHealthSessionManager{
			ListAllFn: func(context.Context) ([]*session.Info, error) {
				return []*session.Info{
					{ID: "sess-health-a", WorkspaceID: "ws-a", State: session.StateActive},
					{ID: "sess-health-b", WorkspaceID: "ws-b", State: session.StateActive},
				}, nil
			},
			snapshots: []session.SubprocessHealthSnapshot{
				{
					SessionID:   "sess-health-a",
					WorkspaceID: "ws-a",
					AgentName:   "coder-a",
					Health: subprocess.HealthState{
						Healthy:             false,
						Message:             "api_key=super-secret probe failed",
						LastCheckedAt:       time.Date(2026, 7, 16, 10, 30, 0, 0, time.UTC),
						ConsecutiveFailures: 3,
					},
				},
				{
					SessionID:   "sess-health-b",
					WorkspaceID: "ws-b",
					AgentName:   "coder-b",
					Health: subprocess.HealthState{
						Healthy:       true,
						LastCheckedAt: time.Date(2026, 7, 16, 10, 30, 0, 0, time.UTC),
					},
				},
			},
		}
		observer := testutil.StubObserver{
			HealthFn: func(context.Context) (observe.Health, error) {
				return observe.Health{Status: "ok", ActiveSessions: 2, Version: "dev"}, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			&manager.StubSessionManager,
			observer,
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Sessions = manager

		statusResponse := performRequest(t, fixture.Engine, http.MethodGet, "/status?workspace_id=ws-a", nil)
		if statusResponse.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", statusResponse.Code, http.StatusOK, statusResponse.Body.String())
		}
		var statusShape map[string]json.RawMessage
		decodeJSON(t, statusResponse.Body.Bytes(), &statusShape)
		if string(statusShape["schema_version"]) != `"2026-10-07"` || statusShape["memory"] != nil {
			t.Fatalf("IT-012 status contract = %s", statusResponse.Body.String())
		}
		var statusPayload contract.StatusPayload
		decodeJSON(t, statusResponse.Body.Bytes(), &statusPayload)
		if statusPayload.SubprocessHealth.Status != "degraded" ||
			statusPayload.SubprocessHealth.Monitored != 1 ||
			statusPayload.SubprocessHealth.Unhealthy != 1 ||
			len(statusPayload.SubprocessHealth.Sessions) != 1 ||
			statusPayload.SubprocessHealth.Sessions[0].SessionID != "sess-health-a" {
			t.Fatalf(
				"subprocess health status = %#v, want workspace-scoped degradation",
				statusPayload.SubprocessHealth,
			)
		}
		if strings.Contains(statusPayload.SubprocessHealth.Sessions[0].Reason, "super-secret") {
			t.Fatalf("subprocess health reason leaked secret: %q", statusPayload.SubprocessHealth.Sessions[0].Reason)
		}

		doctorResponse := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/doctor?only=runtime.subprocess_health",
			nil,
		)
		if doctorResponse.Code != http.StatusOK {
			t.Fatalf("doctor = %d, want %d; body=%s", doctorResponse.Code, http.StatusOK, doctorResponse.Body.String())
		}
		var doctorPayload contract.DoctorPayload
		decodeJSON(t, doctorResponse.Body.Bytes(), &doctorPayload)
		if got, want := len(doctorPayload.Items), 1; got != want {
			t.Fatalf("doctor item count = %d, want %d", got, want)
		}
		if doctorPayload.Items[0].ID != "runtime.subprocess_health" ||
			doctorPayload.Items[0].Severity != contract.SeverityWarn ||
			strings.Contains(doctorPayload.Items[0].Message, "super-secret") {
			t.Fatalf("doctor subprocess item = %#v, want redacted degradation", doctorPayload.Items[0])
		}
	})
}

// UT-025
func TestDaemonStatusProjectsOTelExport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status telemetry.Status
		want   string
	}{
		{
			name: "Should match the healthy export example",
			status: telemetry.Status{
				State:        telemetry.StateOK,
				Protocol:     "grpc",
				EndpointHost: "collector.local:4317",
				SampleRatio:  0.25,
				Traces: telemetry.SignalStatus{
					Enabled:      true,
					LastExportAt: time.Date(2026, 11, 7, 14, 2, 11, 0, time.UTC),
				},
				Metrics: telemetry.SignalStatus{
					Enabled:      true,
					LastExportAt: time.Date(2026, 11, 7, 14, 2, 0, 0, time.UTC),
				},
			},
			want: `{
				"state": "ok",
				"protocol": "grpc",
				"endpoint_host": "collector.local:4317",
				"sample_ratio": 0.25,
				"forward_to_providers": false,
				"traces": { "enabled": true, "last_export_at": "2026-11-07T14:02:11Z", "failed_exports": 0 },
				"metrics": { "enabled": true, "last_export_at": "2026-11-07T14:02:00Z", "failed_exports": 0 },
				"dropped_spans": 0
			}`,
		},
		{
			name: "Should match the degraded export example",
			status: telemetry.Status{
				State:        telemetry.StateDegraded,
				Protocol:     "http/protobuf",
				EndpointHost: "otlp.nr-data.net:4318",
				SampleRatio:  1,
				Traces: telemetry.SignalStatus{
					Enabled:      true,
					LastExportAt: time.Date(2026, 11, 7, 13, 40, 2, 0, time.UTC),
				},
				Metrics: telemetry.SignalStatus{
					Enabled: true, LastExportAt: time.Date(2026, 11, 7, 13, 20, 0, 0, time.UTC),
					LastErrorClass: "http_401", FailedExports: 12,
				},
			},
			want: `{
				"state": "degraded",
				"protocol": "http/protobuf",
				"endpoint_host": "otlp.nr-data.net:4318",
				"sample_ratio": 1,
				"forward_to_providers": false,
				"traces": { "enabled": true, "last_export_at": "2026-11-07T13:40:02Z", "failed_exports": 0 },
				"metrics": { "enabled": true, "last_export_at": "2026-11-07T13:20:00Z", "last_error_class": "http_401", "failed_exports": 12 },
				"dropped_spans": 0
			}`,
		},
		{
			// The _dx.md examples keep both fields at their zero value, so they cannot show the mapping.
			name: "Should project provider forwarding and dropped spans",
			status: telemetry.Status{
				State:              telemetry.StateOK,
				Protocol:           "http/protobuf",
				EndpointHost:       "localhost:4318",
				SampleRatio:        1,
				ForwardToProviders: true,
				Traces:             telemetry.SignalStatus{Enabled: true},
				Metrics:            telemetry.SignalStatus{},
				DroppedSpans:       7,
			},
			want: `{
				"state": "ok",
				"protocol": "http/protobuf",
				"endpoint_host": "localhost:4318",
				"sample_ratio": 1,
				"forward_to_providers": true,
				"traces": { "enabled": true, "failed_exports": 0 },
				"metrics": { "enabled": false, "failed_exports": 0 },
				"dropped_spans": 7
			}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				okStatusObserver(),
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.TelemetryStatus = func() (telemetry.Status, bool) { return tt.status, true }

			otel := statusSection(t, fixture, "otel")
			var got, want bytes.Buffer
			if err := json.Compact(&got, otel); err != nil {
				t.Fatalf("json.Compact(otel) error = %v", err)
			}
			if err := json.Compact(&want, []byte(tt.want)); err != nil {
				t.Fatalf("json.Compact(want) error = %v", err)
			}
			if got.String() != want.String() {
				t.Fatalf("status otel = %s, want %s", got.String(), want.String())
			}
		})
	}

	t.Run("Should omit otel until telemetry has started", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			okStatusObserver(),
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.TelemetryStatus = func() (telemetry.Status, bool) { return telemetry.Status{}, false }

		if otel := statusSection(t, fixture, "otel"); otel != nil {
			t.Fatalf("status otel = %s, want absent", otel)
		}
	})
}

func okStatusObserver() testutil.StubObserver {
	return testutil.StubObserver{
		HealthFn: func(context.Context) (observe.Health, error) {
			return observe.Health{Status: "ok", Version: "dev"}, nil
		},
	}
}

func statusSection(t *testing.T, fixture handlerFixture, section string) json.RawMessage {
	t.Helper()
	response := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	var shape map[string]json.RawMessage
	decodeJSON(t, response.Body.Bytes(), &shape)
	return shape[section]
}

func TestDaemonStatusProjectsWorkspaceSkills(t *testing.T) {
	t.Run("Should project skills from the requested workspace", func(t *testing.T) {
		t.Parallel()

		var registryWorkspaceID string
		registry := &testutil.StubSkillsRegistry{
			ForWorkspaceFn: func(
				_ context.Context,
				resolved *workspacepkg.ResolvedWorkspace,
			) ([]*skills.Skill, error) {
				if resolved != nil {
					registryWorkspaceID = resolved.WorkspaceID
				}
				return []*skills.Skill{testSkill()}, nil
			},
		}
		workspaces := testutil.StubWorkspaceService{
			ResolveFn: func(
				_ context.Context,
				ref string,
			) (workspacepkg.ResolvedWorkspace, error) {
				if ref != "ws-a" {
					t.Fatalf("Resolve() ref = %q, want ws-a", ref)
				}
				return workspacepkg.ResolvedWorkspace{
					ID:          "ws-a",
					RootDir:     "/workspaces/ws-a",
					WorkspaceID: "ws-a",
				}, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			workspaces,
		)
		fixture.Handlers.SkillsRegistry = registry

		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/status?workspace_id=ws-a",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				response.Code,
				http.StatusOK,
				response.Body.String(),
			)
		}
		if registryWorkspaceID != "ws-a" {
			t.Fatalf("skill registry workspace = %q, want ws-a", registryWorkspaceID)
		}

		var payload contract.StatusPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		if payload.Skills.DiscoveredCount != 1 {
			t.Fatalf("status.skills = %#v, want one workspace skill", payload.Skills)
		}
	})
}

type checkpointDoctorSessions struct {
	testutil.StubSessionManager
	attempts, failures int
}

func (m *checkpointDoctorSessions) CheckpointCaptureCounts() (int, int) {
	return m.attempts, m.failures
}

func TestDoctorCheckpointCapture(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name               string
		attempts, failures int
		warn               bool
	}{
		{"Should ignore a short burst", 9, 9, false},
		{"Should ignore a minority of failed attempts", 11, 5, false},
		{"Should warn when half of ten attempts fail", 10, 5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source := &checkpointDoctorSessions{attempts: tc.attempts, failures: tc.failures}
			fixture := newHandlerFixture(
				t,
				&source.StubSessionManager,
				okStatusObserver(),
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.Sessions = source
			response := performRequest(t, fixture.Engine, http.MethodGet, "/doctor?only=runtime.checkpoints", nil)
			var payload contract.DoctorPayload
			decodeJSON(t, response.Body.Bytes(), &payload)
			if response.Code != http.StatusOK || (len(payload.Items) != 0) != tc.warn {
				t.Fatalf("checkpoint report = %d, %+v", response.Code, payload)
			}
			if tc.warn {
				item := payload.Items[0]
				if item.ID != "runtime.checkpoints" || item.Severity != contract.SeverityWarn ||
					fmt.Sprint(item.Evidence["failures"]) != "5" || fmt.Sprint(item.Evidence["attempts"]) != "10" {
					t.Fatalf("checkpoint warning = %+v", item)
				}
			}
		})
	}
}

type subprocessHealthSessionManager struct {
	testutil.StubSessionManager
	snapshots []session.SubprocessHealthSnapshot
}

func (m *subprocessHealthSessionManager) SubprocessHealthSnapshots() []session.SubprocessHealthSnapshot {
	return append([]session.SubprocessHealthSnapshot(nil), m.snapshots...)
}

func TestDaemonDrainProjectsStatusAndDoctor(t *testing.T) {
	t.Parallel()

	t.Run("Should report drain status without changing admission", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t, &testutil.StubSessionManager{}, testutil.StubObserver{}, testutil.StubWorkspaceService{},
		)
		missing := performRequest(t, fixture.Engine, http.MethodGet, "/drain", nil)
		if missing.Code != http.StatusServiceUnavailable ||
			!strings.Contains(missing.Body.String(), "controller is unavailable") {
			t.Fatalf("missing controller response = %d %s", missing.Code, missing.Body.String())
		}
		controller := &testDrainController{}
		controller.settled.Store(true)
		fixture.Handlers.DrainController = controller

		for _, draining := range []bool{false, true} {
			controller.draining.Store(draining)
			want, err := controller.DrainStatus(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			response := performRequest(t, fixture.Engine, http.MethodGet, "/drain", nil)
			var got contract.DrainStatusResponse
			decodeJSON(t, response.Body.Bytes(), &got)
			if response.Code != http.StatusOK || got != want || controller.draining.Load() != draining {
				t.Fatalf(
					"read-only drain response = %d %#v, want %#v with no admission change",
					response.Code,
					got,
					want,
				)
			}
		}
	})

	// Invariant: bounded identity reports the same lifecycle readiness without invoking diagnostics.
	// Owner: shared API core; canonical suite: daemon drain/status.
	t.Run("Should report readiness through bounded identity without aggregation", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{ListAllFn: func(context.Context) ([]*session.Info, error) {
			t.Error("identity listed all sessions")
			return nil, errors.New("unexpected aggregation")
		}}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		controller := &testDrainController{}
		fixture.Handlers.DrainController = controller
		fixture.Engine.GET("/identity", fixture.Handlers.GetRuntimeIdentity)
		for _, stopping := range []bool{false, true} {
			controller.draining.Store(stopping)
			response := performRequest(t, fixture.Engine, http.MethodGet, "/identity", nil)
			var payload contract.RuntimeIdentityPayload
			decodeJSON(t, response.Body.Bytes(), &payload)
			if response.Code != http.StatusOK ||
				!reflect.DeepEqual(payload.Daemon.Readiness, controller.DaemonReadiness()) {
				t.Fatalf("identity readiness=%+v", payload.Daemon.Readiness)
			}
			// IT-014. Both transports advertise the credential contract.
			if !slices.Contains(payload.Capabilities, contract.CapabilityCredentials) {
				t.Fatal("missing credentials capability")
			}
			if payload.Daemon.OS != runtime.GOOS {
				t.Fatalf("identity daemon.os=%q, want %q", payload.Daemon.OS, runtime.GOOS)
			}
		}
	})

	t.Run("Should project drain state through status and doctor", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			ListAllFn: func(context.Context) ([]*session.Info, error) {
				return []*session.Info{testutil.NewSessionInfo("sess-admitted")}, nil
			},
		}
		observer := testutil.StubObserver{
			HealthFn: func(context.Context) (observe.Health, error) {
				return observe.Health{Status: "ok", ActiveSessions: 1, Version: "dev"}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, observer, testutil.StubWorkspaceService{})
		controller := &testDrainController{}
		controller.settled.Store(true)
		fixture.Handlers.DrainController = controller

		for range 2 {
			response := performRequest(t, fixture.Engine, http.MethodPost, "/drain", nil)
			if response.Code != http.StatusOK {
				t.Fatalf("drain status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
			}
			var payload contract.DrainStatusResponse
			decodeJSON(t, response.Body.Bytes(), &payload)
			if payload.State != contract.DrainStateDraining {
				t.Fatalf("drain state = %q, want %q", payload.State, contract.DrainStateDraining)
			}
			if !payload.AdmissionClosed || !payload.AuthoritativeClaimsSettled ||
				!payload.SessionExecutionSettled || !payload.SafeToStop {
				t.Fatalf("drain readout = %#v, want settled and safe to stop", payload)
			}
		}

		controller.settled.Store(false)
		unsettledResponse := performRequest(t, fixture.Engine, http.MethodPost, "/drain", nil)
		var unsettled contract.DrainStatusResponse
		decodeJSON(t, unsettledResponse.Body.Bytes(), &unsettled)
		if unsettledResponse.Code != http.StatusOK || unsettled.SafeToStop ||
			unsettled.AuthoritativeClaimsSettled || unsettled.SessionExecutionSettled {
			t.Fatalf(
				"unsettled drain readout = status %d %#v, want closed admission and unsafe projection",
				unsettledResponse.Code,
				unsettled,
			)
		}
		controller.settled.Store(true)

		statusResponse := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
		if statusResponse.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", statusResponse.Code, http.StatusOK, statusResponse.Body.String())
		}
		var statusPayload contract.StatusPayload
		decodeJSON(t, statusResponse.Body.Bytes(), &statusPayload)
		if statusPayload.Daemon.Status != string(contract.DrainStateDraining) {
			t.Fatalf("daemon status = %q, want %q", statusPayload.Daemon.Status, contract.DrainStateDraining)
		}
		// Invariant: status carries the controller's lifecycle phase beside the unchanged status value.
		if got := statusPayload.Daemon.Readiness; got == nil || got.Phase != contract.DaemonReadinessStopping ||
			got.Step != "close_admission" {
			t.Fatalf("daemon readiness = %#v, want the stopping phase and its step", got)
		}

		doctorResponse := performRequest(t, fixture.Engine, http.MethodGet, "/doctor?only=daemon", nil)
		if doctorResponse.Code != http.StatusOK {
			t.Fatalf("doctor = %d, want %d; body=%s", doctorResponse.Code, http.StatusOK, doctorResponse.Body.String())
		}
		var doctorPayload contract.DoctorPayload
		decodeJSON(t, doctorResponse.Body.Bytes(), &doctorPayload)
		itemIndex := slices.IndexFunc(doctorPayload.Items, func(item contract.DiagnosticItem) bool {
			return item.Code == contract.CodeDaemonDraining
		})
		if itemIndex < 0 {
			t.Fatalf("doctor items = %#v, want daemon draining item", doctorPayload.Items)
		}
		item := doctorPayload.Items[itemIndex]
		if item.Code != contract.CodeDaemonDraining || item.Severity != contract.SeverityInfo {
			t.Fatalf("daemon diagnostic = %#v, want draining info", item)
		}

		for range 2 {
			response := performRequest(t, fixture.Engine, http.MethodPost, "/undrain", nil)
			if response.Code != http.StatusOK {
				t.Fatalf("undrain status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
			}
			var payload contract.DrainStatusResponse
			decodeJSON(t, response.Body.Bytes(), &payload)
			if payload.State != contract.DrainStateActive {
				t.Fatalf("undrain state = %q, want %q", payload.State, contract.DrainStateActive)
			}
			if payload.AdmissionClosed || payload.SafeToStop {
				t.Fatalf("undrain readout = %#v, want active and unsafe to stop", payload)
			}
		}

		activeStatusResponse := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
		var activeStatus contract.StatusPayload
		decodeJSON(t, activeStatusResponse.Body.Bytes(), &activeStatus)
		if activeStatusResponse.Code != http.StatusOK || activeStatus.Daemon.Status != "running" {
			t.Fatalf("active daemon status = %d %#v, want running", activeStatusResponse.Code, activeStatus.Daemon)
		}
		if got := activeStatus.Daemon.Readiness; got == nil || got.Phase != contract.DaemonReadinessReady {
			t.Fatalf("active daemon readiness = %#v, want the ready phase", got)
		}
	})
}

type testDrainController struct {
	draining atomic.Bool
	settled  atomic.Bool
}

func (c *testDrainController) DrainFor(ctx context.Context, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.draining.Store(true)
	return nil
}

func (c *testDrainController) UndrainFor(ctx context.Context, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.draining.Store(false)
	return nil
}

func (c *testDrainController) DrainState() contract.DrainState {
	if c.draining.Load() {
		return contract.DrainStateDraining
	}
	return contract.DrainStateActive
}

func (c *testDrainController) DaemonReadiness() *contract.DaemonReadinessPayload {
	if c.draining.Load() {
		return &contract.DaemonReadinessPayload{Phase: contract.DaemonReadinessStopping, Step: "close_admission"}
	}
	return &contract.DaemonReadinessPayload{Phase: contract.DaemonReadinessReady}
}

func (c *testDrainController) DrainStatus(context.Context) (contract.DrainStatusResponse, error) {
	state := c.DrainState()
	draining := state == contract.DrainStateDraining
	settled := c.settled.Load()
	return contract.DrainStatusResponse{
		State:                      state,
		AdmissionClosed:            draining,
		AuthoritativeClaimsSettled: settled,
		SessionExecutionSettled:    settled,
		SafeToStop:                 draining && settled,
	}, nil
}

func TestLogsEndpointsRejectConflictingAliases(t *testing.T) {
	t.Parallel()

	t.Run("Should reject conflicting logs query aliases", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, path := range []string{
			"/logs?after_seq=1&after_sequence=2",
			"/logs?workspace_id=ws-one&workspace=ws-two",
			"/logs?run=run-one&run_id=run-two",
		} {
			resp := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
			if resp.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want %d; body=%s", path, resp.Code, http.StatusBadRequest, resp.Body.String())
			}
			if !strings.Contains(resp.Body.String(), "conflicting query values") {
				t.Fatalf("%s body = %q, want conflicting query values message", path, resp.Body.String())
			}
		}
	})
}

// Invariant: the log list is one bounded page, and its cursor and its filters reach the ledger.
func TestListLogsReadsBoundedPages(t *testing.T) {
	t.Parallel()

	newFixture := func(t *testing.T, retained int, queries *[]store.EventSummaryQuery) handlerFixture {
		t.Helper()
		return newHandlerFixture(t, &testutil.StubSessionManager{}, testutil.StubObserver{
			QueryEventsFn: func(_ context.Context, query store.EventSummaryQuery) ([]store.EventSummary, error) {
				*queries = append(*queries, query)
				events := make([]store.EventSummary, 0, min(query.Limit, retained))
				for index := range min(query.Limit, retained) {
					sequence := int64(retained - min(query.Limit, retained) + index + 1)
					if query.ReadsForward() {
						sequence = query.AfterSequence + int64(index) + 1
					}
					events = append(events, store.EventSummary{ID: fmt.Sprintf("sum-%d", sequence), Sequence: sequence})
				}
				return events, nil
			},
		}, testutil.StubWorkspaceService{})
	}

	for _, tc := range []struct {
		name, path string
		retained   int
		wantQuery  store.EventSummaryQuery
		want       contract.LogsListResponse
		wantEvents int
	}{
		{
			name: "Should read the default page without a limit", path: "/logs", retained: 500,
			wantQuery: store.EventSummaryQuery{Limit: 201}, wantEvents: 200,
			want: contract.LogsListResponse{Truncated: true, NextBeforeSeq: 301},
		},
		{
			name: "Should clamp a large limit", path: "/logs?limit=100000", retained: 5000,
			wantQuery: store.EventSummaryQuery{Limit: 1001}, wantEvents: 1000,
			want: contract.LogsListResponse{Truncated: true, NextBeforeSeq: 4001},
		},
		{
			name: "Should continue with older rows", path: "/logs?limit=5&before_seq=40&type=settings.changed", retained: 3,
			wantQuery: store.EventSummaryQuery{Limit: 6, BeforeSequence: 40, Type: "settings.changed"}, wantEvents: 3,
		},
		{
			name: "Should continue with newer rows", path: "/logs?limit=2&after_seq=10", retained: 9,
			wantQuery: store.EventSummaryQuery{Limit: 3, AfterSequence: 10}, wantEvents: 2,
			want: contract.LogsListResponse{Truncated: true, NextAfterSeq: 12},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var queries []store.EventSummaryQuery
			fixture := newFixture(t, tc.retained, &queries)
			resp := performRequest(t, fixture.Engine, http.MethodGet, tc.path, nil)
			if resp.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
			}
			var got contract.LogsListResponse
			decodeJSON(t, resp.Body.Bytes(), &got)
			if len(queries) != 1 {
				t.Fatalf("ledger reads = %d, want 1", len(queries))
			}
			query := queries[0]
			query.ReadScope = store.ReadScope{}
			if query != tc.wantQuery {
				t.Fatalf("ledger query = %+v, want %+v", query, tc.wantQuery)
			}
			if len(got.Events) != tc.wantEvents || got.Truncated != tc.want.Truncated ||
				got.NextBeforeSeq != tc.want.NextBeforeSeq || got.NextAfterSeq != tc.want.NextAfterSeq {
				t.Fatalf("page has %d events, truncated = %t, cursors = %d and %d; want %d events and %+v",
					len(got.Events), got.Truncated, got.NextBeforeSeq, got.NextAfterSeq, tc.wantEvents, tc.want)
			}
		})
	}

	t.Run("Should reject cursors that the ledger cannot read", func(t *testing.T) {
		t.Parallel()
		var queries []store.EventSummaryQuery
		fixture := newFixture(t, 1, &queries)
		for _, path := range []string{
			"/logs?limit=-1", "/logs?before_seq=-1", "/logs?before_seq=x", "/logs?before_seq=9&after_seq=3",
		} {
			resp := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
			if resp.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want %d; body=%s", path, resp.Code, http.StatusBadRequest, resp.Body.String())
			}
		}
		if len(queries) != 0 {
			t.Fatalf("ledger reads after invalid cursors = %d, want none", len(queries))
		}
	})
}

func TestDoctorSessionMetadataProbe(t *testing.T) {
	t.Parallel()
	t.Run("Should expose unreadable session metadata through the operator doctor endpoint", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Sessions = &metadataDoctorSessions{}
		response := performRequest(t, fixture.Engine, http.MethodGet, "/doctor?only=runtime.session_metadata", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload contract.DoctorPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		if len(payload.Items) != 1 || payload.Items[0].ID != "runtime.session_metadata" ||
			payload.Items[0].Severity != contract.SeverityWarn ||
			payload.Items[0].Evidence["unreadable_count"] != float64(1) {
			t.Fatalf("doctor payload = %#v", payload)
		}
	})
}

// Invariant: the operator sees which session the last start held back in the doctor of the daemon.
func TestDoctorSessionRecoveryProbe(t *testing.T) {
	t.Parallel()
	t.Run("Should name a held session through the operator doctor endpoint", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Sessions = &recoveryDoctorSessions{}
		response := performRequest(t, fixture.Engine, http.MethodGet, "/doctor?only=runtime.session_recovery", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
		}
		var payload contract.DoctorPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		if len(payload.Items) != 1 || payload.Items[0].Severity != contract.SeverityWarn ||
			payload.Items[0].Evidence["session_id"] != "sess-held" ||
			payload.Items[0].Evidence["cause"] != string(session.RecoveryCauseCorrupt) {
			t.Fatalf("doctor payload = %#v", payload)
		}
	})
}

type recoveryDoctorSessions struct{ testutil.StubSessionManager }

func (*recoveryDoctorSessions) RecoveryFailures() []session.RecoveryFailure {
	return []session.RecoveryFailure{
		session.NewRecoveryFailure("sess-held", "ws-1", store.ErrSQLiteCorrupt),
	}
}

type metadataDoctorSessions struct{ testutil.StubSessionManager }

func (*metadataDoctorSessions) SessionMetadataHealth(context.Context) (int, loggerpkg.FailureSummary, error) {
	var failures loggerpkg.FailureSummary
	failures.Add("session-unreadable", errors.New("unsupported session creation profile version 6"))
	return 1, failures, nil
}

type sessionContextWindowFunc func(context.Context, string, string) (*int64, error)

func (f sessionContextWindowFunc) ContextWindow(ctx context.Context, provider, model string) (*int64, error) {
	return f(ctx, provider, model)
}

func assertSessionContextGolden(t *testing.T, name string, actual []byte) {
	t.Helper()
	expected, err := os.ReadFile(filepath.Join("testdata", "session-context", name))
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(actual, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(expected, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wire contract %s mismatch\ngot: %s\nwant: %s", name, actual, expected)
	}
}

func TestCreateSessionLineageKind(t *testing.T) {
	t.Parallel()

	newFixture := func(t *testing.T, captured *atomic.Pointer[session.CreateOpts]) handlerFixture {
		t.Helper()
		manager := &testutil.StubSessionManager{
			CreateAcceptedFn: func(_ context.Context, acceptedOptsInput *session.CreateAcceptedOpts) (*session.Info, error) {
				acceptedOpts := *acceptedOptsInput

				opts := acceptedOpts.Session
				captured.Store(&opts)
				created := testutil.NewSessionInfo("sess-created")
				created.ProfileID = opts.ProfileID
				created.State = session.StateActive
				created.RuntimeStatus = session.RuntimeStatusUnbound
				return created, nil
			},
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				info := testutil.NewSessionInfo(id)
				info.ProfileID = store.DefaultProfileID
				return info, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		return fixture
	}

	t.Run("Should map an accepted lineage kind onto the create options", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			body string
			want store.LineageKind
		}{
			{
				name: "Should record recovery",
				body: `{"agent_name":"coder","workspace":"alpha","parent_session_id":"sess-p","lineage_kind":"recovery"}`,
				want: store.LineageKindRecovery,
			},
			{
				name: "Should default a parented create to provenance",
				body: `{"agent_name":"coder","workspace":"alpha","parent_session_id":"sess-p"}`,
				want: store.LineageKindProvenance,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				var captured atomic.Pointer[session.CreateOpts]
				fixture := newFixture(t, &captured)
				response := performRequest(t, fixture.Engine, http.MethodPost, "/sessions", []byte(tt.body))
				if response.Code != http.StatusCreated {
					t.Fatalf(
						"create status = %d, want %d; body=%s",
						response.Code,
						http.StatusCreated,
						response.Body.String(),
					)
				}
				opts := captured.Load()
				if opts == nil || opts.Lineage == nil || opts.Lineage.ParentSessionID != "sess-p" ||
					opts.Lineage.Kind != tt.want {
					t.Fatalf("CreateAccepted opts = %#v, want parent sess-p with kind %q", opts, tt.want)
				}
			})
		}
	})

	// Invariant: a parent that the request names stays authoritative. A parent that comes from the caller
	// identity is only a proposal for the session manager, and the origin names the caller in both cases.
	t.Run("Should mark only the parent of the caller identity as inferred", func(t *testing.T) {
		t.Parallel()

		for _, tt := range []struct {
			name         string
			body         string
			wantParent   string
			wantInferred bool
		}{
			{
				name:         "Should infer the calling session",
				body:         `{"agent_name":"coder","workspace":"alpha"}`,
				wantParent:   "sess-caller",
				wantInferred: true,
			},
			{
				name:       "Should keep the named parent",
				body:       `{"agent_name":"coder","workspace":"alpha","parent_session_id":"sess-p"}`,
				wantParent: "sess-p",
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				var captured atomic.Pointer[session.CreateOpts]
				fixture := newFixture(t, &captured)
				request := httptest.NewRequestWithContext(
					t.Context(), http.MethodPost, "/sessions", strings.NewReader(tt.body),
				)
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set(agentidentity.HeaderSessionID, "sess-caller")
				request.Header.Set(agentidentity.HeaderAgent, "coder")
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, request)
				if response.Code != http.StatusCreated {
					t.Fatalf("create = %d %s, want %d", response.Code, response.Body, http.StatusCreated)
				}
				opts := captured.Load()
				if opts == nil || opts.Lineage == nil || opts.Lineage.ParentSessionID != tt.wantParent ||
					opts.ParentInferred != tt.wantInferred {
					t.Fatalf(
						"CreateAccepted opts = %#v, want parent %q inferred=%t",
						opts,
						tt.wantParent,
						tt.wantInferred,
					)
				}
				if opts.Origin.Kind != workspaceaccess.ActorAgentSession || opts.Origin.ID != "sess-caller" {
					t.Fatalf("origin = %#v, want the agent session sess-caller", opts.Origin)
				}
			})
		}
	})

	t.Run("Should reject lineage kinds a plain create cannot record", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			body string
		}{
			{
				name: "Should reject recovery without a parent",
				body: `{"agent_name":"coder","workspace":"alpha","lineage_kind":"recovery"}`,
			},
			{
				name: "Should reject fork",
				body: `{"agent_name":"coder","workspace":"alpha","parent_session_id":"sess-p","lineage_kind":"fork"}`,
			},
			{
				name: "Should reject spawn",
				body: `{"agent_name":"coder","workspace":"alpha","parent_session_id":"sess-p","lineage_kind":"spawn"}`,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				var captured atomic.Pointer[session.CreateOpts]
				fixture := newFixture(t, &captured)
				response := performRequest(t, fixture.Engine, http.MethodPost, "/sessions", []byte(tt.body))
				if response.Code != http.StatusBadRequest {
					t.Fatalf(
						"create status = %d, want %d; body=%s",
						response.Code,
						http.StatusBadRequest,
						response.Body.String(),
					)
				}
				if captured.Load() != nil {
					t.Fatal("CreateAccepted() called for a rejected lineage kind")
				}
			})
		}
	})
}

// The events transport rejects invalid component filters before querying storage.
func TestEventsRejectInvalidComponentsIT014(t *testing.T) {
	t.Parallel()
	for _, component := range []string{"memory", "nope"} {
		t.Run("Should reject component "+component, func(t *testing.T) {
			t.Parallel()
			observer := testutil.StubObserver{
				QueryEventsFn: func(context.Context, store.EventSummaryQuery) ([]store.EventSummary, error) {
					t.Fatal("invalid component reached observer")
					return nil, nil
				},
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Observer: observer})
			engine := gin.New()
			engine.GET("/api/events", handlers.ListLogs)
			response := performRequest(t, engine, http.MethodGet, "/api/events?component="+component, nil)
			if response.Code != http.StatusBadRequest ||
				!strings.Contains(response.Body.String(), "invalid event summary component") {
				t.Fatalf(
					"events status = %d body=%s, want invalid component 400",
					response.Code,
					response.Body.String(),
				)
			}
		})
	}
}

// The richer reader preserves the first terminal boundary even when a marker is corrected.
type usageBoundarySessionManager struct{ testutil.StubSessionManager }

func (s *usageBoundarySessionManager) ContextEvents(ctx context.Context, id string) (session.ContextEvents, error) {
	snapshot, err := s.StubSessionManager.ContextEvents(ctx, id)
	snapshot.ClearedBy = &contextusage.ClearedBy{CompactionID: "c1", Sequence: 12}
	return snapshot, err
}

func TestOpenAPIDocumentRepresentation(t *testing.T) {
	t.Parallel()
	t.Run("Should cache release bytes and negotiate conditional gzip responses", func(t *testing.T) {
		t.Parallel()
		raw := []byte("{\"openapi\":\"3.0.3\"}\n")
		var calls atomic.Int32
		handlers := core.NewBaseHandlers(
			&core.BaseHandlerConfig{OpenAPI: core.NewOpenAPIDocument(func() ([]byte, error) {
				calls.Add(1)
				return raw, nil
			})},
		)
		router := gin.New()
		router.GET("/api/openapi.json", handlers.GetOpenAPIDocument)
		plain := httptest.NewRecorder()
		router.ServeHTTP(
			plain,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/openapi.json", http.NoBody),
		)
		if plain.Code != 200 || !bytes.Equal(plain.Body.Bytes(), raw) || plain.Header().Get("ETag") == "" {
			t.Fatalf("plain response = %d %s", plain.Code, plain.Body)
		}
		conditional := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/openapi.json", http.NoBody)
		conditional.Header.Set("If-None-Match", "W/"+plain.Header().Get("ETag"))
		cached := httptest.NewRecorder()
		router.ServeHTTP(cached, conditional)
		if cached.Code != 304 || cached.Body.Len() != 0 {
			t.Fatalf("conditional response = %d %s", cached.Code, cached.Body)
		}
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/openapi.json", http.NoBody)
		request.Header.Set("Accept-Encoding", "gzip")
		compressed := httptest.NewRecorder()
		router.ServeHTTP(compressed, request)
		if compressed.Code != 200 || compressed.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("gzip response = %d %v", compressed.Code, compressed.Header())
		}
		reader, err := gzip.NewReader(compressed.Body)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(decoded, raw) || calls.Load() != 1 {
			t.Fatalf("decoded = %s, renders = %d", decoded, calls.Load())
		}
		request.Header.Set("Accept-Encoding", "gzip;q=0")
		uncompressed := httptest.NewRecorder()
		router.ServeHTTP(uncompressed, request)
		if uncompressed.Code != 200 || uncompressed.Header().Get("Content-Encoding") != "" ||
			!bytes.Equal(uncompressed.Body.Bytes(), raw) {
			t.Fatalf("disabled gzip response = %d %s", uncompressed.Code, uncompressed.Body)
		}
	})
	t.Run("Should return a server error when rendering fails", func(t *testing.T) {
		t.Parallel()
		handlers := core.NewBaseHandlers(
			&core.BaseHandlerConfig{
				OpenAPI: core.NewOpenAPIDocument(func() ([]byte, error) { return nil, errors.New("render failed") }),
			},
		)
		router := gin.New()
		router.GET("/api/openapi.json", handlers.GetOpenAPIDocument)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(
			recorder,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/openapi.json", http.NoBody),
		)
		if recorder.Code != 500 || !strings.Contains(recorder.Body.String(), "error") {
			t.Fatalf("response = %d %s", recorder.Code, recorder.Body)
		}
	})
}

func (s *workspaceHintProfileServiceStub) ListIdentities(ctx context.Context) ([]profilepkg.Profile, error) {
	items, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	profiles := make([]profilepkg.Profile, 0, len(items))
	for _, item := range items {
		profiles = append(profiles, item.Profile)
	}
	return profiles, nil
}

func (s sessionProfileServiceStub) ListIdentities(ctx context.Context) ([]profilepkg.Profile, error) {
	items, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	profiles := make([]profilepkg.Profile, 0, len(items))
	for _, item := range items {
		profiles = append(profiles, item.Profile)
	}
	return profiles, nil
}

type batchSeenManager struct {
	laterHandlerSessionManager
	writes int
	onMark func(context.Context)
}

func (s *batchSeenManager) AttentionTargets(
	_ context.Context,
	profile, workspace, root string,
	ids []string,
) ([]store.AttentionTarget, error) {
	if profile == store.DefaultProfileID && root == "foreign" {
		return nil, session.ErrSessionNotFound
	}
	if profile != store.DefaultProfileID || workspace != "" || root != "" || len(ids) != 0 {
		return nil, errors.New("unexpected batch scope")
	}
	return []store.AttentionTarget{{ID: "sess-a"}, {ID: "changed"}, {ID: "idle"}}, nil
}

func (s *batchSeenManager) MarkAttentionSeenWithOptions(
	ctx context.Context,
	id string,
	opts session.AttentionSeenOptions,
) (*session.Info, error) {
	if s.onMark != nil {
		s.onMark(ctx)
	}
	if !opts.AcknowledgeBlockers || opts.Expected != nil && opts.Expected.ID != id {
		return nil, errors.New("unexpected attention options")
	}
	if id == "changed" {
		return nil, session.ErrAttentionChanged
	}
	if id == "sess-a" {
		if !opts.DryRun {
			s.writes++
		}
		if opts.Result != nil {
			opts.Result.Marked, opts.Result.Acknowledged = true, true
		}
	}
	return s.MarkAttentionSeen(ctx, id)
}

// laterHandlerSessionManager adds the Later operations to the shared session stub.
type laterHandlerSessionManager struct {
	testutil.StubSessionManager
	now          time.Time
	withChildren []bool
	seenRefusal  session.AttentionBlocker
	seenErr      error
	seenFn       func(context.Context, string) (*session.Info, error)
}

func (s *laterHandlerSessionManager) MarkAttentionSeen(ctx context.Context, id string) (*session.Info, error) {
	if s.seenFn != nil {
		return s.seenFn(ctx, id)
	}
	if s.seenRefusal != session.AttentionBlockerNone {
		return nil, &session.AttentionRequiresActionError{SessionID: id, Blocker: s.seenRefusal}
	}
	if s.seenErr != nil {
		return nil, s.seenErr
	}
	info := testutil.NewSessionInfo(id)
	info.ProfileID = store.DefaultProfileID
	info.State = session.StateStopped
	info.Failure = &store.SessionFailure{Kind: store.FailureProcess}
	info.FailureSeenAt = new(s.now)
	return info, nil
}

func (s *laterHandlerSessionManager) MoveToLater(
	_ context.Context, workspaceID string, id string, req session.LaterRequest,
) (*session.Info, error) {
	if workspaceID != "ws-workspace" || id != "sess-a" {
		return nil, fmt.Errorf("MoveToLater target = %q/%q, want ws-workspace/sess-a", workspaceID, id)
	}
	if req.Reason == "invalid" {
		return nil, fmt.Errorf("%w: reason must be one line", session.ErrSessionLaterInvalid)
	}
	if req.Reason == "instance" {
		return nil, store.ErrSessionLaterInstanceMain
	}
	if req.Reason == "subagent" {
		return nil, session.ErrSubagentLaterFollowsParent
	}
	info := testutil.NewSessionInfo(id)
	info.ProfileID = store.DefaultProfileID
	info.State = session.StateStopped
	info.Later = &store.SessionLater{ParkedAt: s.now, Reason: req.Reason, ReturnAt: req.ReturnAt}
	return info, nil
}

func (s *laterHandlerSessionManager) Pin(_ context.Context, workspaceID string, id string) (*session.Info, error) {
	switch {
	case workspaceID != "ws-workspace":
		return nil, fmt.Errorf("Pin workspace = %q, want ws-workspace", workspaceID)
	case id == "sess-child":
		return nil, session.ErrSubagentPinFollowsParent
	case id == "sess-old":
		return nil, &store.SessionSupersededError{CurrentMainSessionID: "sess-main"}
	}
	info := testutil.NewSessionInfo(id)
	info.ProfileID = store.DefaultProfileID
	info.PinnedAt = new(s.now)
	return info, nil
}

func (s *laterHandlerSessionManager) Unpin(_ context.Context, _ string, id string) (*session.Info, error) {
	if id == "sess-old" {
		return nil, &store.SessionSupersededError{CurrentMainSessionID: "sess-main"}
	}
	info := testutil.NewSessionInfo(id)
	info.ProfileID = store.DefaultProfileID
	return info, nil
}

func (s *laterHandlerSessionManager) ResumeFromLater(
	_ context.Context, _ string, id string, withChildren bool,
) (*session.Info, error) {
	s.withChildren = append(s.withChildren, withChildren)
	info := testutil.NewSessionInfo(id)
	info.ProfileID = store.DefaultProfileID
	info.State = session.StateStopped
	return info, nil
}

func TestBaseHandlersAgentIdentityRoundTrip(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve identity through PUT and reject kind mutation", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentDefinitionSync = &recordingAgentDefinitionSync{}
		path := filepath.Join(fixture.HomePaths.AgentsDir, "triage", compozyconfig.AgentDefinitionFileName)
		initial, err := compozyconfig.CreateAgentDefFile(
			path,
			compozyconfig.AgentDefinitionDraft{
				Name:        "triage",
				Provider:    "codex",
				Prompt:      "Triage.",
				DisplayName: "Triage Lead",
				Description: "Watches issues",
				Kind:        "always_on",
				Appearance:  map[string]any{"version": 1, "avatar": "emoji", "emoji": "🦊", "color": "#123456"},
			},
			false,
		)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(initial)
		if err != nil {
			t.Fatal(err)
		}
		request := contract.UpdateAgentRequest{
			ExpectedDigest: digest,
			Agent:          contract.CreateAgentPayload{Name: "triage", Provider: "codex", Prompt: "Updated."},
		}
		resp := performRequest(t, fixture.Engine, http.MethodPut, "/agents/triage", mustJSON(t, request))
		if resp.Code != http.StatusOK {
			t.Fatalf("PUT: %d %s", resp.Code, resp.Body.String())
		}
		var updated contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &updated)
		if updated.Agent.Label != "Triage Lead" || updated.Agent.Kind != "always_on" ||
			updated.Agent.Appearance["emoji"] != "🦊" {
			t.Fatalf("PUT identity: %#v", updated.Agent)
		}
		request.ExpectedDigest = updated.Agent.DefinitionDigest
		request.Agent.Kind = "on_demand"
		resp = performRequest(t, fixture.Engine, http.MethodPut, "/agents/triage", mustJSON(t, request))
		var failure contract.ErrorPayload
		decodeJSON(t, resp.Body.Bytes(), &failure)
		if resp.Code != http.StatusConflict || failure.Code != "agent_kind_immutable" {
			t.Fatalf("kind mutation: %d %#v", resp.Code, failure)
		}
		stored, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil || stored.Kind != "always_on" || stored.Description != "Watches issues" {
			t.Fatalf("stored identity: %#v %v", stored, err)
		}
		resp = performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/agents/triage/duplicate",
			mustJSON(t, contract.DuplicateAgentRequest{Name: "triage-lite", Kind: "on_demand"}),
		)
		if resp.Code != http.StatusCreated {
			t.Fatalf("duplicate: %d %s", resp.Code, resp.Body.String())
		}
		var copied contract.AgentResponse
		decodeJSON(t, resp.Body.Bytes(), &copied)
		if copied.Agent.Kind != "on_demand" || copied.Agent.Label != "Triage Lead copy" {
			t.Fatalf("copy: %#v", copied.Agent)
		}
	})
	// UT-023: the v0.5.0 stays_on spelling is an input alias on PUT and both duplicate kinds.
	t.Run("Should reject stays_on on update and both duplicate locations", func(t *testing.T) {
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentDefinitionSync = &recordingAgentDefinitionSync{}
		path := filepath.Join(fixture.HomePaths.AgentsDir, "scout", compozyconfig.AgentDefinitionFileName)
		initial, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "scout", Provider: "codex", Prompt: "Scout.", Kind: "always_on",
		}, false)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := compozyconfig.AgentDefinitionDigest(initial)
		if err != nil {
			t.Fatal(err)
		}
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/agents/scout",
			mustJSON(t, contract.UpdateAgentRequest{
				ExpectedDigest: digest,
				Agent: contract.CreateAgentPayload{
					Name:     "scout",
					Provider: "codex",
					Prompt:   "Updated.",
					Kind:     "stays_on",
				},
			}),
		)
		if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "agent_kind_invalid") ||
			!strings.Contains(resp.Body.String(), compozyconfig.ErrAgentKindInvalid.Error()) {
			t.Fatalf("PUT stays_on: %d %s", resp.Code, resp.Body.String())
		}
		assertAgentFileKind(t, path, "always_on")
		for _, tc := range []struct {
			name    string
			request contract.DuplicateAgentRequest
		}{
			{"scout-top", contract.DuplicateAgentRequest{Name: "scout-top", Kind: "stays_on"}},
			{"scout-override", contract.DuplicateAgentRequest{
				Name: "scout-override", Overrides: &contract.DuplicateAgentOverrides{Kind: "stays_on"},
			}},
		} {
			resp := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/agents/scout/duplicate",
				mustJSON(t, tc.request),
			)
			if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "agent_kind_invalid") ||
				!strings.Contains(resp.Body.String(), compozyconfig.ErrAgentKindInvalid.Error()) {
				t.Fatalf("duplicate: %d %s", resp.Code, resp.Body.String())
			}
		}
	})
}

func assertAgentFileKind(t *testing.T, path string, want string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "kind: "+want) || strings.Contains(string(body), "stays_on") {
		t.Fatalf("%s = %q, want kind: %s", path, body, want)
	}
}

type draftInstructionsSessions struct {
	testutil.StubSessionManager
	err error
}

var _ core.AgentInstructionsDrafter = &draftInstructionsSessions{}

func (s *draftInstructionsSessions) DraftInstructions(
	_ context.Context,
	req session.DraftInstructionsRequest,
) (string, error) {
	if req.Goal != "Review requests" || req.Provider != "codex" {
		return "", errors.New("unexpected draft request")
	}
	return "Review requests and report outcomes.", s.err
}

func TestDraftAgentInstructionsEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"Should return draft instructions", nil, 200, `"instructions":"Review requests and report outcomes."`},
		{"Should report unsupported triage", acp.ErrTriageUnsupported, 422, `"code":"triage_unsupported"`},
		{"Should report drafting failure", errors.New("provider failed"), 502, `"code":"agent_draft_failed"`},
		{"Should report drafting timeout", errors.Join(session.ErrAgentDraftFailed, context.DeadlineExceeded), 502, `"code":"agent_draft_failed"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.Sessions = &draftInstructionsSessions{err: tc.err}
			fixture.Engine.POST("/agents/draft-instructions", fixture.Handlers.DraftAgentInstructions)
			response := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(
				t.Context(),
				"POST",
				"/agents/draft-instructions",
				strings.NewReader(`{"goal":"Review requests","runtime":{"provider":"codex"}}`),
			)
			request.Header.Set("Content-Type", "application/json")
			fixture.Engine.ServeHTTP(response, request)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.body) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
		})
	}
}

// Invariant (UT-005/036): agent create and update commit sidecars before approval,
// and surface approval failures without undoing durable authoring. Owner: API agent
// authoring; canonical suite: handlers_test.go.
func TestBaseHandlersWorkspaceAgentMCPApproval(t *testing.T) {
	t.Parallel()
	fixture, path := workspaceAgentMCPFixture(t)
	calls := 0
	settings := &agentMCPApprovalSettings{
		stubSettingsService: &stubSettingsService{},
		record: func(_ context.Context, write settingspkg.WorkspaceMCPWrite) (string, error) {
			calls++
			if write.WorkspaceID != "ws-agent" || !strings.HasSuffix(write.SourceID, compozyconfig.MCPJSONName) {
				t.Fatalf("approval identity=%+v", write)
			}
			if err := write.Write(); err != nil {
				return "", err
			}
			committed, err := write.ReadCommitted()
			if err != nil || committed.Command != write.Server.Command {
				t.Fatalf("committed=%+v %v", committed, err)
			}
			return "saved but waiting for approval", nil
		},
	}
	fixture.Handlers.Settings = &failedAgentConsent{settings}
	payload := contract.CreateAgentPayload{
		Name:       "worker",
		Provider:   "codex",
		Prompt:     "Work.",
		MCPServers: []contract.AgentMCPServerInput{{Name: "local", Command: "fixture", Args: []string{"first"}}},
	}
	created := performRequest(
		t,
		fixture.Engine,
		http.MethodPost,
		"/agents",
		mustJSON(
			t,
			contract.CreateAgentRequest{Scope: contract.AgentCreateScopeWorkspace, Workspace: "alpha", Agent: payload},
		),
	)
	if created.Code != http.StatusCreated ||
		!strings.Contains(created.Body.String(), "saved but waiting for approval") ||
		calls != 1 {
		t.Fatalf("create=%d %s calls=%d", created.Code, created.Body.String(), calls)
	}
	var response contract.AgentResponse
	decodeJSON(t, created.Body.Bytes(), &response)
	if !slices.Equal(response.WarningCodes, []string{"", "project_agent_approval_failed"}) ||
		len(response.Warnings) != 2 || response.Warnings[1] == "" {
		t.Fatalf("agent warnings = %v, codes = %v", response.Warnings, response.WarningCodes)
	}
	agent, err := compozyconfig.LoadAgentDefFile(path)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := compozyconfig.AgentDefinitionDigest(agent)
	if err != nil {
		t.Fatal(err)
	}
	payload.MCPServers[0].Args = []string{"second"}
	updated := performRequest(
		t,
		fixture.Engine,
		http.MethodPut,
		"/agents/worker",
		mustJSON(t, contract.UpdateAgentRequest{Workspace: "alpha", ExpectedDigest: digest, Agent: payload}),
	)
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), "saved but waiting for approval") ||
		calls != 2 {
		t.Fatalf("update=%d %s calls=%d", updated.Code, updated.Body.String(), calls)
	}
	agent, err = compozyconfig.LoadAgentDefFile(path)
	if err != nil || len(agent.MCPServers) != 1 || len(agent.MCPServers[0].Args) != 1 ||
		agent.MCPServers[0].Args[0] != "second" {
		t.Fatalf("durable sidecar=%+v %v", agent.MCPServers, err)
	}
}

func workspaceAgentMCPFixture(t *testing.T) (handlerFixture, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(
		root,
		compozyconfig.DirName,
		compozyconfig.ProfilesDirName,
		"default",
		compozyconfig.AgentsDirName,
		"worker",
		compozyconfig.AgentDefinitionFileName,
	)
	workspaces := testutil.StubWorkspaceService{
		ResolveForProfileFn: func(_ context.Context, _, profile string) (workspacepkg.ResolvedWorkspace, error) {
			resolved := workspacepkg.ResolvedWorkspace{
				ID: "ws-agent", RootDir: root,
				ProfileName: profile,
				Config:      compozyconfig.Config{Defaults: compozyconfig.DefaultsConfig{Provider: "codex"}},
			}
			if agent, err := compozyconfig.LoadAgentDefFile(path); err == nil {
				resolved.Agents = []compozyconfig.AgentDef{agent}
			} else if !errors.Is(err, os.ErrNotExist) {
				return resolved, err
			}
			return resolved, nil
		},
	}
	fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, testutil.StubObserver{}, workspaces)
	return fixture, path
}

type failedAgentConsent struct {
	*agentMCPApprovalSettings
}

func (*failedAgentConsent) RecordProjectAgentWrite(
	context.Context, string, string, *compozyconfig.AgentDef, compozyconfig.AgentDef,
) error {
	return errors.New("approval unavailable")
}

type agentMCPApprovalSettings struct {
	*stubSettingsService
	record func(context.Context, settingspkg.WorkspaceMCPWrite) (string, error)
}

func (s *agentMCPApprovalSettings) RecordWorkspaceMCPWrite(
	ctx context.Context,
	write settingspkg.WorkspaceMCPWrite,
) (string, error) {
	return s.record(ctx, write)
}

// Invariant: MCP summary decorates detail only and scoped reads authorize before reading inventory. Owner: session HTTP core; canonical handler suite (UT-083).
func TestSessionMCPDetailAndScope(t *testing.T) {
	// Invariant: current summaries decorate HTTP detail without rebuilding the full MCP read model.
	// Owner: shared HTTP/UDS handlers; canonical suite: MCP detail and scope.
	t.Run("Should reuse the current summary on session detail", func(t *testing.T) {
		t.Parallel()
		info := testutil.NewSessionInfo("sess-mcp")
		info.WorkspaceID, info.ProfileID = "ws-mcp", store.DefaultProfileID
		base := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
		}
		fixture := newHandlerFixture(t, base, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		reader := &sessionMCPSummaryHandlerStub{sessionMCPHandlerStub: &sessionMCPHandlerStub{
			SessionManager: fixture.Handlers.Sessions,
		}, summary: session.MCPSummary{Usable: 7, PendingReload: true}}
		fixture.Handlers.Sessions = reader
		response := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/ws-mcp/sessions/sess-mcp", nil)
		var payload contract.SessionResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || payload.Session.MCPSummary == nil ||
			*payload.Session.MCPSummary != reader.summary || reader.reads != 0 {
			t.Fatalf("detail=%d %s, full reads=%d", response.Code, response.Body.String(), reader.reads)
		}
		response = performRequest(t, fixture.Engine, http.MethodGet, "/sessions/sess-mcp?skip_mcp_summary=true", nil)
		var routing contract.SessionResponse
		if err := json.Unmarshal(response.Body.Bytes(), &routing); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || routing.Session.ID != info.ID ||
			routing.Session.ProfileID != info.ProfileID ||
			routing.Session.MCPSummary != nil ||
			reader.summaryReads != 1 {
			t.Fatalf(
				"routing detail=%d %s, summary reads=%d",
				response.Code,
				response.Body.String(),
				reader.summaryReads,
			)
		}
		info.Type = session.SessionTypeTriage
		hidden := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions/sess-mcp?all_profiles=true&skip_mcp_summary=true",
			nil,
		)
		if hidden.Code != http.StatusNotFound || hidden.Body.Len() == 0 || reader.summaryReads != 1 {
			t.Fatalf(
				"triage routing detail=%d %s, summary reads=%d",
				hidden.Code,
				hidden.Body.String(),
				reader.summaryReads,
			)
		}
	})
	t.Parallel()
	t.Run("Should warn about a failed summary and not about a removed worktree", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			err  error
			warn bool
		}{
			"removed worktree": {err: fmt.Errorf("resolve worktree: %w", worktree.ErrMissing)},
			"failed read":      {err: errors.New("inventory failed"), warn: true},
		} {
			info := testutil.NewSessionInfo("sess-mcp")
			info.WorkspaceID, info.ProfileID = "ws-mcp", store.DefaultProfileID
			base := &testutil.StubSessionManager{
				StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
			}
			fixture := newHandlerFixture(t, base, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			var logs bytes.Buffer
			fixture.Handlers.Logger = slog.New(slog.NewTextHandler(&logs, nil))
			fixture.Handlers.Sessions = &sessionMCPSummaryHandlerStub{
				sessionMCPHandlerStub: &sessionMCPHandlerStub{SessionManager: fixture.Handlers.Sessions},
				summaryErr:            tc.err,
			}
			response := performRequest(
				t, fixture.Engine, http.MethodGet, "/workspaces/ws-mcp/sessions/sess-mcp", nil,
			)
			warned := strings.Contains(logs.String(), "session MCP summary unavailable")
			if response.Code != http.StatusOK || warned != tc.warn {
				t.Fatalf("%s: detail=%d, log=%q, want a warning %v", name, response.Code, logs.String(), tc.warn)
			}
		}
	})
	t.Run("Should omit waiting previews from app-token reads without mutating operator rows", func(t *testing.T) {
		t.Parallel()
		info := testutil.NewSessionInfo("sess-mcp")
		info.WorkspaceID, info.ProfileID = "ws-mcp", store.DefaultProfileID
		base := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
		}
		fixture := newHandlerFixture(t, base, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		reader := &sessionMCPHandlerStub{
			SessionManager: fixture.Handlers.Sessions,
			result: session.MCP{
				SessionID: info.ID,
				CompozyServers: []session.MCPServerRow{
					{
						Name:    "docs",
						State:   "waiting_approval",
						Command: "private-command",
						Args:    []string{"private-arg"},
						URL:     "https://private.test",
						Source:  session.MCPServerSource{Kind: "workspace", Path: "/private/path"},
					},
				},
			},
		}
		fixture.Handlers.Sessions = reader
		fixture.Engine.GET("/workspaces/:workspace_id/sessions/:session_id/mcp", fixture.Handlers.GetSessionMCP)
		request := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/workspaces/ws-mcp/sessions/sess-mcp/mcp", http.NoBody,
		)
		request = request.WithContext(core.ContextWithAppToken(request.Context(), apptoken.Token{}))
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)
		if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "private") ||
			!strings.Contains(response.Body.String(), "waiting_approval") {
			t.Fatalf("response=%d %s", response.Code, response.Body.String())
		}
		if reader.result.CompozyServers[0].Command != "private-command" {
			t.Fatal("operator row was mutated")
		}
	})

	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"Should map unavailable checks to service unavailable", toolspkg.ErrToolUnavailable, 503},
		{"Should map unavailable settings checks to service unavailable", settingspkg.ErrUnavailable, 503},
		{"Should reject a disabled check source", toolspkg.NewValidationError("name", toolspkg.ReasonSourceDisabled, "source disabled"), 400},
		{"Should map client cancellation", context.Canceled, 499},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			info := testutil.NewSessionInfo("sess-mcp")
			info.WorkspaceID, info.ProfileID = "ws-mcp", store.DefaultProfileID
			base := &testutil.StubSessionManager{
				StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
			}
			fixture := newHandlerFixture(t, base, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			fixture.Handlers.Sessions = &sessionMCPHandlerStub{SessionManager: fixture.Handlers.Sessions, err: tc.err}
			fixture.Engine.POST(
				"/workspaces/:workspace_id/sessions/:session_id/mcp/servers/:name/check",
				fixture.Handlers.CheckSessionMCP,
			)
			response := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/workspaces/ws-mcp/sessions/sess-mcp/mcp/servers/docs/check",
				nil,
			)
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if response.Code != tc.status || payload.Error != tc.err.Error() {
				t.Fatalf("response=%d %s, want %d %q", response.Code, response.Body.String(), tc.status, tc.err.Error())
			}
		})
	}

	t.Run("Should scope a check before forwarding its exact server owner", func(t *testing.T) {
		t.Parallel()
		info := testutil.NewSessionInfo("sess-mcp")
		info.WorkspaceID, info.ProfileID = "ws-mcp", store.DefaultProfileID
		base := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
		}
		fixture := newHandlerFixture(t, base, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		checker := &sessionMCPHandlerStub{
			SessionManager: fixture.Handlers.Sessions,
			result:         session.MCP{SessionID: info.ID},
		}
		fixture.Handlers.Sessions = checker
		fixture.Engine.POST(
			"/workspaces/:workspace_id/sessions/:session_id/mcp/servers/:name/check",
			fixture.Handlers.CheckSessionMCP,
		)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-mcp/sessions/sess-mcp/mcp/servers/docs/check?owner=extension:docs",
			nil,
		)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "sess-mcp") ||
			checker.checkName != "docs" ||
			checker.checkOwner != "extension:docs" {
			t.Fatalf("check = %d %s, %+v", response.Code, response.Body.String(), checker)
		}
		response = performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/foreign/sessions/sess-mcp/mcp/servers/docs/check",
			nil,
		)
		if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "error") ||
			checker.checks != 1 {
			t.Fatalf("foreign check = %d %s, calls=%d", response.Code, response.Body.String(), checker.checks)
		}
	})

	t.Run("Should return the session without a summary when the MCP read model fails", func(t *testing.T) {
		t.Parallel()
		info := testutil.NewSessionInfo("sess-mcp")
		info.WorkspaceID = "ws-mcp"
		info.ProfileID = store.DefaultProfileID
		base := &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
		}
		fixture := newHandlerFixture(t, base, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.Sessions = &sessionMCPHandlerStub{
			SessionManager: fixture.Handlers.Sessions,
			err:            errors.New("session: MCP read model unavailable"),
		}
		detail := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/ws-mcp/sessions/sess-mcp", nil)
		if detail.Code != http.StatusOK {
			t.Fatalf("detail %d: %s", detail.Code, detail.Body.String())
		}
		var payload contract.SessionResponse
		if err := json.Unmarshal(detail.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Session.ID != info.ID || payload.Session.MCPSummary != nil {
			t.Fatalf("session=%+v", payload.Session)
		}
	})
	for _, count := range []int{0, 1} {
		t.Run(fmt.Sprintf("Should decorate only detail for %d servers UT-083", count), func(t *testing.T) {
			t.Parallel()
			info := testutil.NewSessionInfo("sess-mcp")
			info.WorkspaceID = "ws-mcp"
			info.ProfileID = store.DefaultProfileID
			base := &testutil.StubSessionManager{
				StatusFn:  func(context.Context, string) (*session.Info, error) { return info, nil },
				ListAllFn: func(context.Context) ([]*session.Info, error) { return []*session.Info{info}, nil },
			}
			fixture := newHandlerFixture(t, base, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			reader := &sessionMCPHandlerStub{
				SessionManager: fixture.Handlers.Sessions,
				result: session.MCP{
					SessionID:  info.ID,
					MCPSummary: session.MCPSummary{Attention: count},
				},
			}
			if count > 0 {
				reader.result.CompozyServers = []session.MCPServerRow{{Name: "linear", State: "needs_sign_in"}}
			}
			fixture.Handlers.Sessions = reader
			fixture.Engine.GET("/workspaces/:workspace_id/sessions/:session_id/mcp", fixture.Handlers.GetSessionMCP)
			detail := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/ws-mcp/sessions/sess-mcp", nil)
			if detail.Code != http.StatusOK {
				t.Fatalf("detail %d: %s", detail.Code, detail.Body.String())
			}
			var payload contract.SessionResponse
			if err := json.Unmarshal(detail.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if (payload.Session.MCPSummary != nil) != (count > 0) {
				t.Fatalf("summary=%+v", payload.Session.MCPSummary)
			}
			list := core.SessionPayloadsFromInfos([]*session.Info{info}, 0)
			data, err := json.Marshal(list)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "mcp_summary") {
				t.Fatalf("list contains summary: %s", data)
			}
			for _, path := range []string{"/workspaces/another/sessions/sess-mcp/mcp", "/workspaces/ws-mcp/sessions/sess-mcp/mcp?profile=other"} {
				before := reader.reads
				denied := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
				if denied.Code == http.StatusOK || reader.reads != before || denied.Body.Len() == 0 {
					t.Fatalf(
						"scope leaked: %d %s reads %d -> %d",
						denied.Code,
						denied.Body.String(),
						before,
						reader.reads,
					)
				}
			}
		})
	}
}

type sessionMCPHandlerStub struct {
	checks                int
	checkName, checkOwner string
	core.SessionManager
	result session.MCP
	err    error
	reads  int
}

var _ session.MCPReader = (*sessionMCPHandlerStub)(nil)

func (s *sessionMCPHandlerStub) ListSessionMCP(context.Context, string) (session.MCP, error) {
	s.reads++
	return s.result, s.err
}

func (s *sessionMCPHandlerStub) CheckSessionMCP(_ context.Context, _ string, name, owner string) (session.MCP, error) {
	s.checks++
	s.checkName, s.checkOwner = name, owner
	return s.result, s.err
}

type sessionMCPSummaryHandlerStub struct {
	*sessionMCPHandlerStub
	summary      session.MCPSummary
	summaryErr   error
	summaryReads int
}

var _ interface {
	SessionMCPSummary(context.Context, string) (*session.MCPSummary, error)
} = (*sessionMCPSummaryHandlerStub)(nil)

func (s *sessionMCPSummaryHandlerStub) SessionMCPSummary(context.Context, string) (*session.MCPSummary, error) {
	s.summaryReads++
	if s.summaryErr != nil {
		return nil, s.summaryErr
	}
	return &s.summary, nil
}

func TestCredentialCallerBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("Should limit pending choices without changing the signed request", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		if err := db.InsertWorkspace(
			ctx,
			workspacepkg.Workspace{ID: "ws", Name: "project", RootDir: t.TempDir()},
		); err != nil {
			t.Fatal(err)
		}
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID: "s", ProfileID: store.DefaultProfileID, WorkspaceID: "ws", AgentName: "coder",
			Provider: "claude", State: "active", RuntimeStatus: store.SessionRuntimeUnbound,
		}); err != nil {
			t.Fatal(err)
		}
		const id = "crq_offer"
		subject := []byte(`{"type":"request","request_id":"crq_offer","asked_seconds":14400}`)
		digest := remoteproto.CredentialDigest(subject)
		original := []int64{3600, 14400}
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
			return tx.Insert(credential.Request{
				RequestID: id, SessionID: "s", WorkspaceID: "ws", ProfileID: store.DefaultProfileID,
				Subject: subject, SubjectDigest: digest, UseDigest: "use", OfferedSeconds: original,
				CreatedAt: at, ExpiresAt: at.Add(time.Hour),
			})
		}); err != nil {
			t.Fatal(err)
		}
		var limit time.Duration
		fixture.Handlers.Credentials = credential.New(credential.Options{
			Store: db, Limits: func() (time.Duration, time.Duration) { return time.Hour, limit },
		})
		core.RegisterCredentialRoutes(fixture.Engine.Group("/api"), fixture.Handlers)
		get := func(ctx context.Context, path string, result any) {
			t.Helper()
			reply := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				reply,
				httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/credentials/requests"+path, nil),
			)
			if reply.Code != http.StatusOK {
				t.Fatalf("GET requests%s returned %d", path, reply.Code)
			}
			if err := json.Unmarshal(reply.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
		assertOffer := func(r contract.CredentialRequest, want []int64) {
			t.Helper()
			if r.RequestID != id || r.Subject != base64.RawURLEncoding.EncodeToString(subject) {
				t.Fatal("the request identity or subject changed")
			}
			if r.OfferedSeconds == nil || !reflect.DeepEqual(*r.OfferedSeconds, want) {
				t.Fatalf("expected offered_seconds %v at limit %s", want, limit)
			}
		}
		phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		for _, tc := range []struct {
			limit time.Duration
			want  []int64
		}{
			{4 * time.Hour, original},
			{time.Hour, []int64{3600}},
			{0, []int64{}},
			{8 * time.Hour, original},
		} {
			limit = tc.limit
			var detail contract.CredentialRequestResponse
			get(ctx, "/"+id, &detail)
			assertOffer(detail.Request, tc.want)
			var list contract.CredentialRequestsResponse
			get(phone, "", &list)
			if len(list.Requests) != 1 {
				t.Fatal("expected one pending request")
			}
			assertOffer(list.Requests[0], tc.want)
		}
		limit = 0
		actor := credential.Actor{LocalOperator: true, DeviceID: credential.LocalDeviceID}
		resolved, err := fixture.Handlers.Credentials.Deny(ctx, actor, id)
		if err != nil || resolved.SubjectDigest != digest || !bytes.Equal(resolved.Subject, subject) {
			t.Fatal("the stored subject or digest changed", err)
		}
		var detail contract.CredentialRequestResponse
		get(ctx, "/"+id, &detail)
		assertOffer(detail.Request, original)
	})
	t.Run(
		"Should require a current caller and an approval proof on the credential routes (IT-004)",
		func(t *testing.T) {
			t.Parallel()
			info := testutil.NewSessionInfo("session")
			manager := &testutil.StubSessionManager{
				StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
				ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
					return session.PromptRunIdentity{
						RunID:       "run",
						Generation:  1,
						SessionID:   info.ID,
						ProfileID:   info.ProfileID,
						WorkspaceID: info.WorkspaceID,
					}, nil
				},
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "compozy.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
					t.Error(err)
				}
			})
			fixture.Handlers.Credentials = credential.New(
				credential.Options{
					Store:      db,
					Authorized: func(context.Context, remoteproto.DeviceID) bool { return true },
				},
			)
			core.RegisterCredentialRoutes(fixture.Engine.Group("/api"), fixture.Handlers)
			sources := onepassword.NewManager(db, nil, nil)
			t.Cleanup(sources.Close)
			fixture.Handlers.CredentialSources = sources
			core.RegisterCredentialSourceRoutes(fixture.Engine.Group("/api"), fixture.Handlers)
			local := t.Context()
			app := core.ContextWithAppToken(local, apptoken.Token{})
			desktop := testutil.RemoteRequestContext(t, remoteproto.ScopeSessions)
			unscoped := testutil.RemoteRequestContext(t, remoteproto.ScopeTerminal)
			phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
			call := func(ctx context.Context, agent bool, method, path string) int {
				t.Helper()
				req := httptest.NewRequestWithContext(ctx, method, "/api/credentials/"+path, strings.NewReader("{}"))
				req.Header.Set("Content-Type", "application/json")
				if agent {
					req.Header.Set(agentidentity.HeaderSessionID, info.ID)
					req.Header.Set(agentidentity.HeaderAgent, info.AgentName)
				}
				reply := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(reply, req)
				return reply.Code
			}
			for _, tc := range []struct {
				method, path string
				session      bool
			}{
				{"GET", "requests", true}, {"GET", "requests/missing", true}, {"GET", "grants", true}, {"GET", "uses", false}, {"POST", "requests/id/approve", false}, {"POST", "requests/id/deny", false}, {"POST", "requests/id/cancel", true}, {"DELETE", "grants/id", false}, {"GET", "signing-context", false}, {"GET", "approvers", false}, {"POST", "approvers/challenges", false}, {"POST", "approvers", false}, {"POST", "approvers/id/confirm", false}, {"DELETE", "approvers/id", false},
			} {
				for _, ctx := range []context.Context{app, unscoped} {
					if code := call(ctx, false, tc.method, tc.path); code != 403 {
						t.Errorf("unauthorized %s = %d", tc.path, code)
					}
				}
				if got := call(
					local,
					true,
					tc.method,
					tc.path,
				); !tc.session && got != 403 ||
					tc.session && got != 200 && got != 404 {
					t.Errorf("agent %s = %d", tc.path, got)
				}
			}
			assertCredentialSourceCallers(t, call, fixture.Engine)
			for _, ctx := range []context.Context{local, desktop, phone} {
				if got := call(ctx, false, "GET", "signing-context"); got != 200 {
					t.Error("context", got)
				}
				if got := call(ctx, false, "POST", "requests/id/approve"); got != 403 {
					t.Error("unsigned approval", got)
				}
				if got := call(ctx, false, "POST", "requests/id/cancel"); got != 400 {
					t.Error("operator cancellation", got)
				}
			}
			if got := call(local, true, "GET", "requests?session=other"); got != 404 {
				t.Error("foreign session", got)
			}
		},
	)
	t.Run("Should preserve an explicit empty input and a zero delivery count (IT-014)", func(t *testing.T) {
		t.Parallel()
		var input contract.TerminalAnswerInputRequest
		if err := json.Unmarshal(
			[]byte(`{"input":""}`),
			&input,
		); err != nil || input.Input == nil || *input.Input != "" ||
			input.Credential != nil {
			t.Fatal("empty input", err)
		}
		for _, value := range []*int{new(0), nil} {
			data, err := json.Marshal(
				contract.TerminalInputAnswerResponse{DeliveredBytes: value, Delivered: value == nil},
			)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(`"delivered_bytes":0`)) != (value != nil) {
				t.Error("delivery count presence")
			}
		}
	})
}

func assertCredentialSourceCallers(
	t *testing.T,
	call func(context.Context, bool, string, string) int,
	router http.Handler,
) {
	t.Helper()
	local := t.Context()
	app := core.ContextWithAppToken(local, apptoken.Token{})
	admin := testutil.RemoteRequestContext(t, remoteproto.ScopeAdmin)
	desktop := testutil.RemoteRequestContext(t, remoteproto.ScopeSessions)
	phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
	for _, tc := range []struct {
		method, path    string
		operator, agent int
	}{
		{"GET", "source", 200, 403}, {"PUT", "source", 409, 403}, {"POST", "source/check", 409, 403},
		{"DELETE", "source", 204, 403}, {"GET", "items", 409, 409}, {"GET", "items/fields?ref=op://v/i", 409, 409},
	} {
		for _, ctx := range []context.Context{app, desktop, phone} {
			if got := call(ctx, false, tc.method, tc.path); got != 403 {
				t.Errorf("unauthorized %s %s = %d", tc.method, tc.path, got)
			}
		}
		for _, ctx := range []context.Context{local, admin} {
			if got := call(ctx, false, tc.method, tc.path); got != tc.operator {
				t.Errorf("operator %s %s = %d", tc.method, tc.path, got)
			}
		}
		if got := call(local, true, tc.method, tc.path); got != tc.agent {
			t.Errorf("agent %s %s = %d", tc.method, tc.path, got)
		}
	}
	for _, path := range []string{"items?profile=foreign", "items?all_profiles=true", "items/fields?profile=foreign"} {
		if got := call(local, true, "GET", path); got != 404 {
			t.Error("foreign profile", got)
		}
	}
	request := httptest.NewRequestWithContext(
		admin,
		"PUT",
		"/api/credentials/source",
		strings.NewReader(`{"reset_approvers":true}`),
	)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != 403 {
		t.Error("remote reset", response.Code)
	}
}

type transcriptToolSessions struct {
	testutil.StubSessionManager
	db *sessiondb.SessionDB
}

func (s *transcriptToolSessions) TranscriptToolDetail(
	ctx context.Context,
	id, entryID, callID string,
) (transcript.ToolDetail, bool, error) {
	if id != "sess-tools" {
		return transcript.ToolDetail{}, false, session.ErrSessionNotFound
	}
	detail, found, err := s.db.TranscriptToolDetail(ctx, entryID, callID)
	detail.Epoch = 3
	return detail, found, err
}

func newToolTranscript(t *testing.T, workspace string) (handlerFixture, *transcriptToolSessions) {
	t.Helper()
	db, err := sessiondb.OpenSessionDB(
		t.Context(),
		// Global sessions retain the workspace identity of their original events.db.
		store.SessionDBOwner{SessionID: "sess-tools", WorkspaceID: cmp.Or(workspace, "ws-created")},
		filepath.Join(t.TempDir(), "events.db"),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	manager := &transcriptToolSessions{db: db}
	manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
		info := testutil.NewSessionInfo(id)
		info.State, info.TranscriptEpoch, info.WorkspaceID = session.StateStopped, 3, workspace
		return info, nil
	}
	manager.TranscriptPageFn = func(ctx context.Context, _ string, query transcript.PageQuery) (transcript.Page, error) {
		page, err := db.TranscriptPage(ctx, query)
		page.Epoch = 3
		return page, err
	}
	manager.TranscriptChangesFn = func(ctx context.Context, _ string, query transcript.ChangeQuery) (transcript.ChangePage, error) {
		page, err := db.TranscriptChanges(ctx, query)
		page.Epoch = 3
		return page, err
	}
	fixture := newHandlerFixture(
		t,
		&manager.StubSessionManager,
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.Sessions = manager
	fixture.Handlers.Profiles = sessionProfileServiceStub{}
	return fixture, manager
}

func (s *transcriptToolSessions) recordToolEvent(t *testing.T, turn, kind, fields string) {
	t.Helper()
	if err := s.db.Record(t.Context(), store.SessionEvent{
		TurnID:    turn,
		Type:      kind,
		AgentName: "coder",
		Content: fmt.Sprintf(
			`{"schema":%q,"type":%q,"turn_id":%q,%s}`,
			transcript.CanonicalSchema,
			kind,
			turn,
			fields,
		),
	}); err != nil {
		t.Fatal(err)
	}
}

func toolTranscriptPage(t *testing.T, fixture handlerFixture, path string) contract.SessionTranscriptResponse {
	t.Helper()
	response := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
	var page contract.SessionTranscriptResponse
	if err := json.Unmarshal(
		response.Body.Bytes(),
		&page,
	); err != nil || response.Code != http.StatusOK ||
		len(page.Entries) == 0 {
		t.Fatalf("GET %s = %d %s, %v", path, response.Code, response.Body, err)
	}
	return page
}

func TestSessionTranscriptToolDetails(t *testing.T) {
	t.Parallel()
	const root = "/workspaces/ws-workspace/sessions/sess-tools/"
	for _, tc := range []struct{ name, path, message string }{
		{"Should reject an unknown page mode", "transcript?tool_details=short", `invalid tool_details query: "short"; use inline or reference`},
		{"Should reject an unknown stream mode", "stream?tool_details=short", `invalid tool_details query: "short"; use inline or reference`},
		{"Should reject raw frames", "stream?frames=raw&tool_details=reference", "tool_details=reference is not supported for raw frames; use frames=transcript"},
		{"Should reject inherited references", "transcript/inherited?tool_details=reference", "tool_details=reference is not supported for the inherited transcript"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := newHandlerFixture(
				t,
				testSessionManager("ws-workspace", "sess-tools"),
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			response := performRequest(t, fixture.Engine, http.MethodGet, root+tc.path, nil)
			var payload contract.ErrorPayload
			if err := json.Unmarshal(
				response.Body.Bytes(),
				&payload,
			); err != nil || response.Code != http.StatusBadRequest || payload.Error != tc.message ||
				payload.Code != "" {
				t.Fatalf("GET %s = %d %s, %v", tc.path, response.Code, response.Body, err)
			}
		})
	}
	for _, mode := range []string{"inline", "reference"} {
		t.Run("Should preserve closed cards in pages and stream frames with images "+mode, func(t *testing.T) {
			t.Parallel()
			fixture, manager := newToolTranscript(t, "ws-workspace")
			manager.recordToolEvent(t, "turn", acp.EventTypeUserMessage, `"message_id":"prompt","text":"inspect"`)
			const image = `{"type":"image","mimeType":"image/png","data":"c2NyZWVuc2hvdC1ieXRlcw=="}`
			result := func(id string, size int) string {
				return fmt.Sprintf(
					`"tool_call_id":%q,"tool_result":{"stdout":%q,"raw_output":%s}`,
					id,
					strings.Repeat("o", size),
					image,
				)
			}
			for _, id := range []string{"small", "large", "running"} {
				manager.recordToolEvent(t, "turn", acp.EventTypeToolCall, fmt.Sprintf(
					`"tool_call_id":%q,"tool_name":"Read","tool_input":{"path":"a.png","image":%s},"raw":{"rawInput":{"path":"a.png"}}`,
					id,
					image,
				))
				if id == "small" {
					manager.recordToolEvent(t, "turn", acp.EventTypeToolResult, result(id, 10))
				}
				if id == "large" {
					manager.recordToolEvent(t, "turn", acp.EventTypeToolResult, result(id, 8192))
				}
			}
			query := "tool_images=" + mode
			full := toolTranscriptPage(t, fixture, root+"transcript?"+query)
			reference := toolTranscriptPage(t, fixture, root+"transcript?tool_details=reference&"+query)
			if len(full.Entries) != 2 || len(reference.Entries) != 2 {
				t.Fatalf("full and reference counts = %d, %d", len(full.Entries), len(reference.Entries))
			}
			want := reference.Entries[1]
			if len(want.Message.Parts) != 6 {
				t.Fatalf("unexpected parts: %+v", want.Message.Parts)
			}
			for i, part := range want.Message.Parts {
				inline := full.Entries[1].Message.Parts[i]
				switch part.ToolCallID {
				case "small", "running":
					if part.Details != nil || !reflect.DeepEqual(part, inline) {
						t.Fatalf("incomplete part: %+v", part)
					}
				case "large":
					if part.Details == nil || len(part.Details.Images) != 1 || part.Details.Images[0].Bytes != 16 ||
						len(part.Output)+len(part.RawInput)+len(part.Data) != 0 {
						t.Fatalf("invalid card: %+v", part)
					}
				default:
					if !bytes.Contains(inline.Data, []byte(`"raw"`)) || bytes.Contains(part.Data, []byte(`"raw"`)) {
						t.Fatalf("event retained raw or control lacked raw: %s / %s", part.Data, inline.Data)
					}
				}
			}
			detailPath := root + "transcript/tools/large?entry_id=" + url.QueryEscape(want.Message.ID) + "&" + query
			detail := performRequest(t, fixture.Engine, http.MethodGet, detailPath, nil)
			var got transcript.ToolDetail
			if err := json.Unmarshal(
				detail.Body.Bytes(),
				&got,
			); err != nil || detail.Code != http.StatusOK || detail.Header().Get("Cache-Control") != "no-store" ||
				got.EntryID != want.Message.ID || got.Epoch != reference.Epoch || got.Generation != reference.Generation ||
				got.UpdatedSequence != want.Sequence ||
				got.PartUpdatedSequence <= 0 || got.PartUpdatedSequence >= got.UpdatedSequence ||
				want.Message.Parts[2].Details == nil ||
				got.PartUpdatedSequence != want.Message.Parts[2].Details.UpdatedSequence ||
				!reflect.DeepEqual(got.Part, full.Entries[1].Message.Parts[2]) {
				t.Fatalf("detail = %d %s, %v", detail.Code, detail.Body, err)
			}

			path := root + "stream?tool_details=reference&" + query
			snapshot := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
			var seed contract.TranscriptSnapshotPayload
			for _, frame := range testutil.ParseSSE(t, snapshot.Body.String()) {
				if frame.Event == contract.SessionStreamEventTranscriptSnapshot {
					testutil.DecodeSSEData(t, frame, &seed)
				}
			}
			if snapshot.Code != http.StatusOK || !reflect.DeepEqual(seed.Entries, reference.Entries) {
				t.Fatalf("snapshot = %d %s", snapshot.Code, snapshot.Body)
			}
			changes := manager.TranscriptChangesFn
			manager.TranscriptChangesFn = func(ctx context.Context, id string, q transcript.ChangeQuery) (transcript.ChangePage, error) {
				page, err := changes(ctx, id, q)
				if q.AfterSequence == 1 && err == nil {
					manager.recordToolEvent(t, "turn", acp.EventTypeToolResult, result("running", 8192))
					page.HasMore = true
				}
				return page, err
			}
			path += fmt.Sprintf("&after_sequence=1&epoch=3&generation=%d&parts_patch=true", reference.Generation)
			delta := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
			var frames []transcript.Entry
			for _, frame := range testutil.ParseSSE(t, delta.Body.String()) {
				if frame.Event == contract.SessionStreamEventTranscriptDelta {
					var body contract.TranscriptDeltaPayload
					testutil.DecodeSSEData(t, frame, &body)
					frames = append(frames, body.Entries...)
				}
			}
			if delta.Code != http.StatusOK || len(frames) != 2 || !reflect.DeepEqual(frames[0], want) {
				t.Fatalf("delta = %d %s", delta.Code, delta.Body)
			}
			patch := frames[1]
			after := toolTranscriptPage(t, fixture, root+"transcript?tool_details=reference&"+query)
			if patch.PartsPatch == nil || !slices.Equal(patch.PartsPatch.Indexes, []int{4}) ||
				len(patch.Message.Parts) != 1 ||
				patch.Message.Parts[0].Details == nil ||
				patch.Message.Parts[0].Details.UpdatedSequence != patch.Sequence ||
				!reflect.DeepEqual(want.Message.Parts[2], after.Entries[1].Message.Parts[2]) ||
				!reflect.DeepEqual(patch.Message.Parts[0], after.Entries[1].Message.Parts[4]) {
				t.Fatalf("patch = %+v", patch)
			}
		})
	}
	t.Run("Should keep a tool revision across text updates and replace it after a new result", func(t *testing.T) {
		t.Parallel()
		fixture, manager := newToolTranscript(t, "ws-workspace")
		manager.recordToolEvent(
			t,
			"turn",
			acp.EventTypeToolCall,
			`"tool_call_id":"call","tool_name":"Bash","tool_input":{"command":"pwd"}`,
		)
		result := func(value string) {
			t.Helper()
			manager.recordToolEvent(t, "turn", acp.EventTypeToolResult,
				`"tool_call_id":"call","tool_result":{"stdout":"`+strings.Repeat(value, 8192)+`"}`)
		}
		read := func() (*transcript.Entry, int64) {
			t.Helper()
			page := toolTranscriptPage(t, fixture, root+"transcript?tool_details=reference")
			entry := page.Entries[0]
			if len(page.Entries) != 1 || len(entry.Message.Parts) == 0 || entry.Message.Parts[0].Details == nil {
				t.Fatalf("missing reference in page: %+v", page)
			}
			return &entry, page.Generation
		}
		result("a")
		first, generation := read()
		path := root + "transcript/tools/call?entry_id=" + url.QueryEscape(first.Message.ID)
		checkDetail := func(entry *transcript.Entry, sequence int64, value string) {
			t.Helper()
			response := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
			var got transcript.ToolDetail
			if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || response.Code != http.StatusOK ||
				got.EntryID != first.Message.ID || got.UpdatedSequence != entry.Sequence ||
				got.PartUpdatedSequence != sequence || entry.Message.Parts[0].Details.UpdatedSequence != sequence ||
				!bytes.Contains(got.Part.Output, []byte(strings.Repeat(value, 8192))) {
				t.Fatalf("invalid tool revision: %d %s, %v", response.Code, response.Body, err)
			}
		}
		manager.recordToolEvent(t, "turn", acp.EventTypeAgentMessage, `"text":"Still working"`)
		text, _ := read()
		if text.Sequence <= first.Sequence || !reflect.DeepEqual(text.Message.Parts[0], first.Message.Parts[0]) {
			t.Fatal("text changed the closed tool card or failed to advance the entry")
		}
		checkDetail(text, first.Sequence, "a")

		// The content changes even though the size and all other card facts stay equal.
		result("b")
		updated, _ := read()
		manager.recordToolEvent(t, "turn", acp.EventTypeAgentMessage, `"text":"Done"`)
		latest, _ := read()
		if updated.Sequence <= text.Sequence || latest.Sequence <= updated.Sequence {
			t.Fatalf("entry revisions = %d, %d, %d", text.Sequence, updated.Sequence, latest.Sequence)
		}
		checkDetail(latest, updated.Sequence, "b")
		// A slow viewer receives both text events and the new tool output in one patch.
		changes, err := manager.db.TranscriptChanges(t.Context(), transcript.ChangeQuery{
			Details:       transcript.DetailReference,
			AfterSequence: first.Sequence,
			PatchBase: &transcript.PatchBase{
				Generation:    generation,
				StartSequence: first.StartSequence,
				Sequence:      first.Sequence,
				PartCount:     len(first.Message.Parts),
			},
		})
		if err != nil || len(changes.Entries) != 1 {
			t.Fatalf("tool update: %+v, %v", changes, err)
		}
		patch := &changes.Entries[0]
		if patch.PartsPatch == nil || len(patch.PartsPatch.Indexes) == 0 || patch.PartsPatch.Indexes[0] != 0 ||
			len(patch.Message.Parts) == 0 || patch.Sequence != latest.Sequence ||
			!reflect.DeepEqual(patch.Message.Parts[0], latest.Message.Parts[0]) {
			t.Fatalf("tool patch differs from the latest page: %+v", patch)
		}
	})
	for _, workspace := range []string{"ws-workspace", ""} {
		t.Run("Should scope reused calls and rewinds to the entry in "+cmp.Or(workspace, "Global"), func(t *testing.T) {
			t.Parallel()
			fixture, manager := newToolTranscript(t, workspace)
			base := root + "transcript"
			if workspace == "" {
				base = "/sessions/sess-tools/transcript"
			}
			for _, turn := range []string{"alpha", "beta"} {
				manager.recordToolEvent(
					t,
					turn,
					acp.EventTypeUserMessage,
					`"message_id":"prompt-`+turn+`","text":"run"`,
				)
				manager.recordToolEvent(
					t,
					turn,
					acp.EventTypeToolCall,
					`"tool_call_id":"same","tool_name":"Bash","title":"Run `+turn+`","tool_input":{"command":"`+turn+`"}`,
				)
				manager.recordToolEvent(
					t,
					turn,
					acp.EventTypeToolResult,
					`"tool_call_id":"same","tool_error":true,"tool_result":{"error":"failed `+turn+`","stderr":"`+strings.Repeat(
						turn,
						1500,
					)+`"}`,
				)
			}
			page := toolTranscriptPage(t, fixture, base)
			if len(page.Entries) != 4 {
				t.Fatalf("page has %d entries", len(page.Entries))
			}
			call := base + "/tools/same"
			for _, index := range []int{1, 3} {
				entry := page.Entries[index]
				response := performRequest(
					t,
					fixture.Engine,
					http.MethodGet,
					call+"?entry_id="+url.QueryEscape(entry.Message.ID),
					nil,
				)
				var got transcript.ToolDetail
				if err := json.Unmarshal(
					response.Body.Bytes(),
					&got,
				); err != nil || response.Code != http.StatusOK ||
					got.EntryID != entry.Message.ID ||
					!reflect.DeepEqual(got.Part, entry.Message.Parts[0]) {
					t.Fatalf("detail = %d %s, %v", response.Code, response.Body, err)
				}
			}
			second := call + "?entry_id=" + url.QueryEscape(page.Entries[3].Message.ID)
			refused := func(path string, status int, code string) {
				t.Helper()
				response := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
				var failure contract.ErrorPayload
				if err := json.Unmarshal(
					response.Body.Bytes(),
					&failure,
				); err != nil || response.Code != status || failure.Error == "" ||
					failure.Code != code {
					t.Fatalf("GET %s = %d %s, %v", path, response.Code, response.Body, err)
				}
			}
			refused(call, http.StatusBadRequest, "entry_id_required")
			refused(call+"?entry_id=absent", http.StatusNotFound, "tool_call_not_found")
			refused(
				base+"/tools/other?entry_id="+url.QueryEscape(page.Entries[3].Message.ID),
				http.StatusNotFound,
				"tool_call_not_found",
			)
			refused(second+"&profile=marketing", http.StatusNotFound, "session_not_found")
			if _, err := manager.db.RewindConversation(t.Context(), store.ConversationRewindRequest{
				MessageID:           "prompt-beta",
				IdempotencyKey:      "rewind",
				RequestHash:         "rewind-hash",
				ExpectedGeneration:  page.Generation,
				ExpectedMaxSequence: page.MaxSequence,
				TranscriptEpoch:     4,
				BaselineJSON:        "[]",
			}); err != nil {
				t.Fatal(err)
			}
			refused(second, http.StatusNotFound, "tool_call_not_found")
		})
	}
}

type doctorInstanceStore struct {
	agentinstance.InstanceStore
	followups.Store
	owner      agentinstance.Instance
	additional []agentinstance.Instance
	healthy    bool
}

func (s *doctorInstanceStore) List(_ context.Context, q agentinstance.ListQuery) ([]agentinstance.Instance, error) {
	if !q.AllProfiles || !q.AllWorkspaces || q.IncludeArchived || q.Limit != 100 {
		return nil, errors.New("unexpected inventory scope")
	}
	if q.AfterID == "" {
		skipped := make([]agentinstance.Instance, q.Limit)
		for i := range skipped {
			skipped[i] = agentinstance.Instance{ID: fmt.Sprintf("archived-%03d", i), ArchivedAt: new(time.Now())}
		}
		return skipped, nil
	}
	if q.AfterID != "archived-099" {
		return nil, errors.New("unexpected inventory cursor")
	}
	return append([]agentinstance.Instance{s.owner}, s.additional...), nil
}

func (s *doctorInstanceStore) ListFollowUps(_ context.Context, f followups.Filter) ([]followups.Item, error) {
	if f.InstanceID != s.owner.ID {
		return nil, errors.New("unexpected follow-up owner")
	}
	rows := []followups.Item{
		{InstanceID: s.owner.ID, State: "open", LastCheckError: followups.UnverifiedRead},
		{InstanceID: s.owner.ID, State: "snoozed", LastCheckError: "expected_args_mismatch"},
		{InstanceID: s.owner.ID, State: "done", LastCheckError: "private history"},
		{InstanceID: "another", State: "open", LastCheckError: "private source"},
	}
	if !s.healthy {
		rows = append(rows, followups.Item{InstanceID: s.owner.ID, State: "open", LastCheckError: "private source"})
	}
	return rows, nil
}

type doctorOperationStore struct {
	core.OperationStore
	instances *doctorInstanceStore
}

func (s doctorOperationStore) List(
	_ context.Context,
	id string,
	state operations.State,
) ([]operations.Operation, error) {
	if id != s.instances.owner.ID || state != operations.Uncertain {
		return nil, errors.New("unexpected operation scope")
	}
	rows := []operations.Operation{
		{InstanceID: id, State: operations.Confirmed},
		{InstanceID: "another", State: operations.Uncertain},
	}
	if !s.instances.healthy {
		rows = append(rows, operations.Operation{InstanceID: id, State: operations.Uncertain, Target: "private target"})
	}
	return rows, nil
}

type doctorDesktopDriver struct{}

func (doctorDesktopDriver) Stop() {}
func (doctorDesktopDriver) Exchange(context.Context, nativeapps.Command) (nativeapps.Result, error) {
	return nativeapps.Result{Status: &nativeapps.Status{
		State: "permission_missing",
		Permissions: []nativeapps.Permission{
			{Name: "accessibility", Granted: true},
			{Name: "screen_recording"}, {Name: "input_monitoring", Granted: true},
			{Name: "private-app"},
		},
		Apps: []nativeapps.App{{DisplayName: "private-app"}},
	}}, nil
}

type doctorMoveHistory struct {
	agentinstance.InstanceStore
	rows    map[string]*instancemove.Journal
	reads   int
	readErr error
}

func (s *doctorMoveHistory) OpenMoves(context.Context) ([]string, error) {
	s.reads++
	return []string{"im_late", "im_fresh", "im_gone", "im_finished"}, nil
}

func (s *doctorMoveHistory) ReadMove(_ context.Context, id string) (*instancemove.Journal, error) {
	if s.readErr != nil {
		return nil, s.readErr
	}
	if row := s.rows[id]; row != nil {
		return row, nil
	}
	return nil, instancemove.ErrMissing
}

func testDoctorUnfinishedMove(t *testing.T) {
	t.Parallel()
	fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, okStatusObserver(), testutil.StubWorkspaceService{})
	now := fixture.Handlers.Now()
	const secret = "private-decision-token"
	const lateID = "im_late"
	history := &doctorMoveHistory{rows: map[string]*instancemove.Journal{
		lateID:        {Phase: instancemove.Activate, Deadline: now.Add(-time.Minute), Token: secret},
		"im_fresh":    {Phase: instancemove.Freeze, Deadline: now.Add(time.Minute)},
		"im_finished": {Phase: instancemove.Completed, Deadline: now.Add(-time.Hour)},
	}}
	fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: history}
	report := func(scoped bool) []contract.DiagnosticItem {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/doctor?only=runtime.agent_moves&quiet=true", http.NoBody)
		if scoped {
			req.Header.Set(agentidentity.HeaderShellSession, "caller")
		}
		res := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(res, req)
		if res.Code != http.StatusOK || strings.Contains(res.Body.String(), secret) {
			t.Fatalf("move report status = %d or private data present", res.Code)
		}
		var payload contract.DoctorPayload
		decodeJSON(t, res.Body.Bytes(), &payload)
		return payload.Items
	}
	if items := report(true); len(items) != 0 || history.reads != 0 {
		t.Fatalf("scoped caller read the journal: %d reads, %d items", history.reads, len(items))
	}
	items := report(false)
	if len(items) != 1 || items[0].Code != contract.CodeAgentMoveUnfinished ||
		items[0].Severity != contract.SeverityWarn || items[0].Evidence["phase"] != instancemove.Activate ||
		items[0].Evidence["move_id"] != lateID ||
		items[0].SuggestedCommand != "compozy agent instance move-to-computer status "+lateID {
		t.Fatalf("overdue move = %+v", items)
	}
	row := history.rows[lateID]
	row.Phase, row.CleanupPending = instancemove.Canceled, true
	if items := report(false); len(items) != 1 || items[0].Evidence["phase"] != instancemove.Canceled {
		t.Fatalf("pending cleanup = %+v", items)
	}
	row.CleanupPending = false
	if items := report(false); len(items) != 0 {
		t.Fatalf("after cleanup = %+v", items)
	}
	history.readErr = errors.New(secret)
	if items := report(false); len(items) != 1 || items[0].Code != contract.CodeProbeFailed {
		t.Fatalf("move history error = %+v", items)
	}
}

func TestDoctorAlwaysOn(t *testing.T) {
	t.Parallel()
	t.Run("Should show only overdue moves to the operator without private journal data", testDoctorUnfinishedMove)
	t.Run("Should report live permissions and retain a failure while the scheduler is paused", func(t *testing.T) {
		t.Parallel()
		failures := 2
		fixture := newHandlerFixtureWithAutomation(t, &testutil.StubSessionManager{}, okStatusObserver(),
			testutil.StubAutomationManager{StatusFn: func(context.Context) (automation.ManagerStatus, error) {
				return automation.ManagerStatus{FailingPrechecks: failures}, nil
			}}, testutil.StubWorkspaceService{})
		desktop := nativeapps.New(nil, "darwin", func() nativeapps.Config {
			return nativeapps.Config{Enabled: true, ActionTimeout: time.Second}
		}, nil)
		fixture.Handlers.NativeApps = desktop
		t.Cleanup(desktop.Attach(doctorDesktopDriver{}))
		report := func(selector string) []contract.DiagnosticItem {
			t.Helper()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/doctor?quiet=true&only="+selector,
				http.NoBody,
			)
			res := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(res, req)
			if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "private-app") {
				t.Fatal(res.Body.String())
			}
			var payload contract.DoctorPayload
			decodeJSON(t, res.Body.Bytes(), &payload)
			return payload.Items
		}
		items := report("runtime.native_apps")
		if len(items) != 1 || items[0].Code != contract.CodeNativeAppPermission ||
			items[0].Severity != contract.SeverityWarn || items[0].Evidence["state"] != "permission_missing" ||
			items[0].Evidence["accessibility"] != true || items[0].Evidence["screen_recording"] != false ||
			items[0].Evidence["input_monitoring"] != true ||
			items[0].SuggestedCommand != "compozy native-apps status" {
			t.Fatalf("desktop permissions = %+v", items)
		}
		hasFailure := func(item contract.DiagnosticItem) bool {
			return item.Code == contract.CodeAutomationPrecheckFailed
		}
		items = report(contract.CategoryTask)
		i := slices.IndexFunc(items, hasFailure)
		if i < 0 || items[i].Severity != contract.SeverityWarn ||
			items[i].Evidence["failing_prechecks"] != float64(2) ||
			items[i].SuggestedCommand != "compozy automation runs" {
			t.Fatalf("precheck failure = %+v", items)
		}
		failures = 0
		if items = report(contract.CategoryTask); slices.ContainsFunc(items, hasFailure) {
			t.Fatalf("after recovery = %+v", items)
		}
	})
	t.Run("Should report pending shared limits only to the operator until recovery", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			okStatusObserver(),
			testutil.StubWorkspaceService{},
		)
		pending := true
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:       &doctorInstanceStore{},
			Diagnostics: core.InstanceDiagnostics{MonthlyBudgetPending: func() bool { return pending }},
		}
		report := func(scoped bool) []contract.DiagnosticItem {
			t.Helper()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/doctor?only=runtime.monthly_budget&quiet=true",
				http.NoBody,
			)
			if scoped {
				req.Header.Set(agentidentity.HeaderShellSession, "caller")
			}
			res := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(res, req)
			if res.Code != http.StatusOK {
				t.Fatal(res.Body.String())
			}
			var payload contract.DoctorPayload
			decodeJSON(t, res.Body.Bytes(), &payload)
			return payload.Items
		}
		if got := report(true); len(got) != 0 {
			t.Fatalf("scoped warnings=%+v", got)
		}
		got := report(false)
		if len(got) != 1 || got[0].ID != "runtime.monthly_budget" ||
			got[0].Severity != contract.SeverityWarn {
			t.Fatalf("operator warnings=%+v", got)
		}
		pending = false
		if got := report(false); len(got) != 0 {
			t.Fatalf("warnings after recovery=%+v", got)
		}
	})
	t.Run(
		"Should check only Auto-review and preserve other warnings after an instance error",
		testInstanceDoctorIsolation,
	)
	t.Run("Should report live scoped warnings without exposing records or repairing the index", func(t *testing.T) {
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			okStatusObserver(),
			testutil.StubWorkspaceService{},
		)
		stores := &doctorInstanceStore{
			owner: agentinstance.Instance{
				ID:            "live",
				State:         "active",
				MainSessionID: "main",
				ProfileID:     "profile",
				WorkspaceID:   "work",
				AgentName:     "coder",
			},
		}
		key := agentmemory.Key{ProfileID: "profile", Origin: "workspace-work", Agent: "coder"}
		memory := agentmemory.NewStore(t.TempDir())
		if _, err := memory.Add(key, time.Now(), "Global", "private note", ""); err != nil {
			t.Fatal(err)
		}
		index, err := searchdb.Open(t.Context(), filepath.Join(t.TempDir(), "search.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := index.Close(t.Context()); err != nil {
				t.Error(err)
			}
		}()
		memory.BindIndex(func() *searchdb.Store { return index })
		fixture.Handlers.AgentMemory = memory
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store: stores, Operations: doctorOperationStore{instances: stores}, FollowUps: followups.NewService(stores),
			Diagnostics: core.InstanceDiagnostics{
				ReviewerLevel: func(context.Context, string) (string, error) {
					return string(compozyconfig.PermissionModeAuto), nil
				},
				CheckModelRole: func(context.Context, agentinstance.Instance, backgroundmodel.Role) error {
					if stores.healthy {
						return nil
					}
					return acp.ErrNativeAgyToolPolicyUnsupported
				},
				MemoryKey: func(context.Context, agentinstance.Instance) (agentmemory.Key, error) { return key, nil },
			},
		}
		probes := []string{
			"runtime.action_review",
			"runtime.background",
			"runtime.uncertain_operations",
			"runtime.follow_up_sources",
			"runtime.memory_index",
		}
		report := func(shell bool) contract.DoctorPayload {
			t.Helper()
			path := "/doctor?only=" + strings.Join(probes, ",") + "&quiet=true"
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
			if shell {
				req.Header.Set(agentidentity.HeaderShellSession, "caller")
			}
			res := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(res, req)
			if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "private") {
				t.Fatalf("doctor response = %d %s", res.Code, res.Body.String())
			}
			var payload contract.DoctorPayload
			decodeJSON(t, res.Body.Bytes(), &payload)
			return payload
		}
		if got := report(true); len(got.Items) != 0 {
			t.Fatalf("scoped caller saw other instances: %+v", got)
		}
		got := report(false)
		if got.Status != contract.SeverityWarn || len(got.Items) != len(probes) {
			t.Fatalf("diagnostics = %+v", got)
		}
		for _, probe := range probes {
			if !slices.ContainsFunc(got.Items, func(item contract.DiagnosticItem) bool {
				if probe == "runtime.background" || probe == "runtime.action_review" {
					key := "roles." + strings.TrimPrefix(probe, "runtime.") + ".provider"
					if !strings.Contains(item.Message, key) || !strings.Contains(item.Title, "Antigravity") {
						return false
					}
				}
				return item.ID == probe+".live" && item.Severity == contract.SeverityWarn &&
					item.Evidence["instance_id"] == "live" &&
					item.Evidence["profile_id"] == "profile" &&
					item.Evidence["workspace_id"] == "work" &&
					fmt.Sprint(item.Evidence["count"]) == "1"
			}) {
				t.Fatalf("missing %s in %+v", probe, got)
			}
		}
		if memory.SearchReady(t.Context(), key) {
			t.Fatal("doctor rebuilt the memory index")
		}
		if _, err := memory.Search(key, "private"); err != nil {
			t.Fatal(err)
		}
		stores.healthy = true
		if got := report(false); len(got.Items) != 0 {
			t.Fatalf("warnings after recovery = %+v", got)
		}
	})
}

func testInstanceDoctorIsolation(t *testing.T) {
	t.Parallel()
	fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, okStatusObserver(), testutil.StubWorkspaceService{})
	stores := &doctorInstanceStore{
		owner: agentinstance.Instance{State: "active", ID: "first", MainSessionID: "one"},
		additional: []agentinstance.Instance{
			{State: "active", ID: "broken", MainSessionID: "missing"},
			{State: "active", ID: "no-session"},
			{State: "paused", ID: "paused", MainSessionID: "paused"},
			{State: "active", ID: "full", MainSessionID: "full"},
			{State: "active", ID: "last", MainSessionID: "two"},
		},
	}
	fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
		Store: stores,
		Diagnostics: core.InstanceDiagnostics{
			ReviewerLevel: func(_ context.Context, id string) (string, error) {
				switch id {
				case "missing":
					return "", errors.New("private definition")
				case "full":
					return string(compozyconfig.PermissionModeApproveAll), nil
				default:
					return string(compozyconfig.PermissionModeAuto), nil
				}
			},
			CheckModelRole: func(context.Context, agentinstance.Instance, backgroundmodel.Role) error {
				return errors.New("reviewer unavailable")
			},
		},
	}
	report := func() []contract.DiagnosticItem {
		t.Helper()
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/doctor?only=runtime.action_review",
			http.NoBody,
		)
		res := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(res, req)
		if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "private") {
			t.Fatalf("reviewer diagnostic = %d %s", res.Code, res.Body.String())
		}
		var payload contract.DoctorPayload
		decodeJSON(t, res.Body.Bytes(), &payload)
		return payload.Items
	}
	items := report()
	if len(items) != 3 {
		t.Fatalf("reviewer warnings = %+v", items)
	}
	for _, id := range []string{"first", "broken", "last"} {
		if !slices.ContainsFunc(items, func(item contract.DiagnosticItem) bool {
			return item.ID == "runtime.action_review."+id && item.Evidence["instance_id"] == id &&
				item.Severity == contract.SeverityWarn
		}) {
			t.Fatalf("missing warning for %s in %+v", id, items)
		}
	}
}

type firstTaskStore struct {
	firsttask.Store
	finished chan error
}

func (s *firstTaskStore) Finish(ctx context.Context, run *firsttask.Run) error {
	err := s.Store.Finish(ctx, run)
	s.finished <- err
	return err
}

type firstTaskRunner struct {
	release chan struct{}
	model   chan string
}

func (r *firstTaskRunner) RunFirstTask(ctx context.Context, _, _ string, agent *compozyconfig.ResolvedAgent,
	reads *acp.FirstTaskScope, prompt string, ready func() error) (string, error) {
	if reads.Root != "" || len(reads.Paths) != 0 || !strings.Contains(prompt, "sample input") {
		return "", errors.New("unexpected input")
	}
	if err := ready(); err != nil {
		return "", err
	}
	select {
	case r.model <- agent.Model:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	select {
	case <-r.release:
		return "A short summary.", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// IT-027. The scoped store admits a single provider call and one routine per task.
func TestFirstTaskHandlers(t *testing.T) {
	t.Parallel()
	t.Run("Should preview deep notes and freeze numbered excerpts from only 24 matching files", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		git := worktree.NewDeferredGitRunner(5 * time.Second)
		if _, _, err := git.Run(ctx, root, "init"); err != nil {
			t.Fatal(err)
		}
		write := func(name, body string) {
			t.Helper()
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		preview := func() firsttask.Option {
			t.Helper()
			if _, _, err := git.Run(ctx, root, "add", "--", "."); err != nil {
				t.Fatal(err)
			}
			catalog := firsttask.Preview(ctx, &firsttask.Scope{Workspace: "ws", Root: root}, "en")
			for _, opt := range catalog.Tasks {
				if opt.ID == "project-open-notes" {
					return opt
				}
			}
			t.Fatal("missing notes task")
			return firsttask.Option{}
		}
		for i := range 30 {
			write(fmt.Sprintf("plain%d.go", i), "package plain")
		}
		if task := preview(); task.PreviewID != "" || task.Notice == "" {
			t.Fatal(task)
		}
		// A tracked data dump with an oversized line must not hide the next file.
		write("dump.txt", strings.Repeat("x", (8<<20)+1))
		const deep = "a/b/c/d/notes.go"
		write(deep, strings.Repeat("line\n", 1000)+"// TODO repair\n")
		one := preview()
		if !slices.Equal(one.Reads, []string{deep}) || one.PreviewID == "" {
			t.Fatal(one)
		}
		reads := acp.FirstTaskScope{Root: root}
		files, count, err := reads.CaptureNotes(ctx, one.Reads, 24)
		if err != nil || count != 1 || !strings.Contains(files[deep], "1001: // TODO repair") {
			t.Fatal(files, count, err)
		}
		write(deep, "// FIXME changed")
		if text, err := reads.Read(deep); err != nil || text != files[deep] || preview().PreviewID == one.PreviewID {
			t.Fatal(text, err)
		}
		for i := range 24 {
			write(fmt.Sprintf("note%d.go", i), "// FIXME another")
		}
		if task := preview(); len(task.Reads) != 24 || !strings.Contains(task.Notice, "24 of 25") {
			t.Fatal(task)
		}
	})
	runTask := func(t *testing.T, ref string, cancel bool) {
		t.Helper()
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		workspaceID := ""
		if ref != workspaceaccess.UserSelector {
			workspaceID = ref
			ws := workspacepkg.Workspace{ID: ref, Name: "project", RootDir: t.TempDir()}
			if err := db.InsertWorkspace(ctx, ws); err != nil {
				t.Fatal(err)
			}
		}
		query := "?workspace=" + ref
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, testutil.StubObserver{},
			testutil.StubWorkspaceService{GetFn: db.GetWorkspace})
		h := fixture.Handlers
		h.Config.Defaults.Provider = "claude"
		h.Config.Defaults.Model = "claude-sonnet-5"
		h.Config.Providers = map[string]compozyconfig.ProviderConfig{
			"codex": {Command: "codex-acp @agentclientprotocol/claude-agent-acp"},
		}
		h.Config.Automation.Enabled = true
		runner := &firstTaskRunner{release: make(chan struct{}), model: make(chan string, 1)}
		repo := &firstTaskStore{Store: db.FirstTasks(), finished: make(chan error, 1)}
		h.FirstTasks = firsttask.New(repo, runner, db)
		t.Cleanup(func() {
			if err := h.FirstTasks.Shutdown(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		core.RegisterFirstTaskRoutes(fixture.Engine.Group("/api"), h)
		request := func(method, path string, body any, status int, result any) {
			t.Helper()
			var data []byte
			if body != nil {
				encoded, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				data = encoded
			}
			rec := performRequest(t, fixture.Engine, method, "/api/first-tasks"+path, data)
			if rec.Code != status {
				t.Fatalf("%s status=%d body=%s", path, rec.Code, rec.Body)
			}
			if err := json.Unmarshal(rec.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
		for _, route := range []string{"GET /api/first-tasks", "POST /api/first-tasks/runs", "GET /api/first-tasks/runs/1",
			"POST /api/first-tasks/runs/1/routine", "POST /api/first-tasks/runs/1/cancel"} {
			method, path, _ := strings.Cut(route, " ")
			r := httptest.NewRequestWithContext(ctx, method, path, nil)
			r.Header.Set(agentidentity.HeaderShellSession, "sess-agent")
			rec := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(rec, r)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s status=%d", route, rec.Code)
			}
		}
		var preview contract.FirstTaskCatalog
		request("GET", query+"&locale=pt-BR", nil, 200, &preview)
		if slices.Contains(preview.AlternateProviders, "codex") {
			t.Fatal("the catalog offered a different bridge with a Claude package argument")
		}
		if preview.Workspace != ref || !preview.ReadOnlySupported || preview.Model != "claude-sonnet-5" ||
			len(preview.Tasks) != 6 ||
			preview.Tasks[1].Title != "Resumir texto" {
			t.Fatalf("preview=%+v", preview)
		}
		task := preview.Tasks[1]
		start := contract.StartFirstTaskRequest{Workspace: preview.Workspace, TaskID: task.ID,
			Provider: preview.Provider, Model: preview.Model,
			PreviewID: task.PreviewID, Locale: "pt-BR", Key: "one", Input: "sample input"}
		var failure contract.ErrorPayload
		if ref == workspaceaccess.UserSelector {
			for _, item := range preview.Tasks {
				if item.Goal == "project" || item.Input != "text" {
					t.Fatalf("unexpected User task: %+v", item)
				}
			}
			for _, id := range []string{"project-overview", "project-next-steps", "project-open-notes"} {
				forged := start
				forged.TaskID, forged.Input = id, ""
				request("POST", "/runs", forged, 400, &failure)
				if failure.Code != firsttask.ErrInvalid.Error() {
					t.Fatal(failure)
				}
			}
		}
		request("POST", "/runs", map[string]string{"prompt": "client instruction"}, 400, &failure)
		if failure.Code != "invalid_first_task" {
			t.Fatal(failure)
		}
		var unsupported contract.FirstTaskCatalog
		request("GET", query+"&provider=codex", nil, 200, &unsupported)
		if unsupported.ReadOnlySupported || !slices.Contains(unsupported.AlternateProviders, "claude") {
			t.Fatalf("provider options=%+v", unsupported)
		}
		unsafe := start
		unsafe.Provider = "codex"
		request("POST", "/runs", unsafe, 422, &failure)
		if failure.Code != "read_only_unsupported" {
			t.Fatal(failure)
		}
		stale := start
		stale.Model = "other"
		request("POST", "/runs", stale, 409, &failure)
		if failure.Code != "first_task_preview_changed" {
			t.Fatal(failure)
		}
		oversized := start
		oversized.Input = strings.Repeat("á", 20001)
		request("POST", "/runs", oversized, 400, &failure)
		if failure.Code != "invalid_first_task" {
			t.Fatal(failure)
		}
		var run, repeated contract.FirstTaskRun
		request("POST", "/runs", start, 202, &run)
		if run.ID == "" || run.Model != preview.Model || run.State != "running" ||
			run.Workspace != workspaceID || len(run.Reads) != 0 {
			t.Fatalf("run=%+v", run)
		}
		if got := <-runner.model; got != preview.Model {
			t.Fatal(got)
		}
		request("POST", "/runs", start, 202, &repeated)
		if repeated.ID != run.ID {
			t.Fatal(repeated)
		}
		start.Key = "two"
		request("POST", "/runs", start, 409, &failure)
		if failure.Details["run_id"] != run.ID {
			t.Fatal(failure)
		}
		path := "/runs/" + run.ID
		request("POST", path+"/routine"+query, nil, 400, &failure)
		if failure.Code != "invalid_first_task" {
			t.Fatal(failure)
		}
		if workspaceID != "" {
			request("GET", path+"?workspace=@user", nil, 404, &failure)
			other := start
			other.Workspace = workspaceaccess.UserSelector
			var conflict contract.ErrorPayload
			request("POST", "/runs", other, 409, &conflict)
			if conflict.Code != firsttask.ErrActive.Error() || conflict.Details["run_id"] != "" {
				t.Fatalf("cross-scope conflict = %+v", conflict)
			}
		}
		if cancel {
			request("POST", path+"/cancel"+query, nil, 200, &run)
			if run.State != "canceled" || run.Workspace != "" {
				t.Fatal(run)
			}
			request("POST", path+"/routine"+query, nil, 400, &failure)
			return
		}
		close(runner.release)
		select {
		case err := <-repo.finished:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("first task did not finish")
		}
		request("GET", path+query, nil, 200, &run)
		if run.State != "done" || run.Result != "A short summary." {
			t.Fatalf("result=%+v", run)
		}
		var a, b contract.AutomationSuggestionResponse
		request("POST", path+"/routine"+query, nil, 200, &a)
		request("POST", path+"/routine"+query, nil, 200, &b)
		if a.Suggestion.ID == "" || a.Suggestion.ID != b.Suggestion.ID || !a.Suggestion.PersonOnly ||
			a.Suggestion.DedupKey != "first-task:v1:text-to-summary" || a.Suggestion.Status != "pending" {
			t.Fatal(a, b)
		}
		if a.Suggestion.WorkspaceID != workspaceID || a.Suggestion.Payload.WorkspaceID != workspaceID ||
			workspaceID == "" && a.Suggestion.Payload.Scope != "global" ||
			strings.Contains(a.Suggestion.Payload.Prompt, start.Input) {
			t.Fatal("routine has the wrong scope or includes the pasted text")
		}
	}
	t.Run("Should use the preview model once and open the same routine", func(t *testing.T) {
		t.Parallel()
		runTask(t, "ws", false)
	})
	t.Run("Should run pasted text once without a project and suggest a global routine", func(t *testing.T) {
		t.Parallel()
		runTask(t, workspaceaccess.UserSelector, false)
	})
	t.Run("Should cancel a User run without a project", func(t *testing.T) {
		t.Parallel()
		runTask(t, workspaceaccess.UserSelector, true)
	})
}

// IT-030. Reject callers before inspecting local assistant folders.
func TestAgentImportHandlers(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse a session on every import route", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		core.RegisterAgentImportRoutes(fixture.Engine.Group("/api"), fixture.Handlers)
		for _, route := range []string{"GET /sources", "POST /plans", "POST /plans/preview/apply"} {
			method, path, _ := strings.Cut(route, " ")
			r := httptest.NewRequestWithContext(t.Context(), method, "/api/agent-imports"+path, nil)
			r.Header.Set(agentidentity.HeaderShellSession, "S16")
			rec := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(rec, r)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "person_only") {
				t.Fatalf("%s status=%d body=%s", route, rec.Code, rec.Body)
			}
		}
	})
}

// IT-028. Project and profile restrictions apply before the page and its counts.
func TestAgentDeliveryHandlers(t *testing.T) {
	t.Parallel()
	t.Run("Should omit invisible sources and bind each page to one profile and filter", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "deliveries.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		const foreign = "ffffffffffffffffffffffffff"
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO profiles(id,name,color,icon,state,created_at)
      VALUES (?, 'foreign', '#8E8EB5', 'circle', 'active', '2026-01-01')`, foreign); err != nil {
			t.Fatal(err)
		}
		ws := workspacepkg.Workspace{ID: "visible", Name: "project", RootDir: t.TempDir()}
		for _, w := range []workspacepkg.Workspace{ws, {ID: "hidden", Name: "private", RootDir: t.TempDir()}} {
			if err := db.InsertWorkspace(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		at := time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)
		for _, s := range []struct {
			id, profile, project string
			number               int
		}{
			{"first", store.DefaultProfileID, ws.ID, 1}, {"second", store.DefaultProfileID, ws.ID, 2},
			{"private", store.DefaultProfileID, "hidden", 2}, {"foreign", foreign, ws.ID, 3},
		} {
			info := store.SessionInfo{
				ID:            s.id,
				Name:          s.id,
				ProfileID:     s.profile,
				WorkspaceID:   s.project,
				AgentName:     "assistant",
				RuntimeStatus: store.SessionRuntimeUnbound,
				SessionType:   "user",
				State:         "stopped",
				CreatedAt:     at,
				UpdatedAt:     at,
			}
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveSessionWorkLink(ctx, store.SessionWorkLink{
				SessionID:   s.id,
				WorkspaceID: s.project,
				Repository:  "github.com/example/repo",
				Branch:      s.id,
				PRNumber:    s.number,
				Provenance:  "user",
			}, false); err != nil {
				t.Fatal(err)
			}
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ListFn: func(context.Context) ([]workspacepkg.Workspace, error) { return []workspacepkg.Workspace{ws}, nil },
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{Workspace: ws}, nil
				},
			},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: db.Instances()}
		fixture.Engine.GET("/api/agents/:name/deliveries", fixture.Handlers.ListAgentDeliveries)
		const endpoint = "/api/agents/assistant/deliveries?"
		get := func(query string, status int) agentoutput.Page {
			t.Helper()
			rec := performRequest(t, fixture.Engine, "GET", endpoint+query, nil)
			if rec.Code != status || rec.Body.Len() == 0 || strings.Contains(rec.Body.String(), "private") ||
				strings.Contains(rec.Body.String(), "foreign") {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			var page agentoutput.Page
			if status == 200 {
				decodeJSON(t, rec.Body.Bytes(), &page)
			}
			return page
		}
		page := get("limit=1&locale=pt-BR", 200)
		if page.Labels.Proven != "Confirmado" || page.Labels.Declared != "Declarado pelo agente" ||
			page.Labels.Unavailable != "Não foi possível verificar o arquivo." {
			t.Fatal(page.Labels)
		}
		if page.Total != 2 || page.Declared != 2 || len(page.Items) != 1 || page.Items[0].SessionCount != 1 ||
			page.NextCursor == "" ||
			page.FilesSince == "" {
			t.Fatal(page)
		}
		cursor := url.QueryEscape(page.NextCursor)
		next := get("limit=1&cursor="+cursor, 200)
		if next.Total != 2 || len(next.Items) != 1 || next.Items[0].ID == page.Items[0].ID || next.NextCursor != "" {
			t.Fatal(next)
		}
		get("limit=1&kind=file&cursor="+cursor, 422)
		get("limit=101", 422)
		get("all_profiles=true", 400)
		if got := get("kind=report", 200); got.Total != 0 || len(got.Items) != 0 {
			t.Fatal(got)
		}
	})
}
