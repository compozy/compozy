package compozysdk

import (
	"context"
	"encoding/json"
	"strings"
)

// ToolRequest is passed to a typed tool handler.
type ToolRequest[TInput any] struct {
	Input    TInput
	RawInput json.RawMessage
	Context  ExtensionContext
	Host     *HostAPI
	Session  ExtensionSession
	ToolID   ToolID
	Handler  string
	// SessionID is the caller session, or empty for calls without a session.
	SessionID string
	// InvocationID is the host-assigned invocation, if present.
	InvocationID     string
	Caller           ToolCaller
	SubjectSessionID string
	// TrustedWorkspace is the daemon-authenticated workspace scope for this invocation.
	TrustedWorkspace *ExtensionToolWorkspaceScope
}

// ToolHandlerFunc handles one typed tool request.
type ToolHandlerFunc[TInput any] func(context.Context, ToolRequest[TInput]) (ToolResult, error)

type rawToolRequest struct {
	input            json.RawMessage
	context          ExtensionContext
	toolID           ToolID
	handler          string
	sessionID        string
	invocationID     string
	caller           ToolCaller
	subjectSessionID string
	trustedWorkspace *ExtensionToolWorkspaceScope
}

type clarifyAskWireParams struct {
	InvocationID string   `json:"invocation_id"`
	Question     string   `json:"question"`
	Choices      []string `json:"choices,omitempty"`
	Multiple     bool     `json:"multiple,omitempty"`
}

// AskClarification blocks this tool call until an operator answers or the daemon timeout expires.
func (r ToolRequest[TInput]) AskClarification(
	ctx context.Context,
	question ClarifyQuestion,
) (ClarifyAnswer, error) {
	if r.Host == nil {
		return ClarifyAnswer{}, NewNotInitializedError()
	}
	if strings.TrimSpace(r.InvocationID) == "" {
		return ClarifyAnswer{}, NewInvalidParamsError("tool invocation context is required", nil)
	}
	var answer ClarifyAnswer
	err := r.Host.Request(ctx, HostAPIMethodClarifyAsk, clarifyAskWireParams{
		InvocationID: r.InvocationID,
		Question:     question.Question,
		Choices:      append([]string(nil), question.Choices...),
		Multiple:     question.Multiple,
	}, &answer)
	if err != nil {
		return ClarifyAnswer{}, err
	}
	return answer, nil
}
