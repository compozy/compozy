package loop

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/dsl"
)

// ParkedEventWaitMatch is the result of one ledger read for a parked event wait.
type ParkedEventWaitMatch struct {
	// Event resumes the wait. It is nil when no new event satisfies the filter and the expect schema.
	Event *WatchEvent
	// Cursors is the last position that the wait does not need to read again.
	Cursors map[string]int64
}

// MatchParkedEventWait reads the event ledger after the position of one parked event wait. The
// ledger decides, so the wait also resumes when no live event reached it.
func (r *CoordinatorRunner) MatchParkedEventWait(
	ctx context.Context,
	subscription *ParkedWatchEventSubscription,
) (ParkedEventWaitMatch, error) {
	if subscription == nil || subscription.Wait == nil || len(subscription.Subscriptions) != 1 {
		return ParkedEventWaitMatch{}, fmt.Errorf("%w: one parked event wait is required", ErrValidation)
	}
	if r.watchEventsLedger == nil {
		return ParkedEventWaitMatch{}, fmt.Errorf("%w: event waits require the watch-events ledger", ErrValidation)
	}
	run, err := r.store.GetLoopRunByID(ctx, RunID(subscription.LoopRunID))
	if err != nil {
		return ParkedEventWaitMatch{}, fmt.Errorf("loop: load the run of a parked event wait: %w", err)
	}
	eval := &controlEvalContext{
		ctx: ctx, run: run, generation: subscription.Generation, nodeControls: r.controls,
		watchEventsRuntime: r.watchEventsRuntime(),
	}
	authored := subscription.Subscriptions[0]
	params := dsl.WaitParams{Event: &dsl.EventSubscription{Kind: authored.Kind, Filter: authored.Filter}}
	amended, retired, err := resolveWaitEventAmendment(eval, NodeID(subscription.NodeID), &params)
	if err != nil {
		return ParkedEventWaitMatch{}, err
	}
	if retired != nil {
		return ParkedEventWaitMatch{Cursors: subscription.Cursors}, nil
	}
	search, err := newWaitEventSearch(eval, *params.Event, subscription.Contracts, amended)
	if err != nil {
		return ParkedEventWaitMatch{}, err
	}
	for stream := range search.cursors {
		if cursor, found := subscription.Cursors[stream]; found {
			search.cursors[stream] = cursor
		}
	}
	search.hydrate = func() error {
		return r.hydrateParkedEventWait(search, subscription)
	}
	search.skipBrokenFilter = func(event WatchEvent, cause error) {
		r.logger.WarnContext(ctx, "loop: an event wait skipped an event that its filter cannot evaluate",
			"loop_run_id", subscription.LoopRunID, "node_id", subscription.NodeID,
			"stream", event.Stream, "seq", event.Seq, "error", cause)
	}
	match, found, err := search.find()
	result := ParkedEventWaitMatch{Cursors: search.cursors}
	if err != nil {
		return result, err
	}
	if found {
		result.Event = &match.event
	}
	return result, nil
}

// hydrateParkedEventWait loads the state that the filter of a parked wait can use: the pinned
// definition, the outputs of the generation and the generation history.
func (r *CoordinatorRunner) hydrateParkedEventWait(
	search *waitEventSearch,
	subscription *ParkedWatchEventSubscription,
) error {
	eval := search.eval
	pinned, err := r.resolvePinnedDefinition(eval.ctx, eval.run)
	if err != nil {
		return err
	}
	resolved, err := controlExecutionResolved(pinned)
	if err != nil {
		return err
	}
	node, found := graphNode(resolved.Definition.Graph, NodeID(subscription.NodeID))
	if !found {
		return fmt.Errorf("%w: parked event wait node %q is absent", ErrValidation, subscription.NodeID)
	}
	var params dsl.WaitParams
	if err := node.Params.Decode(&params); err != nil {
		return fmt.Errorf("loop: decode wait node %q: %w", node.ID, err)
	}
	expect, err := marshalWaitExpect(params)
	if err != nil {
		return err
	}
	outputs, err := r.outputs.ListGenerationOutputs(
		eval.ctx, eval.run.WorkspaceID, eval.run.ID, subscription.Generation,
	)
	if err != nil {
		return fmt.Errorf("loop: list the outputs of a parked event wait: %w", err)
	}
	outputs, err = generationOutputRuntimeView(eval.ctx, r.outputs, generationOutputRuntimeScope{
		workspaceID: eval.run.WorkspaceID, runID: eval.run.ID, generation: subscription.Generation,
	}, outputs)
	if err != nil {
		return err
	}
	key := generationOutputKey{
		nodeID: strings.TrimSpace(subscription.NodeID), itemIndex: subscription.Wait.ItemIndex,
	}
	index, found := generationOutputIndexMap(outputs)[key]
	if !found {
		return fmt.Errorf("%w: parked event wait output %s/%d is absent", ErrValidation, key.nodeID, key.itemIndex)
	}
	history, err := r.readGenerationHistory(eval.ctx, eval.run, subscription.Generation)
	if err != nil {
		return err
	}
	eval.resolved = resolved
	eval.topology = newResolvedControlTopology(resolved)
	eval.history = history
	search.node, search.output, search.outputs, search.expect = node, outputs[index], outputs, expect
	return nil
}
