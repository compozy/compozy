package config

import (
	"errors"
	"time"
)

type AutomationPrechecks struct {
	Enabled          bool   `toml:"enabled"`
	Timeout          string `toml:"timeout"`
	MaxConcurrent    int    `toml:"max_concurrent"`
	MinInterval      string `toml:"min_interval"`
	FailureThreshold int    `toml:"failure_threshold"`
}

func DefaultAutomationPrechecks() AutomationPrechecks {
	return AutomationPrechecks{Enabled: true, Timeout: "30s", MaxConcurrent: 4, MinInterval: "1m", FailureThreshold: 3}
}

func (c AutomationPrechecks) Validate() error {
	timeout, err := time.ParseDuration(c.Timeout)
	if err != nil || timeout < time.Second || timeout > 5*time.Minute {
		return errors.New("automation.prechecks.timeout must be between 1s and 5m")
	}
	interval, err := time.ParseDuration(c.MinInterval)
	if err != nil || interval < 10*time.Second || interval > 24*time.Hour {
		return errors.New("automation.prechecks.min_interval must be between 10s and 24h")
	}
	if c.MaxConcurrent < 1 || c.MaxConcurrent > 32 {
		return errors.New("automation.prechecks.max_concurrent must be between 1 and 32")
	}
	if c.FailureThreshold < 1 || c.FailureThreshold > 20 {
		return errors.New("automation.prechecks.failure_threshold must be between 1 and 20")
	}
	return nil
}

type automationPrechecksOverlay struct {
	Enabled          *bool   `toml:"enabled"`
	Timeout          *string `toml:"timeout"`
	MaxConcurrent    *int    `toml:"max_concurrent"`
	MinInterval      *string `toml:"min_interval"`
	FailureThreshold *int    `toml:"failure_threshold"`
}

func (o *automationPrechecksOverlay) apply(c *AutomationPrechecks) {
	if o == nil {
		return
	}
	if o.Enabled != nil {
		c.Enabled = *o.Enabled
	}
	if o.Timeout != nil {
		c.Timeout = *o.Timeout
	}
	if o.MaxConcurrent != nil {
		c.MaxConcurrent = *o.MaxConcurrent
	}
	if o.MinInterval != nil {
		c.MinInterval = *o.MinInterval
	}
	if o.FailureThreshold != nil {
		c.FailureThreshold = *o.FailureThreshold
	}
}
