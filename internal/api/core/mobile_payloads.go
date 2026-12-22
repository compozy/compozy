package core

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
)

// slimMobileSessionRows leaves out of a session list what the phone reads only from one session.
// The command catalog, the permission atoms, and the provider capabilities repeat in every row,
// and they are most of the bytes of a page. The fields stay present and empty.
func slimMobileSessionRows(ctx context.Context, rows []contract.SessionPayload) {
	if !MobileRequest(ctx) {
		return
	}
	for index := range rows {
		rows[index].AvailableCommands = []contract.ACPAvailableCommandPayload{}
		slimMobileSession(&rows[index])
	}
}

// slimMobileSessionDetail keeps the command catalog, because the composer of the phone shows it.
func slimMobileSessionDetail(ctx context.Context, payload *contract.SessionPayload) {
	if MobileRequest(ctx) {
		slimMobileSession(payload)
	}
}

func slimMobileSession(payload *contract.SessionPayload) {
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
