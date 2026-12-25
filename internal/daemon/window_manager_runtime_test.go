package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/clientstate"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestWindowManagerHookBridge(t *testing.T) {
	t.Parallel()

	t.Run("Should map committed events into detached async hook payloads", func(t *testing.T) {
		t.Parallel()
		events := []struct {
			command windowmanager.CommandID
			hook    hookspkg.HookEvent
		}{
			{command: windowmanager.CommandLayoutArrange, hook: hookspkg.HookWindowManagerLayoutApplied},
			{command: windowmanager.CommandDesktopCreate, hook: hookspkg.HookWindowManagerDesktopCreated},
			{command: windowmanager.CommandDesktopDelete, hook: hookspkg.HookWindowManagerDesktopDeleted},
			{command: windowmanager.CommandWindowMove, hook: hookspkg.HookWindowManagerWindowMoved},
			{command: windowmanager.CommandWindowOpen, hook: hookspkg.HookWindowManagerWindowOpened},
			{command: windowmanager.CommandWindowClose, hook: hookspkg.HookWindowManagerWindowClosed},
			{command: windowmanager.CommandWindowTabActivate, hook: hookspkg.HookWindowManagerStackActivated},
		}
		seen := make(chan hookspkg.WindowManagerPayload, len(events))
		declarations := make([]hookspkg.HookDecl, 0, len(events))
		executors := make(map[string]hookspkg.Executor, len(events))
		for _, item := range events {
			name := item.hook.String()
			declarations = append(declarations, hookspkg.HookDecl{
				Name:         name,
				Event:        item.hook,
				Mode:         hookspkg.HookModeAsync,
				Matcher:      hookspkg.HookMatcher{WorkspaceID: "workspace-a"},
				ExecutorKind: hookspkg.HookExecutorNative,
			})
			executors[name] = hookspkg.NewTypedNativeExecutor(
				func(
					_ context.Context,
					_ hookspkg.RegisteredHook,
					payload hookspkg.WindowManagerPayload,
				) (hookspkg.WindowManagerObservationPatch, error) {
					seen <- payload
					return hookspkg.WindowManagerObservationPatch{}, nil
				},
			)
		}
		dispatcher := hookspkg.NewHooks(
			hookspkg.WithLogger(discardLogger()),
			hookspkg.WithNativeDeclarations(declarations),
			hookspkg.WithExecutorResolver(func(declaration hookspkg.HookDecl) (hookspkg.Executor, error) {
				return executors[declaration.Name], nil
			}),
			hookspkg.WithAsyncWorkerCount(1),
			hookspkg.WithAsyncQueueCapacity(len(events)),
		)
		t.Cleanup(dispatcher.Close)
		if err := dispatcher.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}
		state := &bootState{logger: discardLogger(), hookDispatcher: dispatcher}
		observer := newWindowManagerHookObserver(state, "profile-marketing")
		canceled, cancel := context.WithCancel(t.Context())
		cancel()

		for _, item := range events {
			observer(canceled, windowmanager.Event{
				WorkspaceID: "workspace-a",
				Revision:    7,
				CommandID:   item.command,
				Changes: windowmanager.ChangeSet{
					DesktopIDs: []windowmanager.DesktopID{"desktop-a"},
					WindowIDs:  []windowmanager.WindowID{"window-a"},
					GroupIDs:   []windowmanager.GroupID{"group-a"},
					NodeIDs:    []windowmanager.NodeID{"node-a"},
					ClientIDs:  []windowmanager.ClientID{"client-a"},
				},
				Actor:      windowmanager.Actor{Kind: "agent", ID: "agent-a"},
				Origin:     "native:compozy__window_manager",
				OccurredAt: time.Date(2026, time.July, 23, 12, 0, 0, 0, time.UTC),
			})
			select {
			case payload := <-seen:
				if payload.Event != item.hook ||
					payload.ProfileID != "profile-marketing" ||
					payload.WorkspaceID != "workspace-a" ||
					payload.Revision != 7 ||
					payload.CommandID != string(item.command) ||
					payload.Changes.DesktopIDs[0] != "desktop-a" ||
					payload.Changes.WindowIDs[0] != "window-a" ||
					payload.Changes.GroupIDs[0] != "group-a" ||
					payload.Changes.NodeIDs[0] != "node-a" ||
					payload.Changes.ClientIDs[0] != "client-a" ||
					payload.Actor.Kind != "agent" ||
					payload.Actor.ID != "agent-a" ||
					payload.Origin != "native:compozy__window_manager" ||
					!payload.Timestamp.Equal(time.Date(2026, time.July, 23, 12, 0, 0, 0, time.UTC)) {
					t.Fatalf("hook payload = %#v", payload)
				}
			case <-time.After(time.Second):
				t.Fatalf("timed out waiting for %q", item.hook)
			}
		}

		observer(t.Context(), windowmanager.Event{
			WorkspaceID: "workspace-a",
			CommandID:   windowmanager.CommandWindowFocus,
		})
		select {
		case payload := <-seen:
			t.Fatalf("presentation command produced hook payload %#v", payload)
		case <-time.After(20 * time.Millisecond):
		}
	})

	t.Run("Should map tab outcomes once and preserve complete affected ids", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name  string
			event windowmanager.Event
			want  []hookspkg.HookEvent
		}{
			{
				name:  "open",
				event: windowmanager.Event{CommandID: windowmanager.CommandWindowOpen},
				want:  []hookspkg.HookEvent{hookspkg.HookWindowManagerWindowOpened},
			},
			{
				name:  "reopen",
				event: windowmanager.Event{CommandID: windowmanager.CommandWindowReopen},
				want:  []hookspkg.HookEvent{hookspkg.HookWindowManagerWindowOpened},
			},
			{
				name: "frame close",
				event: windowmanager.Event{
					CommandID: windowmanager.CommandWindowClose,
					Changes: windowmanager.ChangeSet{
						WindowIDs:  []windowmanager.WindowID{"window-a", "window-b"},
						TabUnsplit: []windowmanager.TabID{"tab-a"},
					},
				},
				want: []hookspkg.HookEvent{
					hookspkg.HookWindowManagerWindowClosed,
					hookspkg.HookWindowManagerTabUnsplit,
				},
			},
			{
				name: "retired group outcomes never emit",
				event: windowmanager.Event{
					CommandID: windowmanager.CommandWindowStackGroup,
					Changes: windowmanager.ChangeSet{
						StackGrouped:   []windowmanager.NodeID{"legacy"},
						StackUngrouped: []windowmanager.NodeID{"legacy"},
					},
				},
				want: nil,
			},
			{
				name:  "durable activation",
				event: windowmanager.Event{CommandID: windowmanager.CommandWindowTabActivate},
				want: []hookspkg.HookEvent{
					hookspkg.HookWindowManagerTabActivated,
					hookspkg.HookWindowManagerStackActivated,
				},
			},
			{
				name:  "presentation focus",
				event: windowmanager.Event{CommandID: windowmanager.CommandWindowFocus},
				want:  nil,
			},
		}
		for _, testCase := range cases {
			t.Run("Should map "+testCase.name, func(t *testing.T) {
				t.Parallel()
				dispatches := windowManagerHookPayloads(store.DefaultProfileID, testCase.event)
				if len(dispatches) != len(testCase.want) {
					t.Fatalf("dispatch count = %d, want %d: %+v", len(dispatches), len(testCase.want), dispatches)
				}
				for index, want := range testCase.want {
					if dispatches[index].event != want || dispatches[index].payload.Event != want {
						t.Fatalf("dispatch[%d] = %+v, want event %q", index, dispatches[index], want)
					}
				}
				if testCase.name == "frame close" {
					if got := dispatches[0].payload.Changes.WindowIDs; len(got) != 2 ||
						got[0] != "window-a" || got[1] != "window-b" {
						t.Fatalf("closed window ids = %+v", got)
					}
				}
			})
		}
	})

	t.Run("Should tolerate an unavailable late-bound dispatcher", func(t *testing.T) {
		t.Parallel()
		observer := newWindowManagerHookObserver(&bootState{logger: discardLogger()}, store.DefaultProfileID)
		observer(t.Context(), windowmanager.Event{
			WorkspaceID: "workspace-a",
			CommandID:   windowmanager.CommandDesktopCreate,
		})
	})
}

