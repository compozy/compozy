package loop

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
)

func evaluateWaitNode(
	eval *controlEvalContext,
	plan *CoordinatorCompletionPlan,
	output GenerationOutput,
	node dsl.Node,
	outputs []GenerationOutput,
	outputBlobs *[]GenerationOutputBlob,
) (GenerationOutput, *CoordinatorTerminal, error) {
	var params dsl.WaitParams
	if err := node.Params.Decode(&params); err != nil {
		return GenerationOutput{}, nil, fmt.Errorf("loop: decode wait node %q: %w", node.ID, err)
	}
	if eval == nil || eval.now.IsZero() {
		return GenerationOutput{}, nil, fmt.Errorf("%w: wait evaluation clock is required", ErrValidation)
	}
	if err := renderWaitUntil(eval, node, output, outputs, &params); err != nil {
		return GenerationOutput{}, nil, err
	}
	if err := renderMonitorWait(eval, node, output, outputs, &params); err != nil {
		return GenerationOutput{}, nil, err
	}
	now := eval.now.UTC()
	hasAmendment, retiredHit, err := resolveWaitEventAmendment(eval, node.ID, &params)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	if retiredHit != nil {
		quarantined, qErr := quarantineRetiredWatchNode(eval, plan, output, node, *retiredHit, now)
		return quarantined, nil, qErr
	}
	var aheadRejectFence json.RawMessage
	var aheadRejectCursors map[string]int64
	if params.Event != nil && params.AheadArrival != dsl.WaitAheadReject {
		consumed, consumedOutput, err := consumeAheadWaitEvent(
			eval, plan, output, node, params, hasAmendment, outputs, outputBlobs, now,
		)
		if err != nil {
			return GenerationOutput{}, nil, err
		}
		if consumed {
			return consumedOutput, nil, nil
		}
	} else if params.Event != nil {
		fence, cursors, captureErr := captureRejectedAheadWaitEvents(eval, params, hasAmendment)
		if captureErr != nil {
			return GenerationOutput{}, nil, captureErr
		}
		aheadRejectFence, aheadRejectCursors = fence, cursors
	}
	return parkWaitNode(eval, plan, output, node, params, aheadRejectFence, aheadRejectCursors, now)
}

func resolveWaitEventAmendment(
	eval *controlEvalContext,
	nodeID NodeID,
	params *dsl.WaitParams,
) (bool, *RetiredWatchHit, error) {
	if params.Event == nil {
		return false, nil, nil
	}
	amended, found, err := loadNodeWatchAmendment(eval, nodeID)
	if err != nil {
		return false, nil, err
	}
	hasAmendment := false
	if found && len(amended) == 1 {
		hasAmendment = true
		params.Event = &dsl.EventSubscription{
			Kind:   strings.TrimSpace(amended[0].Kind),
			Filter: strings.TrimSpace(amended[0].Filter),
		}
	}
	hit, retiredFound := DetectRetiredWatchSubscription(params.Event.Kind, params.Event.Filter)
	if retiredFound {
		return hasAmendment, hit, nil
	}
	return hasAmendment, nil, nil
}

