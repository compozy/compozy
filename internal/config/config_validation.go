package config

import (
	"errors"
	"fmt"

	"strings"
)

// Validate ensures the loaded configuration is internally consistent.
func (c *Config) Validate() error {
	return c.validateWithEnv(processEnvLookup)
}

func (c *Config) validateWithEnv(lookup envLookup) error {
	if c == nil {
		return errors.New("config is required")
	}
	if err := c.Credentials.validate(); err != nil {
		return err
	}
	if err := c.validateCore(); err != nil {
		return err
	}
	if err := c.validateFeatures(lookup); err != nil {
		return err
	}
	if err := c.ProviderProxy.Validate(); err != nil {
		return fmt.Errorf("validate provider proxy: %w", err)
	}
	if err := c.ProviderUsage.Validate(c.Providers); err != nil {
		return err
	}
	if err := c.validateProviders(); err != nil {
		return err
	}
	return nil
}

func (c *Config) validateCore() error {
	if err := c.validateSurfaces(); err != nil {
		return err
	}
	c.CmdPalette.normalizeFallbackTargets()
	if err := c.CmdPalette.Validate(); err != nil {
		return err
	}
	if err := c.Defaults.Validate(); err != nil {
		return err
	}
	if err := c.Limits.Validate(); err != nil {
		return err
	}
	if err := c.Session.Validate(); err != nil {
		return err
	}
	if err := c.Permissions.Validate(); err != nil {
		return err
	}
	if err := c.MCP.Validate(); err != nil {
		return err
	}
	if err := c.Roles.Validate("roles", c); err != nil {
		return err
	}
	if err := rejectConfiguredMCPReferences(c.MCPServers); err != nil {
		return err
	}
	for i, server := range c.MCPServers {
		if err := server.Validate(fmt.Sprintf("mcp_servers[%d]", i)); err != nil {
			return err
		}
	}
	return errors.Join(c.Computers.Validate(), c.Remote.Validate())
}

// validateSurfaces checks the sections that configure the daemon and its clients.
func (c *Config) validateSurfaces() error {
	for _, validate := range []func() error{
		c.Cases.Validate,
		c.Subagents.Validate,
		c.Daemon.Validate,
		c.HTTP.Validate,
		c.App.Validate,
		c.Shell.Validate,
		c.Desktop.Validate,
		c.WindowManager.Validate,
		c.NativeApps.Validate,
		c.Browser.Validate,
		c.Terminal.Validate,
	} {
		if err := validate(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) validateProviders() error {
	for name := range c.Providers {
		if c.IsProviderDisabled(name) {
			continue
		}
		if _, err := c.ResolveProvider(name); err != nil {
			return err
		}
	}
	if provider := strings.TrimSpace(c.Defaults.Provider); provider != "" {
		if _, err := c.ResolveProvider(provider); err != nil {
			return err
		}
	}

	return c.validateDefaultProviderEnabled()
}

// Validate ensures the default agent setting is present and valid, and that
// the session runtime defaults refine a configured provider.
func (c DefaultsConfig) Validate() error {
	if strings.TrimSpace(c.Agent) == "" {
		return ValidationError{Path: configDefaultsAgentPath, Message: "is required"}
	}
	if err := validateAgentNameAtPath(c.Agent, configDefaultsAgentPath); err != nil {
		return err
	}
	if err := ValidateTimezone(configDefaultsTimezonePath, c.Timezone); err != nil {
		return err
	}
	return c.validateSessionRuntime()
}
