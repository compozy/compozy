package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func (d *Daemon) bindDeliveryChecks(state *bootState, manager *session.Manager, provider instanceRepositoryProvider) {
	manager.EnableDeliveryChecks(session.DeliveryCheckOptions{
		Runner:  state.backgroundModel,
		Enabled: func() bool { return state.currentConfig().Agents.AlwaysOn.DeliveryCheck },
		Timeout: func() time.Duration { return state.currentConfig().Agents.AlwaysOn.TriageTimeout },
		Publish: func(ctx context.Context, main store.DeliveryMain, id session.PromptRunIdentity, check store.DeliveryCheck) error {
			var hookErr error
			if state.hookDispatcher != nil {
				_, hookErr = state.hookDispatcher.DispatchTurnDeliveryChecked(ctx, hookspkg.TurnDeliveryCheckedPayload{
					TurnPayload: hookspkg.TurnPayload{
						PayloadBase: hookspkg.PayloadBase{
							Event:     hookspkg.HookTurnDeliveryChecked,
							Timestamp: d.now(),
						},
						SessionContext: hookspkg.SessionContext{
							SessionID:   id.SessionID,
							WorkspaceID: main.WorkspaceID,
							ProfileID:   main.ProfileID,
						},
						TurnContext: hookspkg.TurnContext{TurnID: id.TurnID},
					},
					RequestID: check.RequestID, OriginSessionID: check.OriginSessionID, DeliveryState: check.State,
				})
			}
			report, err := deliveryReport(check)
			if err != nil {
				return errors.Join(hookErr, err)
			}
			if _, err := provider.InstanceReports().AppendReport(ctx, main.InstanceID, report); err != nil {
				return errors.Join(hookErr, err)
			}
			return errors.Join(hookErr, publishInstanceReports(ctx, state, "daemon: publish delivery check"))
		},
	})
}

func deliveryReport(check store.DeliveryCheck) (agentinstance.ReportInput, error) {
	kind, detail := "activity", "Delivery state: "+check.State+"."
	if check.State == "unchecked" {
		kind, detail = "delivery_unchecked", "Delivery not checked. The original reply is available."
	}
	payload, err := json.Marshal(
		map[string]string{"reason": "delivery_check", "detail": detail, "delivery_state": check.State,
			"request_id": check.RequestID, "origin_session_id": check.OriginSessionID, "turn_id": check.CheckedTurnID},
	)
	return agentinstance.ReportInput{
		Kind:      kind,
		SourceKey: "turn:delivery:" + check.OriginSessionID + ":" + check.CheckedTurnID,
		Payload:   payload,
	}, err
}
