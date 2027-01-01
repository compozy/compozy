package delegation

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type ManagerChildren struct{ Manager *session.Manager }

func (m ManagerChildren) Create(ctx context.Context, c *Child) error {
	a := c.Admission
	g, r := &a.Grant, &a.Request.Runtime
	policy := store.SessionPermissionPolicy{
		ToolsMode: store.PermissionList, Tools: g.Tools.Names, Skills: g.Skills.Names,
		MCPServersMode: store.PermissionList, MCPServers: g.MCPServers.Names, AncestorMCPCeiling: &g.MCPServers.Names,
		WorkspacePathsMode: store.PermissionInherit, DelegationApprovals: g.Approvals,
	}
	by := store.SessionStartedBy{Kind: "computer", ComputerID: c.Source, ComputerName: c.ComputerName,
		SessionID: g.SessionID, WorkspaceID: g.WorkspaceID, ProfileID: g.ProfileID, Title: g.Agent}
	origin := workspaceaccess.Origin{Kind: workspaceaccess.ActorRemoteAgent}
	return m.Manager.CreateRemoteChild(ctx, &session.CreateOpts{
		Type:             session.SessionTypeSpawned,
		DesiredSessionID: c.SessionID,
		Workspace:        c.WorkspaceID,
		Worktree:         c.WorktreeID,
		ProfileID:        c.ProfileID,
		AgentName:        r.Agent,
		Provider:         r.Provider,
		Model:            r.Model,
		ReasoningEffort:  r.ReasoningEffort,
		Speed:            speed.Speed(r.Speed),
		ACPOptions:       r.ACPOptions,
		Permissions:      g.Level,
		Origin:           origin,
		Creator: session.Creator{StartedBy: by, Origin: origin, Limits: &store.CreatorLimits{
			Level: string(g.Level), Tools: &g.Tools.Names, PathsMode: store.PermissionInherit}},
		Lineage: &store.SessionLineage{RootSessionID: c.SessionID, SpawnDepth: g.Depth, Kind: store.LineageKindSpawn,
			SpawnRole: store.SubagentSpawnRole, PermissionPolicy: store.FreezePermissionPolicy(policy)},
	})
}

func (m ManagerChildren) Prompt(ctx context.Context, c *Child) error {
	g := &c.Admission.Grant
	return m.Manager.PromptRemoteChild(ctx, c.SessionID, c.MessageID, c.Admission.Request.Task, &acp.PromptOriginMeta{
		Kind: acp.PromptOriginKindSession, ComputerID: c.Source, ComputerName: c.ComputerName,
		SessionID: g.SessionID, WorkspaceID: g.WorkspaceID, ProfileID: g.ProfileID, AgentName: g.Agent, Hop: 1,
	})
}
func (m ManagerChildren) Observe(ctx context.Context, id string) (Result, error) {
	result, err := m.Manager.ObserveRemoteChild(ctx, id)
	return Result(result), err
}
func (m ManagerChildren) Stop(ctx context.Context, id string) error {
	return m.Manager.StopRemoteChild(ctx, id)
}

func (m ManagerChildren) Resume(ctx context.Context, id string) error {
	return m.Manager.ResumeRemoteChild(ctx, id)
}
