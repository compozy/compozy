package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/spf13/cobra"
)

func newAutomationSuggestionsCommand(deps commandDeps) *cobra.Command {
	var workspaceRef string
	var statusRaw string
	cmd := &cobra.Command{
		Use:   "suggestions",
		Short: "Review consent-first automation suggestions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if wantsAllWorkspaces(cmd) {
				return writeAggregateCatalog(cmd, deps, aggregateSuggestions)
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			status, err := parseAutomationSuggestionStatus(statusRaw)
			if err != nil {
				return err
			}
			workspaceID, err := resolveSuggestionWorkspaceID(cmd, deps, client, workspaceRef)
			if err != nil {
				return err
			}
			response, err := client.ListAutomationSuggestions(cmd.Context(), workspaceID, status)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationSuggestionListBundle(response))
		},
	}
	cmd.PersistentFlags().StringVar(&workspaceRef, "workspace", "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(&statusRaw, automationStatusKey, string(automationpkg.SuggestionStatusPending),
		"Filter by status: pending, accepted, or dismissed")
	cmd.AddCommand(newAutomationSuggestionAcceptCommand(deps, &workspaceRef))
	cmd.AddCommand(newAutomationSuggestionDismissCommand(deps, &workspaceRef))
	configureProfileReadCommand(cmd, deps)
	addAllWorkspacesFlag(cmd)
	return cmd
}

func newAutomationSuggestionAcceptCommand(deps commandDeps, workspaceRef *string) *cobra.Command {
	var rawJob string
	cmd := &cobra.Command{
		Use:   "accept <id>",
		Short: "Accept a suggestion and create its Job",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			workspaceID, err := resolveSuggestionWorkspaceID(cmd, deps, client, *workspaceRef)
			if err != nil {
				return err
			}
			var job *AutomationJobCreateRequest
			if cmd.Flags().Changed("job") {
				decoder := json.NewDecoder(strings.NewReader(rawJob))
				decoder.DisallowUnknownFields()
				if err := decoder.Decode(&job); err != nil || job == nil || !json.Valid([]byte(rawJob)) {
					return cliErrorf("Use --job with one valid job object in JSON.")
				}
			}
			ctx := withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps))
			accepted, err := client.AcceptAutomationSuggestion(ctx, workspaceID, args[0], job)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationSuggestionAcceptanceBundle(&accepted))
		},
	}
	cmd.Flags().StringVar(&rawJob, "job", "", "Supply the edited job as a JSON object")
	return cmd
}

func newAutomationSuggestionDismissCommand(deps commandDeps, workspaceRef *string) *cobra.Command {
	return &cobra.Command{
		Use:   "dismiss <id>",
		Short: "Dismiss an automation suggestion",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			workspaceID, err := resolveSuggestionWorkspaceID(cmd, deps, client, *workspaceRef)
			if err != nil {
				return err
			}
			dismissed, err := client.DismissAutomationSuggestion(cmd.Context(), workspaceID, args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationSuggestionBundle(&dismissed.Suggestion))
		},
	}
}

func resolveSuggestionWorkspaceID(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	workspaceRef string,
) (string, error) {
	resolution, err := resolveCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspaceResolutionRequest{FlagRef: workspaceRef},
	)
	if err != nil {
		return "", err
	}
	return resolution.ID, nil
}

func parseAutomationSuggestionStatus(raw string) (automationpkg.SuggestionStatus, error) {
	status := automationpkg.SuggestionStatus(strings.TrimSpace(raw))
	if status == "" {
		return "", cliErrorf("cli: automation suggestion status is required")
	}
	if err := status.Validate("status"); err != nil {
		return "", &cliContextError{cause: err, render: func(format OutputFormat) string {
			if format != OutputHuman || !usePortuguese() {
				return err.Error()
			}
			return fmt.Sprintf(
				humanLabel("status must be one of %q, %q, or %q: %q"),
				automationpkg.SuggestionStatusPending,
				automationpkg.SuggestionStatusAccepted,
				automationpkg.SuggestionStatusDismissed,
				status,
			)
		}}
	}
	return status, nil
}
