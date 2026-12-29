package config

const (
	ErrPyroscopeGlobal = ObservabilitySettingError("observability.pyroscope settings are global-only")
	ErrPyroscopePort   = ObservabilitySettingError("observability.pyroscope.port must be between 1 and 65535")
)

// The client always connects to IPv4 loopback. Configuration can change only the local port.
type ObservabilityPyroscopeConfig struct {
	Enabled bool `toml:"enabled"`
	Port    int  `toml:"port"`
}

func (c ObservabilityPyroscopeConfig) Validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return ErrPyroscopePort
	}
	return nil
}

type observabilityPyroscopeOverlay struct {
	Enabled *bool `toml:"enabled"`
	Port    *int  `toml:"port"`
}

func (o observabilityPyroscopeOverlay) apply(dst *ObservabilityPyroscopeConfig) {
	if o.Enabled != nil {
		dst.Enabled = *o.Enabled
	}
	if o.Port != nil {
		dst.Port = *o.Port
	}
}