func TestWindowManagerWorkspaceDeletionGate(t *testing.T) {
	t.Parallel()

	t.Run("Should resume a durable deletion intent after installing runtime owners", func(t *testing.T) {
		t.Parallel()

		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		if err := fixture.database.StageWorkspaceDeletion(ctx, fixture.workspace.ID); err != nil {
			t.Fatalf("StageWorkspaceDeletion() error = %v", err)
		}
		sessionPreparation := &windowManagerSessionRemovalPreparation{}
		state, sessions := newWorkspaceDeletionOwners(t, &fixture, sessionPreparation)
		cleanup := &bootCleanup{}
		if err := configureWorkspaceDeletionLifecycle(ctx, state, sessions, cleanup); err != nil {
			t.Fatalf("configureWorkspaceDeletionLifecycle() error = %v", err)
		}
		if _, err := fixture.database.GetWorkspaceDeletionIntent(
			ctx, fixture.workspace.ID,
		); !errors.Is(err, workspacepkg.ErrWorkspaceDeletionIntentNotFound) {
			t.Fatalf("GetWorkspaceDeletionIntent() error = %v, want finalized intent", err)
		}
		if sessionPreparation.commits != 1 {
			t.Fatalf("session preparation commits = %d, want 1", sessionPreparation.commits)
		}
		if err := fixture.resolver.DrainUnregisters(ctx); err != nil {
			t.Fatalf("DrainUnregisters() error = %v", err)
		}
	})

	t.Run("Should start beside a removal that an unreadable layout holds and finish it by request", func(t *testing.T) {
		t.Parallel()

		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		putAllProjectsLayout := func(raw []byte) {
			t.Helper()
			if _, err := fixture.engine.Apply(
				ctx,
				clientstate.WorkspaceID(windowmanager.GlobalDesktopWorkspaceID),
				windowManagerStateDomain,
				[]clientstate.Op{
					{Kind: clientstate.OpPut, Key: windowManagerSnapshotKey(testWindowManagerProfileID), Value: raw},
				},
				clientstate.ApplyOptions{},
			); err != nil {
				t.Fatal(err)
			}
		}
		putAllProjectsLayout([]byte(`{"version":7}`))
		if err := fixture.database.StageWorkspaceDeletion(ctx, fixture.workspace.ID); err != nil {
			t.Fatalf("StageWorkspaceDeletion() error = %v", err)
		}
		sessionPreparation := &windowManagerSessionRemovalPreparation{}
		state, sessions := newWorkspaceDeletionOwners(t, &fixture, sessionPreparation)
		if err := configureWorkspaceDeletionLifecycle(ctx, state, sessions, &bootCleanup{}); err != nil {
			t.Fatalf("a held removal stopped the start: %v", err)
		}
		if _, err := fixture.database.GetWorkspaceDeletionIntent(ctx, fixture.workspace.ID); err != nil {
			t.Fatalf("GetWorkspaceDeletionIntent() error = %v, want the held intent", err)
		}

		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Workspaces: fixture.resolver})
		router := gin.New()
		router.DELETE("/api/workspaces/:workspace_id", handlers.DeleteWorkspace)
		remove := func() *httptest.ResponseRecorder {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(ctx, http.MethodDelete,
				"/api/workspaces/"+fixture.workspace.ID, nil))
			return response
		}
		held := remove()
		var payload contract.ErrorPayload
		if err := json.Unmarshal(held.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if held.Code != http.StatusServiceUnavailable ||
			payload.Code != string(contract.WindowManagerErrorUnavailable) {
			t.Fatalf("held removal: HTTP %d body=%s", held.Code, held.Body)
		}

		repaired, err := json.Marshal(
			daemonWindowManagerSnapshot(windowmanager.GlobalDesktopWorkspaceID, 0, "Repaired"),
		)
		if err != nil {
			t.Fatal(err)
		}
		putAllProjectsLayout(repaired)
		if finished := remove(); finished.Code != http.StatusNoContent {
			t.Fatalf("finished removal: HTTP %d body=%s", finished.Code, finished.Body)
		}
		if _, err := fixture.database.GetWorkspaceDeletionIntent(
			ctx, fixture.workspace.ID,
		); !errors.Is(err, workspacepkg.ErrWorkspaceDeletionIntentNotFound) {
			t.Fatalf("GetWorkspaceDeletionIntent() error = %v, want finalized intent", err)
		}
		if sessionPreparation.commits != 1 {
			t.Fatalf("session preparation commits = %d, want 1", sessionPreparation.commits)
		}
	})

	t.Run("Should serve the layouts of other projects during a slow project lookup", func(t *testing.T) {
		t.Parallel()

		getter := newHeldWorkspaceGetter("ws_slow")
		resolver := &windowManagerStoreWorkspaceResolver{
			resolver: getter,
			logger:   discardLogger(),
			records:  make(map[clientstate.WorkspaceID]windowManagerWorkspaceRecord),
		}
		resolve := func(workspaceID clientstate.WorkspaceID) <-chan error {
			result := make(chan error, 1)
			go func() {
				_, err := resolver.ResolveWorkspace(t.Context(), workspaceID)
				result <- err
			}()
			return result
		}
		slow := resolve("ws_slow")
		testutil.Receive(t, "the slow lookup", 5*time.Second, getter.entered)
		if err := testutil.Receive(t, "the other project", 5*time.Second, resolve("ws_other")); err != nil {
			t.Fatalf("ResolveWorkspace(ws_other) error = %v", err)
		}
		close(getter.release)
		if err := testutil.Receive(t, "the slow project", 5*time.Second, slow); err != nil {
			t.Fatalf("ResolveWorkspace(ws_slow) error = %v", err)
		}
	})

	t.Run("Should refuse a layout whose project is removed during its lookup", func(t *testing.T) {
		t.Parallel()

		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		getter := newHeldWorkspaceGetter(fixture.workspace.ID)
		fixture.storeResolver.resolver = getter
		result := make(chan error, 1)
		go func() {
			_, err := fixture.storeResolver.ResolveWorkspace(ctx, clientstate.WorkspaceID(fixture.workspace.ID))
			result <- err
		}()
		testutil.Receive(t, "the lookup before the removal", 5*time.Second, getter.entered)
		preparation, err := fixture.storeResolver.prepareRemoval(fixture.workspace, fixture.engine, fixture.registry)
		if err != nil {
			t.Fatalf("prepareRemoval() error = %v", err)
		}
		if err := preparation.BeforeDelete(ctx); err != nil {
			t.Fatalf("BeforeDelete() error = %v", err)
		}
		if err := preparation.Commit(ctx); err != nil {
			t.Fatalf("Commit() error = %v", err)
		}
		getter.removed = true
		close(getter.release)
		if err := testutil.Receive(
			t, "the refused layout", 5*time.Second, result,
		); !errors.Is(err, clientstate.ErrWorkspaceNotFound) {
			t.Fatalf("ResolveWorkspace() error = %v, want ErrWorkspaceNotFound", err)
		}
	})

	t.Run("Should drain terminal runtime before workspace deletion commits", func(t *testing.T) {
		t.Parallel()
		terminal := &recordingTerminalWorkspaceRemovalPreparation{}
		preparation := workspaceRemovalPreparation{
			windowManager: &windowManagerSessionRemovalPreparation{},
			session:       &windowManagerSessionRemovalPreparation{},
			terminal:      terminal,
			workspaceID:   "workspace-a",
		}
		if err := preparation.BeforeDelete(t.Context()); err != nil {
			t.Fatalf("BeforeDelete() error = %v", err)
		}
		if terminal.beforeDeletes != 1 || len(terminal.workspaceIDs) != 0 {
			t.Fatalf("terminal preparation after BeforeDelete = %#v, want staged without archive", terminal)
		}
		if err := preparation.Commit(t.Context()); err != nil {
			t.Fatalf("Commit() error = %v", err)
		}
		if terminal.commits != 1 || len(terminal.workspaceIDs) != 1 || terminal.workspaceIDs[0] != "workspace-a" {
			t.Fatalf("terminal preparation after Commit = %#v, want one archive", terminal)
		}
	})

	t.Run("Should retry only the external owner whose commit failed", func(t *testing.T) {
		t.Parallel()

		terminal := &recordingTerminalWorkspaceRemovalPreparation{}
		window := &windowManagerSessionRemovalPreparation{}
		commitErr := errors.New("session cleanup failed")
		session := &windowManagerSessionRemovalPreparation{commitErr: commitErr}
		preparation := &workspaceRemovalPreparation{
			windowManager: window,
			session:       session,
			terminal:      terminal,
			workspaceID:   "workspace-a",
		}
		if err := preparation.BeforeDelete(t.Context()); err != nil {
			t.Fatalf("BeforeDelete() error = %v", err)
		}
		if err := preparation.Commit(t.Context()); !errors.Is(err, commitErr) {
			t.Fatalf("Commit(first) error = %v, want %v", err, commitErr)
		}
		session.commitErr = nil
		if err := preparation.Commit(t.Context()); err != nil {
			t.Fatalf("Commit(retry) error = %v", err)
		}
		if terminal.commits != 1 || window.commits != 1 || session.commits != 2 {
			t.Fatalf(
				"commit calls = terminal %d, window %d, session %d; want 1, 1, 2",
				terminal.commits,
				window.commits,
				session.commits,
			)
		}
	})

	t.Run("Should purge topology clients and subscriptions before same-id recreation", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		deadEntities := deadentity.New(fixture.database, deadentity.WithPermanentFailureThreshold(1))
		mcpRetirer := &windowManagerMCPStateRetirer{}
		deadKey := store.DeadEntityKey{
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: fixture.workspace.ID,
			Kind:        store.DeadEntityKindMCPSidecar,
			EntityID:    "github",
		}
		if err := deadEntities.RecordFailure(ctx, deadKey, deadentity.FailurePermanent, "invalid config"); err != nil {
			t.Fatalf("RecordFailure() error = %v", err)
		}
		sessionPreparation := &windowManagerSessionRemovalPreparation{}
		sessions := &windowManagerRemovalSessionManager{
			fakeSessionManager: &fakeSessionManager{},
			workspaceID:        fixture.workspace.ID,
			preparation:        sessionPreparation,
		}
		terminals, err := terminalpkg.NewManager(terminalpkg.WithJournal(nativeTerminalJournalStub{}))
		if err != nil {
			t.Fatalf("terminal.NewManager() error = %v", err)
		}
		if err := terminals.Start(ctx); err != nil {
			t.Fatalf("terminal manager Start() error = %v", err)
		}
		t.Cleanup(func() {
			shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
			defer cancel()
			if err := terminals.Shutdown(shutdownCtx); err != nil {
				t.Errorf("terminal manager Shutdown() error = %v", err)
			}
		})
		terminalHandle, err := terminals.OpenPipe(ctx, terminalpkg.PipeRequest{
			WS: fixture.workspace.ID, Argv: []string{"sh", "-c", "sleep 30"}, Cwd: t.TempDir(),
			Actor: terminalpkg.Actor{
				Kind: terminalpkg.ActorKindHuman, ID: terminalpkg.OperatorActorID,
				ProfileID: store.DefaultProfileID,
			},
		})
		if err != nil {
			t.Fatalf("terminal OpenPipe() error = %v", err)
		}
		state := &bootState{
			windowManagerStoreResolver: fixture.storeResolver,
			windowManagerStore:         fixture.engine,
			windowManagers:             fixture.registry,
			workspaceResolver:          fixture.resolver,
			deadEntities:               deadEntities,
			mcpToolProvider:            mcpRetirer,
			terminals:                  terminals,
		}
		if err := installWorkspaceRemovalPreparer(state, sessions); err != nil {
			t.Fatalf("installWorkspaceRemovalPreparer() error = %v", err)
		}

		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		clientID := windowmanager.ClientID("browser-a")
		if _, err := fixture.manager.RegisterClient(ctx, windowmanager.ClientRegistration{
			WorkspaceID: workspaceID, ClientID: clientID,
		}); err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		if _, err := fixture.manager.Execute(ctx, windowmanager.CommandRequest{
			WorkspaceID: workspaceID, ExpectedRevision: 0, ClientID: &clientID,
			Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
				ID: "window-a", App: "terminal", DesktopID: "desktop-default",
				Route: windowmanager.RouteIntent{
					Pathname: "/terminal", Search: windowmanager.RouteSearch{},
				},
				FloatingRect: windowmanager.NormalizedRect{X: 0.1, Y: 0.1, Width: 0.5, Height: 0.5},
			}},
		}); err != nil {
			t.Fatalf("Execute(window.open) error = %v", err)
		}
		subscription, err := fixture.manager.Subscribe(
			ctx,
			windowmanager.SubscriptionRequest{WorkspaceID: workspaceID, AfterRevision: 1},
		)
		if err != nil {
			t.Fatalf("Subscribe() error = %v", err)
		}
		t.Cleanup(func() {
			if err := subscription.Close(); err != nil {
				t.Errorf("Subscription.Close() error = %v", err)
			}
		})

		if err := fixture.resolver.Unregister(ctx, fixture.workspace.ID); err != nil {
			t.Fatalf("Unregister() error = %v", err)
		}
		if _, err := terminals.Handle(
			ctx, fixture.workspace.ID, store.DefaultProfileID, terminalHandle.Info().ID,
		); !errors.Is(err, terminalpkg.ErrExpired) {
			t.Fatalf("terminal Handle() after unregister error = %v, want ErrExpired", err)
		}
		if sessionPreparation.commits != 1 || sessionPreparation.rollbacks != 0 {
			t.Fatalf(
				"session preparation = (commits=%d rollbacks=%d), want (1 0)",
				sessionPreparation.commits,
				sessionPreparation.rollbacks,
			)
		}
		select {
		case _, open := <-subscription.Updates():
			if open {
				t.Fatal("subscription remained open after workspace purge")
			}
		case <-time.After(time.Second):
			t.Fatal("workspace purge did not close the subscription")
		}
		if !errors.Is(subscription.Err(), windowmanager.ErrWorkspaceNotFound) {
			t.Fatalf("Subscription.Err() = %v, want ErrWorkspaceNotFound", subscription.Err())
		}

		if err := fixture.database.InsertWorkspace(ctx, fixture.workspace); err != nil {
			t.Fatalf("InsertWorkspace(same id) error = %v", err)
		}
		fixture.resolver.Invalidate(fixture.workspace.ID)
		deadStatus, err := deadEntities.Status(ctx, deadKey)
		if err != nil {
			t.Fatalf("deadEntities.Status(recreated) error = %v", err)
		}
		if deadStatus.Dead {
			t.Fatalf("deadEntities.Status(recreated) = %#v, want no retired workspace cache", deadStatus)
		}
		if got := mcpRetirer.WorkspaceIDs(); len(got) != 1 || got[0] != fixture.workspace.ID {
			t.Fatalf("MCP workspace retirements = %#v, want %q", got, fixture.workspace.ID)
		}
		snapshot, err := fixture.manager.Snapshot(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Snapshot(recreated) error = %v", err)
		}
		if snapshot.Revision != 0 || len(snapshot.Windows) != 0 || len(snapshot.Desktops) != 1 {
			t.Fatalf("Snapshot(recreated) = %#v, want fresh revision zero", snapshot)
		}
		clients, err := fixture.manager.Clients(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Clients(recreated) error = %v", err)
		}
		if len(clients) != 0 {
			t.Fatalf("Clients(recreated) = %#v, want no stale client views", clients)
		}
	})

	t.Run("Should restore topology and transient clients when deletion rolls back", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceID := windowmanager.WorkspaceID(fixture.workspace.ID)
		clientID := windowmanager.ClientID("browser-a")
		if _, err := fixture.manager.RegisterClient(ctx, windowmanager.ClientRegistration{
			WorkspaceID: workspaceID, ClientID: clientID,
		}); err != nil {
			t.Fatalf("RegisterClient() error = %v", err)
		}
		want := daemonWindowManagerSnapshot(workspaceID, 1, "Before rollback")
		if err := fixture.repository.Commit(ctx, daemonWindowManagerCommit(want, 0)); err != nil {
			t.Fatalf("Commit() error = %v", err)
		}
		preparation, err := fixture.storeResolver.prepareRemoval(
			fixture.workspace,
			fixture.engine,
			fixture.registry,
		)
		if err != nil {
			t.Fatalf("prepareRemoval() error = %v", err)
		}
		if err := preparation.BeforeDelete(ctx); err != nil {
			t.Fatalf("BeforeDelete() error = %v", err)
		}
		if _, err := fixture.manager.Snapshot(ctx, workspaceID); !errors.Is(err, windowmanager.ErrWorkspaceNotFound) {
			t.Fatalf("Snapshot(deleting) error = %v, want ErrWorkspaceNotFound", err)
		}
		if err := preparation.Rollback(ctx); err != nil {
			t.Fatalf("Rollback() error = %v", err)
		}
		got, err := fixture.manager.Snapshot(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Snapshot(after rollback) error = %v", err)
		}
		if got.Revision != want.Revision || got.Desktops[0].Name != want.Desktops[0].Name {
			t.Fatalf("Snapshot(after rollback) = %#v, want preserved revision and desktop", got)
		}
		clients, err := fixture.manager.Clients(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Clients(after rollback) error = %v", err)
		}
		if len(clients) != 1 || clients[0].ClientID != clientID {
			t.Fatalf("Clients(after rollback) = %#v, want browser-a", clients)
		}
	})
}

