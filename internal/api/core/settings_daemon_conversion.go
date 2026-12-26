package core

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func settingsDaemonPayload(value compozyconfig.DaemonConfig) contract.SettingsDaemonPayload {
	return contract.SettingsDaemonPayload{
		KeepAwake:            value.KeepAwake,
		Socket:               strings.TrimSpace(value.Socket),
		MemoryReportInterval: value.MemoryReportInterval.String(),
		ReloadTimeouts: contract.SettingsDaemonReloadTimeoutsPayload{
			Providers: value.ReloadTimeouts.Providers.String(),
			MCP:       value.ReloadTimeouts.MCP.String(),
		},
	}
}
