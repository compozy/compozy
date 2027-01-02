package cli

import (
	"cmp"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	agentInstanceBudgetAction = "budget"
	agentInstanceResumeAction = "resume"
)

func newAgentInstanceCommand(deps commandDeps) *cobra.Command {
	parent := &cobra.Command{Use: cliInstanceKey, Short: "Manage always-on agent instances"}
	for _, action := range []string{
		automationCreateKey,
		agentListKey,
		configShowKey,
		"pause",
		agentInstanceResumeAction,
		workspaceArchiveAction,
		agentInstanceUnarchiveAction,
		agentInstanceAdoptAction,
		"ensure-main",
		agentInstanceClearMainAction,
		agentInstanceReportsAction,
		agentInstanceCheckAction,
		agentInstanceAwayAction,
		agentInstanceMarkSeenAction,
		agentInstanceCheckInsAction,
		agentInstanceBudgetAction,
	} {
		parent.AddCommand(newAgentInstanceAction(deps, action))
	}
	checks := &cobra.Command{Use: agentInstanceChecksAction, Short: "Turn proactive checks on or off"}
	for _, action := range []string{"on", cliOffValue} {
		checks.AddCommand(newAgentInstanceAction(deps, action))
	}
	parent.AddCommand(
		newInstanceOperationsCommand(deps), newInstanceDecisionsCommand(deps), newInstanceAlwaysAskCommand(deps),
		newInstanceGoalsCommand(deps), newInstanceDayCardsCommand(deps),
		newInstanceMoveCommand(deps), newInstanceSuspiciousContentCommand(deps),
		newAgentInstanceProposalKindsCommand(deps),
		newInstanceAutomationCommand(deps, followUpsCommand), newInstanceAutomationCommand(deps, autoMemoryCommand),
		newAgentInstanceProposalCommand(deps, proposalPick, "Pick a proposal"),
		newAgentInstanceProposalCommand(deps, proposalDismiss, "Dismiss a proposal"),
		newAgentInstanceProposalCommand(deps, proposalSnooze, "Snooze a proposal"),
		newAgentInstanceProposalCommand(deps, proposalUnsnooze, "Clear a proposal snooze"),
	)
	parent.AddCommand(
		checks,
		newAgentInstanceOccurrenceCommand(deps),
		newAgentInstanceSkillAutoApproveCommand(deps),
		newAgentInstanceQuietCommand(deps),
	)
	return parent
}

func checkInFilterNames() []string {
	return []string{"quiet-reason", "raw-reason", cliEvidenceKey, "failed-source", cliSinceKey, cliUntilKey}
}

