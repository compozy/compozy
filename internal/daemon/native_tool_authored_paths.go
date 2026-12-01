package daemon

import (
	"context"

	"errors"
	"fmt"

	"path/filepath"
	"slices"

	"strings"

	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"

	"github.com/compozy/compozy/internal/skills"

	toolspkg "github.com/compozy/compozy/internal/tools"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	nativeAuthoredAgentProfileLayer = "profile"
	nativeAuthoredAgentUserLayer    = "user"
)

func (n *daemonNativeTools) skillsFor(
	ctx context.Context,
	scope toolspkg.Scope,
	workspaceID string,
) ([]*skills.Skill, error) {
	if n.deps.Skills == nil {
		return nil, errors.New("daemon: skills registry is required")
	}
	workspaceID = nativeCallerWorkspaceInput(workspaceID, scope)
	agentName := strings.TrimSpace(scope.AgentName)
	agentDef, hasSessionAgent, err := n.sessionAgentDefinition(scope.SessionID)
	if err != nil {
		return nil, err
	}
	resolved, err := n.nativeSkillWorkspace(ctx, scope.ProfileID, workspaceID)
	if err != nil {
		return nil, err
	}
	if workspaceID == "" {
		if hasSessionAgent {
			return n.skillsForSessionAgent(ctx, resolved, agentDef, scope.SessionID)
		}
		if agentName != "" {
			return n.deps.Skills.ForAgentSession(ctx, resolved, agentName, scope.SessionID)
		}
		return n.deps.Skills.ForWorkspace(ctx, resolved)
	}
	if hasSessionAgent {
		return n.skillsForSessionAgent(ctx, resolved, agentDef, scope.SessionID)
	}
	if agentName != "" {
		return n.deps.Skills.ForAgentSession(ctx, resolved, agentName, scope.SessionID)
	}
	return n.deps.Skills.ForWorkspace(ctx, resolved)
}

// nativeSkillWorkspace resolves native resource reads without silently changing a non-default Profile.
func (n *daemonNativeTools) nativeSkillWorkspace(
	ctx context.Context,
	profileID string,
	workspaceID string,
) (*workspacepkg.ResolvedWorkspace, error) {
	profileID = strings.TrimSpace(profileID)
	if workspacepkg.ParseRef(workspaceID).Kind == workspacepkg.RefUser {
		workspaceID = ""
	}
	if profileID == "" && workspaceID == "" {
		return nil, nil
	}
	if profileID != "" && profileID != store.DefaultProfileID && n.deps.Profiles == nil {
		return nil, errors.New("daemon: profile reader is required for non-default profile")
	}
	profileName := compozyconfig.DefaultProfileDirName
	if n.deps.Profiles != nil {
		resolvedName, err := n.deps.Profiles.ProfileName(ctx, profileID)
		if err != nil {
			return nil, fmt.Errorf("daemon: resolve native skill profile: %w", err)
		}
		profileName = strings.TrimSpace(resolvedName)
	}
	if workspaceID != "" {
		if n.deps.WorkspaceResolver == nil {
			return nil, errors.New("daemon: workspace resolver is required for workspace skills")
		}
		profileResolver, ok := n.deps.WorkspaceResolver.(workspacepkg.ProfileRuntimeResolver)
		if !ok {
			return nil, errors.New("daemon: profile-aware workspace resolver is required for workspace skills")
		}
		resolved, err := profileResolver.ResolveForProfile(ctx, workspaceID, profileName)
		if err != nil {
			return nil, err
		}
		return &resolved, nil
	}
	config, err := compozyconfig.LoadForHome(n.deps.HomePaths, compozyconfig.WithProfile(profileName))
	if err != nil {
		return nil, fmt.Errorf("daemon: load native skill profile config: %w", err)
	}
	return &workspacepkg.ResolvedWorkspace{
		ProfileID: profileID, ProfileName: profileName,
		ProfileRoot: filepath.Join(n.deps.HomePaths.ProfilesDir, profileName), Config: config,
	}, nil
}

