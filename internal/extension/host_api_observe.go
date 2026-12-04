package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/store"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	observepkg "github.com/compozy/compozy/internal/observe"
)

func (h *HostAPIHandler) handleObserveHealth(ctx context.Context, _ json.RawMessage) (any, error) {
	if h.observer == nil {
		return nil, errors.New("extension: observer is not configured")
	}
	return h.observer.Health(ctx)
}

func (h *HostAPIHandler) handleObserveAutonomy(ctx context.Context, raw json.RawMessage) (any, error) {
	if h.observer == nil {
		return nil, errors.New("extension: observer is not configured")
	}
	var params extensioncontract.AutonomyQuery
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	workspaceID, err := h.resolveRequiredWorkspaceID(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}
	callerProfile := hostAPIProfileID(ctx)
	if requested := strings.TrimSpace(params.ProfileID); requested != "" && requested != callerProfile {
		return nil, invalidParamsRPCError(
			errors.New("profile_id must match the calling profile; scope is forced"),
		)
	}
	return h.observer.QueryAutonomy(
		ctx,
		observepkg.AutonomyQuery{
			WorkspaceID: workspaceID,
			ProfileID:   callerProfile,
			From:        params.From,
			To:          params.To,
		},
	)
}

func (h *HostAPIHandler) handleListLogs(ctx context.Context, raw json.RawMessage) (any, error) {
	if h.observer == nil {
		return nil, errors.New("extension: observer is not configured")
	}

	var params hostAPIListLogsParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	workspaceID, err := h.resolveRequiredWorkspaceID(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}
	profileID := hostAPIProfileID(ctx)

	events, err := h.observer.QueryEvents(ctx, store.EventSummaryQuery{
		ReadScope:     store.ReadScope{ProfileID: profileID},
		WorkspaceID:   workspaceID,
		SessionID:     strings.TrimSpace(params.SessionID),
		AgentName:     strings.TrimSpace(params.AgentName),
		Type:          strings.TrimSpace(params.Type),
		RunID:         strings.TrimSpace(params.RunID),
		ActorKind:     strings.TrimSpace(params.ActorKind),
		ActorID:       strings.TrimSpace(params.ActorID),
		Provider:      strings.TrimSpace(params.Provider),
		Outcome:       strings.TrimSpace(params.Outcome),
		Component:     strings.TrimSpace(params.Component),
		ErrorOnly:     params.ErrorOnly,
		AfterSequence: params.AfterSequence,
		Since:         params.Since,
		Limit:         params.Limit,
	})
	if err != nil {
		return nil, err
	}

	result := make([]hostAPISessionEvent, 0, len(events))
	for _, event := range events {
		result = append(result, hostAPISessionEvent{
			Type:      event.Type,
			Timestamp: event.Timestamp,
			Data: map[string]any{
				hostAPIWorkspaceIDKey: event.WorkspaceID,
				hostAPISessionIDKey:   event.SessionID,
				hostAPIAgentNameKey:   event.AgentName,
				manifestSummaryKey:    event.Summary,
			},
		})
	}

	return result, nil
}
