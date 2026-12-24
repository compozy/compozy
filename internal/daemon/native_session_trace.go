package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

type sessionTraceInput struct {
	Workspace string    `json:"workspace"`
	SessionID string    `json:"session_id"`
	Limit     *int      `json:"limit"`
	Before    string    `json:"before"`
	After     string    `json:"after"`
	Since     time.Time `json:"since"`
	Until     time.Time `json:"until"`
}

func (n *daemonNativeTools) sessionTrace(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionTraceInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	query := transcript.TraceQuery{
		Limit: transcript.DefaultTraceLimit, Before: input.Before, After: input.After,
		Since: input.Since, Until: input.Until,
	}
	if input.Limit != nil {
		query.Limit = *input.Limit
	}
	if err := query.Validate(); err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	id, err := n.nativeSessionInputScope(ctx, scope, req.ToolID, input.Workspace, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionTraceError(req.ToolID, err)
	}
	reader, ok := n.deps.Sessions.(core.SessionTraceReader)
	if !ok {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "session trace is unavailable")
	}
	query.SessionID = id
	page, err := reader.SessionTrace(ctx, query)
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionTraceError(req.ToolID, err)
	}
	calls := 0
	for index := range page.Turns {
		calls += len(page.Turns[index].Calls)
	}
	return structuredResult(page, fmt.Sprintf("%d tool calls in %d turns", calls, len(page.Turns)))
}

func nativeSessionTraceError(id toolspkg.ToolID, err error) error {
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		result := toolspkg.NewToolError("session_not_found", id, "session not found", err)
		result.HTTPStatus = http.StatusNotFound
		return result
	}
	return err
}
