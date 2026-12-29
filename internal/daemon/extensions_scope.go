package daemon

import (
	"context"
	"errors"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

const extensionInstallationScopeGlobal = "global"

type extensionMutationTarget struct {
	scope   extensionpkg.InstallationScope
	profile extensionpkg.ProfileLens
}

func (target extensionMutationTarget) key(name string) extensionpkg.InstanceKey {
	return extensionpkg.InstanceKey{
		Name:        name,
		ProfileID:   target.scope.ProfileID,
		WorkspaceID: target.scope.WorkspaceID,
	}
}

func (s *daemonExtensionService) defaultProfileExtensionTargets(
	ctx context.Context, name string, actor actorpkg.Context,
) ([]extensionMutationTarget, error) {
	profile := extensionDefaultProfileLens()
	globalTarget := extensionMutationTarget{profile: profile}
	if !actor.Scope.Operator {
		if _, err := s.registry.ResolveInstallation(ctx, name, extensionpkg.InstallationScope{
			ProfileID: profile.ID,
		}); err != nil {
			return nil, err
		}
		return []extensionMutationTarget{globalTarget}, nil
	}
	workspaces, err := s.extensionEnablementWorkspaces(ctx, name, profile.ID)
	if err != nil {
		return nil, err
	}
	if len(workspaces) == 0 {
		return []extensionMutationTarget{globalTarget}, nil
	}
	targets := make([]extensionMutationTarget, 0, len(workspaces))
	for _, workspaceID := range workspaces {
		targets = append(targets, extensionMutationTarget{
			scope: extensionpkg.InstallationScope{WorkspaceID: workspaceID}, profile: profile,
		})
	}
	return targets, nil
}

func (s *daemonExtensionService) resolveExtensionScope(
	ctx context.Context, scope, workspaceID, profileName string, actor actorpkg.Context,
) (extensionMutationTarget, error) {
	target := extensionMutationTarget{profile: extensionDefaultProfileLens()}
	scope, workspaceID = strings.TrimSpace(scope), strings.TrimSpace(workspaceID)
	if scope != "" && scope != extensionInstallationScopeGlobal && scope != resourceScopeWorkspaceKind {
		return target, extensionScopeError("scope", "must be global or workspace")
	}
	if scope == extensionInstallationScopeGlobal && workspaceID != "" {
		return target, extensionScopeError("workspace_id", "global scope cannot select a workspace")
	}
	if scope == resourceScopeWorkspaceKind && workspaceID == "" {
		workspaceID = strings.TrimSpace(actor.Scope.WorkspaceID)
		if workspaceID == "" {
			return target, extensionScopeError("workspace_id", "workspace scope requires a workspace")
		}
	}
	if !actor.Scope.Operator && scope == "" && workspaceID == "" {
		workspaceID = strings.TrimSpace(actor.Scope.WorkspaceID)
	}
	if !actor.Scope.Operator && workspaceID != strings.TrimSpace(actor.Scope.WorkspaceID) {
		return target, actorpkg.ErrPermissionDenied
	}
	if workspaceID != "" {
		scopedActor := actor
		scopedActor.Scope.WorkspaceID = workspaceID
		resolved, err := s.scopedDevelopmentWorkspaceID(ctx, scopedActor)
		if err != nil {
			return target, err
		}
		target.scope.WorkspaceID = resolved
	}
	return s.resolveExtensionScopeProfile(ctx, target, profileName, actor)
}

func (s *daemonExtensionService) resolveExtensionScopeProfile(
	ctx context.Context, target extensionMutationTarget, name string, actor actorpkg.Context,
) (extensionMutationTarget, error) {
	name = strings.TrimSpace(name)
	if name != "" {
		if s.profiles == nil {
			if name != daemonDefaultProfileName {
				return target, extensionScopeError("profile", "profile manager is required")
			}
		} else {
			profile, err := s.profiles.GetByName(ctx, name)
			if err != nil {
				return target, extensionScopeError("profile", err.Error())
			}
			profileName, err := s.profiles.ProfileName(ctx, profile.ID)
			if err != nil {
				return target, extensionScopeError("profile", err.Error())
			}
			target.profile = extensionpkg.ProfileLens{ID: profile.ID, Name: profileName}
		}
		target.scope.ProfileID = target.profile.ID
	} else if !actor.Scope.Operator {
		profile, err := s.extensionReadProfile(ctx, actor)
		if err != nil {
			return target, err
		}
		target.profile, target.scope.ProfileID = profile, profile.ID
	}
	if !actor.Scope.Operator && !actor.ReadScope.Matches(target.profile.ID) {
		return target, actorpkg.ErrPermissionDenied
	}
	return target, nil
}

func extensionScopeError(field, message string) error {
	return &extensionpkg.ManifestValidationError{Field: field, Message: message}
}

func (s *daemonExtensionService) installedTargetStatus(
	ctx context.Context, name string, target extensionMutationTarget,
) (contract.ExtensionPayload, error) {
	if target.scope == (extensionpkg.InstallationScope{}) {
		return s.Status(ctx, name)
	}
	key := target.key(name)
	if _, err := s.registry.ResolveInstallation(ctx, name, extensionpkg.InstallationScope{
		ProfileID: target.profile.ID, WorkspaceID: key.WorkspaceID,
	}); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if runtime, ok := s.runtime.(extensionDevRuntime); ok {
		ext, err := s.projectExtensionReadProfile(ctx, runtime, key, target.profile)
		if err != nil {
			return contract.ExtensionPayload{}, err
		}
		return s.payloadFromExtension(ctx, ext, target.profile)
	}
	info, err := s.registry.Get(name)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	ext := &extensionpkg.Extension{Info: *info, Status: extensionpkg.ExtensionStatus{
		Name: name, Version: info.Version, Source: info.Source, Enabled: info.Enabled, WorkspaceID: key.WorkspaceID,
	}}
	populateExtensionManifest(s.logger, ext)
	return s.payloadFromExtension(ctx, ext, target.profile)
}

func (s *daemonExtensionService) applyManifestInstallScope(
	ctx context.Context, target extensionMutationTarget, request contract.InstallExtensionRequest,
	actor actorpkg.Context, manifest *extensionpkg.Manifest,
) (extensionMutationTarget, error) {
	if strings.TrimSpace(request.Scope) != "" || strings.TrimSpace(request.WorkspaceID) != "" || !actor.Scope.Operator {
		return target, nil
	}
	defaultScope := ""
	for _, server := range manifest.Resources.MCPServers {
		scope := server.DefaultScope
		if scope == "" {
			scope = extensionInstallationScopeGlobal
		}
		if defaultScope != "" && scope != defaultScope {
			return target, extensionScopeError("scope", "servers have different defaults; select global or workspace")
		}
		defaultScope = scope
	}
	if defaultScope != "workspace" {
		return target, nil
	}
	request.Scope = defaultScope
	return s.resolveExtensionScope(ctx, request.Scope, request.WorkspaceID, request.Profile, actor)
}

// Replacing shared package code requires authority over every attachment and an existing target.
func (s *daemonExtensionService) authorizeExtensionReplace(
	ctx context.Context, name string, actor actorpkg.Context, target extensionMutationTarget,
) error {
	if _, err := s.registry.Get(name); err != nil {
		if errors.Is(err, extensionpkg.ErrExtensionNotFound) {
			return nil
		}
		return err
	}
	if !actor.Scope.Operator {
		workspaceID := strings.TrimSpace(actor.Scope.WorkspaceID)
		if workspaceID == "" {
			return actorpkg.ErrPermissionDenied
		}
		profile, err := s.extensionReadProfile(ctx, actor)
		if err != nil {
			return err
		}
		attachments, err := s.registry.Installations(ctx, name)
		if err != nil {
			return err
		}
		if len(attachments) == 0 {
			return actorpkg.ErrPermissionDenied
		}
		for _, attachment := range attachments {
			profileID := strings.TrimSpace(attachment.Scope.ProfileID)
			if strings.TrimSpace(attachment.Scope.WorkspaceID) != workspaceID ||
				(profileID != "" && profileID != profile.ID) {
				return actorpkg.ErrPermissionDenied
			}
		}
	}
	_, err := s.registry.ResolveInstallation(ctx, name, extensionpkg.InstallationScope{
		ProfileID: target.profile.ID, WorkspaceID: target.scope.WorkspaceID,
	})
	return err
}

func extensionMutationKeys(names []string, target extensionMutationTarget) []extensionpkg.InstanceKey {
	keys := make([]extensionpkg.InstanceKey, 0, len(names)*2)
	for _, name := range names {
		keys = append(keys, extensionpkg.GlobalInstanceKey(name), target.key(name))
	}
	return keys
}
