package cli

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/spf13/cobra"
)

const loopNodesStateHelp = "State filter: inventory waiting|quarantined|attention|retrying; " +
	"roster (--run) all|running|queued|waiting|retrying|paused|quarantined|succeeded|failed|canceled|not_taken"

type loopNodesOptions struct {
	workspaceRef   string
	state          string
	loopName       string
	runID          string
	inventoryRunID string
	cursor         string
	limit          int
	generation     int
	all            bool
}

func newLoopNodesCommand(deps commandDeps) *cobra.Command {
	opts := &loopNodesOptions{}
	cmd := &cobra.Command{
		Use:   loopNodesKey,
		Short: "List workspace Loop node state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.run(cmd, deps)
		},
	}
	addLoopNodesFlags(cmd, opts)
	configureProfileReadCommand(cmd, deps)
	addWideTableFlag(cmd)
	return cmd
}

func (o *loopNodesOptions) run(cmd *cobra.Command, deps commandDeps) error {
	if strings.TrimSpace(o.runID) != "" {
		return o.runRoster(cmd, deps)
	}
	return o.runInventory(cmd, deps)
}

func (o *loopNodesOptions) runRoster(cmd *cobra.Command, deps commandDeps) error {
	if err := validateRunRosterFlags(
		o.state, o.cursor, o.limit, o.generation, o.all, cmd.Flags().Changed("limit"),
	); err != nil {
		return err
	}
	client, workspaceID, err := loopReadClient(cmd, deps, o.workspaceRef)
	if err != nil {
		return normalizeLoopReadError(o.runID, err)
	}
	query := LoopRunNodesQuery{
		State: strings.TrimSpace(o.state), Generation: o.generation,
		Cursor: strings.TrimSpace(o.cursor), Limit: o.limit,
	}
	response, err := loadLoopRunNodes(
		cmd, client, workspaceID, strings.TrimSpace(o.runID), query, o.all,
	)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, loopRunNodesOutputBundle(response))
}

func (o *loopNodesOptions) runInventory(cmd *cobra.Command, deps commandDeps) error {
	if err := validateInventoryNodeState(o.state); err != nil {
		return withCommandExitCode(2, err)
	}
	if o.all || o.generation != 0 {
		return withCommandExitCode(2, cliErrorf("cli: --all and --generation require --run"))
	}
	if strings.TrimSpace(o.state) == "" {
		return withCommandExitCode(2, cliErrorf("cli: --state requires --run or an inventory state"))
	}
	if err := validateLoopPageLimit(
		o.limit,
		cmd.Flags().Changed("limit"),
		loopInventoryPageLimitMax,
	); err != nil {
		return err
	}
	client, workspaceID, err := loopClientAndWorkspace(cmd, deps, o.workspaceRef)
	if err != nil {
		return err
	}
	response, err := client.ListLoopNodes(cmd.Context(), workspaceID, LoopNodeListQuery{
		State:    strings.TrimSpace(o.state),
		LoopName: strings.TrimSpace(o.loopName),
		RunID:    strings.TrimSpace(o.inventoryRunID),
		Cursor:   strings.TrimSpace(o.cursor),
		Limit:    o.limit,
	})
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, loopNodesOutputBundle(response))
}

