package core

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/workspace"
)

const (
	hostAvailable       = "available"
	hostProjectMissing  = "project_not_found"
	hostAgentMissing    = "agent_unavailable"
	hostProviderMissing = "provider_unavailable"
	hostModelMissing    = "model_unavailable"
	hostSkillMissing    = "skill_unavailable"
	hostMCPMissing      = "mcp_server_unavailable"
)

func (h *BaseHandlers) ReadHostCapacity(c *gin.Context) {
	if _, ok := requireHostOperator(c, remoteproto.ScopeSessions, true); !ok {
		return
	}
	var req contract.HostCapacityRequest
	if err := decodeStrictJSONBody(c, &req); err != nil || strings.TrimSpace(req.RepositoryKey) == "" {
		invalidComputerBody(c)
		return
	}
	c.JSON(http.StatusOK, h.HostCapacity(c.Request.Context(), &req))
}

// HostCapacity reads only local state and never probes a provider or an MCP server.
func (h *BaseHandlers) HostCapacity(
	ctx context.Context,
	req *contract.HostCapacityRequest,
) contract.HostCapacityResponse {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	result := contract.HostCapacityResponse{
		Resources: h.hostResourceSample(ctx), Missing: []contract.HostMissingItem{},
		AbsentSkills: []string{}, AbsentMCPServers: []string{},
	}
	if sampled := result.Resources.SampledAt; !sampled.IsZero() {
		result.SampleAgeMS = new(max(int64(0), h.nowUTC().Sub(sampled).Milliseconds()))
	}
	if !h.localHostSettings().LocalRunAgents {
		addHostMissing(&result, "local_execution_disabled", "")
	}
	if req.RepositoryKey != "" && h.Workspaces != nil {
		result.WorkspaceID = h.localWorkspaceForPlacement(ctx, req.RepositoryKey, req.WorkspaceID)
	}
	var resolved *workspace.ResolvedWorkspace
	selection, err := h.hostProfile(ctx, req.Profile)
	if err == nil && result.WorkspaceID != "" {
		ws, resolveErr := resolveWorkspaceAgentProfile(ctx, h.Workspaces, result.WorkspaceID, selection.ProfileName)
		if resolveErr == nil && ws.ID == result.WorkspaceID {
			resolved = &ws
			result.HasSetupCommand = strings.TrimSpace(ws.Config.Worktrees.SetupCommand) != ""
			result.Resources.DiskAvailable = worktreeDiskAvailable(ws.Config.Worktrees.ResolveRoot(h.HomePaths))
		}
	}
	if result.WorkspaceID == "" {
		addHostMissing(&result, hostProjectMissing, "")
	}
	if err != nil || (result.WorkspaceID != "" && resolved == nil) {
		addHostMissing(&result, "not_permitted", req.Profile)
	}
	h.hostRuntime(ctx, req, selection, resolved, &result)
	switch {
	case ctx.Err() != nil:
		result.State = "no_answer"
	case len(result.Missing) > 0:
		result.State = result.Missing[0].State
	default:
		result.State = hostResourceState(&result.Resources)
	}
	return result
}

func (h *BaseHandlers) hostProfile(ctx context.Context, name string) (resolvedProfileReadScope, error) {
	name = cmp.Or(strings.TrimSpace(name), profileDefaultName)
	if h.Profiles == nil {
		return profileReadScopeWithoutService("", name)
	}
	resolved, err := h.Profiles.Resolve(
		ctx,
		profile.ResolveInput{Flag: name, Lens: profile.Lens{Kind: profile.SelectionLensGlobal}},
	)
	if err != nil {
		return resolvedProfileReadScope{}, err
	}
	return resolvedProfileReadScope{
		ProfileName: resolved.Profile.Name,
		Scope:       profile.ReadScope{ProfileID: resolved.Profile.ID},
	}, nil
}

func addHostMissing(out *contract.HostCapacityResponse, state, name string) {
	out.Missing = append(out.Missing, contract.HostMissingItem{State: state, Name: name})
}

