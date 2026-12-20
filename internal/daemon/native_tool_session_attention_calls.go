package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type operatorNotificationPublisher interface {
	PublishOperatorNotification(context.Context, session.NotifyRequest) (session.NotifyResult, error)
}

type nativeNotifyInput struct {
	Title           string `json:"title"`
	Body            string `json:"body"`
	TargetSessionID string `json:"target_session_id"`
}

func (n *daemonNativeTools) sessionAttentionToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDNotify: {call: n.notifyOperator, availability: availability},
	}
}

func (n *daemonNativeTools) notifyOperator(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeNotifyInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, err := requiredCallerSession(req.ToolID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, "", scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, sessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, err := session.ResolveOperatorNotificationTarget(
		ctx,
		n.deps.Sessions.Status,
		info,
		input.TargetSessionID,
	)
	if err != nil {
		if errors.Is(err, session.ErrInvalidNotification) {
			return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
		}
		return toolspkg.ToolResult{}, fmt.Errorf("daemon: resolve notification target: %w", err)
	}
	publisher, ok := n.deps.Sessions.(operatorNotificationPublisher)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: operator notification service is required")
	}
	result, err := publisher.PublishOperatorNotification(ctx, session.NotifyRequest{
		SessionID:          target.ID,
		RateLimitSessionID: info.ID,
		ProfileID:          target.ProfileID,
		WorkspaceID:        target.WorkspaceID,
		Title:              input.Title,
		Body:               input.Body,
	})
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(map[string]any{
		nativePayloadOutcomeKey: result.Outcome,
		"retry_after_ms":        result.RetryAfterMS,
	}, string(result.Outcome))
}
