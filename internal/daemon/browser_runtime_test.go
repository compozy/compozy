package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/clientstate"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type browserReleaseRecorder struct {
	turn      browser.Actor
	stopped   string
	loopRunID string
	reason    browser.CloseReason
}

func (r *browserReleaseRecorder) CloseLoopRunTabs(_ context.Context, id string, reason browser.CloseReason) error {
	r.loopRunID, r.reason = id, reason
	return nil
}

func (r *browserReleaseRecorder) TurnSettled(_ context.Context, owner browser.Actor) error {
	r.turn = owner
	return nil
}

func (r *browserReleaseRecorder) SessionStopped(_ context.Context, id string) error {
	r.stopped = id
	return nil
}

type browserRunRegistry struct {
	Registry
	extensionLoopRunReader
	run looppkg.Run
}

func (r *browserRunRegistry) GetLoopRun(
	_ context.Context, ws looppkg.WorkspaceID, id looppkg.RunID,
) (looppkg.Run, error) {
	if r.run.WorkspaceID != ws || r.run.ID != id {
		return looppkg.Run{}, looppkg.ErrRunNotFound
	}
	return r.run, nil
}

func TestBrowserControlLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should distinguish a different Loop profile from a missing or stopped run", func(t *testing.T) {
		t.Parallel()
		registry := &browserRunRegistry{run: looppkg.Run{
			ID: "run", WorkspaceID: "workspace", ProfileID: "owner", Status: looppkg.StatusRunning,
		}}
		state := &bootState{registry: registry}
		owner := state.browserLoopRunLive(t.Context(), "owner", "workspace")
		other := state.browserLoopRunLive(t.Context(), "other", "workspace")
		if live, err := owner("run"); err != nil || !live {
			t.Fatalf("Active run = %v, %v", live, err)
		}
		if live, err := other("run"); err == nil || live {
			t.Fatalf("Foreign run = %v, %v", live, err)
		}
		if live, err := owner("missing"); err != nil || live {
			t.Fatalf("Missing run = %v, %v", live, err)
		}
		registry.run.Status = looppkg.StatusDone
		if live, err := owner("run"); err != nil || live {
			t.Fatalf("Stopped run = %v, %v", live, err)
		}
	})
	t.Run("Should timestamp browser hooks and identify the owning session", func(t *testing.T) {
		t.Parallel()
		actor := browser.Actor{Kind: browser.ActorAgent, ID: "agent", ProfileID: "profile", WorkspaceID: "workspace"}
		payload := browserPayload(browser.NavigationRequest{Actor: actor, TabID: "tab", HomeSessionID: "root"}, false)
		if payload.Timestamp.IsZero() || payload.HomeSessionID != "root" || payload.SessionID != actor.ID ||
			payload.ProfileID != actor.ProfileID ||
			payload.WorkspaceID != actor.WorkspaceID ||
			payload.TabID != "tab" {
			t.Fatalf("browser hook payload = %+v", payload)
		}
	})
	t.Run("Should close browser tabs on Loop completion and distinguish cancellation", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			status looppkg.Status
			reason browser.CloseReason
		}{
			{looppkg.StatusDone, browser.CloseLoopEnded},
			{looppkg.StatusCanceled, browser.CloseLoopCanceled},
		} {
			controls := &browserReleaseRecorder{}
			notifier := newHooksNotifier(nil, nil)
			notifier.AddLoopTerminalObserver(browserLifecycleObserver{controls: controls})
			payload := hookspkg.LoopTerminalPayload{LoopRunID: "loop-run", Status: string(tc.status)}
			notifier.notifyLoopTerminalObservers(t.Context(), payload)
			if controls.loopRunID != payload.LoopRunID || controls.reason != tc.reason {
				t.Fatalf("Loop %s closed %q with reason %q", tc.status, controls.loopRunID, controls.reason)
			}
		}
	})
	t.Run("Should forward the completed run identity and stopped session to browser control", func(t *testing.T) {
		t.Parallel()
		controls := &browserReleaseRecorder{}
		observer := browserLifecycleObserver{controls: controls}
		sessions := &fakeSessionManager{}
		sessions.AddTurnEndNotifier(observer.turnEnded)
		run := session.PromptRunIdentity{
			SessionID: "agent", ProfileID: "profile", WorkspaceID: "workspace", RunID: "run", Generation: 3,
		}
		sessions.turnEndNotifier(t.Context(), run)
		want := browser.Actor{
			Kind: browser.ActorAgent, ID: run.SessionID, ProfileID: run.ProfileID, WorkspaceID: run.WorkspaceID,
			RunID: run.RunID, RunGeneration: 3,
		}
		if controls.turn != want {
			t.Fatalf("settled owner = %+v, want %+v", controls.turn, want)
		}
		newSessionLifecycleFanout(observer).OnSessionStopped(t.Context(), &session.Session{ID: run.SessionID})
		if controls.stopped != run.SessionID {
			t.Fatalf("stopped session = %q", controls.stopped)
		}
	})
}

