package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	loopNodeIDKey = "node"
	loopModeKey   = "mode"
	loopReasonKey = "reason"
	loopItemKey   = "item"
	loopNoteKey   = "note"
)

func newLoopNodeCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   loopNodeKey,
		Short: "Manage one authored Loop node or bulk quarantined nodes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newLoopNodePauseCommand(deps))
	cmd.AddCommand(newLoopNodeResumeCommand(deps))
	cmd.AddCommand(newLoopNodeSimpleCommand(deps, loopCancelKey, "Cancel one Loop node or bulk by quarantine reason"))
	cmd.AddCommand(newLoopNodeSimpleCommand(deps, loopRequeueKey, "Requeue quarantined Loop nodes"))
	cmd.AddCommand(newLoopNodeAmendCommand(deps))
	return cmd
}

func newLoopNodePauseCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, runID, nodeID, mode, reason string
	var itemIndex int
	cmd := &cobra.Command{
		Use:   loopPauseKey,
		Short: "Pause one Loop node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, workspaceID, err := loopClientAndWorkspace(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			item, err := optionalLoopNodeItem(cmd, itemIndex)
			if err != nil {
				return err
			}
			response, err := client.PauseLoopNode(
				cmd.Context(),
				workspaceID,
				strings.TrimSpace(runID),
				strings.TrimSpace(nodeID),
				contract.LoopNodePauseRequest{
					Mode: strings.TrimSpace(mode), Reason: strings.TrimSpace(reason), ItemIndex: item,
				},
				agentCredentialsFromEnv(deps),
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, loopMutationOutputBundle(response, loopPauseKey))
		},
	}
	addLoopNodeIdentityFlags(cmd, &workspaceRef, &runID, &nodeID)
	cmd.Flags().StringVar(&mode, loopModeKey, "drain", "Pause mode: drain or cancel")
	cmd.Flags().StringVar(&reason, loopReasonKey, "", "Operator reason")
	cmd.Flags().IntVar(&itemIndex, loopItemKey, 0, "Fan-out item index")
	return cmd
}

func newLoopNodeResumeCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, runID, nodeID, mode, payload string
	var itemIndex int
	cmd := &cobra.Command{
		Use:   loopResumeKey,
		Short: "Resume one Loop node or manual wait",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, workspaceID, err := loopClientAndWorkspace(cmd, deps, workspaceRef)
			if err != nil {
				return err
			}
			request, err := loopNodeResumeRequest(cmd, mode, payload, itemIndex)
			if err != nil {
				return err
			}
			response, err := client.ResumeLoopNode(
				cmd.Context(),
				workspaceID,
				strings.TrimSpace(runID),
				strings.TrimSpace(nodeID),
				request,
				agentCredentialsFromEnv(deps),
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, loopMutationOutputBundle(response, loopResumeKey))
		},
	}
	addLoopNodeIdentityFlags(cmd, &workspaceRef, &runID, &nodeID)
	cmd.Flags().StringVar(&mode, loopModeKey, "plain", "Resume mode: plain, reset_attempts, or immediate")
	cmd.Flags().StringVar(&payload, loopPayloadKey, "", "JSON payload for a manual wait")
	cmd.Flags().IntVar(&itemIndex, loopItemKey, 0, "Wait item index")
	return cmd
}

type loopNodeSimpleOptions struct {
	workspaceRef string
	runID        string
	nodeID       string
	reason       string
	note         string
	itemIndex    int
	limit        int
}

func newLoopNodeSimpleCommand(deps commandDeps, verb string, short string) *cobra.Command {
	opts := loopNodeSimpleOptions{}
	cmd := &cobra.Command{
		Use:   verb,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runLoopNodeSimpleCommand(cmd, deps, verb, opts)
		},
	}
	addLoopNodeRunFlags(cmd, &opts.workspaceRef, &opts.runID, &opts.nodeID)
	cmd.Flags().StringVar(&opts.reason, loopReasonKey, "", "Quarantine reason (bulk) or operator reason (with --node)")
	cmd.Flags().StringVar(&opts.note, loopNoteKey, "", "Operator note for bulk quarantine actions")
	cmd.Flags().IntVar(&opts.limit, listLimitField, 0, "Maximum quarantined nodes to process in bulk mode")
	if verb != loopRequeueKey {
		cmd.Flags().IntVar(&opts.itemIndex, loopItemKey, 0, "Fan-out item index (requires --node)")
	}
	return cmd
}

func runLoopNodeSimpleCommand(
	cmd *cobra.Command,
	deps commandDeps,
	verb string,
	opts loopNodeSimpleOptions,
) error {
	nodeID := strings.TrimSpace(opts.nodeID)
	reason := strings.TrimSpace(opts.reason)
	if nodeID == "" && reason == "" {
		return cliErrorf("cli: --node or --reason is required")
	}
	if opts.limit < 0 {
		return cliErrorf("cli: --limit must be nonnegative")
	}
	client, workspaceID, err := loopClientAndWorkspace(cmd, deps, opts.workspaceRef)
	if err != nil {
		return err
	}
	runID := strings.TrimSpace(opts.runID)
	credentials := agentCredentialsFromEnv(deps)
	if nodeID == "" {
		if cmd.Flags().Changed(loopItemKey) {
			return cliErrorf("cli: --item requires --node")
		}
		return runLoopNodeBulkSimpleAction(cmd, client, verb, workspaceID, runID, contract.LoopBulkNodeReasonRequest{
			Reason: reason,
			Note:   strings.TrimSpace(opts.note),
			Limit:  opts.limit,
		}, credentials)
	}
	item, err := optionalLoopNodeItem(cmd, opts.itemIndex)
	if err != nil {
		return err
	}
	response, err := executeLoopNodeSimpleAction(
		cmd,
		client,
		verb,
		workspaceID,
		runID,
		nodeID,
		contract.LoopNodeMutationRequest{Reason: reason, ItemIndex: item},
		credentials,
	)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, loopMutationOutputBundle(response, verb))
}

