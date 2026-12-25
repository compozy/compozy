package core

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const sessionAgentInstancePage = 100

// ListSessionAgentChoices returns the agents of one profile that a session can continue with, and the main
// sessions of its always-on agents. A remote device with only the sessions permission can call it.
func (h *BaseHandlers) ListSessionAgentChoices(c *gin.Context) {
	if h.AgentInstances == nil || h.AgentInstances.Store == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("agent instances unavailable"))
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	profileScope, profileName, err := h.agentResourceProfile(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	resolved, err := h.profileAgentEntries(ctx, profileScope.ProfileID, profileName, agentWorkspaceRef(c))
	if err != nil {
		h.respondError(c, statusForAgentWorkspaceError(err), err)
		return
	}
	instances, err := h.sessionAgentInstanceChoices(ctx, actor, profileScope.ProfileID)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionAgentChoicesResponse{
		Agents: sessionAgentChoices(&resolved), Instances: instances,
	})
}

func sessionAgentChoices(resolved *workspaceAgentEntries) []contract.SessionAgentChoice {
	choices := make([]contract.SessionAgentChoice, 0, len(resolved.Entries))
	for i := range resolved.Entries {
		payload := AgentPayloadFromEntryWithConfig(&resolved.Entries[i], &resolved.Config)
		choices = append(choices, sessionAgentChoice(&payload))
	}
	slices.SortFunc(choices, func(a, b contract.SessionAgentChoice) int { return cmp.Compare(a.Name, b.Name) })
	return choices
}

// sessionAgentChoice copies the named fields only. A new field of the management payload does not reach
// this answer until someone adds it here. The runtime is the resolved one, because a definition can leave
// its provider, model and routes to the configuration.
func sessionAgentChoice(payload *contract.AgentPayload) contract.SessionAgentChoice {
	choice := contract.SessionAgentChoice{
		Name:            payload.Name,
		Label:           payload.Label,
		Kind:            payload.Kind,
		Appearance:      payload.ResolvedAppearance,
		Provider:        payload.Provider,
		Model:           payload.Model,
		ReasoningEffort: payload.ReasoningEffort,
		Speed:           payload.Speed,
	}
	chain := payload.FallbackChain
	if runtime := payload.EffectiveRuntime; runtime != nil && runtime.Provider != "" {
		choice.Provider = runtime.Provider
		choice.Model = runtime.Model
		choice.ReasoningEffort = runtime.ReasoningEffort
		choice.Speed = runtime.Speed
		chain = runtime.FallbackChain
	}
	for _, route := range chain {
		choice.FallbackChain = append(choice.FallbackChain, contract.SessionAgentRoute{
			Provider:        route.Provider,
			Model:           route.Model,
			ReasoningEffort: route.ReasoningEffort,
			Speed:           route.Speed,
		})
	}
	return choice
}

// sessionAgentInstanceChoices reads each instance of the profile that the caller may see.
func (h *BaseHandlers) sessionAgentInstanceChoices(
	ctx context.Context,
	actor workspaceaccess.ActorRef,
	profileID string,
) ([]contract.SessionAgentInstanceChoice, error) {
	query := agentinstance.ListQuery{ProfileID: profileID, AllWorkspaces: true, Limit: sessionAgentInstancePage}
	choices := make([]contract.SessionAgentInstanceChoice, 0)
	for {
		rows, err := h.AgentInstances.Store.List(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if err := h.AgentInstances.Authority.Authorize(ctx, actor, row, "list"); err != nil {
				if errors.Is(err, agentinstance.ErrForbidden) {
					continue
				}
				return nil, err
			}
			choices = append(choices, contract.SessionAgentInstanceChoice{
				ID: row.ID, AgentName: row.AgentName, MainSessionID: row.MainSessionID,
			})
		}
		if len(rows) < query.Limit {
			return choices, nil
		}
		query.AfterID = rows[len(rows)-1].ID
	}
}
