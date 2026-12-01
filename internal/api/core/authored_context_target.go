package core

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/soul"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

const authoredAgentProfileLayer = "profile"

// resolveAuthoredAgentTargetForRequest uses the request Profile to locate authored agent resources.
func (h *BaseHandlers) resolveAuthoredAgentTargetForRequest(
	c *gin.Context, workspaceRef, agentName string,
) (authoredAgentTarget, error) {
	scope, profileName, err := h.agentResourceProfile(c)
	if err != nil {
		return authoredAgentTarget{}, err
	}
	return h.resolveAuthoredAgentTargetForProfile(c.Request.Context(), workspaceRef, agentName, scope, profileName)
}

// resolveAuthoredAgentTargetForSession uses the authorized session Profile to locate authored resources.
func (h *BaseHandlers) resolveAuthoredAgentTargetForSession(
	ctx context.Context, info *session.Info,
) (authoredAgentTarget, error) {
	scope := profilepkg.ReadScope{ProfileID: strings.TrimSpace(info.ProfileID)}
	if err := scope.Validate(); err != nil {
		return authoredAgentTarget{}, fmt.Errorf("api: session profile scope: %w", err)
	}
	profileName, err := h.agentResourceProfileNameForScope(ctx, scope)
	if err != nil {
		return authoredAgentTarget{}, err
	}
	return h.resolveAuthoredAgentTargetForProfile(ctx, info.WorkspaceID, info.AgentName, scope, profileName)
}

func (h *BaseHandlers) resolveAuthoredAgentTargetForProfile(
	ctx context.Context,
	workspaceRef string,
	agentName string,
	scope profilepkg.ReadScope,
	profileName string,
) (authoredAgentTarget, error) {
	name := strings.TrimSpace(agentName)
	if name == "" {
		return authoredAgentTarget{}, newAuthoredValidationError("agent_name is required")
	}
	ref := strings.TrimSpace(workspaceRef)
	if ref == "" {
		return authoredAgentTarget{}, newAuthoredValidationError("workspace_id is required")
	}
	if h.Workspaces == nil {
		return authoredAgentTarget{}, workspacepkg.ErrWorkspaceResolverUnavailable
	}
	var resolved workspacepkg.ResolvedWorkspace
	var err error
	if workspacepkg.ParseRef(ref).Kind == workspacepkg.RefUser {
		userResolver, ok := h.Workspaces.(workspacepkg.UserRuntimeResolver)
		if !ok {
			return authoredAgentTarget{}, workspacepkg.ErrUserScopeUnsupported
		}
		resolved, err = userResolver.ResolveUser(ctx, scope.ProfileID)
	} else {
		resolved, err = resolveWorkspaceAgentProfile(ctx, h.Workspaces, ref, profileName)
	}
	if err != nil {
		return authoredAgentTarget{}, err
	}
	root := strings.TrimSpace(resolved.RootDir)
	if root == "" {
		return authoredAgentTarget{}, workspacepkg.ErrWorkspaceRootMissing
	}
	return authoredAgentTarget{
		profileID:          scope.ProfileID,
		profileName:        profileName,
		workspaceID:        strings.TrimSpace(resolved.WorkspaceID),
		sessionWorkspaceID: strings.TrimSpace(resolved.ID),
		workspaceRoot:      root,
		agentName:          name,
		agentPath:          authoredAgentPath(&resolved, name),
		soulConfig:         resolved.Config.Agents.Soul,
		heartbeatConfig:    resolved.Config.Agents.Heartbeat,
		checkInLimits: &heartbeat.CheckInLimits{
			MaxToolCalls:  resolved.Config.Agents.AlwaysOn.CheckInMaxToolCalls,
			MaxWriteCalls: resolved.Config.Agents.AlwaysOn.CheckInMaxWriteCalls,
		},
	}.withAgentArtifacts(h.AgentCatalog, name, &resolved), nil
}

