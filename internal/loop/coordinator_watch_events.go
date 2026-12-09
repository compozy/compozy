package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/dsl/refs"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
)

const (
	watchEventsNotReadyReason        = "watch_events_not_ready"
	watchEventsSpecInvalidReason     = "watch_events_spec_invalid"
	watchEventsLedgerUnavailableCode = "watch_events_ledger_unavailable"
	watchEventsFilterReason          = "watch_events_filter"
)

type coordinatorWatchEventsRuntime struct {
	ledger       WatchEventsLedger
	cursorReader WatchEventsCursorReader
	now          func() time.Time
	logger       *slog.Logger
}

type watchEventsEvaluationContext struct {
	control     controlEvalContext
	plan        *CoordinatorCompletionPlan
	outputs     []GenerationOutput
	outputBlobs *[]GenerationOutputBlob
}

func (r *CoordinatorRunner) watchEventsRuntime() coordinatorWatchEventsRuntime {
	now := r.now
	if now == nil {
		now = time.Now
	}
	var cursorReader WatchEventsCursorReader
	if reader, ok := r.watchEventsLedger.(WatchEventsCursorReader); ok {
		cursorReader = reader
	}
	return coordinatorWatchEventsRuntime{
		ledger:       r.watchEventsLedger,
		cursorReader: cursorReader,
		now:          now,
		logger:       r.logger,
	}
}

func isWatchEventsNode(node dsl.Node) bool {
	return node.Class == dsl.NodeClassSource && node.Kind == string(dsl.SourceWatchEvents)
}

func evaluateWatchEventsNode(
	evaluation *watchEventsEvaluationContext,
	output GenerationOutput,
	node dsl.Node,
) (GenerationOutput, *CoordinatorTerminal, error) {
	control := evaluation.control
	runtime := control.watchEventsRuntime
	amended, hasAmendment, err := loadNodeWatchAmendment(&control, node.ID)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	contracts := effectiveWatchEventsContracts(control.resolved.WatchEventsContracts, hasAmendment)
	effectiveSubs := watchEventSubscriptionRefs(node, amended, hasAmendment)
	if hit, retiredFound := DetectRetiredWatchSubscriptions(effectiveSubs); retiredFound {
		quarantined, qErr := quarantineRetiredWatchNode(
			&control, evaluation.plan, output, node, *hit, runtime.now().UTC(),
		)
		return quarantined, nil, qErr
	}
	if runtime.ledger == nil || runtime.cursorReader == nil {
		return output, watchEventsBlockedTerminal(watchEventsLedgerUnavailableCode), nil
	}
	state, terminal, err := recoverWatchEventsState(
		control.ctx,
		control.run,
		output,
		node,
		effectiveSubs,
		contracts,
		runtime,
	)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	if terminal != nil {
		return finishWatchEventsTerminal(output, terminal), terminal, nil
	}
	if hit, retiredFound := DetectRetiredWatchSubscriptions(state.Subscriptions); retiredFound {
		quarantined, qErr := quarantineRetiredWatchNode(
			&control, evaluation.plan, output, node, *hit, runtime.now().UTC(),
		)
		return quarantined, nil, qErr
	}
	query, err := watchEventsQuery(control.run, state, contracts)
	if err != nil {
		return output, watchEventsBlockedTerminal(watchEventsSpecInvalidReason), nil
	}
	rows, err := runtime.ledger.ReadMatches(control.ctx, query)
	if err != nil {
		return GenerationOutput{}, nil, fmt.Errorf("loop: read watch-events matches for node %s: %w", node.ID, err)
	}
	matches, nextCursors, readCounts, terminal, err := filterWatchEventsRows(
		evaluation, output, node, state, contracts, hasAmendment, rows,
	)
	if err != nil {
		if predicateFailure, ok := errors.AsType[*predicateFailureError](err); ok {
			failed, failureErr := applyPredicateFailureDisposition(
				output, node, &predicateFailure.failure,
				control.resolved.Definition.Graph, control.topology, &evaluation.outputs,
			)
			return failed, nil, failureErr
		}
		return output, nil, err
	}
	if terminal != nil {
		return finishWatchEventsTerminal(output, terminal), terminal, nil
	}
	return finishWatchEventsEvaluation(evaluation, output, node, state, rows, matches, nextCursors, readCounts, query)
}

func finishWatchEventsTerminal(output GenerationOutput, terminal *CoordinatorTerminal) GenerationOutput {
	if terminal != nil && terminal.Status == string(StatusDone) && terminal.ReasonCode == predicateEvaluationFailed {
		output.Status = generationOutputSucceeded
	}
	return output
}