func TestBrowserRuntimeStorage(t *testing.T) {
	t.Parallel()
	t.Run("Should distinguish inaccessible projects from transient resolution errors", func(t *testing.T) {
		t.Parallel()
		denied := &browser.Error{Code: browser.ErrorCodePermissionDenied}
		if err := browserResolutionError(workspacepkg.ErrWorkspaceRootMissing, denied); !errors.Is(err, denied) {
			t.Fatalf("missing workspace error = %v", err)
		}
		err := browserResolutionError(workspacepkg.ErrWorkspaceResolverUnavailable, denied)
		if !errors.Is(err, workspacepkg.ErrWorkspaceResolverUnavailable) || errors.Is(err, denied) {
			t.Fatalf("resolver failure = %v", err)
		}
	})
	t.Run("Should apply a direct edit of browser.enabled to the next access check", func(t *testing.T) {
		t.Parallel()
		// The snapshot bound outlasts the test, so only a comparison of the files can show the edit.
		registry, resolver, home, rows := runtimeRootFixture(t.Context(), t, 1, workspacepkg.WithSnapshotTTL(time.Hour))
		profiles, err := profilepkg.NewManager(
			profilepkg.WithStore(registry.GlobalDB), profilepkg.WithHomePaths(home),
		)
		if err != nil {
			t.Fatal(err)
		}
		target := rows[len(rows)-1]
		configDir := filepath.Join(target.RootDir, compozyconfig.DirName)
		if err := os.MkdirAll(configDir, 0o700); err != nil {
			t.Fatal(err)
		}
		state := &bootState{workspaceResolver: resolver, profiles: profiles}
		operator := browser.Actor{
			Kind: browser.ActorHuman, ID: "operator", IsOperator: true,
			ProfileID: store.DefaultProfileID, WorkspaceID: target.ID,
		}
		for _, enabled := range []bool{true, false, true} {
			body := fmt.Sprintf("[browser]\nenabled = %t\n", enabled)
			if err := os.WriteFile(
				filepath.Join(configDir, compozyconfig.ConfigName),
				[]byte(body),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			accessErr := state.authorizeBrowser(t.Context(), operator)
			if enabled && accessErr != nil {
				t.Fatalf("access with the browser enabled = %v", accessErr)
			}
			if !enabled && !errors.Is(accessErr, &browser.Error{Code: browser.ErrorCodeDisabled}) {
				t.Fatalf("access with the browser disabled = %v, want %s", accessErr, browser.ErrorCodeDisabled)
			}
		}
	})
	t.Run("Should keep the tabs of a project available while its folder is missing", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		registry, resolver, home, rows := runtimeRootFixture(ctx, t, 1)
		profiles, err := profilepkg.NewManager(
			profilepkg.WithStore(registry.GlobalDB), profilepkg.WithHomePaths(home),
		)
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{workspaceResolver: resolver, profiles: profiles, logger: discardLogger()}
		openDatabase := func(workspaceID string) (*workspacedb.DB, error) {
			t.Helper()
			pool, err := newTerminalDatabasePool(home.HomeDir, state)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := pool.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			return pool.Open(ctx, workspaceID)
		}
		project := rows[len(rows)-1]
		tab := workspacedb.BrowserTab{
			ID: "brw_saved", ProfileID: store.DefaultProfileID, BrowserProfile: "default",
			CreatorKind: "human", CreatorID: "operator", LastURL: "https://example.org/",
			ViewportJSON: "{}", TaintedSecretRefsJSON: "[]",
		}
		db, err := openDatabase(project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveBrowserTab(ctx, tab, true); err != nil {
			t.Fatal(err)
		}
		renameBootTestWorkspace(t, project.RootDir)

		// Each new pool resolves the project again, like the daemon after a restart.
		db, err = openDatabase(project.ID)
		if err != nil {
			t.Fatalf("open the database without the project folder: %v", err)
		}
		if got, err := db.GetBrowserTab(ctx, tab.ProfileID, tab.ID); err != nil || got.LastURL != tab.LastURL {
			t.Fatalf("saved tab without the project folder = %+v, %v", got, err)
		}
		person := browser.Actor{
			Kind: browser.ActorHuman, ID: "operator", IsOperator: true,
			ProfileID: store.DefaultProfileID, WorkspaceID: project.ID,
		}
		if err := state.authorizeBrowser(ctx, person); err != nil {
			t.Fatalf("access of a person without the project folder = %v", err)
		}
		agent := browser.Actor{
			Kind: browser.ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
			ProfileID: store.DefaultProfileID, WorkspaceID: project.ID,
		}
		wantDenied := &browser.Error{Code: browser.ErrorCodePermissionDenied}
		if err := state.authorizeBrowser(ctx, agent); !errors.Is(err, wantDenied) {
			t.Fatalf("access of an agent without the project folder = %v, want denied", err)
		}
		const unregistered = "ws_ffffffffffffffff"
		if _, err := openDatabase(unregistered); !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
			t.Fatalf("open an unregistered project = %v, want %v", err, workspacepkg.ErrWorkspaceNotFound)
		}
	})
	t.Run("Should publish new browser defaults and launch options together on settings apply", func(t *testing.T) {
		t.Parallel()
		previous := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		previous.Browser.Enabled = false
		runtime := &browserRuntime{}
		settings := &runtime.settings
		settings.download = headless.NewInstaller(t.TempDir(), "")
		settings.active.Store(settings.prepare(previous.Browser))
		before := settings.launchConfig()
		state := &bootState{cfg: previous, browser: runtime}
		applier := daemonSettingsRuntimeApplier{daemon: &Daemon{config: previous}, state: state}
		path, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		next := previous
		next.Browser.Enabled = true
		next.Browser.Sandbox = false
		next.Browser.ExecutablePath = path
		next.Browser.MaxBrowserProcesses = 2
		next.Browser.MaxTabsPerWorkspace = 3
		next.Browser.DefaultRuntime = "headless"
		next.Browser.DefaultViewport = "1280x800"
		next.Browser.DefaultZoom = 1.25
		next.Browser.DefaultAppearance = "dark"
		next.Browser.IdleTabTimeout = time.Minute
		next.Browser.IdleBrowserTimeout = 2 * time.Minute
		next.Browser.JournalRetentionDays = 7
		next.Browser.CookieImportEnabled = false
		if failures := applier.ApplyActiveConfig(t.Context(), &next); len(failures) != 0 {
			t.Fatalf("ApplyActiveConfig failed: %v", failures)
		}
		cfg := settings.liveConfig()
		if cfg.Disabled || cfg.DefaultRuntime != browser.RuntimeHeadless || cfg.DefaultViewport != "1280x800" ||
			cfg.DefaultZoom != 1.25 || cfg.DefaultAppearance != "dark" ||
			cfg.WorkspaceTabs != 3 || cfg.IdleTimeout != time.Minute {
			t.Fatalf("live settings = %+v", cfg)
		}
		launch := settings.launchConfig()
		if before.DisableSandbox || !launch.DisableSandbox || launch.MaxBrowserProcesses != 2 ||
			launch.IdleBrowserTimeout != 2*time.Minute || launch.Installer.Status().ExecutablePath != path ||
			launch.Installer != cfg.Installer || launch.Installer == before.Installer {
			t.Fatalf("launch settings = %+v", launch)
		}
		if got := state.browserConfig(); got.JournalRetentionDays != 7 || got.CookieImportEnabled {
			t.Fatal("the journal or importer retained its startup configuration")
		}
	})
	t.Run("Should authenticate the checkpoint scope and reject a different encryption key", func(t *testing.T) {
		t.Parallel()
		makeCipher := func() browser.CookieCipher {
			t.Helper()
			return browserCookieCipher{
				keys: vault.NewFileKeyProvider(t.TempDir(), func(string) (string, bool) { return "", false }),
			}
		}
		a := makeCipher()
		plain := []byte("example")
		aad := []byte("profile-1")
		sealed, err := a.Seal(plain, aad)
		if err != nil {
			t.Fatal(err)
		}
		result, err := a.Open(sealed, aad)
		if err != nil || !bytes.Equal(result, plain) {
			t.Fatalf("Cannot restore the checkpoint. Error = %v", err)
		}
		if _, err := a.Open(sealed, []byte("profile-2")); err == nil {
			t.Fatal("The cipher accepted another profile.")
		}
		if _, err := makeCipher().Open(sealed, aad); err == nil {
			t.Fatal("The cipher accepted another key.")
		}
	})

	t.Run("Should recover only committed workspace purges and accept duplicate acknowledgments", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		repo := browserPurges{db: openDaemonTestGlobalDB(t).DB()}
		staged := []browser.PartitionPurge{
			{ID: "alpha", ProfileID: "a", Partition: "persist:alpha", Generation: 1, WorkspaceID: "keep"},
			{ID: "beta", ProfileID: "b", Partition: "persist:beta", Generation: 2, WorkspaceID: "gone"},
		}
		if err := repo.Stage(ctx, staged); err != nil {
			t.Fatal(err)
		}
		if rows, err := repo.Pending(ctx); err != nil || len(rows) != 0 {
			t.Fatalf("Pending before recovery = %v, %v", rows, err)
		}
		manager := browser.ProfileManager{Purges: repo}
		err := manager.RecoverPurges(ctx, func(_ context.Context, id string) (bool, error) { return id == "keep", nil })
		if err != nil {
			t.Fatal(err)
		}
		if err = repo.Enqueue(ctx, staged[0]); err != nil {
			t.Fatal(err)
		}
		rows, err := repo.Pending(ctx)
		if err != nil || len(rows) != 2 {
			t.Fatalf("Pending after recovery = %v, %v", rows, err)
		}
		if err = manager.AcknowledgePurge(ctx, "beta", false); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err = manager.AcknowledgePurge(ctx, "alpha", true); err != nil {
				t.Fatal(err)
			}
		}
		rows, err = repo.Pending(ctx)
		if err != nil || len(rows) != 1 || rows[0] != staged[1] {
			t.Fatalf("Pending after acknowledgment = %v, %v", rows, err)
		}
	})
}

type browserProfileDesktop struct {
	browserDesktop
	opens int
}

type browserProfileGuest struct{ loginTestPage }

func (browserProfileGuest) Runtime() browser.RuntimeKind { return browser.RuntimeDesktop }

func (d *browserProfileDesktop) Open(context.Context, browser.DesktopTab) (browser.PageDriver, error) {
	d.opens++
	return browserProfileGuest{}, nil
}

type guardTransport struct{ frames chan desktoprelay.Envelope }

