package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const browserSystemActorID = "daemon"

type browserRuntime struct {
	*browser.Manager
	settings        browserSettings
	changes         browserSessionChanges
	cancel          context.CancelFunc
	stopped         chan struct{}
	sessionRecovery atomic.Pointer[session.CheckpointResumeFilter]
}

func (s *bootState) browserService() core.BrowserService {
	if s == nil || s.browser == nil {
		return nil
	}
	return s.browser.Manager
}

func (d *Daemon) bootBrowser(ctx context.Context, s *bootState, cleanup *bootCleanup, db *workspacedb.Pool) error {
	cfg := s.cfg.Browser
	// Keep the service registered while disabled so a live enable can admit tabs.
	b := &browserRuntime{stopped: make(chan struct{})}
	b.changes.wake = make(chan struct{}, 1)
	installer := headless.NewInstaller("", "")
	b.settings.download = installer
	b.settings.active.Store(b.settings.prepare(cfg))
	pool := headless.NewPool(headless.Config{
		Installer:    installer,
		LaunchConfig: b.settings.launchConfig,
		ProfileRoot:  filepath.Join(d.homePaths.HomeDir, "browser", "profiles-v2"),
	})
	if err := pool.ReconcileSingletonLocks(ctx); err != nil {
		return errors.Join(err, pool.Close(), installer.Close())
	}
	journal := &browserJournal{pool: db, days: func() int { return s.browserConfig().JournalRetentionDays }}
	if registry, ok := s.registry.(extensionDBSource); ok {
		journal.prunePurges = browserPurges{db: registry.DB()}.repo().PruneAcknowledged
	}
	options := browser.ServiceConfig{
		LiveConfig:  b.settings.liveConfig,
		Sessions:    browserSessionDirectory{s},
		Pool:        pool,
		Installer:   installer,
		Database:    db.Open,
		Guard:       browser.NavGuard{Origins: s.browserOrigins()},
		Authorize:   s.authorizeBrowser,
		Processes:   browserProcesses{s},
		Journal:     journal,
		PreNavigate: s.browserPreNavigate,
		Observe:     s.browserObservation,
	}
	options.Runtime.Cipher = newBrowserCookieCipher(d.homePaths.HomeDir)
	s.configureRuntime(&options)
	s.configureMedia(&options)
	s.configureLogin(&options)
	// A session can look stopped until recovery runs, including after deferred sign-in.
	options.Login.WakeReady = func() bool {
		return b.sessionRecovery.Load() != nil && d.admission.State() == admission.StateActive
	}
	d.resetBrowserProfiles(ctx, s, &options)
	if err := options.RecoverHeadlessPurges(ctx); err != nil {
		s.logger.WarnContext(ctx, "Chromium profile cleanup remains pending.", "error", err)
	}
	mgr := browser.NewService(&options)
	worker, cancel := context.WithCancel(context.WithoutCancel(ctx))
	b.Manager, b.cancel = mgr, cancel
	s.browser = b
	cleanup.add(b.shutdown)
	go func() {
		defer close(b.stopped)
		ticker := time.NewTicker(b.settings.sweepInterval())
		defer ticker.Stop()
		for {
			select {
			case <-worker.Done():
				return
			case <-b.changes.wake:
				if err := b.changes.drain(worker, mgr); err != nil && worker.Err() == nil {
					s.logger.WarnContext(worker, "Cannot update browser sessions", "error", err)
				}
			case now := <-ticker.C:
				ticker.Reset(b.settings.sweepInterval())
				if err := mgr.Sweep(worker, now); err != nil && worker.Err() == nil {
					s.logger.WarnContext(worker, "Cannot close idle browsers", "error", err)
				}
			}
		}
	}()
	return nil
}

func (s *bootState) browserOrigins() []string {
	port := strconv.Itoa(s.cfg.HTTP.Port)
	origins := []string{"https://app.compozy.com"}
	for _, listener := range []string{s.cfg.Remote.Listener, s.cfg.Remote.HostedListener} {
		if host, p, err := net.SplitHostPort(listener); err == nil {
			if host == "" {
				host = "127.0.0.1"
			}
			origins = append(origins, "https://"+net.JoinHostPort(host, p))
		}
	}
	if ingress := s.cfg.Remote.Ingress.PublicURL; ingress != "" {
		origins = append(origins, ingress)
	}
	for _, host := range []string{"127.0.0.1", "::1", "localhost", strings.Trim(s.cfg.HTTP.Host, "[]")} {
		if host == "" {
			continue
		}
		origins = append(origins, "http://"+net.JoinHostPort(host, port))
	}
	return origins
}

