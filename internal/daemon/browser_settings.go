package daemon

import (
	"slices"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

type browserSettings struct {
	download *headless.Installer
	active   atomic.Pointer[browserSnapshot]
}

type browserSnapshot struct {
	config    compozyconfig.BrowserConfig
	installer *headless.Installer
}

func (s *browserSettings) prepare(cfg compozyconfig.BrowserConfig) *browserSnapshot {
	cfg.VaultAllowedOrigins = slices.Clone(cfg.VaultAllowedOrigins)
	installer := s.download
	if cfg.ExecutablePath != "" {
		if previous := s.active.Load(); previous != nil && previous.config.ExecutablePath == cfg.ExecutablePath {
			installer = previous.installer
		} else {
			installer = headless.NewInstaller("", cfg.ExecutablePath)
		}
	}
	return &browserSnapshot{config: cfg, installer: installer}
}

func (s *browserSettings) liveConfig() browser.LiveConfig {
	snapshot := s.active.Load()
	cfg := snapshot.config
	return browser.LiveConfig{
		StreamMaxFPS:        cfg.StreamMaxFPS,
		Disabled:            !cfg.Enabled,
		DefaultRuntime:      browser.RuntimeKind(cfg.DefaultRuntime),
		DefaultViewport:     cfg.DefaultViewport,
		DefaultZoom:         cfg.DefaultZoom,
		DefaultAppearance:   cfg.DefaultAppearance,
		MaxTabs:             cfg.MaxTabsDaemon,
		WorkspaceTabs:       min(cfg.MaxTabsPerWorkspace, cfg.MaxTabsDaemon),
		IdleTimeout:         cfg.IdleTabTimeout,
		FinishedTimeout:     cfg.FinishedTabTimeout,
		HumanControlTimeout: cfg.HumanControlTimeout,
		Installer:           snapshot.installer,
	}
}

func (s *browserSettings) launchConfig() headless.LaunchConfig {
	snapshot := s.active.Load()
	return headless.LaunchConfig{
		RenderDensity:       snapshot.config.RenderDensity,
		Installer:           snapshot.installer,
		MaxBrowserProcesses: snapshot.config.MaxBrowserProcesses,
		IdleBrowserTimeout:  snapshot.config.IdleBrowserTimeout,
		DisableSandbox:      !snapshot.config.Sandbox,
	}
}

func (s *browserSettings) sweepInterval() time.Duration {
	cfg := s.active.Load().config
	return max(time.Second, min(10*time.Second, cfg.IdleTabTimeout, cfg.IdleBrowserTimeout, cfg.FinishedTabTimeout))
}

func (s *bootState) browserConfig() compozyconfig.BrowserConfig {
	if s.browser != nil {
		if snapshot := s.browser.settings.active.Load(); snapshot != nil {
			return snapshot.config
		}
	}
	return s.currentConfig().Browser
}
