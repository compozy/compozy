package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

// terminalListEmptyCell marks a list column that has no value.
const terminalListEmptyCell = "--"

func newTerminalOpenCommand(deps commandDeps) *cobra.Command {
	var workspace, worktree, session, cwd, shell, title string
	var cols, rows uint16
	var detach bool
	command := &cobra.Command{
		Use: terminalOpenCommandKey, Short: "Open an interactive terminal", Args: terminalArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !detach {
				if err := requireTerminalInteractiveOutput(cmd); err != nil {
					return err
				}
			}
			client, workspaceID, err := terminalClientAndWorkspace(cmd, deps, workspace)
			if err != nil {
				return err
			}
			terminal, err := client.CreateTerminal(cmd.Context(), workspaceID, session, TerminalCreateRequest{
				Worktree: strings.TrimSpace(worktree), Cwd: cwd, Shell: shell, Cols: cols, Rows: rows, Title: title,
			})
			if err != nil {
				return err
			}
			if detach {
				return writeCommandOutput(cmd, terminalRecordBundle(terminal))
			}
			if err := writeTerminalOpenAttachBanner(cmd.OutOrStdout(), terminal); err != nil {
				return err
			}
			if err := withTerminalRawInput(cmd.InOrStdin(), func() error {
				if err := client.AttachTerminal(cmd.Context(), workspaceID, string(terminal.ID), TerminalAttachOptions{
					Mode: terminalStreamModeWrite, Flow: terminalStreamFlowAck, Cols: cols, Rows: rows,
				}, cmd.InOrStdin(), cmd.OutOrStdout()); err != nil {
					return err
				}
				return writeTerminalDetachNotice(
					cmd.Context(), cmd.OutOrStdout(), client, workspaceID, string(terminal.ID),
				)
			}); err != nil {
				return err
			}
			return nil
		},
	}
	addTerminalWorkspaceFlag(command, &workspace)
	command.Flags().StringVar(&worktree, "worktree", "", "Managed worktree id or name to start the terminal in")
	command.Flags().StringVar(&session, "session", "", "Session ID that owns the terminal")
	command.Flags().StringVar(&cwd, "cwd", "", "Working directory under the workspace, or under --worktree")
	command.Flags().StringVar(&shell, "shell", "", "Shell executable")
	command.Flags().StringVar(&title, "title", "", "Pinned terminal title")
	command.Flags().Uint16Var(&cols, "cols", 80, "Initial columns")
	command.Flags().Uint16Var(&rows, "rows", 24, "Initial rows")
	command.Flags().BoolVar(&detach, "detach", false, "Open without attaching")
	configureProfileMutationCommand(command, deps)
	return command
}

func newTerminalListCommand(deps commandDeps) *cobra.Command {
	var workspace, state string
	command := &cobra.Command{
		Use: terminalListCommandKey, Short: "List workspace terminals", Args: terminalArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if state != "" && state != "all" && state != "running" && state != "exited" {
				return terminalInvalidRequest("Use running, exited or all for --state.", nil)
			}
			if wantsAllWorkspaces(cmd) {
				return writeAggregateCatalog(cmd, deps, aggregateTerminals)
			}
			client, workspaceID, err := terminalClientAndWorkspace(cmd, deps, workspace)
			if err != nil {
				return err
			}
			items, err := client.ListTerminals(cmd.Context(), workspaceID)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, terminalListBundle(cmd, filterTerminalState(items, state), deps.now))
		},
	}
	addTerminalWorkspaceFlag(command, &workspace)
	configureProfileReadCommand(command, deps)
	command.Flags().StringVar(&state, "state", "all", "Filter by state (running, exited or all)")
	addAllWorkspacesFlag(command)
	return command
}

func newTerminalGetCommand(deps commandDeps) *cobra.Command {
	var workspace string
	command := &cobra.Command{
		Use: "get <id>", Short: "Show one terminal", Args: terminalArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspaceID, err := terminalClientAndWorkspace(cmd, deps, workspace)
			if err != nil {
				return err
			}
			terminal, err := client.GetTerminal(cmd.Context(), workspaceID, args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, terminalRecordBundle(terminal))
		},
	}
	addTerminalWorkspaceFlag(command, &workspace)
	configureProfileReadCommand(command, deps)
	return command
}

func newTerminalAttachCommand(deps commandDeps) *cobra.Command {
	var workspace string
	var afterSeq uint64
	var cols, rows uint16
	command := &cobra.Command{
		Use: "attach <id>", Short: "Attach to a running terminal", Args: terminalArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireTerminalInteractiveOutput(cmd); err != nil {
				return err
			}
			client, workspaceID, err := terminalClientAndWorkspace(cmd, deps, workspace)
			if err != nil {
				return err
			}
			terminal, err := client.GetTerminal(cmd.Context(), workspaceID, args[0])
			if err != nil {
				return err
			}
			if terminal.State != terminalStateRunning {
				return terminalExitedAttachError(terminal)
			}
			if err := writeTerminalAttachBanner(cmd.OutOrStdout(), terminal); err != nil {
				return err
			}
			if err := withTerminalRawInput(cmd.InOrStdin(), func() error {
				if err := client.AttachTerminal(cmd.Context(), workspaceID, args[0], TerminalAttachOptions{
					Mode: terminalStreamModeWrite, Flow: terminalStreamFlowAck,
					AfterSeq: afterSeq, Cols: cols, Rows: rows,
				}, cmd.InOrStdin(), cmd.OutOrStdout()); err != nil {
					return err
				}
				return writeTerminalDetachNotice(
					cmd.Context(), cmd.OutOrStdout(), client, workspaceID, args[0],
				)
			}); err != nil {
				return err
			}
			return nil
		},
	}
	addTerminalWorkspaceFlag(command, &workspace)
	command.Flags().Uint64Var(&afterSeq, "after-seq", 0, "Resume after this byte sequence")
	command.Flags().Uint16Var(&cols, "cols", 80, "Terminal columns")
	command.Flags().Uint16Var(&rows, "rows", 24, "Terminal rows")
	configureSingleProfileReadCommand(command, deps)
	return command
}