func finishWatchEventsEvaluation(
	evaluation *watchEventsEvaluationContext,
	output GenerationOutput,
	node dsl.Node,
	state watchpkg.EventsPendingState,
	rows []WatchEvent,
	matches []WatchEvent,
	nextCursors map[string]int64,
	readCounts map[string]int,
	query WatchEventsQuery,
) (GenerationOutput, *CoordinatorTerminal, error) {
	control := evaluation.control
	runtime := control.watchEventsRuntime
	if watchEventsReadMayBeTruncated(readCounts, query.Limit) {
		evaluation.plan.PostCommitWakes = append(evaluation.plan.PostCommitWakes, CoordinatorWakeSpec{
			LoopRunID:      string(control.run.ID),
			IdempotencyKey: watchEventsWakeKey(control.run.ID, node.ID),
		})
	}
	if len(matches) == 0 {
		state.Cursors = nextCursors
		ref, err := watchpkg.EventsPendingOutputRef(state)
		if err != nil {
			return GenerationOutput{}, nil, err
		}
		setGenerationOutputRef(&output, ref)
		if control.run.Status == StatusWatching {
			evaluation.plan.Yield = true
			return output, nil, nil
		}
		return output, watchEventsWaitingTerminal(), nil
	}

	ref, runtimePayload, err := confirmedWatchEventsOutputRef(
		matches,
		nextCursors,
		evaluation.outputBlobs,
		runtime.now().UTC(),
	)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	output.Status = generationOutputSucceeded
	setGenerationOutputRef(&output, ref)
	output.runtimePayload = runtimePayload
	logWatchEventsEvaluation(runtime, control.run, node, len(rows), len(matches), nextCursors)
	return output, nil, nil
}

func filterWatchEventsRows(
	evaluation *watchEventsEvaluationContext,
	output GenerationOutput,
	node dsl.Node,
	state watchpkg.EventsPendingState,
	contracts map[hooks.HookEvent]WatchEventsContract,
	amended bool,
	rows []WatchEvent,
) ([]WatchEvent, map[string]int64, map[string]int, *CoordinatorTerminal, error) {
	control := evaluation.control
	var namespace map[string]any
	if watchEventsSubscriptionsHaveFilters(state.Subscriptions) && len(rows) > 0 {
		var err error
		namespace, err = runtimeNamespaceWithHistory(
			control.run,
			control.generation,
			control.resolved.Definition.Graph,
			control.topology,
			evaluation.outputs,
			control.history,
			node.ID,
			output.ItemIndex,
		)
		if err != nil {
			return nil, nil, nil, nil, err
		}
	}
	nextCursors := cloneInt64Map(state.Cursors)
	readCounts := map[string]int{}
	matches := make([]WatchEvent, 0, len(rows))
	for _, row := range rows {
		stream := strings.TrimSpace(row.Stream)
		readCounts[stream]++
		if row.Seq > nextCursors[stream] {
			nextCursors[stream] = row.Seq
		}
		matched, event, terminal, err := rowMatchesWatchEventsSubscriptions(
			control.resolved,
			contracts,
			amended,
			node,
			namespace,
			state.Subscriptions,
			row,
			control.gateEvaluations,
		)
		if err != nil || terminal != nil {
			return nil, nil, nil, terminal, err
		}
		if matched {
			matches = append(matches, event)
		}
	}
	return matches, nextCursors, readCounts, nil, nil
}

func watchEventsSubscriptionsHaveFilters(subscriptions []watchpkg.EventSubscriptionRef) bool {
	for _, subscription := range subscriptions {
		if strings.TrimSpace(subscription.Filter) != "" {
			return true
		}
	}
	return false
}

func rowMatchesWatchEventsSubscriptions(
	resolved *ResolvedDefinition,
	contracts map[hooks.HookEvent]WatchEventsContract,
	amended bool,
	node dsl.Node,
	namespace map[string]any,
	subscriptions []watchpkg.EventSubscriptionRef,
	row WatchEvent,
	diagnostics *gateEvaluationCollector,
) (bool, WatchEvent, *CoordinatorTerminal, error) {
	for idx, subscription := range subscriptions {
		contract, ok := contracts[hooks.HookEvent(strings.TrimSpace(subscription.Kind))]
		if !ok {
			return false, WatchEvent{}, nil, fmt.Errorf(
				"%w: watch-events kind is unsupported: %q",
				ErrValidation,
				subscription.Kind,
			)
		}
		if !watchEventsContractStreamMatches(contract.Stream, row.Stream) ||
			!slices.Contains(contract.LedgerTypes, row.ledgerKind()) {
			continue
		}
		event := cloneWatchEvent(row)
		event.Kind = strings.TrimSpace(subscription.Kind)
		if strings.TrimSpace(subscription.Filter) == "" {
			return true, event, nil, nil
		}
		matched, terminal, err := evaluateWatchEventsFilter(
			resolved,
			amended,
			subscription.Filter,
			node,
			namespace,
			idx,
			event,
			diagnostics,
		)
		if err != nil || terminal != nil {
			return false, WatchEvent{}, terminal, err
		}
		if matched {
			return true, event, nil, nil
		}
	}
	return false, WatchEvent{}, nil, nil
}

