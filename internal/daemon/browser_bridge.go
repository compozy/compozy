package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/workspacedb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const browserSystemActorID = "daemon"

type browserRuntime struct {
	*browser.Manager
	logins          *importer.Service
	settings        browserSettings
	changes         browserSessionChanges
	db              *workspacedb.Pool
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
	b := &browserRuntime{db: db, stopped: make(chan struct{})}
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
		if ctx.Err() != nil {
			return errors.Join(err, pool.Close(), installer.Close())
		}
		// Each Chromium launch repeats the check for its profile and reports a lock that blocks it.
		s.logger.WarnContext(ctx, "Cannot clean all Chromium profile locks.", "error", err)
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
		ObserveTab:  s.browserTabObservation,
	}
	options.Runtime.Cipher = newBrowserCookieCipher(d.homePaths.HomeDir)
	logins := s.configureRuntime(&options)
	options.Runtime.LoginImport = func(ctx context.Context, a browser.Actor) (*browser.LoginImportSummary, error) {
		return b.loginImportSummary(ctx, a, options.Runtime.Remote(ctx))
	}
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
	b.changes.fence = mgr.FenceSessionOpens
	// The login sync reads the settings of s.browser at once in its own goroutine.
	s.browser = b
	sources := newBrowserLoginSources(d.homePaths.HomeDir, logins.appHub(), s.logger)
	s.startBrowserLogins(worker, b, logins, sources, journal)
	cleanup.add(b.shutdown)
	go s.maintainBrowsers(worker, b, installer)
	return nil
}

func (s *bootState) maintainBrowsers(ctx context.Context, b *browserRuntime, installer *headless.Installer) {
	defer close(b.stopped)
	if err := headless.RemoveLeftovers(ctx, installer, time.Now()); err != nil && ctx.Err() == nil {
		s.logger.WarnContext(ctx, "Cannot remove the browser files of an earlier daemon", "error", err)
	}
	ticker := time.NewTicker(b.settings.sweepInterval())
	defer ticker.Stop()
	var drain <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.changes.wake:
			drain = time.After(100 * time.Millisecond)
		case <-drain:
			drain = nil
			if err := b.changes.drain(ctx, b.Manager); err != nil && ctx.Err() == nil {
				s.logger.WarnContext(ctx, "Cannot update browser sessions", "error", err)
			}
		case now := <-ticker.C:
			ticker.Reset(b.settings.sweepInterval())
			if err := b.Sweep(ctx, now); err != nil && ctx.Err() == nil {
				s.logger.WarnContext(ctx, "Cannot close idle browsers", "error", err)
			}
		}
	}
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
		// Access needs no skill catalog, but a direct edit of browser.enabled must apply to the next call.
		resolved, err := s.workspaceResolver.ResolveCurrentAgentConfig(ctx, a.WorkspaceID, name)
		registration := a.WorkspaceID
		if a.Kind == browser.ActorHuman && workspacepkg.IsRootUnavailable(err) {
			// Tabs and the journal are in the CompozyOS home. A person can read and close them while the
			// project folder is away, and the settings of the profile apply.
			registration = ""
			resolved, err = s.workspaceResolver.ResolveCurrentAgentConfig(ctx, workspaceaccess.UserSelector, name)
		}
		if err != nil {
			return browserResolutionError(err, denied)
		}
		if resolved.ID != registration {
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
	// The tool boundary already authorized this target for the acting remote agent, which has no local session.
	if remote := session.ActingRemoteCaller(ctx); remote != nil && remote.SenderKey() == a.ID {
		return ctx.Err()
	}
	if s.accessPolicy == nil {
		return denied
	}
	decision, err := workspaceaccess.AuthorizeForCall(ctx, s.accessPolicy, &workspaceaccess.Request{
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
	var err error
	if b.logins != nil {
		// A write of the import needs the browser, so it ends first.
		err = b.logins.Close(ctx)
	}
	select {
	case <-b.stopped:
	case <-ctx.Done():
		return errors.Join(ctx.Err(), b.Shutdown(ctx))
	}
	return errors.Join(err, b.Shutdown(ctx))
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
