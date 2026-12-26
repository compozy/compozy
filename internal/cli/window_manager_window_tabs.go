package cli

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/spf13/cobra"
)

func newWindowActivateCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	cmd := &cobra.Command{
		Use: "activate <window-id>", Short: "Activate the window's tab", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeWindowTabCommand(
				cmd,
				deps,
				flags,
				contract.WindowManagerCommandWindowTabActivate,
				contract.WindowManagerSetStackActivePayload{WindowID: windowmanager.WindowID(args[0])},
			)
		},
	}
	flags.add(cmd)
	return cmd
}

func newWindowPinCommand(deps commandDeps, pinned bool) *cobra.Command {
	var flags windowManagerMutationFlags
	verb := cliUnpinVerb
	short := "Unpin the window's tab"
	if pinned {
		verb = cliPinVerb
		short = "Pin the window's tab"
	}
	cmd := &cobra.Command{
		Use: verb + " <window-id>", Short: short, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeWindowTabCommand(
				cmd,
				deps,
				flags,
				contract.WindowManagerCommandWindowPin,
				contract.WindowManagerPinWindowPayload{
					WindowID: windowmanager.WindowID(args[0]),
					Pinned:   pinned,
				},
			)
		},
	}
	flags.add(cmd)
	return cmd
}

func newWindowReopenCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	cmd := &cobra.Command{
		Use: "reopen", Short: "Restore the newest closed window entry", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return executeWindowTabCommand(
				cmd,
				deps,
				flags,
				contract.WindowManagerCommandWindowReopen,
				contract.WindowManagerReopenWindowPayload{},
			)
		},
	}
	flags.add(cmd)
	return cmd
}

func executeWindowTabCommand(
	cmd *cobra.Command,
	deps commandDeps,
	flags windowManagerMutationFlags,
	commandID contract.WindowManagerCommandID,
	payload any,
) error {
	request, err := flags.request(cmd, deps, commandID, payload)
	if err != nil {
		return err
	}
	result, err := executeWindowManagerCommand(cmd, deps, request)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, windowManagerResultBundle(&result))
}

func newWindowReorderCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	var index int
	cmd := &cobra.Command{
		Use: "reorder <window-id>", Short: "Reorder the window's tab", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("index") {
				return cliErrorf("cli: --index is required")
			}
			return executeWindowTabCommand(
				cmd,
				deps,
				flags,
				contract.WindowManagerCommandWindowTabReorder,
				contract.WindowManagerReorderStackPayload{
					WindowID: windowmanager.WindowID(strings.TrimSpace(args[0])),
					Index:    index,
				},
			)
		},
	}
	flags.add(cmd)
	cmd.Flags().IntVar(&index, "index", 0, "Zero-based tab index, clamped to the tab's pinned or unpinned range")
	return cmd
}
