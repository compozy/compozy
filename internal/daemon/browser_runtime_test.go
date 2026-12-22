package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/vault"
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
		payload := browserPayload(browser.NavigationRequest{Actor: actor, TabID: "tab"}, false)
		if payload.Timestamp.IsZero() || payload.SessionID != actor.ID || payload.ProfileID != actor.ProfileID ||
			payload.WorkspaceID != actor.WorkspaceID || payload.TabID != "tab" {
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
		next.Browser.CookieImportEnabled = true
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
		if got := state.browserConfig(); got.JournalRetentionDays != 7 || !got.CookieImportEnabled {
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

func TestBrowserDesktopTransport(t *testing.T) {
	t.Parallel()
	t.Run("Should process human input while a desktop popup waits for attachment", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			popup := &browserRelayBinding{generation: 1, attached: make(chan error)}
			origin := &browserRelayBinding{generation: 1}
			other := &browserRelayBinding{generation: 2}
			s := &browserRelaySession{
				cfg:     browser.DesktopConnection{Capabilities: []string{relayPageOpen}},
				tabs:    map[relayPage]*browserRelayBinding{{"opener", 1}: origin, {"other", 2}: other},
				notices: make(chan struct{}, 1),
			}
			var accepted []bool
			var notices []string
			var stopped bool
			origin.tab.Activity = func(_ context.Context, e browser.DesktopActivity) error {
				ok := e.StartOpen(func(work context.Context) error {
					select {
					case err := <-popup.attached:
						return err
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
			open := desktoprelay.Envelope{
				Type:      relayPageOpen,
				TabID:     "opener",
				DriverGen: 1,
				Activity:  &desktoprelay.Activity{},
			}
			s.notify(open)
			synctest.Wait()
			s.notify(open)
			s.notify(desktoprelay.Envelope{Type: "human_input", TabID: "other", DriverGen: 2})
			s.notify(desktoprelay.Envelope{Type: "fence_drained", TabID: "other", DriverGen: 2})
			synctest.Wait()
			if len(accepted) != 2 || !accepted[0] || accepted[1] {
				t.Fatalf("Page open admissions = %v", accepted)
			}
			if len(notices) != 2 || notices[0] != "human_input" || notices[1] != "fence_drained" {
				t.Fatalf("Notices before attachment = %v", notices)
			}
			cancel()
			<-finished
			if !stopped {
				t.Fatal("The relay did not join the pending page open.")
			}
		})
	})
	t.Run("Should honor only a negotiated failure for the pending guest", func(t *testing.T) {
		t.Parallel()
		b := &browserRelayBinding{attached: make(chan error, 1)}
		s := &browserRelaySession{tabs: map[relayPage]*browserRelayBinding{{"tab", 9}: b}}
		failed := desktoprelay.Envelope{
			Type:      "open_tab_failed",
			Activity:  &desktoprelay.Activity{Cause: "app_minimized"},
			TabID:     "tab",
			DriverGen: 9,
		}
		s.notify(failed)
		s.cfg.Capabilities = []string{"background_guest"}
		failed.DriverGen = 8
		s.notify(failed)
		if len(b.attached) != 0 {
			t.Fatal("An old app or retired guest canceled the pending open.")
		}
		failed.DriverGen = 9
		s.notify(failed)
		select {
		case err := <-b.attached:
			detail, ok := errors.AsType[*browser.Error](err)
			if !ok || detail.Code != browser.ErrorCodeDesktopUnavailable || detail.Cause != "app_minimized" {
				t.Fatalf("Attachment error = %v", err)
			}
		default:
			t.Fatal("The pending open did not receive the failure.")
		}
	})
	t.Run("Should refuse agent opens on an old app and preserve the old operator frame", func(t *testing.T) {
		t.Parallel()
		s := &browserRelaySession{tabs: make(map[relayPage]*browserRelayBinding)}
		d := &browserDesktop{sessions: map[string]*browserRelaySession{"alpha": s}}
		tab := browser.DesktopTab{AgentOpen: true, ProfileID: "alpha", ID: "page", Incarnation: 5,
			Viewport: browser.Viewport{Mode: "fill", Width: 1650, Height: 1000}}
		_, err := d.Open(t.Context(), tab)
		detail, ok := errors.AsType[*browser.Error](err)
		if !ok || detail.Code != browser.ErrorCodeDesktopUnavailable ||
			detail.Cause != "app_outdated" ||
			len(s.tabs) != 0 {
			t.Fatalf("Legacy open = %v, bindings = %d", err, len(s.tabs))
		}
		tab.AgentOpen = false
		b := &browserRelayBinding{tab: tab, generation: 5}
		if frame := s.openTab(b); frame.Width != 0 || frame.Height != 0 {
			t.Fatal("An old app received a viewport.")
		}
		s.cfg.Capabilities = []string{"background_guest"}
		if frame := s.openTab(b); frame.Width != 1280 || frame.Height != 720 {
			t.Fatalf("Hidden viewport = %+v", frame)
		}
		b.tab.Viewport = browser.Viewport{Mode: "freeform", Width: 390, Height: 844}
		if frame := s.openTab(b); frame.Width != 390 || frame.Height != 844 {
			t.Fatalf("Explicit viewport = %+v", frame)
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
		desktop := &browserDesktop{sessions: make(map[string]*browserRelaySession)}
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
		if p := next("pending_partition_purges"); len(p.Purges) != 1 || p.Purges[0].ID != "p1" {
			t.Fatal("The relay sent a foreign purge.")
		}
		if !desktop.Connected("alpha", "operator") || !desktop.Connected("alpha", "desktop") ||
			desktop.Connected("beta", "desktop") {
			t.Fatal("The relay used the wrong profile.")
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
		read := make(chan error, 1)
		workers.Go(func() {
			params := map[string]any{"expression": "document.title", "silent": true, "returnByValue": true}
			read <- page.driver.Call(ctx, "", 0, "Runtime.evaluate", params, nil)
		})
		call := next("cdp_call")
		if call.TabID != tab.ID || call.ExpectedEpoch != 1 || call.Method != "Runtime.evaluate" {
			t.Fatalf("Unfenced desktop page read: %+v", call)
		}
		call.Type = "cdp_reply"
		if err := output.Encode(call); err != nil {
			t.Fatal(err)
		}
		if err := <-read; err != nil {
			t.Fatal(err)
		}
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
			}
		}
		revision.Store(2)
		updated := make(chan error, 1)
		workers.Go(func() { updated <- desktop.RefreshPolicy(ctx) })
		relaxed := next("nav_guard_policy")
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
