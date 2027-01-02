package cli

import (
	"context"
	"net/http"
	"net/url"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func filterTerminalState(items []contract.TerminalInfoPayload, state string) []contract.TerminalInfoPayload {
	if state == "" || state == "all" {
		return items
	}
	return slices.DeleteFunc(items, func(item contract.TerminalInfoPayload) bool { return string(item.State) != state })
}

type terminalRunClient interface {
	RunTerminalAgain(context.Context, string, string, int) (contract.TerminalInfoPayload, error)
}

var _ terminalRunClient = (*daemonClient)(nil)

func (c *daemonClient) RunTerminalAgain(
	ctx context.Context,
	workspace, id string,
	run int,
) (contract.TerminalInfoPayload, error) {
	var result contract.TerminalResponse
	path := terminalClientPath(workspace) + "/" + url.PathEscape(id) + "/run-again"
	err := c.doJSON(ctx, http.MethodPost, path, nil, contract.TerminalRunAgainRequest{Run: run}, &result)
	return result.Terminal, err
}

func newTerminalRunAgainCommand(deps commandDeps) *cobra.Command {
	var workspace string
	command := &cobra.Command{
		Use:   "run-again <id>",
		Short: "Start an ended terminal again",
		Args:  terminalArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, ws, err := terminalClientAndWorkspace(cmd, deps, workspace)
			if err != nil {
				return err
			}
			runs, ok := client.(terminalRunClient)
			if !ok {
				return cliErrorf("This client cannot start an ended terminal.")
			}
			info, err := client.GetTerminal(cmd.Context(), ws, args[0])
			if err != nil {
				return err
			}
			result, err := runs.RunTerminalAgain(cmd.Context(), ws, string(info.ID), info.Run)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, terminalRecordBundle(result))
		},
	}
	addTerminalWorkspaceFlag(command, &workspace)
	configureProfileMutationCommand(command, deps)
	return command
}

type terminalRestartableClient interface {
	SetTerminalRestartable(context.Context, string, string, int, bool) (contract.TerminalInfoPayload, error)
}

func (c *daemonClient) SetTerminalRestartable(
	ctx context.Context,
	workspace, id string,
	run int,
	on bool,
) (contract.TerminalInfoPayload, error) {
	var result contract.TerminalResponse
	path := terminalClientPath(workspace) + "/" + url.PathEscape(id)
	err := c.doJSON(
		ctx,
		http.MethodPatch,
		path,
		nil,
		contract.TerminalRestartableRequest{Run: run, Restartable: on},
		&result,
	)
	return result.Terminal, err
}

func newTerminalRestartableCommand(deps commandDeps) *cobra.Command {
	var workspace string
	var on, off bool
	command := &cobra.Command{Use: "restartable <terminal-id>", Short: "Set automatic restart for a terminal command",
		Example: "# Output example\ncompozy terminal restartable <terminal-id> --off",
		Args:    terminalArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if on == off {
				return terminalInvalidRequest("specify --on or --off", nil)
			}
			client, ws, err := terminalClientAndWorkspace(cmd, deps, workspace)
			if err != nil {
				return err
			}
			runs, ok := client.(terminalRestartableClient)
			if !ok {
				return cliErrorf("This client cannot change automatic restart.")
			}
			info, err := client.GetTerminal(cmd.Context(), ws, args[0])
			if err != nil {
				return err
			}
			updated, err := runs.SetTerminalRestartable(cmd.Context(), ws, string(info.ID), info.Run, on)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, terminalRecordBundle(updated))
		}}
	command.Flags().BoolVar(&on, "on", false, "Enable automatic restart for this command")
	command.Flags().BoolVar(&off, "off", false, "Disable automatic restart for this command")
	command.MarkFlagsMutuallyExclusive("on", "off")
	addTerminalWorkspaceFlag(command, &workspace)
	configureProfileMutationCommand(command, deps)
	return command
}
