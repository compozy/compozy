package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/heartbeat"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// sessionStatus projects one authorized session with health and current profile-owner metadata.
func (n *daemonNativeTools) sessionStatus(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, err := requiredNativeString(req.ToolID, "session_id", input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionWorkspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, sessionWorkspaceID, sessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload, err := core.SessionPayloadWithQueue(
		ctx, n.deps.Sessions, info, n.deps.Config.Session.Spawn.MaxChildren,
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload.StartedBy = n.creatorViewer(scope).StartedBy(ctx, info.StartedBy)
	if resolved.RootMissing {
		payload.Diagnostics = core.MissingWorkspaceDiagnostics(resolved.ID)
	}
	owned, err := core.SessionPayloadsWithProfileOwners(ctx, []contract.SessionPayload{payload}, n.deps.Profiles)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return sessionRecordViews.result(req.View, owned[0])
}

func (n *daemonNativeTools) commandList(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, err := requiredNativeString(req.ToolID, "session_id", input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if _, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, sessionID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, ok := n.deps.Sessions.(core.SessionCommandCatalogManager)
	if !ok {
		return toolspkg.ToolResult{}, nativeCommandDependencyError(
			req.ToolID,
			"session command catalog is unavailable",
		)
	}
	catalog, err := manager.CommandCatalog(ctx, sessionID)
	if err != nil {
		return toolspkg.ToolResult{}, fmt.Errorf(
			"daemon: list commands for session %q: %w",
			sessionID,
			err,
		)
	}
	payload := core.SessionCommandsResponseFromCatalog(catalog)
	return commandListViews.result(req.View, payload)
}

func (n *daemonNativeTools) sessionHealth(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, err := requiredNativeString(req.ToolID, "session_id", input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionWorkspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if _, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, sessionWorkspaceID, sessionID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if n == nil || n.deps == nil || n.deps.SessionHealth == nil {
		return toolspkg.ToolResult{}, errors.New("daemon: session health service is required")
	}
	health, err := n.deps.SessionHealth.GetSessionHealth(ctx, sessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload, err := contract.SessionHealthPayloadFromDomain(health)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := contract.ValidateAuthoredContextRedacted(payload); err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(map[string]any{nativeToolsHealthKey: payload}, string(payload.Health))
}

// agentHeartbeatStatus reads policy and wake state for the agent in the caller Profile.
func (n *daemonNativeTools) agentHeartbeatStatus(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input agentHeartbeatStatusInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID := strings.TrimSpace(input.SessionID)
	if input.IncludeSessionHealth && sessionID == "" {
		return toolspkg.ToolResult{}, nativeInputError(
			req.ToolID,
			errors.New("session_id is required when include_session_health is true"),
		)
	}
	target, err := n.heartbeatStatusTarget(ctx, req.ToolID, scope, &input)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if sessionID != "" {
		if err := n.requireHeartbeatStatusSession(ctx, scope, req.ToolID, target, sessionID); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	status, err := n.deps.HeartbeatStatus.Status(ctx, heartbeat.StatusRequest{
		Target:               target.heartbeatAuthoringTarget(),
		SessionID:            sessionID,
		IncludeSessionHealth: input.IncludeSessionHealth,
		UserScope:            target.workspaceID == "",
	})
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload, err := contract.HeartbeatStatusResponseFromResult(&status)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.IncludeRecentWakeEvents && n.deps.WakeEvents != nil {
		events, err := n.deps.WakeEvents.ListHeartbeatWakeEvents(ctx, heartbeat.WakeEventListQuery{
			ProfileID:   target.profileID,
			WorkspaceID: firstNonEmpty(target.workspaceID, workspaceaccess.UserSelector),
			AgentName:   target.agentName,
			SessionID:   sessionID,
			Limit:       defaultNativeWakeEventLimit,
		})
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		payload.WakeEvents = make([]contract.HeartbeatWakeEventPayload, 0, len(events))
		for _, event := range events {
			converted, convertErr := contract.HeartbeatWakeEventPayloadFromDomain(event)
			if convertErr != nil {
				return toolspkg.ToolResult{}, convertErr
			}
			payload.WakeEvents = append(payload.WakeEvents, converted)
		}
	}
	if err := contract.ValidateAuthoredContextRedacted(payload); err != nil {
		return toolspkg.ToolResult{}, err
	}
	return agentHeartbeatStatusViews.result(req.View, payload)
}

// agentHeartbeatWake requests a Heartbeat wake using the caller Profile and workspace identity.
func (n *daemonNativeTools) agentHeartbeatWake(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input agentHeartbeatWakeInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, err := n.authoredAgentTarget(ctx, req.ToolID, scope.ProfileID, input.WorkspaceID, input.AgentName)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, err := requiredNativeString(req.ToolID, "session_id", input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if _, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, target.workspaceID, sessionID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	source := heartbeat.WakeSource(strings.TrimSpace(input.Source))
	if source == "" {
		source = heartbeat.WakeSourceManual
	}
	if !heartbeat.ValidWakeSource(source) {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, fmt.Errorf(
			"invalid source %q; accepted values: %s",
			source, heartbeat.WakeSourceNames,
		))
	}
	decision, err := n.deps.HeartbeatWake.Wake(ctx, heartbeat.WakeRequest{
		PolicyTarget: new(target.heartbeatAuthoringTarget()),
		ProfileID:    target.profileID,
		WorkspaceID:  target.workspaceID,
		AgentName:    target.agentName,
		SessionID:    sessionID,
		Source:       source,
		DryRun:       input.DryRun,
	})
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload, err := contract.HeartbeatWakeDecisionPayloadFromDomain(decision)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response := contract.HeartbeatWakeResponse{Decision: payload}
	if err := contract.ValidateAuthoredContextRedacted(response); err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(map[string]any{"wake": response}, string(payload.Result))
}

func (n *daemonNativeTools) sessionEvents(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	input, query, err := decodeSessionEventQueryInput(req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionWorkspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, sessionWorkspaceID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	ctx = n.withResolverViewer(ctx, scope)
	events, page, err := readNativeSessionEventPage(
		ctx,
		n.deps.Sessions,
		input.SessionID,
		withNativeSessionLimit(query, nativeSessionEventsDefaultLimit),
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload := n.sessionEventsPayload(ctx, info, events)
	return structuredResult(
		map[string]any{nativeToolsEventsKey: payload, nativeToolsPageKey: page},
		fmt.Sprintf("%d events", len(payload)),
	)
}

func (n *daemonNativeTools) sessionHistory(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	input, query, err := decodeSessionEventQueryInput(req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionWorkspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, sessionWorkspaceID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	ctx = n.withResolverViewer(ctx, scope)
	history, page, err := readNativeSessionHistoryPage(
		ctx,
		n.deps.Sessions,
		info,
		n.deps.Config.Tools.DefaultMaxResultBytes,
		withNativeSessionLimit(query, nativeSessionHistoryDefaultLimit),
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(
		map[string]any{nativeToolsHistoryKey: history, nativeToolsPageKey: page},
		fmt.Sprintf("%d turns", len(history)),
	)
}

func (n *daemonNativeTools) sessionDescribe(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	input, query, err := decodeSessionEventQueryInput(req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	bound, err := n.nativeBoundSession(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	input.SessionID = nativeBoundSessionID(bound, input.SessionID)
	resolved, err := n.nativeResolvedWorkspace(
		ctx,
		req.ToolID,
		nativeBoundWorkspaceRef(bound, input.WorkspaceID),
		scope,
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionWorkspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, sessionWorkspaceID, input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	ctx = n.withResolverViewer(ctx, scope)
	events, eventsPage, err := readNativeSessionEventPage(
		ctx,
		n.deps.Sessions,
		input.SessionID,
		withNativeSessionLimit(query, nativeSessionEventsDefaultLimit),
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	history, historyPage, err := readNativeSessionHistoryPage(
		ctx,
		n.deps.Sessions,
		info,
		n.deps.Config.Tools.DefaultMaxResultBytes,
		withNativeSessionLimit(query, nativeSessionHistoryDefaultLimit),
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	eventPayload := n.sessionEventsPayload(ctx, info, events)
	payload, err := core.SessionPayloadWithQueue(
		ctx, n.deps.Sessions, info, n.deps.Config.Session.Spawn.MaxChildren,
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if resolved.RootMissing {
		payload.Diagnostics = core.MissingWorkspaceDiagnostics(resolved.ID)
	}
	payload.StartedBy = n.creatorViewer(scope).StartedBy(ctx, info.StartedBy)
	grants, err := activeDescribedSessionToolGrants(ctx, n.deps.Sessions, info.ID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return sessionDescribeViews.result(req.View, sessionDescribeResult{
		ToolGrants: grants,
		Session:    payload, Events: eventPayload, EventsPage: eventsPage,
		History: history, HistoryPage: historyPage,
	})
}
