package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// sessionSearchAllLimit keeps the answer of an agent shorter than the answer of the operator.
const sessionSearchAllLimit = 10

type sessionSearchAllInput struct {
	Query       string `json:"q"`
	Workspace   string `json:"workspace,omitempty"`
	Archive     string `json:"archive,omitempty"`
	Badge       string `json:"badge,omitempty"`
	IncludeSelf bool   `json:"include_self,omitzero"`
	Limit       int    `json:"limit,omitzero"`
}

// sessionSearchAll searches the sessions that the same call to the session list can return.
func (n *daemonNativeTools) sessionSearchAll(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionSearchAllInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	catalog, ok := n.deps.Sessions.(core.SessionSearchCatalog)
	if !ok || n.deps.SessionSearch == nil {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "session search is unavailable")
	}
	service := n.deps.SessionSearch()
	if service == nil {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "session search is unavailable")
	}
	workspaceID, err := n.sessionListWorkspaceID(ctx, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	badges, err := session.ParseBadgeFilters([]string{input.Badge})
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	query := session.ListQuery{
		Badges:    badges,
		ReadScope: readScope, WorkspaceID: workspaceID,
		Archive: store.SessionArchiveFilter(strings.TrimSpace(input.Archive)),
	}
	core.ApplySessionSearchDefaults(&query)
	instances, err := n.projectNativeCatalog(ctx, scope, &query)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	request := sessionsearch.Request{Text: input.Query, Limit: cmp.Or(input.Limit, sessionSearchAllLimit)}
	if !input.IncludeSelf {
		request.ExcludeSessionID = scope.SessionID
	}
	answer, err := core.RunSessionSearch(ctx, service, catalog, instances, &query, request)
	if failure, ok := core.SessionSearchFailure(err); ok {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, errors.New(failure.Error))
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload := core.SessionSearchToolPayload(&answer)
	return structuredResult(payload, fmt.Sprintf(
		"%d sessions match by title, %d by message and %d by file or command (index: %s)",
		len(payload.Sessions), len(payload.Messages), len(payload.Targets), payload.Index.State,
	))
}
