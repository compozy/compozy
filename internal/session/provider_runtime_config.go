package session

import compozyconfig "github.com/compozy/compozy/internal/config"

const providerOSWindows = "windows"

func providerConfigFromResolvedAgent(resolved compozyconfig.ResolvedAgent) compozyconfig.ProviderConfig {
	commands := resolved.AuthCommands()
	var transport compozyconfig.MCPServerTransport
	switch {
	case resolved.SessionMCPHTTP:
		transport = compozyconfig.MCPServerTransportHTTP
	case resolved.SessionMCPTransportConfigured:
		transport = compozyconfig.MCPServerTransportStdio
	}
	return compozyconfig.ProviderConfig{
		ReviewerMode:        resolved.ReviewerMode,
		AutoCompactWindow:   resolved.AutoCompactWindowValue(),
		Command:             resolved.Command,
		CommandIsBuiltin:    resolved.CommandIsBuiltin,
		DisableACPClientFS:  resolved.DisableACPClientFS,
		DisplayName:         resolved.DisplayName,
		Harness:             resolved.Harness,
		RuntimeProvider:     resolved.RuntimeProvider,
		Transport:           resolved.Transport,
		BaseURL:             resolved.BaseURL,
		AuthMode:            resolved.AuthMode,
		EnvPolicy:           resolved.EnvPolicy,
		HomePolicy:          resolved.HomePolicy,
		NoneSecurity:        resolved.NoneSecurity,
		AuthStatusCmd:       commands.Status,
		AuthLoginCmd:        commands.Login,
		AuthACPMethod:       resolved.AuthACPMethod,
		SessionMCPTransport: transport,
		Models: compozyconfig.ProviderModelsConfig{
			Reasoning: resolved.Reasoning,
		},
		CredentialSlots: append(
			[]compozyconfig.ProviderCredentialSlot(nil),
			resolved.CredentialSlots...),
		Vertex: resolved.Vertex.Clone(),
	}
}
