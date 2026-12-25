package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/observe"
	"github.com/spf13/cobra"
)

const (
	observeCommandKey         = "observe"
	observeOverviewCommandKey = "overview"
	observeSectionKey         = "section"
	observeSectionMeta        = "meta"

	observeUsageSectionKey = "usage"
	observeTokensLabel     = "tokens"
	observeApprovalsLabel  = "approvals"
	observeWindowLabel     = "window"
	observeLabelCompleted  = "completed"
	observeLabelFailed     = "failed"
	observeCostUnknown     = "unknown"
	overviewLabelPrefix    = "overview."
)

func newObserveCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   observeCommandKey,
		Short: "Inspect runtime observability read models",
	}
	cmd.AddCommand(newObserveOverviewCommand(deps), newObserveActivityCommand(deps))
	return cmd
}

func newObserveOverviewCommand(deps commandDeps) *cobra.Command {
	var workspace string
	var usageWindow int

	cmd := &cobra.Command{
		Use:   observeOverviewCommandKey,
		Short: "Show the home overview: what agents did, what needs you, what it costs",
		Example: `  # Show the home overview
  compozy observe overview

  # Return the machine-readable overview for agents
  compozy observe overview -o json

  # Scope aggregates to one workspace with a 7-day usage window
  compozy observe overview --workspace launch-hq --usage-window 7`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("usage-window") {
				if err := observe.ValidateUsageWindowDays(usageWindow); err != nil {
					return cliErrorf("--usage-window must be 7, 30, or 90")
				}
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			workspaceID, err := resolveOptionalWorkspaceOverride(
				cmd.Context(),
				cmd,
				deps,
				client,
				workspace,
			)
			if err != nil {
				return err
			}
			response, err := client.ObserveOverview(cmd.Context(), ObserveOverviewQuery{
				Workspace:       workspaceID,
				UsageWindowDays: usageWindow,
			})
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, observeOverviewBundle(&response.Overview))
		},
	}

	cmd.Flags().
		StringVar(&workspace, "workspace", "", "Override workspace filter (ID, name, or path)")
	cmd.Flags().IntVar(&usageWindow, "usage-window", 0, "Usage window in days: 7, 30, or 90 (default 30)")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func observeOverviewBundle(overview *contract.ObserveOverviewPayload) outputBundle {
	return outputBundle{
		jsonValue: overview,
		json: func(cmd *cobra.Command) error {
			return writeJSONWithoutWorkspaceResolution(cmd, overview)
		},
		jsonl: func(cmd *cobra.Command) error {
			if err := writeJSONLine(cmd, map[string]any{
				observeSectionKey: observeSectionMeta,
				cliSchemaVersion:  overview.SchemaVersion,
				"generated_at":    overview.GeneratedAt,
			}); err != nil {
				return err
			}
			sections := []struct {
				name  string
				value any
			}{
				{configAttentionKey, overview.Attention},
				{"today", overview.Today},
				{"outcomes", overview.Outcomes},
				{observeUsageSectionKey, overview.Usage},
				{"pulse", overview.Pulse},

				{"system", overview.System},
				{"freshness", overview.Freshness},
			}
			for _, section := range sections {
				if err := writeJSONLine(cmd, map[string]any{
					observeSectionKey: section.name,
					section.name:      section.value,
				}); err != nil {
					return err
				}
			}
			return nil
		},
		human: func() (string, error) {
			return renderObserveOverviewHuman(overview), nil
		},
	}
}

