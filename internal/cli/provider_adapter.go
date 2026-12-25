package cli

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	providerAdapterStatusAction   = "status"
	providerAdapterCheckAction    = "check"
	providerAdapterUpdateAction   = "update"
	providerAdapterRollbackAction = "rollback"
)

func newProviderAdapterCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "adapter",
		Short: "Inspect and update the managed ACP adapter of a provider",
		Long: "Inspect and update the ACP adapter that CompozyOS installs for a built-in provider.\n\n" +
			"Only new sessions use a changed version. A provider with a custom command has no managed adapter.",
	}
	for _, action := range []struct{ name, short, example string }{
		{
			providerAdapterStatusAction, "Show the installed and available adapter versions",
			"  compozy provider adapter status claude",
		},
		{
			providerAdapterCheckAction, "Check the npm registry for a new adapter version",
			"  compozy provider adapter check claude",
		},
		{
			providerAdapterUpdateAction, "Start an install of the newest adapter version",
			"  compozy provider adapter update claude\n  compozy provider adapter status claude",
		},
		{
			providerAdapterRollbackAction, "Use the previous adapter version for new sessions",
			"  compozy provider adapter rollback claude",
		},
	} {
		child := &cobra.Command{
			Use:     action.name + " <provider>",
			Short:   action.short,
			Example: action.example,
			Args:    exactOneNonBlankArg(),
			RunE: func(cmd *cobra.Command, args []string) error {
				client, err := clientFromDeps(deps)
				if err != nil {
					return err
				}
				adapters, ok := client.(ProviderAdapterClient)
				if !ok {
					return cliErrorf("provider adapter client is unavailable")
				}
				record, err := runProviderAdapterAction(cmd.Context(), adapters, action.name, args[0])
				if err != nil {
					return err
				}
				return writeCommandOutput(cmd, providerAdapterBundle(record))
			},
		}
		configureSingleProfileCommand(child, deps)
		cmd.AddCommand(child)
	}
	return cmd
}

func runProviderAdapterAction(
	ctx context.Context, client ProviderAdapterClient, action, provider string,
) (contract.ProviderAdapterResponse, error) {
	if action != providerAdapterStatusAction {
		return client.ChangeProviderAdapter(ctx, provider, action)
	}
	summary, err := client.GetProvider(ctx, provider)
	if err != nil {
		return contract.ProviderAdapterResponse{}, err
	}
	if summary.Adapter == nil {
		return contract.ProviderAdapterResponse{}, cliErrorf(
			"CompozyOS does not manage the adapter of provider %q", summary.Name,
		)
	}
	return contract.ProviderAdapterResponse{Provider: summary.Name, Adapter: *summary.Adapter}, nil
}

func providerAdapterBundle(record contract.ProviderAdapterResponse) outputBundle {
	adapter := record.Adapter
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: providerNameValue, Value: record.Provider},
				{Label: "Package", Value: adapter.Package},
				{Label: providerStateValue, Value: humanState("provider_adapter.", string(adapter.State))},
				{Label: "Installed Version", Value: stringOrDash(adapter.InstalledVersion)},
				{Label: "Available Version", Value: stringOrDash(adapter.AvailableVersion)},
				{Label: "Previous Version", Value: stringOrDash(adapter.PreviousVersion)},
				{Label: "Tested Version", Value: stringOrDash(adapter.BaselineVersion)},
				{Label: "Automatic Updates", Value: humanBool(adapter.AutoUpdate)},
				{Label: "Held by Rollback", Value: humanBool(adapter.Held)},
				{Label: "Last Check", Value: stringOrDash(humanTimePtr(adapter.LastCheckAt))},
			}
			if adapter.LastError != nil {
				rows = append(rows, keyValue{Label: cliLastErrorValue, Value: adapter.LastError.Message})
			}
			return renderHumanSection("Provider Adapter", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"provider_adapter",
				[]string{providerProviderKey, "package", providerStateKey, "installed_version", "available_version"},
				[]string{
					record.Provider, adapter.Package, string(adapter.State),
					adapter.InstalledVersion, adapter.AvailableVersion,
				},
			), nil
		},
	}
}
