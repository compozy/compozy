package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/spf13/cobra"
)

const (
	loopExecutionsKey = "executions"
	loopExecutionKey  = "execution"
)

func newLoopExecutionsCommand(deps commandDeps) *cobra.Command {
	var workspaceRef string
	query := LoopExecutionsQuery{}
	cmd := &cobra.Command{
		Use:   loopExecutionsKey,
		Short: "List Loop execution attempts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runLoopExecutionsCommand(cmd, deps, workspaceRef, &query)
		},
	}
	cmd.Flags().StringVar(&workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(&query.RunID, loopRunIDKey, "", "Filter by Loop run ID")
	cmd.Flags().StringVar(&query.NodeID, loopNodeKey, "", "Filter by node ID")
	cmd.Flags().StringSliceVar(
		&query.Kinds,
		cliKindKey,
		nil,
		"Filter by coordinator, worker, or goal_segment (repeatable)",
	)
	cmd.Flags().StringVar(&query.Status, loopStatusKey, "", "Filter by execution status")
	cmd.Flags().IntVar(&query.Limit, listLimitField, execution.DefaultPageSize, "Page size (maximum 200)")
	cmd.Flags().StringVar(&query.Cursor, "cursor", "", "Continue with the same scope and filters")
	cmd.Flags().BoolVar(&query.AllWorkspaces, "all-workspaces", false, "List every project and User scope")
	cmd.MarkFlagsMutuallyExclusive(loopWorkspaceKey, "all-workspaces")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func runLoopExecutionsCommand(
	cmd *cobra.Command,
	deps commandDeps,
	workspaceRef string,
	query *LoopExecutionsQuery,
) error {
	if query.Limit < 0 || query.Limit > execution.MaxPageSize {
		return cliErrorf("limit must be between 0 and %d", execution.MaxPageSize)
	}
	query.Kinds = trimNonEmptyStrings(query.Kinds)
	for _, kind := range query.Kinds {
		if !execution.Kind(kind).Valid() {
			return cliErrorf("invalid execution kind %q", kind)
		}
	}
	query.Status = strings.TrimSpace(query.Status)
	if query.Status != "" && !execution.Status(query.Status).Valid() {
		return cliErrorf("invalid execution status %q", query.Status)
	}
	client, workspaceID, err := loopExecutionsClient(cmd, deps, workspaceRef, query.AllWorkspaces)
	if err != nil {
		return err
	}
	query.RunID = strings.TrimSpace(query.RunID)
	query.NodeID = strings.TrimSpace(query.NodeID)
	query.Cursor = strings.TrimSpace(query.Cursor)
	response, err := client.ListLoopExecutions(cmd.Context(), workspaceID, *query)
	if err != nil {
		return normalizeLoopReadError(query.RunID, err)
	}
	return writeCommandOutput(cmd, loopExecutionsBundle(response))
}

func newLoopExecutionCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   loopExecutionKey,
		Short: "Inspect a Loop execution",
	}
	cmd.AddCommand(newLoopExecutionShowCommand(deps), newLoopExecutionResultCommand(deps))
	return cmd
}

func newLoopExecutionShowCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, runID, executionID string
	cmd := &cobra.Command{
		Use:   cliShowVerb,
		Short: "Inspect one Loop execution",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateExecutionIDs(runID, executionID); err != nil {
				return err
			}
			client, workspaceID, err := loopExecutionsClient(cmd, deps, workspaceRef, false)
			if err != nil {
				return err
			}
			response, err := client.GetLoopExecution(
				cmd.Context(),
				workspaceID,
				strings.TrimSpace(runID),
				strings.TrimSpace(executionID),
			)
			if err != nil {
				return normalizeExecutionReadError(runID, executionID, err)
			}
			bundle := loopExecutionDetailBundle(&response)
			return writeCommandOutput(cmd, bundle)
		},
	}
	configureExecutionIdentityFlags(cmd, deps, &workspaceRef, &runID, &executionID)
	return cmd
}