func (n *daemonNativeTools) skillsForSessionAgent(
	ctx context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
	agent compozyconfig.AgentDef,
	sessionID string,
) ([]*skills.Skill, error) {
	return (sessionAgentProjection[[]*skills.Skill]{
		agent:                 agent,
		hasConcreteDefinition: true,
		workspace:             workspace,
		agentResolver:         func() session.AgentResolver { return n.deps.AgentResolver },
		byName: func(agentName string) ([]*skills.Skill, error) {
			return n.deps.Skills.ForAgentSession(ctx, workspace, agentName, sessionID)
		},
		byDefinition: func(resolvedAgent compozyconfig.AgentDef) ([]*skills.Skill, error) {
			return n.deps.Skills.ForAgentDefSession(ctx, workspace, resolvedAgent, sessionID)
		},
	}).resolve()
}

type sessionAgentDefinitionReader interface {
	SessionAgentDefinition(id string) (compozyconfig.AgentDef, bool)
}

func (n *daemonNativeTools) sessionAgentDefinition(sessionID string) (compozyconfig.AgentDef, bool, error) {
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return compozyconfig.AgentDef{}, false, nil
	}
	reader, ok := n.deps.Sessions.(sessionAgentDefinitionReader)
	if !ok || reader == nil {
		return compozyconfig.AgentDef{}, false, errors.New(
			"daemon: concrete session agent definition is unavailable",
		)
	}
	agent, ok := reader.SessionAgentDefinition(trimmedID)
	if !ok {
		return compozyconfig.AgentDef{}, false, fmt.Errorf(
			"daemon: session %q agent definition is unavailable",
			trimmedID,
		)
	}
	return agent, true, nil
}

func (n *daemonNativeTools) resolveSkill(
	ctx context.Context,
	scope toolspkg.Scope,
	workspaceID string,
	name string,
) (*skills.Skill, error) {
	trimmedName := strings.TrimSpace(name)
	workspaceID = nativeCallerWorkspaceInput(workspaceID, scope)
	skillList, err := n.skillsFor(ctx, scope, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, skill := range skillList {
		if skill != nil && skill.Meta.Name == trimmedName {
			return skill, nil
		}
	}
	definitionErr, found, err := n.invalidSkillDefinition(ctx, scope, workspaceID, trimmedName)
	if err != nil {
		return nil, err
	}
	if found {
		return nil, skillViewDefinitionError(toolspkg.ToolIDSkillView, definitionErr)
	}
	return nil, fmt.Errorf("%w: %q", core.ErrSkillNotFound, trimmedName)
}

func (n *daemonNativeTools) invalidSkillDefinition(
	ctx context.Context,
	scope toolspkg.Scope,
	workspaceID string,
	name string,
) (error, bool, error) {
	registry, ok := n.deps.Skills.(nativeSkillDiagnosticsRegistry)
	if !ok {
		return nil, false, nil
	}
	resolved, err := n.nativeSkillWorkspace(ctx, scope.ProfileID, workspaceID)
	if err != nil {
		return nil, false, err
	}
	diagnostics, err := registry.SkillDiagnostics(ctx, resolved, strings.TrimSpace(scope.AgentName))
	if errors.Is(err, skills.ErrAgentNotFound) {
		// Concrete session agents need not have an authored definition in this catalog.
		diagnostics, err = registry.SkillDiagnostics(ctx, resolved, "")
	}
	if err != nil {
		return nil, false, err
	}
	index := slices.IndexFunc(diagnostics, func(diagnostic skills.SkillDiagnostic) bool {
		return diagnostic.Name == name && diagnostic.Failure != nil &&
			diagnostic.Failure.Code == skills.SkillFailureCodeDefinitionInvalid
	})
	if index < 0 {
		return nil, false, nil
	}
	diagnostic := diagnostics[index]
	message := strings.TrimSpace(diagnostic.Failure.Message)
	if message == "" {
		message = fmt.Sprintf("skills: invalid definition %q", diagnostic.Path)
	}
	return errors.New(message), true, nil
}

func (n *daemonNativeTools) workspaceID(ctx context.Context, ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", nil
	}
	if n.deps.Workspaces == nil {
		return trimmed, nil
	}
	workspace, err := n.deps.Workspaces.Get(ctx, trimmed)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(workspace.ID), nil
}

type nativeAuthoredAgentTarget struct {
	profileID       string
	profileName     string
	workspaceID     string
	workspaceRoot   string
	agentName       string
	agentPath       string
	agentLayer      string
	heartbeatConfig compozyconfig.HeartbeatConfig
	checkInLimits   heartbeat.CheckInLimits
}