func renderObserveOverviewHuman(overview *contract.ObserveOverviewPayload) string {
	sections := []string{
		renderHumanSection("Needs you", []keyValue{
			{Label: "total", Value: OutputHuman.count(overview.Attention.Total)},
			{Label: observeApprovalsLabel, Value: OutputHuman.count(overview.Attention.ByKind[attentionKindApproval])},
			{Label: "needs input", Value: OutputHuman.count(overview.Attention.ByKind[attentionKindNeedsInput])},
			{Label: "failures", Value: OutputHuman.count(overview.Attention.ByKind[attentionKindFailure])},
		}),
		renderHumanSection("Today", []keyValue{
			{Label: "runs completed", Value: OutputHuman.count(overview.Today.RunsCompleted)},
			{Label: "runs failed", Value: OutputHuman.count(overview.Today.RunsFailed)},
			{Label: "sessions finished", Value: OutputHuman.count(overview.Today.SessionsFinished)},
		}),
		renderHumanSection(
			humanQuantity(int64(overview.Outcomes.WindowDays), "Outcomes · last day", "Outcomes · last %s days"),
			[]keyValue{
				{
					Label: humanState(overviewLabelPrefix, observeLabelCompleted),
					Value: OutputHuman.count(overview.Outcomes.Completed),
				},
				{
					Label: humanState(overviewLabelPrefix, observeLabelFailed),
					Value: OutputHuman.count(overview.Outcomes.Failed),
				},
				{
					Label: humanState(overviewLabelPrefix, cliCanceledKey),
					Value: OutputHuman.count(overview.Outcomes.Canceled),
				},
				{Label: "success", Value: fmt.Sprintf("%.0f%%", overview.Outcomes.SuccessPct)},
			},
		),
		renderHumanSection("Usage", renderOverviewUsageRows(&overview.Usage)),
		renderHumanSection(
			humanQuantity(int64(overview.Pulse.WindowDays), "Pulse · last day", "Pulse · last %s days"),
			renderOverviewPulseRows(&overview.Pulse),
		),
		renderHumanSection("System", []keyValue{
			{
				Label: "hooks today",
				Value: humanQuantity(int64(overview.System.HookRunsToday), "1 run", "%s runs") + " · " +
					humanQuantity(int64(overview.System.HookFailuresToday), "1 failed", "%s failed"),
			},
			{Label: "retention", Value: humanQuantity(int64(overview.System.RetentionDays), "1 day", "%s days")},
		}),
	}
	return strings.Join(sections, "\n")
}

func renderOverviewUsageRows(usage *contract.OverviewUsagePayload) []keyValue {
	rows := []keyValue{
		{Label: humanState(overviewLabelPrefix, observeWindowLabel), Value: fmt.Sprintf("%dd", usage.WindowDays)},
		{Label: observeTokensLabel, Value: humanNumber(usage.TotalTokens)},
		{Label: "cost", Value: renderOverviewCost(usage)},
	}
	if usage.Truncated {
		rows = append(rows, keyValue{
			Label: "retention",
			Value: humanQuantity(int64(usage.RetentionDays), "bounded to 1 day", "bounded to %s days"),
		})
	}
	return rows
}

func renderOverviewPulseRows(pulse *contract.OverviewPulsePayload) []keyValue {
	rows := []keyValue{}
	if pulse.Busiest != nil {
		rows = append(rows, keyValue{
			Label: "busiest hour",
			Value: fmt.Sprintf(
				"%s %02d:00 · %s",
				overviewWeekdayLabel(pulse.Busiest.Weekday),
				pulse.Busiest.Hour,
				humanQuantity(int64(pulse.Busiest.Events), "1 event", "%s events"),
			),
		})
	}
	if pulse.LongestSession != nil {
		rows = append(rows, keyValue{
			Label: "longest session",
			Value: fmt.Sprintf(
				"%s · %s · %s",
				pulse.LongestSession.AgentName,
				formatOverviewDuration(pulse.LongestSession.DurationSeconds),
				humanDateOnly(pulse.LongestSession.Date),
			),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, keyValue{Label: "activity", Value: humanLabel("no events in window")})
	}
	return rows
}

const (
	attentionKindApproval   = "approval"
	attentionKindNeedsInput = "needs_input"
	attentionKindFailure    = "failure"
)

func renderOverviewCost(usage *contract.OverviewUsagePayload) string {
	if usage.EstimatedCost == nil {
		if usage.CostStatus != "" {
			return humanLabel(usage.CostStatus)
		}
		return humanLabel(observeCostUnknown)
	}
	amount := fmt.Sprintf("%.2f", *usage.EstimatedCost)
	if usePortuguese() {
		amount = portugueseAmount(amount)
	}
	return fmt.Sprintf("%s %s (%s)", amount, usage.CostCurrency, humanLabel(usage.CostStatus))
}

func formatOverviewDuration(seconds int64) string {
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	minutes := seconds / 60
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%dh %02dm", minutes/60, minutes%60)
}

func overviewWeekdayLabel(weekday int) string {
	labels := [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	if weekday < 0 || weekday >= len(labels) {
		return "?"
	}
	return humanLabel(labels[weekday])
}
