package swarm

import (
	"context"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	agentDailyLimit    = "daily_budget"
	agentDailyRecovery = "daily_budget_recovery"
)

// MemberToolIDs returns the concrete IDs that an agent must permit for Swarm members.
func MemberToolIDs() ([]string, error) {
	manifest, err := Describe()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(manifest.Tools))
	for _, tool := range manifest.Tools {
		ids = append(ids, string(tool.ID))
	}
	return ids, nil
}

func memberTools() ([]string, error) {
	ids, err := MemberToolIDs()
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		ids[i] = strings.TrimPrefix(id, "ext__"+Name+"__")
	}
	return ids, nil
}

func (r *statusResult) loadTeam(ctx context.Context, c call) error {
	if !r.instanceLed || r.State == stateFinished || r.ReadOnly {
		return nil
	}
	var lead contracts.SessionStatus
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target(c, r.LeadSessionID), &lead); err != nil {
		return err
	}
	r.applyTeam(lead.InstanceTeam)
	return nil
}

func teamBudgetPaused(team *contracts.AgentInstanceTeam) bool {
	return team != nil && team.State == statePaused &&
		(team.Reason == agentDailyLimit || team.Reason == agentDailyRecovery)
}

func (r *statusResult) applyTeam(team *contracts.AgentInstanceTeam) {
	if !r.instanceLed || team == nil {
		return
	}
	projected := *team
	projected.Limit = min(team.Limit, r.Limits.LiveMembers)
	r.Limits.LiveMembers = projected.Limit
	if teamBudgetPaused(team) {
		r.State, r.PauseCause, r.Stalled = statePaused, team.Reason, false
	} else if r.State == statePaused {
		projected.State, projected.Reason = r.State, r.PauseCause
	}
	r.Team = &projected
}

// A temporary provider limit must not change the route of a new member.
func memberSelection(lead *contracts.SessionStatus) *contracts.PromptRuntimeSelectionPayload {
	if (lead.InstanceTeam != nil || lead.LimitFallback != nil) && lead.Runtime.Requested != nil {
		return lead.Runtime.Requested
	}
	return effectiveSelection(lead.Runtime)
}