func parkWaitNode(
	eval *controlEvalContext,
	plan *CoordinatorCompletionPlan,
	output GenerationOutput,
	node dsl.Node,
	params dsl.WaitParams,
	aheadRejectFence json.RawMessage,
	aheadRejectCursors map[string]int64,
	now time.Time,
) (GenerationOutput, *CoordinatorTerminal, error) {
	intent, err := buildNodeWaitIntent(node, output, params, now)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	if intent.Kind == NodeWaitKindEvent && intent.NextEscalationAt == nil {
		lifecycle, resolveErr := ResolveNodeLifecycleConfig(node, nil, eval.effective.Lifecycle)
		if resolveErr != nil {
			return GenerationOutput{}, nil, resolveErr
		}
		intent.NextEscalationAt = new(now.Add(lifecycle.AdmissionHorizon))
	}
	output.Status = generationOutputWaiting
	output.ExecutionID = ""
	output.NextAttemptAt = nil
	output.Epoch++
	intent.IssuedEpoch = output.Epoch
	intent.AheadPayload = aheadRejectFence
	payload, err := GenerationSnapshotPayloadFrom(plan.Snapshot.Payload)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	payload.Waits = append(payload.Waits, intent)
	payload.Events = append(payload.Events, GenerationLifecycleEventIntent{
		Kind: GenerationLifecycleEventNodeWaitStarted, NodeID: output.NodeID,
		ItemIndex: output.ItemIndex, Attempt: output.Attempt, IssuedEpoch: output.Epoch,
		WaitKind: intent.Kind, NextAttemptAt: intent.ResumeAt,
		AheadArrival: string(params.AheadArrival), AheadCursors: aheadRejectCursors,
	})
	plan.Snapshot.Payload = payload
	return output, nil, nil
}

func renderWaitUntil(
	eval *controlEvalContext,
	node dsl.Node,
	output GenerationOutput,
	outputs []GenerationOutput,
	params *dsl.WaitParams,
) error {
	if params == nil || strings.TrimSpace(params.Until) == "" {
		return nil
	}
	namespace, err := waitRuntimeNamespace(eval, node, output, outputs)
	if err != nil {
		return err
	}
	rendered, err := renderActionParam(
		fmt.Sprintf("nodes.%s.params.until", node.ID),
		params.Until,
		namespace,
	)
	if err != nil {
		return fmt.Errorf("loop: render wait node %q until: %w", node.ID, err)
	}
	until, ok := rendered.(string)
	if !ok {
		return fmt.Errorf("%w: wait node %q until must resolve to a string", ErrValidation, node.ID)
	}
	params.Until = until
	return nil
}

// renderMonitorWait materializes the monitor's runtime-selected fields before the
// spec is persisted with the wait, so a restart re-arms exactly what this run saw.
func renderMonitorWait(
	eval *controlEvalContext,
	node dsl.Node,
	output GenerationOutput,
	outputs []GenerationOutput,
	params *dsl.WaitParams,
) error {
	if params == nil || params.Monitor == nil {
		return nil
	}
	namespace, err := waitRuntimeNamespace(eval, node, output, outputs)
	if err != nil {
		return err
	}
	monitor := params.Monitor
	var renderErr error
	if monitor.TerminalID, renderErr = renderMonitorString(
		node, "params.monitor.terminal_id", monitor.TerminalID, namespace,
	); renderErr != nil {
		return renderErr
	}
	if monitor.Pattern, renderErr = renderMonitorString(
		node, "params.monitor.pattern", monitor.Pattern, namespace,
	); renderErr != nil {
		return renderErr
	}
	if monitor.Delay, renderErr = renderMonitorString(
		node, "params.monitor.delay", monitor.Delay, namespace,
	); renderErr != nil {
		return renderErr
	}
	if monitor.Branch, renderErr = renderMonitorString(
		node, "params.monitor.branch", monitor.Branch, namespace,
	); renderErr != nil {
		return renderErr
	}
	targets, err := renderMonitorTargets(node, monitor.Targets, namespace)
	if err != nil {
		return err
	}
	monitor.Targets = targets
	return nil
}

func waitRuntimeNamespace(
	eval *controlEvalContext,
	node dsl.Node,
	output GenerationOutput,
	outputs []GenerationOutput,
) (map[string]any, error) {
	namespace, err := runtimeNamespaceWithHistory(
		eval.run,
		eval.generation,
		eval.resolved.Definition.Graph,
		eval.topology,
		outputs,
		eval.history,
		node.ID,
		output.ItemIndex,
	)
	if err != nil {
		return nil, err
	}
	return namespace, nil
}

