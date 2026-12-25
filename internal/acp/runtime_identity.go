package acp

import (
	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/version"
)

func clientImplementation() *acpsdk.Implementation {
	return &acpsdk.Implementation{
		Name:    defaultClientName,
		Title:   new("CompozyOS"),
		Version: version.Current().Version,
	}
}

func (p *AgentProcess) captureRuntimeIdentity(info *acpsdk.Implementation) {
	if info == nil {
		return
	}
	p.capsMu.Lock()
	p.caps.AgentName = info.Name
	p.caps.AgentVersion = info.Version
	p.capsMu.Unlock()
	p.logger.Info("acp.runtime.initialized", "session_id", p.compozySessionID, "agent_name", p.AgentName,
		"runtime_name", info.Name, "runtime_version", info.Version)
}
