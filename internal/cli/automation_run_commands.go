package cli

import (
	"strconv"
	"strings"
	"time"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/spf13/cobra"
)

const (
	automationRunSinceHelp = "Show runs since RFC3339 or a relative duration; " +
		"use absolute time from the first page when paging"
	automationRunUntilHelp = "Show runs until RFC3339 or a relative duration; " +
		"use absolute time from the first page when paging"
)

func newAutomationRunsCommand(deps commandDeps) *cobra.Command {
	var (
		jobID     string
		triggerID string
		statusRaw string
		sinceRaw  string
		untilRaw  string
		last      int
		cursor    string
	)

	cmd := &cobra.Command{
		Use:   cliRunsKey,
		Short: "Inspect automation run history",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			query, err := parseAutomationRunListQuery(statusRaw, sinceRaw, untilRaw, last, cursor, deps.now)
			if err != nil {
				return err
			}
			query.AllWorkspaces = wantsAllWorkspaces(cmd)
			workspaceRef, flagErr := cmd.Flags().GetString(workspaceSkillSource)
			if flagErr != nil {
				return flagErr
			}
			if !query.AllWorkspaces {
				if resolution, ok, resolveErr := resolveWorkspaceOverrideOnly(
					cmd.Context(),
					cmd,
					deps,
					client,
					workspaceRef,
				); resolveErr != nil {
					return resolveErr
				} else if ok {
					query.WorkspaceID = resolution.ID
				}
			}
			query.JobID = strings.TrimSpace(jobID)
			query.TriggerID = strings.TrimSpace(triggerID)

			runs, err := client.ListAutomationRuns(cmd.Context(), query)
			if err != nil {
				return err
			}
			bundle := automationRunListBundle(runs)
			if query.AllWorkspaces {
				labels, err := aggregateProjectLabels(cmd, client)
				if err != nil {
					return err
				}
				bundle.human = automationRunAggregateTable(runs.Runs, labels)
				if runs.Page != nil {
					bundle.human = withListPageHuman(bundle.human, automationRunPageRows(runs.Page))
				}
			}
			return writeCommandOutput(cmd, bundle)
		},
	}
	cmd.Flags().String(workspaceSkillSource, "", "Filter by source project")
	addAllWorkspacesFlag(cmd)
	cmd.Flags().StringVar(&jobID, "job-id", "", "Filter by automation job ID")
	cmd.Flags().StringVar(&triggerID, "trigger-id", "", "Filter by automation trigger ID")
	cmd.Flags().StringVar(&statusRaw, automationStatusKey, "", "Filter by run status")
	cmd.Flags().
		StringVar(&sinceRaw, cliSinceKey, "", automationRunSinceHelp)
	cmd.Flags().
		StringVar(&untilRaw, cliUntilKey, "", automationRunUntilHelp)
	cmd.Flags().IntVar(&last, "last", 50, "Maximum runs per page (0 uses 50; maximum 200)")
	cmd.Flags().StringVar(&cursor, cliCursorKey, "", "Continue after page.next_cursor (time filters must be RFC3339)")
	cmd.AddCommand(newAutomationRunsGetCommand(deps), newAutomationRunsCancelCommand(deps))
	configureProfileReadCommand(cmd, deps)
	addWideTableFlag(cmd)
	return cmd
}

func newAutomationRunsGetCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   automationGetIDValue,
		Short: "Show one automation run",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			run, err := client.GetAutomationRun(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationRunBundle(run))
		},
	}
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func parseAutomationRunListQuery(
	statusRaw string,
	sinceRaw string,
	untilRaw string,
	last int,
	cursor string,
	now func() time.Time,
) (AutomationRunQuery, error) {
	query := AutomationRunQuery{Cursor: strings.TrimSpace(cursor)}
	if query.Cursor != "" {
		for _, filter := range []struct{ name, value string }{{cliSinceKey, sinceRaw}, {cliUntilKey, untilRaw}} {
			if value := strings.TrimSpace(filter.value); value != "" {
				if _, err := time.Parse(time.RFC3339Nano, value); err != nil {
					return AutomationRunQuery{}, cliErrorf("cli: --%s must be RFC3339 when --cursor is set",
						filter.name,
					)
				}
			}
		}
	}
	if err := validateAutomationLast(last); err != nil {
		return AutomationRunQuery{}, err
	}
	query.Limit = last

	status, err := parseOptionalAutomationRunStatus(statusRaw)
	if err != nil {
		return AutomationRunQuery{}, err
	}
	query.Status = status

	since, err := parseAutomationOptionalTimeFlag(sinceRaw, cliSinceKey, now)
	if err != nil {
		return AutomationRunQuery{}, err
	}
	query.Since = since

	until, err := parseAutomationOptionalTimeFlag(untilRaw, cliUntilKey, now)
	if err != nil {
		return AutomationRunQuery{}, err
	}
	query.Until = until
	return query, nil
}

func resolveAutomationScopeWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	rawScope string,
	workspaceRef string,
) (automationpkg.Scope, string, error) {
	scope, err := parseRequiredAutomationScope(rawScope)
	if err != nil {
		return "", "", err
	}

	trimmedWorkspace := strings.TrimSpace(workspaceRef)
	switch scope {
	case automationpkg.AutomationScopeGlobal:
		if trimmedWorkspace != "" {
			return "", "", cliErrorf("cli: --workspace must be empty when --scope is global")
		}
		return scope, "", nil
	case automationpkg.AutomationScopeWorkspace:
		resolution, err := resolveCommandWorkspace(
			cmd.Context(),
			cmd,
			deps,
			client,
			workspaceResolutionRequest{FlagRef: trimmedWorkspace},
		)
		if err != nil {
			return "", "", err
		}
		return scope, resolution.ID, nil
	default:
		return "", "", cliErrorf("cli: unsupported automation scope %q", scope)
	}
}

func parseRequiredAutomationScope(raw string) (automationpkg.Scope, error) {
	if strings.TrimSpace(raw) == "" {
		return "", cliErrorf("cli: --scope is required")
	}
	return parseOptionalAutomationScope(raw)
}

func parseOptionalAutomationScope(raw string) (automationpkg.Scope, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", nil
	}
	scope := automationpkg.Scope(trimmed).Normalize()
	if err := scope.Validate(automationScopeKey); err != nil {
		return "", automationValidationError(err)
	}
	return scope, nil
}

func parseOptionalAutomationSource(raw string) (automationpkg.JobSource, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", nil
	}
	source := automationpkg.JobSource(trimmed)
	if err := source.Validate(automationSourceKey); err != nil {
		return "", automationValidationError(err)
	}
	return source, nil
}

func parseOptionalAutomationRunStatus(raw string) (automationpkg.RunStatus, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", nil
	}
	status := automationpkg.RunStatus(trimmed)
	if err := status.Validate(automationStatusKey); err != nil {
		return "", automationValidationError(err)
	}
	return status, nil
}

func parseAutomationRetryFlag(raw string) (*automationpkg.RetryConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	lower := strings.ToLower(trimmed)
	var cfg automationpkg.RetryConfig
	switch {
	case lower == string(automationpkg.RetryStrategyNone):
		cfg = automationpkg.DefaultRetryConfig()
	case lower == string(automationpkg.RetryStrategyBackoff):
		cfg = automationpkg.DefaultBackoffRetryConfig()
	case strings.HasPrefix(lower, "backoff:"):
		payload := strings.TrimSpace(trimmed[len("backoff:"):])
		parts := strings.Split(payload, ":")
		if len(parts) != 2 {
			return nil, cliErrorf(automationRetryInvalid, trimmed)
		}
		maxRetries, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil {
			return nil, wrapCLIError("cli: invalid retry max_retries %q", err, parts[0])
		}
		cfg = automationpkg.RetryConfig{
			Strategy:   automationpkg.RetryStrategyBackoff,
			MaxRetries: maxRetries,
			BaseDelay:  strings.TrimSpace(parts[1]),
		}
	default:
		return nil, cliErrorf(automationRetryInvalid, trimmed)
	}

	if err := cfg.Validate(automationRetryKey); err != nil {
		return nil, automationValidationError(err)
	}
	return &cfg, nil
}

func parseAutomationFilterFlags(flags []string) (map[string]string, error) {
	if len(flags) == 0 {
		return nil, nil
	}

	filter := make(map[string]string)
	for _, rawFlag := range flags {
		for entry := range strings.SplitSeq(rawFlag, ",") {
			trimmedEntry := strings.TrimSpace(entry)
			if trimmedEntry == "" {
				continue
			}
			key, value, ok := strings.Cut(trimmedEntry, "=")
			if !ok {
				return nil, cliErrorf("cli: invalid filter %q: use key=value", trimmedEntry)
			}
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			if key == "" {
				return nil, cliErrorf("cli: invalid filter %q: key is required", trimmedEntry)
			}
			if value == "" {
				return nil, cliErrorf("cli: invalid filter %q: value is required", trimmedEntry)
			}
			filter[key] = value
		}
	}
	if len(filter) == 0 {
		return nil, nil
	}
	if err := automationpkg.ValidateTriggerFilter(filter, "filter"); err != nil {
		return nil, automationValidationError(err)
	}
	return filter, nil
}

func parseAutomationOptionalTimeFlag(
	raw string,
	flagName string,
	now func() time.Time,
) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, nil
	}

	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), nil
		}
	}

	duration, err := time.ParseDuration(value)
	if err != nil {
		return time.Time{}, cliErrorf("cli: invalid --%s value %q", flagName, value)
	}
	if duration < 0 {
		return time.Time{}, cliErrorf("cli: relative --%s must be positive: %q", flagName, value)
	}

	if now != nil {
		return now().UTC().Add(-duration), nil
	}
	return time.Now().UTC().Add(-duration), nil
}

func validateAutomationLast(last int) error {
	if last < 0 || last > automationpkg.MaxListLimit {
		return cliErrorf("cli: --last must be between 0 and 200: %d", last)
	}
	return nil
}

func newAutomationRunsCancelCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use: cliCancelIDUse, Short: "Cancel an orphaned automation run",
		Long: "Cancel a run whose session is missing or stopped, preserving its history. " +
			"Stop live sessions through session stop first. " +
			"Admissions without a session and delegated executions are refused. Terminal runs are unchanged.",
		Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			run, err := client.CancelAutomationRun(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationRunBundle(run))
		},
	}
	configureProfileMutationCommand(cmd, deps)
	return cmd
}
