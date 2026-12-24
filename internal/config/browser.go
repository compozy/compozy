package config

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type BrowserRemoteConfig struct {
	Enabled    bool `toml:"enabled"`
	MaxFPS     int  `toml:"max_fps"`
	MaxQuality int  `toml:"max_quality"`
	MaxWidth   int  `toml:"max_width"`
}

type browserRemoteOverlay struct {
	Enabled    *bool `toml:"enabled"`
	MaxFPS     *int  `toml:"max_fps"`
	MaxQuality *int  `toml:"max_quality"`
	MaxWidth   *int  `toml:"max_width"`
}

type BrowserConfig struct {
	StreamMaxFPS         int                 `toml:"stream_max_fps"`
	RenderDensity        int                 `toml:"render_density"`
	Enabled              bool                `toml:"enabled"`
	ExecutablePath       string              `toml:"executable_path"`
	Sandbox              bool                `toml:"sandbox"`
	DefaultRuntime       string              `toml:"default_runtime"`
	MaxTabsPerWorkspace  int                 `toml:"max_tabs_per_workspace"`
	MaxTabsDaemon        int                 `toml:"max_tabs_daemon"`
	MaxBrowserProcesses  int                 `toml:"max_browser_processes"`
	HumanControlTimeout  time.Duration       `toml:"human_control_timeout"`
	FinishedTabTimeout   time.Duration       `toml:"finished_tab_timeout"`
	IdleTabTimeout       time.Duration       `toml:"idle_tab_timeout"`
	IdleBrowserTimeout   time.Duration       `toml:"idle_browser_timeout"`
	DefaultViewport      string              `toml:"default_viewport"`
	DefaultZoom          float64             `toml:"default_zoom"`
	DefaultAppearance    string              `toml:"default_appearance"`
	SearchEngine         string              `toml:"search_engine"`
	CustomSearchURL      string              `toml:"custom_search_url"`
	TerminalOpen         bool                `toml:"terminal_open"`
	LinkTarget           string              `toml:"link_target"`
	JournalRetentionDays int                 `toml:"journal_retention_days"`
	VaultAllowedOrigins  []string            `toml:"vault_allowed_origins"`
	CookieImportEnabled  bool                `toml:"cookie_import_enabled"`
	Remote               BrowserRemoteConfig `toml:"remote"`
}

func DefaultBrowserConfig() BrowserConfig {
	return BrowserConfig{
		StreamMaxFPS:         30,
		RenderDensity:        2,
		DefaultViewport:      "fill",
		DefaultZoom:          1,
		DefaultAppearance:    browserSystem,
		SearchEngine:         "duckduckgo",
		LinkTarget:           "app",
		JournalRetentionDays: 30,
		CookieImportEnabled:  false,
		VaultAllowedOrigins:  []string{},
		Remote:               BrowserRemoteConfig{Enabled: true, MaxFPS: 30, MaxQuality: 60, MaxWidth: 1440},
		Enabled:              true,
		Sandbox:              true,
		DefaultRuntime:       "auto",
		MaxTabsPerWorkspace:  16,
		MaxTabsDaemon:        32,
		MaxBrowserProcesses:  8,
		FinishedTabTimeout:   2 * time.Minute,
		IdleTabTimeout:       30 * time.Minute,
		HumanControlTimeout:  30 * time.Second,
		IdleBrowserTimeout:   5 * time.Minute,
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
	case c.HumanControlTimeout < 5*time.Second || c.HumanControlTimeout > time.Hour:
		return ValidationError{Path: "browser.human_control_timeout", Message: "must be between 5s and 1h"}
	case c.FinishedTabTimeout < 0 || c.FinishedTabTimeout > 24*time.Hour:
		return ValidationError{Path: "browser.finished_tab_timeout", Message: "must be between 0s and 24h"}
	case c.IdleTabTimeout <= 0:
		return ValidationError{Path: "browser.idle_tab_timeout", Message: positiveValueMessage}
	}
	if err := c.validateDisplay(); err != nil {
		return err
	}
	if err := c.validateLinks(); err != nil {
		return err
	}
	c.MaxTabsPerWorkspace = min(c.MaxTabsPerWorkspace, c.MaxTabsDaemon)
	return nil
}

