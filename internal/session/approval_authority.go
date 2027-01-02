package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/remoteproto"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var ErrApprovalOutsideLineage = errors.New("session_approve_outside_lineage")

// ErrApprovalSelf reports a session that answers its own request, which only the operator or a parent may answer.
var ErrApprovalSelf = fmt.Errorf("%w: a session cannot answer its own request", ErrApprovalOutsideLineage)

// AuthorizeSessionApproval checks a trusted actor against the target's ancestry. No session answers its own
// request, always-on or not.
func AuthorizeSessionApproval(
	ctx context.Context,
	actorID, targetID string,
	lookup func(context.Context, string) (*Info, error),
	access workspaceaccess.Policy,
) error {
	if caller := ActingRemoteCaller(ctx); caller != nil {
		return authorizeRemoteApproval(caller, actorID)
	}
	if actorID == "" {
		return nil
	}
	if actorID == targetID {
		return ErrApprovalSelf
	}
	actor, err := lookup(ctx, actorID)
	if err != nil {
		return err
	}
	bound, err := delegatedApprovalLimit(ctx, actorID, lookup)
	if err != nil {
		return err
	}
	if bound == remoteproto.CallerApprovalsNone {
		return ErrApprovalOutsideLineage
	}
	alwaysOn, err := IsAlwaysOnLineage(ctx, actorID, lookup)
	if err != nil {
		return err
	}
	if !alwaysOn {
		return nil
	}
	target, err := lookup(ctx, targetID)
	if err != nil {
		return err
	}
	if target == nil {
		return ErrSessionNotFound
	}
	if actor.EffectiveSessionApproval == "workspace" {
		return authorizeWorkspaceApproval(ctx, actor, target, access)
	}
	seen := map[string]bool{}
	for target != nil && !seen[target.ID] {
		seen[target.ID] = true
		if target.Lineage == nil || target.Lineage.ParentSessionID == "" {
			break
		}
		if target.Lineage.ParentSessionID == actorID {
			return nil
		}
		target, err = lookup(ctx, target.Lineage.ParentSessionID)
		if err != nil {
			return err
		}
	}
	return ErrApprovalOutsideLineage
}

func authorizeRemoteApproval(caller *toolspkg.RemoteCaller, actorID string) error {
	if actorID != caller.SenderKey() || caller.SessionID == "" || (caller.DeviceID == "" && caller.ComputerID == "") {
		return ErrApprovalOutsideLineage
	}
	switch caller.Ceiling.Approvals {
	case remoteproto.CallerApprovalsOnce, remoteproto.CallerApprovalsAny:
		return nil
	default:
		return ErrApprovalOutsideLineage
	}
}

// IsAlwaysOnLineage follows persisted parent links, including descendants without an instance ID.
func IsAlwaysOnLineage(
	ctx context.Context,
	actorID string,
	lookup func(context.Context, string) (*Info, error),
) (bool, error) {
	seen := map[string]bool{}
	for actorID != "" && !seen[actorID] {
		seen[actorID] = true
		current, err := lookup(ctx, actorID)
		if err != nil {
			return false, err
		}
		if current == nil {
			return false, ErrSessionNotFound
		}
		if current.Lineage.RemoteSubagentRoot(current.ID) &&
			current.Lineage.PermissionPolicy.Thaw().DelegationApprovals != remoteproto.CallerApprovalsAny {
			return true, nil
		}
		if current.InstanceID != "" {
			return true, nil
		}
		if current.Lineage == nil {
			return false, nil
		}
		actorID = current.Lineage.ParentSessionID
	}
	if actorID != "" {
		return false, ErrApprovalOutsideLineage
	}
	return false, nil
}

