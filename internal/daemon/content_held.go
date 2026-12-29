package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Only a newly committed snapshot emits a notification and an observe-only hook.
func contentHeldObserver(state *bootState, repo *globaldb.InstanceRepo) func(context.Context, contentscan.Item) {
	lifecycle := newInstanceLifecycleHooks(
		state.hookDispatcher,
		instanceDefinitions{workspaces: state.workspaceResolver, profiles: state.profiles},
	)
	return func(ctx context.Context, item contentscan.Item) {
		notifyHeldContent(ctx, state, item)
		if state.hookDispatcher == nil {
			return
		}
		instance, err := repo.Get(ctx, item.InstanceID)
		if err != nil {
			return
		}
		_, err = lifecycle.DispatchAgentInstance(ctx, hooks.AgentInstancePayload{
			PayloadBase: hooks.PayloadBase{Event: hooks.HookAgentInstanceContentHeld, Timestamp: item.CreatedAt},
			SessionContext: hooks.SessionContext{
				ProfileID:   instance.ProfileID,
				WorkspaceID: instance.WorkspaceID,
				SessionID:   instance.MainSessionID,
				AgentName:   instance.AgentName,
				State:       item.State,
			},
			InstanceID:    instance.ID,
			MainSessionID: instance.MainSessionID,
			ContentID:     item.ID,
			Reason:        item.Rule,
		})
		if err != nil {
			state.logger.WarnContext(ctx, "Content hook failed", "instance_id", instance.ID)
		}
	}
}
