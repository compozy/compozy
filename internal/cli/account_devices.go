package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/remoteproto"
)

func newAccountDevicesCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "devices", Short: "Manage the devices signed in to your account"}
	cmd.AddCommand(
		accountVerb(deps, "list", "List devices signed in to your account",
			func(cmd *cobra.Command, client accountCommandClient) error {
				result, err := client.ListAccountDevices(cmd.Context())
				if err != nil {
					return err
				}
				return writeCommandOutput(cmd, outputBundle{jsonValue: result.Devices, human: func() (string, error) {
					return accountDeviceTable(deps, result.Devices)
				}})
			}),
		newAccountDeviceRenameCommand(deps),
	)
	return cmd
}

func newAccountDeviceRenameCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "rename <device-id> <name>",
		Short: "Rename a device on your account",
		Long: "Rename a device on your account. Members can rename only this device; " +
			"account admins can rename any device. Renaming a device does not rename a computer.",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := exactTwoNonBlankArgs()(cmd, args); err != nil {
				return newCLIUsageError(err.Error())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := accountClientFromDeps(deps)
			if err != nil {
				return accountExecutionError{err}
			}
			id, name := strings.TrimSpace(args[0]), strings.TrimSpace(args[1])
			if _, ok := remoteproto.NormalizeName(name); !ok {
				return newCLIUsageError("the device name must be 1 to 128 bytes without control characters")
			}
			old := id
			if list, listErr := client.ListAccountDevices(cmd.Context()); listErr == nil {
				for _, device := range list.Devices {
					if string(device.ID) == id {
						old = device.Name
					}
				}
			}
			device, err := client.RenameAccountDevice(cmd.Context(), id, name)
			if err != nil {
				return accountExecutionError{err}
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: device, human: func() (string, error) {
				return renamedLine(old, device.Name, string(device.ID)), nil
			}})
		},
	}
}

func accountDeviceTable(deps commandDeps, devices []remoteproto.AccountDevice) (string, error) {
	var output strings.Builder
	table := tabwriter.NewWriter(&output, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, humanLabel("ID\tNAME\tKIND\tADMIN\tLAST SEEN")); err != nil {
		return "", err
	}
	for _, device := range devices {
		name := device.Name
		if device.ThisDevice {
			name += humanLabel(" (this device)")
		}
		admin := humanLabel("no")
		if device.Admin {
			admin = humanLabel(yesFlagName)
		}
		seen := humanLabel("never")
		if !device.LastSeenAt.IsZero() {
			seen = accountTokenAge(deps.now().Sub(device.LastSeenAt))
		}
		if _, err := fmt.Fprintf(
			table,
			"%s\t%s\t%s\t%s\t%s\n",
			device.ID,
			name,
			accountDeviceKindLabel(device.Kind),
			admin,
			seen,
		); err != nil {
			return "", err
		}
	}
	if err := table.Flush(); err != nil {
		return "", err
	}
	return strings.TrimSuffix(output.String(), "\n"), nil
}

// accountDeviceKindLabel names a device kind for people. A mobile device reads as Phone.
func accountDeviceKindLabel(kind string) string {
	if remoteproto.DeviceKind(kind) == remoteproto.DeviceKindMobile {
		return humanLabel("Phone")
	}
	return humanLabel(kind)
}
