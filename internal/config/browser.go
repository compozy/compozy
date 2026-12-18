package config

import "time"

type BrowserConfig struct {
	Enabled             bool          `toml:"enabled"`
	ExecutablePath      string        `toml:"executable_path"`
	Sandbox             bool          `toml:"sandbox"`
	DefaultRuntime      string        `toml:"default_runtime"`
	MaxTabsPerWorkspace int           `toml:"max_tabs_per_workspace"`
	MaxTabsDaemon       int           `toml:"max_tabs_daemon"`
	MaxBrowserProcesses int           `toml:"max_browser_processes"`
	IdleTabTimeout      time.Duration `toml:"idle_tab_timeout"`
	IdleBrowserTimeout  time.Duration `toml:"idle_browser_timeout"`
}

func DefaultBrowserConfig() BrowserConfig {
	return BrowserConfig{
		Enabled:             true,
		Sandbox:             true,
		DefaultRuntime:      "auto",
		MaxTabsPerWorkspace: 16,
		MaxTabsDaemon:       32,
		MaxBrowserProcesses: 8,
		IdleTabTimeout:      30 * time.Minute,
		IdleBrowserTimeout:  5 * time.Minute,
	}
}

// Validate applies the daemon limit after all overlays have merged.
func (c *BrowserConfig) Validate() error {
	switch {
	case c.DefaultRuntime != "auto" && c.DefaultRuntime != "headless":
		return ValidationError{Path: "browser.default_runtime", Message: "must be auto or headless"}
	case c.MaxTabsPerWorkspace < 1 || c.MaxTabsPerWorkspace > 32:
		return ValidationError{Path: "browser.max_tabs_per_workspace", Message: "must be between 1 and 32"}
	case c.MaxTabsDaemon < 1 || c.MaxTabsDaemon > 64:
		return ValidationError{Path: "browser.max_tabs_daemon", Message: "must be between 1 and 64"}
	case c.MaxBrowserProcesses < 1 || c.MaxBrowserProcesses > 16:
		return ValidationError{Path: "browser.max_browser_processes", Message: "must be between 1 and 16"}
	case c.IdleTabTimeout <= 0:
		return ValidationError{Path: "browser.idle_tab_timeout", Message: "must be greater than zero"}
	case c.IdleBrowserTimeout <= 0:
		return ValidationError{Path: "browser.idle_browser_timeout", Message: "must be greater than zero"}
	}
	c.MaxTabsPerWorkspace = min(c.MaxTabsPerWorkspace, c.MaxTabsDaemon)
	return nil
}

type browserOverlay struct {
	Enabled             *bool          `toml:"enabled"`
	ExecutablePath      *string        `toml:"executable_path"`
	Sandbox             *bool          `toml:"sandbox"`
	DefaultRuntime      *string        `toml:"default_runtime"`
	MaxTabsPerWorkspace *int           `toml:"max_tabs_per_workspace"`
	MaxTabsDaemon       *int           `toml:"max_tabs_daemon"`
	MaxBrowserProcesses *int           `toml:"max_browser_processes"`
	IdleTabTimeout      *time.Duration `toml:"idle_tab_timeout"`
	IdleBrowserTimeout  *time.Duration `toml:"idle_browser_timeout"`
}

func (o browserOverlay) Apply(dst *BrowserConfig) {
	applyOptional(o.Enabled, &dst.Enabled)
	applyOptional(o.ExecutablePath, &dst.ExecutablePath)
	applyOptional(o.Sandbox, &dst.Sandbox)
	applyOptional(o.DefaultRuntime, &dst.DefaultRuntime)
	applyOptional(o.MaxTabsPerWorkspace, &dst.MaxTabsPerWorkspace)
	applyOptional(o.MaxTabsDaemon, &dst.MaxTabsDaemon)
	applyOptional(o.MaxBrowserProcesses, &dst.MaxBrowserProcesses)
	applyOptional(o.IdleTabTimeout, &dst.IdleTabTimeout)
	applyOptional(o.IdleBrowserTimeout, &dst.IdleBrowserTimeout)
}

const browserConfigKey = "browser"

func browserGlobalPath(path []string) bool {
	return len(path) >= 2 && path[0] == browserConfigKey && profileOverlayPathDenied(path)
}

// Inline TOML tables can hide nested keys from the document path check.
func (o browserOverlay) globalKey() string {
	switch {
	case o.ExecutablePath != nil:
		return "executable_path"
	case o.Sandbox != nil:
		return "sandbox"
	case o.MaxTabsDaemon != nil:
		return "max_tabs_daemon"
	case o.MaxBrowserProcesses != nil:
		return "max_browser_processes"
	default:
		return ""
	}
}
