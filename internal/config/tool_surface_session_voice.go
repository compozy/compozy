package config

const (
	sessionVoiceModelPath    = "session.voice.model"
	sessionVoiceLanguagePath = "session.voice.language"
	sessionVoiceTimeoutPath  = "session.voice.timeout"
	sessionVoiceMaxBytesPath = "session.voice.max_bytes"
	sessionVoiceLivePath     = "session.voice.live"
)

// sessionVoiceToolPathKinds lists agent-mutable [session.voice] keys; the endpoint stays operator-only.
func sessionVoiceToolPathKinds() map[string]ValueKind {
	return map[string]ValueKind{
		sessionVoiceModelPath:    ConfigValueString,
		sessionVoiceLanguagePath: ConfigValueString,
		sessionVoiceTimeoutPath:  ConfigValueDuration,
		sessionVoiceMaxBytesPath: ConfigValueInt64,
		sessionVoiceLivePath:     ConfigValueBool,
	}
}
