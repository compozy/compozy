package config

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/compozy/compozy/internal/vault"
)

type SessionMCPExposure string

const (
	SessionMCPExposurePerSource SessionMCPExposure = "per_source"
	SessionMCPExposureCatalog   SessionMCPExposure = "catalog"
)

// An omitted mode inherits the provider default. An explicit empty string is invalid.
func (mode *SessionMCPExposure) UnmarshalTOML(value any) error {
	raw, ok := value.(string)
	if !ok || raw == "" {
		return errors.New(`session_mcp_exposure: must be "per_source" or "catalog"`)
	}
	*mode = SessionMCPExposure(raw)
	return nil
}

func (p *ProviderConfig) EffectiveSessionMCPExposure(model string) SessionMCPExposure {
	var toolSearch string
	if binding, ok := p.SessionEnv["ENABLE_TOOL_SEARCH"]; ok && vault.IsEnvRef(binding.Ref) {
		if name, err := vault.EnvNameFromRef(binding.Ref); err == nil {
			toolSearch, _ = processEnvLookup(name)
		}
	}
	return p.SessionMCPExposureForLaunch(model, toolSearch)
}

// SessionMCPExposureForLaunch uses the resolved ENABLE_TOOL_SEARCH value, including vault bindings.
func (p *ProviderConfig) SessionMCPExposureForLaunch(model, toolSearch string) SessionMCPExposure {
	useDefault := p.SessionMCPExposure == "" && p.perSourceByDefault
	if !useDefault && p.SessionMCPExposure != SessionMCPExposurePerSource {
		return SessionMCPExposureCatalog
	}
	switch p.sessionMCPBridge() {
	case providerCodexKey:
		return SessionMCPExposurePerSource
	case providerClaudeKey:
		if strings.Contains(strings.ToLower(model), "haiku") {
			return SessionMCPExposureCatalog
		}
		switch strings.ToLower(strings.TrimSpace(toolSearch)) {
		case "false", "0", "off":
			return SessionMCPExposureCatalog
		}
		return SessionMCPExposurePerSource
	default:
		return SessionMCPExposureCatalog
	}
}

func (p *ProviderConfig) validateSessionMCPExposure(name string) error {
	key := "providers." + name + ".session_mcp_exposure"
	switch p.SessionMCPExposure {
	case "", SessionMCPExposureCatalog:
	case SessionMCPExposurePerSource:
		if p.sessionMCPBridge() == "" {
			return fmt.Errorf("%s: per_source requires the claude or codex ACP bridge", key)
		}
	default:
		return fmt.Errorf(`%s: must be "per_source" or "catalog"`, key)
	}
	return nil
}

// Match the bridge command, since an operator can redirect a builtin provider to another runtime.
func (p *ProviderConfig) sessionMCPBridge() string {
	if p.EffectiveHarness() != ProviderHarnessACP {
		return ""
	}
	cmd, err := ParseLaunchCommand(p.Command)
	if err != nil {
		return ""
	}
	executable := strings.ToLower(path.Base(strings.ReplaceAll(cmd.Executable, `\`, "/")))
	executable = strings.TrimSuffix(strings.TrimSuffix(executable, ".cmd"), ".exe")
	for _, bridge := range []struct{ bin, provider string }{
		{"claude-agent-acp", providerClaudeKey}, {"codex-acp", providerCodexKey},
	} {
		if executable == bridge.bin {
			return bridge.provider
		}
		pkg := "@agentclientprotocol/" + bridge.bin
		if executable == "node" && len(cmd.Args) > 0 {
			script := path.Clean(strings.ReplaceAll(cmd.Args[0], `\`, "/"))
			if strings.HasSuffix("/"+script, "/"+pkg+"/dist/index.js") {
				return bridge.provider
			}
		}
		for _, arg := range cmd.Args {
			token := strings.ToLower(arg)
			if token == pkg || strings.HasPrefix(token, pkg+"@") {
				return bridge.provider
			}
		}
	}
	return ""
}