func renderMonitorString(
	node dsl.Node,
	field string,
	value string,
	namespace map[string]any,
) (string, error) {
	if strings.TrimSpace(value) == "" || !strings.Contains(value, "{{") {
		return value, nil
	}
	rendered, err := renderActionParam(fmt.Sprintf("nodes.%s.%s", node.ID, field), value, namespace)
	if err != nil {
		return "", fmt.Errorf("loop: render wait node %q %s: %w", node.ID, field, err)
	}
	text, ok := rendered.(string)
	if !ok {
		return "", fmt.Errorf("%w: wait node %q %s must resolve to a string", ErrValidation, node.ID, field)
	}
	return text, nil
}

func renderMonitorTargets(
	node dsl.Node,
	targets []string,
	namespace map[string]any,
) ([]string, error) {
	rendered := make([]string, 0, len(targets))
	for index, target := range targets {
		if !strings.Contains(target, "{{") {
			rendered = append(rendered, target)
			continue
		}
		value, err := renderActionParam(
			fmt.Sprintf("nodes.%s.params.monitor.targets[%d]", node.ID, index),
			target,
			namespace,
		)
		if err != nil {
			return nil, fmt.Errorf("loop: render wait node %q monitor targets: %w", node.ID, err)
		}
		switch typed := value.(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				rendered = append(rendered, trimmed)
			}
		case []string:
			rendered = append(rendered, typed...)
		case []any:
			for _, item := range typed {
				text, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf(
						"%w: wait node %q monitor targets must contain session id strings",
						ErrValidation, node.ID,
					)
				}
				rendered = append(rendered, text)
			}
		default:
			return nil, fmt.Errorf(
				"%w: wait node %q monitor targets must resolve to a session id list",
				ErrValidation, node.ID,
			)
		}
	}
	return rendered, nil
}

