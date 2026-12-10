package config

import "time"

type sessionVoiceOverlay struct {
	Endpoint *string        `toml:"endpoint"`
	Model    *string        `toml:"model"`
	Language *string        `toml:"language"`
	Timeout  *time.Duration `toml:"timeout"`
	MaxBytes *int64         `toml:"max_bytes"`
	Live     *bool          `toml:"live"`
}

func (o sessionVoiceOverlay) Apply(dst *SessionVoiceConfig) {
	if o.Endpoint != nil {
		dst.Endpoint = *o.Endpoint
	}
	if o.Model != nil {
		dst.Model = *o.Model
	}
	if o.Language != nil {
		dst.Language = *o.Language
	}
	if o.Timeout != nil {
		dst.Timeout = *o.Timeout
	}
	if o.MaxBytes != nil {
		dst.MaxBytes = *o.MaxBytes
	}
	if o.Live != nil {
		dst.Live = *o.Live
	}
}
