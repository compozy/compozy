package config

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionVoiceConfigDefaultsAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should default to dictation off with bounds that validate", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultSessionVoiceConfig()
		if cfg.Enabled() {
			t.Fatalf("DefaultSessionVoiceConfig().Enabled() = true, want false")
		}
		if cfg.Model != DefaultSessionVoiceModel || cfg.Timeout != DefaultSessionVoiceTimeout ||
			cfg.MaxBytes != DefaultSessionVoiceMaxBytes || !cfg.Live {
			t.Fatalf("DefaultSessionVoiceConfig() = %#v", cfg)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("DefaultSessionVoiceConfig().Validate() error = %v", err)
		}
	})

	t.Run("Should accept a local http endpoint", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultSessionVoiceConfig()
		cfg.Endpoint = "http://127.0.0.1:8178/v1/audio/transcriptions"
		if !cfg.Enabled() {
			t.Fatalf("Enabled() = false, want true")
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	})

	cases := []struct {
		name    string
		mutate  func(*SessionVoiceConfig)
		wantErr string
	}{
		{
			name:    "Should reject a zero timeout",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.Timeout = 0 },
			wantErr: "session.voice.timeout",
		},
		{
			name:    "Should reject a timeout longer than the remote bridge waits",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.Timeout = MaxSessionVoiceTimeout + time.Second },
			wantErr: "session.voice.timeout",
		},
		{
			name:    "Should reject a zero size ceiling",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.MaxBytes = 0 },
			wantErr: "session.voice.max_bytes",
		},
		{
			name:    "Should reject a size ceiling too small to cut a part safely",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.MaxBytes = MinSessionVoiceMaxBytes - 1 },
			wantErr: "session.voice.max_bytes",
		},
		{
			name:    "Should reject a size ceiling that would overflow the upload reader",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.MaxBytes = math.MaxInt64 },
			wantErr: "session.voice.max_bytes",
		},
		{
			name:    "Should reject a non-HTTP endpoint",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.Endpoint = "ftp://127.0.0.1/transcribe" },
			wantErr: "session.voice.endpoint",
		},
		{
			name:    "Should reject an endpoint without a host",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.Endpoint = "http:///v1/audio/transcriptions" },
			wantErr: "session.voice.endpoint",
		},
		{
			name:    "Should reject credentials embedded in the endpoint",
			mutate:  func(cfg *SessionVoiceConfig) { cfg.Endpoint = "https://user:secret@stt.example.com/v1" },
			wantErr: "session.voice.endpoint",
		},
		{
			name: "Should reject an empty model when an endpoint is set",
			mutate: func(cfg *SessionVoiceConfig) {
				cfg.Endpoint = "http://127.0.0.1:8178/v1/audio/transcriptions"
				cfg.Model = " "
			},
			wantErr: "session.voice.model",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := DefaultSessionVoiceConfig()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want mention of %q", err, tc.wantErr)
			}
		})
	}

	t.Run("Should overlay every session.voice key from TOML", func(t *testing.T) {
		t.Parallel()
		homePaths, err := ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		cfg := DefaultWithHome(homePaths)
		overlayPath := filepath.Join(t.TempDir(), "overlay.toml")
		writeFile(t, overlayPath, `
[session.voice]
endpoint = "http://127.0.0.1:8178/v1/audio/transcriptions"
model = "large-v3-turbo"
language = "pt"
timeout = "45s"
max_bytes = 1048576
live = false
`)
		if err := ApplyConfigOverlayFile(overlayPath, &cfg); err != nil {
			t.Fatalf("ApplyConfigOverlayFile() error = %v", err)
		}
		got := cfg.Session.Voice
		want := SessionVoiceConfig{
			Endpoint: "http://127.0.0.1:8178/v1/audio/transcriptions",
			Model:    "large-v3-turbo",
			Language: "pt",
			Timeout:  45 * time.Second,
			MaxBytes: 1 << 20,
			Live:     false,
		}
		if got != want {
			t.Fatalf("Session.Voice = %#v, want %#v", got, want)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	})
}