func newAgentInstanceAction(deps commandDeps, action string) *cobra.Command {
	var options agentInstanceOptions
	cmd := &cobra.Command{
		Use:   action + " <agent-or-instance-id>",
		Short: "Manage agent instances: " + action,
		Args:  exactOneNonBlankArg(),
	}
	if action == agentInstanceUnarchiveAction {
		cmd.Short = "Restore an always-on instance and its main session"
		cmd.Example = "  compozy agent instance unarchive triage --global --json"
	}
	if action == agentListKey {
		cmd.Use = agentListKey
		cmd.Args = cobra.NoArgs
	}
	cmd.Flags().String(workspaceSkillSource, "", "Workspace ID, name, or path")
	cmd.Flags().BoolVar(&options.global, "global", false, "Use the global scope")
	cmd.MarkFlagsMutuallyExclusive("global", workspaceSkillSource)
	if action == agentListKey || action == agentInstanceReportsAction || action == agentInstanceCheckInsAction {
		if action != agentInstanceCheckInsAction {
			cmd.Flags().StringVar(&options.state, "state", "", "Filter by state")
		}
		cmd.Flags().StringVar(&options.cursor, cliCursorKey, "", "Continue from next_cursor")
		cmd.Flags().IntVar(&options.limit, listLimitField, 50, "Page size (1-100)")
	}
	if action == agentInstanceCheckInsAction {
		cmd.Flags().StringVar(&options.occurrence, cliOccurrenceKey, "", "Read one occurrence and its tool calls")
		for _, name := range checkInFilterNames() {
			cmd.Flags().String(name, "", "Filter recorded check-ins by "+name)
			cmd.MarkFlagsMutuallyExclusive(cliOccurrenceKey, name)
		}
	}
	if action == agentListKey {
		cmd.Flags().BoolVar(&options.peers, "peers", false, "List reachable always-on peers")
		cmd.Flags().BoolVar(&options.all, "all-workspaces", false, "Include every workspace")
		cmd.Flags().StringVar(&options.agent, agentAgentKey, "", "Filter by agent name")
		cmd.MarkFlagsMutuallyExclusive("all-workspaces", "global", workspaceSkillSource)
	}
	if action == agentInstanceCheckAction {
		options.bindPreview(cmd)
		cmd.Flags().BoolVar(&options.noWait, "no-wait", false, "Return the occurrence ID without waiting")
		cmd.Flags().BoolVar(&options.dryRun, "dry-run", false, "Inspect gates without running a check")
	}
	if action == agentInstanceAdoptAction {
		cmd.Flags().StringVar(&options.sessionID, "session", "", "Root session to adopt")
	}
	if action == agentInstanceBudgetAction {
		cmd.Example = "  # Output example\n" +
			"  compozy agent instance budget triage --workspace my-project --tokens 100000 --usd off"
		cmd.Flags().
			Int64Var(&options.monthly.Tokens, "monthly-tokens", 0,
				"Replace monthly limits. Set the token limit. Zero or omission removes a limit.")
		cmd.Flags().
			Float64Var(&options.monthly.USD, "monthly-usd", 0,
				"Replace monthly limits. Set the USD limit. Zero or omission removes a limit.")
		cmd.Flags().
			BoolVar(&options.resumeAll, "all-agents", false, "Use with budget resume to resume all agents in the profile")
		cmd.Flags().StringVar(&options.budgetTokens, "tokens", "", "Daily token cap; 'off' removes it")
		cmd.Flags().StringVar(&options.budgetUSD, "usd", "", "Daily estimated USD cap; 'off' removes it")
		cmd.Flags().BoolVar(&options.clearBudget, "clear", false, "Remove both daily limits")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if action == agentInstanceCheckAction {
			if err := options.validatePreview(cmd); err != nil {
				return err
			}
		}
		if action == agentInstanceBudgetAction {
			if err := options.validateMonthlyBudget(cmd); err != nil {
				return err
			}
		}
		return options.run(cmd, deps, action, args)
	}
	if action == agentListKey || action == configShowKey {
		configureProfileReadCommand(cmd, deps)
		cmd.Annotations = map[string]string{agentAggregateProfileReadAnnotation: toolBoolTrue}
	}
	return cmd
}

// agentAggregateProfileReadAnnotation marks an agent read that offers --all-profiles, so the
// single-profile default is not applied over it.
const agentAggregateProfileReadAnnotation = "compozy.profile_read.aggregate"

func writeInstanceOutput(cmd *cobra.Command, value any, human string) error {
	return writeInstanceResult(cmd, value, func() string { return human })
}