func addLoopNodesFlags(cmd *cobra.Command, opts *loopNodesOptions) {
	cmd.Flags().StringVar(&opts.workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(
		&opts.state,
		loopStateKey,
		"",
		loopNodesStateHelp,
	)
	cmd.Flags().StringVar(&opts.loopName, loopLoopKey, "", "Filter by Loop name")
	cmd.Flags().StringVar(&opts.runID, "run", "", "Loop run ID")
	cmd.Flags().StringVar(&opts.inventoryRunID, loopRunIDKey, "", "Filter workspace inventory by Loop run ID")
	cmd.Flags().BoolVar(&opts.all, "all", false, "Show the complete run roster; requires --run and excludes --cursor")
	cmd.Flags().IntVar(&opts.generation, loopGenerationKey, 0, "Filter roster by generation; requires --run")
	cmd.Flags().StringVar(&opts.cursor, "cursor", "", "Opaque continuation cursor")
	cmd.Flags().IntVar(
		&opts.limit,
		"limit",
		0,
		"Page size: inventory 1 to 200; roster (--run) 1 to 500; defaults to 50",
	)
}

func validateRunRosterFlags(
	state string,
	cursor string,
	limit int,
	generation int,
	all bool,
	limitSet bool,
) error {
	state = strings.TrimSpace(state)
	if state != "" && !stringAllowed(state, looppkg.NodeStateFilterValues()) {
		return withCommandExitCode(2, cliErrorf("invalid --state %q; allowed: %s",
			state,
			strings.Join(looppkg.NodeStateFilterValues(), "|"),
		))
	}
	if err := validateLoopPageLimit(limit, limitSet, loopRunReadPageLimitMax); err != nil {
		return err
	}
	if generation < 0 {
		return withCommandExitCode(2, cliErrorf("--generation must be nonnegative"))
	}
	if all && strings.TrimSpace(cursor) != "" {
		return withCommandExitCode(2, cliErrorf("--cursor cannot be combined with --all"))
	}
	return nil
}

func validateInventoryNodeState(state string) error {
	state = strings.TrimSpace(state)
	if state == string(looppkg.NodeStateRunning) {
		return cliErrorf("--state running requires --run (workspace inventory tracks exception states only)")
	}
	allowed := []string{
		string(looppkg.NodeStateWaiting),
		string(looppkg.NodeStateQuarantined),
		configAttentionKey,
		string(looppkg.NodeStateRetrying),
	}
	if state != "" && !stringAllowed(state, allowed) {
		return cliErrorf("invalid --state %q; allowed: %s", state, strings.Join(allowed, "|"))
	}
	return nil
}

func stringAllowed(value string, allowed []string) bool {
	return slices.Contains(allowed, value)
}

func loadLoopRunNodes(
	cmd *cobra.Command,
	client loopRunReadClient,
	workspaceID string,
	runID string,
	query LoopRunNodesQuery,
	all bool,
) (contract.LoopRunNodesResponse, error) {
	if !all {
		return client.GetLoopRunNodes(cmd.Context(), workspaceID, runID, query)
	}
	query.Cursor = ""
	query.Limit = 500
	complete := contract.LoopRunNodesResponse{}
	for {
		page, err := client.GetLoopRunNodes(cmd.Context(), workspaceID, runID, query)
		if err != nil {
			return contract.LoopRunNodesResponse{}, err
		}
		if complete.RunID == "" {
			complete = page
			complete.Nodes = nil
		}
		complete.Nodes = append(complete.Nodes, page.Nodes...)
		if page.NextCursor == "" {
			complete.NextCursor = ""
			return complete, nil
		}
		query.Cursor = page.NextCursor
	}
}

func loopRunNodesOutputBundle(response contract.LoopRunNodesResponse) outputBundle {
	bundle := listBundle(
		response,
		response.Nodes,
		"Loop run nodes",
		[]string{
			loopRoundHeader,
			cliStepHeader,
			strings.ToUpper(stateKey),
			loopAttemptHeader,
			loopDurationHeader,
			cliSessionHeader,
		},
		"loop_run_nodes",
		[]string{
			loopGenerationKey,
			loopNodeIDJSONKey,
			loopItemIndexKey,
			stateKey,
			"attempt",
			automationSessionIDKey,
			"latest_execution_id",
		},
		loopRunNodeHumanRow,
		loopRunNodeTOONRow,
	)
	bundle.human = func() (string, error) {
		rows := make([][]string, 0, len(response.Nodes))
		for _, node := range response.Nodes {
			rows = append(rows, loopRunNodeHumanRow(node))
		}
		return renderLoopReadTable(
			[]string{
				loopRoundHeader,
				cliStepHeader,
				cliStateHeader,
				loopAttemptHeader,
				loopDurationHeader,
				cliSessionHeader,
			},
			rows,
		), nil
	}
	return bundle
}

func loopRunNodeHumanRow(item looppkg.RosterNode) []string {
	attempt := "—"
	if item.Attempt > 0 {
		attempt = OutputHuman.count(item.Attempt)
	}
	duration := "—"
	if item.StartedAt != nil && item.EndedAt != nil {
		duration = formatLoopReadDuration(item.EndedAt.Sub(*item.StartedAt))
	}
	sessionID := cmp.Or(item.SessionID, "—")
	return []string{
		"g" + OutputHuman.count(item.Generation),
		string(item.NodeID),
		OutputHuman.domainLabel(loopNodeStateDomain, string(item.State)),
		attempt,
		duration,
		sessionID,
	}
}

func loopRunNodeTOONRow(item looppkg.RosterNode) []string {
	return []string{
		strconv.Itoa(item.Generation),
		string(item.NodeID),
		strconv.Itoa(item.ItemIndex),
		string(item.State),
		strconv.Itoa(item.Attempt),
		item.SessionID,
		item.LatestExecutionID,
	}
}

func loopNodesOutputBundle(response contract.LoopNodeInventoryResponse) outputBundle {
	return listBundle(
		response,
		response.Items,
		"Loop nodes",
		[]string{cliStateHeader, "RUN", cliLoopHeader, "GEN", loopNodeHeader, cliItemHeader, "STATE AT"},
		"loop_nodes",
		[]string{
			stateKey,
			"loop_run_id",
			"loop_name",
			loopGenerationKey,
			loopNodeIDJSONKey,
			loopItemIndexKey,
			"state_at",
		},
		OutputHuman.loopNodeInventoryRow,
		OutputToon.loopNodeInventoryRow,
	)
}

const loopNodeStateDomain = "loop_node."

func (format OutputFormat) loopNodeInventoryRow(item contract.LoopNodeInventoryItem) []string {
	at := item.StateAt.UTC()
	timestamp := at.Format(time.RFC3339)
	if format == OutputHuman {
		timestamp = humanTimestamp(at)
	}
	return []string{
		format.domainLabel(loopNodeStateDomain, string(item.State)),
		item.LoopRunID,
		item.LoopName,
		format.count(item.Generation),
		item.NodeID,
		format.count(item.ItemIndex),
		timestamp,
	}
}

func loopMutationOutputBundle(response contract.LoopMutationResponse, verb string) outputBundle {
	action := OutputHuman.domainLabel("loop_action.", strings.TrimSpace(verb))
	bundle := loopOutputBundle(response, "Loop "+strings.TrimSpace(response.RunID)+" "+action)
	bundle.jsonl = func(cmd *cobra.Command) error {
		return writeJSONLine(cmd, response)
	}
	return bundle
}
