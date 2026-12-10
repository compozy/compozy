package config

const (
	sessionVoiceModelPath    = "session.voice.model"
	sessionVoiceLanguagePath = "session.voice.language"
	sessionVoiceTimeoutPath  = "session.voice.timeout"
	sessionVoiceMaxBytesPath = "session.voice.max_bytes"
	sessionVoiceLivePath     = "session.voice.live"
)

// sessionVoiceToolPathKinds lists the agent-mutable [session.voice] keys. The endpoint is left out on
// purpose: it receives microphone audio, so configPathIsTrustRoot keeps it operator-only.
func sessionVoiceToolPathKinds() map[string]ValueKind {
	return map[string]ValueKind{
		sessionVoiceModelPath:    ConfigValueString,
		sessionVoiceLanguagePath: ConfigValueString,
		sessionVoiceTimeoutPath:  ConfigValueDuration,
		sessionVoiceMaxBytesPath: ConfigValueInt64,
		sessionVoiceLivePath:     ConfigValueBool,
	}
}
