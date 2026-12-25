package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
)

func newComputerRenameCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "rename <local|name|id> <new-name>",
		Short: "Rename a computer on your account",
		Long: "Rename a computer on your account. Use local to rename this computer as other devices see it. " +
			"The new name is saved on Compozy Cloud; the hosted route address does not change.",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := exactTwoNonBlankArgs()(cmd, args); err != nil {
				return newCLIUsageError(err.Error())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			selection, name := strings.TrimSpace(args[0]), strings.TrimSpace(args[1])
			if _, ok := remoteproto.NormalizeName(name); !ok {
				return newCLIUsageError("the computer name must be 1 to 128 bytes without control characters")
			}
			if selection == localComputer {
				return renameLocalComputer(cmd, deps, name)
			}
			client, item, err := computerCommandTarget(cmd, deps, selection)
			if err != nil {
				return err
			}
			result, err := client.PatchComputer(cmd.Context(), item.ID, contract.PatchComputerRequest{Name: &name})
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return renamedLine(item.Name, result.Name, string(result.ID)), nil
			}})
		},
	}
}

func renameLocalComputer(cmd *cobra.Command, deps commandDeps, name string) error {
	client, err := remoteClientFromDeps(deps)
	if err != nil {
		return err
	}
	before, err := client.RemoteStatus(cmd.Context())
	if err != nil {
		return err
	}
	result, err := client.PatchRemoteStatus(cmd.Context(), contract.RemotePatchRequest{Name: &name})
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
		return renamedLine(before.Name, result.Name, string(result.ComputerID)), nil
	}})
}

func renamedLine(old, name, id string) string {
	return fmt.Sprintf(humanLabel("Renamed %s to %s (%s)."), old, name, id)
}
