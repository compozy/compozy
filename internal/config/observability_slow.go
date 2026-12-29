package config

import "time"

// ObservabilitySlowConfig sets local thresholds independently of OTLP export.
type ObservabilitySlowConfig struct {
	StatementThreshold time.Duration `toml:"statement_threshold"`
	RequestThreshold   time.Duration `toml:"request_threshold"`
}

type observabilitySlowOverlay struct {
	StatementThreshold *time.Duration `toml:"statement_threshold"`
	RequestThreshold   *time.Duration `toml:"request_threshold"`
}

func (o observabilitySlowOverlay) apply(dst *ObservabilitySlowConfig) {
	if o.StatementThreshold != nil {
		dst.StatementThreshold = *o.StatementThreshold
	}
	if o.RequestThreshold != nil {
		dst.RequestThreshold = *o.RequestThreshold
	}
}

func (c ObservabilitySlowConfig) validate() error {
	if c.StatementThreshold < 0 {
		return ObservabilitySettingError("observability.slow.statement_threshold must be zero or positive")
	}
	if c.RequestThreshold < 0 {
		return ObservabilitySettingError("observability.slow.request_threshold must be zero or positive")
	}
	return nil
}
