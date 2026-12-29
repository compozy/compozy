package daemon

import (
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

func bootRepeatGate(state *bootState) tools.RepeatGate {
	manager, ok := state.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	provider, ok := state.registry.(instanceReportRepositoryProvider)
	if !ok {
		return nil
	}
	manager.SetRepeatPolicy(
		func() int { return state.currentConfig().Agents.AlwaysOn.RepeatLimit },
		provider.InstanceReports(),
	)
	return manager.BeginHostedRepeat
}
