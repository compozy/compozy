package cli

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/spf13/cobra"
)

const (
	hooksOrderKey = "order"
)

const (
	hooksModeKey = "mode"
)

const (
	hooksErrorValue    = "Error"
	hooksEventValue    = "Event"
	hooksValueValue    = "Value"
	hooksErrorKey      = "error"
	hooksEventKey      = "event"
	hooksEventsKey     = "events"
	hooksInfoNameValue = "info <name>"
	hooksListKey       = "list"
)

func newHooksCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hooks",
		Short: "Inspect configured and executed hooks",
	}

	cmd.AddCommand(newHooksListCommand(deps))
	cmd.AddCommand(newHooksInfoCommand(deps))
	cmd.AddCommand(newHooksEventsCommand(deps))
	cmd.AddCommand(newHooksRunsCommand(deps))

	return cmd
}

func newHooksListCommand(deps commandDeps) *cobra.Command {
	var query HookCatalogQuery

	cmd := &cobra.Command{
		Use:   hooksListKey,
		Short: "List resolved hooks in pipeline order",
		Long: `List resolved hooks in pipeline order.

The daemon scopes a user-config hook to each registered workspace. Without --workspace the table
shows such a hook once, at its lowest order; JSON, JSONL and TOON keep every scoped entry.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			workspaceID, err := resolveOptionalWorkspaceOverride(
				cmd.Context(),
				cmd,
				deps,
				client,
				query.Workspace,
			)
			if err != nil {
				return err
			}
			resolvedQuery := query
			resolvedQuery.Workspace = workspaceID
			hooks, err := client.HookCatalog(cmd.Context(), resolvedQuery)
			if err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, hook := range hooks {
				warning := hookspkg.RetiredWindowManagerEventWarning(hookspkg.HookEvent(hook.Event))
				if warning != "" && !seen[hook.Event] {
					cmd.PrintErrln(commandLabel(cmd, "warning: "+warning))
					seen[hook.Event] = true
				}
			}
			bundle := hookListBundle(hooks)
			if workspaceID == "" {
				// The daemon declares a user-config hook once per registered workspace; the table
				// shows the declaration once. JSON keeps every scoped entry.
				table := hookListBundle(collapseWorkspaceScopedHooks(hooks))
				bundle.human, bundle.layout = table.human, table.layout
			}
			return writeCommandOutput(cmd, bundle)
		},
	}

	cmd.Flags().
		StringVar(&query.Workspace, "workspace", "", "Override workspace filter (ID, name, or path)")
	cmd.Flags().StringVar(&query.Agent, "agent", "", "Filter by agent name")
	cmd.Flags().StringVar(&query.Event, hooksEventKey, "", "Filter by hook event")
	cmd.Flags().StringVar(&query.Source, automationSourceKey, "", "Filter by hook source")
	cmd.Flags().StringVar(&query.Mode, hooksModeKey, "", "Filter by hook mode")
	configureSingleProfileReadCommand(cmd, deps)
	addWideTableFlag(cmd)
	return cmd
}

func newHooksInfoCommand(deps commandDeps) *cobra.Command {
	var workspace string

	cmd := &cobra.Command{
		Use:   hooksInfoNameValue,
		Short: "Show detailed information for one or more hooks by name",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			hooks, err := client.HookCatalog(cmd.Context(), HookCatalogQuery{Workspace: workspaceID})
			if err != nil {
				return err
			}

			name := strings.TrimSpace(args[0])
			matches := make([]HookCatalogRecord, 0)
			for _, hook := range hooks {
				if strings.TrimSpace(hook.Name) == name {
					matches = append(matches, hook)
				}
			}
			if len(matches) == 0 {
				return cliErrorf("cli: no hooks named %q found", name)
			}

			return writeCommandOutput(cmd, hookInfoBundle(matches))
		},
	}

	cmd.Flags().
		StringVar(&workspace, "workspace", "", "Override workspace context (ID, name, or path)")
	configureSingleProfileReadCommand(cmd, deps)
	return cmd
}

func newHooksEventsCommand(deps commandDeps) *cobra.Command {
	var query HookEventsQuery

	cmd := &cobra.Command{
		Use:   hooksEventsKey,
		Short: "List supported hook events",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			events, err := client.HookEvents(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, hookEventsBundle(events))
		},
	}

	cmd.Flags().StringVar(&query.Family, "family", "", "Filter by hook event family")
	cmd.Flags().BoolVar(&query.SyncOnly, "sync-only", false, "Show only sync-eligible events")
	return cmd
}

func newHooksRunsCommand(deps commandDeps) *cobra.Command {
	var (
		query        HookRunsQuery
		sinceRaw     string
		workspaceRef string
	)

	cmd := &cobra.Command{
		Use:   cliRunsKey,
		Short: "Show persisted hook execution history",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			if strings.TrimSpace(query.Session) == "" {
				return cliErrorf("cli: --session is required")
			}

			since, err := parseSinceFlag(sinceRaw, deps.now)
			if err != nil {
				return err
			}
			if !since.IsZero() {
				query.Since = since.UTC().Format(time.RFC3339Nano)
			}

			workspace, err := resolveCLIWorkspaceRouteRef(cmd, deps, client, workspaceRef)
			if err != nil {
				return err
			}
			runs, err := client.HookRuns(cmd.Context(), workspace, query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, hookRunsBundle(runs))
		},
	}

	cmd.Flags().StringVar(&query.Session, "session", "", "Session ID")
	cmd.Flags().StringVar(&query.Event, hooksEventKey, "", "Filter by hook event")
	cmd.Flags().StringVar(&query.Outcome, cliOutcomeKey, "", "Filter by hook outcome")
	cmd.Flags().
		StringVar(&sinceRaw, "since", "", "Show runs since an RFC3339 timestamp or relative duration")
	cmd.Flags().IntVar(&query.Last, "last", 0, "Show only the most recent N runs")
	cmd.Flags().
		StringVar(&workspaceRef, "workspace", "", "Override workspace binding (ID, name, or path)")
	configureSingleProfileReadCommand(cmd, deps)
	return cmd
}

func hookInfoBundle(hooks []HookCatalogRecord) outputBundle {
	return outputBundle{
		jsonValue: hooks,
		human: func() (string, error) {
			return renderHookInfoHuman(hooks)
		},
		toon: func() (string, error) {
			return renderHookInfoToon(hooks)
		},
	}
}

func renderHookInfoHuman(hooks []HookCatalogRecord) (string, error) {
	blocks := make([]string, 0, len(hooks))
	for _, item := range hooks {
		blocks = append(blocks, renderHumanBlocks(
			renderHumanSection("Hook", hookInfoRows(item)),
			renderHumanTable(
				"Matcher",
				[]string{cliFieldValue, hooksValueValue},
				OutputHuman.hookMatcherRows(item.Matcher),
			),
			renderHumanTable(
				"Metadata",
				[]string{cliKeyValue, hooksValueValue},
				hookMetadataRows(item.Metadata),
			),
		))
	}
	return renderHumanBlocks(blocks...), nil
}

func hookInfoRows(item HookCatalogRecord) []keyValue {
	timeout := int64OrDash(item.TimeoutMS)
	if item.TimeoutMS > 0 {
		timeout = humanNumber(item.TimeoutMS)
	}
	return []keyValue{
		{Label: automationNameValue, Value: stringOrDash(item.Name)},
		{Label: "Order", Value: OutputHuman.count(item.Order)},
		{Label: hooksEventValue, Value: stringOrDash(item.Event)},
		{Label: authoredContextSourceValue, Value: stringOrDash(humanHookValue(item.Source))},
		{Label: "Skill Source", Value: stringOrDash(humanHookValue(item.SkillSource))},
		{Label: cliOutputModeValue, Value: stringOrDash(humanHookValue(item.Mode))},
		{Label: cliOutputStateValue, Value: OutputHuman.hookCatalogStateLabel(item)},
		{Label: "Required", Value: humanBool(item.Required)},
		{Label: cliPriorityValue, Value: OutputHuman.count(item.Priority)},
		{Label: "Timeout (ms)", Value: timeout},
		{Label: "Executor Kind", Value: stringOrDash(humanHookValue(item.ExecutorKind))},
	}
}

func renderHookInfoToon(hooks []HookCatalogRecord) (string, error) {
	blocks := []string{renderToonArray("hooks", hookInfoToonColumns(), hookInfoToonRows(hooks))}
	for _, item := range hooks {
		blocks = append(blocks, renderHookInfoToonDetails(item))
	}
	return renderHumanBlocks(blocks...), nil
}

func hookInfoToonColumns() []string {
	return []string{
		automationNameKey,
		hooksOrderKey,
		hooksEventKey,
		automationSourceKey,
		"skill_source",
		hooksModeKey,
		configRequiredKey,
		"priority",
		"timeout_ms",
		"executor_kind",
	}
}

func hookInfoToonRows(hooks []HookCatalogRecord) [][]string {
	rows := make([][]string, 0, len(hooks))
	for _, item := range hooks {
		rows = append(rows, []string{
			item.Name,
			strconv.Itoa(item.Order),
			item.Event,
			item.Source,
			item.SkillSource,
			item.Mode,
			strconv.FormatBool(item.Required),
			strconv.Itoa(item.Priority),
			strconv.FormatInt(item.TimeoutMS, 10),
			item.ExecutorKind,
		})
	}
	return rows
}

func renderHookInfoToonDetails(item HookCatalogRecord) string {
	return renderHumanBlocks(
		renderToonObject(
			"hook",
			[]string{automationNameKey, hooksOrderKey, hooksEventKey},
			[]string{item.Name, strconv.Itoa(item.Order), item.Event},
		),
		renderToonArray("matcher", []string{cliFieldKey, hooksValueKey}, OutputToon.hookMatcherRows(item.Matcher)),
		renderToonArray(
			"metadata",
			[]string{cliKeyKey, hooksValueKey},
			hookMetadataRows(item.Metadata),
		),
	)
}

func hookEventsBundle(events []HookEventRecord) outputBundle {
	return listBundle(
		events,
		events,
		"Hook Events",
		[]string{hooksEventValue, "Family", "Sync", "Payload", "Patch"},
		hooksEventsKey,
		[]string{hooksEventKey, "family", "sync_eligible", "payload_schema", "patch_schema"},
		func(item HookEventRecord) []string {
			return []string{
				stringOrDash(item.Event),
				stringOrDash(humanHookValue(item.Family)),
				humanBool(item.SyncEligible),
				stringOrDash(item.PayloadSchema),
				stringOrDash(item.PatchSchema),
			}
		},
		func(item HookEventRecord) []string {
			return []string{
				item.Event,
				item.Family,
				strconv.FormatBool(item.SyncEligible),
				item.PayloadSchema,
				item.PatchSchema,
			}
		},
	)
}

func hookRunsBundle(runs []HookRunRecord) outputBundle {
	return listBundle(
		runs,
		runs,
		"Hook Runs",
		[]string{"Hook", hooksEventValue, cliOutcomeValue, cliDurationValue, hooksErrorValue},
		cliRunsKey,
		[]string{
			"hook_name",
			hooksEventKey,
			cliOutcomeKey,
			cliDurationMSKey,
			hooksErrorKey,
			"recorded_at",
		},
		func(item HookRunRecord) []string {
			return []string{
				stringOrDash(item.HookName),
				stringOrDash(item.Event),
				stringOrDash(humanHookValue(item.Outcome)),
				stringOrDash(formatHookDuration(item.DurationMS)),
				stringOrDash(item.Error),
			}
		},
		func(item HookRunRecord) []string {
			return []string{
				item.HookName,
				item.Event,
				item.Outcome,
				strconv.FormatInt(item.DurationMS, 10),
				item.Error,
				formatTime(item.RecordedAt),
			}
		},
	)
}

func (format OutputFormat) hookMatcherRows(matcher hookspkg.HookMatcher) [][]string {
	rows := make([][]string, 0, 16)
	appendRow := func(label string, value string) {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			rows = append(rows, []string{label, trimmed})
		}
	}

	appendRow("agent_name", matcher.AgentName)
	appendRow("agent_type", matcher.AgentType)
	appendRow("workspace_id", matcher.WorkspaceID)
	appendRow("workspace_root", matcher.WorkspaceRoot)
	appendRow("session_type", matcher.SessionType)
	appendRow("input_class", matcher.InputClass)
	appendRow("acp_event_type", matcher.ACPEventType)
	appendRow("turn_id", matcher.TurnID)
	appendRow("tool_id", matcher.ToolID)
	appendRow("tool_name", matcher.ToolName)
	if matcher.ToolReadOnly != nil {
		rows = append(rows, []string{"tool_read_only", format.label(strconv.FormatBool(*matcher.ToolReadOnly))})
	}
	appendRow("decision_class", matcher.DecisionClass)
	appendRow("message_role", matcher.MessageRole)
	appendRow("message_delta_type", matcher.MessageDeltaType)
	if matcher.CompactionMatcher != nil {
		appendRow("compaction_trigger", matcher.Trigger)
	}
	return rows
}

func hookMetadataRows(metadata map[string]string) [][]string {
	if len(metadata) == 0 {
		return nil
	}

	keys := slices.Sorted(maps.Keys(metadata))

	rows := make([][]string, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, []string{key, metadata[key]})
	}
	return rows
}

func formatHookDuration(durationMS int64) string {
	if durationMS <= 0 {
		return ""
	}
	return humanNumber(durationMS) + "ms"
}
