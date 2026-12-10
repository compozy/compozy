package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func settingsVoicePayload(value compozyconfig.SessionVoiceConfig) *contract.SettingsVoicePayload {
	return &contract.SettingsVoicePayload{
		Endpoint: value.Endpoint,
		Model:    value.Model,
		Language: value.Language,
		Timeout:  value.Timeout.String(),
		MaxBytes: value.MaxBytes,
		Live:     new(value.Live),
	}
}

// voiceSettingsFromPayload returns nil for an omitted block so the current value is kept.
// Blank model, timeout or max_bytes fall back to the defaults so the form can send only what
// the operator edited.
func voiceSettingsFromPayload(payload *contract.SettingsVoicePayload) (*compozyconfig.SessionVoiceConfig, error) {
	if payload == nil {
		return nil, nil
	}
	voice := compozyconfig.DefaultSessionVoiceConfig()
	voice.Endpoint = strings.TrimSpace(payload.Endpoint)
	voice.Language = strings.TrimSpace(payload.Language)
	if model := strings.TrimSpace(payload.Model); model != "" {
		voice.Model = model
	}
	if raw := strings.TrimSpace(payload.Timeout); raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil {
			return nil, NewSettingsValidationError(fmt.Errorf("general.config.voice.timeout: %w", err))
		}
		voice.Timeout = timeout
	}
	if payload.Live != nil {
		voice.Live = *payload.Live
	}
	if payload.MaxBytes != 0 {
		voice.MaxBytes = payload.MaxBytes
	}
	if err := voice.Validate(); err != nil {
		return nil, NewSettingsValidationError(err)
	}
	return &voice, nil
}