func runLoopNodeBulkSimpleAction(
	cmd *cobra.Command,
	client loopCommandClient,
	verb string,
	workspaceID string,
	runID string,
	request contract.LoopBulkNodeReasonRequest,
	credentials agentidentity.Credentials,
) error {
	bulkClient, ok := client.(loopBulkNodeClient)
	if !ok {
		return cliErrorf("cli: daemon client does not support bulk Loop node actions")
	}
	var (
		response contract.LoopBulkNodeResponse
		err      error
	)
	switch verb {
	case loopRequeueKey:
		response, err = bulkClient.BulkRequeueLoopNodes(cmd.Context(), workspaceID, runID, request, credentials)
	case loopCancelKey:
		response, err = bulkClient.BulkCancelLoopNodes(cmd.Context(), workspaceID, runID, request, credentials)
	default:
		return cliErrorf("cli: unsupported bulk Loop node action %q", verb)
	}
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, loopBulkNodeOutputBundle(response))
}

func executeLoopNodeSimpleAction(
	cmd *cobra.Command,
	client loopCommandClient,
	verb string,
	workspaceID string,
	runID string,
	nodeID string,
	request contract.LoopNodeMutationRequest,
	credentials agentidentity.Credentials,
) (contract.LoopMutationResponse, error) {
	switch verb {
	case loopCancelKey:
		return client.CancelLoopNode(cmd.Context(), workspaceID, runID, nodeID, request, credentials)
	case loopRequeueKey:
		return client.RequeueLoopNode(cmd.Context(), workspaceID, runID, nodeID, request, credentials)
	default:
		return contract.LoopMutationResponse{}, cliErrorf("cli: unsupported Loop node action %q", verb)
	}
}

func addLoopNodeIdentityFlags(
	cmd *cobra.Command,
	workspaceRef *string,
	runID *string,
	nodeID *string,
) {
	addLoopNodeRunFlags(cmd, workspaceRef, runID, nodeID)
	mustMarkFlagRequired(cmd, loopNodeIDKey)
}

func addLoopNodeRunFlags(
	cmd *cobra.Command,
	workspaceRef *string,
	runID *string,
	nodeID *string,
) {
	cmd.Flags().StringVar(workspaceRef, loopWorkspaceKey, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(runID, loopRunIDKey, "", "Loop run ID")
	cmd.Flags().StringVar(nodeID, loopNodeIDKey, "", "Loop node ID")
	mustMarkFlagRequired(cmd, loopRunIDKey)
}

func loopNodeResumeRequest(
	cmd *cobra.Command,
	mode string,
	payload string,
	itemIndex int,
) (contract.LoopNodeResumeRequest, error) {
	request := contract.LoopNodeResumeRequest{Mode: strings.TrimSpace(mode)}
	trimmedPayload := strings.TrimSpace(payload)
	if trimmedPayload != "" {
		if !json.Valid([]byte(trimmedPayload)) {
			return contract.LoopNodeResumeRequest{}, cliErrorf("cli: --payload must be valid JSON")
		}
		request.Payload = json.RawMessage(trimmedPayload)
	}
	item, err := optionalLoopNodeItem(cmd, itemIndex)
	if err != nil {
		return contract.LoopNodeResumeRequest{}, err
	}
	request.ItemIndex = item
	return request, nil
}

func optionalLoopNodeItem(cmd *cobra.Command, itemIndex int) (*int, error) {
	if !cmd.Flags().Changed(loopItemKey) {
		return nil, nil
	}
	if itemIndex < 0 {
		return nil, cliErrorf("cli: --item must be nonnegative")
	}
	return &itemIndex, nil
}

func loopBulkNodeOutputBundle(response contract.LoopBulkNodeResponse) outputBundle {
	summary := fmt.Sprintf(
		humanLabel("%s succeeded, %s skipped, %s failed."),
		OutputHuman.count(response.Succeeded),
		OutputHuman.count(response.Skipped),
		OutputHuman.count(response.Failed),
	)
	bundle := loopOutputBundle(response, summary)
	bundle.jsonl = func(cmd *cobra.Command) error {
		return writeJSONLines(cmd, response.Results)
	}
	bundle.human = func() (string, error) {
		rows := make([][]string, 0, len(response.Results))
		for idx := range response.Results {
			item := &response.Results[idx]
			rows = append(rows, []string{
				item.NodeID,
				OutputHuman.count(item.ItemIndex),
				OutputHuman.domainLabel(loopNodeStateDomain, item.Outcome),
				stringOrDash(item.Code),
				stringOrDash(item.Message),
			})
		}
		table := renderHumanTable(
			"Loop node bulk action",
			[]string{loopNodeHeader, cliItemHeader, "OUTCOME", "CODE", cliMessageHeader},
			rows,
		)
		return renderHumanBlocks(table, summary), nil
	}
	return bundle
}
