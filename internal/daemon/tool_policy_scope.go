package daemon

import (
	"context"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func normalizeToolPolicyScope(scope toolspkg.Scope) toolspkg.Scope {
	return toolspkg.Scope{
		ProfileID:      strings.TrimSpace(scope.ProfileID),
		WorkspaceID:    strings.TrimSpace(scope.WorkspaceID),
		SessionID:      strings.TrimSpace(scope.SessionID),
		AgentName:      strings.TrimSpace(scope.AgentName),
		ActorKind:      strings.TrimSpace(scope.ActorKind),
		Operator:       scope.Operator,
		RemoteCaller:   scope.RemoteCaller,
		AgentShell:     scope.AgentShell,
		Automation:     scope.Automation,
		ShellSessionID: strings.TrimSpace(scope.ShellSessionID),
	}
}

func fillToolPolicyScopeFromSession(scope toolspkg.Scope, info *session.Info) toolspkg.Scope {
	if info == nil {
		return scope
	}
	if strings.TrimSpace(scope.SessionID) == "" {
		scope.SessionID = strings.TrimSpace(info.ID)
	}
	// A session's authority always belongs to its own stored scope.
	scope.ProfileID = strings.TrimSpace(info.ProfileID)
	scope.WorkspaceID = strings.TrimSpace(info.WorkspaceID)
	if strings.TrimSpace(scope.AgentName) == "" {
		scope.AgentName = strings.TrimSpace(info.AgentName)
	}
	return scope
}

// applySessionPermissionLevel decides native tools at the level the session
// actually runs at, which the provider gate also uses: an always-on default, a
// narrowed delegation, or a degraded auto. Without it an undeclared always-on
// agent would run native tools at the global mode while its provider asks at
// approve-edits. Triage keeps its read-only level.
// A request from the shell of another session never runs above the level of that session.
func applySessionPermissionLevel(inputs *toolspkg.PolicyInputs, info, shell *session.Info) {
	if info != nil && info.Type != session.SessionTypeTriage {
		if mode := strings.TrimSpace(info.EffectivePermissions); mode != "" {
			inputs.SystemPermissionMode = nativeToolPermissionMode(compozyconfig.PermissionMode(mode))
		}
	}
	if shell == nil {
		return
	}
	current := compozyconfig.PermissionMode(inputs.SystemPermissionMode)
	level := compozyconfig.PermissionMode(strings.TrimSpace(shell.EffectivePermissions))
	if level.Rank() >= 0 && level.Rank() < current.Rank() {
		inputs.SystemPermissionMode = nativeToolPermissionMode(level)
	}
}

func (r *nativeToolPolicyResolver) applyScopedSourceGrants(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	resolvedScope toolspkg.Scope,
	resolvedWorkspace *workspacepkg.ResolvedAgentConfig,
) error {
	if err := r.applyBundledExtensionTrust(inputs); err != nil {
		return err
	}
	if resolvedWorkspace != nil {
		if err := r.applyDevelopmentExtensionTrust(inputs, resolvedWorkspace.ID); err != nil {
			return err
		}
	}
	if err := r.applyMCPSourceGrants(ctx, inputs, resolvedScope); err != nil {
		return err
	}
	if err := applyLoopExtensionOwnerGrant(ctx, inputs, resolvedScope); err != nil {
		return err
	}
	return nil
}