func TestWindowManagerGlobalDesktopWorkspace(t *testing.T) {
	t.Parallel()

	t.Run("Should persist profile desktop state without a project workspace", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceID := windowmanager.GlobalDesktopWorkspaceID

		executeDaemonDesktopCreate(t, fixture.manager, workspaceID, "desktop-global", "Global")
		snapshot, err := fixture.manager.Snapshot(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Snapshot(global desktop) error = %v", err)
		}
		if snapshot.WorkspaceID != workspaceID || snapshot.Revision != 1 ||
			len(snapshot.Desktops) != 2 || snapshot.Desktops[1].Name != "Global" {
			t.Fatalf("Snapshot(global desktop) = %#v, want isolated persisted layout", snapshot)
		}
	})
	t.Run("Should persist User desktop state without a project workspace", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceID := windowmanager.UserDesktopWorkspaceID

		executeDaemonDesktopCreate(t, fixture.manager, workspaceID, "desktop-user", "User")
		snapshot, err := fixture.manager.Snapshot(ctx, workspaceID)
		if err != nil {
			t.Fatalf("Snapshot(global desktop) error = %v", err)
		}
		if snapshot.WorkspaceID != workspaceID || snapshot.Revision != 1 ||
			len(snapshot.Desktops) != 2 || snapshot.Desktops[1].Name != "User" {
			t.Fatalf("Snapshot(global desktop) = %#v, want isolated persisted layout", snapshot)
		}
	})
}

func TestWindowManagerWorkspaceResolverErrorClassification(t *testing.T) {
	t.Parallel()
	transientErr := errors.New("workspace store temporarily unavailable")
	store := &windowManagerWorkspaceStoreStub{err: transientErr}
	resolver, err := workspacepkg.NewResolver(store, workspacepkg.WithLogger(discardLogger()))
	if err != nil {
		t.Fatalf("workspace.NewResolver() error = %v", err)
	}
	windowResolver, err := newWindowManagerStoreWorkspaceResolver(resolver, discardLogger())
	if err != nil {
		t.Fatalf("newWindowManagerStoreWorkspaceResolver() error = %v", err)
	}

	t.Run("Should preserve transient resolver errors for retry", func(t *testing.T) {
		_, err := windowResolver.ResolveWorkspace(t.Context(), "ws-transient")
		if !errors.Is(err, transientErr) {
			t.Fatalf("ResolveWorkspace() error = %v, want transient store error", err)
		}
		if errors.Is(err, clientstate.ErrWorkspaceNotFound) {
			t.Fatalf("ResolveWorkspace() error = %v, must not classify transient failure as absence", err)
		}
	})

	t.Run("Should classify confirmed absence as terminal", func(t *testing.T) {
		store.err = workspacepkg.ErrWorkspaceNotFound
		_, err := windowResolver.ResolveWorkspace(t.Context(), "ws-missing")
		if !errors.Is(err, clientstate.ErrWorkspaceNotFound) {
			t.Fatalf("ResolveWorkspace() error = %v, want clientstate absence", err)
		}
	})
}

