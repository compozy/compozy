package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser"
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
		enabled := s.cfg.Browser.CookieImportEnabled
		r.Importer = importer.New(browserSourceMetadata{}, nil, func() bool { return enabled })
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