func (c *BrowserConfig) validateStreamSettings() error {
	switch {
	case c.StreamMaxFPS < 1 || c.StreamMaxFPS > 60:
		return ValidationError{Path: "browser.stream_max_fps", Message: "must be between 1 and 60"}
	case c.RenderDensity != 1 && c.RenderDensity != 2:
		return ValidationError{Path: "browser.render_density", Message: "must be 1 or 2"}
	}
	return nil
}

func (c *BrowserConfig) validateDisplay() error {
	if err := c.validateStreamSettings(); err != nil {
		return err
	}
	switch {
	case !validBrowserViewport(c.DefaultViewport):
		return ValidationError{
			Path:    "browser.default_viewport",
			Message: "use fill, preset:<id> or dimensions between 100 and 4096",
		}
	case math.IsNaN(c.DefaultZoom) || c.DefaultZoom < 0.25 || c.DefaultZoom > 5:
		return ValidationError{Path: "browser.default_zoom", Message: "must be between 0.25 and 5"}
	case c.DefaultAppearance != browserSystem && c.DefaultAppearance != "light" && c.DefaultAppearance != "dark":
		return ValidationError{Path: "browser.default_appearance", Message: "use system, light or dark"}
	case c.LinkTarget != "app" && c.LinkTarget != browserSystem:
		return ValidationError{Path: "browser.link_target", Message: "use app or system"}
	case c.JournalRetentionDays <= 0:
		return ValidationError{Path: "browser.journal_retention_days", Message: positiveValueMessage}
	case c.Remote.MaxFPS < 1 || c.Remote.MaxFPS > 30:
		return ValidationError{Path: "browser.remote.max_fps", Message: "must be between 1 and 30"}
	case c.Remote.MaxQuality < 10 || c.Remote.MaxQuality > 90:
		return ValidationError{Path: "browser.remote.max_quality", Message: "must be between 10 and 90"}
	case c.Remote.MaxWidth < 320 || c.Remote.MaxWidth > 2560:
		return ValidationError{Path: "browser.remote.max_width", Message: "must be between 320 and 2560"}
	case c.IdleBrowserTimeout <= 0:
		return ValidationError{Path: "browser.idle_browser_timeout", Message: positiveValueMessage}
	}
	return nil
}

func (c *BrowserConfig) validateLinks() error {
	switch c.SearchEngine {
	case "duckduckgo", "google", "bing", "brave", "kagi":
	case "custom":
		if !strings.Contains(c.CustomSearchURL, "%s") {
			return ValidationError{Path: "browser.custom_search_url", Message: "must contain %s"}
		}
		u, err := url.Parse(strings.ReplaceAll(c.CustomSearchURL, "%s", "query"))
		if err != nil || u.Hostname() == "" || u.User != nil || !isBrowserScheme(u.Scheme) {
			return ValidationError{Path: "browser.custom_search_url", Message: "must be an HTTP or HTTPS URL"}
		}
	default:
		return ValidationError{Path: "browser.search_engine", Message: "unknown search engine"}
	}
	for _, origin := range c.VaultAllowedOrigins {
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" || !isBrowserScheme(u.Scheme) ||
			strings.Contains(u.Host, "*") ||
			origin != u.Scheme+"://"+u.Host {
			return ValidationError{Path: "browser.vault_allowed_origins", Message: "use exact HTTP or HTTPS origins"}
		}
	}
	return nil
}

func isBrowserScheme(scheme string) bool {
	return scheme == marketplaceSchemeHTTP || scheme == urlSchemeHTTPS
}

type browserOverlay struct {
	StreamMaxFPS         *int                  `toml:"stream_max_fps"`
	RenderDensity        *int                  `toml:"render_density"`
	Enabled              *bool                 `toml:"enabled"`
	ExecutablePath       *string               `toml:"executable_path"`
	Sandbox              *bool                 `toml:"sandbox"`
	DefaultRuntime       *string               `toml:"default_runtime"`
	MaxTabsPerWorkspace  *int                  `toml:"max_tabs_per_workspace"`
	MaxTabsDaemon        *int                  `toml:"max_tabs_daemon"`
	MaxBrowserProcesses  *int                  `toml:"max_browser_processes"`
	HumanControlTimeout  *time.Duration        `toml:"human_control_timeout"`
	FinishedTabTimeout   *time.Duration        `toml:"finished_tab_timeout"`
	IdleTabTimeout       *time.Duration        `toml:"idle_tab_timeout"`
	IdleBrowserTimeout   *time.Duration        `toml:"idle_browser_timeout"`
	DefaultViewport      *string               `toml:"default_viewport"`
	DefaultZoom          *float64              `toml:"default_zoom"`
	DefaultAppearance    *string               `toml:"default_appearance"`
	SearchEngine         *string               `toml:"search_engine"`
	CustomSearchURL      *string               `toml:"custom_search_url"`
	TerminalOpen         *bool                 `toml:"terminal_open"`
	LinkTarget           *string               `toml:"link_target"`
	JournalRetentionDays *int                  `toml:"journal_retention_days"`
	VaultAllowedOrigins  *[]string             `toml:"vault_allowed_origins"`
	CookieImportEnabled  *bool                 `toml:"cookie_import_enabled"`
	Remote               *browserRemoteOverlay `toml:"remote"`
}

