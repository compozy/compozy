package session

import (
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// verdictOnlyAgentDef returns a tool-free copy of the agent definition.
//
// A verdict-only session runs an isolated judge that must not reach any tool.
// The session manager treats hosted MCP as required when the resolved agent
// declares tools or toolsets, and rejects the verdict-only runtime with
// ErrHostedMCPUnavailable. Deny-all permissions do not clear those lists, so
// an agent that declares tools would never be able to judge.
//
// The copy keeps every runtime and policy field and drops only the tool
// declarations, so the judge runs with the same provider, model, reasoning
// effort and prompt as the agent it replaces.
func verdictOnlyAgentDef(agent compozyconfig.AgentDef) compozyconfig.AgentDef {
	toolFree := compozyconfig.CloneAgentDef(agent)
	toolFree.Tools = nil
	toolFree.Toolsets = nil
	toolFree.DenyTools = nil
	toolFree.MCPServers = nil
	toolFree.Permissions = string(compozyconfig.PermissionModeDenyAll)
	return toolFree
}
