package acp

import (
	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func (p *AgentProcess) sessionSetupRequest(opts StartOpts, caps Caps, method string) wireNewSessionRequest {
	request := wireNewSessionRequest{
		Meta:       sessionSetupMeta(opts),
		Cwd:        opts.Cwd,
		McpServers: p.sessionMCPServers(),
	}
	if caps.supportsAdditionalDirectories || method == acpsdk.AgentMethodSessionResume {
		request.AdditionalDirectories = opts.AdditionalDirs
	} else {
		request.AdditionalDirs = opts.AdditionalDirs
	}
	if caps.supportsInitialConfigOptions && opts.RuntimeStrategy == RuntimeApplicationSessionConfig &&
		!opts.Inspection && opts.ExecutionPolicyValue() != ExecutionPolicyTriage {
		request.ConfigOptions = initialSessionConfigOptions(opts)
	}
	return request
}

// Agents apply initial options in order and ignore unsupported values. The existing
// negotiation still validates the returned catalog and confirms each requested value.
func initialSessionConfigOptions(opts StartOpts) []acpsdk.InitialSessionConfigOption {
	var options []acpsdk.InitialSessionConfigOption
	addValue := func(id string, value string) {
		options = append(options, acpsdk.InitialSessionConfigOption{
			ValueId: &acpsdk.InitialSessionConfigOptionValueId{
				ConfigId: acpsdk.SessionConfigId(id), Value: acpsdk.SessionConfigValueId(value),
			},
		})
	}
	// The model can change the set of available reasoning and custom options.
	if opts.PreferredModel != "" {
		addValue(sessionConfigModelKey, opts.PreferredModel)
	}
	if opts.ReasoningEffort != "" {
		addValue("reasoning_effort", opts.ReasoningEffort)
	}
	// Speed depends on the provider's catalog. Permission controls require the
	// negotiated mode and the tool gateway policy. Both stay on the confirmed path.
	for _, selection := range opts.ACPOptions {
		if compozyconfig.IsPermissionACPOption(selection.ID) {
			continue
		}
		if (opts.PreferredModel != "" && selection.ID == sessionConfigModelKey) ||
			(opts.ReasoningEffort != "" && (selection.ID == "reasoning_effort" || selection.ID == "effort")) ||
			(opts.Speed != "" && selection.ID == speedConfigKey) {
			// Let the catalog resolve conflicts before any selection takes effect.
			return nil
		}
		if selection.BoolValue == nil {
			addValue(selection.ID, selection.ValueID)
			continue
		}
		options = append(options, acpsdk.InitialSessionConfigOption{
			Boolean: &acpsdk.InitialSessionConfigOptionBoolean{
				ConfigId: acpsdk.SessionConfigId(selection.ID), Type: string(SessionConfigOptionKindBoolean),
				Value: *selection.BoolValue,
			},
		})
	}
	return options
}
