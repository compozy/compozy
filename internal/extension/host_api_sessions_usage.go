package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func (h *HostAPIHandler) handleSessionsUsage(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	info, err := h.sessionUsageTarget(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	if h.observer == nil {
		return nil, errors.New("extension: observer is not configured")
	}
	stats, err := h.observer.QueryTokenStats(ctx, store.TokenStatsQuery{SessionID: info.ID})
	if err != nil {
		return nil, fmt.Errorf("extension: query session token stats: %w", err)
	}
	usage := observe.AggregateSessionTokenUsage(stats)
	return extensioncontract.SessionUsage{
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		TotalTokens:      usage.TotalTokens,
		TotalCost:        usage.TotalCost,
		CostCurrency:     usage.CostCurrency,
		CostStatus:       usage.CostStatus,
		CostSource:       usage.CostSource,
		TurnCount:        usage.TurnCount,
	}, nil
}

// sessionUsageTarget keeps the workspace binding for workspace-scoped sessions
// and admits a user-scope session only when it belongs to the caller's profile.
func (h *HostAPIHandler) sessionUsageTarget(
	ctx context.Context,
	workspaceRef string,
	sessionID string,
) (*session.Info, error) {
	if strings.TrimSpace(workspaceRef) != "" {
		return h.requireHostAPISessionWorkspace(ctx, workspaceRef, sessionID)
	}
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}
	id := strings.TrimSpace(sessionID)
	info, err := h.sessions.Status(ctx, id)
	if err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			return nil, notFoundRPCError("session", id, err)
		}
		return nil, err
	}
	if info == nil {
		return nil, notFoundRPCError("session", id, session.ErrSessionNotFound)
	}
	if strings.TrimSpace(info.WorkspaceID) != "" {
		return nil, invalidParamsRPCError(
			errors.New("workspace_id is required for a workspace-scoped session"),
		)
	}
	profileID := strings.TrimSpace(info.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	if profileID != hostAPIProfileID(ctx) {
		return nil, notFoundRPCError("session", id, session.ErrSessionNotFound)
	}
	return info, nil
}
