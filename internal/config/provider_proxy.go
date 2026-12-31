package config

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var providerProxySafePlan = regexp.MustCompile(`^[a-zA-Z0-9_. -]{1,48}$`)

// IsSafeProviderProxyPlan reports whether plan matches the safe proxy account plan shape.
func IsSafeProviderProxyPlan(plan string) bool {
	return strings.TrimSpace(plan) != "" && providerProxySafePlan.MatchString(plan)
}

type ProviderProxyConfig struct {
	Enabled          bool              `toml:"enabled"`
	Kind             string            `toml:"kind"`
	BaseURL          string            `toml:"base_url"`
	ClientKeyRef     string            `toml:"client_key_ref"`
	ManagementKeyRef string            `toml:"management_key_ref"`
	RecheckAccounts  bool              `toml:"recheck_accounts"`
	ResumeSessions   bool              `toml:"resume_sessions"`
	Providers        map[string]string `toml:"providers"`
}

type providerProxyOverlay struct {
	Enabled          bool              `toml:"enabled"`
	Kind             *string           `toml:"kind"`
	BaseURL          string            `toml:"base_url"`
	ClientKeyRef     string            `toml:"client_key_ref"`
	ManagementKeyRef string            `toml:"management_key_ref"`
	RecheckAccounts  *bool             `toml:"recheck_accounts"`
	ResumeSessions   *bool             `toml:"resume_sessions"`
	Providers        map[string]string `toml:"providers"`
}

func DefaultProviderProxyConfig() ProviderProxyConfig {
	return ProviderProxyConfig{Kind: "cliproxyapi", RecheckAccounts: true, ResumeSessions: true}
}

func (o providerProxyOverlay) config() ProviderProxyConfig {
	c := DefaultProviderProxyConfig()
	c.Enabled = o.Enabled
	c.BaseURL = o.BaseURL
	c.ClientKeyRef = o.ClientKeyRef
	c.ManagementKeyRef = o.ManagementKeyRef
	c.Providers = o.Providers
	if o.Kind != nil {
		c.Kind = *o.Kind
	}
	if o.RecheckAccounts != nil {
		c.RecheckAccounts = *o.RecheckAccounts
	}
	if o.ResumeSessions != nil {
		c.ResumeSessions = *o.ResumeSessions
	}
	return c
}

// ProviderProxyOrigin permits cleartext only for literal private addresses and loopback.
func ProviderProxyOrigin(raw string) (private, valid bool) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Hostname() == "" || u.User != nil || u.Path != "" || u.ForceQuery ||
		u.RawQuery != "" ||
		strings.ContainsAny(raw, "#%") ||
		raw != u.Scheme+"://"+u.Host {
		return false, false
	}
	if u.Scheme == urlSchemeHTTPS {
		return false, true
	}
	if u.Scheme != marketplaceSchemeHTTP {
		return false, false
	}
	host := u.Hostname()
	if host == "localhost" {
		return false, true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false, false
	}
	ip = ip.Unmap()
	return ip.IsPrivate(), ip.IsPrivate() || ip.IsLoopback()
}

func (c ProviderProxyConfig) Validate() error {
	invalid := func(field string) error {
		return ValidationError{Path: "provider_proxy." + field, Message: "Invalid provider proxy setting."}
	}
	if c.Kind != "cliproxyapi" && (c.Kind != "" || c.Enabled || c.BaseURL != "") {
		return invalid("kind")
	}
	if _, ok := ProviderProxyOrigin(c.BaseURL); !ok && (c.Enabled || c.BaseURL != "") {
		return invalid("base_url")
	}
	if (c.Enabled || c.ClientKeyRef != "") && !validProviderSecretRef(c.ClientKeyRef) {
		return invalid("client_key_ref")
	}
	if c.ManagementKeyRef != "" && !validProviderSecretRef(c.ManagementKeyRef) {
		return invalid("management_key_ref")
	}
	for id, route := range c.Providers {
		if (id != providerClaudeKey && id != "codex" && id != "agy") || (route != "automatic" && route != "direct") {
			return invalid("providers." + id)
		}
	}
	return nil
}
