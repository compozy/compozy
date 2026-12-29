package core

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
)

// slimMobileSessionDetail keeps the command catalog, because the composer of the phone shows it.
func slimMobileSessionDetail(ctx context.Context, payload *contract.SessionPayload) {
	if MobileRequest(ctx) {
		slimSession(payload)
	}
}

func slimSession(payload *contract.SessionPayload) {
	payload.Runtime.ACPCaps = nil
	if payload.Lineage == nil {
		return
	}
	lineage := *payload.Lineage
	lineage.PermissionPolicy = contract.SpawnPermissionPolicyPayload{
		Tools: []string{}, Skills: []string{}, MCPServers: []string{}, WorkspacePaths: []string{},
	}
	payload.Lineage = &lineage
}
