package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newJobPrecheckCommand(deps commandDeps) *cobra.Command {
	parent := &cobra.Command{Use: "precheck", Short: "Inspect a job precheck"}
	cmd := &cobra.Command{
		Use: "test <id>", Short: "Test the saved precheck without changing its position", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			bindAutomationAuthor(cmd, deps)
			result, err := client.TestAutomationPrecheck(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationPrecheckBundle(result))
		},
	}
	configureProfileMutationCommand(cmd, deps)
	parent.AddCommand(cmd)
	return parent
}

func newTriggerTemplatesCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use: "templates", Short: "List automation trigger templates", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			bindAutomationAuthor(cmd, deps)
			response, err := client.ListAutomationTriggerTemplates(cmd.Context())
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, listBundle(
				response,
				response.Templates,
				"Trigger Templates",
				[]string{
					"ID",
					automationSourceValue,
					"Needs",
				},
				"automation_trigger_templates",
				[]string{"id", automationSourceKey, "needs"},
				func(t contract.AutomationTriggerTemplate) []string {
					return []string{t.ID, humanLabel(t.Source), humanLabel(t.Needs)}
				},
				func(t contract.AutomationTriggerTemplate) []string { return []string{t.ID, t.Source, t.Needs} },
			))
		},
	}
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func newDiscardedListCommand(deps commandDeps, owner string) *cobra.Command {
	parent := &cobra.Command{Use: "discarded", Short: "Inspect discarded events"}
	cmd := &cobra.Command{
		Use: "list <id>", Short: "List discarded events and failed rules", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			bindAutomationAuthor(cmd, deps)
			response, err := client.ListAutomationDiscardedEvents(cmd.Context(), owner, args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, listBundle(
				response,
				response.Events,
				"Discarded Events",
				[]string{
					"ID",
					"When",
					"Title",
					"Failed Rule",
				},
				"automation_discarded_events",
				[]string{"id", "at", "title", "failed_rule"},
				func(e contract.AutomationDiscardedEvent) []string {
					return []string{e.ID, humanTime(e.At), e.Title, e.FailedRule}
				},
				func(e contract.AutomationDiscardedEvent) []string {
					return []string{e.ID, formatTime(e.At), e.Title, e.FailedRule}
				},
			))
		},
	}
	configureProfileReadCommand(cmd, deps)
	parent.AddCommand(cmd)
	return parent
}

func newDiscardedRunCommand(deps commandDeps) *cobra.Command {
	parent := &cobra.Command{Use: "discarded", Short: "Manage discarded events"}
	cmd := &cobra.Command{
		Use: "run <id>", Short: "Run the saved event once or return its previous run", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			bindAutomationAuthor(cmd, deps)
			run, err := client.ReplayAutomationDiscardedEvent(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationRunBundle(run))
		},
	}
	configureProfileMutationCommand(cmd, deps)
	parent.AddCommand(cmd)
	return parent
}

func automationPrecheckBundle(result contract.AutomationPrecheckResponse) outputBundle {
	return outputBundle{
		jsonValue: result,
		human: func() (string, error) {
			return renderHumanSection("Precheck", []keyValue{
				{Label: "Result", Value: humanPrecheckResult(result.Result)},
				{Label: "Checked", Value: stringOrDash(result.Checked)},
				{Label: "Changes", Value: OutputHuman.count(result.ChangeCount)},
				{Label: cliOutputStateValue, Value: humanLabel("The test did not change the state.")},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("automation_precheck", []string{clientResultKey, "checked", "change_count"},
				[]string{result.Result, result.Checked, strconv.Itoa(result.ChangeCount)}), nil
		},
	}
}

func humanPrecheckResult(result string) string {
	return humanLabel(strings.ReplaceAll(result, "_", " "))
}

func automationRunReason(item RunRecord) string {
	if item.PrecheckResult == "" {
		return OutputHuman.domainLabel("run_reason.", automationRunMetadataString(item.Metadata, cliReasonKey))
	}
	reason := humanPrecheckResult(item.PrecheckResult)
	if item.QuietCount > 0 {
		return fmt.Sprintf(
			humanLabel("%s. Checks since %s: %s"),
			reason,
			humanTime(item.QuietSince),
			OutputHuman.count(item.QuietCount),
		)
	}
	if item.ChangeCount > 0 {
		return fmt.Sprintf(humanLabel("%s. Changes: %s"), reason, OutputHuman.count(item.ChangeCount))
	}
	return reason
}
