package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func TestTerminalCatalogShouldReplayExactlyOnceAndResetOldCursors(t *testing.T) {
	t.Parallel()
	t.Run("Should project every named event from its carried fields", func(t *testing.T) {
		exitCode := 7
		exit := &terminalpkg.Exit{Cause: "exit", Code: &exitCode, BackgroundProcessesStopped: true}
		openedInfo := &terminalpkg.Info{
			ID: "term-a", WS: "workspace-a", ProfileID: "profile-a", Title: "build",
			Mode: terminalpkg.ModePTY,
		}
		testCases := []struct {
			name        string
			event       terminalpkg.Event
			wantName    string
			wantPayload any
		}{
			{
				name: "created",
				event: terminalpkg.Event{
					Kind: terminalpkg.EventKindOpened, ProfileName: "Profile A", Info: openedInfo,
				},
				wantName: "terminal.created",
				wantPayload: gin.H{"terminal": terminalInfoPayload{
					ID: "term-a", WorkspaceID: "workspace-a", ProfileID: "profile-a", ProfileName: "Profile A",
					Title: "build", Mode: contract.TerminalMode(terminalpkg.ModePTY),
				}},
			},
			{
				name: "closed",
				event: terminalpkg.Event{
					Kind: terminalpkg.EventKindClosed, TerminalID: "term-a", Exit: exit,
				},
				wantName: "terminal.closed",
				wantPayload: gin.H{
					"workspace_id": "",
					"profile_id":   "",
					"terminal_id":  terminalpkg.ID("term-a"),
					"exit": &terminalExitPayload{
						Cause: "exit", Code: &exitCode, BackgroundProcessesStopped: true,
					},
				},
			},
			{
				name: "title", event: terminalpkg.Event{
					Kind: terminalpkg.EventKindTitleChanged, TerminalID: "term-a",
					Detail: &terminalpkg.EventDetail{Title: "tests"},
				},
				wantName:    "terminal.title_changed",
				wantPayload: gin.H{"terminal_id": terminalpkg.ID("term-a"), "title": "tests"},
			},
			{
				name: "mode", event: terminalpkg.Event{
					Kind: terminalpkg.EventKindModeChanged, TerminalID: "term-a",
					Detail: &terminalpkg.EventDetail{Mode: terminalpkg.ModePipe},
				},
				wantName:    "terminal.mode_changed",
				wantPayload: gin.H{"terminal_id": terminalpkg.ID("term-a"), "mode": terminalpkg.ModePipe},
			},
			{
				name: "recording started", event: terminalpkg.Event{
					Kind: terminalpkg.EventKindRecordingStarted, WorkspaceID: "workspace-a", ProfileID: "profile-a",
					TerminalID: "term-a", At: time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC),
					Detail: &terminalpkg.EventDetail{RecordingID: "rec-a"},
				},
				wantName: "terminal.recording_started",
				wantPayload: gin.H{
					"workspace_id": "workspace-a", "profile_id": "profile-a", "terminal_id": terminalpkg.ID("term-a"),
					"recording_id": "rec-a", "at": time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC),
				},
			},
			{
				name: "recording stopped", event: terminalpkg.Event{
					Kind: terminalpkg.EventKindRecordingStopped, WorkspaceID: "workspace-a", ProfileID: "profile-a",
					TerminalID: "term-a", At: time.Date(2026, 8, 28, 12, 5, 0, 0, time.UTC),
					Detail: &terminalpkg.EventDetail{RecordingID: "rec-a"},
				},
				wantName: "terminal.recording_stopped",
				wantPayload: gin.H{
					"workspace_id": "workspace-a", "profile_id": "profile-a", "terminal_id": terminalpkg.ID("term-a"),
					"recording_id": "rec-a", "at": time.Date(2026, 8, 28, 12, 5, 0, 0, time.UTC),
				},
			},
			{
				name: "activity", event: terminalpkg.Event{
					Kind: terminalpkg.EventKindActivityChanged, ProfileName: "Profile A", Info: &terminalpkg.Info{
						ID: "term-a", WS: "workspace-a", ProfileID: "profile-a",
						Owner: &terminalpkg.Owner{
							SessionID: "sess-a", HomeSessionID: "sess-home", OpenedBy: terminalpkg.ActorKindAgent,
						},
						Foreground: &terminalpkg.Foreground{Command: "vim", StartedAt: time.Unix(1, 0).UTC()},
					},
				},
				wantName: "terminal.updated",
				wantPayload: gin.H{"terminal": terminalInfoPayload{
					ID: "term-a", WorkspaceID: "workspace-a", ProfileID: "profile-a", ProfileName: "Profile A",
					Owner: &contract.TerminalOwnerPayload{
						SessionID: "sess-a", HomeSessionID: "sess-home", OpenedBy: "agent",
					},
					Foreground: &contract.TerminalForegroundPayload{Command: "vim", StartedAt: time.Unix(1, 0).UTC()},
				}},
			},
			{
				name: "input requested", event: terminalpkg.Event{
					Kind: terminalpkg.EventKindInputRequested, WorkspaceID: "workspace-a", ProfileID: "profile-a",
					TerminalID: "term-a",
				},
				wantName: "terminal.input_changed",
				wantPayload: gin.H{
					"workspace_id": "workspace-a", "profile_id": "profile-a", "terminal_id": terminalpkg.ID("term-a"),
				},
			},
		}
		for _, testCase := range testCases {
			t.Run("Should project "+testCase.name, func(t *testing.T) {
				name, payload, err := terminalCatalogPayload(
					testCase.event,
					terminalProjection{withContext: true, withCleanup: true},
				)
				if err != nil {
					t.Fatalf("terminalCatalogPayload() error = %v", err)
				}
				if name != testCase.wantName || !reflect.DeepEqual(payload, testCase.wantPayload) {
					t.Fatalf("projection = %q/%#v, want %q/%#v", name, payload, testCase.wantName, testCase.wantPayload)
				}
			})
		}
	})

	t.Run("Should stream session and activity changes only on request", func(t *testing.T) {
		t.Parallel()
		// Invariant: a released client gets the released events and fields, and its cursor still moves.
		info := terminalpkg.Info{
			ID: "term-a", WS: "workspace-a", ProfileID: store.DefaultProfileID,
			Owner: &terminalpkg.Owner{
				SessionID: "sess-a", HomeSessionID: "sess-a", OpenedBy: terminalpkg.ActorKindAgent,
			},
			Foreground: &terminalpkg.Foreground{Command: "vim", StartedAt: time.Unix(1, 0).UTC()},
		}
		snapshot := info
		snapshot.Exit = &terminalpkg.Exit{Cause: "exited", Code: new(0), BackgroundCleanupFailed: true}
		closed := terminalpkg.Event{Kind: terminalpkg.EventKindClosed, TerminalID: info.ID,
			Exit: &terminalpkg.Exit{Cause: "exited", Code: new(0), BackgroundProcessesStopped: true}}
		cleanupOnly := []string{`"background_processes_stopped"`, `"background_cleanup_failed"`}
		contextOnly := []string{
			"event: terminal.updated", "event: terminal.input_changed", `"owner"`, `"foreground"`,
		}
		for _, testCase := range []struct {
			name, query, cursor string
			present, absent     []string
		}{
			{name: "released replay", cursor: "1", absent: slices.Concat(contextOnly, cleanupOnly),
				present: []string{"event: terminal.created", "event: terminal.title_changed", "id: 5", "event: terminal.closed", "id: 6"}},
			{name: "replay with context", query: "&include_context=true", cursor: "1", present: contextOnly, absent: cleanupOnly},
			{name: "replay with cleanup", query: "&include_cleanup=true", cursor: "1", absent: contextOnly,
				present: []string{"event: terminal.closed", `"background_processes_stopped":true`}},
			{name: "released snapshot", absent: slices.Concat(contextOnly, cleanupOnly), present: []string{"event: terminal.snapshot"}},
			{name: "snapshot with context", query: "&include_context=true", absent: cleanupOnly,
				present: []string{"event: terminal.snapshot", `"owner"`, `"foreground"`}},
			{name: "snapshot with context and cleanup", query: "&include_context=true&include_cleanup=true",
				present: []string{"event: terminal.snapshot", `"owner"`, `"foreground"`, `"background_cleanup_failed":true`}},
		} {
			t.Run("Should write the "+testCase.name, func(t *testing.T) {
				t.Parallel()
				requestContext, cancelRequest := context.WithCancel(t.Context())
				t.Cleanup(cancelRequest)
				provider := &terminalProviderStub{Manager: terminalManagerStub{
					infos:                []terminalpkg.Info{snapshot},
					activeRecordingQuery: &terminalRecordingQuery{cancel: cancelRequest},
				}}
				handlers := NewBaseHandlers(&BaseHandlerConfig{TransportName: "udsapi", Terminal: provider})
				for _, event := range []terminalpkg.Event{
					{Kind: terminalpkg.EventKindDeleted},
					{Kind: terminalpkg.EventKindOpened, Info: &info},
					{Kind: terminalpkg.EventKindActivityChanged, Info: &info},
					{Kind: terminalpkg.EventKindInputRequested},
					{Kind: terminalpkg.EventKindTitleChanged, Detail: &terminalpkg.EventDetail{Title: "build"}},
					closed,
				} {
					event.WorkspaceID, event.ProfileID, event.TerminalID = info.WS, info.ProfileID, info.ID
					provider.emit(event)
				}
				router := gin.New()
				router.GET("/api/workspaces/:workspace_id/terminals/stream", handlers.StreamTerminalCatalog)
				request := httptest.NewRequestWithContext(requestContext, http.MethodGet,
					"/api/workspaces/workspace-a/terminals/stream?profile=default"+testCase.query, http.NoBody)
				if testCase.cursor != "" {
					request.Header.Set("Last-Event-ID", testCase.cursor)
				}
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				assertTerminalStreamBody(t, response.Body.String(), testCase.present, testCase.absent)
			})
		}

		t.Run("Should gate the All projects replay", func(t *testing.T) {
			t.Parallel()
			replay := []terminalCatalogEvent{
				{Sequence: 2, Event: terminalpkg.Event{Kind: terminalpkg.EventKindOpened, Info: &info}},
				{Sequence: 3, Event: terminalpkg.Event{Kind: terminalpkg.EventKindActivityChanged, Info: &info}},
				{Sequence: 4, Event: terminalpkg.Event{Kind: terminalpkg.EventKindInputProvided}},
				{Sequence: 5, Event: closed},
			}
			for _, projection := range []terminalProjection{
				{}, {withContext: true}, {withCleanup: true}, {withContext: true, withCleanup: true},
			} {
				response := httptest.NewRecorder()
				stream := &terminalAggregateStream{writer: response, fingerprint: "p1", projection: projection}
				if err := stream.write(replay, false, 5); err != nil {
					t.Fatalf("write(%+v) error = %v", projection, err)
				}
				present, absent := []string{"event: terminal.created", "event: terminal.closed"}, []string{}
				if projection.withContext {
					present = append(present, contextOnly...)
				} else {
					absent = append(absent, contextOnly...)
				}
				if projection.withCleanup {
					present = append(present, `"background_processes_stopped":true`)
				} else {
					absent = append(absent, cleanupOnly...)
				}
				assertTerminalStreamBody(t, response.Body.String(), present, absent)
				if stream.after != 5 {
					t.Fatalf("cursor(%+v) = %d, want 5", projection, stream.after)
				}
			}
		})
	})

	t.Run("Should synchronize active recordings after fresh subscribe and reconnect", func(t *testing.T) {
		startedAt := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
		for _, testCase := range []struct {
			name          string
			reconnect     bool
			replayedStart bool
		}{
			{name: "fresh subscribe"},
			{name: "reconnect", reconnect: true},
			{name: "reconnect with retained recording start", reconnect: true, replayedStart: true},
		} {
			t.Run("Should rehydrate on "+testCase.name, func(t *testing.T) {
				requestContext, cancelRequest := context.WithCancel(t.Context())
				t.Cleanup(cancelRequest)
				query := &terminalRecordingQuery{cancel: cancelRequest}
				manager := terminalManagerStub{
					infos: []terminalpkg.Info{{
						ID: "term-a", WS: "workspace-a", ProfileID: store.DefaultProfileID,
					}},
					activeRecordings: []terminalpkg.RecordingRef{{
						ID: "rec-a", TerminalID: "term-a", ProfileID: store.DefaultProfileID, StartedAt: startedAt,
					}},
					activeRecordingQuery: query,
				}
				provider := &terminalProviderStub{Manager: manager}
				handlers := NewBaseHandlers(&BaseHandlerConfig{TransportName: "udsapi", Terminal: provider})
				if testCase.reconnect {
					provider.emit(terminalpkg.Event{
						Kind: terminalpkg.EventKindTitleChanged, WorkspaceID: "workspace-a",
						ProfileID: store.DefaultProfileID, TerminalID: "term-a",
						Detail: &terminalpkg.EventDetail{Title: "build"},
					})
					if testCase.replayedStart {
						provider.emit(terminalpkg.Event{
							Kind: terminalpkg.EventKindRecordingStarted, WorkspaceID: "workspace-a",
							ProfileID: store.DefaultProfileID, TerminalID: "term-a", At: startedAt,
							Detail: &terminalpkg.EventDetail{RecordingID: "rec-a"},
						})
					}
				}
				router := gin.New()
				router.GET("/api/workspaces/:workspace_id/terminals/stream", handlers.StreamTerminalCatalog)
				request := httptest.NewRequestWithContext(
					requestContext, http.MethodGet,
					"/api/workspaces/workspace-a/terminals/stream?profile=default", http.NoBody,
				)
				if testCase.reconnect {
					request.Header.Set("Last-Event-ID", "1")
				}
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				body := response.Body.String()
				if response.Code != http.StatusOK {
					t.Fatalf("catalog stream status/body = %d/%s, want 200", response.Code, body)
				}
				if testCase.reconnect && strings.Contains(body, "event: terminal.snapshot") {
					t.Fatalf("reconnect stream unexpectedly reset: %q", body)
				}
				if count := strings.Count(body, "event: terminal.recording_started"); count != 1 {
					t.Fatalf("recording start event count = %d, want exactly one; body=%q", count, body)
				}
				if !testCase.reconnect {
					snapshotIndex := strings.Index(body, "event: terminal.snapshot")
					recordingIndex := strings.Index(body, "event: terminal.recording_started")
					if snapshotIndex < 0 || recordingIndex <= snapshotIndex {
						t.Fatalf("fresh stream order = %q, want snapshot before recording state", body)
					}
				}
				for _, expected := range []string{
					"event: terminal.recording_started",
					`"workspace_id":"workspace-a"`,
					`"profile_id":"` + store.DefaultProfileID + `"`,
					`"terminal_id":"term-a"`,
					`"recording_id":"rec-a"`,
					`"at":"2026-08-28T12:00:00Z"`,
				} {
					if !strings.Contains(body, expected) {
						t.Fatalf("recording state frame = %q, want %q", body, expected)
					}
				}
				if query.workspaceID != "workspace-a" || query.scope.ProfileID != store.DefaultProfileID ||
					query.scope.AllProfiles {
					t.Fatalf("recording state scope = %#v, want workspace-a/default", query)
				}
			})
		}
	})

	t.Run("Should replay retained events exactly once and reset stale cursors", func(t *testing.T) {
		t.Parallel()

		provider := &terminalProviderStub{}
		catalog := newTerminalCatalog(provider)
		replay, reset, fence, changed := catalog.read("workspace-a", store.ReadScope{ProfileID: "profile-a"}, 0)
		if len(replay) != 0 || !reset || fence != 0 {
			t.Fatalf("initial subscribe replay/reset/fence = %#v/%v/%d", replay, reset, fence)
		}
		provider.emit(terminalpkg.Event{
			Kind: terminalpkg.EventKindOpened, WorkspaceID: "workspace-a", ProfileID: "profile-a",
			TerminalID: "term-a", Info: &terminalpkg.Info{ID: "term-a"},
		})
		select {
		case <-changed:
		case <-time.After(time.Second):
			t.Fatal("catalog observer did not signal a retained event")
		}
		replay, reset, fence, changed = catalog.read("workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
		if len(replay) != 0 || reset || fence != 1 {
			t.Fatalf("current cursor replay/reset/fence = %#v/%v/%d", replay, reset, fence)
		}
		provider.emit(terminalpkg.Event{
			Kind: terminalpkg.EventKindTitleChanged, WorkspaceID: "workspace-a", ProfileID: "profile-a",
			TerminalID: "term-a", Detail: &terminalpkg.EventDetail{Title: "build"},
		})
		select {
		case <-changed:
		case <-time.After(time.Second):
			t.Fatal("catalog observer did not signal the title event")
		}
		replay, reset, fence, changed = catalog.read("workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
		if changed == nil || reset || fence != 2 || len(replay) != 1 || replay[0].Sequence != 2 ||
			replay[0].Event.Kind != terminalpkg.EventKindTitleChanged {
			t.Fatalf("replay = %#v, reset=%v fence=%d", replay, reset, fence)
		}
		provider.emit(terminalpkg.Event{
			Kind: terminalpkg.EventKindRecordingStarted, WorkspaceID: "workspace-a", ProfileID: "profile-a",
			TerminalID: "term-a", Detail: &terminalpkg.EventDetail{RecordingID: "rec-a"},
		})
		select {
		case <-changed:
		case <-time.After(time.Second):
			t.Fatal("catalog observer did not signal the recording event")
		}
		replay, reset, fence, changed = catalog.read("workspace-a", store.ReadScope{ProfileID: "profile-a"}, 2)
		if changed == nil || reset || fence != 3 || len(replay) != 1 || replay[0].Sequence != 3 ||
			replay[0].Event.Kind != terminalpkg.EventKindRecordingStarted {
			t.Fatalf("recording replay = %#v, reset=%v fence=%d", replay, reset, fence)
		}
		for range terminalCatalogRetention + 1 {
			provider.emit(terminalpkg.Event{
				Kind: terminalpkg.EventKindModeChanged, WorkspaceID: "workspace-a", ProfileID: "profile-a",
				TerminalID: "term-a", Detail: &terminalpkg.EventDetail{Mode: terminalpkg.ModePTY},
			})
		}
		replay, reset, fence, changed = catalog.read("workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
		if len(replay) != 0 || !reset || fence <= terminalCatalogRetention || changed == nil {
			t.Fatalf("stale cursor replay/reset/fence/changed = %#v/%v/%d/%v", replay, reset, fence, changed)
		}
	})
}

func assertTerminalStreamBody(t *testing.T, body string, present, absent []string) {
	t.Helper()
	for _, want := range present {
		if !strings.Contains(body, want) {
			t.Fatalf("stream = %q, want %s", body, want)
		}
	}
	for _, unwanted := range absent {
		if strings.Contains(body, unwanted) {
			t.Fatalf("stream = %q, want no %s", body, unwanted)
		}
	}
}

func TestTerminalCatalogAggregateSelection(t *testing.T) {
	t.Parallel()
	t.Run("Should replay only matching owners and reset an expired fence", func(t *testing.T) {
		t.Parallel()
		catalog := &terminalCatalog{inbox: make(chan terminalCatalogEvent, terminalCatalogMailbox)}
		catalog.signal.Store(newTerminalCatalogSignal())
		for _, event := range []terminalpkg.Event{
			{Kind: terminalpkg.EventKindClosed, WorkspaceID: "a", ProfileID: "p1", TerminalID: "one"},
			{Kind: terminalpkg.EventKindClosed, WorkspaceID: "b", ProfileID: "p2", TerminalID: "two"},
			{Kind: terminalpkg.EventKindClosed, WorkspaceID: "a", ProfileID: "p1", TerminalID: "three"},
		} {
			catalog.observe(t.Context(), event)
		}
		replay, reset, fence, _ := catalog.readSelection(
			1,
			func(event terminalpkg.Event) bool { return event.WorkspaceID == "a" && event.ProfileID == "p1" },
		)
		if reset || fence != 3 || len(replay) != 1 || replay[0].Event.TerminalID != "three" {
			t.Fatalf("replay=%v reset=%v fence=%d", replay, reset, fence)
		}
		for range terminalCatalogRetention + 1 {
			catalog.observe(t.Context(), terminalpkg.Event{Kind: terminalpkg.EventKindClosed})
		}
		expiredReplay, expiredReset, expiredFence, changed := catalog.readSelection(
			1,
			func(terminalpkg.Event) bool { return true },
		)
		if len(expiredReplay) != 0 || expiredFence <= fence || changed == nil {
			t.Fatalf("invalid reset fence %d replay %v", expiredFence, expiredReplay)
		}
		reset = expiredReset
		if !reset {
			t.Fatal("expired cursor did not reset")
		}
	})
}

func TestTerminalAggregateCursorSelection(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve old cursors until the client requests cleanup details", func(t *testing.T) {
		t.Parallel()
		breadth := WorkspaceBreadth{AllWorkspaces: true}
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		for _, withContext := range []bool{false, true} {
			previous, err := listcursor.Fingerprint(struct {
				Breadth     WorkspaceBreadth
				Scope       store.ReadScope
				WithContext bool `json:",omitempty"`
			}{breadth, scope, withContext})
			if err != nil {
				t.Fatal(err)
			}
			projection := terminalProjection{withContext: withContext}
			same, err := terminalAggregateFingerprint(breadth, scope, projection)
			if err != nil || same != previous {
				t.Fatalf("legacy cursor = %q, %v, want %q", same, err, previous)
			}
			projection.withCleanup = true
			next, err := terminalAggregateFingerprint(breadth, scope, projection)
			if err != nil {
				t.Fatal(err)
			}
			if after, err := terminalAggregateCursor("12."+previous, next); err != nil || after != 0 {
				t.Fatalf("cleanup cursor = %d, %v, want a fresh snapshot", after, err)
			}
		}
	})
	t.Run("Should reset when the selection changes and preserve matching replay positions", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			raw  string
			want uint64
		}{{"12.p1", 12}, {"12.p2", 0}, {"12", 0}, {"", 0}} {
			got, err := terminalAggregateCursor(tc.raw, "p1")
			if err != nil || got != tc.want {
				t.Fatalf("cursor %q = %d,%v", tc.raw, got, err)
			}
		}
		if _, err := terminalAggregateCursor("bad.p1", "p1"); err == nil {
			t.Fatal("accepted invalid matching cursor")
		}
	})
}