// AuthorizeToolApprovalGrantMutation keeps durable grants under operator control in always-on lineages.
func AuthorizeToolApprovalGrantMutation(
	ctx context.Context,
	actorID string,
	lookup func(context.Context, string) (*Info, error),
) error {
	if ActingRemoteCaller(ctx) != nil {
		return ErrToolApprovalGrantDenied
	}
	alwaysOn, err := IsAlwaysOnLineage(ctx, actorID, lookup)
	if err != nil {
		return err
	}
	if alwaysOn {
		return ErrToolApprovalGrantDenied
	}
	return nil
}

var ErrToolApprovalGrantDenied = errors.New(
	"tool_approval_grants_denied: always-on lineages cannot set or revoke tool approval grants",
)

// AlwaysOnApprovalDecision narrows an always-on actor's persistent decision to its one-time form. An "always"
// answer would leave a durable grant, and always-on lineages cannot set grants on any surface (rule 15).
func AlwaysOnApprovalDecision(
	ctx context.Context,
	actorID, decision string,
	lookup func(context.Context, string) (*Info, error),
) (string, error) {
	decision = strings.TrimSpace(decision)
	once := map[string]string{
		string(acp.PermissionDecisionAllowSession): string(acp.PermissionDecisionAllowOnce),
		string(acp.PermissionDecisionAllowAlways):  string(acp.PermissionDecisionAllowOnce),
		string(acp.PermissionDecisionRejectAlways): string(acp.PermissionDecisionRejectOnce),
	}[decision]
	if caller := ActingRemoteCaller(ctx); caller != nil {
		if err := authorizeRemoteApproval(caller, actorID); err != nil {
			return "", err
		}
		if caller.Ceiling.Approvals == remoteproto.CallerApprovalsOnce && once != "" {
			return once, nil
		}
		return decision, nil
	}
	if actorID == "" || once == "" {
		return decision, nil
	}
	alwaysOn, err := IsAlwaysOnLineage(ctx, actorID, lookup)
	if err != nil || !alwaysOn {
		return decision, err
	}
	return once, nil
}

func authorizeWorkspaceApproval(ctx context.Context, actor, target *Info, access workspaceaccess.Policy) error {
	if access == nil {
		if actor.WorkspaceID == target.WorkspaceID && actor.ProfileID == target.ProfileID {
			return nil
		}
		return ErrApprovalOutsideLineage
	}
	decision, err := workspaceaccess.AuthorizeForCall(ctx, access, &workspaceaccess.Request{
		Actor: workspaceaccess.ActorRef{
			Kind:        workspaceaccess.ActorAgentSession,
			SessionID:   actor.ID,
			WorkspaceID: actor.WorkspaceID,
			AgentName:   actor.AgentName,
		},
		Target: workspaceaccess.ScopeTarget(
			target.WorkspaceID,
			target.ProfileID,
		),
		Seam: workspaceaccess.SeamCatalog,
	})
	if err != nil {
		return err
	}
	if decision.Allowed {
		return nil
	}
	return ErrApprovalOutsideLineage
}

// Keep the grant on the remote root even when a local descendant has its own policy.
func delegatedApprovalLimit(
	ctx context.Context,
	id string,
	lookup func(context.Context, string) (*Info, error),
) (string, error) {
	seen := map[string]bool{}
	for id != "" {
		if seen[id] {
			return "", ErrApprovalOutsideLineage
		}
		seen[id] = true
		current, err := lookup(ctx, id)
		if err != nil {
			return "", err
		}
		if current == nil {
			return "", ErrSessionNotFound
		}
		if current.Lineage == nil {
			break
		}
		if current.Lineage.RemoteSubagentRoot(current.ID) {
			switch current.Lineage.PermissionPolicy.Thaw().DelegationApprovals {
			case remoteproto.CallerApprovalsAny:
				return remoteproto.CallerApprovalsAny, nil
			case remoteproto.CallerApprovalsOnce:
				return remoteproto.CallerApprovalsOnce, nil
			default:
				return remoteproto.CallerApprovalsNone, nil
			}
		}
		id = current.Lineage.ParentSessionID
	}
	return "", nil
}