func writeInstanceResult(cmd *cobra.Command, value any, human func() string) error {
	return writeCommandOutput(cmd, outputBundle{jsonValue: value,
		human: func() (string, error) { return human(), nil },
		json:  func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, value) },
		jsonl: func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, value) },
	})
}
func instanceActionText(instance *contract.AgentInstancePayload, action string) string {
	label, scope := instance.Label, instance.Scope
	if label == "" {
		label = instance.AgentName
	}
	if scope == "" {
		scope = "Global"
	}
	switch action {
	case automationCreateKey, agentInstanceAdoptAction:
		return fmt.Sprintf(
			humanLabel("%s is always-on in %s\nMain session: %s\n"),
			label,
			scope,
			instance.MainSessionID,
		)
	case "pause":
		return fmt.Sprintf(humanLabel("%s paused in %s\n"), label, scope)
	case agentInstanceResumeAction:
		return fmt.Sprintf(humanLabel("%s resumed in %s\n"), label, scope)
	case agentInstanceUnarchiveAction:
		return fmt.Sprintf(humanLabel("%s restored in %s\n"), label, scope)
	case workspaceArchiveAction:
		return fmt.Sprintf(humanLabel("%s archived in %s. Its sessions stay in history.\n"), label, scope)
	case "on", cliOffValue:
		return fmt.Sprintf(humanLabel("Checks %s for %s in %s\n"), humanState("checks.", action), label, scope)
	case "ensure-main":
		return fmt.Sprintf(humanLabel("Main session: %s\n"), instance.MainSessionID)
	case agentInstanceClearMainAction:
		return fmt.Sprintf(
			humanLabel("%s main session cleared in %s. Queued inputs and memory are kept.\nMain session: %s\n"),
			label, scope, instance.MainSessionID,
		)
	default:
		return instanceText(instance)
	}
}

// instanceText renders one instance; the owner profile labels rows of an all-profiles read.
func instanceText(instance *contract.AgentInstancePayload) string {
	result := fmt.Sprintf(
		humanLabel(
			"%s\t%s\t%s\nProfile: %s\nMain session: %s\nPause reason: %s\nUnattended turns: %s/%s\nHeld wakes: %s\n",
		),
		instance.ID,
		instance.AgentName,
		humanState("instance.", instance.State),
		cmp.Or(instance.ProfileName, instance.ProfileID),
		instance.MainSessionID,
		instancePauseReason(instance.PauseReason),
		humanNumber(instance.UnattendedTurns),
		humanNumber(instance.UnattendedTurnLimit),
		humanNumber(instance.HeldWakes),
	)
	result += fmt.Sprintf(
		humanLabel("Checks: %s\nSkill auto-approve: %s\n"),
		humanState(
			"checks.",
			onOffState(instance.ChecksEnabled),
		),
		humanState("approval.", onOffState(instance.SkillAutoApprove)),
	)
	if instance.LimitFallback != nil {
		result += limitFallbackText(instance.LimitFallback) + "\n"
	}
	if team := instance.Team; team != nil {
		result += fmt.Sprintf(humanLabel("Team: %s/%s\n"), humanNumber(team.Live), humanNumber(int64(team.Limit)))
	}
	result += instanceBudgetText(instance.DailyBudget, instance.DailyBudgetUsage)
	result += monthlyBudgetText(instance.MonthlyBudget, false)
	result += monthlyBudgetText(instance.GlobalMonthlyBudget, true)
	return result + instanceSourcesText(instance.Sources)
}

func instancePauseReason(reason string) string {
	if usePortuguese() {
		if label, ok := portugueseOutput()["pause."+reason]; ok {
			return label
		}
	}
	return reason
}

func instanceListText(page contract.AgentInstanceListResponse) string {
	var text strings.Builder
	for _, peer := range page.Peers {
		fmt.Fprintf(
			&text,
			"%s\t%s\t%s\t%s\n",
			peer.Name,
			peer.Description,
			peer.Scope,
			humanState("instance.", peer.State),
		)
	}
	for i := range page.Instances {
		text.WriteString(instanceText(&page.Instances[i]))
	}
	if page.PeersNote != "" {
		text.WriteString(humanLabel(page.PeersNote) + "\n")
	}
	if page.NextCursor != "" {
		fmt.Fprintf(&text, humanLabel("Next cursor: %s\n"), page.NextCursor)
	}
	return text.String()
}