func loopExecutionDetailBundle(response *execution.Detail) outputBundle {
	summary := fmt.Sprintf(
		humanLabel("Execution: %s\nLoop: %s\nKind: %s\nStatus: %s\nAttempt: %s\nTokens: %s\nRecoveries: %s"),
		response.ID,
		response.LoopRunID,
		humanLoopValue(string(response.Kind)),
		executionStatusLabel(response.Status),
		humanNumber(response.Attempt),
		humanNumber(response.TokensUsed),
		humanNumber(response.RecoveryCount),
	)
	bundle := loopOutputBundle(*response, summary)
	bundle.jsonl = func(cmd *cobra.Command) error { return writeJSONLine(cmd, response) }
	return bundle
}

func configureExecutionIdentityFlags(
	cmd *cobra.Command,
	deps commandDeps,
	workspaceRef *string,
	runID *string,
	executionID *string,
) {
	cmd.Flags().StringVar(workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(runID, loopRunIDKey, "", "Loop run ID")
	cmd.Flags().StringVar(executionID, loopExecutionKey, "", "Execution ID")
	mustMarkFlagRequired(cmd, loopRunIDKey)
	mustMarkFlagRequired(cmd, loopExecutionKey)
	configureProfileReadCommand(cmd, deps)
}

func validateExecutionIDs(runID, executionID string) error {
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(executionID) == "" {
		return cliErrorf("run-id and execution must not be blank")
	}
	return nil
}

func loopExecutionsClient(
	cmd *cobra.Command,
	deps commandDeps,
	workspaceRef string,
	all bool,
) (loopExecutionClient, string, error) {
	client, workspaceID, err := loopListClientAndWorkspace(cmd, deps, workspaceRef, all)
	if err != nil {
		return nil, "", err
	}
	reader, ok := client.(loopExecutionClient)
	if !ok {
		return nil, "", cliErrorf("cli: daemon client does not support Loop execution reads")
	}
	return reader, workspaceID, nil
}

func normalizeExecutionReadError(runID, executionID string, err error) error {
	if apiErr, ok := errors.AsType[*daemonAPIError](err); ok {
		switch apiErr.payload.Code {
		case loopExecutionNotFoundCode:
			return withCommandExitCode(1, cliErrorf("loop execution %q not found", strings.TrimSpace(executionID)))
		case loopExecutionResultNotFoundCode:
			return withCommandExitCode(1, cliErrorf("loop execution %q has no result", strings.TrimSpace(executionID)))
		}
	}
	return normalizeLoopReadError(runID, err)
}

func loopExecutionsBundle(response execution.List) outputBundle {
	bundle := loopOutputBundle(response, "Loop executions")
	bundle.human = func() (string, error) {
		rows := make([][]string, 0, len(response.Executions))
		for idx := range response.Executions {
			item := &response.Executions[idx]
			node := "-"
			if item.NodeID != nil {
				node = *item.NodeID
			}
			rows = append(rows, []string{
				item.ID,
				humanLoopValue(string(item.Kind)),
				node,
				humanNumber(item.Attempt),
				executionStatusLabel(item.Status),
				humanNumber(item.TokensUsed),
			})
		}
		page := fmt.Sprintf(
			humanLabel("Showing %s of %s executions."),
			OutputHuman.count(len(response.Executions)), humanNumber(response.Page.Total),
		)
		if response.Page.HasMore {
			page += humanLabel(" Continue with --cursor ") + response.Page.NextCursor
		}
		return renderHumanBlocks(
			renderHumanTable(
				"Loop executions",
				[]string{"EXECUTION", cliKindHeader, loopNodeHeader, loopAttemptHeader, cliStatusHeader, "TOKENS"},
				rows,
			),
			page,
		), nil
	}
	bundle.jsonl = func(cmd *cobra.Command) error {
		for idx := range response.Executions {
			if err := writeJSONLine(cmd, &response.Executions[idx]); err != nil {
				return err
			}
		}
		return writeJSONLine(cmd, struct {
			Type string         `json:"type"`
			Page execution.Page `json:"page"`
		}{Type: listPageRecordType, Page: response.Page})
	}
	return bundle
}

func executionStatusLabel(status execution.Status) string {
	if status == execution.StatusCompleted {
		return humanLoopValue("finished")
	}
	return humanLoopValue(strings.ReplaceAll(string(status), "_", " "))
}
