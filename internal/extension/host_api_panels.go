package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
)

type PanelBadgeWriter func(context.Context, string, string, extensioncontract.PanelsBadgeParams) error

func WithHostAPIPanelBadges(writer PanelBadgeWriter) HostAPIOption {
	return func(handler *HostAPIHandler) { handler.panelBadge = writer }
}

func (h *HostAPIHandler) handlePanelsBadge(ctx context.Context, raw json.RawMessage) (any, error) {
	if h.panelBadge == nil {
		return nil, unavailableRPCError(errors.New("session panel badge service is unavailable"))
	}
	var params extensioncontract.PanelsBadgeParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	params.SessionID = strings.TrimSpace(params.SessionID)
	params.Panel = strings.TrimSpace(params.Panel)
	key, bound := hostAPIInstanceKeyFromContext(ctx)
	if !bound || (key.WorkspaceID != "" && key.WorkspaceID != params.WorkspaceID) {
		return nil, invalidParamsRPCError(errors.New("badge workspace must match the extension instance"))
	}
	if params.WorkspaceID == "" || params.SessionID == "" || params.Panel == "" {
		return nil, invalidParamsRPCError(errors.New("workspace_id, session_id and panel are required"))
	}
	if err := h.panelBadge(ctx, key.Name, hostAPIProfileID(ctx), params); err != nil {
		return nil, invalidParamsRPCError(err)
	}
	return extensioncontract.EmptyResult{}, nil
}