type agentInstanceOptions struct {
	monthly                                         contract.AgentInstanceMonthlyBudgetInput
	resumeAll                                       bool
	readPreview                                     bool
	instruction                                     string
	reads                                           []string
	request                                         contract.AgentInstanceCheckRequest
	global, all, peers, dryRun, noWait, clearBudget bool
	state, cursor, sessionID, agent                 string
	budgetTokens, budgetUSD                         string
	occurrence                                      string
	limit                                           int
}

func (options agentInstanceOptions) run(cmd *cobra.Command, deps commandDeps, action string, args []string) error {
	bindInstanceCaller(cmd, deps)
	if err := refuseAgentInstanceClearMain(deps, action); err != nil {
		return err
	}
	base, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	client, ok := base.(agentInstancesClient)
	if !ok {
		return cliErrorf(agentInstancesUnavailable)
	}
	if options.resumeAll {
		return resumeAllAgentBudgets(cmd, base, args[0])
	}
	query, err := options.query(cmd, deps, base, action)
	if err != nil {
		return err
	}
	workspace := query.Get(workspaceSkillSource)
	if action == agentListKey {
		query.Set("peers", strconv.FormatBool(options.peers))
		query.Set("all_workspaces", strconv.FormatBool(options.all))
		query.Set(agentAgentKey, strings.TrimSpace(options.agent))
		result, err := client.ListAgentInstances(cmd.Context(), query)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return instanceListText(result) })
	}
	target := strings.TrimSpace(args[0])
	if action == automationCreateKey || action == agentInstanceAdoptAction {
		return options.createOrAdopt(cmd, client, action, target, workspace)
	}
	id, err := resolveInstanceID(cmd, client, target, workspace)
	if err != nil {
		return err
	}

	if update := agentInstanceUpdates[action]; update != nil {
		return update(options, cmd, deps, base, id, action)
	}
	switch action {
	case agentInstanceCheckAction, "on", cliOffValue:
		return options.check(cmd, base, action, id, target)
	case agentInstanceAwayAction, agentInstanceMarkSeenAction, agentInstanceCheckInsAction:
		return writeInstanceRead(cmd, base, action, id, query)
	case agentInstanceReportsAction:
		result, err := client.AgentInstanceReports(cmd.Context(), id, query)
		if err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return instanceReportsText(result) })
	case agentInstanceClearMainAction:
		return clearAgentInstanceMain(cmd, base, client, id)
	}
	return mutateAgentInstance(cmd, client, action, id)
}

func (options agentInstanceOptions) query(
	cmd *cobra.Command,
	deps commandDeps,
	base workspaceLookupClient,
	action string,
) (url.Values, error) {
	workspace := "@user"
	if !options.global && !options.all && action != agentInstanceAdoptAction {
		query, err := agentQueryFromCommand(cmd, deps, base)
		if err != nil {
			return nil, err
		}
		workspace = query.Workspace
	}
	if options.peers && !options.global && !cmd.Flags().Changed(workspaceSkillSource) {
		workspace = ""
	}
	query := url.Values{workspaceSkillSource: {workspace}}
	if action == agentListKey || action == agentInstanceReportsAction || action == agentInstanceCheckInsAction {
		if options.limit < 1 || options.limit > 100 {
			return nil, cliErrorf("cli: --limit must be from 1 to 100")
		}
		query.Set(listLimitField, strconv.Itoa(options.limit))
		if action != agentInstanceCheckInsAction {
			query.Set("state", options.state)
		}
		query.Set(cliCursorKey, options.cursor)
		if action == agentInstanceCheckInsAction {
			query.Set(cliOccurrenceKey, options.occurrence)
			for _, name := range checkInFilterNames() {
				value, err := cmd.Flags().GetString(name)
				if err != nil {
					return nil, err
				}
				value, err = checkInTimeFilter(name, value, deps.now)
				if err != nil {
					return nil, err
				}
				if value != "" {
					query.Set(strings.ReplaceAll(name, "-", "_"), value)
				}
			}
		}
	}
	return query, nil
}

