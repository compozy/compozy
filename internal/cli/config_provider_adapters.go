package cli

import (
	"context"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const configProviderAdaptersAutoUpdateKey = "auto_update"

// applyDaemonProviderAdaptersValue saves the section through the daemon, so the change applies to
// the running background checks.
func applyDaemonProviderAdaptersValue(
	ctx context.Context,
	client DaemonClient,
	path []string,
	value any,
) (SettingsMutationRecord, error) {
	enabled, ok := value.(bool)
	if len(path) != 2 || path[1] != configProviderAdaptersAutoUpdateKey || !ok {
		return SettingsMutationRecord{}, cliErrorf(
			"cli: unsupported provider adapters config path %q", strings.Join(path, "."),
		)
	}
	var request UpdateSettingsProviderAdaptersRequest
	request.Config.AutoUpdate = enabled
	return client.UpdateSettingsProviderAdapters(ctx, request)
}

func isProviderAdaptersMutation(path []string) bool {
	return len(path) > 0 && path[0] == compozyconfig.ProviderAdaptersConfigKey
}
