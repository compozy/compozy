package config

import "time"

const nativeAppsConfigKey = "native_apps"

type NativeAppsConfig struct {
	Enabled       bool          `toml:"enabled"`
	OperatorQuiet time.Duration `toml:"operator_quiet"`
	ActionTimeout time.Duration `toml:"action_timeout"`
}

func (c NativeAppsConfig) Validate() error {
	if c.OperatorQuiet < time.Second || c.OperatorQuiet > time.Minute {
		return ValidationError{Path: "native_apps.operator_quiet", Message: "Use a duration from 1s to 60s."}
	}
	if c.ActionTimeout < 5*time.Second || c.ActionTimeout > 2*time.Minute {
		return ValidationError{Path: "native_apps.action_timeout", Message: "Use a duration from 5s to 120s."}
	}
	return nil
}

type nativeAppsOverlay struct {
	Enabled       *bool          `toml:"enabled"`
	OperatorQuiet *time.Duration `toml:"operator_quiet"`
	ActionTimeout *time.Duration `toml:"action_timeout"`
}

func (o nativeAppsOverlay) apply(dst *NativeAppsConfig) {
	applyOptional(o.Enabled, &dst.Enabled)
	applyOptional(o.OperatorQuiet, &dst.OperatorQuiet)
	applyOptional(o.ActionTimeout, &dst.ActionTimeout)
}