func (t authoredAgentTarget) withAgentArtifacts(
	catalog AgentCatalog,
	agentName string,
	resolved *workspacepkg.ResolvedWorkspace,
) authoredAgentTarget {
	for _, agent := range resolved.Agents {
		if agent.Name == agentName {
			t.agentFound = true
			t.readOnlyTools = heartbeat.AuthorityOverrides(agent.MCPServers)
			t.agentLayer = agent.SourceLayer
			break
		}
	}
	if catalog == nil {
		return t
	}
	resolver, ok := catalog.(session.AgentArtifactResolver)
	if !ok {
		return t
	}
	artifacts, err := resolver.ResolveAgentArtifacts(agentName, resolved)
	if err != nil {
		return t
	}
	t.agentFound = true
	if sourcePath := strings.TrimSpace(artifacts.Agent.SourcePath); sourcePath != "" {
		t.agentPath = sourcePath
	}
	t.readOnlyTools = heartbeat.AuthorityOverrides(artifacts.Agent.MCPServers)
	t.agentLayer = artifacts.Agent.SourceLayer
	t.packageOwned = artifacts.PackageOwned
	t.soulSourcePath = strings.TrimSpace(artifacts.SoulSourcePath)
	t.soulBody = artifacts.SoulBody
	t.heartbeatSourcePath = strings.TrimSpace(artifacts.HeartbeatSourcePath)
	t.heartbeatBody = artifacts.HeartbeatBody
	return t
}

func (t authoredAgentTarget) soulAuthoringTarget() soul.AuthoringTarget {
	return soul.AuthoringTarget{
		ProfileID:     t.profileID,
		WorkspaceID:   t.authoringWorkspaceID(),
		WorkspaceRoot: t.authoringRoot(),
		AgentName:     t.agentName,
		AgentPath:     t.agentPath,
		Config:        t.soulConfig,
		ConfigSource:  workspaceScopeValue,
	}
}

// heartbeatAuthoringTarget preserves resolved workspace and Profile identity for Heartbeat operations.
func (t authoredAgentTarget) heartbeatAuthoringTarget() heartbeat.AuthoringTarget {
	return heartbeat.AuthoringTarget{
		ProfileID:     t.profileID,
		ProfileName:   t.profileName,
		WorkspaceID:   t.authoringWorkspaceID(),
		WorkspaceRoot: t.authoringRoot(),
		AgentName:     t.agentName,
		AgentPath:     t.agentPath,
		Config:        t.heartbeatConfig,
		CheckInLimits: t.checkInLimits,
	}
}

func (t authoredAgentTarget) authoringRoot() string {
	if t.agentLayer == userScopeValue || t.agentLayer == authoredAgentProfileLayer {
		if root := trustedRootFromAgentSourcePath(t.agentPath); root != "" {
			return root
		}
	}
	return authoredContextSourceRoot(t.workspaceRoot, t.agentPath)
}

func (t authoredAgentTarget) authoringWorkspaceID() string {
	switch t.agentLayer {
	case userScopeValue, authoredAgentProfileLayer:
		return ""
	case "project", "project_profile":
		return t.storageWorkspaceID()
	}
	if t.workspaceID == "" || !pathWithinRoot(t.workspaceRoot, t.agentPath) {
		return ""
	}
	return t.storageWorkspaceID()
}

func (t authoredAgentTarget) storageWorkspaceID() string {
	if id := strings.TrimSpace(t.sessionWorkspaceID); id != "" {
		return id
	}
	return strings.TrimSpace(t.workspaceID)
}

func authoredContextSourceRoot(workspaceRoot string, agentPath string) string {
	root := strings.TrimSpace(workspaceRoot)
	source := strings.TrimSpace(agentPath)
	if source == "" || !filepath.IsAbs(source) || pathWithinRoot(root, source) {
		return root
	}
	if derived := trustedRootFromAgentSourcePath(source); derived != "" {
		return derived
	}
	return root
}

func trustedRootFromAgentSourcePath(agentPath string) string {
	cleaned := filepath.Clean(strings.TrimSpace(agentPath))
	if !strings.EqualFold(filepath.Base(cleaned), "AGENT.md") {
		return ""
	}
	agentDir := filepath.Dir(cleaned)
	agentsDir := filepath.Dir(agentDir)
	if filepath.Base(agentsDir) != compozyconfig.AgentsDirName {
		return ""
	}
	root := filepath.Dir(agentsDir)
	if profilesDir := filepath.Dir(root); filepath.Base(profilesDir) == compozyconfig.ProfilesDirName {
		root = filepath.Dir(profilesDir)
	}
	if filepath.Base(root) == compozyconfig.DirName {
		return filepath.Dir(root)
	}
	return root
}

