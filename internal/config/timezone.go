package config

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	burnttoml "github.com/BurntSushi/toml"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
)

const (
	configAutomationTimezonePath = "automation.timezone"
	// localTimezone loads as the daemon process's zone rather than a named one.
	localTimezone = "Local"
)

// Sources of UserTimezoneFallback.
const (
	TimezoneSourceAutomation = "automation"
	TimezoneSourceHost       = "host"
	TimezoneSourceUTC        = "utc"
)

// UserTimezone returns the IANA zone agents and clients present times in:
// defaults.timezone, else UserTimezoneFallback.
func (c *Config) UserTimezone() string {
	fallback, _ := c.UserTimezoneFallback()
	if c == nil {
		return fallback
	}
	return cmp.Or(strings.TrimSpace(c.Defaults.Timezone), fallback)
}

// UserTimezoneFallback returns the zone UserTimezone resolves to without defaults.timezone, and
// its source: an explicit automation.timezone, else the detected host zone, else UTC.
func (c *Config) UserTimezoneFallback() (string, string) {
	if c != nil {
		if zone := strings.TrimSpace(c.Automation.Timezone); zone != "" {
			return zone, TimezoneSourceAutomation
		}
	}
	if zone := HostTimezone(); zone != "" {
		return zone, TimezoneSourceHost
	}
	return automationpkg.DefaultTimezone, TimezoneSourceUTC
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

// ValidateTimezone accepts an empty (unset) value or a zone time.LoadLocation can load. Loading
// keeps accepting "Local", which earlier releases stored; validateTimezoneWrite refuses new uses.
func ValidateTimezone(path, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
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

// previousTimezoneKeys reads the zone keys of the document before the write tolerantly: a value
// of the wrong type reads as absent, so a write that repairs or removes it is validated as new.
func previousTimezoneKeys(contents []byte) (timezoneKeys, error) {
	var document map[string]any
	if _, err := burnttoml.Decode(string(contents), &document); err != nil {
		return timezoneKeys{}, fmt.Errorf("config: read previous time zone keys: %w", err)
	}
	var keys timezoneKeys
	keys.Defaults.Timezone = timezoneString(document, "defaults")
	keys.Automation.Timezone = timezoneString(document, "automation")
	return keys, nil
}

func timezoneString(document map[string]any, table string) *string {
	section, ok := document[table].(map[string]any)
	if !ok {
		return nil
	}
	value, ok := section["timezone"].(string)
	if !ok {
		return nil
	}
	return &value
}

// validateTimezoneWrite checks the zone values of the document being written before layers merge,
// so a valid higher layer cannot hide an invalid value, and keeps a new or changed
// defaults.timezone in the user config, the only layer the daemon reads it from.
func validateTimezoneWrite(target WriteTarget, before []byte, rendered []byte) error {
	written, err := decodeTimezoneKeys(rendered)
	if err != nil {
		return err
	}
	previous, err := previousTimezoneKeys(before)
	if err != nil {
		return err
	}
	if err := validateWrittenTimezone(
		configDefaultsTimezonePath, written.Defaults.Timezone, previous.Defaults.Timezone,
	); err != nil {
		return err
	}
	if err := validateWrittenTimezone(
		configAutomationTimezonePath, written.Automation.Timezone, previous.Automation.Timezone,
	); err != nil {
		return err
	}
	if target.kind == WriteTargetGlobalConfig || written.Defaults.Timezone == nil {
		return nil
	}
	if previous.Defaults.Timezone != nil && *previous.Defaults.Timezone == *written.Defaults.Timezone {
		return nil
	}
	return ValidationError{
		Path:    configDefaultsTimezonePath,
		Message: "is a user setting; set it at user scope (--scope user)",
	}
}

// validateWrittenTimezone validates one zone key of a written document. An existing "Local" stays
// writable so unrelated edits never fail; setting or changing a key to "Local" is refused.
func validateWrittenTimezone(path string, written *string, previous *string) error {
	if written == nil {
		return nil
	}
	zone := strings.TrimSpace(*written)
	if zone == localTimezone {
		if previous != nil && strings.TrimSpace(*previous) == localTimezone {
			return nil
		}
		return ValidationError{Path: path, Message: `is invalid: "Local" is not an IANA time zone`}
	}
	return ValidateTimezone(path, zone)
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