func hostResourceState(r *contract.HostResourcesResponse) string {
	switch {
	case r.OnBattery != nil && *r.OnBattery:
		return hostOnBattery
	case r.DiskAvailable != nil && *r.DiskAvailable < 10_000_000_000:
		return hostLowDisk
	case r.CPUUtil != nil && *r.CPUUtil >= 0.95:
		return "cpu_busy"
	case r.MemAvailable != nil && r.MemTotal != nil && *r.MemTotal > 0 && *r.MemAvailable <= *r.MemTotal/20:
		return "memory_busy"
	case r.Agents.Occupied >= r.Agents.Limit:
		return session.ErrAutomaticLimit.Error()
	default:
		return hostAvailable
	}
}

func (h *BaseHandlers) hostRuntime(
	ctx context.Context,
	req *contract.HostCapacityRequest,
	selection resolvedProfileReadScope,
	ws *workspace.ResolvedWorkspace,
	out *contract.HostCapacityResponse,
) {
	name := req.AgentName
	var def *config.AgentDef
	var runtime config.ResolvedAgent
	if ws != nil {
		name = cmp.Or(req.AgentName, ws.Config.Defaults.Agent)
		candidate, err := h.projectedAgentForSkillScope(ctx, ws, name)
		if err == nil && candidate != nil {
			def = candidate
			runtime, err = ws.Config.ResolveAgent(*def)
			if err != nil {
				addHostMissing(out, hostAgentMissing, name)
			}
		}
	}
	if def == nil && (req.AgentName != "" || ws != nil) {
		addHostMissing(out, hostAgentMissing, name)
	}
	provider := cmp.Or(req.Provider, runtime.Provider)
	model := req.Model
	if model == "" && (req.Provider == "" || req.Provider == runtime.Provider) {
		model = runtime.Model
	}
	if provider != "" {
		if ws == nil || !h.hostProviderReady(ctx, selection, &ws.Config, provider) {
			addHostMissing(out, hostProviderMissing, provider)
		} else if req.Provider != "" {
			out.AccountLabel = h.hostAccountLabel(ctx, selection.Scope.ProfileID, provider)
		}
	}
	if model != "" &&
		(ws == nil || !h.hostModelReady(ctx, selection.Scope.ProfileID, out.WorkspaceID, provider, model)) {
		addHostMissing(out, hostModelMissing, model)
	}
	h.hostToolCatalog(ctx, req, selection.ProfileName, ws, def, out)
}

func (h *BaseHandlers) hostToolCatalog(
	ctx context.Context,
	req *contract.HostCapacityRequest,
	profileName string,
	ws *workspace.ResolvedWorkspace,
	def *config.AgentDef,
	out *contract.HostCapacityResponse,
) {
	var available []*skills.Skill
	var servers []settings.MCPServerItem
	if def != nil {
		if h.SkillsRegistry != nil && len(req.Skills)+len(req.OptionalSkills) > 0 {
			if list, err := h.SkillsRegistry.ForAgentDef(ctx, ws, *def); err == nil {
				available = list
			}
		}
		if h.Settings != nil && len(req.MCPServers)+len(req.OptionalMCPServers) > 0 {
			catalog, err := h.Settings.ListCollection(
				ctx,
				settings.CollectionRequest{
					Collection:          settings.CollectionMCPServers,
					Scope:               settings.ScopeProfile,
					ProfileName:         profileName,
					WorkspaceID:         ws.ID,
					CachedRuntimeStatus: true,
				},
			)
			if err == nil {
				servers = catalog.MCPServers
			}
		}
	}
	hostToolAvailability(req, def, available, servers, out)
}

func hostSkillReady(def *config.AgentDef, available []*skills.Skill, name string, inCommit bool) bool {
	if def == nil || slices.Contains(def.Skills.Disabled, name) {
		return false
	}
	for _, item := range available {
		if item != nil && item.Meta.Name == name {
			return item.Enabled && (!item.Activation.Evaluated || item.Activation.Active)
		}
	}
	return inCommit
}

