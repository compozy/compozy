package observe

import (
	"context"

	"strings"

	"time"

	"github.com/compozy/compozy/internal/acp"

	"github.com/compozy/compozy/internal/store"
)

func observedEventTimestamp(event acp.AgentEvent, now func() time.Time) time.Time {
	if !event.Timestamp.IsZero() {
		return event.Timestamp
	}
	return now()
}

func (o *Observer) writeObservedEventSummary(
	ctx context.Context,
	sessionID string,
	snapshot observedSession,
	event acp.AgentEvent,
	timestamp time.Time,
) error {
	eventType := strings.TrimSpace(event.Type)
	if o.activityOff && isAgentActivity(eventType) {
		return nil
	}
	correlation := event.Normalize()
	summary := store.EventSummary{
		ProfileID:        snapshot.profileID,
		SessionID:        sessionID,
		WorkspaceID:      snapshot.workspaceID,
		Type:             eventType,
		AgentName:        snapshot.agentName,
		EventCorrelation: correlation,
		ParentSessionID:  snapshot.parentSessionID,
		RootSessionID:    snapshot.rootSessionID,
		SpawnDepth:       snapshot.spawnDepth,
		Summary:          summarizeEvent(event),
		Timestamp:        timestamp,
	}
	var limit int64
	if isAgentActivity(eventType) {
		limit = o.activityMaxBytes
	}
	summary.SetActivityContent(observedEventContent(event), limit)
	return o.recordEventSummary(ctx, snapshot, event, summary)
}

func (o *Observer) writeObservedPermissionLog(
	ctx context.Context,
	sessionID string,
	snapshot observedSession,
	event acp.AgentEvent,
	timestamp time.Time,
) error {
	if strings.TrimSpace(event.Type) != acp.EventTypePermission {
		return nil
	}

	policyUsed := strings.TrimSpace(snapshot.permissionMode)
	if policyUsed == "" {
		o.logger.Warn(
			"observe: skipped permission log without resolved policy",
			"session_id",
			sessionID,
			"agent_name",
			snapshot.agentName,
			"workspace_id",
			snapshot.workspaceID,
		)
		return nil
	}
	decision := strings.TrimSpace(event.Decision)
	if strings.TrimSpace(event.ResolvedByValue()) == "timeout" {
		decision = "expired"
	}
	if decision == "" {
		return nil
	}

	return o.registry.WritePermissionLog(ctx, store.PermissionLogEntry{
		SessionID:  sessionID,
		AgentName:  snapshot.agentName,
		Action:     strings.TrimSpace(event.Action),
		Resource:   strings.TrimSpace(event.Resource),
		Decision:   decision,
		PolicyUsed: policyUsed,
		Timestamp:  timestamp,
	})
}

func (o *Observer) logObservedEventFailure(
	message string,
	sessionID string,
	snapshot observedSession,
	event acp.AgentEvent,
	err error,
) {
	o.logger.Warn(
		message,
		"session_id",
		sessionID,
		"agent_name",
		snapshot.agentName,
		"workspace_id",
		snapshot.workspaceID,
		"event_type",
		event.Type,
		"error",
		err,
	)
}

func normalizeObservedAgentEvent(payload any) (acp.AgentEvent, bool) {
	switch event := payload.(type) {
	case acp.AgentEvent:
		return event, true
	case *acp.AgentEvent:
		if event == nil {
			return acp.AgentEvent{}, false
		}
		return *event, true
	default:
		return acp.AgentEvent{}, false
	}
}
