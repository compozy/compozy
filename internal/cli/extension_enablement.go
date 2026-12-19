package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"
)

type extensionProfileEnablementClient interface {
	SetExtensionEnablement(context.Context, string, string, bool) (ExtensionEnablementRecord, error)
	profileResolutionClient
}

func setExtensionProfileEnablement(
	cmd *cobra.Command,
	deps commandDeps,
	name string,
	enabled bool,
) (ExtensionEnablementRecord, error) {
	client, err := requireExtensionDaemonClient(cmd.Context(), deps)
	if err != nil {
		return ExtensionEnablementRecord{}, err
	}
	enablement, ok := client.(extensionProfileEnablementClient)
	if !ok {
		return ExtensionEnablementRecord{}, errors.New("cli: extension profile enablement client is unavailable")
	}
	resolution, err := resolveCommandProfile(cmd.Context(), cmd, deps, enablement, client)
	if err != nil {
		return ExtensionEnablementRecord{}, err
	}
	record, err := enablement.SetExtensionEnablement(cmd.Context(), name, resolution.Profile.Name, enabled)
	if apiErr, ok := errors.AsType[*extensionOperationAPIError](err); ok && enabled {
		apiErr.enabling = true
	}
	return record, err
}

func extensionEnablementBundle(item ExtensionEnablementRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLine(cmd, item) },
		human: func() (string, error) {
			label := "Disabled in profile %s."
			if item.Enabled {
				label = "Enabled in profile %s."
			}
			return fmt.Sprintf(humanLabel(label), item.Profile), nil
		},
		toon: func() (string, error) {
			return renderToonObject("extension_enablement", []string{profileFlagName, automationEnabledKey}, []string{
				item.Profile, strconv.FormatBool(item.Enabled),
			}), nil
		},
	}
}
