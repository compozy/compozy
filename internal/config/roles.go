package config

import (
	"fmt"
	"maps"
	"strings"

	"github.com/compozy/compozy/internal/reasoning"
	"github.com/compozy/compozy/internal/runtimeoption"
	speedpkg "github.com/compozy/compozy/internal/speed"
)

type providerResolver interface {
	ResolveProvider(name string) (ProviderConfig, error)
}

var _ providerResolver = (*Config)(nil)

// RoleName identifies a background runtime role governed by [roles].
type RoleName string

const (
	RoleAutoTitle    RoleName = "auto_title"
	RoleActionReview RoleName = "action_review"
	RoleBackground   RoleName = "background"
)

var allRoleNames = []RoleName{
	RoleAutoTitle,
	RoleActionReview,
	RoleBackground,
}

// RoleNames returns the complete closed role roster.
func RoleNames() []RoleName {
	return append([]RoleName(nil), allRoleNames...)
}

// RolesConfig is the closed [roles] roster.
type RolesConfig struct {
	AutoTitle    RoleConfig `toml:"auto_title"`
	ActionReview RoleConfig `toml:"action_review"`
	Background   RoleConfig `toml:"background"`
}

// CloneRolesConfig returns an ownership-safe copy of the roles configuration.
func CloneRolesConfig(source *RolesConfig) RolesConfig {
	if source == nil {
		return RolesConfig{}
	}
	return RolesConfig{
		AutoTitle:    source.AutoTitle.clone(),
		ActionReview: source.ActionReview.clone(),
		Background:   source.Background.clone(),
	}
}

func cloneRoleFallbacks(source []RoleFallback) []RoleFallback {
	if source == nil {
		return nil
	}
	cloned := make([]RoleFallback, len(source))
	for index, fallback := range source {
		cloned[index] = fallback
		cloned[index].SessionEnv = maps.Clone(fallback.SessionEnv)
		cloned[index].ACPOptions = CloneACPOptionSelections(fallback.ACPOptions)
	}
	return cloned
}

// RoleConfig controls one session-backed role.
type RoleConfig struct {
	Enabled         bool   `toml:"enabled"`
	Agent           string `toml:"agent,omitempty"`
	Provider        string `toml:"provider,omitempty"`
	Model           string `toml:"model,omitempty"`
	ReasoningEffort string `toml:"reasoning_effort,omitempty"`
	// Speed selects normal or Fast execution when the provider advertises it.
	Speed speedpkg.Speed `toml:"speed,omitempty"`
	// ACPOptions selects provider-advertised typed session configuration values.
	ACPOptions    []ACPOptionSelection `toml:"acp_options,omitempty"`
	FallbackChain []RoleFallback       `toml:"fallback_chain,omitempty"`
}

func (c RoleConfig) clone() RoleConfig {
	c.ACPOptions = CloneACPOptionSelections(c.ACPOptions)
	c.FallbackChain = cloneRoleFallbacks(c.FallbackChain)
	return c
}

// RoleFallback is one ordered invocation fallback route.
type RoleFallback struct {
	SessionEnv      SessionEnv           `toml:"session_env,omitempty"      json:"session_env,omitempty"      yaml:"session_env,omitempty"`
	Provider        string               `toml:"provider"                   json:"provider"                   yaml:"provider"`
	Model           string               `toml:"model"                      json:"model"                      yaml:"model"`
	ReasoningEffort string               `toml:"reasoning_effort,omitempty" json:"reasoning_effort,omitempty" yaml:"reasoning_effort,omitempty"`
	Speed           speedpkg.Speed       `toml:"speed,omitempty"            json:"speed,omitempty"            yaml:"speed,omitempty"`
	ACPOptions      []ACPOptionSelection `toml:"acp_options,omitempty"      json:"acp_options,omitempty"      yaml:"acp_options,omitempty"`
	// Command selects the account for this route exactly like providers.<name>.command
	// and agent.command: shell-style quoting, leading NAME=value assignments are private
	// environment forwarded literally, and no shell is launched. Empty inherits.
	Command string `toml:"command,omitempty" json:"command,omitempty" yaml:"command,omitempty"`
}

