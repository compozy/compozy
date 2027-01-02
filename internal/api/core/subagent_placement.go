package core

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func supportsPlacement(caps []string, kind string) bool {
	return slices.Contains(caps, computers.PlacementProtocol) &&
		(kind != store.SubagentSpawnRole || slices.Contains(caps, remoteproto.DelegationProtocol))
}

// A named choice bypasses automatic weights and capacity limits. The target still enforces its hard limit.
func (h *BaseHandlers) ProbeSubagent(
	trees *worktree.Service,
) delegation.Probe {
	return func(
		ctx context.Context, g *delegation.Grant, r *delegation.Request,
		d *computers.PlacementDecision, checkout string, reach func(string) bool,
	) error {
		if g.Skills.Mode == store.PermissionList && len(g.Skills.Names) > 0 {
			r.ProjectSkills = h.committedSkills(ctx, trees, g, r, checkout)
		}
		service := h.SubagentPlacementService(g.Level == config.PermissionModeApproveAll)
		p := subagentProbeRequest(g, r)
		if r.Choice == delegation.Automatic {
			p.ProjectComputerID = computers.LocalID
			p.Reach = func(id remoteproto.ComputerID) bool {
				return id == computers.LocalID || reach != nil && reach(string(id))
			}
			choice, err := service.Preview(ctx, p)
			*d = choice
			return err
		}
		probe, cancel := context.WithTimeout(ctx, computers.PlacementTimeout)
		defer cancel()
		candidates, err := service.Candidates(probe, p)
		if err != nil {
			return err
		}
		for _, c := range candidates {
			if c.ComputerID != d.Chosen.ComputerID {
				continue
			}
			if c.State != "computer_disabled" && c.State != "computer_offline" {
				service.Capacity(probe, p, &c)
			}
			if err := namedSubagentReady(c); err != nil {
				return err
			}
			d.Chosen = c
			d.Candidates = []computers.PlacementCandidate{c}
			return nil
		}
		return delegation.NotReady(d.Chosen.Name, "computer_offline")
	}
}

func subagentProbeRequest(g *delegation.Grant, r *delegation.Request) computers.PlacementRequest {
	p := computers.PlacementRequest{
		Kind:          store.SubagentSpawnRole,
		WorkspaceID:   g.WorkspaceID,
		ProfileID:     r.Profile,
		RepositoryKey: r.RepositoryKey,
		Agent:         r.Runtime.Agent,
		Provider:      r.Runtime.Provider,
		Model:         r.Runtime.Model,
		NewWorktree:   true,
		ProbeDeadline: time.Now().Add(computers.PlacementTimeout),
	}
	if g.Skills.Mode == store.PermissionList {
		p.Skills.Required = g.Skills.Names
		p.Skills.InCommit = make(map[string]bool)
		for _, name := range r.ProjectSkills {
			p.Skills.InCommit[name] = true
		}
	} else {
		p.Skills.Optional = g.Skills.Names
	}
	if g.MCPServers.Mode == store.PermissionList {
		p.MCPServers.Required = g.MCPServers.Names
	} else {
		p.MCPServers.Optional = g.MCPServers.Names
	}
	return p
}

func namedSubagentReady(c computers.PlacementCandidate) error {
	switch c.State {
	case computers.Available, computers.AutomaticLimitReached, hostCPUBusy, hostMemoryBusy, hostLowDisk, hostOnBattery:
		if c.WorkspaceID != "" {
			return nil
		}
		c.State = hostProjectMissing
	case computers.UpdateRequired:
		return &delegation.Refusal{Code: "computer_update_required", Computer: c.Name}
	}
	message := fmt.Sprintf("%s cannot run this subagent: %s. Nothing was started.", c.Name, c.State)
	if c.State == "setup_requires_full_access" {
		message = fmt.Sprintf(
			"%s runs a setup command for new worktrees of this project. "+
				"Only a session with Full access can send a subagent there. Nothing was started.",
			c.Name,
		)
	}
	return &session.SubagentError{Code: "computer_not_ready", Message: message}
}

func (h *BaseHandlers) committedSkills(
	ctx context.Context,
	trees *worktree.Service,
	g *delegation.Grant,
	r *delegation.Request,
	checkout string,
) []string {
	if h.SkillsRegistry == nil {
		return nil
	}
	ws, err := resolveWorkspaceAgentProfile(ctx, h.Workspaces, g.WorkspaceID, r.Profile)
	if err != nil {
		return nil
	}
	def, err := h.projectedAgentForSkillScope(ctx, &ws, g.Agent)
	if err != nil || def == nil {
		return nil
	}
	list, err := h.SkillsRegistry.ForAgentDef(ctx, &ws, *def)
	if err != nil {
		return nil
	}
	var names []string
	for _, item := range list {
		if item == nil || !slices.Contains(g.Skills.Names, item.Meta.Name) {
			continue
		}
		path, err := filepath.Rel(ws.RootDir, item.FilePath)
		if err == nil && filepath.IsLocal(path) &&
			trees.HasCommittedFile(ctx, checkout, r.Head, filepath.ToSlash(path)) {
			names = append(names, item.Meta.Name)
		}
	}
	return names
}
