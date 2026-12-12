package contract

const (
	// VoiceStatusPath reports whether composer dictation is configured.
	VoiceStatusPath = "/api/voice"
	// VoiceTranscriptionPath accepts one recording and returns its transcript.
	VoiceTranscriptionPath = "/api/voice/transcriptions"
	// VoiceLocalModelPath reports, downloads, or removes the model that transcribes in the browser.
	VoiceLocalModelPath = "/api/voice/local-model"
	// VoiceLocalModelFilesPath serves one verified file of that model to the browser.
	VoiceLocalModelFilesPath = "/api/voice/local-model/files/{file}"
)

// Download states of the on-device dictation model.
const (
	VoiceLocalModelAbsent      = "absent"
	VoiceLocalModelDownloading = "downloading"
	VoiceLocalModelReady       = "ready"
	VoiceLocalModelFailed      = "failed"
)

// VoiceStatusResponse tells clients whether to offer dictation and how large a recording may be.
type VoiceStatusResponse struct {
	Enabled  bool  `json:"enabled"`
	MaxBytes int64 `json:"max_bytes"`
	// Language is session.voice.language, so the browser engine transcribes in the configured language.
	Language string `json:"language,omitempty"`
}

// VoiceLocalModelResponse reports the on-device model download.
type VoiceLocalModelResponse struct {
	State           string `json:"state"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	TotalBytes      int64  `json:"total_bytes"`
	Error           string `json:"error,omitempty"`
}

// VoiceTranscriptionResponse carries the text recognized in one recording.
type VoiceTranscriptionResponse struct {
	Text string `json:"text"`
}
