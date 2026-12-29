package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/hooks"
)

var errDecisionStorage = errors.New("daemon: action decision storage is unavailable")

func alwaysAsk(ctx context.Context, state *bootState, instanceID, subject string) (bool, error) {
	if instanceID == "" || subject == "" {
		return false, nil
	}
	provider, ok := state.registry.(instanceRepositoryProvider)
	if !ok {
		return false, errDecisionStorage
	}
	return provider.Instances().AlwaysAsk(ctx, instanceID, subject)
}

func recordActionDecision(ctx context.Context, state *bootState, d agentinstance.ActionDecision) error {
	if d.InstanceID == "" {
		return nil
	}
	provider, ok := state.registry.(instanceRepositoryProvider)
	if !ok {
		return errDecisionStorage
	}
	d.ToolID = actiongate.RedactText(d.ToolID)
	d.Model = actiongate.RedactText(d.Model)
	d.Reason = actiongate.RedactText(d.Reason)
	d.Summary = actiongate.RedactText(d.Summary)
	if !actiongate.ValidSubject(d.Subject) {
		d.Subject = ""
	}
	saved, err := provider.Instances().RecordActionDecision(ctx, d)
	if err != nil {
		return err
	}
	if saved.DecidedBy == "reviewer" && state.hookDispatcher != nil {
		publishPermissionReview(ctx, state, saved)
	}
	return nil
}

// The observer cannot change a committed decision or prevent the call.
func publishPermissionReview(ctx context.Context, state *bootState, d agentinstance.ActionDecision) {
	info, err := state.sessions.Status(ctx, d.SessionID)
	if err != nil || info == nil {
		state.logger.WarnContext(
			ctx,
			"Cannot resolve the session for the permission review hook",
			"session_id",
			d.SessionID,
		)
		return
	}
	err = state.hookDispatcher.DispatchPermissionReviewed(ctx, hooks.PermissionReviewedPayload{
		PayloadBase:    hooks.PayloadBase{Event: hooks.HookPermissionReviewed, Timestamp: d.CreatedAt},
		SessionContext: hookSessionInfoContext(info), DecisionID: d.ID, InstanceID: d.InstanceID,
		ToolID: d.ToolID, Verdict: d.Verdict, Risk: d.Risk, Reason: d.Reason, Model: d.Model, Summary: d.Summary,
	})
	if err != nil {
		state.logger.WarnContext(ctx, "Cannot dispatch the permission review hook", "decision_id", d.ID)
	}
}
