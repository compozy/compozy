package cli

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/spf13/cobra"
)

func newLoopStatusCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, runID string
	cmd := &cobra.Command{
		Use:   loopStatusKey,
		Short: "Inspect one Loop run",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, workspaceID, err := loopClientAndWorkspace(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			id, err := requiredLoopFlag(loopRunIDKey, runID)
			if err != nil {
				return err
			}
			response, err := client.GetLoopRun(cmd.Context(), workspaceID, id)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, loopStatusOutputBundle(&response))
		},
	}
	addLoopRunIDFlags(cmd, &workspaceRef, &runID)
	return cmd
}

func newLoopRunsCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, loopName, status, origin, originSession, cursor string
	var limit int
	var allWorkspaces bool
	cmd := &cobra.Command{
		Use:   cliRunsKey,
		Short: "List workspace Loop runs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateLoopPageLimit(
				limit,
				cmd.Flags().Changed("limit"),
				loopRunReadPageLimitMax,
			); err != nil {
				return err
			}
			client, workspaceID, err := loopListClientAndWorkspace(cmd, deps, workspaceRef, allWorkspaces)
			if err != nil {
				return err
			}
			response, err := client.ListLoopRuns(
				cmd.Context(),
				workspaceID,
				LoopRunListQuery{AllWorkspaces: allWorkspaces,
					LoopName:      strings.TrimSpace(loopName),
					Status:        strings.TrimSpace(status),
					Origin:        strings.TrimSpace(origin),
					OriginSession: strings.TrimSpace(originSession),
					Cursor:        strings.TrimSpace(cursor),
					Limit:         limit,
				},
			)
			if err != nil {
				return err
			}
			if allWorkspaces {
				ids := make([]string, 0, len(response.Runs))
				for index := range response.Runs {
					ids = append(ids, response.Runs[index].WorkspaceID)
				}
				labels, err := loopProjectNames(cmd.Context(), client, ids)
				if err != nil {
					return err
				}
				return writeCommandOutput(cmd, loopRunsOutputBundle(response, deps.now, labels))
			}
			return writeCommandOutput(cmd, loopRunsOutputBundle(response, deps.now))
		},
	}
	cmd.Flags().StringVar(&workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(&loopName, loopLoopKey, "", "Filter by Loop name")
	cmd.Flags().StringVar(&status, loopStatusKey, "", "Filter by Loop run status")
	cmd.Flags().StringVar(&origin, "origin", "", "Filter by run origin: catalog or session")
	cmd.Flags().StringVar(&originSession, "origin-session", "", "Filter by origin session ID")
	cmd.Flags().StringVar(&cursor, "cursor", "", "Resume after an opaque server-order cursor")
	cmd.Flags().IntVar(&limit, "limit", 50, "Page size from 1 to 500")
	configureProfileReadCommand(cmd, deps)
	cmd.Flags().BoolVar(&allWorkspaces, "all-workspaces", false, "List every project and User scope")
	cmd.MarkFlagsMutuallyExclusive("workspace", "all-workspaces")
	return cmd
}

func newLoopTurnsCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, runID, nodeID string
	var itemIndex, limit int
	var afterSeq int64
	cmd := &cobra.Command{
		Use:   loopTurnsKey,
		Short: "List one Loop run's Goal turn audit",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, workspaceID, err := loopClientAndWorkspace(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			id, err := requiredLoopFlag("run", runID)
			if err != nil {
				return err
			}
			query, err := goalTurnListQueryFromFlags(cmd, nodeID, itemIndex, afterSeq, limit)
			if err != nil {
				return err
			}
			page, err := client.ListGoalTurns(cmd.Context(), workspaceID, id, query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, loopTurnsOutputBundle(page))
		},
	}
	cmd.Flags().StringVar(&workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(&runID, "run", "", "Loop run ID")
	cmd.Flags().StringVar(&nodeID, "node", "", "Filter by Goal node ID")
	cmd.Flags().IntVar(&itemIndex, "item", 0, "Filter by nonnegative item index")
	cmd.Flags().Int64Var(&afterSeq, "after-seq", 0, "Resume after this run-wide Goal sequence")
	cmd.Flags().IntVar(&limit, "limit", 0, "Page size from 1 to 200; defaults to 50")
	mustMarkFlagRequired(cmd, "run")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func goalTurnListQueryFromFlags(
	cmd *cobra.Command,
	nodeID string,
	itemIndex int,
	afterSeq int64,
	limit int,
) (GoalTurnListQuery, error) {
	nodeID = strings.TrimSpace(nodeID)
	if cmd.Flags().Changed("node") && nodeID == "" {
		return GoalTurnListQuery{}, cliErrorf("cli: --node must be nonempty when present")
	}
	if afterSeq < 0 {
		return GoalTurnListQuery{}, cliErrorf("cli: --after-seq must be nonnegative")
	}
	if cmd.Flags().Changed("limit") && (limit < 1 || limit > 200) {
		return GoalTurnListQuery{}, cliErrorf("cli: --limit must be between 1 and 200")
	}
	query := GoalTurnListQuery{NodeID: nodeID, AfterSeq: afterSeq, Limit: limit}
	if cmd.Flags().Changed("item") {
		if itemIndex < 0 {
			return GoalTurnListQuery{}, cliErrorf("cli: --item must be nonnegative")
		}
		if nodeID == "" {
			return GoalTurnListQuery{}, cliErrorf("cli: --item requires --node")
		}
		query.ItemIndex = &itemIndex
	}
	return query, nil
}

func loopTurnsOutputBundle(page contract.GoalTurnPage) outputBundle {
	bundle := loopOutputBundle(page, humanQuantity(int64(len(page.Turns)), "1 Goal turn", "%s Goal turns"))
	bundle.jsonl = func(cmd *cobra.Command) error {
		return writeJSONLines(cmd, page.Turns)
	}
	return bundle
}

func newLoopRunActionCommand(deps commandDeps, verb string, short string) *cobra.Command {
	var workspaceRef, runID string
	cmd := &cobra.Command{
		Use:   verb,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, workspaceID, err := loopClientAndWorkspace(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			id, err := requiredLoopFlag(loopRunIDKey, runID)
			if err != nil {
				return err
			}
			response, err := executeLoopRunAction(
				cmd.Context(),
				client,
				verb,
				workspaceID,
				id,
				agentCredentialsFromEnv(deps),
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, loopMutationOutputBundle(response, verb))
		},
	}
	addLoopRunIDFlags(cmd, &workspaceRef, &runID)
	return cmd
}

func newLoopApproveCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, gateID, decision string
	cmd := &cobra.Command{
		Use:   loopApproveKey + " <run>",
		Short: "Apply one Loop human-gate decision",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspaceID, err := loopClientAndWorkspace(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			id := strings.TrimSpace(args[0])
			gate, err := requiredLoopFlag("gate", gateID)
			if err != nil {
				return err
			}
			normalizedDecision, err := parseLoopGateDecision(decision)
			if err != nil {
				return err
			}
			if err := client.ApproveLoopRun(cmd.Context(), workspaceID, id, contract.ApproveLoopRunRequest{
				GateID:   gate,
				Decision: contract.LoopGateDecision(normalizedDecision),
			}, agentCredentialsFromEnv(deps)); err != nil {
				return err
			}
			// The English command has always acknowledged every gate decision with "approved".
			verb := "approved"
			if localizedCommand(cmd) {
				verb = string(normalizedDecision)
			}
			return writeLoopMutationOK(cmd, verb, id)
		},
	}
	cmd.Flags().StringVar(&workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(&gateID, "gate", "", "Gate node ID")
	cmd.Flags().StringVar(
		&decision,
		loopDecisionKey,
		string(looppkg.GateDecisionApprove),
		"Decision: approve, request_changes, or reject",
	)
	mustMarkFlagRequired(cmd, "gate")
	return cmd
}

func addLoopRunIDFlags(cmd *cobra.Command, workspaceRef *string, runID *string) {
	cmd.Flags().StringVar(workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(runID, loopRunIDKey, "", "Loop run ID")
	mustMarkFlagRequired(cmd, loopRunIDKey)
}