// The global desktop owns the layout. Only a local route binding identifies its browser store.
func browserWindowWorkspace(
	desktop windowmanager.WorkspaceID,
	route windowmanager.RouteIntent,
) windowmanager.WorkspaceID {
	var computer string
	if raw, ok := route.Search["computer"]; ok {
		if json.Unmarshal(raw, &computer) != nil || (computer != "" && computer != "local") {
			return ""
		}
	}
	if desktop != windowmanager.GlobalDesktopWorkspaceID {
		return desktop
	}
	var ws string
	if json.Unmarshal(route.Search["workspace"], &ws) != nil {
		return ""
	}
	ws = strings.TrimSpace(ws)
	if ws == workspaceaccess.UserSelector {
		return windowmanager.UserDesktopWorkspaceID
	}
	if !workspacepkg.IsWorkspaceIdentifier(ws) {
		return ""
	}
	return windowmanager.WorkspaceID(ws)
}

func collectBrowserWindows(snap windowmanager.Snapshot, desktop windowmanager.WorkspaceID, ids map[string]bool) {
	for _, w := range snap.Windows {
		if w.App != windowmanager.BrowserAppID || browserWindowWorkspace(snap.WorkspaceID, w.Route) != desktop {
			continue
		}
		if id, ok := strings.CutPrefix(w.Route.Pathname, "/browser/"); ok && strings.HasPrefix(id, "brw_") {
			ids[id] = true
		}
	}
}

// Reconcile only existing stores after profile recovery. Keep daemon startup independent of Chromium.
func (d *Daemon) reconcileBrowserTabs(ctx context.Context, s *bootState) {
	if s.browser == nil {
		return
	}
	if source, ok := s.sessions.(interface {
		AddSessionCatalogObserver(func(session.CatalogEvent))
	}); ok {
		source.AddSessionCatalogObserver(s.browser.changes.observe)
	}
	if s.profiles == nil || s.windowManagers == nil {
		return
	}
	profiles, err := s.profiles.ListIdentities(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "Cannot list browser profiles", "error", err)
		return
	}
	workspaces, err := s.workspaceResolver.List(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "Cannot list browser workspaces", "error", err)
		return
	}
	ids := []string{workspaceaccess.UserSelector}
	for _, ws := range workspaces {
		ids = append(ids, ws.ID)
	}
	for _, p := range profiles {
		global := sync.OnceValues(func() (windowmanager.Snapshot, error) {
			wm, err := s.windowManagers.For(p.ID)
			if err != nil {
				return windowmanager.Snapshot{}, err
			}
			return wm.Snapshot(ctx, windowmanager.GlobalDesktopWorkspaceID)
		})
		for _, ws := range ids {
			if ctx.Err() != nil {
				return
			}
			key := browser.WorkspaceStorageID(p.ID, ws)
			desktop := windowmanager.WorkspaceID(ws)
			if ws == workspaceaccess.UserSelector {
				desktop = windowmanager.UserDesktopWorkspaceID
			}
			if _, err := os.Stat(
				filepath.Join(d.homePaths.HomeDir, "workspaces", key, store.GlobalDatabaseName),
			); errors.Is(
				err,
				os.ErrNotExist,
			) {
				continue
			}
			a := browser.Actor{
				Kind: browser.ActorSystem, ID: browserSystemActorID,
				WorkspaceID: ws, ProfileID: p.ID,
			}
			err := s.browser.ReconcileWorkspace(ctx, a, func() (map[string]bool, error) {
				wm, err := s.windowManagers.For(p.ID)
				if err != nil {
					return nil, err
				}
				snap, err := wm.Snapshot(ctx, desktop)
				if err != nil {
					return nil, err
				}
				windows := map[string]bool{}
				collectBrowserWindows(snap, desktop, windows)
				all, err := global()
				if err == nil {
					collectBrowserWindows(all, desktop, windows)
				}
				return windows, err
			}, s.browserLoopRunLive(ctx, p.ID, ws))
			if err != nil {
				s.logger.WarnContext(ctx, "Cannot reconcile browser tabs", "workspace_id", ws, "error", err)
			}
		}
	}
}

