package settings

import (
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const sectionsVoiceKey = "voice"

// diffVoiceSettings names the [session.voice] keys a General save would change.
func diffVoiceSettings(current compozyconfig.SessionVoiceConfig, desired *compozyconfig.SessionVoiceConfig) []string {
	if desired == nil || current == *desired {
		return nil
	}
	prefix := sectionsSessionKey + "." + sectionsVoiceKey + "."
	var changed []string
	if current.Endpoint != desired.Endpoint {
		changed = append(changed, prefix+"endpoint")
	}
	if current.Model != desired.Model {
		changed = append(changed, prefix+"model")
	}
	if current.Language != desired.Language {
		changed = append(changed, prefix+"language")
	}
	if current.Timeout != desired.Timeout {
		changed = append(changed, prefix+"timeout")
	}
	if current.MaxBytes != desired.MaxBytes {
		changed = append(changed, prefix+"max_bytes")
	}
	if current.Live != desired.Live {
		changed = append(changed, prefix+"live")
	}
	return changed
}

// applyVoiceSettings writes [session.voice]. An empty endpoint or language removes the key, so
// clearing the endpoint turns dictation off and clearing the language returns to auto-detect.
func applyVoiceSettings(editor *compozyconfig.OverlayEditor, voice compozyconfig.SessionVoiceConfig) error {
	path := func(key string) []string { return []string{sectionsSessionKey, sectionsVoiceKey, key} }
	if err := setOrDeleteValue(editor, path("endpoint"), voice.Endpoint); err != nil {
		return err
	}
	if err := setOrDeleteValue(editor, path("language"), voice.Language); err != nil {
		return err
	}
	return applyValueUpdates(editor, []struct {
		path  []string
		value any
	}{
		{path: path("model"), value: voice.Model},
		{path: path("timeout"), value: voice.Timeout.String()},
		{path: path("max_bytes"), value: voice.MaxBytes},
		{path: path("live"), value: voice.Live},
	})
}
