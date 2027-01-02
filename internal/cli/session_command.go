package cli

import "github.com/spf13/cobra"

func newSessionCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   sessionSessionKey,
		Short: "Manage CompozyOS sessions",
	}

	cmd.AddCommand(
		newSessionListCommand(deps),
		newSessionMessagesCommand(deps),
		newSessionSubagentsCommand(deps),
		newSessionInteractionsCommand(deps),
		newSessionPendingCommand(deps),
		newSessionStopCommand(deps),
		newSessionProcessesCommand(deps),
		newSessionRenameCommand(deps),
		newSessionWorkLinkCommand(deps, false),
		newSessionWorkLinkCommand(deps, true),
		newSessionReparentCommand(deps),
		newSessionMoveToProfileCommand(deps),
		newSessionReleaseCheckoutCommand(deps),
		newSessionFolderCommand(deps),
		newLabelCommand(deps, false), newLabelCommand(deps, true), newRootLabelsCommand(deps),
		newSessionMoveCommand(deps),
		newSessionReorderCommand(deps),
		newSessionArchiveCommand(deps),
		newSessionUnarchiveCommand(deps),
		newSessionLaterCommand(deps),
		newSessionResumeLaterCommand(deps),
		newSessionPinCommand(deps),
		newSessionUnpinCommand(deps),
		newSessionMarkSeenCommand(deps),
		newSessionRemoveCommand(deps),
		newSessionSoulCommand(deps),
		newSessionHealthCommand(deps),
		newSessionStatusCommand(deps),
		newSessionMCPCommand(deps),
		newSessionCommandsCommand(deps),
		newSessionPanelCommand(deps),
		newSessionToolGrantCommand(deps),
		newSessionChangesCommand(deps),
		newSessionCompactCommand(deps),
		newSessionUsageCommand(deps),
		newSessionPRCommand(deps),
		newSessionInspectCommand(deps),
		newSessionResumeCommand(deps),
		newSessionRecapCommand(deps),
		newSessionRepairCommand(deps),
		newSessionCheckpointsCommand(deps),
		newSessionRewindCommand(deps),
		newSessionApproveCommand(deps),
		newSessionClarifyCommand(deps),
		newSessionWaitCommand(deps),
		newSessionPromptCancelCommand(deps),
		newSessionInputCommand(deps),
		newSessionAttachmentsCommand(deps),
		newSessionEventsCommand(deps),
		newSessionHistoryCommand(deps),
		newSessionCleanupCommand(deps),
		newSessionSearchCommand(deps),
		newSessionOutlineCommand(deps),
		newSessionTraceCommand(deps),
		newSessionRuntimeCommand(deps),
		newSessionWorktreeCommand(deps),
		newSessionGoalCommand(deps),
	)
	configureSessionProfileCommands(cmd, deps)
	// Session creation selects the controller or a named computer before it resolves the profile.
	cmd.AddCommand(newSessionCreateCommand(deps))
	// A managed prompt resolves the caller profile on the source computer.
	cmd.AddCommand(newSessionPromptCommand(deps))
	// Continue and fork are not profile-scoped reads (the new session inherits the
	// source's profile), and the profile read step resolves the cwd workspace through
	// a detail read that lists, and so repairs, its sessions: the source must stay
	// unchanged, so they resolve their source themselves.
	cmd.AddCommand(newSessionContinueCommand(deps))
	cmd.AddCommand(newSessionForkCommand(deps))
	cmd.AddCommand(newSessionSideCommand(deps))
	// One index covers every profile of the daemon.
	cmd.AddCommand(newSessionSearchIndexCommand(deps))
	// The controller resolves the profile of the source session and the selected destination.
	cmd.AddCommand(newSessionMoveToComputerCommand(deps))

	return cmd
}

func configureSessionProfileCommands(cmd *cobra.Command, deps commandDeps) {
	for _, child := range cmd.Commands() {
		if child.HasSubCommands() {
			configureSessionProfileCommands(child, deps)
		}
		if child.RunE == nil || child.Flags().Lookup(allProfilesFlagName) != nil {
			continue
		}
		configureSingleProfileCommand(child, deps)
	}
}