func (s guardTransport) Close() error { return nil }
func (s guardTransport) Send(ctx context.Context, line []byte) error {
	var frame desktoprelay.Envelope
	if err := json.Unmarshal(line, &frame); err != nil {
		return err
	}
	select {
	case s.frames <- frame:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestBrowserDesktopTransport(t *testing.T) {
	t.Parallel()
	t.Run("Should report only blocked main frames to the current desktop guest", func(t *testing.T) {
		t.Parallel()
		const origin = "http://localhost:7777"
		var blocked []string
		tab := browser.DesktopTab{OpeningBlocked: func(raw string) { blocked = append(blocked, raw) }}
		s := browserRelaySession{
			cfg:  browser.DesktopConnection{Guard: browser.NavGuard{Origins: []string{origin}}},
			tabs: map[relayPage]*browserRelayBinding{{"tab", 2}: {tab: tab}},
		}
		for _, e := range []desktoprelay.Envelope{
			{TabID: "tab", DriverGen: 1, URL: origin + "/old", TopLevel: true},
			{TabID: "tab", DriverGen: 2, URL: origin + "/image"},
			{TabID: "tab", DriverGen: 2, URL: origin + "/redirect", TopLevel: true},
		} {
			if err := s.preflight(
				t.Context(),
				&e,
			); !errors.Is(
				err,
				&browser.Error{Code: browser.ErrorCodeNavigationBlocked},
			) {
				t.Fatalf("Preflight returned %v", err)
			}
		}
		if !slices.Equal(blocked, []string{origin + "/redirect"}) {
			t.Fatalf("Blocked destinations = %v", blocked)
		}
	})
	t.Run("Should isolate tab guards and check protected ports before hook admission", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			socket := guardTransport{frames: make(chan desktoprelay.Envelope, 64)}
			started := make(chan string, 64)
			unblock := make(chan struct{})
			var stopped atomic.Int32
			check := browser.NavGuard{Origins: []string{"http://localhost:7777"}}
			cb := desktoprelay.Callbacks{
				Preflight: func(work context.Context, e *desktoprelay.Envelope) error {
					if e.RequestID == "late" {
						return context.DeadlineExceeded
					}
					return check.Check(work, browser.NavigationRequest{URL: e.URL}, nil)
				},
				Guard: func(work context.Context, e *desktoprelay.Envelope) error {
					if e.RequestID == "fast" {
						return nil
					}
					started <- e.TabID
					select {
					case <-work.Done():
						stopped.Add(1)
						return work.Err()
					case <-unblock:
						return nil
					}
				},
			}
			hub := new(desktoprelay.Hub)
			r, err := hub.Connect(ctx, "profile", "client", false, socket, cb, desktoprelay.Policy{Version: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := r.Close(); err != nil {
					t.Error(err)
				}
			}()
			<-socket.frames
			send := func(e desktoprelay.Envelope) {
				t.Helper()
				data, err := json.Marshal(e)
				if err != nil {
					t.Fatal(err)
				}
				if err := r.Handle(ctx, data); err != nil {
					t.Fatal(err)
				}
			}
			for i, tab := range []string{"a", "b", "c", "d", "e"} {
				if err := r.Register(
					desktoprelay.TabBinding{TabID: tab, Partition: "jar", ProductWCID: 1, DriverGen: 1},
					false,
				); err != nil {
					t.Fatal(err)
				}
				send(desktoprelay.Envelope{Type: "authorize_tab_req", TabID: tab, ProductWCID: 1})
				grant := <-socket.frames
				grant.Type, grant.GuestWCID = "attached", int64(i+10)
				send(grant)
			}
			guard := func(tab, id, url string) {
				send(
					desktoprelay.Envelope{
						Type:          "nav_guard_req",
						TabID:         tab,
						DriverGen:     1,
						RequestID:     id,
						PolicyVersion: 1,
						URL:           url,
					},
				)
			}
			const safe = "https://example.org"
			for i := range 9 {
				guard("a", fmt.Sprint(i), safe)
			}
			guard("b", "fast", safe)
			if f := <-socket.frames; f.RequestID != "fast" || f.Allow == nil || !*f.Allow {
				t.Fatal(f)
			}
			for _, id := range []string{"blocked", "late"} {
				guard("a", id, "blob:http://localhost:7777/test")
				if f := <-socket.frames; f.RequestID != id || f.Allow == nil || *f.Allow {
					t.Fatal(f)
				}
			}
			d, err := r.Driver("a")
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- d.Call(ctx, "", 0, "Page.getFrameTree", nil, nil) }()
			call := <-socket.frames
			call.Type = "cdp_reply"
			send(call)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			for _, tab := range []string{"b", "c", "d", "e"} {
				synctest.Wait()
				for i := range 8 {
					guard(tab, tab+fmt.Sprint(i), safe)
				}
			}
			synctest.Wait()
			if len(started) != 32 {
				t.Fatalf("Active hooks = %d", len(started))
			}
			counts := map[string]int{}
			for range 32 {
				counts[<-started]++
			}
			if counts["a"] != 8 || counts["e"] != 0 {
				t.Fatal(counts)
			}
			if err := r.SetPolicy(ctx, desktoprelay.Policy{Version: 2}); err != nil {
				t.Fatal(err)
			}
			<-socket.frames
			unblock <- struct{}{}
			if f := <-socket.frames; f.Allow == nil || *f.Allow || f.PolicyVersion != 2 {
				t.Fatal(f)
			}
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}
			if stopped.Load() != 31 {
				t.Fatalf("Canceled hooks = %d", stopped.Load())
			}
		})
	})
	t.Run("Should keep agent opens out of the connected desktop profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		op := browser.Actor{
			Kind: browser.ActorHuman, ID: "operator", ProfileID: "alpha", WorkspaceID: "ws", IsOperator: true,
		}
		agent := browser.Actor{
			Kind: browser.ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
			ProfileID: op.ProfileID, WorkspaceID: op.WorkspaceID,
		}
		global, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := global.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		db, err := workspacedb.Open(ctx, workspacedb.Options{
			HomeDir: t.TempDir(), WorkspaceID: op.WorkspaceID, WorkspaceRoot: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		desktop := &browserProfileDesktop{}
		desktop.sessions = make(map[string]*browserRelaySession)
		purges := browserPurges{db: global.DB()}
		conn := struct {
			io.ReadCloser
			io.Writer
		}{io.NopCloser(bytes.NewReader(nil)), io.Discard}
		if err := desktop.connect(ctx, &browserRelaySession{
			cfg: browser.DesktopConnection{
				ProfileID:   op.ProfileID,
				OperatorID:  op.ID,
				ClientID:    "desktop",
				ProductWCID: 17,
				Pending:     purges.Pending,
			},
			socket: &browserRelaySocket{conn: conn, done: make(chan struct{})},
		}); err != nil {
			t.Fatal(err)
		}
		m := browser.NewService(&browser.ServiceConfig{
			WorkspaceTabs: 2,
			Database:      func(context.Context, string) (*workspacedb.DB, error) { return db, nil },
			Runtime: browser.RuntimeConfig{
				Catalog: &globaldb.BrowserCatalog{DB: global.DB()},
				Purges:  purges,
				Desktop: desktop,
			},
			OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return loginTestPage{}, nil },
		})
		t.Cleanup(func() {
			if err := m.Shutdown(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		owner, err := m.Open(ctx, op, browser.OpenRequest{})
		if err != nil || owner.Runtime != browser.RuntimeDesktop {
			t.Fatalf("Operator runtime = %s, error = %v", owner.Runtime, err)
		}
		_, err = m.Open(ctx, agent, browser.OpenRequest{BrowserProfile: owner.BrowserProfile, Reveal: true})
		if e, ok := errors.AsType[*browser.Error](err); !ok || e.Code != browser.ErrorCodeDesktopUnavailable ||
			e.Cause != "background_unsupported" {
			t.Fatalf("Unexpected agent error: %v", err)
		}
		rows, err := db.ListBrowserTabs(ctx, op.ProfileID)
		if err != nil || len(rows) != 1 || rows[0].ID != owner.TabID {
			t.Fatalf("Stored tabs = %d, error = %v", len(rows), err)
		}
		tab, err := m.Open(ctx, agent, browser.OpenRequest{Reveal: true})
		if err != nil || tab.Runtime != browser.RuntimeHeadless || tab.BrowserProfile != "compozy_agents" ||
			desktop.opens != 1 {
			t.Fatalf("Agent tab = %+v, desktop opens = %d, error = %v", tab, desktop.opens, err)
		}
	})
	t.Run("Should queue distinct desktop clicks in order without delaying human input", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			attached := make(chan struct{})
			origin := &browserRelayBinding{tab: browser.DesktopTab{ID: "opener"}, generation: 1}
			other := &browserRelayBinding{generation: 2}
			s := &browserRelaySession{
				cfg:     browser.DesktopConnection{Capabilities: []string{relayPageOpen}},
				tabs:    map[relayPage]*browserRelayBinding{{"opener", 1}: origin, {"other", 2}: other},
				notices: make(chan struct{}, 1),
			}
			var accepted []bool
			var notices, opened []string
			var stopped bool
			origin.tab.Activity = func(_ context.Context, e browser.DesktopActivity) error {
				ok := e.StartOpen(func(work context.Context) error {
					opened = append(opened, e.GestureID)
					select {
					case <-attached:
						return nil
					case <-work.Done():
						stopped = true
						return work.Err()
					}
				})
				accepted = append(accepted, ok)
				return nil
			}
			other.tab.Notify = func(_ context.Context, kind string, _ bool, _ uint64, _ string) error {
				notices = append(notices, kind)
				return nil
			}
			finished := make(chan struct{})
			go func() { defer close(finished); s.handleNotices(ctx) }()
			click := func(id string) {
				s.notify(&desktoprelay.Envelope{
					Type:      relayPageOpen,
					TabID:     origin.tab.ID,
					DriverGen: origin.generation,
					Activity:  &desktoprelay.Activity{GestureID: id, Cause: "operator"},
				})
			}
			click("first")
			synctest.Wait()
			click("first")
			click("second")
			click("second")
			click("third")
			click("fourth")
			click("overflow")
			s.notify(&desktoprelay.Envelope{Type: "human_input", TabID: "other", DriverGen: 2})
			s.notify(&desktoprelay.Envelope{Type: "fence_drained", TabID: "other", DriverGen: 2})
			synctest.Wait()
			if !slices.Equal(accepted, []bool{true, false, true, false, true, true, false}) {
				t.Fatalf("Page open admissions = %v", accepted)
			}
			if !slices.Equal(opened, []string{"first"}) {
				t.Fatalf("Pages started before attachment = %v", opened)
			}
			if len(notices) != 2 || notices[0] != "human_input" || notices[1] != "fence_drained" {
				t.Fatalf("Notices before attachment = %v", notices)
			}
			attached <- struct{}{}
			synctest.Wait()
			cancel()
			<-finished
			if !stopped || !slices.Equal(opened, []string{"first", "second"}) {
				t.Fatalf("Pages started = %v, second open stopped = %t", opened, stopped)
			}
		})
	})
	t.Run("Should request the same window guest with or without negotiated capabilities", func(t *testing.T) {
		t.Parallel()
		b := &browserRelayBinding{
			tab:        browser.DesktopTab{ProfileID: "alpha", WorkspaceID: "ws", ID: "page", Incarnation: 5},
			generation: 5, attached: make(chan struct{}, 1),
		}
		s := &browserRelaySession{tabs: map[relayPage]*browserRelayBinding{{"page", 5}: b}}
		for _, caps := range [][]string{nil, {relayInputActivity, relayPageOpen}} {
			s.cfg.Capabilities = caps
			frame := s.openTab(b)
			if frame.Type != "open_tab" || frame.TabID != "page" || frame.WorkspaceID != "ws" ||
				frame.DriverGen != 5 || frame.Width != 0 || frame.Height != 0 {
				t.Fatalf("Unexpected guest request: %+v", frame)
			}
			s.notify(&desktoprelay.Envelope{Type: "attached", TabID: "page", DriverGen: 4})
			if len(b.attached) != 0 {
				t.Fatal("A retired guest completed the pending open.")
			}
			s.notify(&desktoprelay.Envelope{Type: "attached", TabID: "page", DriverGen: 5})
			select {
			case <-b.attached:
			default:
				t.Fatal("The current guest did not complete the pending open.")
			}
		}
	})
	t.Run("Should send scoped purges and bind the guest to the daemon partition", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		client, server := net.Pipe()
		if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		protected := make(chan bool, 1)
		desktop := &browserDesktop{
			sessions:     make(map[string]*browserRelaySession),
			appConnected: func(_ context.Context, encrypted bool) { protected <- encrypted },
		}
		var workers sync.WaitGroup
		defer func() {
			if err := errors.Join(client.Close(), desktop.Close()); err != nil {
				t.Error(err)
			}
			workers.Wait()
		}()
		var revision atomic.Int64
		revision.Store(1)
		cfg := browser.DesktopConnection{
			Policy: func(profile, workspace string) (int64, browser.NavigationHook) {
				version := revision.Load()
				if profile == "alpha" && workspace == "team" {
					return version, browser.NavigationHook{Required: version == 1, Timeout: 7 * time.Second}
				}
				return version, browser.NavigationHook{}
			},
			OperatorID: "operator", ClientID: "desktop", ProfileID: "alpha", ProductWCID: 17,
			Capabilities: []string{desktoprelay.CapabilityCookieEncryption, desktoprelay.CapabilityHookWorkspaces},
			Pending: func(context.Context) ([]browser.PartitionPurge, error) {
				return []browser.PartitionPurge{
					{ID: "p1", ProfileID: "alpha", Partition: "persist:pending"},
					{ID: "p2", ProfileID: "beta", Partition: "persist:private"},
				}, nil
			},
		}
		done := make(chan error, 1)
		workers.Go(func() { done <- desktop.Serve(ctx, cfg, server) })
		input := json.NewDecoder(client)
		output := json.NewEncoder(client)
		next := func(kind string) desktoprelay.Envelope {
			t.Helper()
			var e desktoprelay.Envelope
			if err := input.Decode(&e); err != nil {
				t.Fatal(err)
			}
			if e.Type != kind {
				t.Fatalf("Frame = %s, want %s", e.Type, kind)
			}
			return e
		}
		initial := next("nav_guard_policy")
		if initial.HookWorkspaces == nil || len(initial.HookWorkspaces) != 0 {
			t.Fatal(initial.HookWorkspaces)
		}
		if p := next("pending_partition_purges"); len(p.Purges) != 1 || p.Purges[0].ID != "p1" {
			t.Fatal("The relay sent a foreign purge.")
		}
		if !desktop.Connected("alpha", "operator") || !desktop.Connected("alpha", "desktop") ||
			desktop.Connected("beta", "desktop") {
			t.Fatal("The relay used the wrong profile.")
		}
		if !<-protected {
			t.Fatal("The daemon lost the cookie protection of the connected app.")
		}
		var closing atomic.Bool
		var writer atomic.Pointer[browser.ActorKind]
		writer.Store(new(browser.ActorAgent))
		tab := browser.DesktopTab{
			Incarnation: 101,
			ID:          "test",
			ProfileID:   "alpha",
			WorkspaceID: "team",
			Partition:   "persist:test",
			Writer:      func() browser.ActorKind { return *writer.Load() },
			Notify: func(_ context.Context, kind string, _ bool, _ uint64, _ string) error {
				if kind == "human_input" {
					if closing.Load() {
						return &browser.Error{Code: browser.ErrorCodeProfileRuntimeConflict}
					}
					return &browser.Error{Code: browser.ErrorCodeControlLost}
				}
				return nil
			},
		}
		type opened struct {
			driver browser.PageDriver
			err    error
		}
		result := make(chan opened, 1)
		workers.Go(func() { driver, err := desktop.Open(ctx, tab); result <- opened{driver, err} })
		strict := next("nav_guard_policy")
		if !slices.Equal(strict.HookWorkspaces, []string{"team"}) {
			t.Fatal(strict.HookWorkspaces)
		}
		if strict.Required == nil || !*strict.Required || strict.TimeoutMS != 8000 ||
			strict.PolicyVersion <= initial.PolicyVersion {
			t.Fatal("The relay did not apply the workspace policy before attachment.")
		}
		open := next("open_tab")
		if open.TabID != tab.ID || open.WorkspaceID != tab.WorkspaceID || open.ProductWCID != 17 ||
			open.DriverGen != tab.Incarnation || open.Width != 0 || open.Height != 0 {
			t.Fatal("The relay lost the product binding.")
		}
		open.Type = "authorize_tab_req"
		open.RequestID = "grant"
		if err := output.Encode(open); err != nil {
			t.Fatal(err)
		}
		grant := next("authorize_tab_res")
		if grant.WorkspaceID != tab.WorkspaceID {
			t.Fatal(grant.WorkspaceID)
		}
		if grant.AttachNonce == "" || grant.Partition != tab.Partition || grant.DriverGen != open.DriverGen {
			t.Fatal("The relay returned an invalid grant.")
		}
		grant.Type = "attached"
		grant.GuestWCID = 91
		if err := output.Encode(grant); err != nil {
			t.Fatal(err)
		}
		page := <-result
		if page.err != nil || page.driver.Runtime() != browser.RuntimeDesktop {
			t.Fatalf("Attach error = %v", page.err)
		}
		unmount := desktoprelay.Envelope{
			Type:      "detached",
			Reason:    "unmounted",
			TabID:     tab.ID,
			DriverGen: grant.DriverGen,
			GuestWCID: grant.GuestWCID,
		}
		if err := output.Encode(unmount); err != nil {
			t.Fatal(err)
		}
		pending := tab
		pending.ID = "pending"
		pending.Incarnation++
		attach, abort := context.WithCancel(ctx)
		defer abort()
		workers.Go(func() { driver, err := desktop.Open(attach, pending); result <- opened{driver, err} })
		second := next("open_tab")
		abort()
		release := next("release")
		if release.TabID != pending.ID || release.DriverGen != second.DriverGen {
			t.Fatalf("Released the wrong guest: %+v", release)
		}
		if canceled := <-result; !errors.Is(canceled.err, context.Canceled) {
			t.Fatalf("Canceled attach returned %v", canceled.err)
		}
		expiring, expire := context.WithCancelCause(ctx)
		defer expire(nil)
		unmounted := pending
		unmounted.Incarnation++
		workers.Go(func() {
			driver, err := desktop.Open(expiring, unmounted)
			result <- opened{driver, err}
		})
		third := next("open_tab")
		expire(browser.ErrDesktopAttachTimeout)
		if released := next("release"); released.DriverGen != third.DriverGen || released.TabID != unmounted.ID {
			t.Fatalf("Unexpected timeout release: %+v", released)
		}
		if expired := <-result; !errors.Is(expired.err, browser.ErrDesktopAttachTimeout) {
			t.Fatalf("Guest timeout returned %v", expired.err)
		}
		for _, stale := range []desktoprelay.Envelope{
			{Type: "cdp_event", TabID: pending.ID, DriverGen: second.DriverGen},
			{Type: "cdp_event", TabID: tab.ID, DriverGen: second.DriverGen},
			{Type: "attached", TabID: pending.ID, DriverGen: second.DriverGen, GuestWCID: 92},
		} {
			if err := output.Encode(stale); err != nil {
				t.Fatal(err)
			}
		}
		press := desktoprelay.Envelope{
			Type: "human_input", TabID: tab.ID, DriverGen: grant.DriverGen, GuestWCID: grant.GuestWCID,
			DesktopInputSeq: 1, Epoch: 2,
		}
		closing.Store(true)
		if err := output.Encode(press); err != nil {
			t.Fatal(err)
		}
		rejected := next("human_input_rejected")
		if rejected.TabID != tab.ID || rejected.DriverGen != grant.DriverGen ||
			rejected.DesktopInputSeq != press.DesktopInputSeq {
			t.Fatalf("Rejection during a close checkpoint = %+v", rejected)
		}
		// After rollback an agent claims the page before its first command.
		closing.Store(false)
		press.DesktopInputSeq++
		if err := output.Encode(press); err != nil {
			t.Fatal(err)
		}
		if turn := next("turn"); turn.TabID != tab.ID || turn.Active == nil || !*turn.Active || turn.Human {
			t.Fatalf("The rejected press did not restore the active agent: %+v", turn)
		}
		readTitle := func(epoch uint64, activate bool) {
			t.Helper()
			read := make(chan error, 1)
			workers.Go(func() {
				params := map[string]any{"expression": "document.title", "silent": true, "returnByValue": true}
				read <- page.driver.Call(ctx, "", 0, "Runtime.evaluate", params, nil)
			})
			if activate {
				if turn := next("turn"); turn.TabID != tab.ID || turn.Active == nil || !*turn.Active || turn.Human {
					t.Fatalf("The first read did not activate the agent before the snapshot: %+v", turn)
				}
			}
			call := next("cdp_call")
			if call.TabID != tab.ID || call.ExpectedEpoch != epoch || call.Method != "Runtime.evaluate" {
				t.Fatalf("Unfenced desktop page read: %+v", call)
			}
			call.Type = "cdp_reply"
			if err := output.Encode(call); err != nil {
				t.Fatal(err)
			}
			if err := <-read; err != nil {
				t.Fatal(err)
			}
		}
		readTitle(1, false)
		for _, step := range []struct {
			epoch  uint64
			writer browser.ActorKind
		}{{2, ""}, {3, browser.ActorHuman}, {4, browser.ActorAgent}} {
			writer.Store(&step.writer)
			agent, human := step.writer == browser.ActorAgent, step.writer == browser.ActorHuman
			fenced := make(chan error, 1)
			workers.Go(func() { fenced <- page.driver.FenceTakeover(ctx, step.epoch) })
			fence := next("fence_drain")
			if fence.TabID != tab.ID || fence.DriverGen != grant.DriverGen || fence.Epoch != step.epoch ||
				fence.Active == nil || *fence.Active != agent || fence.Human != human {
				t.Fatalf("The drain did not identify the next writer: %+v", fence)
			}
			fence.Type = "fence_drained"
			if err := output.Encode(fence); err != nil {
				t.Fatal(err)
			}
			if turn := next("turn"); turn.Active == nil || *turn.Active != agent || turn.Human != human {
				t.Fatalf("The renderer received a different writer: %+v", turn)
			}
			if err := <-fenced; err != nil {
				t.Fatal(err)
			}
			if step.writer == "" {
				press.DesktopInputSeq++
				press.Epoch = step.epoch + 1
				if err := output.Encode(press); err != nil {
					t.Fatal(err)
				}
				if reply := next("human_input_rejected"); reply.DesktopInputSeq != press.DesktopInputSeq {
					t.Fatalf("Rejected the wrong press after release: %+v", reply)
				}
				// Claim a free tab and take a snapshot without a click, navigation or other mutation.
				writer.Store(new(browser.ActorAgent))
				readTitle(step.epoch, true)
				readTitle(step.epoch, false)
			}
		}
		revision.Store(2)
		updated := make(chan error, 1)
		workers.Go(func() { updated <- desktop.RefreshPolicy(ctx) })
		relaxed := next("nav_guard_policy")
		if !slices.Equal(relaxed.HookWorkspaces, []string{"team"}) {
			t.Fatal(relaxed.HookWorkspaces)
		}
		if err := <-updated; err != nil {
			t.Fatal(err)
		}
		if relaxed.Required == nil || *relaxed.Required || relaxed.PolicyVersion <= strict.PolicyVersion {
			t.Fatal("The relay did not publish the new policy.")
		}
		if err := output.Encode(grant); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
			t.Fatalf("Replay error = %v", err)
		}
		if desktop.Connected("alpha", "desktop") {
			t.Fatal("The relay survived nonce replay.")
		}
	})
}