func TestWindowManagerWorkspaceConfigRuntime(t *testing.T) {
	t.Parallel()

	// Invariant: retired input surfaces share one daemon-lifetime warning across TOML and layout routes.
	for _, item := range []struct {
		name    string
		forward bool
		first   string
		toml    string
	}{
		{"Should log direct validation overrides once per surface", false, http.MethodPost, ""},
		{"Should log direct apply overrides once per surface", false, http.MethodPut, ""},
		{"Should log forwarded CLI validation overrides once per surface", true, http.MethodPost, ""},
		{"Should log forwarded CLI apply overrides once per surface", true, http.MethodPut, ""},
		{"Should deduplicate TOML input before layout routes", false, http.MethodPost, "before"},
		{"Should deduplicate TOML input after a layout route", false, http.MethodPut, "after"},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			fixture := newDaemonWindowManagerFixture(t)
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			surfaceWarnings := &sync.Map{}
			registry, err := newWindowManagerRegistry(
				fixture.engine, windowManagerWorkspaceAuthorizer{resolver: fixture.storeResolver}, nil,
				fixture.resolver, windowmanager.DefaultConfig(), logger,
				windowmanager.WithDeprecationObserver(windowManagerSurfaceDeprecationLogger(logger, surfaceWarnings)),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := registry.Close(); err != nil {
					t.Error(err)
				}
			})
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				WindowManager: registry, Profiles: newDaemonTestProfileManager(t, &fixture),
			})
			router := gin.New()
			base := "/api/workspaces/" + fixture.workspace.ID + "/window-manager/layout"
			router.GET("/api/workspaces/:workspace_id/window-manager/layout", handlers.ExportWindowManagerLayout)
			router.POST(
				"/api/workspaces/:workspace_id/window-manager/layout/validate",
				handlers.ValidateWindowManagerLayout,
			)
			router.PUT("/api/workspaces/:workspace_id/window-manager/layout", handlers.ReplaceWindowManagerLayout)
			request := func(method, path string, body []byte) *httptest.ResponseRecorder {
				t.Helper()
				response := httptest.NewRecorder()
				router.ServeHTTP(
					response,
					httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body)),
				)
				if response.Code != http.StatusOK {
					t.Fatalf("%s %s status = %d, body = %s", method, path, response.Code, response.Body.String())
				}
				return response
			}
			exported := request(http.MethodGet, base, nil)
			var document map[string]json.RawMessage
			if err := json.Unmarshal(exported.Body.Bytes(), &document); err != nil {
				t.Fatal(err)
			}
			document["overrides"] = json.RawMessage(
				`{"raise_on_focus":"ignored","snap":{"edge_band":false},"new_window_policy":"floating"}`,
			)
			raw, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			if item.forward {
				var clientDocument contract.WindowManagerLayoutDocument
				if err := json.Unmarshal(raw, &clientDocument); err != nil {
					t.Fatal(err)
				}
				raw, err = json.Marshal(clientDocument)
				if err != nil {
					t.Fatal(err)
				}
			}
			var revision windowmanager.Revision
			second := http.MethodPost
			if item.first == http.MethodPost {
				second = http.MethodPut
			}
			loadRetiredConfig := func() {
				t.Helper()
				home := testHomePaths(t)
				writeDaemonWindowManagerConfig(t, home.ConfigFile, `[window_manager]
raise_on_focus = "ignored"
new_window_policy = "floating"
[window_manager.snap]
edge_band = false
`)
				_, err := compozyconfig.LoadForHome(
					home,
					compozyconfig.WithWindowManagerWarning(func(key string, translated bool) {
						windowmanager.WarnSurfaceDeprecation(
							t.Context(),
							logger,
							windowmanager.RetiredConfigDeprecation(key, translated),
							"config",
							surfaceWarnings,
						)
					}),
				)
				if err != nil {
					t.Fatal(err)
				}
			}
			if item.toml == "before" {
				loadRetiredConfig()
			}
			for index, method := range []string{item.first, second, item.first} {
				body, err := json.Marshal(map[string]any{
					"workspace_id": fixture.workspace.ID, "document": json.RawMessage(raw),
					"expected_revision": revision, "actor": map[string]string{"kind": "cli"},
				})
				if err != nil {
					t.Fatal(err)
				}
				path := base
				if method == http.MethodPost {
					path += "/validate"
					body, err = json.Marshal(map[string]any{
						"workspace_id": fixture.workspace.ID, "document": json.RawMessage(raw),
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				response := request(method, path, body)
				if method == http.MethodPost {
					var validation contract.WindowManagerLayoutValidationResponse
					if err := json.Unmarshal(response.Body.Bytes(), &validation); err != nil || !validation.Valid {
						t.Fatalf("validation = %+v, error = %v", validation, err)
					}
				} else {
					var result contract.WindowManagerResult
					if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
						t.Fatal(err)
					}
					revision = windowmanager.Revision(result.Snapshot.Revision)
				}
				if item.toml == "after" && index == 0 {
					loadRetiredConfig()
				}
				lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
				if len(lines) != 3 {
					t.Fatalf("daemon logs = %s, want exactly three surface warnings", logs.String())
				}
				seen := make(map[string]bool)
				for _, line := range lines {
					var entry map[string]any
					if err := json.Unmarshal([]byte(line), &entry); err != nil {
						t.Fatal(err)
					}
					surface, ok := entry["surface"].(string)
					replacement, _ := entry["replacement"].(string)
					actorKind, _ := entry["actor_kind"].(string)
					if !ok || seen[surface] || entry["msg"] != "window_manager.deprecated_surface_used" ||
						entry["level"] != "WARN" || replacement == "" || actorKind == "" {
						t.Fatalf("deprecation log = %#v", entry)
					}
					seen[surface] = true
				}
				for _, key := range []string{"raise_on_focus", "snap.edge_band", "new_window_policy"} {
					if !seen["window_manager."+key] {
						t.Fatalf("missing %s warning: %s", key, logs.String())
					}
				}
			}
			var effective contract.WindowManagerLayoutDocument
			warnings := logs.String()
			if err := json.Unmarshal(request(http.MethodGet, base, nil).Body.Bytes(), &effective); err != nil {
				t.Fatal(err)
			}
			if effective.Overrides.RaiseOnFocus != nil || effective.Overrides.Snap != nil ||
				effective.Overrides.NewWindowPolicy == nil || *effective.Overrides.NewWindowPolicy != windowmanager.NewWindowTab ||
				len(effective.InputDeprecations) != 0 {
				t.Fatalf("effective overrides = %+v", effective.Overrides)
			}
			if logs.String() != warnings {
				t.Fatalf("stored layout read emitted a deprecation: %s", logs.String())
			}
		})
	}

	t.Run("Should isolate workspace behavior and follow active hot apply", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		workspaceARoot := fixture.workspace.RootDir
		workspaceBRoot := filepath.Join(t.TempDir(), "workspace-b")
		if err := os.MkdirAll(workspaceBRoot, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", workspaceBRoot, err)
		}
		workspaceB, err := fixture.resolver.Register(ctx, workspacepkg.RegisterOptions{
			RootDir: workspaceBRoot,
			Name:    "window-manager-b",
		})
		if err != nil {
			t.Fatalf("workspace.Register(B) error = %v", err)
		}
		writeDaemonWindowManagerConfig(
			t,
			filepath.Join(workspaceARoot, compozyconfig.DirName, compozyconfig.ConfigName),
			"[window_manager]\nnew_window_policy = \"beside_focus\"\n",
		)
		writeDaemonWindowManagerConfig(
			t,
			fixture.homePaths.ConfigFile,
			"[window_manager]\nnew_window_policy = \"beside_focus\"\n",
		)
		fixture.resolver.Invalidate(fixture.workspace.ID)
		fixture.resolver.Invalidate(workspaceB.ID)
		// The active tab policy differs from workspace A's beside_focus override.
		if err := fixture.manager.UpdateDefaults(windowmanager.DefaultConfig()); err != nil {
			t.Fatalf("UpdateDefaults(tab) error = %v", err)
		}

		open := func(workspaceID string, windowID windowmanager.WindowID) windowmanager.Result {
			t.Helper()
			before, snapshotErr := fixture.manager.Snapshot(ctx, windowmanager.WorkspaceID(workspaceID))
			if snapshotErr != nil {
				t.Fatalf("Snapshot(%s) error = %v", workspaceID, snapshotErr)
			}
			result, executeErr := fixture.manager.Execute(ctx, windowmanager.CommandRequest{
				WorkspaceID:      windowmanager.WorkspaceID(workspaceID),
				ExpectedRevision: before.Revision,
				Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
					ID: windowID, App: "terminal", DesktopID: "desktop-default",
					Route:        windowmanager.RouteIntent{Pathname: "/terminal", Search: windowmanager.RouteSearch{}},
					FloatingRect: windowmanager.NormalizedRect{X: 0.1, Y: 0.1, Width: 0.5, Height: 0.5},
				}},
			})
			if executeErr != nil {
				t.Fatalf("Execute(window.open %s) error = %v", windowID, executeErr)
			}
			return result
		}

		// Each desktop starts empty, so the first window is its only tab; the policy places the second.
		open(fixture.workspace.ID, "seed-a")
		open(workspaceB.ID, "seed-b")
		workspaceAResult := open(fixture.workspace.ID, "window-a")
		if got := workspaceAResult.Snapshot.Desktops[0].Tabs[0].Root.Kind; got != windowmanager.NodeKindSplit {
			t.Fatalf("workspace A placement = %q, want workspace-configured tiled", got)
		}
		workspaceBResult := open(workspaceB.ID, "window-b")
		if got := len(workspaceBResult.Snapshot.Desktops[0].Tabs); got != 2 {
			t.Fatalf("workspace B placement = %v, want active-global floating", got)
		}

		active := windowmanager.DefaultConfig()
		active.NewWindowPolicy = windowmanager.NewWindowInsert
		if err := fixture.manager.UpdateDefaults(active); err != nil {
			t.Fatalf("UpdateDefaults() error = %v", err)
		}
		workspaceBResult = open(workspaceB.ID, "window-b-hot-applied")
		if got := workspaceBResult.Snapshot.Desktops[0].Tabs[1].Root.Kind; got != windowmanager.NodeKindSplit {
			t.Fatalf("workspace B hot-applied placement = %q, want tiled", got)
		}
	})
}

// newWorkspaceDeletionOwners builds the runtime owners that one project removal needs.
func newWorkspaceDeletionOwners(
	t *testing.T,
	fixture *daemonWindowManagerFixture,
	preparation workspacepkg.UnregisterPreparation,
) (*bootState, SessionManager) {
	t.Helper()
	ctx := testutil.Context(t)
	terminals, err := terminalpkg.NewManager(terminalpkg.WithJournal(nativeTerminalJournalStub{}))
	if err != nil {
		t.Fatalf("terminal.NewManager() error = %v", err)
	}
	if err := terminals.Start(ctx); err != nil {
		t.Fatalf("terminal manager Start() error = %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := terminals.Shutdown(shutdownCtx); err != nil {
			t.Errorf("terminal manager Shutdown() error = %v", err)
		}
	})
	state := &bootState{
		windowManagerStoreResolver: fixture.storeResolver,
		windowManagerStore:         fixture.engine,
		windowManagers:             fixture.registry,
		workspaceResolver:          fixture.resolver,
		terminals:                  terminals,
	}
	return state, &windowManagerRemovalSessionManager{
		fakeSessionManager: &fakeSessionManager{},
		workspaceID:        fixture.workspace.ID,
		preparation:        preparation,
	}
}