func (o browserOverlay) Apply(dst *BrowserConfig) {
	applyOptional(o.Enabled, &dst.Enabled)
	applyOptional(o.ExecutablePath, &dst.ExecutablePath)
	applyOptional(o.Sandbox, &dst.Sandbox)
	applyOptional(o.DefaultRuntime, &dst.DefaultRuntime)
	applyOptional(o.MaxTabsPerWorkspace, &dst.MaxTabsPerWorkspace)
	applyOptional(o.MaxTabsDaemon, &dst.MaxTabsDaemon)
	applyOptional(o.StreamMaxFPS, &dst.StreamMaxFPS)
	applyOptional(o.RenderDensity, &dst.RenderDensity)
	applyOptional(o.MaxBrowserProcesses, &dst.MaxBrowserProcesses)
	applyOptional(o.FinishedTabTimeout, &dst.FinishedTabTimeout)
	applyOptional(o.IdleTabTimeout, &dst.IdleTabTimeout)
	applyOptional(o.HumanControlTimeout, &dst.HumanControlTimeout)
	applyOptional(o.IdleBrowserTimeout, &dst.IdleBrowserTimeout)
	applyOptional(o.DefaultViewport, &dst.DefaultViewport)
	applyOptional(o.DefaultZoom, &dst.DefaultZoom)
	applyOptional(o.DefaultAppearance, &dst.DefaultAppearance)
	applyOptional(o.SearchEngine, &dst.SearchEngine)
	applyOptional(o.CustomSearchURL, &dst.CustomSearchURL)
	applyOptional(o.TerminalOpen, &dst.TerminalOpen)
	applyOptional(o.LinkTarget, &dst.LinkTarget)
	applyOptional(o.JournalRetentionDays, &dst.JournalRetentionDays)
	applyOptional(o.VaultAllowedOrigins, &dst.VaultAllowedOrigins)
	applyOptional(o.CookieImportEnabled, &dst.CookieImportEnabled)
	if r := o.Remote; r != nil {
		applyOptional(r.Enabled, &dst.Remote.Enabled)
		applyOptional(r.MaxFPS, &dst.Remote.MaxFPS)
		applyOptional(r.MaxQuality, &dst.Remote.MaxQuality)
		applyOptional(r.MaxWidth, &dst.Remote.MaxWidth)
	}
}

const (
	browserConfigKey        = "browser"
	browserStreamMaxFPSKey  = "stream_max_fps"
	browserRenderDensityKey = "render_density"
	browserSystem           = "system"
)

func browserGlobalPath(path []string) bool {
	return len(path) >= 2 && path[0] == browserConfigKey && profileOverlayPathDenied(path)
}

// Inline TOML tables can hide nested keys from the document path check.
func (o browserOverlay) globalKey() string {
	switch {
	case o.StreamMaxFPS != nil:
		return browserStreamMaxFPSKey
	case o.RenderDensity != nil:
		return browserRenderDensityKey
	case o.VaultAllowedOrigins != nil:
		return "vault_allowed_origins"
	case o.CookieImportEnabled != nil:
		return "cookie_import_enabled"
	case o.Remote != nil:
		return remoteConfigKey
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

var browserViewportPreset = regexp.MustCompile(`^preset:[a-z0-9]+(-[a-z0-9]+)*$`)

func validBrowserViewport(viewport string) bool {
	if viewport == "fill" || browserViewportPreset.MatchString(viewport) {
		return true
	}
	width, height, ok := strings.Cut(viewport, "x")
	if !ok {
		return false
	}
	for _, value := range []string{width, height} {
		n, err := strconv.ParseUint(value, 10, 16)
		if err != nil || n < 100 || n > 4096 {
			return false
		}
	}
	return true
}
