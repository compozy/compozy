package browser

import (
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

// LiveConfig holds the defaults for new tabs and the current resource limits.
type LiveConfig struct {
	StreamMaxFPS        int
	HumanControlTimeout time.Duration
	Disabled            bool
	DefaultRuntime      RuntimeKind
	DefaultViewport     string
	DefaultZoom         float64
	DefaultAppearance   string
	MaxTabs             int
	WorkspaceTabs       int
	IdleTimeout         time.Duration
	Installer           *headless.Installer
	FinishedTimeout     time.Duration
}

func (m *Manager) liveConfig() LiveConfig {
	if m.cfg.LiveConfig != nil {
		return m.cfg.LiveConfig()
	}
	return LiveConfig{
		DefaultRuntime:  m.cfg.Runtime.Default,
		DefaultViewport: m.cfg.Media.DefaultViewport,
		MaxTabs:         m.cfg.MaxTabs,
		WorkspaceTabs:   m.cfg.WorkspaceTabs,
		IdleTimeout:     m.cfg.IdleTimeout,
		FinishedTimeout: 2 * time.Minute,
		Installer:       m.cfg.Installer,
	}
}

func browserDisabled() error {
	return failure(ErrorCodeDisabled, "Browser access is disabled.")
}
