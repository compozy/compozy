package delegation

import (
	"cmp"
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type ManagerChildren struct{ Manager *session.Manager }

func (c *Child) startedBy() store.SessionStartedBy {
	g := &c.Admission.Grant
	return store.SessionStartedBy{Kind: "computer", ComputerID: c.Source, ComputerName: c.ComputerName,
		SessionID: g.SessionID, WorkspaceID: g.WorkspaceID, ProfileID: g.ProfileID, Title: cmp.Or(g.Title, g.Agent)}
}

func (g *Grant) childPolicy() store.SessionPermissionPolicy {
	return store.SessionPermissionPolicy{
		ToolsMode: store.PermissionList, Tools: g.Tools.Names, Skills: g.Skills.Names,
		MCPServersMode: store.PermissionList, MCPServers: g.MCPServers.Names, AncestorMCPCeiling: &g.MCPServers.Names,
		WorkspacePathsMode: store.PermissionInherit, DelegationApprovals: g.Approvals,
	}
}

// The verified grant identifies the parent. Hook declarations belong to the target project and profile.
func (m ManagerChildren) preCreate(ctx context.Context, c *Child, root string) error {
	g, req := &c.Admission.Grant, &c.Admission.Request
	parent := &session.Info{
		ID:          g.SessionID,
		Workspace:   root,
		WorkspaceID: c.WorkspaceID,
		ProfileID:   c.ProfileID,
		AgentName:   g.Agent,
		Lineage:     &store.SessionLineage{RootSessionID: c.SessionID, SpawnDepth: g.Depth - 1},
	}
	row := &store.SessionSubagent{ParentSessionID: g.SessionID, RuntimeAgent: req.Runtime.Agent,
		Title: req.Title, Role: req.Role, TaskChars: req.TaskChars, Isolation: session.SubagentIsolationWorktree}
	policy := g.childPolicy()
	limits, err := m.Manager.RemoteSpawnPolicy(ctx, parent, row, c.WorktreeID, policy, policy)
	if err != nil {
		return err
	}
	return g.restrict(&session.SubagentRequest{Narrowing: limits})
}

func (m ManagerChildren) Create(ctx context.Context, c *Child) error {
	a := c.Admission
	g, r := &a.Grant, &a.Request.Runtime
	policy := g.childPolicy()
	origin := workspaceaccess.Origin{Kind: workspaceaccess.ActorRemoteAgent}
	return m.Manager.CreateRemoteChild(ctx, &session.CreateOpts{
		Type:             session.SessionTypeSpawned,
		DesiredSessionID: c.SessionID,
		Workspace:        c.WorkspaceID,
		Worktree:         c.WorktreeID,
		ProfileID:        c.ProfileID,
		Name:             a.Request.Title,
		AgentName:        r.Agent,
		Provider:         r.Provider,
		Model:            r.Model,
		ReasoningEffort:  r.ReasoningEffort,
		Speed:            speed.Speed(r.Speed),
		ACPOptions:       r.ACPOptions,
		Permissions:      g.Level,
		Origin:           origin,
		Creator: session.Creator{StartedBy: c.startedBy(), Origin: origin, Limits: &store.CreatorLimits{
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
	return Result{
		Status:     result.Status,
		Text:       result.Text,
		Error:      result.Error,
		WaitingFor: result.WaitingFor,
		release:    result.ReleaseCompleted,
	}, err
}
func (m ManagerChildren) Stop(ctx context.Context, id string) error {
	return m.Manager.StopRemoteChild(ctx, id)
}

func (m ManagerChildren) Resume(ctx context.Context, id string) error {
	return m.Manager.ResumeRemoteChild(ctx, id)
}

// A process can stop between session creation and the journal acknowledgment.
func (m ManagerChildren) Exists(ctx context.Context, c *Child) (bool, error) {
	info, err := m.Manager.StoredStatusWithoutInstance(ctx, c.SessionID)
	if errors.Is(err, session.ErrSessionNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info == nil || !info.Lineage.RemoteSubagentRoot(c.SessionID) || info.StartedBy.ComputerID != c.Source ||
		info.StartedBy.SessionID != c.Admission.Grant.SessionID ||
		info.WorktreeID != c.WorktreeID || info.WorkspaceID != c.WorkspaceID {
		return false, errDenied
	}
	return true, nil
}

// RuntimeGeneration identifies a live process for the requested provider and profile.
func (m ManagerChildren) RuntimeGeneration(c *Child) int64 {
	child, ok := m.Manager.Get(c.SessionID)
	if !ok {
		return 0
	}
	info := child.Info()
	if info.RuntimeStatus != session.RuntimeStatusReady || info.ProfileID != c.ProfileID ||
		info.Provider != c.Admission.Request.Runtime.Provider || info.ProviderRoute != session.ProviderRouteDirect {
		return 0
	}
	return info.RuntimeGeneration
}