func newTerminalKillCommand(deps commandDeps) *cobra.Command {
	var workspace, signal string
	command := &cobra.Command{
		Use: "kill <id>", Short: "Terminate a terminal", Args: terminalArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspaceID, err := terminalClientAndWorkspace(cmd, deps, workspace)
			if err != nil {
				return err
			}
			exit, err := client.DeleteTerminal(cmd.Context(), workspaceID, args[0], signal)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, terminalExitBundle(args[0], exit))
		},
	}
	addTerminalWorkspaceFlag(command, &workspace)
	command.Flags().StringVar(&signal, "signal", "HUP", "Signal: INT, TERM, KILL, or HUP")
	configureProfileMutationCommand(command, deps)
	return command
}

func terminalRecordBundle(record contract.TerminalInfoPayload) outputBundle {
	value := map[string]any{"terminal": record}
	return outputBundle{
		jsonValue: value,
		json:      terminalHTTPJSON(value),
		human: func() (string, error) {
			return fmt.Sprintf(
				"%s\t%s\t%s\t%s",
				record.ID,
				record.ProfileName,
				humanLabel(string(record.State)),
				record.Title,
			), nil
		},
	}
}

func terminalListBundle(
	cmd *cobra.Command,
	records []contract.TerminalInfoPayload,
	now func() time.Time,
) outputBundle {
	value := map[string]any{"terminals": records}
	return outputBundle{
		jsonValue: value,
		json:      terminalHTTPJSON(value),
		human: func() (string, error) {
			if len(records) == 0 {
				workspace, profile := terminalListScopeLabels(cmd)
				return fmt.Sprintf(
					humanLabel("No terminals in workspace %s (profile: %s). Open one: compozy terminal open"),
					workspace,
					profile,
				), nil
			}
			selection, _ := commandProfileReadSelection(cmd)
			headers := []string{"ID"}
			if selection.AllProfiles {
				headers = append(headers, "PROFILE")
			}
			headers = append(headers, "TITLE", "STATE", "SESSION", "PROGRAM", "CREATED")
			_, headers = humanTableLabels("", headers)
			lines := []string{strings.Join(headers, "\t")}
			for _, record := range records {
				fields := []string{string(record.ID)}
				if selection.AllProfiles {
					fields = append(fields, record.ProfileName)
				}
				fields = append(fields,
					record.Title,
					humanLabel(string(record.State)),
					terminalListSession(record.Owner),
					terminalListProgram(record.Foreground),
					terminalListAge(now, record.CreatedAt),
				)
				lines = append(lines, strings.Join(fields, "\t"))
			}
			return strings.Join(lines, "\n"), nil
		},
	}
}

func terminalListScopeLabels(cmd *cobra.Command) (string, string) {
	workspace := humanLabel(terminalCurrentWorkspaceLabel)
	if resolution, ok := commandWorkspaceResolution(cmd); ok {
		workspace = strings.TrimSpace(resolution.Name)
		if workspace == "" {
			workspace = strings.TrimSpace(resolution.ID)
		}
	}
	profile := configDefaultKey
	if selection, ok := commandProfileReadSelection(cmd); ok {
		if selection.AllProfiles {
			profile = humanLabel(cliAllValue)
		} else if strings.TrimSpace(selection.Profile) != "" {
			profile = strings.TrimSpace(selection.Profile)
		}
	}
	return workspace, profile
}

func terminalListSession(owner *contract.TerminalOwnerPayload) string {
	if owner == nil || owner.SessionID == "" {
		return terminalListEmptyCell
	}
	return owner.SessionID
}

func terminalListProgram(foreground *contract.TerminalForegroundPayload) string {
	if foreground == nil || foreground.Command == "" {
		return terminalListEmptyCell
	}
	return foreground.Command
}

func terminalListAge(now func() time.Time, createdAt time.Time) string {
	age := formatAge(now, createdAt)
	if age == "" {
		return terminalListEmptyCell
	}
	return fmt.Sprintf(humanLabel("%s ago"), age)
}

func terminalHTTPJSON(value any) func(*cobra.Command) error {
	return func(cmd *cobra.Command) error {
		return writeJSONWithoutWorkspaceResolution(cmd, value)
	}
}

func terminalExitBundle(id string, exit TerminalExitRecord) outputBundle {
	return outputBundle{
		jsonValue: map[string]any{"exit": exit},
		human: func() (string, error) {
			detail := humanLabel(exit.Cause)
			if exit.Signal != nil && strings.TrimSpace(*exit.Signal) != "" {
				detail += humanLabel(", signal ") + strings.TrimSpace(*exit.Signal)
			}
			if exit.Code != nil {
				detail += fmt.Sprintf(humanLabel(", exit code %d"), *exit.Code)
			}
			return fmt.Sprintf(humanLabel("%s terminated (%s)"), id, detail), nil
		},
	}
}

func requireTerminalInteractiveOutput(cmd *cobra.Command) error {
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return terminalInvalidRequest(err.Error(), err)
	}
	if mode != OutputHuman {
		return terminalInvalidRequest("interactive terminal streams require human output", nil)
	}
	return nil
}
