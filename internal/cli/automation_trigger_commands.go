package cli

import (
	"fmt"

	"github.com/compozy/compozy/internal/automation/model"

	"github.com/spf13/cobra"
)

const automationTriggerEventHelp = "Trigger event: session.created, session.stopped, " +
	"hook.<hook_name>.completed, webhook, or ext.*"

func newAutomationTriggersCreateCommand(deps commandDeps) *cobra.Command {
	input := automationTriggerCommandInput{}

	cmd := &cobra.Command{
		Use:   automationCreateKey,
		Short: "Create an automation trigger",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			bindAutomationAuthor(cmd, deps)
			request, err := buildAutomationTriggerCreateRequest(
				cmd,
				deps,
				client,
				input,
			)
			if err != nil {
				return err
			}

			created, err := client.CreateAutomationTrigger(cmd.Context(), request)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationTriggerBundle(created))
		},
	}
	bindTriggerActionError(cmd)
	bindAutomationTriggerCreateFlags(cmd, deps, &input)
	return cmd
}

// Return the same validation code as HTTP when a caller uses the schedule flag on a trigger.
func bindTriggerActionError(cmd *cobra.Command) {
	action := cmd.Flags().String("action", "", "")
	cmd.Flags().Lookup("action").Hidden = true
	cmd.PreRunE = func(*cobra.Command, []string) error {
		if *action != "" {
			return withCommandExitCode(2, model.ErrActionNeedsCheckMode)
		}
		return nil
	}
}

func bindAutomationTriggerCreateFlags(
	cmd *cobra.Command,
	deps commandDeps,
	input *automationTriggerCommandInput,
) {
	cmd.Flags().StringVar(&input.Name, automationNameKey, "", "Trigger name")
	cmd.Flags().
		StringVar(&input.ScopeRaw, automationScopeKey, "", "Trigger scope: user (aliases: @user, global) or workspace")
	cmd.Flags().StringVar(
		&input.EventRaw,
		automationEventKey,
		"",
		automationTriggerEventHelp,
	)
	cmd.Flags().
		StringVar(&input.WorkspaceRef, "workspace", "", "Override workspace binding (ID, name, or path)")
	bindAutomationCreateTargetFlags(cmd, &input.automationCreateTargetInput, true)
	cmd.Flags().StringArrayVar(
		&input.FilterFlags,
		"filter",
		nil,
		"Exact-match filter(s): key=value or comma-separated key=value pairs",
	)
	cmd.Flags().
		StringVar(&input.RetryRaw, automationRetryKey, "", `Retry policy: "none", "backoff", or "backoff:<max_retries>:<base_delay>"`)
	cmd.Flags().BoolVar(&input.Enabled, automationEnabledKey, false, "Create the trigger enabled or disabled")
	cmd.Flags().StringVar(&input.WebhookID, "webhook-id", "", "Stable webhook identifier override for webhook events")
	cmd.Flags().StringVar(&input.EndpointSlug, "endpoint-slug", "", "Public endpoint slug for webhook events")
	cmd.Flags().StringVar(&input.WebhookSecretValue, "webhook-secret-value", "", "Write-only webhook secret value")
	mustMarkFlagRequired(cmd, automationNameKey)
	input.automationTemplateFlags.bind(cmd, false)
	configureProfileMutationCommand(cmd, deps)
}

func newAutomationTriggersGetCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   automationGetIDValue,
		Short: "Show one automation trigger",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			trigger, err := client.GetAutomationTrigger(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationTriggerBundle(trigger))
		},
	}
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func newAutomationTriggersUpdateCommand(deps commandDeps) *cobra.Command {
	var template automationTemplateFlags
	var (
		name               string
		prompt             string
		eventRaw           string
		filterFlags        []string
		retryRaw           string
		enabled            bool
		webhookID          string
		endpointSlug       string
		webhookSecretValue string
	)

	cmd := &cobra.Command{
		Use:   automationUpdateIDValue,
		Short: "Update an automation trigger",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			bindAutomationAuthor(cmd, deps)
			request, err := buildAutomationTriggerUpdateRequest(
				cmd,
				automationTriggerCommandInput{
					automationTemplateFlags: template,
					Prompt:                  prompt,
					Name:                    name,
					EventRaw:                eventRaw,
					RetryRaw:                retryRaw,
					FilterFlags:             filterFlags,
					Enabled:                 enabled,
					WebhookID:               webhookID,
					EndpointSlug:            endpointSlug,
					WebhookSecretValue:      webhookSecretValue,
				},
			)
			if err != nil {
				return err
			}

			updated, err := client.UpdateAutomationTrigger(cmd.Context(), args[0], request)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationTriggerBundle(updated))
		},
	}
	bindTriggerActionError(cmd)
	cmd.Flags().StringVar(&name, automationNameKey, "", "Update the trigger name")
	cmd.Flags().StringVar(&prompt, automationPromptKey, "", "Update the prompt template body")
	cmd.Flags().StringVar(&eventRaw, automationEventKey, "", automationTriggerEventHelp)
	template.bind(cmd, true)
	cmd.Flags().
		StringArrayVar(&filterFlags, "filter", nil, "Replace filters with key=value entries")
	cmd.Flags().
		StringVar(&retryRaw, automationRetryKey, "", `Update retry policy: "none", "backoff", or "backoff:<max_retries>:<base_delay>"`)
	cmd.Flags().BoolVar(&enabled, automationEnabledKey, false, "Update the enabled state")
	cmd.Flags().StringVar(&webhookID, "webhook-id", "", "Update the stable webhook identifier")
	cmd.Flags().StringVar(&endpointSlug, "endpoint-slug", "", "Update the webhook endpoint slug")
	cmd.Flags().
		StringVar(&webhookSecretValue, "webhook-secret-value", "", "Write-only webhook secret value")
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func newAutomationTriggersDeleteCommand(deps commandDeps) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   automationDeleteIDValue,
		Short: "Delete an automation trigger",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			current, err := client.GetAutomationTrigger(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf(
				humanLabel("Delete the automation trigger %s (%s) for good?"),
				current.Name,
				current.ID,
			)
			if err := confirmDestructive(cmd, deps, question, yes); err != nil {
				return err
			}
			if err := client.DeleteAutomationTrigger(cmd.Context(), args[0]); err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationTriggerBundle(current))
		},
	}
	bindConfirmFlag(cmd, &yes)
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func newAutomationTriggersHistoryCommand(deps commandDeps) *cobra.Command {
	var (
		statusRaw string
		sinceRaw  string
		untilRaw  string
		last      int
		cursor    string
	)

	cmd := &cobra.Command{
		Use:   automationHistoryIDValue,
		Short: "Show run history for one automation trigger",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			query, err := parseAutomationRunListQuery(statusRaw, sinceRaw, untilRaw, last, cursor, deps.now)
			if err != nil {
				return err
			}

			runs, err := client.AutomationTriggerRuns(cmd.Context(), args[0], query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationRunListBundle(runs))
		},
	}
	cmd.Flags().StringVar(&statusRaw, automationStatusKey, "", "Filter by run status")
	cmd.Flags().
		StringVar(&sinceRaw, "since", "", automationRunSinceHelp)
	cmd.Flags().
		StringVar(&untilRaw, "until", "", automationRunUntilHelp)
	cmd.Flags().IntVar(&last, "last", 50, "Maximum runs per page (0 uses 50; maximum 200)")
	cmd.Flags().StringVar(&cursor, "cursor", "", "Continue after page.next_cursor (time filters must be RFC3339)")
	configureProfileReadCommand(cmd, deps)
	addWideTableFlag(cmd)
	return cmd
}
