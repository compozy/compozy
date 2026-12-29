package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	profilepkg "github.com/compozy/compozy/internal/profile"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) nativeProfileSelection(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	descriptor toolspkg.Descriptor,
) (toolspkg.Scope, toolspkg.CallRequest, error) {
	// Extension lifecycle handlers own installation profile selection.
	if slices.Contains(descriptor.Toolsets, toolspkg.ToolsetIDExtensions) {
		return scope, req, nil
	}
	selection, err := decodeNativeProfileSelection(descriptor, req)
	if err != nil || !selection.present {
		return scope, req, err
	}
	if selection.invalidAllProfiles(descriptor.ReadOnly) {
		return scope, req, nativeInputError(req.ToolID, errors.New("all_profiles requires a read without profile"))
	}
	targetProfile, err := n.nativeProfileTarget(ctx, scope, req, selection.requested)
	if err != nil {
		return scope, req, err
	}
	sessionProfile := scope.ProfileID
	if scope.SessionID != "" && (selection.all || targetProfile != sessionProfile) {
		if err := n.authorizeNativeProfileSwitch(ctx, scope, req, descriptor, selection, targetProfile); err != nil {
			return scope, req, err
		}
	}
	scope.ProfileID, scope.AllProfiles = targetProfile, selection.all
	scope.ProfileSwitchAuthorized = scope.SessionID != "" && (selection.all || targetProfile != sessionProfile)
	delete(selection.input, "profile")
	delete(selection.input, "all_profiles")
	encoded, err := json.Marshal(selection.input)
	if err != nil {
		return scope, req, err
	}
	req.Input = encoded
	return scope, req, nil
}

// nativeProfileSelectionInput is a workspace tool call's decoded profile selector.
type nativeProfileSelectionInput struct {
	input     map[string]json.RawMessage
	requested string
	all       bool
	// present reports a profile or all_profiles field; without one the call keeps its scope.
	present bool
}

func (s nativeProfileSelectionInput) invalidAllProfiles(readOnly bool) bool {
	return s.all && (!readOnly || s.requested != "")
}

func decodeNativeProfileSelection(
	descriptor toolspkg.Descriptor,
	req toolspkg.CallRequest,
) (nativeProfileSelectionInput, error) {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(descriptor.InputSchema, &schema); err != nil {
		return nativeProfileSelectionInput{}, err
	}
	if _, ok := schema.Properties["workspace"]; !ok {
		return nativeProfileSelectionInput{}, nil
	}
	selection := nativeProfileSelectionInput{}
	if err := json.Unmarshal(req.Input, &selection.input); err != nil {
		return nativeProfileSelectionInput{}, err
	}
	rawProfile, hasProfile := selection.input["profile"]
	if hasProfile {
		if err := json.Unmarshal(rawProfile, &selection.requested); err != nil {
			return nativeProfileSelectionInput{}, err
		}
	}
	rawAll, hasAll := selection.input["all_profiles"]
	if hasAll {
		if err := json.Unmarshal(rawAll, &selection.all); err != nil {
			return nativeProfileSelectionInput{}, err
		}
	}
	selection.requested = strings.TrimSpace(selection.requested)
	selection.present = hasProfile || hasAll
	return selection, nil
}

// nativeProfileTarget resolves a requested active profile by ID or name; none keeps the scope's.
func (n *daemonNativeTools) nativeProfileTarget(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	requested string,
) (string, error) {
	if bound := toolspkg.BoundCallProfile(ctx, requested); bound != "" {
		return bound, nil
	}
	return resolveNativeProfile(ctx, n.deps.Profiles, scope, req, requested)
}

func resolveNativeProfile(
	ctx context.Context,
	reader nativeProfileReader,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	requested string,
) (string, error) {
	if requested == "" {
		return scope.ProfileID, nil
	}
	if reader == nil {
		return "", errors.New("profile service is unavailable")
	}
	profiles, err := reader.List(ctx)
	if err != nil {
		return "", err
	}
	for _, profile := range profiles {
		if (profile.ID == requested || profile.Name == requested) && profile.State != profilepkg.StateArchived {
			return profile.ID, nil
		}
	}
	return "", nativeInputError(req.ToolID, errors.New("active profile not found"))
}

// authorizeNativeProfileSwitch also protects direct handler calls outside dispatch.
func (n *daemonNativeTools) authorizeNativeProfileSwitch(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	descriptor toolspkg.Descriptor,
	selection nativeProfileSelectionInput,
	targetProfile string,
) error {
	b := newNativeWorkspaceInputBinder(
		n.deps.Workspaces,
		n.deps.Sessions,
		n.deps.WorkspaceAccess,
		n.deps.WorkspaceAccessPrompter,
	)
	return b.authorizeProfile(ctx, scope, req, descriptor, selection, targetProfile)
}

