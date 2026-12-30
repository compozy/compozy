package session

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// CanAccessHeldApproval limits inspection and cancellation to the requester or its direct creator.
// A workspace grant or an adopted parent does not establish creation.
func CanAccessHeldApproval(
	ctx context.Context,
	lookup func(context.Context, string) (*Info, error),
	callerID, targetSessionID string,
) bool {
	if lookup == nil || callerID == "" || targetSessionID == "" {
		return false
	}
	target, err := lookup(ctx, targetSessionID)
	if err != nil || target == nil || target.ID != targetSessionID {
		return false
	}
	if targetSessionID == callerID {
		return true
	}
	if target.StartedBy.Kind != "" || target.StartedBy.SessionID != "" {
		return target.StartedBy.Kind == sessionCreatorKind && target.StartedBy.ComputerID == "" &&
			target.StartedBy.SessionID == callerID
	}
	return target.Lineage != nil && target.Lineage.ParentSessionID == callerID &&
		(target.Lineage.Kind == store.LineageKindSpawn || target.Type == SessionTypeSpawned)
}

// CheckHeldProviderAction uses the active caller's roots, inspection rules and permission rules.
func (m *Manager) CheckHeldProviderAction(
	ctx context.Context, input acp.ProviderAction, paths []string,
) (acp.ProviderAction, error) {
	caller, ok := m.Get(input.SessionID)
	if !ok {
		return acp.ProviderAction{}, ErrSessionNotActive
	}
	process := caller.nativeACPProcess()
	if process == nil {
		return acp.ProviderAction{}, ErrSessionNotActive
	}
	return process.CheckHeldProviderAction(ctx, input, paths)
}