type browserSessionRegistry struct {
	Registry
	retained string
	child    store.SessionSubagent
}

func (r *browserSessionRegistry) SessionInstanceID(_ context.Context, id string) (string, error) {
	if id == r.retained {
		return "", nil
	}
	return "", store.ErrSessionNotFound
}

func (r *browserSessionRegistry) GetSubagentByChild(_ context.Context, id string) (store.SessionSubagent, error) {
	if r.child.ChildSessionID == nil || *r.child.ChildSessionID != id {
		return store.SessionSubagent{}, store.ErrSubagentNotFound
	}
	return r.child, nil
}

func TestBrowserSessionDirectory(t *testing.T) {
	t.Parallel()
	team := func(id, parent string, kind store.LineageKind) *session.Info {
		return &session.Info{ID: id, Name: id, ProfileID: "profile", WorkspaceID: "project",
			Lineage: &store.SessionLineage{ParentSessionID: parent, Kind: kind}}
	}
	infos := []*session.Info{
		team("root", "", store.LineageKindRoot),
		team("side", "root", store.LineageKindSide),
		team("recovery", "side", store.LineageKindRecovery),
		team("move", "recovery", store.LineageKindMove),
		team("fork", "root", store.LineageKindFork),
		team("continue", "root", store.LineageKindContinue),
		team("child", "fork", store.LineageKindSpawn),
		team("cross", "foreign", store.LineageKindProvenance),
		team("other", "different", store.LineageKindSpawn),
		team("cycle", "cycle", store.LineageKindSpawn),
		team("broken", "retained", store.LineageKindSpawn),
		{ID: "foreign", ProfileID: "profile", WorkspaceID: "other"},
		{ID: "different", ProfileID: "private", WorkspaceID: "project"},
		{ID: "user", ProfileID: "profile", State: session.StateStopped},
		{
			ID:        "user-child",
			ProfileID: "profile",
			Lineage: &store.SessionLineage{
				ParentSessionID: "user",
				Kind:            store.LineageKindSpawn,
				SpawnRole:       store.SubagentSpawnRole,
			},
		},
	}
	dir := browserSessionDirectory{
		&bootState{sessions: &fakeSessionManager{infos: infos}, registry: &browserSessionRegistry{
			retained: "retained",
			child:    store.SessionSubagent{ChildSessionID: new("user-child"), Status: store.SubagentStatusCompleted},
		}},
	}
	scope := browser.SessionScope{ProfileID: "profile", WorkspaceID: "project"}
	for id, want := range map[string]string{
		"root": "root", "side": "root", "recovery": "root", "move": "root", "fork": "fork", "continue": "continue",
		"child": "fork", "cross": "cross", "other": "other", "foreign": "", "different": "",
	} {
		t.Run("Should resolve the scoped home of "+id, func(t *testing.T) {
			t.Parallel()
			got, err := dir.Home(t.Context(), scope, id)
			if err != nil || got.ID != want || got.Name != want {
				t.Fatalf("Home(%s) = %+v, %v, want %s", id, got, err, want)
			}
		})
	}
	t.Run("Should give terminals the same home and refuse a session of another scope", func(t *testing.T) {
		t.Parallel()
		homeOf := terminalSessionHome(dir.state)
		for id, want := range map[string]string{
			"root": "root", "side": "root", "move": "root", "fork": "fork", "child": "fork",
		} {
			if got, err := homeOf(t.Context(), scope.WorkspaceID, scope.ProfileID, id); err != nil || got != want {
				t.Fatalf("terminal home(%s) = %q, %v, want %q", id, got, err, want)
			}
		}
		for _, id := range []string{"foreign", "different", "missing"} {
			got, err := homeOf(t.Context(), scope.WorkspaceID, scope.ProfileID, id)
			if got != "" || !errors.Is(err, terminalpkg.ErrSessionScope) {
				t.Fatalf("terminal home(%s) = %q, %v, want ErrSessionScope", id, got, err)
			}
		}
		// A broken lineage is not a scope error: the terminal opens and keeps the last known parent.
		for _, id := range []string{"cycle", "broken"} {
			got, err := homeOf(t.Context(), scope.WorkspaceID, scope.ProfileID, id)
			if got != id || err == nil || errors.Is(err, terminalpkg.ErrSessionScope) {
				t.Fatalf("terminal home(%s) = %q, %v, want %q with a read error", id, got, err, id)
			}
		}
	})
	t.Run("Should map User sessions and describe only their known facts", func(t *testing.T) {
		t.Parallel()
		user := browser.SessionScope{ProfileID: "profile", WorkspaceID: "@user"}
		home, err := dir.Home(t.Context(), user, "user-child")
		if err != nil || home.ID != "user" || !home.Finished {
			t.Fatalf("User home = %+v, %v", home, err)
		}
		facts, err := dir.Describe(t.Context(), user, []string{"user", "user-child", "root", "missing", "user"})
		if moved, ok := facts["root"]; err != nil || len(facts) != 3 || !ok || moved != (browser.SessionFact{}) ||
			!facts["user-child"].Finished || facts["user"] != home {
			t.Fatalf("User facts = %+v, %v", facts, err)
		}
	})
	t.Run("Should close only the old view when a session changes scope", func(t *testing.T) {
		t.Parallel()
		closed := browserSessionClosed(t.Context(), dir, scope)
		for _, id := range []string{"foreign", "different"} {
			if removed, err := closed(id); err != nil || !removed {
				t.Fatalf("closed(%q) = %v, %v", id, removed, err)
			}
			facts, err := dir.Describe(t.Context(), scope, []string{id})
			if got, ok := facts[id]; err != nil || !ok || got.ID != "" {
				t.Fatalf("moved session = %+v, %v", facts, err)
			}
		}
	})
	t.Run("Should show only the requested creator names in the current scope", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		state := &bootState{registry: openDaemonTestGlobalDB(t)}
		if err := (&Daemon{now: time.Now}).bootAppTokens(ctx, state); err != nil {
			t.Fatal(err)
		}
		issued, err := state.deps.AppTokens.CreateAppToken(ctx, "Local app", nil)
		if err != nil {
			t.Fatal(err)
		}
		key := "app:" + issued.Token.ID
		state.registry = &browserRunRegistry{run: looppkg.Run{ID: "run", ProfileID: "owner", LoopName: "Audit"}}
		directory := browserSessionDirectory{state}
		keys := []string{key, "app:missing", "extension:helper", "loop:run", "loop:missing"}
		names, err := directory.CreatorLabels(ctx, browserSessionScope("owner", ""), keys)
		if err != nil || len(names) != 3 || names[key] != "Local app" || names["extension:helper"] != "helper" ||
			names["loop:run"] != "Audit" {
			t.Fatalf("creator labels = %+v, %v", names, err)
		}
		names, err = directory.CreatorLabels(ctx, browserSessionScope("foreign", ""), keys)
		if err != nil || names["loop:run"] != "" {
			t.Fatalf("foreign run label = %+v, %v", names, err)
		}
	})
	t.Run("Should distinguish deletion from incomplete or cyclic lineage", func(t *testing.T) {
		t.Parallel()
		if _, err := dir.Home(t.Context(), scope, "missing"); !errors.Is(err, browser.ErrSessionUnknown) {
			t.Fatalf("Missing session = %v", err)
		}
		for _, id := range []string{"cycle", "retained", "broken"} {
			if _, err := dir.Home(t.Context(), scope, id); err == nil || errors.Is(err, browser.ErrSessionUnknown) {
				t.Fatalf("Home(%s) = %v", id, err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := dir.Describe(ctx, scope, []string{"root"}); !errors.Is(err, context.Canceled) {
			t.Fatalf("Canceled lookup = %v", err)
		}
	})
}

// The daemon must resolve current ancestry before it can migrate saved windows.
func TestBrowserRemoteSubagent(t *testing.T) {
	t.Parallel()
	f := newDaemonWindowManagerFixture(t)
	ctx := t.Context()
	ws := f.workspace.ID
	const profile = testWindowManagerProfileID
	root := &session.Info{
		ID:          "target",
		ProfileID:   profile,
		WorkspaceID: ws,
		State:       session.StateActive,
		StartedBy:   store.SessionStartedBy{Kind: "computer", ComputerID: "source", SessionID: "sender"},
		Lineage: &store.SessionLineage{
			Kind:          store.LineageKindSpawn,
			SpawnRole:     store.SubagentSpawnRole,
			SpawnDepth:    1,
			RootSessionID: "target",
		},
	}
	child := &session.Info{
		ID:          "child",
		ProfileID:   profile,
		WorkspaceID: ws,
		State:       session.StateActive,
		Lineage: &store.SessionLineage{
			Kind:            store.LineageKindSpawn,
			SpawnDepth:      2,
			RootSessionID:   root.ID,
			ParentSessionID: root.ID,
		},
	}
	state := &bootState{
		logger:            discardLogger(),
		workspaceResolver: f.resolver,
		registry:          f.database,
		sessions:          &fakeSessionManager{infos: []*session.Info{root, child}},
	}
	at := store.FormatTimestamp(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	journal := store.TargetDelegation{
		SourceComputerID: "source",
		DelegationID:     "delegation",
		SessionID:        root.ID,
		WorkspaceID:      ws,
		Phase:            "running",
		CreatedAt:        at,
		UpdatedAt:        at,
		LastSeenAt:       at,
	}
	if err := f.database.InsertTargetDelegation(ctx, &journal); err != nil {
		t.Fatal(err)
	}
	pool, err := newTerminalDatabasePool(f.homePaths.HomeDir, state)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	state.browser = newBrowserSessionRuntime(state, pool)
	t.Cleanup(func() {
		if err := state.browser.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	dir := browserSessionDirectory{state}
	scope := browserSessionScope(profile, ws)
	for _, id := range []string{root.ID, child.ID} {
		home, err := dir.Home(ctx, scope, id)
		if err != nil || home.ID != root.ID || home.Finished {
			t.Fatalf("active home = %#v, %v", home, err)
		}
		actor := browser.Actor{
			Kind:          browser.ActorAgent,
			ID:            id,
			WorkspaceID:   ws,
			ProfileID:     profile,
			RunID:         "run",
			RunGeneration: 1,
		}
		tab, err := state.browser.Open(ctx, actor, browser.OpenRequest{})
		if err != nil || tab.HomeSessionID != root.ID {
			t.Fatalf("open = %#v, %v", tab, err)
		}
		page, err := state.browser.List(ctx, actor, browser.ListRequest{SessionID: &id})
		if err != nil || len(page.Tabs) != 1 || page.Tabs[0].TabID != tab.TabID {
			t.Fatalf("list = %#v, %v", page, err)
		}
		if err := state.browser.Close(ctx, actor, tab.TabID); err != nil {
			t.Fatal(err)
		}
	}
	settled := journal
	settled.Phase = "settled"
	if err := f.database.SaveTargetDelegation(ctx, &journal, &settled); err != nil {
		t.Fatal(err)
	}
	facts, err := dir.Describe(ctx, scope, []string{root.ID})
	if err != nil || !facts[root.ID].Finished {
		t.Fatalf("settled = %#v, %v", facts, err)
	}
	child.Lineage.SpawnRole = store.SubagentSpawnRole
	if _, err := dir.Describe(ctx, scope, []string{child.ID}); !errors.Is(err, store.ErrSubagentNotFound) {
		t.Fatal(err)
	}
}

func TestBrowserSessionBoot(t *testing.T) {
	t.Parallel()
	f := newDaemonWindowManagerFixture(t)
	ctx := t.Context()
	const profile = testWindowManagerProfileID
	ws := f.workspace.ID
	parent := &session.Info{ID: "parent", ProfileID: profile, WorkspaceID: ws}
	child := &session.Info{ID: "child", ProfileID: profile, WorkspaceID: ws,
		Lineage: &store.SessionLineage{Kind: store.LineageKindSpawn, ParentSessionID: parent.ID}}
	leaf := &session.Info{ID: "leaf", ProfileID: profile, WorkspaceID: ws,
		Lineage: &store.SessionLineage{Kind: store.LineageKindSpawn, ParentSessionID: child.ID}}
	state := &bootState{logger: discardLogger(), workspaceResolver: f.resolver, registry: &browserSessionRegistry{},
		sessions: &fakeSessionManager{infos: []*session.Info{parent, child, leaf}}}
	state.windowManagers = f.registry
	pool, err := newTerminalDatabasePool(f.homePaths.HomeDir, state)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	db, err := pool.Open(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	d := &Daemon{homePaths: f.homePaths}
	shutdown := func() {
		t.Helper()
		if state.browser != nil {
			err := state.browser.Shutdown(context.Background())
			state.browser = nil
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(shutdown)
	boot := func() {
		t.Helper()
		shutdown()
		state.browser = newBrowserSessionRuntime(state, pool)
		d.reconcileBrowserProfile(ctx, state, profile, []string{ws})
	}
	save := func(id, owner, home string, position int64) {
		t.Helper()
		row := workspacedb.BrowserTab{ID: id, ProfileID: profile, BrowserProfile: "default", CreatorKind: "agent",
			CreatorID: owner, OwnerSessionID: owner, Position: position, LastURL: "https://example.org/",
			ViewportJSON: "{}", TaintedSecretRefsJSON: "[]"}
		if home != "" {
			row.HomeSessionID = sql.NullString{String: home, Valid: true}
			row.AnchorSessionID = owner
		}
		if err := db.SaveBrowserTab(ctx, row, true); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id string) workspacedb.BrowserTab {
		t.Helper()
		row, err := db.GetBrowserTab(ctx, profile, id)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	save("brw_first", leaf.ID, "", 0)
	save("brw_moved", leaf.ID, "deleted", 3)
	save("brw_lost", "unknown", "", 0)
	save("brw_last", parent.ID, parent.ID, 14)
	save("brw_early", parent.ID, parent.ID, 2)
	save("brw_closed", leaf.ID, "deleted", 4)
	if _, err := db.CloseBrowserTabLife(ctx, profile, "brw_closed", 0, string(browser.CloseByUser)); err != nil {
		t.Fatal(err)
	}
	snap := daemonWindowManagerSnapshot(windowmanager.WorkspaceID(ws), 1, "Primary")
	tab := daemonTestTab("browser")
	snap.Desktops[0].Tabs = append(snap.Desktops[0].Tabs, tab)
	snap.Desktops[0].ActiveTabID = tab.ID
	snap.Windows["browser"] = windowmanager.Window{ID: "browser", App: windowmanager.BrowserAppID,
		DesktopID: snap.Desktops[0].ID, TabID: tab.ID,
		Route: windowmanager.RouteIntent{Pathname: "/browser/brw_moved", Search: windowmanager.RouteSearch{}}}
	other := daemonTestTab("second")
	snap.Desktops[0].Tabs = append(snap.Desktops[0].Tabs, other)
	snap.Windows["second"] = windowmanager.Window{ID: "second", App: windowmanager.BrowserAppID,
		DesktopID: snap.Desktops[0].ID, TabID: other.ID,
		Route: windowmanager.RouteIntent{Pathname: "/browser/brw_early", Search: windowmanager.RouteSearch{}}}
	if err := f.repository.Commit(ctx, daemonWindowManagerCommit(snap, 0)); err != nil {
		t.Fatal(err)
	}
	read := func(key string) clientstate.Entry {
		t.Helper()
		entry, err := f.engine.Get(ctx, clientstate.WorkspaceID(ws), windowManagerStateDomain, key)
		if err != nil {
			t.Fatal(err)
		}
		return entry
	}
	before := read(statekeys.Snapshot(profile))
	// The previous home is still present on disk. A failed read of its
	// anchor cannot make that home authoritative for the layout migration.
	sessions := state.sessions
	state.sessions = &fakeSessionManager{infos: []*session.Info{parent, child}}
	state.registry = &browserSessionRegistry{retained: leaf.ID}
	stale := get("brw_moved")
	state.browser = newBrowserSessionRuntime(state, pool)
	index, err := d.indexBrowserWorkspace(ctx, state, browserSessionScope(profile, ws))
	if err != nil || index == nil {
		t.Fatalf("partial workspace index = %+v, %v", index, err)
	}
	lookup := &browserLayoutLookup{
		ctx:     ctx,
		profile: profile,
		indexes: map[string]*browserLayoutIndex{ws: index},
	}
	if _, known := lookup.LookupBrowserHome(ws, "", "brw_moved", ""); known {
		t.Fatal("the stale home entered the layout index")
	}
	if home, known := lookup.LookupBrowserHome(ws, "", "brw_early", ""); !known ||
		!home.Restorable || home.SessionID != parent.ID {
		t.Fatalf("unrelated home = %+v, known = %t", home, known)
	}
	if err := f.repository.migrateBrowserLayout(
		ctx,
		snap.WorkspaceID,
		lookup,
	); !errors.Is(
		err,
		windowmanager.ErrBrowserLayoutDeferred,
	) {
		t.Fatalf("unresolved layout = %v", err)
	}
	boot()
	if stale != get("brw_moved") || read(statekeys.Snapshot(profile)).Rev != before.Rev {
		t.Fatal("a failed session read changed the tab or the saved layout")
	}
	state.sessions = sessions
	state.registry = &browserSessionRegistry{}
	for _, key := range []string{statekeys.BrowserLayout(profile), statekeys.BrowserLayoutBackup(profile)} {
		if _, err := f.engine.Get(
			ctx,
			clientstate.WorkspaceID(ws),
			windowManagerStateDomain,
			key,
		); !errors.Is(
			err,
			clientstate.ErrNotFound,
		) {
			t.Fatalf("deferred migration wrote %q: %v", key, err)
		}
	}
	boot()
	first := get("brw_first")
	if !first.HomeSessionID.Valid || first.HomeSessionID.String != parent.ID || first.AnchorSessionID != leaf.ID ||
		first.Position == 0 {
		t.Fatalf("legacy tab = %+v", first)
	}
	if lost := get("brw_lost"); !lost.HomeSessionID.Valid || lost.HomeSessionID.String != "" || lost.Closed {
		t.Fatalf("lost owner = %+v", lost)
	}
	if moved := get("brw_moved"); moved.Closed || moved.HomeSessionID.String != parent.ID {
		t.Fatalf("reparented tab = %+v", moved)
	}
	if get("brw_last").Position != 14 || get("brw_early").Position != 2 {
		t.Fatal("boot changed the saved order")
	}
	if backup := read(statekeys.BrowserLayoutBackup(profile)); !bytes.Equal(before.Value, backup.Value) {
		t.Fatal("layout backup differs from the original snapshot")
	}
	after := read(statekeys.Snapshot(profile))
	got, err := f.repository.Load(ctx, snap.WorkspaceID)
	_, duplicate := got.Windows["second"]
	if err != nil || duplicate || string(got.Windows["browser"].Route.Search["session"]) != `"parent"` {
		t.Fatalf("migrated routes = %+v, %v", got.Windows, err)
	}
	op := browser.Actor{Kind: browser.ActorHuman, ID: "operator", IsOperator: true, WorkspaceID: ws, ProfileID: profile}
	// A drag changes the stored positions. A restart must preserve both rows.
	front := ""
	if _, err := state.browser.UpdateTab(
		ctx,
		op,
		"brw_last",
		browser.UpdateTabRequest{AfterTabID: &front},
	); err != nil {
		t.Fatal(err)
	}
	last, early := get("brw_last"), get("brw_early")
	if last.Position >= early.Position {
		t.Fatalf("dragged order = %d, %d", last.Position, early.Position)
	}
	boot()
	if last != get("brw_last") || early != get("brw_early") {
		t.Fatal("restart changed the order after a drag")
	}
	if first != get("brw_first") || read(statekeys.Snapshot(profile)).Rev != after.Rev {
		t.Fatal("second boot rewrote the tab or layout")
	}
	if err := state.browser.Sweep(ctx, time.Now().Add(31*time.Minute)); err != nil {
		t.Fatal(err)
	}
	wantStrip := func(ids ...string) {
		t.Helper()
		page, err := state.browser.List(ctx, op, browser.ListRequest{SessionID: &parent.ID})
		if err != nil || page.Total != len(ids) || page.Awake != 0 {
			t.Fatalf("restored strip = %+v, %v", page, err)
		}
		listed := make(map[string]bool)
		for i := range page.Tabs {
			v := &page.Tabs[i]
			listed[v.TabID] = v.State == "dormant" && v.HomeSessionID == parent.ID
		}
		for _, id := range ids {
			if !listed[id] {
				t.Fatalf("missing dormant tab %s in %+v", id, page)
			}
		}
	}
	wantStrip("brw_first", "brw_moved", "brw_early", "brw_last")
	actor := browser.Actor{
		Kind:          browser.ActorAgent,
		ID:            leaf.ID,
		ProfileID:     profile,
		WorkspaceID:   ws,
		RunID:         "run",
		RunGeneration: 1,
	}
	live, err := state.browser.Open(ctx, actor, browser.OpenRequest{})
	if err != nil || live.HomeSessionID != parent.ID {
		t.Fatalf("live tab = %+v, %v", live, err)
	}
	fences := 0
	q := browserSessionChanges{wake: make(chan struct{}, 1), fence: func(browser.SessionScope) { fences++ }}
	ev := session.CatalogEvent{
		Kind:         session.CatalogEventUpserted,
		SessionID:    child.ID,
		ProfileID:    profile,
		WorkspaceID:  ws,
		ActivityOnly: true,
	}
	q.observe(ev)
	ev.ActivityOnly = false
	ev.NameChanged = true
	q.observe(ev)
	ev.NameChanged = false
	q.observe(ev)
	ev.Kind = session.CatalogEventDeleted
	ev.SessionID = "deleted"
	q.observe(ev)
	if fences != 2 || len(q.pending) != 1 {
		t.Fatalf("pending fences = %d, batches = %d", fences, len(q.pending))
	}
	child.Lineage = nil
	if err := q.drain(ctx, state.browser); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"brw_first", "brw_moved", "brw_closed", live.TabID} {
		if row := get(id); row.HomeSessionID.String != child.ID || row.Closed != (id == "brw_closed") {
			t.Fatalf("unlinked tab = %+v", row)
		}
	}
	if view, err := state.browser.Get(
		ctx,
		actor,
		live.TabID,
	); err != nil || view.HomeSessionID != child.ID ||
		view.Life != live.Life {
		t.Fatalf("unlinked live page = %+v, %v", view, err)
	}
	child.Lineage = &store.SessionLineage{Kind: store.LineageKindSpawn, ParentSessionID: parent.ID}
	if err := state.browser.SessionChanged(ctx, browserSessionScope(profile, ws), child.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"brw_first", "brw_moved", "brw_closed", live.TabID} {
		if row := get(id); row.HomeSessionID.String != parent.ID || row.Closed != (id == "brw_closed") {
			t.Fatalf("reparented tab = %+v", row)
		}
	}

	if view, err := state.browser.Get(
		ctx,
		actor,
		live.TabID,
	); err != nil || view.HomeSessionID != parent.ID ||
		view.Life != live.Life {
		t.Fatalf("reparented live page = %+v, %v", view, err)
	}
	if err := state.browser.TurnSettled(ctx, actor); err != nil {
		t.Fatal(err)
	}
	leaf.Lineage.SpawnRole = store.SubagentSpawnRole
	settled := store.SessionSubagent{ChildSessionID: &leaf.ID, Status: store.SubagentStatusCompleted}
	state.registry = &browserSessionRegistry{child: settled}
	dispatch := func() {
		t.Helper()
		if err := (subagentSettledBridge{state: state}).DispatchSubagentSettled(ctx, &settled); err != nil {
			t.Fatal(err)
		}
		drainBrowserSessionChange(t, state.browser)
	}
	dispatch()
	leaf.Prompting = true
	if err := state.browser.Sweep(ctx, time.Now().Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	awake, err := state.browser.List(ctx, op, browser.ListRequest{SessionID: &parent.ID, State: "awake"})
	if err != nil || len(awake.Tabs) != 1 || awake.Tabs[0].TabID != live.TabID {
		t.Fatalf("new work did not cancel sleep: %+v, %v", awake, err)
	}
	leaf.Prompting = false
	dispatch()
	if err := state.browser.Sweep(ctx, time.Now().Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	wantStrip("brw_first", "brw_moved", "brw_early", "brw_last", live.TabID)

	// The daemon stopped after the session archive committed, before the
	// Browser observer could shelve the pages.
	shutdown()
	archived := time.Now()
	parent.ArchivedAt = &archived
	parent.State = session.StateStopped
	boot()
	for _, id := range []string{"brw_first", "brw_moved", "brw_early", "brw_last", live.TabID} {
		if row := get(id); !row.ShelvedAt.Valid || row.Closed {
			t.Fatalf("archive repair = %+v", row)
		}
	}
	visible, err := state.browser.List(ctx, op, browser.ListRequest{})
	if err != nil || len(visible.Tabs) != 1 || visible.Tabs[0].TabID != "brw_lost" {
		t.Fatalf("shelved strip leaked into the workspace: %+v, %v", visible, err)
	}
	shutdown()
	parent.ArchivedAt = nil
	boot()
	wantStrip("brw_first", "brw_moved", "brw_early", "brw_last", live.TabID)
	if row := get(live.TabID); row.ShelvedAt.Valid || row.Life != live.Life {
		t.Fatalf("restored live tab = %+v", row)
	}
	leaf.Lineage.SpawnRole = ""
	state.registry = &browserSessionRegistry{retained: "unreadable"}
	save("brw_bad", "unreadable", "", 0)
	bad := get("brw_bad")
	boot()
	page, err := state.browser.List(ctx, op, browser.ListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for i := range page.Tabs {
		v := &page.Tabs[i]
		if v.TabID == "brw_first" && v.HomeSessionID == parent.ID {
			found = true
		}
	}
	if !found || bad != get("brw_bad") {
		t.Fatalf("partial recovery = %+v, unresolved row = %+v", page, get("brw_bad"))
	}
}

func drainBrowserSessionChange(t *testing.T, runtime *browserRuntime) {
	t.Helper()
	select {
	case <-runtime.changes.wake:
	default:
		t.Fatal("no Browser session event")
	}
	if err := runtime.changes.drain(t.Context(), runtime); err != nil {
		t.Fatal(err)
	}
}

func newBrowserSessionRuntime(state *bootState, pool *workspacedb.Pool) *browserRuntime {
	mgr := browser.NewService(&browser.ServiceConfig{
		Database:    pool.Open,
		IdleTimeout: 30 * time.Minute,
		Sessions:    browserSessionDirectory{state},
		OpenPage:    func(context.Context, headless.Profile) (browser.PageDriver, error) { return loginTestPage{}, nil },
	})
	return &browserRuntime{Manager: mgr, db: pool,
		changes: browserSessionChanges{wake: make(chan struct{}, 1), fence: mgr.FenceSessionOpens}}
}

type browserTestNotifier struct{ browserLifecycleObserver }

func (browserTestNotifier) OnAgentEvent(context.Context, string, any) {}

func TestBrowserSessionEvents(t *testing.T) {
	t.Parallel()
	f := newDaemonWindowManagerFixture(t)
	ctx := t.Context()
	ws := f.workspace.ID
	state := &bootState{registry: f.database, workspaceResolver: f.resolver, logger: discardLogger()}
	pool, err := newTerminalDatabasePool(f.homePaths.HomeDir, state)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	state.browser = newBrowserSessionRuntime(state, pool)
	t.Cleanup(func() {
		if err := state.browser.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	cfg := compozyconfig.DefaultWithHome(f.homePaths)
	cfg.Providers[acpmock.ProviderName] = acpmock.ProviderConfig("mock")
	resolver, err := workspacepkg.NewResolver(f.database, workspacepkg.WithHomePaths(f.homePaths),
		workspacepkg.WithProfileConfigLoader(func(string, string) (compozyconfig.Config, error) { return cfg, nil }))
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := session.NewManager(
		session.WithHomePaths(f.homePaths),
		session.WithLogger(state.logger),
		session.WithSessionCatalog(f.database),
		session.WithWorkspaceResolver(resolver),
		session.WithDriver(new(projectionFixtureDriver)),
		session.WithAgentResolver(projectionFixtureAgents{root: f.homePaths.AgentsDir}),
		session.WithNotifier(browserTestNotifier{browserLifecycleObserver{controls: state.browser.Manager}}),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sessions.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	state.sessions = sessions
	sessions.SetMCPAuthorityResolver(sessionMCPAuthorityStub{})
	if err := os.MkdirAll(filepath.Join(f.homePaths.AgentsDir, "coder"), 0o700); err != nil {
		t.Fatal(err)
	}
	managed, err := sessions.Create(ctx, &session.CreateOpts{AgentName: "coder", Workspace: ws})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, active := sessions.Get(managed.ID); active {
			if err := sessions.Stop(context.Background(), managed.ID); err != nil {
				t.Error(err)
			}
		}
	})
	(&Daemon{}).reconcileBrowserTabs(ctx, state)
	var deleted atomic.Bool
	sessions.SetExtensionSessionCatalogObserver(func(e session.CatalogEvent) {
		if e.Kind == session.CatalogEventDeleted && e.SessionID == managed.ID {
			deleted.Store(true)
		}
	})
	profile := managed.Info().ProfileID
	events, cancel, err := sessions.SubscribeSessionCatalogEvents(ctx, session.CatalogScope{
		ReadScope: store.ReadScope{ProfileID: profile}, WorkspaceID: ws,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	sessions.PublishSessionCatalogChanged(ctx, managed.ID)
	select {
	case event := <-events:
		if event.SessionID != managed.ID || event.ActivityOnly {
			t.Fatalf("unexpected public catalog event = %+v", event)
		}
	default:
		t.Fatal("the public catalog missed a projection change")
	}
	select {
	case <-state.browser.changes.wake:
		t.Fatal("a projection change triggered Browser reconciliation")
	default:
	}
	agent := browser.Actor{Kind: browser.ActorAgent, ID: managed.ID, WorkspaceID: ws,
		ProfileID: profile, RunID: "run", RunGeneration: 1}
	tab, err := state.browser.Open(ctx, agent, browser.OpenRequest{})
	if err != nil || tab.HomeSessionID != managed.ID {
		t.Fatalf("session tab = %+v, %v", tab, err)
	}
	db, err := pool.Open(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	op := browser.Actor{Kind: browser.ActorHuman, ID: "operator", IsOperator: true, ProfileID: profile, WorkspaceID: ws}
	wantDormant := func() {
		t.Helper()
		page, err := state.browser.List(ctx, op, browser.ListRequest{})
		if err != nil || len(page.Tabs) != 1 || page.Tabs[0].State != "dormant" ||
			page.Tabs[0].TabID != tab.TabID || page.Tabs[0].Life != tab.Life {
			t.Fatalf("expected the same dormant tab, got %+v, %v", page, err)
		}
	}
	if err := sessions.Stop(ctx, managed.ID); err != nil {
		t.Fatal(err)
	}
	if err := state.browser.Sweep(ctx, time.Now().Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	wantDormant()
	if _, err := sessions.Archive(ctx, ws, managed.ID); err != nil {
		t.Fatal(err)
	}
	drainBrowserSessionChange(t, state.browser)
	if row, err := db.GetBrowserTab(ctx, profile, tab.TabID); err != nil || !row.ShelvedAt.Valid || row.Closed {
		t.Fatalf("archive = %+v, %v", row, err)
	}
	if page, err := state.browser.List(ctx, op, browser.ListRequest{}); err != nil || page.Total != 0 {
		t.Fatalf("shelved pages are still visible: %+v, %v", page, err)
	}
	if _, err := sessions.Unarchive(ctx, ws, managed.ID); err != nil {
		t.Fatal(err)
	}
	drainBrowserSessionChange(t, state.browser)
	wantDormant()
	if _, err := sessions.Rename(ctx, ws, managed.ID, "Release notes"); err != nil {
		t.Fatal(err)
	}
	drainBrowserSessionChange(t, state.browser)
	page, err := state.browser.List(ctx, op, browser.ListRequest{})
	if err != nil || len(page.Tabs) != 1 || page.Tabs[0].Group.Label != "Release notes" ||
		page.Tabs[0].State != "dormant" || page.Tabs[0].Life != tab.Life {
		t.Fatalf("renamed session must keep its dormant tab and update the group label: %+v, %v", page, err)
	}
	if err := sessions.Delete(ctx, managed.ID); err != nil {
		t.Fatal(err)
	}
	drainBrowserSessionChange(t, state.browser)
	if !deleted.Load() {
		t.Fatal("the extension observer missed the deletion")
	}
	if row, err := db.GetBrowserTab(ctx, profile, tab.TabID); err != nil || !row.Closed ||
		row.CloseReason != string(browser.CloseSessionDeleted) {
		t.Fatalf("delete = %+v, %v", row, err)
	}
}