func pathWithinRoot(root string, sourcePath string) bool {
	trimmedRoot := strings.TrimSpace(root)
	trimmedSource := strings.TrimSpace(sourcePath)
	if trimmedRoot == "" || trimmedSource == "" {
		return false
	}
	absRoot, err := filepath.Abs(filepath.Clean(trimmedRoot))
	if err != nil {
		return false
	}
	sourceForRoot := filepath.Clean(trimmedSource)
	if !filepath.IsAbs(sourceForRoot) {
		sourceForRoot = filepath.Join(absRoot, sourceForRoot)
	}
	absSource, err := filepath.Abs(sourceForRoot)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absSource)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (t authoredAgentTarget) soulConfigProvenance() soul.ConfigProvenance {
	provenance, err := soul.NewConfigProvenance(t.soulConfig, workspaceScopeValue)
	if err != nil {
		return soul.ConfigProvenance{}
	}
	return provenance
}

func (t authoredAgentTarget) resolvePackageOwnedSoul(
	ctx context.Context,
	body *string,
) (soul.ResolvedSoul, error) {
	sourcePath := t.packageOwnedSoulSourcePath()
	if body != nil {
		resolved, err := soul.Parse(ctx, soul.ParseRequest{
			SourcePath:    sourcePath,
			WorkspaceRoot: t.workspaceRoot,
			Content:       []byte(*body),
			Config:        t.soulConfig,
		})
		if err != nil {
			return resolved, err
		}
		return resolved, nil
	}
	if strings.TrimSpace(t.soulBody) == "" {
		return soul.Empty(t.soulConfig, sourcePath)
	}
	resolved, err := soul.Parse(ctx, soul.ParseRequest{
		SourcePath:    sourcePath,
		WorkspaceRoot: t.workspaceRoot,
		Content:       []byte(t.soulBody),
		Config:        t.soulConfig,
	})
	if err != nil {
		return resolved, err
	}
	return resolved, nil
}

func (t authoredAgentTarget) resolvePackageOwnedHeartbeat(
	ctx context.Context,
	body *string,
) (heartbeat.ResolvedPolicy, error) {
	sourcePath := t.packageOwnedHeartbeatSourcePath()
	if body != nil {
		policy, err := heartbeat.Parse(ctx, heartbeat.ParseRequest{
			SourcePath:    sourcePath,
			WorkspaceRoot: t.workspaceRoot,
			Content:       []byte(*body),
			Config:        t.heartbeatConfig,
			CheckInLimits: t.checkInLimits,
		})
		if err != nil {
			return policy, err
		}
		heartbeat.WarnUntrustedScripts(&policy)
		return policy, nil
	}
	if strings.TrimSpace(t.heartbeatBody) == "" {
		return heartbeat.Empty(t.heartbeatConfig, sourcePath)
	}
	policy, err := heartbeat.Parse(ctx, heartbeat.ParseRequest{
		SourcePath:    sourcePath,
		WorkspaceRoot: t.workspaceRoot,
		Content:       []byte(t.heartbeatBody),
		Config:        t.heartbeatConfig,
		CheckInLimits: t.checkInLimits,
	})
	if err != nil {
		return policy, err
	}
	heartbeat.WarnUntrustedScripts(&policy)
	return policy, nil
}

func (t authoredAgentTarget) rejectPackageOwnedSoulMutation() error {
	if !t.packageOwned {
		return nil
	}
	return fmt.Errorf("%w: package-owned SOUL.md is read-only", soul.ErrAuthoringConflict)
}

func (t authoredAgentTarget) rejectPackageOwnedHeartbeatMutation() error {
	if !t.packageOwned {
		return nil
	}
	return fmt.Errorf("%w: package-owned HEARTBEAT.md is read-only", heartbeat.ErrAuthoringConflict)
}

func (t authoredAgentTarget) packageOwnedSoulSourcePath() string {
	if sourcePath := strings.TrimSpace(t.soulSourcePath); sourcePath != "" {
		return sourcePath
	}
	return authoredSidecarPath(t.agentPath, soul.FileName)
}

func (t authoredAgentTarget) packageOwnedHeartbeatSourcePath() string {
	if sourcePath := strings.TrimSpace(t.heartbeatSourcePath); sourcePath != "" {
		return sourcePath
	}
	return authoredSidecarPath(t.agentPath, heartbeat.FileName)
}
