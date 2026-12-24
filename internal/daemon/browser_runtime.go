package daemon

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const firefoxBrowserID = "firefox"

func (s *bootState) configureRuntime(cfg *browser.ServiceConfig) {
	r := &cfg.Runtime
	// The browser starts before the daemon installs the hook dispatcher.
	r.Policy = func(profile, workspace string) (int64, browser.NavigationHook) {
		if s.hookDispatcher == nil {
			return 0, browser.NavigationHook{Required: true}
		}
		policy := s.hookDispatcher.BrowserPolicy(profile, workspace)
		if !policy.HasPreNavigateHook {
			return policy.PolicyVersion, browser.NavigationHook{}
		}
		// HookChainDeadline adds the one-second allowance to the combined hook duration.
		return policy.PolicyVersion, browser.NavigationHook{
			Name:     string(hooks.HookBrowserPreNavigate),
			Required: policy.HasRequiredPreNavigateHook,
			Timeout:  max(0, time.Duration(policy.ChainTimeoutMS)*time.Millisecond-time.Second),
		}
	}
	r.Default = browser.RuntimeKind(s.cfg.Browser.DefaultRuntime)
	r.Remote = func(ctx context.Context) bool { _, ok := remotehost.PrincipalFromContext(ctx); return ok }
	if r.Importer == nil {
		r.Importer = importer.New(browserSourceMetadata{}, nil, func() bool {
			return s.browserConfig().CookieImportEnabled
		})
	}
	db, ok := s.registry.(*globaldb.GlobalDB)
	if !ok {
		return
	}
	if r.Cipher == nil {
		r.Cipher = newBrowserCookieCipher(filepath.Dir(db.Path()))
	}
	purges := browserPurges{db: db.DB()}
	r.Purges = purges
	r.Catalog = &globaldb.BrowserCatalog{DB: db.DB()}
	r.AuthorizeProfile = s.authorizeBrowserProfile
	r.WorkspaceIDs = func(ctx context.Context) ([]string, error) {
		workspaces, err := s.workspaceResolver.List(ctx)
		if err != nil {
			return nil, err
		}
		ids := []string{"@user"}
		for _, ws := range workspaces {
			ids = append(ids, ws.ID)
		}
		return ids, nil
	}
	r.ProfileIDs = func(ctx context.Context) ([]string, error) {
		if s.profiles == nil {
			return nil, errors.New("the profile registry is unavailable")
		}
		profiles, err := s.profiles.ListIdentities(ctx)
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(profiles))
		for _, p := range profiles {
			ids = append(ids, p.ID)
		}
		return ids, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	profiles := browser.ProfileManager{Purges: purges}
	if err := profiles.RecoverPurges(ctx, purges.workspaceExists); err != nil {
		s.logger.WarnContext(ctx, "Cannot recover desktop partition purges. Desktop access is disabled.", "error", err)
		return
	}
	r.Desktop = &browserDesktop{sessions: make(map[string]*browserRelaySession)}
}

type browserSourceMetadata struct{}

var _ importer.SourceReader = browserSourceMetadata{}

// Discovery reads directory names only. An export adapter must supply entries.
func (browserSourceMetadata) Entries(context.Context, string, string) ([]importer.Entry, error) {
	return nil, importer.ErrUnavailable
}

