package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	statusCommandKey          = "status"
	doctorCommandKey          = "doctor"
	statusDiagnosticsKey      = "diagnostics"
	statusLogTailKey          = "log_tail"
	statusMCPServersKey       = "mcp_servers"
	statusSubprocessHealthKey = "subprocess_health"
	statusSectionKey          = "section"
	statusOTelDisabled        = "disabled"
	statusOTelInactive        = "inactive_observability_disabled"
	statusOTelPending         = "pending"
)

func newStatusCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   statusCommandKey,
		Short: "Show consolidated runtime status",
		Example: `  # Show runtime status
  compozy status

  # Return machine-readable status for agents
  compozy status -o json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			status, err := client.Status(cmd.Context())
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, statusBundle(&status, deps.now))
		},
	}
}

func newDoctorCommand(deps commandDeps) *cobra.Command {
	var only []string
	var exclude []string
	var quiet bool

	cmd := &cobra.Command{
		Use:   doctorCommandKey,
		Short: "Run runtime diagnostics",
		Example: `  # Run diagnostics
  compozy doctor

  # Return diagnostic items for agents
  compozy doctor -o json

  # Run only provider and MCP diagnostics
  compozy doctor --only provider --only mcp`,
		PreRunE: func(cmd *cobra.Command, _ []string) error { return rejectMachineProfileFlag(cmd) },
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			result, err := client.Doctor(cmd.Context(), DoctorQuery{
				Only:    only,
				Exclude: exclude,
				Quiet:   quiet,
			})
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, doctorBundle(result))
		},
	}
	configureMachineProfileFlag(cmd, false)
	cmd.Flags().StringSliceVar(&only, "only", nil, "Run only the named probe ids or categories")
	cmd.Flags().StringSliceVar(&exclude, "exclude", nil, "Exclude the named probe ids or categories")
	cmd.Flags().BoolVar(&quiet, "quiet", false, "Omit OK diagnostics")
	return cmd
}

func statusBundle(status *StatusRecord, now func() time.Time) outputBundle {
	return outputBundle{
		jsonValue: status,
		jsonl: func(cmd *cobra.Command) error {
			if err := writeStatusSection(cmd, configDaemonKey, status.Daemon); err != nil {
				return err
			}
			if err := writeStatusSection(cmd, extensionHealthKey, status.Health); err != nil {
				return err
			}
			if err := writeStatusSection(cmd, statusSubprocessHealthKey, status.SubprocessHealth); err != nil {
				return err
			}
			if err := writeStatusSection(cmd, configProvidersKey, status.Providers); err != nil {
				return err
			}
			if err := writeStatusSection(cmd, statusMCPServersKey, status.MCPServers); err != nil {
				return err
			}
			return writeJSONLine(cmd, map[string]any{
				statusSectionKey: statusDiagnosticsKey,
				configConfigKey:  status.Config,
				statusLogTailKey: status.LogTail,
			})
		},
		human: func() (string, error) {
			return renderStatusHuman(status, now), nil
		},
		toon: func() (string, error) {
			return renderStatusToon(status, now), nil
		},
	}
}

func writeStatusSection(cmd *cobra.Command, section string, value any) error {
	return writeJSONLine(cmd, map[string]any{statusSectionKey: section, section: value})
}

func doctorBundle(result DoctorRecord) outputBundle {
	return outputBundle{
		jsonValue: result,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLines(cmd, result.Items)
		},
		human: func() (string, error) {
			rows := make([][]string, 0, len(result.Items))
			for _, item := range result.Items {
				rows = append(rows, []string{
					humanLabel(item.Severity),
					humanLabel(item.Category),
					item.Code,
					item.Title,
					firstNonEmptyString(item.SuggestedCommand, "-"),
				})
			}
			header := renderHumanSection("Doctor", []keyValue{
				{Label: daemonStatusValue, Value: humanRuntimeState(result.Status)},
				{Label: "Generated", Value: humanTime(result.GeneratedAt)},
				{Label: cliDurationValue, Value: humanNumber(result.DurationMS) + "ms"},
				{Label: "Items", Value: OutputHuman.count(result.Summary.Total)},
			})
			table := renderHumanTable(
				"Diagnostics",
				[]string{cliSeverityValue, "Category", cliCodeValue, "Title", cliCommandValue},
				rows,
			)
			return header + "\n\n" + table, nil
		},
		toon: func() (string, error) {
			return renderToonObject("doctor", []string{daemonStatusKey, cliItemsKey, cliDurationMSKey}, []string{
				result.Status,
				strconv.Itoa(result.Summary.Total),
				strconv.FormatInt(result.DurationMS, 10),
			}), nil
		},
	}
}

func statusSessionCount(sessions contract.SessionAggregatePayload) string {
	label := "%s active / %s total"
	if usePortuguese() && sessions.Active == 1 {
		label = "%s active session / %s total"
	}
	return fmt.Sprintf(humanLabel(label), OutputHuman.count(sessions.Active), OutputHuman.count(sessions.Total))
}

func statusAttentionLabel(count int) string {
	label := "%s loop executions"
	if usePortuguese() && count == 1 {
		label = "%s loop execution"
	}
	return fmt.Sprintf(humanLabel(label), OutputHuman.count(count))
}

func renderStatusHuman(status *StatusRecord, now func() time.Time) string {
	daemonRows := []keyValue{
		{Label: daemonStatusValue, Value: stringOrDash(humanRuntimeState(status.Daemon.Status))},
		{Label: cliPIDValue, Value: intOrDash(status.Daemon.PID)},
		{Label: daemonStartedValue, Value: stringOrDash(humanTime(status.Daemon.StartedAt))},
		{Label: cliUptimeValue, Value: stringOrDash(formatAge(now, status.Daemon.StartedAt))},
		{Label: "Socket", Value: stringOrDash(status.Daemon.Socket)},
		{Label: "HTTP", Value: statusHTTPAddress(status)},
		{Label: "Sessions", Value: statusSessionCount(status.Sessions)},
		{Label: "Health", Value: stringOrDash(humanRuntimeState(status.Health.Status))},
		{Label: "Subprocess Health", Value: stringOrDash(humanRuntimeState(status.SubprocessHealth.Status))},
		{
			Label: "Needs Attention",
			Value: statusAttentionLabel(statusNeedsAttentionExecutions(status.LoopExecutions)),
		},
		{Label: "Config", Value: stringOrDash(humanRuntimeState(status.Config.Status))},
		{Label: "OTel", Value: statusOTelLine(status.OTel)},
		{Label: "Log Tail", Value: stringOrDash(humanRuntimeState(status.LogTail.Status))},
	}
	sections := []string{renderHumanSection(cliRuntimeValue, daemonRows)}
	if len(status.Providers) > 0 {
		rows := make([][]string, 0, len(status.Providers))
		for _, provider := range status.Providers {
			defaultValue := ""
			if provider.Default {
				defaultValue = humanLabel(yesFlagName)
			}
			rows = append(rows, []string{
				provider.Name,
				humanRuntimeState(provider.State),
				humanRuntimeState(provider.Mode),
				defaultValue,
				firstNonEmptyString(provider.Message, "-"),
			})
		}
		sections = append(sections, renderHumanTable(
			"Providers",
			[]string{providerNameValue, providerStateValue, cliOutputModeValue, "Default", providerMessageValue},
			rows,
		))
	}
	if len(status.MCPServers) > 0 {
		rows := make([][]string, 0, len(status.MCPServers))
		for _, server := range status.MCPServers {
			rows = append(rows, []string{
				server.Name,
				humanRuntimeState(server.RuntimeStatus),
				humanRuntimeState(server.State),
				OutputHuman.count(server.ToolCount),
				firstNonEmptyString(server.Reason, "-"),
			})
		}
		sections = append(sections, renderHumanTable(
			"MCP Servers",
			[]string{
				providerNameValue,
				cliRuntimeValue,
				providerStateValue,
				toolOperatorToolsValue,
				authoredContextReasonValue,
			},
			rows,
		))
	}
	return strings.Join(sections, "\n\n")
}

func renderStatusToon(status *StatusRecord, now func() time.Time) string {
	return renderToonObject("status", []string{
		daemonStatusKey,
		cliPIDKey,
		"uptime",
		extensionHealthKey,
		"sessions_active",
		"sessions_total",
		configProvidersKey,
		statusMCPServersKey,
		statusSubprocessHealthKey,
		"needs_attention_runs",
		configConfigKey,
	}, []string{
		status.Daemon.Status,
		strconv.Itoa(status.Daemon.PID),
		formatAge(now, status.Daemon.StartedAt),
		status.Health.Status,
		strconv.Itoa(status.Sessions.Active),
		strconv.Itoa(status.Sessions.Total),
		strconv.Itoa(len(status.Providers)),
		strconv.Itoa(len(status.MCPServers)),
		status.SubprocessHealth.Status,
		strconv.Itoa(statusNeedsAttentionExecutions(status.LoopExecutions)),
		status.Config.Status,
	})
}

func statusNeedsAttentionExecutions(executions contract.LoopExecutionHealthPayload) int {
	return executions.ByStatus["needs_attention"]
}

// statusOTelLine renders OTLP export status; a daemon that predates export reports none.
func statusOTelLine(otel *contract.OTelStatusPayload) string {
	switch {
	case otel == nil:
		return "--"
	case otel.State == statusOTelDisabled:
		return humanRuntimeState(statusOTelDisabled)
	case otel.State == statusOTelInactive:
		return humanLabel("inactive (observability.enabled = false)")
	}
	line := fmt.Sprintf(
		humanLabel("%s · %s → %s · traces %s, metrics %s · sample %s"),
		humanRuntimeState(otel.State),
		otel.Protocol,
		otel.EndpointHost,
		statusOTelSignal(otel.Traces),
		statusOTelSignal(otel.Metrics),
		statusOTelSampleRatio(otel.SampleRatio),
	)
	if otel.ForwardToProviders {
		line += humanLabel(" · forwarding to providers")
	}
	return line
}

func statusOTelSignal(signal contract.OTelSignalStatusPayload) string {
	switch {
	case !signal.Enabled:
		return humanLabel(cliOffValue)
	case signal.LastErrorClass != "" && signal.FailedExports > 0:
		label := "%s (%s failed)"
		if signal.FailedExports == 1 && usePortuguese() {
			label = "%s (%s export failed)"
		}
		return fmt.Sprintf(humanLabel(label), signal.LastErrorClass, humanNumber(signal.FailedExports))
	case signal.LastErrorClass != "":
		return signal.LastErrorClass
	case signal.LastExportAt.IsZero():
		return humanLabel(statusOTelPending)
	default:
		return "ok"
	}
}

// statusOTelSampleRatio keeps one decimal for whole ratios ("1.0"), as the sample_ratio key is written.
func statusOTelSampleRatio(ratio float64) string {
	formatted := strconv.FormatFloat(ratio, 'f', -1, 64)
	if !strings.Contains(formatted, ".") {
		formatted += ".0"
	}
	if usePortuguese() {
		return strings.Replace(formatted, ".", ",", 1)
	}
	return formatted
}

func statusHTTPAddress(status *StatusRecord) string {
	if status == nil {
		return "-"
	}
	return stringOrDash(strings.TrimSpace(status.Daemon.HTTPHost) + ":" + intOrDash(status.Daemon.HTTPPort))
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
