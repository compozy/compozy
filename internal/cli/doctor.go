package cli

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/spf13/cobra"
)

const doctorCommandKey = "doctor"

func newDoctorCommand(deps commandDeps) *cobra.Command {
	var query DoctorQuery
	var exitCode bool

	cmd := &cobra.Command{
		Use:   doctorCommandKey,
		Short: "Run runtime diagnostics",
		Long: `Run runtime diagnostics.

The local checks also work when no daemon answers: configuration, daemon process, user service, and disk space.
The daemon runs all other checks.`,
		Example: `  # Run diagnostics
  compozy doctor

  # Return diagnostic items for agents
  compozy doctor -o json

  # Run only provider and MCP diagnostics
  compozy doctor --only provider --only mcp

  # Fail a script when a check finds a problem
  compozy doctor --quiet --exit-code`,
		PreRunE: func(cmd *cobra.Command, _ []string) error { return rejectMachineProfileFlag(cmd) },
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, daemonErr := runDoctor(cmd, deps, query)
			if result == nil {
				return daemonErr
			}
			if err := writeCommandOutput(cmd, doctorBundle(result)); err != nil {
				return err
			}
			if exitCode {
				return doctorExitError(result.Status, daemonErr)
			}
			return daemonErr
		},
	}
	configureMachineProfileFlag(cmd, false)
	cmd.Flags().StringSliceVar(&query.Only, "only", nil, "Run only the named probe ids or categories")
	cmd.Flags().StringSliceVar(&query.Exclude, "exclude", nil, "Exclude the named probe ids or categories")
	cmd.Flags().BoolVar(&query.Quiet, "quiet", false, "Omit OK diagnostics")
	cmd.Flags().BoolVar(&exitCode, "exit-code", false, "Exit with 70 for warnings and with 71 for errors")
	return cmd
}

// runDoctor returns a report together with an error when only the local checks are complete.
func runDoctor(cmd *cobra.Command, deps commandDeps, query DoctorQuery) (*DoctorRecord, error) {
	started := deps.now()
	local, remote := splitDoctorQuery(query)
	if deps.computerTarget != nil {
		if _, otherComputer := deps.computerTarget(); otherComputer {
			local, remote = nil, &query
		}
	}
	items := []contract.DiagnosticItem{}
	if local != nil {
		found, err := runLocalDoctor(cmd, deps, *local)
		if err != nil {
			return nil, err
		}
		items = append(items, found...)
	}
	result := &DoctorRecord{SchemaVersion: contract.StatusSchemaVersion}
	var daemonErr error
	if remote != nil {
		var answer DoctorRecord
		if answer, daemonErr = readDaemonDoctor(cmd.Context(), deps, *remote); daemonErr == nil {
			result = &answer
			items = append(withoutDaemonConfig(items, answer.Items), answer.Items...)
		} else if apiErr, ok := errors.AsType[*daemonAPIError](daemonErr); len(items) == 0 ||
			ok && apiErr.statusCode == http.StatusBadRequest {
			return nil, daemonErr
		}
	}
	finished := deps.now()
	result.GeneratedAt = finished.UTC()
	result.DurationMS = max(finished.Sub(started).Milliseconds(), 0)
	result.Items = items
	result.Status, result.Summary = doctor.Status(items), doctor.Summary(items)
	return result, daemonErr
}

func readDaemonDoctor(ctx context.Context, deps commandDeps, query DoctorQuery) (DoctorRecord, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return DoctorRecord{}, err
	}
	return client.Doctor(ctx, query)
}

func runLocalDoctor(cmd *cobra.Command, deps commandDeps, query DoctorQuery) ([]contract.DiagnosticItem, error) {
	homePaths, err := deps.resolveHome()
	if err != nil {
		return nil, err
	}
	checks := &localDoctor{
		deps: deps, homePaths: homePaths,
		label:     func(text string) string { return commandLabel(cmd, text) },
		errorText: error.Error,
	}
	if localizedCommand(cmd) {
		checks.errorText = humanCLIErrorText
	}
	_, checks.configErr = deps.loadConfig()
	registry, err := checks.registry()
	if err != nil {
		return nil, err
	}
	return doctor.NewRunner(registry).Run(cmd.Context(), doctor.RunOptions{
		Only: query.Only, Exclude: query.Exclude, Quiet: query.Quiet, Env: doctor.ProbeEnv{Now: deps.now},
	})
}