func (browserSourceMetadata) ListSources(ctx context.Context) ([]importer.Source, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, importer.ErrUnavailable
	}
	type location struct{ id, name, mac, linux, windows string }
	locations := []location{
		{"chrome", "Google Chrome", "Google/Chrome", "google-chrome", "Google/Chrome/User Data"},
		{"arc", "Arc", "Arc/User Data", "", ""},
		{
			"brave",
			"Brave",
			"BraveSoftware/Brave-Browser",
			"BraveSoftware/Brave-Browser",
			"BraveSoftware/Brave-Browser/User Data",
		},
		{"edge", "Microsoft Edge", "Microsoft Edge", "microsoft-edge", "Microsoft/Edge/User Data"},
		{firefoxBrowserID, "Firefox", "Firefox/Profiles", "../.mozilla/firefox", "Mozilla/Firefox/Profiles"},
	}
	sources := make([]importer.Source, 0, len(locations))
	for _, loc := range locations {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source := importer.Source{
			ID:       loc.id,
			Name:     loc.name,
			Status:   importer.UnsupportedPlatform,
			Profiles: []importer.SourceProfile{},
		}
		var base, sub string
		switch runtime.GOOS {
		case "darwin":
			base, sub = filepath.Join(home, "Library", "Application Support"), loc.mac
		case "linux":
			base, sub = filepath.Join(home, ".config"), loc.linux
		case "windows":
			base, sub = os.Getenv("LOCALAPPDATA"), loc.windows
			if loc.id == firefoxBrowserID {
				base = os.Getenv("APPDATA")
			}
		}
		if filepath.IsAbs(base) && sub != "" {
			source.Status = importer.NotInstalled
			entries, err := os.ReadDir(filepath.Join(base, sub))
			if errors.Is(err, os.ErrPermission) {
				source.Status = importer.NeedsFullDiskAccess
			}
			if err == nil {
				source.Status = importer.Ready
				for _, entry := range entries {
					name := entry.Name()
					if !entry.IsDir() {
						continue
					}
					if loc.id == firefoxBrowserID {
						if !strings.Contains(name, ".") {
							continue
						}
					} else if name != "Default" && !strings.HasPrefix(name, "Profile ") {
						continue
					}
					source.Profiles = append(source.Profiles, importer.SourceProfile{ID: name, Name: name})
				}
			}
		}
		sources = append(sources, source)
	}
	return sources, nil
}

type browserDesktopPage struct {
	*desktoprelay.Driver
	session *browserRelaySession
	binding *browserRelayBinding
	epoch   atomic.Uint64
}

var _ browser.PageDriver = (*browserDesktopPage)(nil)

func (p *browserDesktopPage) Close(ctx context.Context) error {
	p.session.forget(p.binding)
	// Only a failed guest release keeps the page slot occupied.
	releaseErr := p.Driver.Close(ctx)
	if err := p.session.refreshPolicy(ctx); err != nil {
		slog.WarnContext(ctx, "Cannot refresh the desktop browser policy.", "error", err)
	}
	return releaseErr
}

func (p *browserDesktopPage) FenceTakeover(ctx context.Context, epoch uint64) error {
	// A turn from an earlier command must not overtake the drain.
	b := p.binding
	b.writerMu.Lock()
	defer b.writerMu.Unlock()
	writer := b.currentWriter()
	if err := p.FenceWriter(ctx, epoch, writer); err != nil {
		// The last viewer can disconnect after the guest has already released all input.
		if writer == "" && p.PageClosed() {
			return nil
		}
		return err
	}
	p.epoch.Store(epoch)
	// The renderer still receives turn updates after the guest releases held input.
	return b.publishWriter(ctx, p.Driver, writer)
}

func (b *browserRelayBinding) currentWriter() browser.ActorKind {
	if b.tab.Writer == nil {
		return ""
	}
	return b.tab.Writer()
}

func (b *browserRelayBinding) syncWriter(ctx context.Context, d *desktoprelay.Driver) (browser.ActorKind, error) {
	// Serialize the owner read and the turn message across commands and input notices.
	b.writerMu.Lock()
	defer b.writerMu.Unlock()
	kind := b.currentWriter()
	return kind, b.publishWriter(ctx, d, kind)
}

func (b *browserRelayBinding) publishWriter(ctx context.Context, d *desktoprelay.Driver, kind browser.ActorKind) error {
	if b.writer == kind {
		return nil
	}
	if err := d.SetWriter(ctx, kind == browser.ActorAgent, kind == browser.ActorHuman); err != nil {
		return err
	}
	b.writer = kind
	return nil
}

func (p *browserDesktopPage) Call(
	ctx context.Context,
	sid string,
	epoch uint64,
	method string,
	params, result any,
) error {
	if epoch > 0 {
		if _, err := p.binding.syncWriter(ctx, p.Driver); err != nil {
			return err
		}
	}
	if epoch == 0 && method == "Runtime.evaluate" {
		epoch = p.epoch.Load()
	}
	err := p.Driver.Call(ctx, sid, epoch, method, params, result)
	// Chromium aborts a document navigation when interception returns a 204.
	if nav, ok := errors.AsType[*browser.DesktopNavigationError](err); ok && nav.Code == "net::ERR_ABORTED" &&
		p.binding.tab.CapturedDocument != nil && p.binding.tab.CapturedDocument(nav.LoaderID) {
		return nil
	}
	return err
}

