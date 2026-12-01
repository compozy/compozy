package config

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
)

// UserTimezone returns the IANA zone agents and clients present times in:
// defaults.timezone, else an explicit automation.timezone, else the detected
// host zone, else UTC.
func (c *Config) UserTimezone() string {
	if c == nil {
		return cmp.Or(HostTimezone(), automationpkg.DefaultTimezone)
	}
	return cmp.Or(
		strings.TrimSpace(c.Defaults.Timezone),
		strings.TrimSpace(c.Automation.Timezone),
		HostTimezone(),
		automationpkg.DefaultTimezone,
	)
}

// AutomationTimezone returns the IANA zone automation schedules evaluate in:
// an explicit automation.timezone, else defaults.timezone, else UTC. A config
// without either key keeps the UTC schedule zone it had before
// defaults.timezone existed, so upgrades never shift a schedule.
func (c *Config) AutomationTimezone() string {
	if c == nil {
		return automationpkg.DefaultTimezone
	}
	return cmp.Or(
		strings.TrimSpace(c.Automation.Timezone),
		strings.TrimSpace(c.Defaults.Timezone),
		automationpkg.DefaultTimezone,
	)
}

// ValidateTimezone accepts an empty (unset) value or a loadable IANA zone.
func ValidateTimezone(path, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if _, err := time.LoadLocation(value); err != nil {
		return ValidationError{Path: path, Message: fmt.Sprintf("is invalid: %v", err)}
	}
	return nil
}
