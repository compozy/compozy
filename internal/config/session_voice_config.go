package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultSessionVoiceModel is sent as the transcription request's model field.
	DefaultSessionVoiceModel = "whisper-1"
	// DefaultSessionVoiceTimeout bounds one transcription request to the configured endpoint.
	DefaultSessionVoiceTimeout = 2 * time.Minute
	// MaxSessionVoiceTimeout caps one transcription request. The remote computer bridge waits this
	// long for a transcription reply, so a larger value would only fail at the bridge instead.
	MaxSessionVoiceTimeout = 5 * time.Minute
	// DefaultSessionVoiceMaxBytes is the largest recording the daemon forwards for transcription.
	DefaultSessionVoiceMaxBytes int64 = 25 << 20
	// MinSessionVoiceMaxBytes leaves the composer room to cut a part with a safety margin; at
	// 32 kbit/s it holds about a minute of audio.
	MinSessionVoiceMaxBytes int64 = 256 << 10
	// MaxSessionVoiceMaxBytes keeps the upload ceiling far from integer overflow and from holding
	// a whole recording of that size in daemon memory.
	MaxSessionVoiceMaxBytes int64 = 1 << 30
)

// SessionVoiceConfig controls composer dictation through an operator-run speech-to-text endpoint.
// An empty Endpoint keeps dictation off; the daemon never transcribes on its own.
type SessionVoiceConfig struct {
	Endpoint string        `toml:"endpoint"`
	Model    string        `toml:"model"`
	Language string        `toml:"language"`
	Timeout  time.Duration `toml:"timeout"`
	MaxBytes int64         `toml:"max_bytes"`
	// Live re-sends the part being recorded so the composer shows interim text. Each re-send is a
	// full transcription request, which a metered endpoint bills.
	Live bool `toml:"live"`
}

// DefaultSessionVoiceConfig returns dictation disabled with bounded request defaults.
func DefaultSessionVoiceConfig() SessionVoiceConfig {
	return SessionVoiceConfig{
		Model:    DefaultSessionVoiceModel,
		Timeout:  DefaultSessionVoiceTimeout,
		MaxBytes: DefaultSessionVoiceMaxBytes,
		Live:     true,
	}
}

// Enabled reports whether an operator configured a transcription endpoint.
func (c SessionVoiceConfig) Enabled() bool {
	return strings.TrimSpace(c.Endpoint) != ""
}

// Validate ensures a configured endpoint is an absolute HTTP(S) URL and the bounds are positive.
func (c SessionVoiceConfig) Validate() error {
	if c.Timeout <= 0 || c.Timeout > MaxSessionVoiceTimeout {
		return fmt.Errorf(
			"session.voice.timeout must be greater than zero and at most %s: %s", MaxSessionVoiceTimeout, c.Timeout,
		)
	}
	if c.MaxBytes < MinSessionVoiceMaxBytes || c.MaxBytes > MaxSessionVoiceMaxBytes {
		return fmt.Errorf(
			"session.voice.max_bytes must be between %d and %d: %d",
			MinSessionVoiceMaxBytes, MaxSessionVoiceMaxBytes, c.MaxBytes,
		)
	}
	if !c.Enabled() {
		return nil
	}
	if strings.TrimSpace(c.Model) == "" {
		return fmt.Errorf("session.voice.model must not be empty when session.voice.endpoint is set")
	}
	endpoint, err := url.Parse(strings.TrimSpace(c.Endpoint))
	if err != nil {
		return fmt.Errorf("session.voice.endpoint: %w", err)
	}
	if endpoint.Scheme != marketplaceSchemeHTTP && endpoint.Scheme != urlSchemeHTTPS {
		return fmt.Errorf("session.voice.endpoint must use http or https: %q", endpoint.Scheme)
	}
	if endpoint.Host == "" {
		return fmt.Errorf("session.voice.endpoint must include a host")
	}
	if endpoint.User != nil {
		return fmt.Errorf("session.voice.endpoint must not embed credentials")
	}
	return nil
}
