package spec

import "github.com/compozy/compozy/internal/api/contract"

func voiceOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        contract.VoiceStatusPath,
			OperationID: "getVoiceStatus",
			Summary:     "Report whether composer dictation is configured",
			Tags:        []string{specSessionsKey},
			AppAccess:   AppAccessAllowed,
			Transports:  []Transport{TransportHTTP},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Dictation availability", Body: contract.VoiceStatusResponse{}},
			},
		},
		{
			Method:             httpMethodPost,
			Path:               contract.VoiceTranscriptionPath,
			OperationID:        "transcribeVoice",
			Summary:            "Transcribe one recording through the configured speech-to-text endpoint",
			Tags:               []string{specSessionsKey},
			AppAccess:          AppAccessAllowed,
			Transports:         []Transport{TransportHTTP},
			RequestContentType: RequestUploadForm,
			Responses: []ResponseSpec{
				{Status: 200, Description: "Recognized text", Body: contract.VoiceTranscriptionResponse{}},
				{Status: 400, Description: "Invalid or empty recording upload", Body: contract.ErrorPayload{}},
				{Status: 413, Description: "Recording exceeds session.voice.max_bytes", Body: contract.ErrorPayload{}},
				{Status: 502, Description: "Speech-to-text endpoint failed", Body: contract.ErrorPayload{}},
				{Status: 503, Description: "Dictation is not configured", Body: contract.ErrorPayload{}},
				{Status: 504, Description: "Speech-to-text endpoint timed out", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
	}
}