func watchEventsContractStreamMatches(contractStream string, rowStream string) bool {
	return strings.TrimSpace(contractStream) == WatchEventsBaseStream(rowStream)
}

func evaluateWatchEventsFilter(
	resolved *ResolvedDefinition,
	amended bool,
	filter string,
	node dsl.Node,
	namespace map[string]any,
	subscriptionIndex int,
	event WatchEvent,
	diagnostics *gateEvaluationCollector,
) (bool, *CoordinatorTerminal, error) {
	key := fmt.Sprintf("nodes.%s.events.%d.filter", node.ID, subscriptionIndex)
	condition := resolved.Conditions[key]
	if amended || condition == nil {
		if strings.TrimSpace(filter) != "" && amended {
			compiler, err := refs.NewConditionCompiler(refs.Namespace{AllowEvent: true})
			if err != nil {
				return false, nil, fmt.Errorf("loop: compile amended watch-events filter %s: %w", node.ID, err)
			}
			compiled, err := compiler.Compile(strings.TrimSpace(filter))
			if err != nil {
				return false, nil, fmt.Errorf("loop: compile amended watch-events filter %s: %w", node.ID, err)
			}
			condition = compiled
		}
	}
	if condition == nil {
		return false, nil, fmt.Errorf("%w: compiled watch-events filter %q is missing", ErrValidation, key)
	}
	namespace["event"] = event.eventMap()
	evaluated, err := evaluatePredicate(key, condition, namespace, PredicateRouting, node.OnEvalError)
	if err != nil {
		return false, nil, fmt.Errorf("loop: evaluate watch-events filter %s: %w", node.ID, err)
	}
	diagnostics.recordPredicate(evaluated.Diagnostics...)
	if evaluated.Disposition != nil {
		if evaluated.Disposition.Policy == PredicateErrorExit {
			return false, predicateExitTerminal(evaluated.Disposition.Diagnostic), nil
		}
		return false, nil, &predicateFailureError{failure: *evaluated.Disposition.Failure}
	}
	return evaluated.Value, nil, nil
}

func confirmedWatchEventsOutputRef(
	events []WatchEvent,
	cursors map[string]int64,
	outputBlobs *[]GenerationOutputBlob,
	at time.Time,
) (string, json.RawMessage, error) {
	payload, err := watchpkg.EventsConfirmedOutputPayload(events, cursors)
	if err != nil {
		return "", nil, err
	}
	return generationOutputRefForPayload(payload, outputBlobs, at)
}

func watchEventsReadMayBeTruncated(readCounts map[string]int, limit int) bool {
	if limit <= 0 {
		return false
	}
	for _, count := range readCounts {
		if count >= limit {
			return true
		}
	}
	return false
}

func watchEventsWakeKey(runID RunID, nodeID dsl.NodeID) string {
	return fmt.Sprintf("loop.coordinator.watch_events.%s.%s", runID, nodeID)
}

func watchEventsBlockedTerminal(reasonCode string) *CoordinatorTerminal {
	return &CoordinatorTerminal{
		Status:     string(StatusBlocked),
		Cause:      string(TransitionCauseContract),
		ReasonCode: reasonCode,
	}
}

func watchEventsWaitingTerminal() *CoordinatorTerminal {
	return &CoordinatorTerminal{
		Status:     string(StatusWatching),
		Cause:      string(TransitionCauseWatchEvents),
		ReasonCode: watchEventsNotReadyReason,
	}
}

func cloneWatchEvent(src WatchEvent) WatchEvent {
	src.Payload = cloneAnyMap(src.Payload)
	return src
}

func cloneInt64Map(src map[string]int64) map[string]int64 {
	if len(src) == 0 {
		return nil
	}
	return maps.Clone(src)
}

func logWatchEventsEvaluation(
	runtime coordinatorWatchEventsRuntime,
	run Run,
	node dsl.Node,
	readCount int,
	matchCount int,
	cursors map[string]int64,
) {
	if runtime.logger == nil {
		return
	}
	runtime.logger.Debug(
		"loop watch-events evaluation",
		"loop_run_id", string(run.ID),
		"workspace_id", string(run.WorkspaceID),
		"node_id", string(node.ID),
		"read_count", readCount,
		"match_count", matchCount,
		"cursors", cursors,
	)
}

var _ WatchEventsLedger = (*watchEventsLedgerFunc)(nil)

type watchEventsLedgerFunc struct {
	read func(context.Context, WatchEventsQuery) ([]WatchEvent, error)
}

func (f *watchEventsLedgerFunc) ReadMatches(ctx context.Context, query WatchEventsQuery) ([]WatchEvent, error) {
	return f.read(ctx, query)
}
