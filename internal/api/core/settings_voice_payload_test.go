package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestVoiceSettingsFromPayload(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the current value when the block is omitted", func(t *testing.T) {
		t.Parallel()
		got, err := voiceSettingsFromPayload(nil)
		if err != nil || got != nil {
			t.Fatalf("voiceSettingsFromPayload(nil) = %#v, %v; want nil, nil", got, err)
		}
	})

	t.Run("Should trim fields and fill blanks with the defaults", func(t *testing.T) {
		t.Parallel()
		got, err := voiceSettingsFromPayload(&contract.SettingsVoicePayload{
			Endpoint: " http://127.0.0.1:8178/v1/audio/transcriptions ",
			Language: " en ",
		})
		if err != nil {
			t.Fatal(err)
		}
		want := compozyconfig.DefaultSessionVoiceConfig()
		want.Endpoint = "http://127.0.0.1:8178/v1/audio/transcriptions"
		want.Language = "en"
		if got == nil || *got != want {
			t.Fatalf("voiceSettingsFromPayload() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should round-trip through the response payload", func(t *testing.T) {
		t.Parallel()
		value := compozyconfig.SessionVoiceConfig{
			Endpoint: "https://stt.example.test/v1/audio/transcriptions",
			Model:    "whisper-large",
			Language: "pt",
			Timeout:  45 * time.Second,
			MaxBytes: 10 << 20,
		}
		got, err := voiceSettingsFromPayload(settingsVoicePayload(value))
		if err != nil {
			t.Fatal(err)
		}
		if *got != value {
			t.Fatalf("round trip = %#v, want %#v", got, value)
		}
	})

	t.Run("Should reject an invalid endpoint or timeout as a validation error", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			payload contract.SettingsVoicePayload
			message string
		}{
			{contract.SettingsVoicePayload{Endpoint: "ftp://127.0.0.1/transcribe"}, "must use http or https"},
			{
				contract.SettingsVoicePayload{Endpoint: "http://user:secret@127.0.0.1/v1/audio/transcriptions"},
				"must not embed credentials",
			},
			{contract.SettingsVoicePayload{Timeout: "soon"}, "general.config.voice.timeout"},
		} {
			_, err := voiceSettingsFromPayload(&tc.payload)
			if !errors.Is(err, ErrSettingsValidation) {
				t.Fatalf("voiceSettingsFromPayload(%#v) error = %v, want ErrSettingsValidation", tc.payload, err)
			}
			if !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("voiceSettingsFromPayload(%#v) error = %q, want it to mention %q", tc.payload, err, tc.message)
			}
		}
	})
}
