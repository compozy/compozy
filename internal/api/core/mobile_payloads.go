package core

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
)

// slimSessionRows leaves out of a session list what a reader takes only from one session.
// The command catalog, the permission atoms, and the provider capabilities repeat in every row,
// and they are most of the bytes of a page. The fields stay present and empty.
func slimSessionRows(rows []contract.SessionPayload) {
	for index := range rows {
		rows[index].AvailableCommands = []contract.ACPAvailableCommandPayload{}
		slimSession(&rows[index])
	}
}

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