// heldWorkspaceGetter finds every project and holds the first lookup of one project until release.
type heldWorkspaceGetter struct {
	held    string
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	// removed is set only while the first lookup waits for release.
	removed bool
}

func newHeldWorkspaceGetter(held string) *heldWorkspaceGetter {
	return &heldWorkspaceGetter{held: held, entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *heldWorkspaceGetter) Get(ctx context.Context, id string) (workspacepkg.Workspace, error) {
	if g.removed {
		return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
	}
	if id == g.held {
		g.once.Do(func() {
			close(g.entered)
			select {
			case <-g.release:
			case <-ctx.Done():
			}
		})
	}
	return workspacepkg.Workspace{ID: id}, nil
}

type windowManagerRemovalSessionManager struct {
	*fakeSessionManager
	workspaceID string
	preparation workspacepkg.UnregisterPreparation
}

func (m *windowManagerRemovalSessionManager) PrepareWorkspaceRemoval(
	_ context.Context,
	workspaceID string,
) (workspacepkg.UnregisterPreparation, error) {
	if workspaceID != m.workspaceID {
		return nil, errors.New("unexpected workspace removal id")
	}
	return m.preparation, nil
}

type windowManagerSessionRemovalPreparation struct {
	commits   int
	rollbacks int
	commitErr error
}

type recordingTerminalWorkspaceRemovalPreparation struct {
	workspaceIDs  []string
	beforeDeletes int
	commits       int
	rollbacks     int
}

func (r *recordingTerminalWorkspaceRemovalPreparation) BeforeDelete(context.Context) error {
	r.beforeDeletes++
	return nil
}

func (r *recordingTerminalWorkspaceRemovalPreparation) Commit(_ context.Context) error {
	r.commits++
	r.workspaceIDs = append(r.workspaceIDs, "workspace-a")
	return nil
}

func (r *recordingTerminalWorkspaceRemovalPreparation) Rollback(context.Context) error {
	r.rollbacks++
	return nil
}

type windowManagerMCPStateRetirer struct {
	mu           sync.Mutex
	workspaceIDs []string
}

func (*windowManagerMCPStateRetirer) ForgetMCPServer(string, string) {}

func (r *windowManagerMCPStateRetirer) ForgetWorkspace(workspaceID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.workspaceIDs = append(r.workspaceIDs, workspaceID)
}

func (r *windowManagerMCPStateRetirer) WorkspaceIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.workspaceIDs...)
}

func (*windowManagerSessionRemovalPreparation) BeforeDelete(context.Context) error {
	return nil
}

func (p *windowManagerSessionRemovalPreparation) Commit(context.Context) error {
	p.commits++
	return p.commitErr
}

func (p *windowManagerSessionRemovalPreparation) Rollback(context.Context) error {
	p.rollbacks++
	return nil
}

func TestWindowManagerUserSessionDeletion(t *testing.T) {
	t.Run("Should retire a User session in both reserved partitions", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := testutil.Context(t)
		sessionID := "session-user-delete"
		partitions := []windowmanager.WorkspaceID{
			windowmanager.UserDesktopWorkspaceID,
			windowmanager.GlobalDesktopWorkspaceID,
		}
		for _, partition := range partitions {
			snapshot, err := fixture.manager.Snapshot(ctx, partition)
			if err != nil {
				t.Fatal(err)
			}
			_, err = fixture.manager.Execute(ctx, windowmanager.CommandRequest{
				WorkspaceID: partition, ExpectedRevision: snapshot.Revision,
				Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
					ID:          "user-window",
					App:         "session",
					InstanceKey: &sessionID,
					Route: windowmanager.RouteIntent{
						Pathname: "/session/session-user-delete",
						Search:   windowmanager.RouteSearch{},
					},
					DesktopID: snapshot.Desktops[0].ID,
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		reconciler := &windowManagerSessionReconciler{registry: fixture.registry}
		if err := reconciler.ReconcileDeletedSessions(ctx, []string{sessionID}); err != nil {
			t.Fatal(err)
		}
		for _, partition := range partitions {
			snapshot, err := fixture.manager.Snapshot(ctx, partition)
			if err != nil {
				t.Fatal(err)
			}
			for _, window := range snapshot.Windows {
				if window.InstanceKey != nil && *window.InstanceKey == sessionID {
					t.Fatalf("session still open in %s", partition)
				}
			}
		}
	})
}

func TestWindowManagerCrossPartitionRetirement(t *testing.T) {
	t.Run("Should reconcile readable partitions before reporting every unavailable layout", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		for _, partition := range []windowmanager.WorkspaceID{
			windowmanager.WorkspaceID(f.workspace.ID), windowmanager.GlobalDesktopWorkspaceID,
			windowmanager.UserDesktopWorkspaceID,
		} {
			raw := []byte(`{"version":7}`)
			if partition == windowmanager.UserDesktopWorkspaceID {
				var err error
				raw, err = json.Marshal(windowmanager.DefaultSnapshot(partition))
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.engine.Apply(
				ctx,
				clientstate.WorkspaceID(partition),
				windowManagerStateDomain,
				[]clientstate.Op{
					{Kind: clientstate.OpPut, Key: windowManagerSnapshotKey(testWindowManagerProfileID), Value: raw},
				},
				clientstate.ApplyOptions{},
			); err != nil {
				t.Fatal(err)
			}
		}
		visited := make(map[windowmanager.WorkspaceID]bool)
		err := f.registry.reconcilePartitions(
			ctx,
			false,
			func(ctx context.Context, m *windowmanager.Manager, partition windowmanager.WorkspaceID) error {
				_, err := m.Snapshot(ctx, partition)
				visited[partition] = err == nil
				return err
			},
		)
		if !errors.Is(err, windowmanager.ErrUnavailable) || len(visited) != 3 ||
			!visited[windowmanager.UserDesktopWorkspaceID] || strings.Count(err.Error(), "reconcile profile") != 2 {
			t.Fatalf("strict sweep visited=%v error=%v", visited, err)
		}
		failure := errors.New("layout write failed")
		attempts := 0
		err = f.registry.reconcilePartitions(
			ctx,
			false,
			func(context.Context, *windowmanager.Manager, windowmanager.WorkspaceID) error {
				attempts++
				return failure
			},
		)
		if !errors.Is(err, failure) || errors.Is(err, errWindowPartitionsUnavailable) || attempts != 3 {
			t.Fatalf("sweep with another failure visited=%d error=%v", attempts, err)
		}
	})
	for _, retirement := range []string{"session", "workspace"} {
		t.Run("Should reconcile every persisted profile partition after "+retirement+" retirement", func(t *testing.T) {
			t.Parallel()
			fixture := newDaemonWindowManagerFixture(t)
			ctx := t.Context()
			partitions := []windowmanager.WorkspaceID{
				windowmanager.GlobalDesktopWorkspaceID,
				windowmanager.UserDesktopWorkspaceID,
				windowmanager.WorkspaceID(fixture.workspace.ID),
			}
			for _, profile := range []string{testWindowManagerProfileID, "profile-inactive"} {
				manager, err := fixture.registry.For(profile)
				if err != nil {
					t.Fatal(err)
				}
				for _, partition := range partitions {
					bindingTarget := fixture.workspace.ID
					if retirement == "session" {
						bindingTarget = workspaceaccess.UserSelector
					}
					binding, err := json.Marshal(bindingTarget)
					if err != nil {
						t.Fatal(err)
					}
					_, err = manager.Execute(
						ctx,
						windowmanager.CommandRequest{
							WorkspaceID: partition,
							Payload: windowmanager.OpenWindowCommand{
								Window: windowmanager.WindowSpec{
									ID:          "bound",
									App:         "session",
									InstanceKey: new("deleted-session"),
									DesktopID:   "desktop-default",
									Route: windowmanager.RouteIntent{
										Pathname: "/sessions/deleted-session",
										Search:   windowmanager.RouteSearch{"workspace": binding},
									},
								},
							},
						},
					)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			reloaded, err := newWindowManagerRegistry(
				fixture.engine,
				windowManagerWorkspaceAuthorizer{resolver: fixture.storeResolver},
				nil,
				fixture.resolver,
				windowmanager.DefaultConfig(),
				discardLogger(),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := reloaded.Close(); err != nil {
					t.Error(err)
				}
			})
			reconciler := &windowManagerSessionReconciler{registry: reloaded}
			if retirement == "session" {
				if err := reconciler.ReconcileDeletedSessions(ctx, []string{"deleted-session"}); err != nil {
					t.Fatal(err)
				}
			} else if err := reloaded.ReconcileUnregisteredWorkspace(ctx, fixture.workspace.ID); err != nil {
				t.Fatal(err)
			}
			for _, profile := range []string{testWindowManagerProfileID, "profile-inactive"} {
				manager, err := reloaded.For(profile)
				if err != nil {
					t.Fatal(err)
				}
				for _, partition := range partitions {
					snapshot, err := manager.Snapshot(ctx, partition)
					if err != nil {
						t.Fatal(err)
					}
					bound, exists := snapshot.Windows["bound"]
					if len(snapshot.History.Undo) != 0 {
						t.Fatalf("retirement state %s/%s: %#v", profile, partition, snapshot)
					}
					if !exists || bound.InstanceKey != nil || bound.Route.Pathname != "/sessions" ||
						len(bound.Route.Search) != 0 {
						t.Fatalf("unretired %s/%s: %#v", profile, partition, snapshot)
					}
					if len(snapshot.Windows) != 1 || len(snapshot.Desktops[0].Tabs) != 1 {
						t.Fatalf("lost Sessions tab in %s/%s: %#v", profile, partition, snapshot)
					}
				}
			}
		})
	}
	t.Run(
		"Should keep a persisted Files window and remove it with its unregistered project [IT-012]",
		func(t *testing.T) {
			t.Parallel()
			fixture := newDaemonWindowManagerFixture(t)
			ctx := t.Context()
			partition := windowmanager.WorkspaceID(fixture.workspace.ID)
			manager, err := fixture.registry.For(testWindowManagerProfileID)
			if err != nil {
				t.Fatal(err)
			}
			filesRoute := "/files/" + fixture.workspace.ID
			for _, id := range []windowmanager.WindowID{"files", "agents"} {
				spec := windowmanager.WindowSpec{
					ID:        id,
					App:       string(id),
					DesktopID: "desktop-default",
					Route: windowmanager.RouteIntent{
						Pathname: "/" + string(id),
						Search:   windowmanager.RouteSearch{},
					},
				}
				if id == "files" {
					spec.InstanceKey = new(fixture.workspace.ID)
					spec.Route.Pathname = filesRoute
				}
				current, err := manager.Snapshot(ctx, partition)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := manager.Execute(ctx, windowmanager.CommandRequest{
					WorkspaceID:      partition,
					ExpectedRevision: current.Revision,
					Payload:          windowmanager.OpenWindowCommand{Window: spec},
				}); err != nil {
					t.Fatal(err)
				}
			}
			reloaded, err := newWindowManagerRegistry(
				fixture.engine,
				windowManagerWorkspaceAuthorizer{resolver: fixture.storeResolver},
				nil,
				fixture.resolver,
				windowmanager.DefaultConfig(),
				discardLogger(),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := reloaded.Close(); err != nil {
					t.Error(err)
				}
			})
			reloadedManager, err := reloaded.For(testWindowManagerProfileID)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := reloadedManager.Snapshot(ctx, partition)
			if err != nil {
				t.Fatal(err)
			}
			if window, kept := restored.Windows["files"]; !kept || window.Route.Pathname != filesRoute {
				t.Fatalf(
					"reconciled Files window = %#v, want the registered app kept on %s",
					restored.Windows,
					filesRoute,
				)
			}
			if err := reloaded.ReconcileUnregisteredWorkspace(ctx, fixture.workspace.ID); err != nil {
				t.Fatal(err)
			}
			retired, err := reloadedManager.Snapshot(ctx, partition)
			if err != nil {
				t.Fatal(err)
			}
			if _, kept := retired.Windows["files"]; kept {
				t.Fatalf("Files window survived its unregistered project: %#v", retired.Windows["files"])
			}
			if _, kept := retired.Windows["agents"]; !kept {
				t.Fatalf("unrelated window removed: %#v", retired.Windows)
			}
		},
	)
}

func TestUserScopeLayoutMigration(t *testing.T) {
	t.Run("Should keep booting and retain the registration when a legacy journal is defective", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		source := fixture.workspace.ID
		journalRoot := filepath.Join(fixture.homePaths.HomeDir, "workspaces", source)
		for _, dir := range []string{journalRoot, journalRoot + ".migrated"} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := fixture.database.DB().ExecContext(ctx,
			`INSERT INTO user_scope_migrations(source_workspace_id,source_root,disposition,profile_ids,sql_done_at)
			VALUES (?,?,'migrate','[]',datetime('now'))`, source, fixture.workspace.RootDir); err != nil {
			t.Fatal(err)
		}
		if err := reconcileUserScopeMigrations(ctx, fixture.database, fixture.engine,
			fixture.homePaths.HomeDir, discardLogger()); err != nil {
			t.Fatalf(
				"reconcileUserScopeMigrations() error = %v, want a logged retention instead of a boot failure",
				err,
			)
		}
		var registered int
		var journalState string
		if err := fixture.database.DB().QueryRowContext(ctx,
			`SELECT (SELECT count(*) FROM workspaces WHERE id=?), journal_state FROM user_scope_migrations
			WHERE source_workspace_id=?`, source, source).Scan(&registered, &journalState); err != nil {
			t.Fatal(err)
		}
		if registered != 1 || journalState != "pending" {
			t.Fatalf(
				"registration=%d journal_state=%q, want the registration kept and the journal pending",
				registered,
				journalState,
			)
		}
	})

	t.Run("Should copy a profile layout once and retain both source and existing destination", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		source := windowmanager.WorkspaceID(fixture.workspace.ID)
		executeDaemonDesktopCreate(t, fixture.manager, source, "legacy-desktop", "Legacy")
		if err := migrateUserScopeLayouts(ctx, fixture.engine, string(source), discardLogger()); err != nil {
			t.Fatal(err)
		}
		key := windowManagerSnapshotKey(testWindowManagerProfileID)
		first, err := fixture.engine.Get(
			ctx,
			clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID),
			windowManagerStateDomain,
			key,
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := migrateUserScopeLayouts(ctx, fixture.engine, string(source), discardLogger()); err != nil {
			t.Fatal(err)
		}
		second, err := fixture.engine.Get(
			ctx,
			clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID),
			windowManagerStateDomain,
			key,
		)
		if err != nil {
			t.Fatal(err)
		}
		if first.Rev != second.Rev || !bytes.Equal(first.Value, second.Value) {
			t.Fatal("migration overwrote existing destination")
		}
		if _, err := fixture.engine.Get(
			ctx,
			clientstate.WorkspaceID(source),
			windowManagerStateDomain,
			key,
		); err != nil {
			t.Fatal("source layout was removed", err)
		}
		var snapshot windowmanager.Snapshot
		if err := json.Unmarshal(first.Value, &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot.WorkspaceID != windowmanager.UserDesktopWorkspaceID || len(snapshot.Desktops) != 2 {
			t.Fatalf("snapshot=%#v", snapshot)
		}
		if _, err := fixture.database.DB().ExecContext(ctx,
			`INSERT INTO user_scope_migrations(source_workspace_id,source_root,disposition,profile_ids,sql_done_at)
			VALUES (?,?,'migrate','[]',datetime('now'))`, string(source), fixture.workspace.RootDir); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := reconcileUserScopeMigrations(ctx, fixture.database, fixture.engine,
				fixture.homePaths.HomeDir, discardLogger()); err != nil {
				t.Fatal(err)
			}
		}
		var remaining int
		if err := fixture.database.DB().QueryRowContext(ctx,
			"SELECT count(*) FROM workspaces WHERE id=?", string(source)).
			Scan(&remaining); err != nil || remaining != 0 {
			t.Fatalf("registration remaining=%d err=%v", remaining, err)
		}
		var completed int
		if err := fixture.database.DB().QueryRowContext(ctx,
			`SELECT count(*) FROM user_scope_migrations WHERE source_workspace_id=? AND journal_state='verified'
			AND layout_state='verified' AND registration_removed_at IS NOT NULL`, string(source)).Scan(&completed); err != nil || completed != 1 {
			t.Fatalf("completed migrations=%d err=%v", completed, err)
		}
		retained, err := fixture.engine.Get(ctx, clientstate.WorkspaceID(windowmanager.UserDesktopWorkspaceID),
			windowManagerStateDomain, key)
		if err != nil || retained.Rev != first.Rev || !bytes.Equal(retained.Value, first.Value) {
			t.Fatalf("reconciliation changed User layout: %v", err)
		}
	})
}

