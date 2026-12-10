package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	loopEventKey  = "event"
	loopWaitKey   = "wait"
	loopFilterKey = "filter"
)

type loopNodeAmendOptions struct {
	workspaceRef string
	runID        string
	nodeID       string
	payload      string
	reason       string
	note         string
	events       []string
	waitEvent    string
	filters      []string
	itemIndex    int
	limit        int
}

func newLoopNodeAmendCommand(deps commandDeps) *cobra.Command {
	opts := loopNodeAmendOptions{}
	cmd := &cobra.Command{
		Use:   loopAmendKey,
		Short: "Amend a Loop node output or quarantined watch subscription",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runLoopNodeAmendCommand(cmd, deps, opts)
		},
	}
	addLoopNodeRunFlags(cmd, &opts.workspaceRef, &opts.runID, &opts.nodeID)
	cmd.Flags().StringVar(&opts.payload, loopPayloadKey, "", "JSON replacement output (requires --node)")
	cmd.Flags().StringArrayVar(&opts.events, loopEventKey, nil, "Replacement watch event kind (repeatable)")
	cmd.Flags().StringVar(&opts.waitEvent, loopWaitKey, "", "Replacement wait event kind")
	cmd.Flags().StringArrayVar(&opts.filters, loopFilterKey, nil, "Replacement CEL event filter (repeatable)")
	cmd.Flags().StringVar(&opts.reason, loopReasonKey, "", "Quarantine reason (bulk) or operator reason (with --node)")
	cmd.Flags().StringVar(&opts.note, loopNoteKey, "", "Operator note for bulk watch amendment")
	cmd.Flags().IntVar(&opts.itemIndex, loopItemKey, 0, "Fan-out item index (requires --node and --payload)")
	cmd.Flags().IntVar(&opts.limit, listLimitField, 0, "Maximum quarantined nodes to amend in bulk mode")
	return cmd
}

func runLoopNodeAmendCommand(
	cmd *cobra.Command,
	deps commandDeps,
	opts loopNodeAmendOptions,
) error {
	nodeID := strings.TrimSpace(opts.nodeID)
	reason := strings.TrimSpace(opts.reason)
	if nodeID == "" && reason == "" {
		return errors.New("cli: --node or --reason is required")
	}
	if opts.limit < 0 {
		return errors.New("cli: --limit must be nonnegative")
	}
	overrides, hasWatchAmend, err := buildLoopWatchOverrides(opts.events, opts.waitEvent, opts.filters)
	if err != nil {
		return err
	}
	hasPayload := cmd.Flags().Changed(loopPayloadKey) || strings.TrimSpace(opts.payload) != ""
	if hasPayload && hasWatchAmend {
		return errors.New("cli: --payload cannot be combined with --event, --wait, or --filter")
	}
	client, workspaceID, err := loopClientAndWorkspace(cmd, deps, opts.workspaceRef)
	if err != nil {
		return err
	}
	runID := strings.TrimSpace(opts.runID)
	credentials := agentCredentialsFromEnv(deps)
	if nodeID == "" {
		return runLoopNodeBulkAmend(
			cmd, client, workspaceID, runID, reason, overrides, hasWatchAmend, opts, credentials,
		)
	}
	return runLoopNodeSingleAmend(
		cmd, client, workspaceID, runID, nodeID, reason, overrides, hasWatchAmend, opts, credentials,
	)
}

func runLoopNodeBulkAmend(
	cmd *cobra.Command,
	client loopCommandClient,
	workspaceID string,
	runID string,
	reason string,
	overrides []contract.LoopWatchEventOverride,
	hasWatchAmend bool,
	opts loopNodeAmendOptions,
	credentials agentidentity.Credentials,
) error {
	if !hasWatchAmend {
		return errors.New("cli: bulk amend by --reason requires --event or --wait")
	}
	if cmd.Flags().Changed(loopItemKey) {
		return errors.New("cli: --item requires --node")
	}
	bulkClient, ok := client.(loopBulkNodeClient)
	if !ok {
		return errors.New("cli: daemon client does not support bulk Loop node actions")
	}
	response, err := bulkClient.BulkAmendLoopNodes(
		cmd.Context(),
		workspaceID,
		runID,
		contract.LoopBulkNodeAmendRequest{
			Reason: reason,
			Events: overrides,
			Note:   strings.TrimSpace(opts.note),
			Limit:  opts.limit,
		},
		credentials,
	)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, loopBulkNodeOutputBundle(response))
}

func runLoopNodeSingleAmend(
	cmd *cobra.Command,
	client loopCommandClient,
	workspaceID string,
	runID string,
	nodeID string,
	reason string,
	overrides []contract.LoopWatchEventOverride,
	hasWatchAmend bool,
	opts loopNodeAmendOptions,
	credentials agentidentity.Credentials,
) error {
	if hasWatchAmend {
		response, err := client.AmendLoopNode(
			cmd.Context(),
			workspaceID,
			runID,
			nodeID,
			contract.LoopNodeAmendRequest{Events: overrides, Reason: reason},
			credentials,
		)
		if err != nil {
			return err
		}
		return writeCommandOutput(
			cmd,
			loopOutputBundle(response, fmt.Sprintf("amended · %s · watch subscription updated", nodeID)),
		)
	}
	raw := json.RawMessage(strings.TrimSpace(opts.payload))
	if len(raw) == 0 || !json.Valid(raw) {
		return errors.New("cli: --payload must be valid JSON")
	}
	response, err := client.AmendLoopNode(
		cmd.Context(),
		workspaceID,
		runID,
		nodeID,
		contract.LoopNodeAmendRequest{ItemIndex: opts.itemIndex, Payload: raw, Reason: reason},
		credentials,
	)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, loopOutputBundle(
		response,
		fmt.Sprintf("amended · %s · original preserved in history", response.Amendment.NodeID),
	))
}

func buildLoopWatchOverrides(
	events []string,
	waitEvent string,
	filters []string,
) ([]contract.LoopWatchEventOverride, bool, error) {
	cleanedEvents := trimNonEmptyStrings(events)
	trimmedWait := strings.TrimSpace(waitEvent)
	cleanedFilters := make([]string, len(filters))
	for idx, raw := range filters {
		cleanedFilters[idx] = strings.TrimSpace(raw)
	}
	if len(cleanedEvents) > 0 && trimmedWait != "" {
		return nil, false, errors.New("cli: --event and --wait cannot be combined")
	}
	if trimmedWait != "" {
		cleanedEvents = []string{trimmedWait}
	}
	if len(cleanedEvents) == 0 {
		if len(cleanedFilters) > 0 {
			return nil, false, errors.New("cli: --filter requires --event or --wait")
		}
		return nil, false, nil
	}
	if len(cleanedFilters) > 1 && len(cleanedFilters) != len(cleanedEvents) {
		return nil, false, fmt.Errorf(
			"cli: %d --filter values do not match %d event kinds",
			len(cleanedFilters),
			len(cleanedEvents),
		)
	}
	overrides := make([]contract.LoopWatchEventOverride, 0, len(cleanedEvents))
	for idx, kind := range cleanedEvents {
		filter := ""
		if len(cleanedFilters) == 1 {
			filter = cleanedFilters[0]
		} else if idx < len(cleanedFilters) {
			filter = cleanedFilters[idx]
		}
		overrides = append(overrides, contract.LoopWatchEventOverride{
			Kind:   kind,
			Filter: filter,
		})
	}
	return overrides, true, nil
}
