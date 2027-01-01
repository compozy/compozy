package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const subagentToolPermission = "tool"

func (n *daemonNativeTools) validateSubagentPermissions(ctx context.Context, req session.SubagentRequest) error {
	parent, err := n.deps.Sessions.Status(ctx, req.Caller.SessionID)
	if err != nil {
		return err
	}
	if parent == nil {
		return session.ErrSubagentParentNotActive
	}
	denied := func(message string) error {
		return &session.SubagentError{
			Code:    "permission_escalation_denied",
			Message: "Subagent cannot widen permissions: " + message,
			Err:     session.ErrSpawnPermissionDenied,
		}
	}
	limit := session.SubagentPermissionLimit{Mode: config.PermissionMode(parent.EffectivePermissions)}
	if svc := n.subagentService(); svc != nil {
		limit, err = svc.PermissionLimit(ctx, parent, req.Target)
		if errors.Is(err, session.ErrSubagentTargetUnavailable) {
			// Delegate owns this verdict: a retry replays its saved result, new work gets the target error.
			return nil
		}
		if err != nil {
			return err
		}
	}
	if req.PermissionMode != "" && req.PermissionMode.Rank() > limit.Mode.Rank() {
		if limit.ChildOwnsLevel {
			return denied("permission_mode is broader than the level configured for the child agent.")
		}
		return denied("permission_mode is broader than the caller's mode.")
	}
	if req.Narrowing == nil {
		return nil
	}
	budget := store.SessionPermissionPolicy{}
	if parent.Lineage != nil {
		budget = parent.Lineage.PermissionPolicy.Thaw()
	}
	if resolver, ok := n.deps.Sessions.(session.MCPAuthorityResolver); ok {
		budget, err = resolver.EffectiveMCPAuthority(session.WithMCPAuthoritySession(ctx, parent), parent.ID)
		if err != nil {
			return err
		}
	}
	for _, category := range []struct {
		name          string
		parent, child []string
	}{
		{subagentToolPermission, budget.Tools, req.Narrowing.Tools}, {"skill", budget.Skills, req.Narrowing.Skills},
		{"MCP server", budget.MCPServers, req.Narrowing.MCPServers},
		{"workspace path", budget.WorkspacePaths, req.Narrowing.WorkspacePaths},
	} {
		for _, atom := range category.child {
			atom = strings.TrimSpace(atom)
			if !slices.Contains(category.parent, atom) {
				return denied(fmt.Sprintf("%s %s is outside the caller's budget.", category.name, atom))
			}
		}
	}
	return nil
}
