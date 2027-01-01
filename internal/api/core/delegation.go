package core

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/store"
)

func (h *BaseHandlers) CheckDelegation(
	ctx context.Context,
	a *delegation.Admission,
	checkout string,
) (delegation.Check, error) {
	r, g := &a.Request, &a.Grant
	req := contract.HostCapacityRequest{RepositoryKey: r.RepositoryKey, Profile: r.Profile,
		AgentName: r.Runtime.Agent, Provider: r.Runtime.Provider, Model: r.Runtime.Model}
	if g.Skills.Mode == store.PermissionList {
		for _, name := range g.Skills.Names {
			req.Skills = append(req.Skills, contract.HostRequiredSkill{
				Name: name, InCommit: slices.Contains(r.ProjectSkills, name)})
		}
	} else {
		req.OptionalSkills = g.Skills.Names
	}
	if g.MCPServers.Mode == store.PermissionList {
		req.MCPServers = g.MCPServers.Names
	} else {
		req.OptionalMCPServers = g.MCPServers.Names
	}
	capacity := h.HostCapacity(ctx, &req)
	if len(capacity.Missing) > 0 {
		missing := capacity.Missing[0]
		return delegation.Check{}, fmt.Errorf("delegation: %s: %s", missing.State, missing.Name)
	}
	scope, err := h.hostProfile(ctx, r.Profile)
	if err != nil {
		return delegation.Check{}, err
	}
	if checkout != "" && len(req.Skills) > 0 {
		ws, err := resolveWorkspaceAgentProfile(ctx, h.Workspaces, capacity.WorkspaceID, scope.ProfileName)
		if err != nil {
			return delegation.Check{}, err
		}
		ws.RootDir = checkout
		ws.Agents, err = config.LoadWorkspaceAgentDefs(checkout, nil, h.HomePaths, scope.ProfileName)
		if err != nil {
			return delegation.Check{}, err
		}
		def, err := h.projectedAgentForSkillScope(ctx, &ws, req.AgentName)
		if err != nil {
			return delegation.Check{}, err
		}
		if def == nil || h.SkillsRegistry == nil {
			return delegation.Check{}, fmt.Errorf("delegation: cannot resolve agent %s", req.AgentName)
		}
		available, err := h.SkillsRegistry.ForAgentDef(ctx, &ws, *def)
		if err != nil {
			return delegation.Check{}, err
		}
		for _, skill := range req.Skills {
			if !hostSkillReady(def, available, skill.Name, false) {
				return delegation.Check{}, fmt.Errorf("delegation: skill %s is unavailable", skill.Name)
			}
		}
	}
	return delegation.Check{ProfileID: scope.Scope.ProfileID, WorkspaceID: capacity.WorkspaceID,
		Setup: capacity.HasSetupCommand, Limit: capacity.Resources.Agents.Limit, AccountLabel: capacity.AccountLabel,
		AbsentSkills: capacity.AbsentSkills, AbsentMCPServers: capacity.AbsentMCPServers}, nil
}
