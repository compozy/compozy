package main

import (
	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/testutil/acpmock"
)

func (a *mockAgent) writeSessionDiagnostics(
	event string,
	sessionID string,
	servers []acpsdk.McpServer,
	meta acpsdk.Meta,
) error {
	var claude struct {
		Options struct {
			StrictMCPConfig *bool `json:"strictMcpConfig"`
		} `json:"options"`
	}
	if _, ok := meta["claudeCode"]; ok {
		if err := meta.Get("claudeCode", &claude); err != nil {
			return err
		}
	}
	if len(servers) == 0 && claude.Options.StrictMCPConfig == nil {
		return nil
	}
	return a.writeDiagnostics(acpmock.DiagnosticsRecord{
		AgentName:       a.agent.Name,
		SessionID:       sessionID,
		LifecycleEvent:  event,
		MCPServers:      append([]acpsdk.McpServer(nil), servers...),
		StrictMCPConfig: claude.Options.StrictMCPConfig,
	})
}