// splitDoctorQuery sends each filter to the side that knows it. A side without a selected check gets no
// query. The daemon refuses an unknown filter.
func splitDoctorQuery(query DoctorQuery) (local, remote *DoctorQuery) {
	localIDs := []string{doctorLocalConfigID, doctorLocalDaemonID, doctorLocalServiceID, doctorLocalDiskID}
	localQuery, remoteQuery := DoctorQuery{Quiet: query.Quiet}, DoctorQuery{Quiet: query.Quiet}
	selected := false
	for _, filter := range query.Only {
		filter = strings.TrimSpace(filter)
		if filter == "" {
			continue
		}
		selected = true
		localOnly := filter == contract.CategoryHome || slices.Contains(localIDs, filter)
		if localOnly || filter == contract.CategoryConfig || filter == contract.CategoryDaemon {
			localQuery.Only = append(localQuery.Only, filter)
		}
		if !localOnly {
			remoteQuery.Only = append(remoteQuery.Only, filter)
		}
	}
	for _, filter := range query.Exclude {
		filter = strings.TrimSpace(filter)
		isLocal := slices.Contains(localIDs, filter)
		if isLocal || contract.IsDiagnosticCategory(filter) {
			localQuery.Exclude = append(localQuery.Exclude, filter)
		}
		if !isLocal {
			remoteQuery.Exclude = append(remoteQuery.Exclude, filter)
		}
	}
	if !selected || len(localQuery.Only) > 0 {
		local = &localQuery
	}
	if !selected || len(remoteQuery.Only) > 0 {
		remote = &remoteQuery
	}
	return local, remote
}

// withoutDaemonConfig keeps one item for one problem, because the daemon reads the same config files.
func withoutDaemonConfig(local, remote []contract.DiagnosticItem) []contract.DiagnosticItem {
	return slices.DeleteFunc(local, func(item contract.DiagnosticItem) bool {
		return item.ID == doctorLocalConfigID && slices.ContainsFunc(remote, func(other contract.DiagnosticItem) bool {
			return other.Category == contract.CategoryConfig &&
				(item.Severity == contract.SeverityOK || other.Severity != contract.SeverityOK)
		})
	})
}

func doctorExitError(status string, daemonErr error) error {
	switch {
	case status == contract.SeverityError && daemonErr != nil:
		return withCommandExitCode(agentidentity.ExitDoctorError, daemonErr)
	case status == contract.SeverityError:
		return withCommandExitCode(agentidentity.ExitDoctorError, cliErrorf("Doctor found an error."))
	case daemonErr != nil:
		return daemonErr
	case status == contract.SeverityWarn:
		return withCommandExitCode(agentidentity.ExitDoctorWarn, cliErrorf("Doctor found a warning."))
	default:
		return nil
	}
}

func doctorBundle(result *DoctorRecord) outputBundle {
	return outputBundle{
		jsonValue: result,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLines(cmd, result.Items)
		},
		human: func() (string, error) {
			rows := make([][]string, 0, len(result.Items))
			var startLog string
			for _, item := range result.Items {
				rows = append(rows, []string{
					humanLabel(item.Severity),
					humanLabel(item.Category),
					item.Code,
					item.Title,
					stringOrDash(strings.Join(strings.Fields(item.Message), " ")),
					firstNonEmptyString(item.SuggestedCommand, "-"),
				})
				if log, ok := item.Evidence[doctorStartLogKey].(string); ok {
					startLog = strings.TrimSpace(log)
				}
			}
			blocks := []string{renderHumanSection("Doctor", []keyValue{
				{Label: daemonStatusValue, Value: humanRuntimeState(result.Status)},
				{Label: "Generated", Value: humanTime(result.GeneratedAt)},
				{Label: cliDurationValue, Value: humanNumber(result.DurationMS) + "ms"},
				{Label: "Items", Value: OutputHuman.count(result.Summary.Total)},
			}), renderHumanTable(
				"Diagnostics",
				[]string{
					cliSeverityValue,
					agentCategoryValue,
					cliCodeValue,
					cliTitleValue,
					providerMessageValue,
					cliCommandValue,
				},
				rows,
			)}
			if startLog != "" {
				blocks = append(blocks, renderHumanTable("Last lines of the daemon start log", nil, nil)+"\n"+startLog)
			}
			return strings.Join(blocks, "\n\n"), nil
		},
		toon: func() (string, error) {
			rows := make([][]string, 0, len(result.Items))
			for _, item := range result.Items {
				rows = append(rows, []string{
					item.Severity, item.Category, item.Code, item.ID, item.Message, item.SuggestedCommand,
				})
			}
			return renderToonObject(
				doctorCommandKey,
				[]string{daemonStatusKey, cliItemsKey, cliDurationMSKey},
				[]string{
					result.Status,
					strconv.Itoa(result.Summary.Total),
					strconv.FormatInt(result.DurationMS, 10),
				},
			) + "\n" + renderToonArray(
				statusDiagnosticsKey,
				[]string{"severity", agentCategoryKey, cliCodeKey, "id", cliOutputMessageKey, "suggested_command"},
				rows,
			), nil
		},
	}
}