// The socket reader must never wait for a control transfer. Its acknowledgement
// travels on the same socket. Coalesce size and state bursts per binding.
func (s *browserRelaySession) queueNotice(e *desktoprelay.Envelope) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.tabs[relayPage{e.TabID, e.DriverGen}]
	if b == nil || b.generation != e.DriverGen {
		return
	}
	merge := e.Type == relayViewerSize || e.Type == relayAudible ||
		e.Type == relayDependentWindow || e.Type == "devtools"
	for i := range s.queued {
		old := &s.queued[i]
		if merge && old.TabID == e.TabID && old.Type == e.Type && old.DriverGen == e.DriverGen {
			s.queued[i] = *e
			return
		}
	}
	s.queued = append(s.queued, *e)
	select {
	case s.notices <- struct{}{}:
	default:
	}
}

func (s *browserRelaySession) handleNotices(ctx context.Context) {
	defer s.opens.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.notices:
			s.mu.Lock()
			batch := s.queued
			s.queued = nil
			s.mu.Unlock()
			for i := range batch {
				e := &batch[i]
				b := s.binding(e.TabID, e.DriverGen)
				if b == nil {
					continue
				}
				if err := s.applyNotice(ctx, b, e); err != nil {
					slog.WarnContext(ctx, "Cannot apply a desktop browser event.", "tab_id", e.TabID, "event", e.Type)
				}
			}
		}
	}
}

func (s *browserRelaySession) applyNotice(ctx context.Context, b *browserRelayBinding, e *desktoprelay.Envelope) error {
	kind := e.Type
	switch kind {
	case relayInputActivity, relayDependentWindow, relayAudible, relayGesture, relayPageOpen:
		return s.applyActivity(ctx, b, e)
	case relayViewerSize:
		if b.tab.ViewerSize != nil {
			return b.tab.ViewerSize(ctx, e.Width, e.Height)
		}
		return nil
	case desktoprelay.CertificateError:
		expires, err := time.Parse(time.RFC3339, e.ExpiresAt)
		if err != nil {
			return err
		}
		if b.tab.CertificateError != nil {
			b.tab.CertificateError(
				browser.DesktopCertificate{
					RequestID: e.RequestID,
					URL:       e.URL,
					Origin:    e.Origin,
					ErrorCode: e.ErrorCode,
					Details: browser.CertificateDetails{
						Subject:     e.Subject,
						Issuer:      e.Issuer,
						Fingerprint: e.Fingerprint,
						ExpiresAt:   expires,
					},
				},
			)
		}
		return nil
	case "load_failed":
		if b.tab.LoadFailed != nil {
			b.tab.LoadFailed(e.URL, e.Code)
		}
		return nil
	case "detached":
		if e.Reason != "crashed" {
			return nil
		}
		kind = e.Reason
	}
	err := b.tab.Notify(ctx, kind, e.Open != nil && *e.Open, e.Epoch, s.cfg.OperatorID)
	if kind != "human_input" || err == nil {
		return err
	}
	d, lookupErr := s.relay.Driver(b.tab.ID)
	if lookupErr != nil || d.DriverGeneration() != b.generation {
		return errors.Join(err, lookupErr)
	}
	if errors.Is(err, &browser.Error{Code: browser.ErrorCodeProfileRuntimeConflict}) {
		return d.RejectInput(ctx, e.DesktopInputSeq)
	}
	// An agent claim can precede its first command. Synchronize the writer
	// even when the agent has no command to send.
	if errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost}) {
		writer, syncErr := b.syncWriter(ctx, d)
		if syncErr != nil || writer == browser.ActorAgent {
			return errors.Join(err, syncErr)
		}
		// A press can follow the guest acknowledgement before control finishes
		// the release. No agent turn will cancel that pending press.
		return d.RejectInput(ctx, e.DesktopInputSeq)
	}
	return err
}
