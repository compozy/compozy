package daemon

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/tools"
)

func terminalRestartPolicy(state *bootState) terminal.RelaunchPolicy {
	return func(ctx context.Context, ref terminal.RunRef, sessionID string) (terminal.RelaunchAuthority, error) {
		if state.sessions == nil || state.toolRegistry == nil {
			return terminal.RelaunchAuthority{}, terminal.ErrServiceUnavailable
		}
		info, err := state.sessions.Status(ctx, sessionID)
		if err != nil {
			return terminal.RelaunchAuthority{}, err
		}
		if info == nil || info.ID != sessionID || info.ProfileID != ref.ProfileID ||
			info.WorkspaceID != ref.WorkspaceID ||
			info.AgentName == "" ||
			info.ArchivedAt != nil ||
			info.ReplacedBySessionID != "" {
			return terminal.RelaunchAuthority{}, terminal.ErrSessionScope
		}
		scope := tools.Scope{
			SessionID:   sessionID,
			ProfileID:   ref.ProfileID,
			WorkspaceID: ref.WorkspaceID,
			AgentName:   info.AgentName,
			ActorKind:   string(terminal.ActorKindAgent),
		}
		view, err := state.toolRegistry.Get(ctx, scope, tools.ToolIDTerminalExec)
		if errors.Is(err, tools.ErrToolNotFound) {
			return terminal.RelaunchAuthority{}, terminal.ErrPolicyDenied
		}
		if err != nil {
			return terminal.RelaunchAuthority{}, err
		}
		if !view.Decision.Callable {
			return terminal.RelaunchAuthority{}, terminal.ErrPolicyDenied
		}
		policy, err := json.Marshal(
			[]any{
				info.AgentName,
				info.Provider,
				info.WorktreeID,
				info.EffectiveWorkspaceAccess,
				info.EffectivePermissions,
				info.EffectiveSessionApproval,
				info.PermissionRules,
				view.Decision,
				state.currentConfig().Permissions.Mode,
			},
		)
		if err != nil {
			return terminal.RelaunchAuthority{}, err
		}
		return terminal.RelaunchAuthority{
			Agent:   info.AgentName,
			Policy:  string(policy),
			Allowed: !view.Decision.ApprovalRequired,
		}, nil
	}
}

func (d *Daemon) startTerminalRelaunch(ctx context.Context, state *bootState) {
	if state.terminals == nil {
		return
	}
	policy := terminal.RelaunchBoot{StoppedThrough: state.restartHistory.StoppedThrough, Paused: state.restartPaused}
	if err := state.terminals.StartRelaunch(ctx, d.readyCh, policy); err != nil && !errors.Is(err, context.Canceled) {
		state.logger.WarnContext(ctx, "daemon: cannot schedule terminal recovery", "error", err)
	}
}