func (options agentInstanceOptions) check(cmd *cobra.Command, base any, action, id, target string) error {
	checks, ok := base.(agentInstanceChecksClient)
	if !ok {
		return cliErrorf("cli: instance checks unavailable")
	}
	if action == agentInstanceCheckAction {
		result, err := checks.CheckAgentInstance(cmd.Context(), id, options.request)
		if err != nil {
			return err
		}
		if !options.noWait && result.OccurrenceID != "" {
			reader, ok := base.(agentInstanceOccurrenceClient)
			if !ok {
				return cliErrorf("cli: instance occurrences unavailable")
			}
			return waitInstanceOccurrence(cmd, reader, id, result.OccurrenceID, defaultPollInterval)
		}
		return writeCommandOutput(cmd, outputBundle{
			jsonValue: result,
			json:      func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
			jsonl:     func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
			human: func() (string, error) {
				if len(result.Sources) == 0 {
					return instanceCheckText(result, target, nil), nil
				}
				instanceClient, ok := base.(agentInstancesClient)
				if !ok {
					return "", cliErrorf(agentInstancesUnavailable)
				}
				instance, err := instanceClient.MutateAgentInstance(cmd.Context(), id, configShowKey)
				if err != nil {
					return instanceCheckText(result, target, nil), nil
				}
				return instanceCheckText(result, target, instance.Instance.Sources), nil
			},
		})
	}
	result, err := checks.SetAgentInstanceChecks(cmd.Context(), id, action == "on")
	if err != nil {
		return err
	}
	return writeInstanceOutput(cmd, result, instanceActionText(&result.Instance, action))
}

func (options agentInstanceOptions) createOrAdopt(
	cmd *cobra.Command,
	client agentInstancesClient,
	action, target, workspace string,
) error {
	if action == automationCreateKey {
		result, err := client.CreateAgentInstance(
			cmd.Context(),
			contract.AgentInstanceCreateRequest{Agent: target, Workspace: workspace},
		)
		if err != nil {
			return err
		}
		return writeInstanceOutput(cmd, result, instanceActionText(&result.Instance, action))
	}
	if strings.TrimSpace(options.sessionID) == "" {
		return cliErrorf("cli: --session is required")
	}
	result, err := client.AdoptAgentInstance(
		cmd.Context(),
		contract.AgentInstanceAdoptRequest{Agent: target, SessionID: strings.TrimSpace(options.sessionID)},
	)
	if err != nil {
		return err
	}
	return writeInstanceOutput(cmd, result, instanceActionText(&result.Instance, action))
}

func mutateAgentInstance(cmd *cobra.Command, client agentInstancesClient, action, id string) error {
	var err error
	var before contract.AgentInstanceResponse
	if action == workspaceArchiveAction {
		before, err = client.MutateAgentInstance(cmd.Context(), id, configShowKey)
		if err != nil {
			return err
		}
	}
	result, err := client.MutateAgentInstance(cmd.Context(), id, action)
	if err != nil {
		return err
	}
	if action == workspaceArchiveAction {
		return writeInstanceOutput(cmd, map[string]string{"id": id}, instanceActionText(&before.Instance, action))
	}
	return writeInstanceOutput(cmd, result, instanceActionText(&result.Instance, action))
}

const (
	agentInstanceClearMainAction = "clear-main"
	agentInstanceUnarchiveAction = "unarchive"

	agentInstanceAdoptAction    = "adopt"
	agentInstanceAwayAction     = "away"
	agentInstanceMarkSeenAction = "mark-seen"
)

const agentInstancesUnavailable = "cli: agent instances unavailable"

const (
	agentInstanceCheckAction    = "check"
	agentInstanceChecksAction   = "checks"
	agentInstanceReportsAction  = "reports"
	agentInstanceCheckInsAction = "check-ins"
)
