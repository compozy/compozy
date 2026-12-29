package acp

import (
	"slices"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providers"
)

const steerExtensionMethod = "_session/steering"

func ResolveSteerCapability(
	provider string,
	announced []string,
	override config.SteerCapability,
) config.SteerCapability {
	if slices.Contains(announced, steerExtensionMethod) {
		return config.SteerCapabilityExtension
	}
	if override != "" && override.Validate("steer_capability") == nil {
		return override
	}
	return providers.SteerCapability(provider)
}

func steerCapabilityForStart(opts StartOpts) config.SteerCapability {
	var override config.SteerCapability
	if opts.ProviderConfig != nil {
		override = opts.ProviderConfig.SteerCapability
	}
	return ResolveSteerCapability(opts.ProviderName, nil, override)
}

func captureSteerCapability(meta acpsdk.Meta, fallback config.SteerCapability) config.SteerCapability {
	if len(meta["steering"]) == 0 {
		return fallback
	}
	var steering struct {
		Supported bool `json:"supported"`
	}
	if err := meta.Get("steering", &steering); err == nil && steering.Supported {
		return config.SteerCapabilityExtension
	}
	return fallback
}
