package spec

import "github.com/compozy/compozy/internal/api/contract"

func voiceOperations() []OperationSpec {
	return append([]OperationSpec{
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
	}, voiceLocalModelOperations()...)
}

// voiceLocalModelOperations cover the model the browser runs when no endpoint is configured.
func voiceLocalModelOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        contract.VoiceLocalModelPath,
			OperationID: "getVoiceLocalModel",
			Summary:     "Report the on-device dictation model download",
			Tags:        []string{specSessionsKey},
			AppAccess:   AppAccessDenied,
			Transports:  []Transport{TransportHTTP},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Download state", Body: contract.VoiceLocalModelResponse{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        contract.VoiceLocalModelPath,
			OperationID: "downloadVoiceLocalModel",
			Summary:     "Start downloading the on-device dictation model, verified against pinned digests",
			Tags:        []string{specSessionsKey},
			AppAccess:   AppAccessDenied,
			Transports:  []Transport{TransportHTTP},
			Responses: []ResponseSpec{
				{
					Status:      202,
					Description: "Download running or already complete",
					Body:        contract.VoiceLocalModelResponse{},
				},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodDelete,
			Path:        contract.VoiceLocalModelPath,
			OperationID: "removeVoiceLocalModel",
			Summary:     "Stop the download and delete the on-device dictation model",
			Tags:        []string{specSessionsKey},
			AppAccess:   AppAccessDenied,
			Transports:  []Transport{TransportHTTP},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Model removed", Body: contract.VoiceLocalModelResponse{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        contract.VoiceLocalModelFilesPath,
			OperationID: "readVoiceLocalModelFile",
			Summary:     "Serve one verified file of the on-device dictation model",
			Tags:        []string{specSessionsKey},
			AppAccess:   AppAccessDenied,
			Transports:  []Transport{TransportHTTP},
			Parameters:  []ParameterSpec{pathParam("file", "Manifest file name; its slashes are path segments")},
			Responses: []ResponseSpec{
				{
					Status:      200,
					Description: specFileBytesText,
					Body:        binaryResponse{},
					ContentType: specBinaryContentType,
				},
				{Status: 404, Description: "Not a model file", Body: contract.ErrorPayload{}},
				{Status: 409, Description: "Model not downloaded", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
	}
}
