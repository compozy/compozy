package daemon

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type browserRuntime struct {
	*browser.Manager
	cancel  context.CancelFunc
	stopped chan struct{}
}

func (s *bootState) browserService() core.BrowserService {
	if s == nil || s.browser == nil {
		return nil
	}
	return s.browser.Manager
}

func (d *Daemon) bootBrowser(ctx context.Context, s *bootState, cleanup *bootCleanup, db *workspacedb.Pool) error {
	cfg := s.cfg.Browser
	if !cfg.Enabled {
		return nil
	}
	installer := headless.NewInstaller("", cfg.ExecutablePath)
	pool := headless.NewPool(headless.Config{
		Installer:           installer,
		ProfileRoot:         filepath.Join(d.homePaths.HomeDir, "browser", "profiles"),
		MaxBrowserProcesses: cfg.MaxBrowserProcesses,
		IdleBrowserTimeout:  cfg.IdleBrowserTimeout,
		DisableSandbox:      !cfg.Sandbox,
	})
	if err := pool.ReconcileSingletonLocks(ctx); err != nil {
		return errors.Join(err, pool.Close(), installer.Close())
	}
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
	options := browser.ServiceConfig{
		Pool:          pool,
		Installer:     installer,
		Database:      db.Open,
		Guard:         browser.NavGuard{Origins: origins},
		MaxTabs:       cfg.MaxTabsDaemon,
		WorkspaceTabs: cfg.MaxTabsPerWorkspace,
		IdleTimeout:   cfg.IdleTabTimeout,
		Authorize:     s.authorizeBrowser,
		Processes:     browserProcesses{s},
		Journal:       &browserJournal{pool: db, days: cfg.JournalRetentionDays},
		PreNavigate:   s.browserPreNavigate,
		Observe:       s.browserObservation,
	}
	options.Runtime.Cipher = newBrowserCookieCipher(d.homePaths.HomeDir)
	s.configureRuntime(&options)
	s.configureMedia(&options)
	s.configureLogin(&options)
	mgr := browser.NewService(options)
	worker, cancel := context.WithCancel(context.WithoutCancel(ctx))
	b := &browserRuntime{Manager: mgr, cancel: cancel, stopped: make(chan struct{})}
	s.browser = b
	cleanup.add(b.shutdown)
	go func() {
		defer close(b.stopped)
		ticker := time.NewTicker(max(time.Second, min(10*time.Second, cfg.IdleTabTimeout, cfg.IdleBrowserTimeout)))
		defer ticker.Stop()
		for {
			select {
			case <-worker.Done():
				return
			case now := <-ticker.C:
				if err := mgr.Sweep(worker, now); err != nil && worker.Err() == nil {
					s.logger.WarnContext(worker, "Cannot close idle browsers", "error", err)
				}
			}
		}
	}()
	return nil
}

// Reconcile only existing stores after profile recovery. Keep daemon startup independent of Chromium.
func (d *Daemon) reconcileBrowserTabs(ctx context.Context, s *bootState) {
	if s.browser == nil || s.profiles == nil || s.windowManagers == nil {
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
		for _, ws := range ids {
			if ctx.Err() != nil {
				return
			}
			key := ws
			desktop := windowmanager.WorkspaceID(ws)
			if ws == workspaceaccess.UserSelector {
				key = "user-" + p.ID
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
			a := browser.Actor{Kind: browser.ActorSystem, ID: "daemon", WorkspaceID: ws, ProfileID: p.ID}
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
				for _, w := range snap.Windows {
					if id, ok := strings.CutPrefix(w.Route.Pathname, "/browser/"); ok && w.App == "browser" {
						windows[id] = true
					}
				}
				return windows, nil
			}, func(id string) (bool, error) {
				runs, ok := any(s.registry).(extensionLoopRunReader)
				if !ok {
					return false, errors.New("Loop state is unavailable")
				}
				run, err := runs.GetLoopRun(ctx, looppkg.WorkspaceID(ws), looppkg.RunID(id))
				if errors.Is(err, looppkg.ErrRunNotFound) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				return !run.Status.Terminal() && run.ProfileID == p.ID, nil
			})
			if err != nil {
				s.logger.WarnContext(ctx, "Cannot reconcile browser tabs", "workspace_id", ws, "error", err)
			}
		}
	}
}

func (s *bootState) authorizeBrowser(ctx context.Context, a browser.Actor) error {
	denied := &browser.Error{
		Code:    browser.ErrorCodePermissionDenied,
		Message: "The caller cannot access this browser workspace.",
	}
	var enabled bool
	if a.WorkspaceID == workspaceaccess.UserSelector {
		resolved, err := s.workspaceResolver.ResolveUser(ctx, a.ProfileID)
		if err != nil {
			return denied
		}
		enabled = resolved.Config.Browser.Enabled
	} else {
		if s.profiles == nil {
			return denied
		}
		profile, err := s.profiles.ProfileName(ctx, a.ProfileID)
		if err != nil {
			return denied
		}
		resolved, err := s.workspaceResolver.ResolveForProfile(ctx, a.WorkspaceID, profile)
		if err != nil || resolved.ID != a.WorkspaceID {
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
