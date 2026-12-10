package mcp

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/tools"
)

// ComponentRenderer accepts a completed tool call without waiting for the render.
type ComponentRenderer interface {
	RenderForTool(context.Context, ToolComponentRequest)
}

type ToolComponentRequest struct {
	SessionID    string
	ProfileID    string
	WorkspaceID  string
	ToolCallID   string
	HostedCallID string
	ToolID       string
	Structured   json.RawMessage
	TurnID       string
	Binding      tools.ToolComponentBinding
}

func newHostedCallID() string {
	return "hc_" + ulid.Make().String()
}

// HasComponent reports whether completing the transport response will enqueue a render.
func (r HostedCallResponse) HasComponent() bool {
	return r.afterResponse != nil
}

// AfterResponse flushes the daemon's tool response before admitting any render work.
func (r HostedCallResponse) AfterResponse(flush func()) {
	if r.afterResponse == nil {
		return
	}
	flush()
	r.afterResponse()
}

func (s *HostedService) componentAfterResponse(
	ctx context.Context, scope tools.Scope, call tools.CallRequest, result tools.ToolResult, hostedID, turnID string,
) func() {
	if s.componentRenderer == nil || result.Component == nil || result.ComputerID != "" {
		return nil
	}
	if failed, err := hostedToolResultIsError(result); failed || err != nil {
		return nil
	}
	req := ToolComponentRequest{
		SessionID: scope.SessionID, ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID,
		ToolCallID: call.ToolCallID, HostedCallID: hostedID, ToolID: call.ToolID.String(),
		Structured: cloneRaw(result.Structured), TurnID: turnID, Binding: *result.Component,
	}
	return sync.OnceFunc(func() { s.componentRenderer.RenderForTool(ctx, req) })
}