// authoredAgentTarget resolves the native caller Profile and registered workspace before selecting agent paths.
func (n *daemonNativeTools) authoredAgentTarget(
	ctx context.Context,
	toolID toolspkg.ToolID,
	profileID string,
	workspaceRef string,
	agentName string,
) (nativeAuthoredAgentTarget, error) {
	workspaceID, err := requiredNativeString(toolID, nativeWorkspaceInputKey, workspaceRef)
	if err != nil {
		return nativeAuthoredAgentTarget{}, err
	}
	name, err := requiredNativeString(toolID, "agent_name", agentName)
	if err != nil {
		return nativeAuthoredAgentTarget{}, err
	}
	if n.deps.WorkspaceResolver == nil {
		return nativeAuthoredAgentTarget{}, errors.New("daemon: workspace resolver is required")
	}
	resolved, err := n.nativeSkillWorkspace(ctx, profileID, workspaceID)
	if err != nil {
		return nativeAuthoredAgentTarget{}, err
	}
	return n.authoredAgentTargetForWorkspace(resolved, name)
}

func (n *daemonNativeTools) heartbeatStatusTarget(
	ctx context.Context,
	toolID toolspkg.ToolID,
	scope toolspkg.Scope,
	input *agentHeartbeatStatusInput,
) (nativeAuthoredAgentTarget, error) {
	workspaceRef := strings.TrimSpace(scope.WorkspaceID)
	if input.WorkspaceID != nil {
		workspaceRef = firstNonEmpty(*input.WorkspaceID, workspaceRef)
	}
	defaultUser := input.WorkspaceID == nil && workspaceRef == "" && (scope.Operator || scope.SessionID != "")
	if defaultUser {
		workspaceRef = workspaceaccess.UserSelector
	}
	if workspacepkg.ParseRef(workspaceRef).Kind != workspacepkg.RefUser {
		return n.authoredAgentTarget(ctx, toolID, scope.ProfileID, workspaceRef, input.AgentName)
	}
	name, err := requiredNativeString(toolID, "agent_name", input.AgentName)
	if err != nil {
		return nativeAuthoredAgentTarget{}, err
	}
	if scope.Operator {
		scope.ProfileID = firstNonEmpty(scope.ProfileID, store.DefaultProfileID)
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, toolID, workspaceRef, scope)
	if err != nil {
		return nativeAuthoredAgentTarget{}, err
	}
	target, err := n.authoredAgentTargetForWorkspace(&resolved, name)
	if defaultUser && errors.Is(err, heartbeat.ErrAuthoringAgentNotFound) {
		return nativeAuthoredAgentTarget{}, nativeRequiredInputError(toolID, nativeWorkspaceInputKey)
	}
	return target, err
}

func (n *daemonNativeTools) requireHeartbeatStatusSession(
	ctx context.Context,
	scope toolspkg.Scope,
	toolID toolspkg.ToolID,
	target nativeAuthoredAgentTarget,
	sessionID string,
) error {
	if scope.Operator {
		scope.ProfileID = target.profileID
	}
	info, err := n.nativeSessionInWorkspace(ctx, scope, toolID, target.workspaceID, sessionID)
	if err != nil {
		return err
	}
	if target.workspaceID == "" && (info.ProfileID != target.profileID || info.AgentName != target.agentName) {
		return nativeWorkspaceAccessDeniedError(toolID)
	}
	return nil
}

