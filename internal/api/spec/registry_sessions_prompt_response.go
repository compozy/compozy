package spec

import "github.com/compozy/compozy/internal/api/contract"

func promptStreamResponse() ResponseSpec {
	response := promptSuccessResponse(200,
		"Prompt accepted or Goal command completed; streams UI message chunks for an active turn",
	)
	response.AdditionalContent = map[string]any{specContentTypeEventStream: contract.PromptStreamChunk{}}
	response.Headers = map[string]ParameterSpec{"x-vercel-ai-ui-message-stream": {
		Kind: specStringKey, Enum: []string{"v1"}, Description: "Present on the event-stream response",
	}}
	return response
}