func (s *bootState) authorizeBrowserProfile(ctx context.Context, a browser.Actor) error {
	return s.browserAccess(ctx, a, true)
}

func (s *bootState) authorizeBrowser(ctx context.Context, a browser.Actor) error {
	return s.browserAccess(ctx, a, false)
}

func browserResolutionError(err error, denied *browser.Error) error {
	switch {
	case errors.Is(err, workspacepkg.ErrWorkspaceNotFound),
		errors.Is(err, workspacepkg.ErrWorkspaceRootMissing),
		errors.Is(err, workspacepkg.ErrWorkspaceRootPermissionDenied),
		errors.Is(err, workspacepkg.ErrWorkspaceIdentityPermissionDenied),
		errors.Is(err, workspacepkg.ErrWorkspaceDeletionPending),
		errors.Is(err, profile.ErrNotFound),
		errors.Is(err, profile.ErrArchived),
		errors.Is(err, profile.ErrUnavailable):
		return denied
	default:
		return fmt.Errorf("resolve browser workspace: %w", err)
	}
}

func (s *bootState) browserAccess(ctx context.Context, a browser.Actor, profileOnly bool) error {
	denied := &browser.Error{
		Code:    browser.ErrorCodePermissionDenied,
		Message: "The caller cannot access this browser workspace.",
	}
	var enabled bool
	if profileOnly || a.WorkspaceID == workspaceaccess.UserSelector {
		resolved, err := s.workspaceResolver.ResolveUser(ctx, a.ProfileID)
		if err != nil {
			return browserResolutionError(err, denied)
		}
		enabled = resolved.Config.Browser.Enabled
	} else {
		if s.profiles == nil {
			return denied
		}
		name, err := s.profiles.ProfileName(ctx, a.ProfileID)
		if err != nil {
			return browserResolutionError(err, denied)
		}
		resolved, err := s.workspaceResolver.ResolveForProfile(ctx, a.WorkspaceID, name)
		if err != nil {
			return browserResolutionError(err, denied)
		}
		if resolved.ID != a.WorkspaceID {
			return denied
		}
		enabled = resolved.Config.Browser.Enabled
	}
	if !enabled {
		return &browser.Error{Code: browser.ErrorCodeDisabled, Message: "Browser access is disabled."}
	}
	if a.Kind != browser.ActorAgent {
		return ctx.Err()
	}
	if s.accessPolicy == nil {
		return denied
	}
	decision, err := s.accessPolicy.Authorize(ctx, workspaceaccess.Request{
		Actor: workspaceaccess.ActorRef{
			Kind:        workspaceaccess.ActorAgentSession,
			SessionID:   a.ID,
			WorkspaceID: a.WorkspaceID,
		},
		Target: workspaceaccess.ScopeTarget(a.WorkspaceID, a.ProfileID),
		Seam:   workspaceaccess.SeamTool,
	})
	if err != nil || !decision.Allowed {
		return denied
	}
	return nil
}

func (b *browserRuntime) shutdown(ctx context.Context) error {
	b.cancel()
	select {
	case <-b.stopped:
	case <-ctx.Done():
		return errors.Join(ctx.Err(), b.Shutdown(ctx))
	}
	return b.Shutdown(ctx)
}

type browserRemoval struct {
	runtime *browserRuntime
	handle  browser.RemovalHandle
}

func (b *browserRuntime) prepareRemoval(ctx context.Context, ws string) (*browserRemoval, error) {
	if b == nil {
		return nil, nil
	}
	h, err := b.PrepareWorkspaceRemoval(ctx, ws)
	if err != nil {
		return nil, err
	}
	return &browserRemoval{runtime: b, handle: h}, nil
}
func (r *browserRemoval) commit(ctx context.Context) error {
	if r == nil || r.runtime == nil {
		return nil
	}
	if err := r.runtime.CommitWorkspaceRemoval(ctx, r.handle); err != nil {
		return err
	}
	r.runtime = nil
	return nil
}
func (r *browserRemoval) rollback(ctx context.Context) error {
	if r == nil || r.runtime == nil {
		return nil
	}
	return r.runtime.RollbackWorkspaceRemoval(ctx, r.handle)
}
