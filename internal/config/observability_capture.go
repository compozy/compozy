package config

import "time"

// CaptureConfig controls automatic, daemon-wide profiling.
type CaptureConfig struct {
	Enabled    bool          `toml:"enabled"`
	CPUPercent int           `toml:"cpu_percent"`
	Sustained  time.Duration `toml:"sustained"`
	Seconds    int           `toml:"seconds"`
	Heap       bool          `toml:"heap"`
	Cooldown   time.Duration `toml:"cooldown"`
	MaxCount   int           `toml:"max_count"`
	MaxBytes   int64         `toml:"max_bytes"`
}

type captureOverlay struct {
	Enabled    *bool          `toml:"enabled"`
	CPUPercent *int           `toml:"cpu_percent"`
	Sustained  *time.Duration `toml:"sustained"`
	Seconds    *int           `toml:"seconds"`
	Heap       *bool          `toml:"heap"`
	Cooldown   *time.Duration `toml:"cooldown"`
	MaxCount   *int           `toml:"max_count"`
	MaxBytes   *int64         `toml:"max_bytes"`
}

func (o captureOverlay) apply(dst *CaptureConfig) {
	applyOptional(o.Enabled, &dst.Enabled)
	applyOptional(o.CPUPercent, &dst.CPUPercent)
	applyOptional(o.Sustained, &dst.Sustained)
	applyOptional(o.Seconds, &dst.Seconds)
	applyOptional(o.Heap, &dst.Heap)
	applyOptional(o.Cooldown, &dst.Cooldown)
	applyOptional(o.MaxCount, &dst.MaxCount)
	applyOptional(o.MaxBytes, &dst.MaxBytes)
}

func defaultCaptureConfig() CaptureConfig {
	return CaptureConfig{
		CPUPercent: 80,
		Sustained:  10 * time.Second,
		Seconds:    10,
		Cooldown:   5 * time.Minute,
		MaxCount:   5,
		MaxBytes:   256 << 20,
	}
}

func (c CaptureConfig) Validate() error {
	switch {
	case c.CPUPercent < 1 || c.CPUPercent > 100000:
		return ObservabilitySettingError("observability.capture.cpu_percent must be between 1 and 100000")
	case c.Sustained < time.Second || c.Sustained > time.Hour:
		return ObservabilitySettingError("observability.capture.sustained must be between 1s and 1h")
	case c.Seconds < 1 || c.Seconds > 120:
		return ObservabilitySettingError("observability.capture.seconds must be between 1 and 120")
	case c.Cooldown < time.Second || c.Cooldown > 24*time.Hour:
		return ObservabilitySettingError("observability.capture.cooldown must be between 1s and 24h")
	case c.MaxCount < 1 || c.MaxCount > 100:
		return ObservabilitySettingError("observability.capture.max_count must be between 1 and 100")
	case c.MaxBytes < 1<<20 || c.MaxBytes > 1<<30:
		return ObservabilitySettingError("observability.capture.max_bytes must be between 1048576 and 1073741824")
	}
	return nil
}
