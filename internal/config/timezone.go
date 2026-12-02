package config

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	burnttoml "github.com/BurntSushi/toml"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
)

const configAutomationTimezonePath = "automation.timezone"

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

// ValidateTimezone accepts an empty (unset) value or a loadable IANA zone. "Local" loads as the
// daemon process's zone rather than a named one, so it is rejected.
func ValidateTimezone(path, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if value == "Local" {
		return ValidationError{Path: path, Message: `is invalid: "Local" is not an IANA time zone`}
	}
	if _, err := time.LoadLocation(value); err != nil {
		return ValidationError{Path: path, Message: fmt.Sprintf("is invalid: %v", err), Err: err}
	}
	return nil
}

type timezoneKeys struct {
	Defaults struct {
		Timezone *string `toml:"timezone"`
	} `toml:"defaults"`
	Automation struct {
		Timezone *string `toml:"timezone"`
	} `toml:"automation"`
}

func decodeTimezoneKeys(contents []byte) (timezoneKeys, error) {
	var keys timezoneKeys
	if _, err := burnttoml.Decode(string(contents), &keys); err != nil {
		return timezoneKeys{}, fmt.Errorf("config: read time zone keys: %w", err)
	}
	return keys, nil
}

// validateTimezoneWrite checks the zone values of the document being written before layers merge,
// so a valid higher layer cannot hide an invalid value, and keeps a new or changed
// defaults.timezone in the user config, the only layer the daemon reads it from.
func validateTimezoneWrite(target WriteTarget, before []byte, rendered []byte) error {
	written, err := decodeTimezoneKeys(rendered)
	if err != nil {
		return err
	}
	if zone := written.Defaults.Timezone; zone != nil {
		if err := ValidateTimezone(configDefaultsTimezonePath, *zone); err != nil {
			return err
		}
	}
	if zone := written.Automation.Timezone; zone != nil {
		if err := ValidateTimezone(configAutomationTimezonePath, *zone); err != nil {
			return err
		}
	}
	if target.kind == WriteTargetGlobalConfig || written.Defaults.Timezone == nil {
		return nil
	}
	previous, err := decodeTimezoneKeys(before)
	if err != nil {
		return err
	}
	if previous.Defaults.Timezone != nil && *previous.Defaults.Timezone == *written.Defaults.Timezone {
		return nil
	}
	return ValidationError{
		Path:    configDefaultsTimezonePath,
		Message: "is a user setting; set it at user scope (--scope user)",
	}
}

// addAutomationTimezoneView reports the effective schedule zone at automation.timezone, as
// releases before defaults.timezone did, even when the key is unset and inherits.
func addAutomationTimezoneView(cfg *Config, values map[string]any) {
	automation, ok := values["automation"].(map[string]any)
	if !ok {
		return
	}
	automation["timezone"] = cfg.AutomationTimezone()
}
