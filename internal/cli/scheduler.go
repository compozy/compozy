package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/retired"
	"github.com/spf13/cobra"
)

const (
	schedulerKey              = "scheduler"
	schedulerStatusKey        = "status"
	schedulerPauseKey         = "pause"
	schedulerResumeKey        = "resume"
	schedulerDrainKey         = "drain"
	schedulerBacklogKey       = "backlog"
	schedulerPausedValue      = "Paused"
	schedulerPausedByValue    = "Paused By"
	schedulerPausedAtValue    = "Paused At"
	schedulerActiveClaimValue = "Active Claims"
	schedulerQueuedRunValue   = "Queued Executions"
	schedulerNeedsAttnValue   = "Needs Attention Executions"
	schedulerTimedOutValue    = "Timed Out"
	schedulerRemainingValue   = "Remaining Claims"
	defaultSchedulerDrainFlag = "60s"
)

func newSchedulerCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   schedulerKey,
		Short: "Inspect and control Loop execution scheduler dispatch",
		Example: `  # Show scheduler pause state and queue pressure
  compozy scheduler status

  # Pause all new scheduler dispatch while active claims continue
  compozy scheduler pause --reason "incident response"

  # Pause and wait up to 30 seconds for active claims to finish
  compozy scheduler drain --timeout 30s`,
	}
	cmd.AddCommand(newSchedulerStatusCommand(deps))
	cmd.AddCommand(newSchedulerPauseCommand(deps))
	cmd.AddCommand(newSchedulerResumeCommand(deps))
	cmd.AddCommand(newSchedulerDrainCommand(deps))
	cmd.AddCommand(newSchedulerBacklogCommand())
	return cmd
}

func newSchedulerStatusCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   schedulerStatusKey,
		Short: "Show scheduler pause and queue pressure",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.SchedulerStatus(cmd.Context())
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, schedulerStatusBundle(record))
		},
	}
	return cmd
}

func newSchedulerPauseCommand(deps commandDeps) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   schedulerPauseKey,
		Short: "Pause new scheduler dispatch",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.PauseScheduler(
				cmd.Context(),
				SchedulerPauseRequest{Reason: strings.TrimSpace(reason)},
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, schedulerStatusBundle(record))
		},
	}
	cmd.Flags().StringVar(&reason, cliReasonKey, "", "Optional scheduler pause reason")
	return cmd
}

func newSchedulerResumeCommand(deps commandDeps) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   schedulerResumeKey,
		Short: "Resume scheduler dispatch",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.ResumeScheduler(
				cmd.Context(),
				SchedulerResumeRequest{Reason: strings.TrimSpace(reason)},
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, schedulerStatusBundle(record))
		},
	}
	cmd.Flags().StringVar(&reason, cliReasonKey, "", "Optional scheduler resume reason")
	return cmd
}

func newSchedulerDrainCommand(deps commandDeps) *cobra.Command {
	var reason string
	var timeoutRaw string
	cmd := &cobra.Command{
		Use:   schedulerDrainKey,
		Short: "Pause dispatch and wait for active execution claims to finish",
		Args:  cobra.NoArgs,
		Example: `  # Drain active claims with the default timeout
  compozy scheduler drain

  # Return immediately after pausing dispatch
  compozy scheduler drain --timeout 0s`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			request := SchedulerDrainRequest{Reason: strings.TrimSpace(reason)}
			if cmd.Flags().Changed(cliTimeoutKey) {
				seconds, err := parseSchedulerDrainTimeout(timeoutRaw)
				if err != nil {
					return err
				}
				request.TimeoutSeconds = &seconds
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.DrainScheduler(cmd.Context(), request)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, schedulerDrainBundle(record))
		},
	}
	cmd.Flags().StringVar(&reason, cliReasonKey, "", "Optional scheduler drain reason")
	cmd.Flags().StringVar(
		&timeoutRaw,
		cliTimeoutKey,
		defaultSchedulerDrainFlag,
		fmt.Sprintf(
			"Drain wait timeout as whole seconds from 0s through %ds; 0s returns immediately",
			contract.SchedulerDrainTimeoutMaxSeconds,
		),
	)
	return cmd
}

func newSchedulerBacklogCommand() *cobra.Command {
	return &cobra.Command{
		Use:                schedulerBacklogKey,
		Short:              "Retired in " + retired.RemovalVersion + " (use compozy loop executions --status queued)",
		Hidden:             true,
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return retiredTaskCommandError(
				`compozy scheduler backlog was removed in %s. Use "compozy loop executions --status queued" instead.`,
			)
		},
	}
}

func schedulerStatusBundle(record SchedulerStatusRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderHumanSection("Scheduler", []keyValue{
				{Label: schedulerPausedValue, Value: humanBool(record.Paused)},
				{Label: schedulerPausedByValue, Value: stringOrDash(record.PausedBy)},
				{Label: schedulerPausedAtValue, Value: stringOrDash(humanTimePtr(record.PausedAt))},
				{Label: cliReasonValue, Value: stringOrDash(record.PausedReason)},
				{Label: schedulerActiveClaimValue, Value: OutputHuman.count(record.ActiveClaimCount)},
				{Label: schedulerQueuedRunValue, Value: OutputHuman.count(record.QueuedRunCount)},
				{Label: schedulerNeedsAttnValue, Value: OutputHuman.count(record.NeedsAttentionRunCount)},
				{Label: "As Of", Value: stringOrDash(humanTime(record.AsOf))},
			}), nil
		},
		toon: func() (string, error) {
			return renderJSONPreview(record)
		},
	}
}

func schedulerDrainBundle(record SchedulerDrainRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderHumanSection("Scheduler Drain", []keyValue{
				{Label: cliCompletedValue, Value: humanBool(record.Completed)},
				{Label: schedulerTimedOutValue, Value: humanBool(record.TimedOut)},
				{Label: schedulerRemainingValue, Value: OutputHuman.count(record.RemainingClaims)},
				{Label: "Started", Value: stringOrDash(humanTime(record.StartedAt))},
				{Label: "Completed At", Value: stringOrDash(humanTime(record.CompletedAt))},
				{Label: schedulerPausedValue, Value: humanBool(record.Scheduler.Paused)},
				{Label: schedulerActiveClaimValue, Value: OutputHuman.count(record.Scheduler.ActiveClaimCount)},
			}), nil
		},
		toon: func() (string, error) {
			return renderJSONPreview(record)
		},
	}
}

func parseSchedulerDrainTimeout(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, cliErrorf("cli: --timeout cannot be empty")
	}
	timeout, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, wrapCLIError("cli: parse --timeout", err)
	}
	if timeout < 0 {
		return 0, cliErrorf("cli: --timeout must be non-negative: %s", trimmed)
	}
	if timeout%time.Second != 0 {
		return 0, cliErrorf("cli: --timeout must use whole seconds: %s", trimmed)
	}
	seconds := int64(timeout / time.Second)
	if seconds > contract.SchedulerDrainTimeoutMaxSeconds {
		return 0, &cliContextError{render: func(format OutputFormat) string {
			return fmt.Sprintf(
				format.label("cli: --timeout exceeds the supported maximum of %s seconds: %s"),
				format.number(contract.SchedulerDrainTimeoutMaxSeconds),
				trimmed,
			)
		}}
	}
	return seconds, nil
}
