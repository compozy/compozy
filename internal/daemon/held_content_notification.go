package daemon

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/session"
)

// Only a new held row triggers a notice. External text stays in the operator-only preview.
func notifyHeldContent(ctx context.Context, state *bootState, item contentscan.Item) {
	if state == nil || state.agentInstances == nil || state.agentInstances.Store == nil ||
		item.State != daemonHeldState {
		return
	}
	publisher, ok := state.sessions.(operatorNotificationPublisher)
	if !ok {
		return
	}
	instance, err := state.agentInstances.Store.Get(ctx, item.InstanceID)
	if err != nil {
		slog.WarnContext(ctx, "Cannot locate the instance for a held item.", "instance_id", item.InstanceID)
		return
	}
	if state.agentInstances.AfterDisposition != nil {
		state.agentInstances.AfterDisposition(instance)
	}
	if instance.MainSessionID == "" {
		return
	}
	_, err = publisher.PublishOperatorNotification(ctx, session.NotifyRequest{
		Kind: session.NotifyKindSuspiciousContent, SessionID: instance.MainSessionID,
		ProfileID: instance.ProfileID, WorkspaceID: instance.WorkspaceID,
		Title: "Check-in item needs review",
		Body:  "Review the held item in Needs you before you give it to the agent.",
	})
	if err != nil {
		slog.WarnContext(ctx, "Cannot notify the operator about a held item.", "instance_id", item.InstanceID)
	}
}
