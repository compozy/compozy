package contract

const (
	// VoiceStatusPath reports whether composer dictation is configured.
	VoiceStatusPath = "/api/voice"
	// VoiceTranscriptionPath accepts one recording and returns its transcript.
	VoiceTranscriptionPath = "/api/voice/transcriptions"
)

// VoiceStatusResponse tells clients whether to offer dictation and how large a recording may be.
type VoiceStatusResponse struct {
	Enabled  bool  `json:"enabled"`
	MaxBytes int64 `json:"max_bytes"`
	// Live asks the composer to re-send the recording while capturing to show interim text.
	Live bool `json:"live"`
}

// VoiceTranscriptionResponse carries the text recognized in one recording.
type VoiceTranscriptionResponse struct {
	Text string `json:"text"`
}