func (b *nativeWorkspaceInputBinder) authorizeProfile(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	descriptor toolspkg.Descriptor,
	selection nativeProfileSelectionInput,
	targetProfile string,
) error {
	if descriptor.ExecutionMetadata().ReservedWorkspacePartition {
		return toolspkg.NewWorkspaceAccessDeniedError(req.ToolID, "this desktop partition is operator-only")
	}
	workspace := scope.WorkspaceID
	if raw, ok := selection.input["workspace"]; ok {
		if err := json.Unmarshal(raw, &workspace); err != nil {
			return err
		}
	}
	target := workspaceaccess.ScopeTarget(workspace, targetProfile)
	if workspace == "" {
		workspace = workspaceaccess.UserSelector
	}
	if selection.all || nativeAggregateTool(descriptor.ID, req.Input) || nativeInputHasGlobalScope(selection.input) {
		target = aggregateTarget(descriptor.ID, targetProfile, selection.all)
		workspace = ""
	}
	actor := workspaceaccess.ActorRef{
		Kind:        workspaceaccess.ActorAgentSession,
		SessionID:   scope.SessionID,
		WorkspaceID: scope.WorkspaceID,
		AgentName:   scope.AgentName,
		Operator:    scope.Operator,
	}
	_, err := b.authorizeAccessTarget(
		ctx,
		scope,
		descriptor,
		req,
		actor,
		nativeAccessTarget{
			ref:       target,
			label:     nativeProfilePromptLabel(selection, targetProfile),
			workspace: workspace,
		},
	)
	return err
}

func (b *nativeWorkspaceInputBinder) authorizeProfileInput(
	ctx context.Context,
	scope toolspkg.Scope,
	d toolspkg.Descriptor,
	req toolspkg.CallRequest,
	sessionID string,
) (bool, error) {
	if d.InputSchema == nil {
		return false, nil
	}
	selection, err := decodeNativeProfileSelection(d, req)
	if err != nil {
		return false, err
	}
	if d.ID == toolspkg.ToolIDSessionMoveToProfile {
		if err := selection.applyMoveTarget(req.ToolID, sessionID, scope.SessionID); err != nil {
			return false, err
		}
	}
	if !selection.present || (selection.requested == "" && !selection.all) {
		return false, nil
	}
	if selection.invalidAllProfiles(d.ReadOnly) {
		return false, nativeInputError(req.ToolID, errors.New("all_profiles requires a read without profile"))
	}
	actor, profile, err := b.nativeWorkspaceAccessActor(ctx, scope)
	if err != nil {
		return false, errors.Join(nativeWorkspaceAccessDeniedError(req.ToolID), err)
	}
	workspace, _ := nativeWorkspaceInputValue(selection.input["workspace"])
	if d.ID == toolspkg.ToolIDSessionMoveToProfile && workspace != "" && nativeTargetCrossesActor(workspace, actor) {
		return false, nativeWorkspaceAccessDeniedError(d.ID)
	}
	scope.WorkspaceID, scope.ProfileID, scope.AgentName = actor.WorkspaceID, profile, actor.AgentName
	target, err := resolveNativeProfile(ctx, b.profiles, scope, req, selection.requested)
	if err != nil {
		return false, err
	}
	toolspkg.BindCallProfile(ctx, selection.requested, target)
	if !selection.all && target == scope.ProfileID {
		return false, nil
	}
	resolvedSession, err := b.resolveProfileSession(ctx, d.ID, sessionID, workspace, target, selection.all)
	if err != nil {
		return false, err
	}
	if err := b.authorizeProfile(ctx, scope, req, d, selection, target); err != nil {
		return false, err
	}
	if resolvedSession {
		toolspkg.MarkSessionTargetAuthorized(ctx, sessionID)
	}
	return true, nil
}

func nativeProfilePromptLabel(selection nativeProfileSelectionInput, targetProfile string) string {
	if selection.all {
		return nativeAccessAllProjectsLabel
	}
	return nativeAccessPromptProfilePrefix + targetProfile
}

func (selection *nativeProfileSelectionInput) applyMoveTarget(id toolspkg.ToolID, sessionID, callerID string) error {
	if sessionID == callerID {
		return nativeSelfTargetError(id)
	}
	if raw, ok := selection.input["target_profile"]; ok {
		if err := json.Unmarshal(raw, &selection.requested); err != nil {
			return err
		}
		selection.requested = strings.TrimSpace(selection.requested)
		selection.present = true
	}
	return nil
}

func (b *nativeWorkspaceInputBinder) resolveProfileSession(
	ctx context.Context, id toolspkg.ToolID, sessionID, workspace, target string, all bool,
) (bool, error) {
	if sessionID == "" || id == toolspkg.ToolIDSessionMoveToProfile {
		return false, nil
	}
	owner, err := b.resolveNativeSessionTargetForTool(ctx, id, sessionID)
	if err != nil {
		return false, nativeWorkspaceAccessDeniedError(id)
	}
	if owner.info == nil {
		return false, nil
	}
	if !all && owner.info.ProfileID != target {
		return false, nativeWorkspaceAccessDeniedError(id)
	}
	if workspace != "" && workspace != owner.workspaceSelector() {
		return false, nativeWorkspaceAccessDeniedError(id)
	}
	return true, nil
}