// Invariant: startup cleanup durably removes stale terminal bindings across desktop partitions.
func TestWindowManagerBootTerminals(t *testing.T) {
	t.Parallel()
	t.Run("Should boot and serve a healthy partition beside an unavailable future layout", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		d := newTestDaemon(t, homePaths, &cfg)
		logs, err := os.CreateTemp(t.TempDir(), "boot.log")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := logs.Close(); err != nil {
				t.Error(err)
			}
		})
		d.logger = slog.New(slog.NewJSONHandler(logs, nil))
		resolver := &windowManagerStoreWorkspaceResolver{
			records: make(map[clientstate.WorkspaceID]windowManagerWorkspaceRecord),
		}
		engine, err := clientstate.Open(
			ctx,
			clientstate.DatabasePath(homePaths.HomeDir),
			resolver,
			clientstate.DefaultLimits(),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if engine != nil {
				if err := engine.Close(); err != nil {
					t.Error(err)
				}
			}
		})
		raw := []byte(`{"version":7,"unknown":"future"}`)
		healthy, err := json.Marshal(daemonWindowManagerSnapshot(windowmanager.UserDesktopWorkspaceID, 0, "Healthy"))
		if err != nil {
			t.Fatal(err)
		}
		for partition, value := range map[windowmanager.WorkspaceID][]byte{
			windowmanager.GlobalDesktopWorkspaceID: raw,
			windowmanager.UserDesktopWorkspaceID:   healthy,
		} {
			if _, err := engine.Apply(
				ctx,
				clientstate.WorkspaceID(partition),
				windowManagerStateDomain,
				[]clientstate.Op{
					{Kind: clientstate.OpPut, Key: windowManagerSnapshotKey(store.DefaultProfileID), Value: value},
				},
				clientstate.ApplyOptions{},
			); err != nil {
				t.Fatal(err)
			}
		}
		if err := engine.Close(); err != nil {
			t.Fatal(err)
		}
		engine = nil
		runtime := bootDaemonWithWindowManager(t, d)
		handlers := core.NewBaseHandlers(
			&core.BaseHandlerConfig{WindowManager: runtime.WindowManagers, Profiles: runtime.Profiles},
		)
		router := gin.New()
		router.GET("/api/workspaces/:workspace_id/window-manager", handlers.GetWindowManagerSnapshot)
		for partition, want := range map[windowmanager.WorkspaceID]int{
			windowmanager.GlobalDesktopWorkspaceID: http.StatusServiceUnavailable,
			windowmanager.UserDesktopWorkspaceID:   http.StatusOK,
		} {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(ctx, http.MethodGet,
				"/api/workspaces/"+string(partition)+"/window-manager", nil))
			if response.Code != want {
				t.Fatalf("partition %s: HTTP %d body=%s", partition, response.Code, response.Body)
			}
			if want == http.StatusOK {
				var snapshot contract.WindowManagerSnapshot
				if err := json.Unmarshal(
					response.Body.Bytes(),
					&snapshot,
				); err != nil || len(snapshot.Desktops) != 1 ||
					snapshot.Desktops[0].Name != "Healthy" {
					t.Fatalf("healthy response=%s error=%v", response.Body, err)
				}
			}
		}
		logBytes, err := os.ReadFile(logs.Name())
		if err != nil {
			t.Fatal(err)
		}
		stored, err := runtime.WindowManagers.engine.Get(
			ctx,
			clientstate.WorkspaceID(windowmanager.GlobalDesktopWorkspaceID),
			windowManagerStateDomain,
			windowManagerSnapshotKey(store.DefaultProfileID),
		)
		if err != nil || !bytes.Equal(stored.Value, raw) ||
			!strings.Contains(string(logBytes), "window_manager.partition_reconciliation_skipped") ||
			!strings.Contains(string(logBytes), store.DefaultProfileID) ||
			!strings.Contains(string(logBytes), string(windowmanager.GlobalDesktopWorkspaceID)) {
			t.Fatalf("future bytes=%s error=%v logs=%s", stored.Value, err, string(logBytes))
		}
	})

	for _, tc := range []struct {
		name        string
		makeOffline func(*testing.T, string)
	}{
		{"Should boot with a missing workspace root", renameBootTestWorkspace},
		{"Should boot with an unreadable workspace root", denyBootTestWorkspaceAccess},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			homePaths := testHomePaths(t)
			d := newTestDaemon(t, homePaths, testConfigPtr(t, homePaths))
			logs, err := os.CreateTemp(t.TempDir(), "boot.log")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := logs.Close(); err != nil {
					t.Error(err)
				}
			})
			d.logger = slog.New(slog.NewJSONHandler(logs, nil))
			offline, healthy := seedWorkspaceLayoutsForBoot(t, homePaths)
			tc.makeOffline(t, offline.RootDir)

			runtime := bootDaemonWithWindowManager(t, d)
			info, err := ReadInfo(homePaths.DaemonInfo)
			if err != nil || info.ReadinessPhase != string(contract.DaemonReadinessReady) {
				t.Fatalf("daemon readiness = %q, error = %v", info.ReadinessPhase, err)
			}
			logBytes, err := os.ReadFile(logs.Name())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(logBytes), "window_manager.partition_reconciliation_skipped") {
				t.Fatalf("a missing project folder skipped a layout: %s", logBytes)
			}

			manager, err := runtime.WindowManagers.For(store.DefaultProfileID)
			if err != nil {
				t.Fatal(err)
			}
			for _, workspace := range []workspacepkg.Workspace{offline, healthy} {
				snapshot, err := manager.Snapshot(ctx, windowmanager.WorkspaceID(workspace.ID))
				if err != nil {
					t.Fatal(err)
				}
				if _, exists := snapshot.Windows["terminal-stale"]; exists {
					t.Fatalf("stale terminal survived in the %s workspace", workspace.Name)
				}
				bound, exists := snapshot.Windows["session-bound"]
				if !exists || bound.InstanceKey != nil || bound.Route.Pathname != "/sessions" ||
					len(bound.Route.Search) != 0 {
					t.Fatalf("session window of the %s workspace still bound: %+v", workspace.Name, bound)
				}
			}
		})
	}

	t.Run("Should fail the boot hook phase when the partition store is closed", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		closeDaemonWindowManagerEngine(t, f.engine)
		cfg := testConfig(t, f.homePaths)
		d := newTestDaemon(t, f.homePaths, &cfg)
		state := &bootState{
			cfg:            cfg,
			logger:         discardLogger(),
			notifier:       newHooksNotifier(discardLogger(), d.now),
			windowManagers: f.registry,
		}
		cleanup := &bootCleanup{}
		t.Cleanup(func() {
			for i, fn := range slices.Backward(cleanup.fns) {
				if err := fn(context.WithoutCancel(t.Context())); err != nil {
					t.Errorf("cleanup[%d]() error = %v", i, err)
				}
			}
		})
		if err := d.bootHooks(t.Context(), state, cleanup); !errors.Is(err, clientstate.ErrClosed) {
			t.Fatalf("bootHooks() error = %v, want clientstate.ErrClosed", err)
		}
	})

	t.Run("Should keep destructive reconciliation strict for unavailable partitions", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		putDaemonState(t, &f, windowManagerSnapshotKey(testWindowManagerProfileID), []byte(`{"version":7}`))
		reconciler := &windowManagerSessionReconciler{registry: f.registry}
		if err := reconciler.ReconcileDeletedSessions(t.Context(), []string{"deleted"}); !errors.Is(
			err,
			session.ErrWindowPartitionsUnavailable,
		) || !errors.Is(err, windowmanager.ErrUnavailable) {
			t.Fatalf("session deletion error=%v, want unavailable", err)
		}
		if err := f.registry.ReconcileUnregisteredWorkspace(
			t.Context(),
			f.workspace.ID,
		); !errors.Is(
			err,
			windowmanager.ErrUnavailable,
		) {
			t.Fatalf("workspace unregistration error=%v, want unavailable", err)
		}
	})

	t.Run("Should repair every layout beside a project with a missing root", func(t *testing.T) {
		t.Parallel()
		f := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		secondRoot := filepath.Join(t.TempDir(), "second")
		if err := os.MkdirAll(secondRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		second, err := f.resolver.Register(ctx, workspacepkg.RegisterOptions{RootDir: secondRoot, Name: "second"})
		if err != nil {
			t.Fatal(err)
		}
		// The sweep visits partitions in identifier order, so the first one loses its root.
		offline, healthy := f.workspace, second
		if healthy.ID < offline.ID {
			offline, healthy = healthy, offline
		}
		sessionID, projectBinding := "session-deleted", json.RawMessage(`"`+healthy.ID+`"`)
		for _, id := range []string{offline.ID, healthy.ID} {
			partition := windowmanager.WorkspaceID(id)
			for _, window := range []windowmanager.WindowSpec{
				{ID: "deleted-window", App: "session", InstanceKey: &sessionID, Route: windowmanager.RouteIntent{
					Pathname: "/sessions/" + sessionID, Search: windowmanager.RouteSearch{},
				}},
				{ID: "project-window", App: "session", InstanceKey: new("session-kept"), Route: windowmanager.RouteIntent{
					Pathname: "/sessions/session-kept", Search: windowmanager.RouteSearch{"workspace": projectBinding},
				}},
			} {
				snapshot, err := f.manager.Snapshot(ctx, partition)
				if err != nil {
					t.Fatal(err)
				}
				window.DesktopID = snapshot.Desktops[0].ID
				if _, err := f.manager.Execute(ctx, windowmanager.CommandRequest{
					WorkspaceID: partition, ExpectedRevision: snapshot.Revision,
					Payload: windowmanager.OpenWindowCommand{Window: window},
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		renameBootTestWorkspace(t, offline.RootDir)

		reconciler := &windowManagerSessionReconciler{registry: f.registry}
		if err := reconciler.ReconcileDeletedSessions(ctx, []string{sessionID}); err != nil {
			t.Fatalf("ReconcileDeletedSessions() error = %v", err)
		}
		if err := f.registry.ReconcileUnregisteredWorkspace(ctx, healthy.ID); err != nil {
			t.Fatalf("ReconcileUnregisteredWorkspace() error = %v", err)
		}
		for _, workspace := range []workspacepkg.Workspace{offline, healthy} {
			snapshot, err := f.manager.Snapshot(ctx, windowmanager.WorkspaceID(workspace.ID))
			if err != nil {
				t.Fatal(err)
			}
			for id, window := range snapshot.Windows {
				if window.InstanceKey != nil || len(window.Route.Search) != 0 {
					t.Fatalf("window %s in project %s is still bound: %+v", id, workspace.Name, window)
				}
			}
		}
	})

	t.Run("Should retire persisted terminals once while preserving other apps", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx := t.Context()
		for _, partition := range []windowmanager.WorkspaceID{windowmanager.WorkspaceID(fixture.workspace.ID), windowmanager.GlobalDesktopWorkspaceID, windowmanager.UserDesktopWorkspaceID} {
			for _, app := range []string{"terminal", "settings", "launcher"} {
				snapshot, err := fixture.manager.Snapshot(ctx, partition)
				if err != nil {
					t.Fatal(err)
				}
				id := "term-0000000000ab"
				spec := windowmanager.WindowSpec{
					App:   app,
					Route: windowmanager.RouteIntent{Pathname: "/" + app, Search: windowmanager.RouteSearch{}},
				}
				if app == "launcher" {
					spec.App = "terminal"
					spec.Route.Pathname = "/terminal"
				}
				if app == "terminal" {
					spec.InstanceKey = &id
					spec.Route.Pathname += "/" + id
				}
				if _, err := fixture.manager.Execute(
					ctx,
					windowmanager.CommandRequest{
						WorkspaceID:      partition,
						ExpectedRevision: snapshot.Revision,
						Actor:            windowmanager.Actor{Kind: "system", ID: "test"},
						Payload:          windowmanager.OpenWindowCommand{Window: spec},
					},
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := fixture.registry.reconcileBootTerminals(ctx); err != nil {
			t.Fatal(err)
		}
		for _, partition := range []windowmanager.WorkspaceID{windowmanager.WorkspaceID(fixture.workspace.ID), windowmanager.GlobalDesktopWorkspaceID, windowmanager.UserDesktopWorkspaceID} {
			snapshot, err := fixture.repository.Load(ctx, partition)
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Windows) != 2 {
				t.Fatalf("persisted windows: %+v", snapshot.Windows)
			}
			for _, window := range snapshot.Windows {
				kept := window.App == "new-tab" || window.App == "settings" ||
					(window.App == "terminal" && window.InstanceKey == nil && window.Route.Pathname == "/terminal")
				if !kept {
					t.Fatal("stale terminal persisted")
				}
			}
			revision := snapshot.Revision
			if err := fixture.registry.reconcileBootTerminals(ctx); err != nil {
				t.Fatal(err)
			}
			again, err := fixture.repository.Load(ctx, partition)
			if err != nil {
				t.Fatal(err)
			}
			if again.Revision != revision {
				t.Fatal("cleanup is not idempotent")
			}
		}
	})
}

// Invariant: a real agent PTY exit removes its explicitly opened window from SQLite.
func TestWindowManagerAgentTerminalLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should retire the window after a real PTY closes", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		terminals, err := terminalpkg.NewManager(
			terminalpkg.WithWorkspaceResolver(fixture.resolver),
			terminalpkg.WithJournal(nativeTerminalJournalStub{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		worker := attachTerminalWindowBridge(ctx, terminals, fixture.registry, discardLogger())
		t.Cleanup(func() {
			if err := stopOwnedWorker(context.Background(), "test terminal windows", worker); err != nil {
				t.Errorf("stop bridge: %v", err)
			}
		})
		if err := terminals.Start(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
			defer cleanupCancel()
			if err := terminals.Shutdown(cleanupCtx); err != nil {
				t.Errorf("Shutdown: %v", err)
			}
		})
		handle, err := terminals.Open(
			ctx,
			terminalpkg.OpenRequest{
				WS:   fixture.workspace.ID,
				Cwd:  fixture.workspace.RootDir,
				Cols: 80,
				Rows: 24,
				Actor: terminalpkg.Actor{
					Kind:       terminalpkg.ActorKindAgent,
					ID:         "test-agent",
					ProfileID:  testWindowManagerProfileID,
					SessionID:  "test-session",
					RunID:      "test-run",
					Generation: 1,
				},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := fixture.manager.Snapshot(ctx, windowmanager.WorkspaceID(fixture.workspace.ID))
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Windows) != 0 {
			t.Fatal("agent PTY opened a desktop window")
		}
		id := string(handle.Info().ID)
		if _, err := fixture.manager.Execute(
			ctx,
			windowmanager.CommandRequest{
				WorkspaceID:      snapshot.WorkspaceID,
				ExpectedRevision: snapshot.Revision,
				Actor:            windowmanager.Actor{Kind: "system", ID: "test"},
				Payload: windowmanager.OpenWindowCommand{
					Window: windowmanager.WindowSpec{
						App:         "terminal",
						InstanceKey: &id,
						Route: windowmanager.RouteIntent{
							Pathname: "/terminal/" + id,
							Search:   windowmanager.RouteSearch{},
						},
					},
				},
			},
		); err != nil {
			t.Fatal(err)
		}
		origin := terminalpkg.Actor{
			Kind:       terminalpkg.ActorKindAgent,
			ID:         "test-agent",
			ProfileID:  testWindowManagerProfileID,
			SessionID:  "test-session",
			RunID:      "test-run",
			Generation: 1,
		}
		if changed := terminals.RunEnded(ctx, fixture.workspace.ID, origin); changed != 1 {
			t.Fatalf("RunEnded = %d", changed)
		}
		if handle.Info().BoundRun != nil {
			t.Fatal("terminal still bound to completed run")
		}
		if _, err := terminals.Close(
			ctx,
			fixture.workspace.ID,
			handle.Info().ID,
			terminalpkg.Actor{
				Kind:      terminalpkg.ActorKindHuman,
				ID:        terminalpkg.OperatorActorID,
				ProfileID: testWindowManagerProfileID,
			},
			terminalpkg.SignalTERM,
		); err != nil {
			t.Fatal(err)
		}
		persisted, err := fixture.repository.Load(ctx, snapshot.WorkspaceID)
		if err != nil {
			t.Fatal(err)
		}
		if len(persisted.Windows) != 0 {
			t.Fatal("exited agent PTY left a persisted window")
		}
	})
}

// IT-014: real manager commits feed the daemon bridge and async hook dispatch.
func TestWindowManagerTabHookTransitions(t *testing.T) {
	t.Run("Should preserve split hooks across whole-tab desktop moves and dual activation", func(t *testing.T) {
		t.Parallel()
		observed := make(chan hookspkg.WindowManagerPayload, 8)
		declarations := []hookspkg.HookDecl{}
		for _, event := range []hookspkg.HookEvent{hookspkg.HookWindowManagerLayoutApplied, hookspkg.HookWindowManagerTabSplit, hookspkg.HookWindowManagerTabUnsplit, hookspkg.HookWindowManagerTabActivated, hookspkg.HookWindowManagerStackActivated, hookspkg.HookWindowManagerStackGrouped, hookspkg.HookWindowManagerStackUngrouped} {
			declarations = append(
				declarations,
				hookspkg.HookDecl{
					Name:         event.String(),
					Event:        event,
					Mode:         hookspkg.HookModeAsync,
					ExecutorKind: hookspkg.HookExecutorNative,
				},
			)
		}
		dispatcher := hookspkg.NewHooks(
			hookspkg.WithLogger(discardLogger()),
			hookspkg.WithNativeDeclarations(declarations),
			hookspkg.WithAsyncWorkerCount(1),
			hookspkg.WithAsyncQueueCapacity(8),
			hookspkg.WithExecutorResolver(func(hookspkg.HookDecl) (hookspkg.Executor, error) {
				return hookspkg.NewTypedNativeExecutor(
					func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.WindowManagerPayload) (hookspkg.WindowManagerObservationPatch, error) {
						observed <- payload
						return hookspkg.WindowManagerObservationPatch{}, nil
					},
				), nil
			}),
		)
		t.Cleanup(dispatcher.Close)
		if err := dispatcher.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}
		manager, err := windowmanager.NewService(
			windowmanager.NewMemoryRepository(),
			windowmanager.NewMemoryWorkspaceResolver("workspace-a"),
			nil,
			windowmanager.DefaultConfig(),
			windowmanager.WithEventObserver(
				newWindowManagerHookObserver(
					&bootState{hookDispatcher: dispatcher, logger: discardLogger()}, store.DefaultProfileID,
				),
			),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Close(); err != nil {
				t.Error(err)
			}
		})
		execute := func(command windowmanager.Command, client *windowmanager.ClientID) windowmanager.Result {
			t.Helper()
			snapshot, err := manager.Snapshot(t.Context(), "workspace-a")
			if err != nil {
				t.Fatal(err)
			}
			result, err := manager.Execute(
				t.Context(),
				windowmanager.CommandRequest{
					WorkspaceID:      "workspace-a",
					CommandID:        command.CommandID(),
					ExpectedRevision: snapshot.Revision,
					ClientID:         client,
					Payload:          command,
					Actor:            windowmanager.Actor{Kind: "cli", ID: "operator"},
					Origin:           "hook-integration",
				},
			)
			if err != nil {
				t.Fatalf("%s: %v", command.CommandID(), err)
			}
			return result
		}
		for _, id := range []windowmanager.WindowID{"window-a", "window-b"} {
			execute(
				windowmanager.OpenWindowCommand{
					Window: windowmanager.WindowSpec{
						ID:  id,
						App: "terminal",
						Route: windowmanager.RouteIntent{
							Pathname: "/terminal/test",
							Search:   windowmanager.RouteSearch{},
						},
					},
				},
				nil,
			)
		}
		snapshot, err := manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatal(err)
		}
		desktop := snapshot.Windows["window-a"].DesktopID
		arranged := execute(windowmanager.ArrangeLayoutCommand{
			DesktopID: desktop, WindowIDs: []windowmanager.WindowID{"window-b", "window-a"},
			Arrangement: windowmanager.ArrangementStack,
		}, nil)
		history := arranged.Snapshot.History.Undo
		if !arranged.Applied || len(history) == 0 ||
			history[len(history)-1].CommandID != windowmanager.CommandLayoutArrange {
			t.Fatalf("stack arrangement lost its originating command: %+v", arranged)
		}
		execute(
			windowmanager.MoveWindowCommand{
				WindowID:             "window-b",
				DestinationDesktopID: desktop,
				TargetWindowID:       new(windowmanager.WindowID("window-a")),
				Placement:            windowmanager.DropRight,
			},
			nil,
		)
		execute(windowmanager.CreateDesktopCommand{DesktopID: "destination", Name: "Destination"}, nil)
		execute(windowmanager.MoveWindowCommand{
			WindowID: "window-a", DestinationDesktopID: "destination", MoveGroup: true,
			Placement: windowmanager.DropTab,
		}, nil)
		desktop = "destination"
		execute(
			windowmanager.MoveWindowCommand{
				WindowID:             "window-b",
				DestinationDesktopID: desktop,
				Placement:            windowmanager.DropTab,
			},
			nil,
		)
		client := windowmanager.ClientID("client-a")
		if _, err := manager.RegisterClient(
			t.Context(),
			windowmanager.ClientRegistration{WorkspaceID: "workspace-a", ClientID: client, ActiveDesktopID: desktop},
		); err != nil {
			t.Fatal(err)
		}
		execute(windowmanager.ActivateTabCommand{WindowID: "window-a"}, &client)
		execute(windowmanager.FocusWindowCommand{WindowID: new(windowmanager.WindowID("window-b"))}, &client)
		// Unregister flushes the pending focus through the production coalescer.
		if err := manager.UnregisterClient(t.Context(), "workspace-a", client); err != nil {
			t.Fatal(err)
		}
		dispatcher.Close()
		close(observed)
		counts := map[hookspkg.HookEvent]int{}
		coalesced := 0
		for payload := range observed {
			counts[payload.Event]++
			if payload.WorkspaceID != "workspace-a" || payload.Revision == 0 || payload.Timestamp.IsZero() ||
				payload.Origin == "" ||
				payload.Actor.Kind == "" ||
				len(payload.Changes.TabIDs) == 0 {
				t.Fatalf("incomplete envelope: %+v", payload)
			}
			if payload.Event == hookspkg.HookWindowManagerLayoutApplied &&
				payload.CommandID != string(windowmanager.CommandLayoutArrange) {
				t.Fatalf("stack arrangement hook=%+v", payload)
			}
			if payload.Actor.ID == "active_coalescer" {
				coalesced++
				if payload.CommandID != string(windowmanager.CommandWindowTabActivate) {
					t.Fatalf("coalesced command: %+v", payload)
				}
			}
		}
		if counts[hookspkg.HookWindowManagerTabSplit] != 1 || counts[hookspkg.HookWindowManagerTabUnsplit] != 1 ||
			counts[hookspkg.HookWindowManagerTabActivated] != 2 ||
			counts[hookspkg.HookWindowManagerStackActivated] != 2 ||
			counts[hookspkg.HookWindowManagerLayoutApplied] != 1 ||
			len(counts) != 5 ||
			coalesced != 2 {
			t.Fatalf("events=%v coalesced=%d", counts, coalesced)
		}
	})
}
