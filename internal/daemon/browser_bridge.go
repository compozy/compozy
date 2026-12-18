package daemon

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/store/workspacedb"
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
		Installer: installer, ProfileRoot: filepath.Join(d.homePaths.HomeDir, "browser", "profiles"),
		MaxBrowserProcesses: cfg.MaxBrowserProcesses, IdleBrowserTimeout: cfg.IdleBrowserTimeout, DisableSandbox: !cfg.Sandbox,
	})
	if err := pool.ReconcileSingletonLocks(ctx); err != nil {
		return errors.Join(err, pool.Close(), installer.Close())
	}
	port := strconv.Itoa(s.cfg.HTTP.Port)
	origins := []string{"https://app.compozy.com", "https://compozy.com"}
	for _, host := range []string{"127.0.0.1", "::1", "localhost", strings.Trim(s.cfg.HTTP.Host, "[]")} {
		if host == "" {
			continue
		}
		origins = append(origins, "http://"+net.JoinHostPort(host, port))
	}
	mgr := browser.NewService(browser.ServiceConfig{Pool: pool, Installer: installer, Database: db.Open, Guard: browser.NavGuard{Origins: origins},
		MaxTabs: cfg.MaxTabsDaemon, WorkspaceTabs: cfg.MaxTabsPerWorkspace, IdleTimeout: cfg.IdleTabTimeout, Authorize: s.authorizeBrowser})
	worker, cancel := context.WithCancel(context.WithoutCancel(ctx))
	b := &browserRuntime{Manager: mgr, cancel: cancel, stopped: make(chan struct{})}
	s.browser = b
	cleanup.add(b.shutdown)
	go func() {
		defer close(b.stopped)
		ticker := time.NewTicker(max(time.Second, min(time.Minute, cfg.IdleTabTimeout, cfg.IdleBrowserTimeout)))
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

func (s *bootState) authorizeBrowser(ctx context.Context, a browser.Actor) error {
	denied := &browser.Error{Code: browser.ErrorCodePermissionDenied, Message: "The caller cannot access this browser workspace."}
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
		Actor:  workspaceaccess.ActorRef{Kind: workspaceaccess.ActorAgentSession, SessionID: a.ID, WorkspaceID: a.WorkspaceID},
		Target: workspaceaccess.ScopeTarget(a.WorkspaceID, a.ProfileID), Seam: workspaceaccess.SeamTool,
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