func hostServerReady(def *config.AgentDef, servers []settings.MCPServerItem, name string) bool {
	if def == nil {
		return false
	}
	for i := range def.MCPServers {
		item := &def.MCPServers[i]
		if item.Name == name && item.Disabled != nil && *item.Disabled {
			return false
		}
	}
	for i := range servers {
		item := &servers[i]
		if item.Name != name {
			continue
		}
		return !item.Disabled && item.CallableInSessions && item.Approval.State != "waiting" &&
			(!item.Approval.Required || item.Approval.State == mcpApprovalAllowed) &&
			(item.AuthStatus == nil || item.AuthStatus.Status == mcpauth.StatusAuthenticated) &&
			item.RuntimeStatus != nil && item.RuntimeStatus.State == settings.MCPServerRuntimeStateReady
	}
	return false
}

func hostToolAvailability(
	req *contract.HostCapacityRequest,
	def *config.AgentDef,
	available []*skills.Skill,
	servers []settings.MCPServerItem,
	out *contract.HostCapacityResponse,
) {
	for _, item := range req.Skills {
		if !hostSkillReady(def, available, item.Name, item.InCommit) {
			addHostMissing(out, hostSkillMissing, item.Name)
		}
	}
	for _, name := range req.MCPServers {
		if !hostServerReady(def, servers, name) {
			addHostMissing(out, hostMCPMissing, name)
		}
	}
	for _, name := range req.OptionalSkills {
		if !hostSkillReady(def, available, name, false) {
			out.AbsentSkills = append(out.AbsentSkills, name)
		}
	}
	for _, name := range req.OptionalMCPServers {
		if !hostServerReady(def, servers, name) {
			out.AbsentMCPServers = append(out.AbsentMCPServers, name)
		}
	}
}

func (h *BaseHandlers) hostProviderReady(
	ctx context.Context,
	selection resolvedProfileReadScope,
	cfg *config.Config,
	name string,
) bool {
	provider, err := cfg.ResolveProvider(name)
	if err != nil || cfg.IsProviderDisabled(name) {
		return false
	}
	overlay, err := h.profileProviderOverlayConfig(ctx, selection, cfg)
	if err != nil {
		return false
	}
	entry, err := h.providerInventoryEntry(ctx, selection, cfg, overlay, name, provider)
	if err != nil || !entry.summary.Enabled || entry.unverified {
		return false
	}
	state := entry.summary.AuthStatus.State
	return state == contract.ProviderAuthStateAuthenticated || state == contract.ProviderAuthStateNone
}

func (h *BaseHandlers) hostModelReady(ctx context.Context, profileID, workspaceID, provider, model string) bool {
	if h.ModelCatalog == nil || provider == "" {
		return false
	}
	models, err := h.ModelCatalog.ListModels(ctx, modelcatalog.ListOptions{
		ProviderID:         provider,
		View:               modelcatalog.CatalogViewAll,
		SkipRefreshIfEmpty: true,
		IncludeStale:       true,
		Now:                h.nowUTC(),
		ExecutionContext: modelcatalog.CatalogExecutionContext{
			Scope:       modelcatalog.ExecutionScopeWorkspace,
			ProfileID:   profileID,
			WorkspaceID: workspaceID,
		},
	})
	if err != nil {
		return false
	}
	for i := range models {
		m := &models[i]
		if m.ProviderID == provider && m.ModelID == model && !m.Hidden && mobileModelAvailable(m) {
			return true
		}
	}
	return false
}

func (h *BaseHandlers) hostAccountLabel(ctx context.Context, profileID, provider string) string {
	if h.ProviderUsage == nil {
		return ""
	}
	usage, err := h.ProviderUsage.Envelope(ctx, profileID)
	if err != nil || !usage.Enabled || usage.ProfileID != profileID {
		return ""
	}
	for i := range usage.Targets {
		target := &usage.Targets[i]
		if target.ProviderID == provider && target.Status == providerusage.StatusOK &&
			target.AccountVerified && target.Account != nil &&
			target.Pool == nil &&
			len(target.Accounts) == 0 &&
			target.Error == nil {
			return providerusage.MaskAccountLabel(target.Account.Label)
		}
	}
	return ""
}