func captureRejectedAheadWaitEvents(
	eval *controlEvalContext,
	params dsl.WaitParams,
	hasAmendment bool,
) (json.RawMessage, map[string]int64, error) {
	if eval == nil || eval.watchEventsRuntime.ledger == nil || params.Event == nil {
		return nil, nil, fmt.Errorf("%w: reject ahead_arrival requires the watch-events ledger", ErrValidation)
	}
	reader, ok := eval.watchEventsRuntime.ledger.(WatchEventsCursorReader)
	if !ok {
		return nil, nil, fmt.Errorf("%w: reject ahead_arrival requires watch-events cursors", ErrValidation)
	}
	contracts := effectiveWatchEventsContracts(eval.resolved.WatchEventsContracts, hasAmendment)
	subscriptions := []watch.EventSubscriptionRef{{
		Kind: strings.TrimSpace(params.Event.Kind), Filter: strings.TrimSpace(params.Event.Filter),
	}}
	streams, kinds, err := watchEventsInitialStreamsAndKinds(
		subscriptions, eval.run.Inputs, contracts,
	)
	if err != nil {
		return nil, nil, err
	}
	cursors, err := reader.ReadCursors(eval.ctx, WatchEventsQuery{
		WorkspaceID: string(eval.run.WorkspaceID),
		ReadScope:   store.ReadScope{ProfileID: strings.TrimSpace(eval.run.ProfileID)},
		Streams:     streams,
		Kinds:       kinds,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("loop: read reject ahead-arrival cursors: %w", err)
	}
	for stream, cursor := range streams {
		if _, found := cursors[stream]; !found {
			cursors[stream] = cursor
		}
	}
	fence, err := encodeWaitAheadRejectFence(cursors)
	if err != nil {
		return nil, nil, err
	}
	return fence, cloneInt64Map(cursors), nil
}

func consumeAheadWaitEvent(
	eval *controlEvalContext,
	plan *CoordinatorCompletionPlan,
	output GenerationOutput,
	node dsl.Node,
	params dsl.WaitParams,
	hasAmendment bool,
	outputs []GenerationOutput,
	outputBlobs *[]GenerationOutputBlob,
	now time.Time,
) (bool, GenerationOutput, error) {
	runtime := eval.watchEventsRuntime
	if runtime.ledger == nil || params.Event == nil {
		return false, output, nil
	}
	contracts := effectiveWatchEventsContracts(eval.resolved.WatchEventsContracts, hasAmendment)
	subscriptions := []watch.EventSubscriptionRef{{
		Kind: strings.TrimSpace(params.Event.Kind), Filter: strings.TrimSpace(params.Event.Filter),
	}}
	streams, kinds, err := watchEventsInitialStreamsAndKinds(
		subscriptions,
		eval.run.Inputs,
		contracts,
	)
	if err != nil {
		return false, output, err
	}
	rows, err := runtime.ledger.ReadMatches(eval.ctx, WatchEventsQuery{
		WorkspaceID: string(eval.run.WorkspaceID),
		ReadScope:   store.ReadScope{ProfileID: strings.TrimSpace(eval.run.ProfileID)},
		Streams:     streams,
		Kinds:       kinds,
		Limit:       LoopWatchEventPageLimit,
	})
	if err != nil {
		return false, output, fmt.Errorf("loop: read ahead wait events for node %q: %w", node.ID, err)
	}
	state := watch.EventsPendingState{Subscriptions: subscriptions, Cursors: streams}
	matches, _, _, terminal, err := filterWatchEventsRows(&watchEventsEvaluationContext{
		control: *eval, plan: plan, outputs: outputs,
	}, output, node, state, contracts, hasAmendment, rows)
	if err != nil {
		return false, output, err
	}
	if terminal != nil {
		return false, output, fmt.Errorf("%w: wait event filter cannot exit the loop", ErrValidation)
	}
	if len(matches) == 0 {
		return false, output, nil
	}
	payload, err := json.Marshal(matches[0].EventMap())
	if err != nil {
		return false, output, fmt.Errorf("loop: marshal ahead wait event: %w", err)
	}
	var expect json.RawMessage
	if len(params.Expect) > 0 {
		expect, err = json.Marshal(params.Expect)
		if err != nil {
			return false, output, fmt.Errorf("loop: marshal ahead wait expect: %w", err)
		}
	}
	if err := ValidateWaitPayload(expect, payload); err != nil {
		return false, output, err
	}
	updated, err := recordAheadWaitEvent(plan, output, node, params, matches[0], payload, outputBlobs, now)
	return err == nil, updated, err
}

func recordAheadWaitEvent(
	plan *CoordinatorCompletionPlan,
	output GenerationOutput,
	node dsl.Node,
	params dsl.WaitParams,
	match WatchEvent,
	payload json.RawMessage,
	outputBlobs *[]GenerationOutputBlob,
	now time.Time,
) (GenerationOutput, error) {
	storedRef, runtimePayload, err := generationOutputRefForPayload(payload, outputBlobs, now)
	if err != nil {
		return output, fmt.Errorf("loop: persist ahead wait event output: %w", err)
	}
	output.Status = generationOutputSucceeded
	output.ExecutionID = ""
	output.NextAttemptAt = nil
	setGenerationOutputRef(&output, storedRef)
	output.runtimePayload = runtimePayload
	output.Epoch++
	claimedAt := now.UTC()
	intent, err := buildNodeWaitIntent(node, output, params, now)
	if err != nil {
		return output, err
	}
	intent.IssuedEpoch = output.Epoch
	intent.ClaimState = WaitClaimResumed
	intent.ClaimedByKind = "ahead_event"
	intent.ClaimedByID = fmt.Sprintf("%s:%d", strings.TrimSpace(match.Stream), match.Seq)
	intent.ClaimedAt = &claimedAt
	intent.AheadPayload = payload
	snapshot, err := GenerationSnapshotPayloadFrom(plan.Snapshot.Payload)
	if err != nil {
		return output, err
	}
	snapshot.Waits = append(snapshot.Waits, intent)
	snapshot.Events = append(snapshot.Events,
		GenerationLifecycleEventIntent{
			Kind: GenerationLifecycleEventNodeWaitStarted, NodeID: output.NodeID,
			ItemIndex: output.ItemIndex, Attempt: output.Attempt, IssuedEpoch: output.Epoch,
			WaitKind: intent.Kind,
		},
		GenerationLifecycleEventIntent{
			Kind: GenerationLifecycleEventNodeWaitResumed, NodeID: output.NodeID,
			ItemIndex: output.ItemIndex, Attempt: output.Attempt, IssuedEpoch: output.Epoch,
			WaitKind: intent.Kind, ActorKind: intent.ClaimedByKind, ActorID: intent.ClaimedByID,
		},
	)
	plan.Snapshot.Payload = snapshot
	return output, nil
}

func buildNodeWaitIntent(
	node dsl.Node,
	output GenerationOutput,
	params dsl.WaitParams,
	now time.Time,
) (NodeWaitIntent, error) {
	intent := NodeWaitIntent{
		NodeID: NodeID(output.NodeID), ItemIndex: output.ItemIndex,
		CreatedAt: now.UTC(),
	}
	if len(params.Expect) > 0 {
		expect, err := json.Marshal(params.Expect)
		if err != nil {
			return NodeWaitIntent{}, fmt.Errorf("loop: marshal wait expect for %q: %w", node.ID, err)
		}
		intent.Expect = expect
	}
	switch {
	case strings.TrimSpace(params.For) != "":
		duration, err := time.ParseDuration(strings.TrimSpace(params.For))
		if err != nil {
			return NodeWaitIntent{}, fmt.Errorf("%w: wait node %q for: %v", ErrValidation, node.ID, err)
		}
		resumeAt := now.UTC().Add(duration)
		intent.Kind = NodeWaitKindTimer
		intent.ResumeAt = &resumeAt
	case strings.TrimSpace(params.Until) != "":
		resumeAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(params.Until))
		if err != nil {
			return NodeWaitIntent{}, fmt.Errorf(
				"%w: wait node %q until must be RFC3339: %v",
				ErrValidation,
				node.ID,
				err,
			)
		}
		resumeAt = resumeAt.UTC()
		intent.Kind = NodeWaitKindTimer
		intent.ResumeAt = &resumeAt
	case params.Event != nil:
		intent.Kind = NodeWaitKindEvent
	case params.Monitor != nil:
		if params.Expires == nil || strings.TrimSpace(params.Expires.After) == "" {
			return NodeWaitIntent{}, fmt.Errorf(
				"%w: wait node %q monitor requires expires.after", ErrValidation, node.ID,
			)
		}
		kind := strings.TrimSpace(params.Monitor.Kind)
		if !dsl.IsKnownMonitorKind(kind) {
			return NodeWaitIntent{}, fmt.Errorf(
				"%w: wait node %q monitor kind %q is invalid", ErrValidation, node.ID, params.Monitor.Kind,
			)
		}
		spec, err := json.Marshal(params.Monitor)
		if err != nil {
			return NodeWaitIntent{}, fmt.Errorf(
				"loop: marshal wait monitor for %q: %w", node.ID, err,
			)
		}
		intent.Kind = NodeWaitKindMonitor
		intent.MonitorSpec = spec
	default:
		return NodeWaitIntent{}, fmt.Errorf("%w: wait node %q has no discriminator", ErrValidation, node.ID)
	}
	if params.Expires != nil {
		duration, err := time.ParseDuration(strings.TrimSpace(params.Expires.After))
		if err != nil {
			return NodeWaitIntent{}, fmt.Errorf("%w: wait node %q expiry: %v", ErrValidation, node.ID, err)
		}
		intent.NextEscalationAt = new(now.UTC().Add(duration))
	}
	return intent, nil
}