func (n *daemonNativeTools) authoredAgentTargetForWorkspace(
	resolved *workspacepkg.ResolvedWorkspace,
	name string,
) (nativeAuthoredAgentTarget, error) {
	root := strings.TrimSpace(resolved.RootDir)
	if root == "" {
		return nativeAuthoredAgentTarget{}, workspacepkg.ErrWorkspaceRootMissing
	}
	resolvedWorkspaceID, err := nativeResolvedRegistryWorkspaceID(resolved)
	if err != nil {
		return nativeAuthoredAgentTarget{}, err
	}
	agentLayer := ""
	for _, agent := range resolved.Agents {
		if agent.Name == name {
			agentLayer = agent.SourceLayer
			break
		}
	}
	agentPath := nativeAuthoredAgentPath(resolved, name)
	if resolved.Scope == workspacepkg.ScopeUser {
		if n.deps.AgentResolver != nil {
			agent, err := n.deps.AgentResolver.ResolveAgent(name, resolved)
			if errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
				return nativeAuthoredAgentTarget{}, heartbeat.ErrAuthoringAgentNotFound
			}
			if err != nil {
				return nativeAuthoredAgentTarget{}, err
			}
			agentPath, agentLayer = agent.SourcePath, agent.SourceLayer
		}
		if strings.TrimSpace(agentPath) == "" {
			return nativeAuthoredAgentTarget{}, heartbeat.ErrAuthoringAgentNotFound
		}
	}
	return nativeAuthoredAgentTarget{
		profileID:       resolved.ProfileID,
		profileName:     resolved.ProfileName,
		workspaceID:     resolvedWorkspaceID,
		workspaceRoot:   root,
		agentName:       name,
		agentPath:       agentPath,
		agentLayer:      agentLayer,
		heartbeatConfig: resolved.Config.Agents.Heartbeat,
		checkInLimits: heartbeat.CheckInLimits{
			MaxToolCalls:  resolved.Config.Agents.AlwaysOn.CheckInMaxToolCalls,
			MaxWriteCalls: resolved.Config.Agents.AlwaysOn.CheckInMaxWriteCalls,
		},
	}, nil
}

// heartbeatAuthoringTarget preserves resolved workspace and Profile identity for Heartbeat operations.
func (t nativeAuthoredAgentTarget) heartbeatAuthoringTarget() heartbeat.AuthoringTarget {
	return heartbeat.AuthoringTarget{
		CheckInLimits: &t.checkInLimits,
		ProfileID:     t.profileID,
		ProfileName:   t.profileName,
		WorkspaceID:   t.authoringWorkspaceID(),
		WorkspaceRoot: t.authoringRoot(),
		AgentName:     t.agentName,
		AgentPath:     t.agentPath,
		Config:        t.heartbeatConfig,
	}
}

func (t nativeAuthoredAgentTarget) authoringRoot() string {
	if t.agentLayer == nativeAuthoredAgentUserLayer || t.agentLayer == nativeAuthoredAgentProfileLayer {
		if root := nativeTrustedRootFromAgentSourcePath(t.agentPath); root != "" {
			return root
		}
	}
	return nativeAuthoredSourceRoot(t.workspaceRoot, t.agentPath)
}

func (t nativeAuthoredAgentTarget) authoringWorkspaceID() string {
	switch t.agentLayer {
	case nativeAuthoredAgentUserLayer, nativeAuthoredAgentProfileLayer:
		return ""
	case "project", "project_profile":
		return t.workspaceID
	}
	if !nativePathWithinRoot(t.workspaceRoot, t.agentPath) {
		return ""
	}
	return t.workspaceID
}

func nativeAuthoredSourceRoot(workspaceRoot string, agentPath string) string {
	root := strings.TrimSpace(workspaceRoot)
	source := strings.TrimSpace(agentPath)
	if source == "" || !filepath.IsAbs(source) || nativePathWithinRoot(root, source) {
		return root
	}
	if derived := nativeTrustedRootFromAgentSourcePath(source); derived != "" {
		return derived
	}
	return root
}

func nativeTrustedRootFromAgentSourcePath(agentPath string) string {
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
	if filepath.Base(root) == compozyconfig.DirName {
		return filepath.Dir(root)
	}
	return root
}

func nativePathWithinRoot(root string, sourcePath string) bool {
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

func nativeAuthoredAgentPath(workspace *workspacepkg.ResolvedWorkspace, agentName string) string {
	name := strings.TrimSpace(agentName)
	if workspace == nil {
		return ""
	}
	for _, agent := range workspace.Agents {
		if strings.TrimSpace(agent.Name) == name && strings.TrimSpace(agent.SourcePath) != "" {
			return strings.TrimSpace(agent.SourcePath)
		}
	}
	if workspace.Scope == workspacepkg.ScopeUser {
		return ""
	}
	if root := strings.TrimSpace(workspace.RootDir); root != "" && name != "" {
		return filepath.Join(root, compozyconfig.DirName, compozyconfig.AgentsDirName, name, "AGENT.md")
	}
	return ""
}
