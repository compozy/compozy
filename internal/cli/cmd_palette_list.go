package cli

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/spf13/cobra"
)

func newCmdPaletteListCommand(deps commandDeps) *cobra.Command {
	var scope cmdPaletteScopeFlags
	var source string
	var available bool
	cmd := &cobra.Command{
		Use:     cliListVerb,
		Short:   "List commands and their current availability",
		Example: "  compozy cmd-palette list --available=false",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, workspace, err := cmdPaletteClientAndWorkspace(cmd, deps, scope.workspace)
			if err != nil {
				return err
			}
			catalog, err := client.ListCmdPaletteCommands(cmd.Context(), workspace, scope.clientID)
			if err != nil {
				return err
			}
			commands := filterCmdPaletteCommands(
				catalog.Commands,
				strings.TrimSpace(source),
				available,
				cmd.Flags().Changed(cmdPaletteAvailableFlag),
			)
			return writeCommandOutput(cmd, cmdPaletteListOutput(workspace, commands))
		},
	}
	scope.add(cmd, true)
	cmd.Flags().StringVar(&source, cmdPaletteSourceFlag, "", "Filter by source (core or ext.<name>)")
	cmd.Flags().BoolVar(
		&available,
		cmdPaletteAvailableFlag,
		false,
		cmdPaletteAvailableFlagHelp,
	)
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func newCmdPaletteInspectCommand(deps commandDeps) *cobra.Command {
	var scope cmdPaletteScopeFlags
	cmd := &cobra.Command{
		Use:   cliInspectIDUse,
		Short: "Inspect one command descriptor",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			commandID, err := requiredCmdPaletteID(args[0], "command ID")
			if err != nil {
				return err
			}
			client, workspace, err := cmdPaletteClientAndWorkspace(cmd, deps, scope.workspace)
			if err != nil {
				return err
			}
			catalog, err := client.ListCmdPaletteCommands(cmd.Context(), workspace, scope.clientID)
			if err != nil {
				return err
			}
			commandID = canonicalCmdPaletteCommandID(cmd, commandID)
			command, ok := findCmdPaletteCommand(catalog.Commands, commandID)
			if !ok {
				return cmdPaletteCommandNotFoundError(commandID)
			}
			return writeCommandOutput(cmd, cmdPaletteInspectOutput(command))
		},
	}
	scope.add(cmd, true)
	return cmd
}

func newCmdPaletteClientsCommand(deps commandDeps) *cobra.Command {
	var scope cmdPaletteScopeFlags
	cmd := &cobra.Command{
		Use:   cliClientsUse,
		Short: "List the active profile's clients attached to the workspace",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, workspace, err := cmdPaletteClientAndWorkspace(cmd, deps, scope.workspace)
			if err != nil {
				return err
			}
			clients, err := client.ListCmdPaletteClients(cmd.Context(), workspace)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, cmdPaletteClientsOutput(clients))
		},
	}
	scope.add(cmd, false)
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func filterCmdPaletteCommands(
	commands []contract.CmdPaletteCommand,
	source string,
	available bool,
	filterAvailability bool,
) []contract.CmdPaletteCommand {
	filtered := make([]contract.CmdPaletteCommand, 0, len(commands))
	for _, command := range commands {
		if source != "" && command.Source != source {
			continue
		}
		if filterAvailability && command.Available != available {
			continue
		}
		filtered = append(filtered, command)
	}
	slices.SortFunc(filtered, func(left, right contract.CmdPaletteCommand) int {
		return cmp.Compare(left.ID, right.ID)
	})
	return filtered
}

func findCmdPaletteCommand(commands []contract.CmdPaletteCommand, id string) (contract.CmdPaletteCommand, bool) {
	for _, command := range commands {
		if string(command.ID) == id {
			return command, true
		}
	}
	return contract.CmdPaletteCommand{}, false
}

func cmdPaletteListOutput(workspace string, commands []contract.CmdPaletteCommand) outputBundle {
	return listBundle(
		commands,
		commands,
		humanLabel("COMMANDS (workspace: ")+workspace+")",
		[]string{"ID", cliTitleHeader, cliSourceHeader, "AVAILABLE", "BINDINGS"},
		"commands",
		[]string{"id", cliOutputTitleKey, automationSourceKey, cmdPaletteAvailableFlag, cliBindingsKey},
		OutputHuman.cmdPaletteCommandRow,
		OutputToon.cmdPaletteCommandRow,
	)
}

func cmdPaletteInspectOutput(command contract.CmdPaletteCommand) outputBundle {
	return outputBundle{
		jsonValue: command,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLine(cmd, command) },
		human: func() (string, error) {
			return renderHumanSectionResult("Command", []keyValue{
				{Label: "ID", Value: string(command.ID)},
				{Label: "Title", Value: humanPaletteTitle(&command)},
				{Label: authoredContextSourceValue, Value: command.Source},
				{Label: "Available", Value: humanBool(command.Available)},
				{Label: "Reason", Value: humanPaletteReason(&command)},
			})
		},
		toon: func() (string, error) {
			return renderToonObject(
				"command",
				[]string{"id", cliOutputTitleKey, automationSourceKey, cmdPaletteAvailableFlag, cliReasonKey},
				[]string{
					string(command.ID),
					command.Title,
					command.Source,
					strconv.FormatBool(command.Available),
					command.Reason,
				},
			), nil
		},
	}
}

func cmdPaletteClientsOutput(clients []contract.CmdPaletteClient) outputBundle {
	return listBundle(
		clients,
		clients,
		"ATTACHED CLIENTS",
		[]string{"CLIENT", cliKindHeader, "WORKSPACE", "ATTACHED"},
		"clients",
		[]string{"client_id", cliKindKey, cmdPaletteWorkspaceFlag, "attached_at"},
		OutputHuman.cmdPaletteClientRow,
		OutputToon.cmdPaletteClientRow,
	)
}

func (format OutputFormat) cmdPaletteCommandRow(command contract.CmdPaletteCommand) []string {
	title, available := command.Title, strconv.FormatBool(command.Available)
	if format == OutputHuman {
		title = humanPaletteTitle(&command)
		available = humanBool(command.Available)
	}
	return []string{
		string(command.ID), title, command.Source, available, strings.Join(command.Bindings, ","),
	}
}

func (format OutputFormat) cmdPaletteClientRow(client contract.CmdPaletteClient) []string {
	attached := client.AttachedAt.Format(time.RFC3339)
	if format == OutputHuman {
		attached = humanTimestamp(client.AttachedAt)
	}
	return []string{string(client.ClientID), client.Kind, string(client.Workspace), attached}
}

func humanPaletteTitle(command *contract.CmdPaletteCommand) string {
	if command.Source != string(cmdpalette.SourceKindCore) || !usePortuguese() {
		return command.Title
	}
	if title, ok := portugueseOutput()["palette_title."+command.Title]; ok {
		return title
	}
	for _, prefix := range []string{"Go to tab ", "Switch to desktop ", "Move window to desktop "} {
		if slot, ok := strings.CutPrefix(command.Title, prefix); ok {
			return humanLabel(prefix) + slot
		}
	}
	return command.Title
}

func humanPaletteReason(command *contract.CmdPaletteCommand) string {
	if command.Source == string(cmdpalette.SourceKindCore) {
		return humanLabel(command.Reason)
	}
	return command.Reason
}