// DefaultRolesConfig returns routing defaults for the closed role roster.
func DefaultRolesConfig() RolesConfig {
	return RolesConfig{
		AutoTitle:    RoleConfig{Enabled: true},
		ActionReview: RoleConfig{Enabled: true},
		Background:   RoleConfig{Enabled: true},
	}
}

// Validate checks role shape, bounds, and configured provider references.
func (c *RolesConfig) Validate(path string, resolver providerResolver) error {
	if c == nil {
		return fmt.Errorf("%s is required", path)
	}
	if err := c.AutoTitle.validate(path+"."+string(RoleAutoTitle), resolver); err != nil {
		return err
	}
	if err := c.ActionReview.validateBackground(path+"."+string(RoleActionReview), resolver); err != nil {
		return err
	}
	return c.Background.validateBackground(path+"."+string(RoleBackground), resolver)
}

func (c RoleConfig) validateBackground(path string, resolver providerResolver) error {
	if c.Agent != "" || c.Speed != "" || len(c.FallbackChain) != 0 || len(c.ACPOptions) != 0 {
		return fmt.Errorf("%s supports only enabled, provider, model and reasoning_effort", path)
	}
	return c.validate(path, resolver)
}

func (c RoleConfig) validate(path string, resolver providerResolver) error {
	if strings.TrimSpace(c.Agent) != "" {
		if err := validateAgentNameAtPath(c.Agent, path+".agent"); err != nil {
			return err
		}
	}
	if err := validateRoleReasoningEffort(path+".reasoning_effort", c.ReasoningEffort); err != nil {
		return err
	}
	if err := validateAgentSpeed(c.Speed, path+".speed"); err != nil {
		return err
	}
	if err := validateRoleACPOptions(path+".acp_options", c.ACPOptions); err != nil {
		return err
	}
	if err := validateRoleACPOptionConflicts(
		path+".acp_options",
		c.ACPOptions,
		c.Speed,
		c.ReasoningEffort,
	); err != nil {
		return err
	}
	if err := validateRoleProvider(path, c.Provider, resolver); err != nil {
		return err
	}
	return validateRoleFallbacks(path, c.FallbackChain, resolver)
}

func validateRoleProvider(path, providerName string, resolver providerResolver) error {
	providerName = strings.TrimSpace(providerName)
	if providerName == "" {
		return nil
	}
	if resolver == nil {
		return fmt.Errorf("%s.provider resolver is required", path)
	}
	_, err := resolver.ResolveProvider(providerName)
	if err != nil {
		return fmt.Errorf("%s.provider: %w", path, err)
	}
	return nil
}

func validateRoleFallbacks(path string, fallbacks []RoleFallback, resolver providerResolver) error {
	return validateFallbackChain(path+".fallback_chain", fallbacks, resolver, true)
}

func validateRoleACPOptions(path string, options []ACPOptionSelection) error {
	return validateACPOptionSelections(path, options)
}

func validateRoleACPOptionConflicts(
	path string,
	options []ACPOptionSelection,
	speed speedpkg.Speed,
	reasoningEffort string,
) error {
	for _, option := range options {
		semanticID := runtimeoption.SemanticID(option.ID)
		switch semanticID {
		case "fast", "speed", "speedmode":
			if strings.TrimSpace(string(speed)) != "" {
				return fmt.Errorf("%s.%s duplicates speed", path, option.ID)
			}
		case "reasoning", "reasoningeffort", "effort":
			if strings.TrimSpace(reasoningEffort) != "" {
				return fmt.Errorf("%s.%s duplicates reasoning_effort", path, option.ID)
			}
		}
	}
	return nil
}

func validateRoleReasoningEffort(path, value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	if value != strings.TrimSpace(value) || !reasoning.IsValid(value) {
		return &reasoning.InvalidEffortError{Path: path, Value: value}
	}
	return nil
}