// Invariant: server shutdown waits for open SSE requests before it closes the terminal stream
// lifecycle, so every terminal stream must also end on the shared stream-done signal; otherwise a
// runtime restart stalls until the shutdown deadline.
func TestTerminalStreamsEndOnStreamDone(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name  string
		route string
		path  string
		mount func(*BaseHandlers) gin.HandlerFunc
	}{
		{
			name:  "workspace catalog stream",
			route: "/api/workspaces/:workspace_id/terminals/stream",
			path:  "/api/workspaces/workspace-a/terminals/stream?profile=default",
			mount: func(h *BaseHandlers) gin.HandlerFunc { return h.StreamTerminalCatalog },
		},
		{
			name:  "All projects aggregate stream",
			route: "/api/terminals/catalog-stream",
			path:  "/api/terminals/catalog-stream?all_workspaces=true&profile=default",
			mount: func(h *BaseHandlers) gin.HandlerFunc { return h.StreamTerminalAggregate },
		},
	} {
		t.Run("Should end the "+testCase.name, func(t *testing.T) {
			t.Parallel()
			streamDone := make(chan struct{})
			provider := terminalAggregateProviderStub{&terminalProviderStub{Manager: terminalManagerStub{}}}
			handlers := NewBaseHandlers(&BaseHandlerConfig{
				TransportName: "udsapi",
				Terminal:      provider,
				Workspaces:    workspaceServiceStub{},
				StreamDone:    streamDone,
			})
			router := gin.New()
			router.GET(testCase.route, testCase.mount(handlers))
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCase.path, http.NoBody)
			response := httptest.NewRecorder()
			served := make(chan struct{})
			go func() {
				defer close(served)
				router.ServeHTTP(response, request)
			}()
			// The stream is live until the server starts shutting down.
			select {
			case <-served:
				t.Fatalf("stream ended before shutdown: %d/%q", response.Code, response.Body.String())
			case <-time.After(200 * time.Millisecond):
			}
			close(streamDone)
			select {
			case <-served:
			case <-time.After(5 * time.Second):
				t.Fatal("terminal stream stayed open after the stream-done signal")
			}
			if response.Code != http.StatusOK {
				t.Fatalf("stream status/body = %d/%q, want an opened stream", response.Code, response.Body.String())
			}
		})
		t.Run("Should serve the "+testCase.name+" over WebSocket", func(t *testing.T) {
			t.Parallel()
			provider := terminalAggregateProviderStub{&terminalProviderStub{Manager: terminalManagerStub{}}}
			handlers := NewBaseHandlers(&BaseHandlerConfig{
				TransportName: "udsapi",
				Terminal:      provider,
				Workspaces:    workspaceServiceStub{},
			})
			router := gin.New()
			router.GET(testCase.route, testCase.mount(handlers))
			server := httptest.NewServer(router)
			t.Cleanup(server.Close)
			dialer := websocket.Dialer{HandshakeTimeout: time.Second}
			connection, response, err := dialer.DialContext(t.Context(),
				"ws"+strings.TrimPrefix(server.URL, "http")+testCase.path, nil)
			if response != nil && response.Body != nil {
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Errorf("close upgrade response: %v", closeErr)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := connection.Close(); err != nil {
					t.Errorf("close terminal stream connection: %v", err)
				}
			})
			if response.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("upgrade status = %d, want %d", response.StatusCode, http.StatusSwitchingProtocols)
			}
			if err := connection.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			kind, payload, err := connection.ReadMessage()
			if err != nil || kind != websocket.TextMessage || !strings.Contains(string(payload), "event: ") {
				t.Fatalf("first frame = %d %q, error = %v, want an SSE-framed event", kind, payload, err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := handlers.ShutdownEventStreams(ctx); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("Should resume the "+testCase.name+" over WebSocket from last_event_id", func(t *testing.T) {
			t.Parallel()
			stub := &terminalProviderStub{Manager: terminalManagerStub{}}
			handlers := NewBaseHandlers(&BaseHandlerConfig{
				TransportName: "udsapi",
				Terminal:      terminalAggregateProviderStub{stub},
				Workspaces: workspaceServiceStub{list: func(context.Context) ([]workspacepkg.Workspace, error) {
					return []workspacepkg.Workspace{{ID: "workspace-a"}}, nil
				}},
			})
			stub.emit(terminalpkg.Event{
				Kind: terminalpkg.EventKindOpened, WorkspaceID: "workspace-a", ProfileID: store.DefaultProfileID,
				TerminalID: "term-a", Info: &terminalpkg.Info{ID: "term-a"},
			})
			stub.emit(terminalpkg.Event{
				Kind: terminalpkg.EventKindTitleChanged, WorkspaceID: "workspace-a", ProfileID: store.DefaultProfileID,
				TerminalID: "term-a", Detail: &terminalpkg.EventDetail{Title: "build"},
			})
			router := gin.New()
			router.GET(testCase.route, testCase.mount(handlers))
			server := httptest.NewServer(router)
			t.Cleanup(server.Close)
			firstFrame := func(query string) string {
				t.Helper()
				dialer := websocket.Dialer{HandshakeTimeout: time.Second}
				connection, response, err := dialer.DialContext(t.Context(),
					"ws"+strings.TrimPrefix(server.URL, "http")+testCase.path+query, nil)
				if response != nil && response.Body != nil {
					if closeErr := response.Body.Close(); closeErr != nil {
						t.Errorf("close upgrade response: %v", closeErr)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := connection.Close(); err != nil {
						t.Errorf("close terminal stream connection: %v", err)
					}
				}()
				if err := connection.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
					t.Fatal(err)
				}
				_, payload, err := connection.ReadMessage()
				if err != nil {
					t.Fatalf("read first frame: %v", err)
				}
				return string(payload)
			}
			// The fresh snapshot's id carries the cursor shape of this route: a bare
			// sequence, or a sequence bound to the aggregate selection fingerprint.
			snapshot := firstFrame("")
			id, _, _ := strings.Cut(strings.TrimPrefix(snapshot, "id: "), "\n")
			_, selection, bound := strings.Cut(id, ".")
			cursor := "1"
			if bound {
				cursor += "." + selection
			}
			// Browser WebSocket clients cannot set Last-Event-ID, so the query is their resume cursor.
			resumed := firstFrame("&last_event_id=" + cursor)
			if !strings.Contains(resumed, "event: terminal.title_changed") ||
				!strings.HasPrefix(resumed, "id: 2\n") && !strings.HasPrefix(resumed, "id: 2.") {
				t.Fatalf("first resumed frame = %q, want the missed title event replayed", resumed)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := handlers.ShutdownEventStreams(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// terminalAggregateProviderStub adds the empty machine-wide terminal read the aggregate stream lists.
type terminalAggregateProviderStub struct{ *terminalProviderStub }

func (terminalAggregateProviderStub) ListAggregate(context.Context, store.ReadScope) ([]terminalpkg.Info, error) {
	return nil, nil
}
