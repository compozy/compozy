package loop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/loop/gate"
	"github.com/compozy/compozy/internal/store"
)

// Invariant: a wait control is coordinator-owned and its waiting output, durable row intent,
// lifecycle event, and lack of worker work are one completion plan. This canonical control
// suite owns wait-node planning.
func TestCoordinatorRunnerShouldParkWaitControls(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.August, 4, 15, 0, 0, 0, time.UTC)
	definition := dsl.Definition{Graph: dsl.Graph{
		Nodes: []dsl.Node{
			{ID: "wait_for_ack", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait),
				Params: dsl.NodeParams{"for": "10m", "expect": map[string]any{"approved": "boolean"}}},
			{ID: "publish", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
				Params: dsl.NodeParams{"map": map[string]any{"published": map[string]any{"value": true}}}},
		},
		Edges: []dsl.Edge{{From: "wait_for_ack", To: "publish"}},
	}}
	resolved := compileCoordinatorControlDefinition(t, definition)
	loopRun := controlLoopRun("looprun-wait-control", nil)
	coordinatorRun := controlCoordinatorRun(loopRun, 1)
	runner := newCoordinatorRunnerForControlTest(
		t,
		loopRun,
		&coordinatorRun,
		nil,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
			{Generation: 1, NodeID: "wait_for_ack", Status: generationOutputPending, Attempt: 1},
			{Generation: 1, NodeID: "publish", Status: generationOutputPending, Attempt: 1},
		}}},
		resolved,
	)
	runner.now = func() time.Time { return now }
	plan, err := runner.Run(t.Context(), coordinatorRun.ID)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if plan.Terminal != nil || len(plan.NodeExecutions) != 0 || !plan.Yield || !plan.GenerationInFlight {
		t.Fatalf("wait plan = terminal:%#v runs:%d yield:%v live:%v, want parked in-flight yield",
			plan.Terminal, len(plan.NodeExecutions), plan.Yield, plan.GenerationInFlight)
	}
	payload := coordinatorSnapshotPayloadForTest(t, plan)
	outputs := outputsByNodeAndItemForTest(payload.Outputs)
	waitOutput := outputs["wait_for_ack/0"]
	if waitOutput.Status != generationOutputWaiting || waitOutput.Epoch != 1 || waitOutput.ExecutionID != "" {
		t.Fatalf("wait output = %#v, want waiting epoch 1 without worker", waitOutput)
	}
	if len(payload.Waits) != 1 || payload.Waits[0].Kind != "timer" ||
		payload.Waits[0].ResumeAt == nil || !payload.Waits[0].ResumeAt.Equal(now.Add(10*time.Minute)) ||
		payload.Waits[0].IssuedEpoch != 1 {
		t.Fatalf("wait intents = %#v, want one durable ten-minute timer", payload.Waits)
	}
	if len(payload.Events) != 1 || payload.Events[0].Kind != GenerationLifecycleEventNodeWaitStarted {
		t.Fatalf("wait events = %#v, want node_wait_started", payload.Events)
	}

	initialRun := controlLoopRun("looprun-initial-wait-control", nil)
	initialRun.Generation = 0
	initialCoordinator := controlCoordinatorRun(initialRun, 0)
	initialRunner := newCoordinatorRunnerForControlTest(
		t,
		initialRun,
		&initialCoordinator,
		nil,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{}},
		resolved,
	)
	initialRunner.now = func() time.Time { return now }
	initialPlan, err := initialRunner.Run(t.Context(), initialCoordinator.ID)
	if err != nil {
		t.Fatalf("Run(initial wait) error = %v", err)
	}
	if initialPlan.Terminal != nil || !initialPlan.Yield || !initialPlan.GenerationInFlight {
		t.Fatalf(
			"initial wait plan = terminal:%#v yield:%v live:%v, want parked in-flight yield",
			initialPlan.Terminal,
			initialPlan.Yield,
			initialPlan.GenerationInFlight,
		)
	}
	initialPayload := coordinatorSnapshotPayloadForTest(t, initialPlan)
	initialOutputs := outputsByNodeAndItemForTest(initialPayload.Outputs)
	if initialOutputs["wait_for_ack/0"].Status != generationOutputWaiting || len(initialPayload.Waits) != 1 {
		t.Fatalf(
			"initial wait outputs = %#v waits = %#v, want one durable waiting node",
			initialOutputs,
			initialPayload.Waits,
		)
	}

	deadline := now.Add(45 * time.Minute)
	templatedDefinition := dsl.Definition{
		Inputs: map[string]dsl.Input{"deadline": {Type: dsl.InputTypeString, Required: true}},
		Graph: dsl.Graph{Nodes: []dsl.Node{{
			ID: "wait_until_deadline", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait),
			Params: dsl.NodeParams{"until": "{{ .inputs.deadline }}"},
		}}},
	}
	templatedResolved := compileCoordinatorControlDefinition(t, templatedDefinition)
	templatedRun := controlLoopRun("looprun-wait-until-template", map[string]any{
		"deadline": deadline.Format(time.RFC3339Nano),
	})
	templatedCoordinator := controlCoordinatorRun(templatedRun, 1)
	templatedRunner := newCoordinatorRunnerForControlTest(
		t,
		templatedRun,
		&templatedCoordinator,
		nil,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {{
			Generation: 1, NodeID: "wait_until_deadline", Status: generationOutputPending, Attempt: 1,
		}}}},
		templatedResolved,
	)
	templatedRunner.now = func() time.Time { return now }
	templatedPlan, err := templatedRunner.Run(t.Context(), templatedCoordinator.ID)
	if err != nil {
		t.Fatalf("Run(templated until) error = %v", err)
	}
	templatedPayload := coordinatorSnapshotPayloadForTest(t, templatedPlan)
	if len(templatedPayload.Waits) != 1 || templatedPayload.Waits[0].ResumeAt == nil ||
		!templatedPayload.Waits[0].ResumeAt.Equal(deadline) {
		t.Fatalf("templated wait intents = %#v, want resolved deadline %s", templatedPayload.Waits, deadline)
	}
}

// Invariant: an ask freezes one redacted request and parks the exact cell without worker work.
// The canonical coordinator-control suite owns ask planning and default-vs-authored expiry precedence.
func TestCoordinatorRunnerShouldParkAskRequests(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.August, 16, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name          string
		authoredAfter string
		wantAfter     time.Duration
		omitContext   bool
	}{
		{name: "Should seed expiry when the ask omits it", wantAfter: 72 * time.Hour},
		{name: "Should preserve authored expiry over the seed", authoredAfter: "1h", wantAfter: time.Hour},
		{name: "Should accept an ask without optional context", wantAfter: 72 * time.Hour, omitContext: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			params := dsl.NodeParams{
				"prompt":     "Choose release target for {{ .inputs.release }}",
				"expect":     map[string]any{"environment": "string"},
				"responders": map[string]any{"agents": "allow"},
			}
			if !tt.omitContext {
				params["context"] = map[string]any{
					"release":   "{{ .inputs.release }}",
					"api_token": "super-secret-token",
					"evidence":  strings.Repeat("x", requestPreviewLimitBytes+256),
				}
			}
			if tt.authoredAfter != "" {
				params["expires"] = map[string]any{"after": tt.authoredAfter}
			}
			definition := dsl.Definition{
				APIVersion: dsl.APIVersion,
				Kind:       dsl.KindLoop,
				Meta:       dsl.Meta{Name: "ask-control"},
				Inputs:     map[string]dsl.Input{"release": {Type: dsl.InputTypeString, Required: true}},
				Contract: dsl.Contract{
					Goal: "Choose a target", DefinitionOfDone: "Target chosen", IterationCap: 2,
				},
				Graph: dsl.Graph{Nodes: []dsl.Node{
					{ID: "select", Class: dsl.NodeClassControl, Kind: string(dsl.ControlAsk), Params: params},
					{ID: "publish", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
						Params: dsl.NodeParams{"map": map[string]any{"ok": map[string]any{"value": true}}}},
				}, Edges: []dsl.Edge{{From: "select", To: "publish"}}},
			}
			resolved := compileCoordinatorControlDefinition(t, definition)
			loopRun := controlLoopRun("looprun-ask-"+strings.ReplaceAll(tt.name, " ", "-"), map[string]any{
				"release": "v2.4.1",
			})
			coordinatorRun := controlCoordinatorRun(loopRun, 1)
			defaults := DefaultLoopDefaults()
			defaults.Delivery.RequestExpireAfter = new("72h")
			runner := newCoordinatorRunnerForControlTestWithDefaults(
				t, loopRun, &coordinatorRun, nil,
				coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
					{Generation: 1, NodeID: "select", Status: generationOutputPending, Attempt: 1},
					{Generation: 1, NodeID: "publish", Status: generationOutputPending, Attempt: 1},
				}}},
				resolved,
				defaults,
			)
			runner.now = func() time.Time { return now }

			plan, err := runner.Run(t.Context(), coordinatorRun.ID)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			payload := coordinatorSnapshotPayloadForTest(t, plan)
			outputs := outputsByNodeAndItemForTest(payload.Outputs)
			if plan.Terminal != nil || len(plan.NodeExecutions) != 0 || !plan.Yield ||
				outputs["select/0"].Status != generationOutputWaiting {
				t.Fatalf("ask plan = %#v outputs = %#v, want parked without worker", plan, outputs)
			}
			if len(payload.Waits) != 1 || payload.Waits[0].Kind != NodeWaitKindRequest ||
				payload.Waits[0].NextEscalationAt == nil ||
				!payload.Waits[0].NextEscalationAt.Equal(now.Add(tt.wantAfter)) {
				t.Fatalf("ask waits = %#v, want request expiry after %s", payload.Waits, tt.wantAfter)
			}
			if len(payload.Requests) != 1 {
				t.Fatalf("ask requests = %#v, want one", payload.Requests)
			}
			request := payload.Requests[0]
			if request.Prompt != "Choose release target for v2.4.1" ||
				request.Agents != dsl.ResponderAgentsAllow {
				t.Fatalf("frozen request = %#v", request)
			}
			if tt.omitContext {
				if string(request.Context) != `{}` || string(request.ContextPreview) != `{}` {
					t.Fatalf("context-free request = %#v, want empty objects", request)
				}
			} else if !strings.Contains(string(request.Context), `"api_token":"[REDACTED]"`) ||
				strings.Contains(string(request.Context), "super-secret-token") ||
				!strings.Contains(string(request.ContextPreview), `"truncated":true`) {
				t.Fatalf("frozen request = %#v", request)
			}
		})
	}
}

// Invariant: review freezes resolved action params before task creation, and bypass starts the action clock normally.
// The canonical coordinator-control suite owns pre-enqueue review planning.
func TestCoordinatorRunnerShouldGateReviewedActionsBeforeEnqueue(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.August, 16, 14, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name       string
		when       string
		wantParked bool
	}{
		{name: "Should freeze the proposal and park before enqueue", when: "true", wantParked: true},
		{name: "Should bypass review when its condition is false", when: "false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			definition := dsl.Definition{
				APIVersion: dsl.APIVersion,
				Kind:       dsl.KindLoop,
				Meta:       dsl.Meta{Name: "review-control"},
				Inputs:     map[string]dsl.Input{"release": {Type: dsl.InputTypeString, Required: true}},
				Contract: dsl.Contract{
					Goal: "Publish", DefinitionOfDone: "Published", IterationCap: 2,
				},
				Graph: dsl.Graph{Nodes: []dsl.Node{{
					ID: "publish", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
					Params: dsl.NodeParams{"map": map[string]any{
						"tag": map[string]any{"template": "{{ .inputs.release }}"},
					}},
					Review: &dsl.ReviewSpec{
						When: tt.when, Prompt: "Review {{ .inputs.release }}",
						Decisions: []dsl.ReviewDecision{
							dsl.ReviewDecisionApprove, dsl.ReviewDecisionEdit,
							dsl.ReviewDecisionReject, dsl.ReviewDecisionRespond,
						},
					},
				}}},
			}
			resolved := compileCoordinatorControlDefinition(t, definition)
			loopRun := controlLoopRun("looprun-review-"+strings.ReplaceAll(tt.name, " ", "-"), map[string]any{
				"release": "v2.4.1",
			})
			coordinatorRun := controlCoordinatorRun(loopRun, 1)
			runner := newCoordinatorRunnerForControlTest(
				t, loopRun, &coordinatorRun, nil,
				coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {{
					Generation: 1, NodeID: "publish", Status: generationOutputPending, Attempt: 1,
				}}}}, resolved,
			)
			runner.now = func() time.Time { return now }

			plan, err := runner.Run(t.Context(), coordinatorRun.ID)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if tt.wantParked {
				payload := coordinatorSnapshotPayloadForTest(t, plan)
				if len(plan.NodeExecutions) != 0 || !plan.Yield || len(payload.Requests) != 1 ||
					payload.Outputs[0].Status != generationOutputWaiting || payload.Outputs[0].FirstScheduledAt != nil {
					t.Fatalf("review plan = %#v payload = %#v, want parked pre-enqueue", plan, payload)
				}
				request := payload.Requests[0]
				if request.Kind != RequestKindReview || request.Prompt != "Review v2.4.1" ||
					!strings.Contains(string(request.Proposed), `"template":"v2.4.1"`) ||
					len(request.EditSchema) == 0 || len(request.RespondSchema) == 0 {
					t.Fatalf("review request = %#v, want frozen proposal and decision schemas", request)
				}
				return
			}
			if len(plan.NodeExecutions) != 1 || plan.PostReserveSnapshot == nil {
				t.Fatalf("bypass plan = %#v, want one action run", plan)
			}
			post := coordinatorPostReservePayloadForTest(t, plan)
			if len(post.Outputs) != 1 || post.Outputs[0].OutputRef != reviewBypassedOutputRef ||
				post.Outputs[0].FirstScheduledAt == nil || !post.Outputs[0].FirstScheduledAt.Equal(now) {
				t.Fatalf("bypass output = %#v, want normal scheduling clock", post.Outputs)
			}
		})
	}
}

func TestCoordinatorRunnerShouldParkGateApprovalWait(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.August, 4, 16, 0, 0, 0, time.UTC)
	gateNode := dsl.Node{
		ID: "approval", Class: dsl.NodeClassControl, Kind: string(dsl.ControlGate),
		Criteria:      []dsl.GateCriterion{testRouteCriterion()},
		VerdictPolicy: dsl.VerdictPolicyFixedPasses,
		Expires:       &dsl.WaitExpiry{After: "15m", Route: "timed_out"},
	}
	gateNode.Normalize()
	gateNode.OnPause = []dsl.EffectSpec{{Emit: &dsl.EmitSpec{Kind: "approval_requested"}}}
	definition := dsl.Definition{Graph: dsl.Graph{
		Nodes: []dsl.Node{
			gateNode,
			{
				ID: "choose", Class: dsl.NodeClassControl, Kind: string(dsl.ControlAsk),
				Params: dsl.NodeParams{
					"prompt": "Approve this rollout?",
					"expect": map[string]any{"decision": "string"},
				},
			},
			lifecycleNode("normal"),
			lifecycleNode("timed_out"),
		},
		Edges: []dsl.Edge{{From: "approval", To: "normal"}, {From: "approval", To: "timed_out"}},
	}}
	loopRun := controlLoopRun("looprun-gate-approval-wait", nil)
	coordinatorRun := controlCoordinatorRun(loopRun, 1)
	runner := newCoordinatorRunnerForTestWithDefinition(
		t,
		loopRun,
		&coordinatorRun,
		nil,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
			{Generation: 1, NodeID: "approval", Status: generationOutputPending, Attempt: 1},
			{Generation: 1, NodeID: "choose", Status: generationOutputPending, Attempt: 1},
			{Generation: 1, NodeID: "normal", Status: generationOutputPending, Attempt: 1},
			{Generation: 1, NodeID: "timed_out", Status: generationOutputPending, Attempt: 1},
		}}},
		definition,
		WithCoordinatorGateEvaluator(gateEvaluatorFunc(
			func(context.Context, gate.Gate, gate.GateInput) (gate.Verdict, error) {
				return gate.Verdict{
					Outcome: gate.VerdictOutcomeAwaitingApproval,
					Criteria: []gate.CriterionResult{{
						ID: "operator", Type: dsl.CriterionHuman,
						Outcome: gate.VerdictOutcomeAwaitingApproval,
					}},
					Route: gate.RouteDecision{
						Placement: gate.PlacementInBody, Action: gate.RouteEscalate,
						TerminalStatus: string(StatusNeedsApproval), ReasonCode: "human_pending",
					},
				}, nil
			},
		)),
	)
	runner.now = func() time.Time { return now }

	plan, err := runner.Run(t.Context(), coordinatorRun.ID)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	payload := coordinatorSnapshotPayloadForTest(t, plan)
	outputs := outputsByNodeAndItemForTest(payload.Outputs)
	if plan.Terminal == nil || plan.Terminal.Status != string(StatusNeedsApproval) ||
		outputs["approval/0"].Status != generationOutputSucceeded || outputs["approval/0"].Epoch != 1 {
		t.Fatalf("approval plan = %#v outputs = %#v", plan, outputs)
	}
	var approvalWait *NodeWaitIntent
	for index := range payload.Waits {
		if payload.Waits[index].Kind == "approval_escalation" {
			approvalWait = &payload.Waits[index]
			break
		}
	}
	if approvalWait == nil || approvalWait.IssuedEpoch != 1 || approvalWait.NextEscalationAt == nil ||
		!approvalWait.NextEscalationAt.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("approval waits = %#v, want durable expiring approval", payload.Waits)
	}
	var waitEvent *GenerationLifecycleEventIntent
	for index := range payload.Events {
		if payload.Events[index].Kind == GenerationLifecycleEventNodeWaitStarted {
			waitEvent = &payload.Events[index]
			break
		}
	}
	if waitEvent == nil || len(waitEvent.Effects) != 1 || waitEvent.Effects[0].Trigger != EffectTriggerOnPause {
		t.Fatalf("approval wait events = %#v, want one on_pause delivery", payload.Events)
	}
	if outputs["choose/0"].Status != generationOutputWaiting || len(payload.Requests) != 1 ||
		payload.Requests[0].NodeID != "choose" {
		t.Fatalf(
			"approval sibling request = output:%#v requests:%#v, want one parked ask",
			outputs["choose/0"],
			payload.Requests,
		)
	}
}

func TestCoordinatorWaitExpiryRouteShouldSkipNormalPath(t *testing.T) {
	t.Parallel()

	graph := dsl.Graph{
		Nodes: []dsl.Node{
			{ID: "wait_for_ack", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait)},
			{ID: "normal", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform)},
			{ID: "timeout", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform)},
		},
		Edges: []dsl.Edge{{From: "wait_for_ack", To: "normal"}, {From: "wait_for_ack", To: "timeout"}},
	}
	outputs := []GenerationOutput{
		{Generation: 1, NodeID: "wait_for_ack", Status: generationOutputSucceeded,
			OutputRef: WaitExpiryRouteOutputRef("timeout"), Epoch: 2},
		{Generation: 1, NodeID: "normal", Status: generationOutputPending},
		{Generation: 1, NodeID: "timeout", Status: generationOutputPending},
	}
	applyWaitExpiryRoutes(graph, newControlTopology(graph), &outputs)
	mapped := outputsByNodeAndItemForTest(outputs)
	if mapped["normal/0"].Status != generationOutputSucceeded ||
		mapped["normal/0"].OutputRef != branchSkippedOutputRef ||
		mapped["timeout/0"].Status != generationOutputPending {
		t.Fatalf("expiry route outputs = %#v, want normal skipped and timeout pending", mapped)
	}

	reviewGraph := dsl.Graph{
		Nodes: []dsl.Node{
			{ID: "draft", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform), Review: &dsl.ReviewSpec{}},
			{ID: "publish", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform)},
			{ID: "timed_out", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform)},
		},
		Edges: []dsl.Edge{{From: "draft", To: "publish"}, {From: "draft", To: "timed_out"}},
	}
	reviewOutputs := []GenerationOutput{
		{Generation: 1, NodeID: "draft", Status: generationOutputSucceeded,
			OutputRef: WaitExpiryRouteOutputRef("timed_out"), Epoch: 2},
		{Generation: 1, NodeID: "publish", Status: generationOutputPending},
		{Generation: 1, NodeID: "timed_out", Status: generationOutputPending},
	}
	applyWaitExpiryRoutes(reviewGraph, newControlTopology(reviewGraph), &reviewOutputs)
	reviewMapped := outputsByNodeAndItemForTest(reviewOutputs)
	if reviewMapped["publish/0"].Status != generationOutputSucceeded ||
		reviewMapped["publish/0"].OutputRef != branchSkippedOutputRef ||
		reviewMapped["timed_out/0"].Status != generationOutputPending {
		t.Fatalf("review expiry route outputs = %#v, want publish skipped and timed_out pending", reviewMapped)
	}
}

// Invariant: an authored value that ends the plan leaves a coordinator failure that names its node.
func TestCoordinatorRunnerShouldNameTheNodeOfAnInvalidValue(t *testing.T) {
	t.Parallel()

	definition := fanOutControlDefinition(1, 1, 1)
	definition.Inputs = map[string]dsl.Input{"deadline": {Type: dsl.InputTypeString}}
	definition.Graph = dsl.Graph{Nodes: []dsl.Node{{
		ID: "hold", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait),
		Params: dsl.NodeParams{"until": "{{ .inputs.deadline }}"},
	}}}
	loopRun := controlLoopRun("looprun-invalid-until", map[string]any{"deadline": "tomorrow"})
	coordinatorRun := controlCoordinatorRun(loopRun, 1)
	runner := newCoordinatorRunnerForControlTest(
		t, loopRun, &coordinatorRun, nil,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
			{Generation: 1, NodeID: "hold", Status: generationOutputPending, Attempt: 1},
		}}},
		compileCoordinatorControlDefinition(t, definition),
	)

	_, err := runner.Run(t.Context(), coordinatorRun.ID)
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Run() error = %v, want ErrValidation", err)
	}
	details, ok := execution.CoordinatorFailureFromFailure(execution.SafeCoordinatorFailure(err))
	if !ok || !strings.Contains(details.Cause, `"hold"`) || !strings.Contains(details.Cause, "RFC3339") {
		t.Fatalf("coordinator failure = %#v, want the node and the reason", details)
	}
}

func TestCoordinatorRunnerShouldDriveFanOutAndCollectControls(t *testing.T) {
	t.Run("Should materialize chunks and hold collect until all branch items are terminal", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, fanOutControlDefinition(2, 1, 2))
		loopRun := controlLoopRun("looprun-fanout-barrier", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{
					Generation:  1,
					NodeID:      "load",
					Status:      generationOutputEnqueued,
					OutputRef:   `{"items":[{"id":"A"},{"id":"B"},{"id":"C"}]}`,
					ExecutionID: loadRun.ID,
				},
				{Generation: 1, NodeID: "fan", Status: generationOutputPending},
				{Generation: 1, NodeID: "collect", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal != nil {
			t.Fatalf("Terminal = %#v, want nil while first chunk is queued", plan.Terminal)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("node runs = %d, want %d", got, want)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "work", 0); got != want {
			t.Fatalf("queued task = %q, want %q", got, want)
		}
		assertCoordinatorPlanContainsTaskForControlTest(
			t,
			plan,
			coordinatorNodeCellID(loopRun.ID, 1, "work", 0),
		)
		var metadata map[string]any
		if err := json.Unmarshal(plan.NodeExecutions[0].Metadata, &metadata); err != nil {
			t.Fatalf("unmarshal node metadata: %v", err)
		}
		if got, want := int(metadata["index"].(float64)), 0; got != want {
			t.Fatalf("metadata.index = %d, want %d", got, want)
		}
		item, ok := metadata["item"].([]any)
		if !ok || len(item) != 2 {
			t.Fatalf("metadata.item = %#v, want first two-item chunk", metadata["item"])
		}
		post := outputsByNodeAndItemForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := post["fan/0"].Status, generationOutputSucceeded; got != want {
			t.Fatalf("fan status = %q, want %q", got, want)
		}
		if got, want := post["work/0"].Status, generationOutputEnqueued; got != want {
			t.Fatalf("work[0] status = %q, want %q", got, want)
		}
		if _, materialized := post["work/2"]; materialized {
			t.Fatal("work[2] materialized before the max_parallel slot opened")
		}
		if got, want := post["collect/0"].Status, generationOutputPending; got != want {
			t.Fatalf("collect status = %q, want %q", got, want)
		}

		nextCoordinatorRun := controlCoordinatorRun(loopRun, 1)
		nextCoordinatorRun.ID = "run-coordinator-fanout-barrier-next"
		workZeroRun := controlWorkerRun(loopRun, "work", 0, execution.StatusCompleted)
		secondRunner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&nextCoordinatorRun,
			map[string]execution.Execution{
				nextCoordinatorRun.ID: nextCoordinatorRun,
				loadRun.ID:            loadRun,
				workZeroRun.ID:        workZeroRun,
			},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{
				1: postReserveOutputsForTest(post, workZeroRun.ID),
			}},
			resolved,
		)

		secondPlan, err := secondRunner.Run(t.Context(), nextCoordinatorRun.ID)
		if err != nil {
			t.Fatalf("second Run() error = %v", err)
		}
		if got, want := len(secondPlan.NodeExecutions), 1; got != want {
			t.Fatalf("second node runs = %d, want %d", got, want)
		}
		if got, want := enqueueSpecCellID(secondPlan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "work", 2); got != want {
			t.Fatalf("second queued task = %q, want %q", got, want)
		}
		assertCoordinatorPlanContainsTaskForControlTest(
			t,
			secondPlan,
			coordinatorNodeCellID(loopRun.ID, 1, "work", 2),
		)
	})

	t.Run("Should filter each element before batching and enforcing max fan out", func(t *testing.T) {
		t.Parallel()

		definition := fanOutControlDefinition(2, 1, 1)
		fanOut := &definition.Graph.Nodes[1]
		fanOut.BindAs = "candidate"
		fanOut.IndexAs = "source_index"
		fanOut.Filter = `candidate.enabled && source_index == 2`
		resolved := compileCoordinatorControlDefinition(t, definition)
		loopRun := controlLoopRun("looprun-filtered-fanout", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{
					Generation: 1,
					NodeID:     "load",
					Status:     generationOutputEnqueued,
					OutputRef: `{"items":[
						{"id":"A","enabled":true},
						{"id":"B","enabled":true},
						{"id":"C","enabled":true}
					]}`,
					ExecutionID: loadRun.ID,
				},
				{Generation: 1, NodeID: "fan", Status: generationOutputPending},
				{Generation: 1, NodeID: "collect", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal != nil {
			t.Fatalf("Terminal = %#v, want filtered collection within max_fan_out", plan.Terminal)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("node runs = %d, want %d filtered batch", got, want)
		}
		var metadata map[string]any
		if err := json.Unmarshal(plan.NodeExecutions[0].Metadata, &metadata); err != nil {
			t.Fatalf("json.Unmarshal(node metadata) error = %v", err)
		}
		items, ok := metadata["item"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("metadata.item = %#v, want one filtered candidate", metadata["item"])
		}
		candidate, candidateOK := items[0].(map[string]any)
		if !candidateOK || candidate["id"] != "C" {
			t.Fatalf("filtered batch = %#v, want only item C", items)
		}
		if got, want := metadata["index"], float64(2); got != want {
			t.Fatalf("metadata.index = %#v, want original source index %#v", got, want)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "work", 2); got != want {
			t.Fatalf("node run task = %q, want source-index task %q", got, want)
		}
	})

	for _, testCase := range []struct {
		name  string
		items string
	}{
		{name: "null", items: `null`},
		{name: "text", items: `"none"`},
	} {
		t.Run("Should settle the node when the fan-out collection is "+testCase.name, func(t *testing.T) {
			t.Parallel()

			resolved := compileCoordinatorControlDefinition(t, fanOutControlDefinition(1, 1, 2))
			loopRun := controlLoopRun("looprun-fanout-"+testCase.name, map[string]any{})
			coordinatorRun := controlCoordinatorRun(loopRun, 1)
			loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
			runner := newCoordinatorRunnerForControlTest(
				t,
				loopRun,
				&coordinatorRun,
				map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
				coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
					{Generation: 1, NodeID: "load", Status: generationOutputEnqueued,
						OutputRef: `{"items":` + testCase.items + `}`, ExecutionID: loadRun.ID},
					{Generation: 1, NodeID: "fan", Status: generationOutputPending},
					{Generation: 1, NodeID: "collect", Status: generationOutputPending},
				}}},
				resolved,
			)

			plan, err := runner.Run(t.Context(), coordinatorRun.ID)
			if err != nil {
				t.Fatalf("Run() error = %v, want a settled fan-out node", err)
			}
			fan := outputsByNodeAndItemForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)["fan/0"]
			if fan.Status != generationOutputFailed ||
				!strings.Contains(fan.OutputRef, string(ReasonCodeActionMaterializationFailed)) ||
				!strings.Contains(fan.OutputRef, "nodes.fan.collection") {
				t.Fatalf("fan output = %#v, want a failure that names nodes.fan.collection", fan)
			}
		})
	}

	t.Run("Should materialize eight lanes for a five-hundred-lane collection", func(t *testing.T) {
		t.Parallel()

		items := make([]map[string]any, 500)
		for index := range items {
			items[index] = map[string]any{"id": index}
		}
		producerPayload, err := json.Marshal(map[string]any{"items": items})
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		resolved := compileCoordinatorControlDefinition(t, fanOutControlDefinition(1, 8, 500))
		loopRun := controlLoopRun("looprun-wide-window", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t, loopRun, &coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputEnqueued,
					OutputRef: string(producerPayload), ExecutionID: loadRun.ID},
				{Generation: 1, NodeID: "fan", Status: generationOutputPending},
				{Generation: 1, NodeID: "collect", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := len(plan.NodeExecutions), 8; got != want {
			t.Fatalf("node runs = %d, want max_parallel %d", got, want)
		}
		payload := coordinatorPostReservePayloadForTest(t, plan)
		materialized := 0
		for _, output := range payload.Outputs {
			if output.NodeID == "work" {
				materialized++
			}
		}
		if materialized != 8 {
			t.Fatalf("materialized lanes = %d, want 8", materialized)
		}
		progress := fanOutProgressValue(newControlTopology(resolved.Definition.Graph), payload.Outputs, "fan")
		if progress["total"] != int64(500) || progress["running"] != int64(8) ||
			progress["pending"] != int64(492) {
			t.Fatalf("wide progress = %#v", progress)
		}
	})

	t.Run(
		"Should resolve externalized producer and fan-out payloads without replacing stored refs",
		func(t *testing.T) {
			t.Parallel()

			largeBody := strings.Repeat("x", LoopOutputInlineLimitBytes+1)
			producerPayload, err := json.Marshal(map[string]any{
				"items": []any{map[string]any{"id": "A", "body": largeBody}},
			})
			if err != nil {
				t.Fatalf("json.Marshal(producer payload) error = %v", err)
			}
			producerRef := OutputRefForPayload(producerPayload)
			resolved := compileCoordinatorControlDefinition(t, fanOutControlDefinition(1, 1, 2))
			loopRun := controlLoopRun("looprun-externalized-fanout", map[string]any{})
			coordinatorRun := controlCoordinatorRun(loopRun, 1)
			loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
			payloadKey := GenerationOutputPayloadKey{
				WorkspaceID: loopRun.WorkspaceID,
				RunID:       loopRun.ID,
				Generation:  1,
				NodeID:      "load",
				OutputRef:   producerRef,
			}
			outputStore := coordinatorRunnerOutputs{
				outputs: map[int][]GenerationOutput{1: {
					{Generation: 1, NodeID: "load", Status: generationOutputEnqueued,
						OutputRef: producerRef, ExecutionID: loadRun.ID},
					{Generation: 1, NodeID: "fan", Status: generationOutputPending},
					{Generation: 1, NodeID: "collect", Status: generationOutputPending},
				}},
				payloads:     map[GenerationOutputPayloadKey]json.RawMessage{payloadKey: producerPayload},
				payloadCalls: map[GenerationOutputPayloadKey]int{},
			}
			runner := newCoordinatorRunnerForControlTest(
				t,
				loopRun,
				&coordinatorRun,
				map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
				outputStore,
				resolved,
			)

			plan, err := runner.Run(t.Context(), coordinatorRun.ID)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if got, want := outputStore.payloadCalls[payloadKey], 1; got != want {
				t.Fatalf("payload lookups = %d, want %d", got, want)
			}
			if got, want := len(plan.NodeExecutions), 1; got != want {
				t.Fatalf("node runs = %d, want %d", got, want)
			}
			var metadata map[string]any
			if err := json.Unmarshal(plan.NodeExecutions[0].Metadata, &metadata); err != nil {
				t.Fatalf("json.Unmarshal(node metadata) error = %v", err)
			}
			item, ok := metadata["item"].(map[string]any)
			if !ok || item["body"] != largeBody {
				t.Fatalf("metadata.item = %#v, want externalized producer item", metadata["item"])
			}
			payload := coordinatorPostReservePayloadForTest(t, plan)
			outputs := outputsByNodeAndItemForTest(payload.Outputs)
			if got := outputs["load/0"].OutputRef; got != producerRef {
				t.Fatalf("load output_ref = %q, want stored ref %q", got, producerRef)
			}
			fanRef := outputs["fan/0"].OutputRef
			if !OutputRefLooksContentAddressed(fanRef) || fanRef == producerRef {
				t.Fatalf("fan output_ref = %q, want distinct content-addressed materialization", fanRef)
			}
			if got, want := len(payload.OutputBlobs), 1; got != want {
				t.Fatalf("output blobs = %d, want %d fan-out materialization", got, want)
			}
			if payload.OutputBlobs[0].OutputRef != fanRef {
				t.Fatalf("materialization blob ref = %q, want %q", payload.OutputBlobs[0].OutputRef, fanRef)
			}
		},
	)

	t.Run("Should fail loudly when an externalized producer payload is missing", func(t *testing.T) {
		t.Parallel()

		producerRef := OutputRefForPayload(json.RawMessage(`{"items":[{"id":"A"}]}`))
		resolved := compileCoordinatorControlDefinition(t, fanOutControlDefinition(1, 1, 2))
		loopRun := controlLoopRun("looprun-missing-fanout-payload", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputEnqueued,
					OutputRef: producerRef, ExecutionID: loadRun.ID},
				{Generation: 1, NodeID: "fan", Status: generationOutputPending},
				{Generation: 1, NodeID: "collect", Status: generationOutputPending},
			}}},
			resolved,
		)

		_, err := runner.Run(t.Context(), coordinatorRun.ID)
		if !errors.Is(err, ErrOutputRefNotFound) {
			t.Fatalf("Run() error = %v, want %v", err, ErrOutputRefNotFound)
		}
	})

	t.Run("Should inspect an externalized result contract before declaring success", func(t *testing.T) {
		t.Parallel()

		failurePayload, err := json.Marshal(map[string]any{
			"error": "declared failure",
			"body":  strings.Repeat("x", LoopOutputInlineLimitBytes+1),
		})
		if err != nil {
			t.Fatalf("json.Marshal(failure payload) error = %v", err)
		}
		failureRef := OutputRefForPayload(failurePayload)
		resolved := compileCoordinatorControlDefinition(t, fanOutControlDefinition(1, 1, 2))
		loopRun := controlLoopRun("looprun-externalized-result-contract", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		payloadKey := GenerationOutputPayloadKey{
			WorkspaceID: loopRun.WorkspaceID,
			RunID:       loopRun.ID,
			Generation:  1,
			NodeID:      "load",
			OutputRef:   failureRef,
		}
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{
				outputs: map[int][]GenerationOutput{1: {
					{Generation: 1, NodeID: "load", Status: generationOutputEnqueued,
						OutputRef: failureRef, ExecutionID: loadRun.ID},
					{Generation: 1, NodeID: "fan", Status: generationOutputPending},
					{Generation: 1, NodeID: "collect", Status: generationOutputPending},
				}},
				payloads: map[GenerationOutputPayloadKey]json.RawMessage{payloadKey: failurePayload},
			},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		outputs := outputsByNodeAndItemForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		load := outputs["load/0"]
		if load.Status != generationOutputFailed {
			t.Fatalf("load status = %q, want %q", load.Status, generationOutputFailed)
		}
		if OutputRefLooksContentAddressed(load.OutputRef) || !strings.Contains(load.OutputRef, "declared failure") {
			t.Fatalf("load output_ref = %q, want classified inline failure", load.OutputRef)
		}
	})
}

func TestCoordinatorRunnerShouldExhaustFanOutOverflow(t *testing.T) {
	t.Run("Should exhaust when materialized branches exceed max fan-out", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, fanOutControlDefinition(1, 2, 2))
		loopRun := controlLoopRun("looprun-fanout-overflow", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{
					Generation:  1,
					NodeID:      "load",
					Status:      generationOutputEnqueued,
					OutputRef:   `{"items":[{"id":"A"},{"id":"B"},{"id":"C"}]}`,
					ExecutionID: loadRun.ID,
				},
				{Generation: 1, NodeID: "fan", Status: generationOutputPending},
				{Generation: 1, NodeID: "collect", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal == nil {
			t.Fatal("Terminal = nil, want exhausted terminal")
		}
		if got, want := plan.Terminal.Status, string(StatusExhausted); got != want {
			t.Fatalf("terminal status = %q, want %q", got, want)
		}
		if got, want := plan.Terminal.ReasonCode, "fan_out_bound_exceeded"; got != want {
			t.Fatalf("reason = %q, want %q", got, want)
		}
		if got, want := len(plan.NodeExecutions), 0; got != want {
			t.Fatalf("node runs = %d, want %d", got, want)
		}
		outputs := outputsByNodeAndItemForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		if got, want := outputs["fan/0"].Status, generationOutputPending; got != want {
			t.Fatalf("fan output status = %q, want %q", got, want)
		}
	})
}

func TestCoordinatorRunnerShouldRouteBranchCondition(t *testing.T) {
	t.Run("Should route true branch and skip false branch with compiled CEL", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, branchControlDefinition())
		for _, tc := range []struct {
			name         string
			autoPush     bool
			wantNodeRuns int
			wantTerminal bool
			wantPush     string
		}{
			{name: "true edge", autoPush: true, wantNodeRuns: 1, wantPush: generationOutputEnqueued},
			{name: "false edge", autoPush: false, wantTerminal: true, wantPush: generationOutputSucceeded},
		} {
			t.Run("Should route "+tc.name, func(t *testing.T) {
				t.Parallel()

				loopRun := controlLoopRun("looprun-branch-"+tc.name, map[string]any{"route_enabled": tc.autoPush})
				coordinatorRun := controlCoordinatorRun(loopRun, 1)
				loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
				runner := newCoordinatorRunnerForControlTest(
					t,
					loopRun,
					&coordinatorRun,
					map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
					coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
						{
							Generation:  1,
							NodeID:      "load",
							Status:      generationOutputEnqueued,
							ExecutionID: loadRun.ID,
						},
						{Generation: 1, NodeID: "should_route", Status: generationOutputPending},
						{Generation: 1, NodeID: "push", Status: generationOutputPending},
					}}},
					resolved,
				)

				plan, err := runner.Run(t.Context(), coordinatorRun.ID)
				if err != nil {
					t.Fatalf("Run() error = %v", err)
				}
				if got := len(plan.NodeExecutions); got != tc.wantNodeRuns {
					t.Fatalf("node runs = %d, want %d", got, tc.wantNodeRuns)
				}
				if tc.wantTerminal && plan.Terminal == nil {
					t.Fatal("Terminal = nil, want done terminal")
				}
				payload := coordinatorSnapshotPayloadForTest(t, plan)
				if plan.PostReserveSnapshot != nil {
					payload = coordinatorPostReservePayloadForTest(t, plan)
				}
				outputs := outputsByNodeAndItemForTest(payload.Outputs)
				if got := outputs["push/0"].Status; got != tc.wantPush {
					t.Fatalf("push status = %q, want %q", got, tc.wantPush)
				}
			})
		}
	})

	t.Run("Should require both conditions before enqueuing a guarded action", func(t *testing.T) {
		t.Parallel()

		def := branchControlDefinition()
		def.Inputs["approval_ok"] = dsl.Input{Type: dsl.InputTypeBoolean}
		def.Graph.Nodes[1].Condition = "inputs.route_enabled && inputs.approval_ok"
		resolved := compileCoordinatorControlDefinition(t, def)
		for _, tc := range []struct {
			name       string
			route      bool
			approval   bool
			wantQueued bool
		}{
			{name: "Should skip when neither condition holds"},
			{name: "Should skip when only the route condition holds", route: true},
			{name: "Should skip when only the approval condition holds", approval: true},
			{name: "Should enqueue when both conditions hold", route: true, approval: true, wantQueued: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				loopRun := controlLoopRun("looprun-guarded-branch", map[string]any{
					"route_enabled": tc.route,
					"approval_ok":   tc.approval,
				})
				coordinatorRun := controlCoordinatorRun(loopRun, 1)
				loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
				runner := newCoordinatorRunnerForControlTest(
					t, loopRun, &coordinatorRun,
					map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
					coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
						{Generation: 1, NodeID: "load", Status: generationOutputEnqueued, ExecutionID: loadRun.ID},
						{Generation: 1, NodeID: "should_route", Status: generationOutputPending},
						{Generation: 1, NodeID: "push", Status: generationOutputPending},
					}}},
					resolved,
				)
				plan, err := runner.Run(t.Context(), coordinatorRun.ID)
				if err != nil {
					t.Fatalf("Run() error = %v", err)
				}
				if tc.wantQueued {
					if len(plan.NodeExecutions) != 1 || enqueueSpecCellID(plan.NodeExecutions[0]) !=
						coordinatorNodeCellID(loopRun.ID, 1, "push", 0) {
						t.Fatalf("node runs = %#v, want guarded action", plan.NodeExecutions)
					}
					return
				}
				if len(plan.NodeExecutions) != 0 {
					t.Fatalf("node runs = %#v, want no guarded action", plan.NodeExecutions)
				}
				outputs := outputsByNodeAndItemForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
				if got := outputs["push/0"].OutputRef; got != branchSkippedOutputRef {
					t.Fatalf("guarded action output_ref = %q, want branch_skipped", got)
				}
			})
		}
	})

	t.Run("Should not skip a branch descendant that still has a live independent dependency", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, branchJoinControlDefinition())
		loopRun := controlLoopRun("looprun-branch-join", map[string]any{"route_enabled": false})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		independentRun := controlWorkerRun(loopRun, "independent", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{
				coordinatorRun.ID: coordinatorRun,
				loadRun.ID:        loadRun,
				independentRun.ID: independentRun,
			},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputEnqueued, ExecutionID: loadRun.ID},
				{
					Generation: 1, NodeID: "independent", Status: generationOutputEnqueued,
					ExecutionID: independentRun.ID,
				},
				{Generation: 1, NodeID: "should_route", Status: generationOutputPending},
				{Generation: 1, NodeID: "join", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("node runs = %d, want %d", got, want)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "join", 0); got != want {
			t.Fatalf("queued task = %q, want %q", got, want)
		}
		post := outputsByNodeAndItemForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := post["join/0"].OutputRef, ""; got != want {
			t.Fatalf("join output_ref = %q, want not skipped", got)
		}
	})

	t.Run("Should skip every node in a multi-hop false branch tail", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, branchTailControlDefinition())
		loopRun := controlLoopRun("looprun-branch-tail", map[string]any{"route_enabled": false})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputEnqueued, ExecutionID: loadRun.ID},
				{Generation: 1, NodeID: "should_route", Status: generationOutputPending},
				{Generation: 1, NodeID: "first", Status: generationOutputPending},
				{Generation: 1, NodeID: "second", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(plan.NodeExecutions) != 0 {
			t.Fatalf("node runs = %d, want no false-tail enqueue", len(plan.NodeExecutions))
		}
		if plan.Terminal == nil {
			t.Fatal("Terminal = nil, want done terminal")
		}
		outputs := outputsByNodeAndItemForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		for _, key := range []string{"first/0", "second/0"} {
			if got, want := outputs[key].OutputRef, branchSkippedOutputRef; got != want {
				t.Fatalf("%s output_ref = %q, want %q", key, got, want)
			}
		}
	})

	t.Run("Should settle a fan-out collect when a false branch bypasses the fan-out", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, branchFanOutControlDefinition())
		loopRun := controlLoopRun("looprun-branch-fanout", map[string]any{"has_issues": false})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputEnqueued, ExecutionID: loadRun.ID},
				{Generation: 1, NodeID: "should_fix", Status: generationOutputPending},
				{Generation: 1, NodeID: "fan", Status: generationOutputPending},
				{Generation: 1, NodeID: "collect", Status: generationOutputPending},
				{Generation: 1, NodeID: "finalize", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(plan.NodeExecutions) != 0 {
			t.Fatalf("node runs = %d, want no false-branch enqueue", len(plan.NodeExecutions))
		}
		payload := coordinatorSnapshotPayloadForTest(t, plan)
		if plan.Terminal == nil || plan.Terminal.Status != string(StatusDone) {
			t.Fatalf("Terminal = %#v, want done; outputs=%#v", plan.Terminal, payload.Outputs)
		}
		outputs := outputsByNodeAndItemForTest(payload.Outputs)
		for _, key := range []string{"fan/0", "work/0", "collect/0", "finalize/0"} {
			output := outputs[key]
			if got, want := output.OutputRef, branchSkippedOutputRef; got != want {
				t.Fatalf("%s output_ref = %q, want %q", key, got, want)
			}
			if got, want := output.Generation, 1; got != want {
				t.Fatalf("%s generation = %d, want %d", key, got, want)
			}
		}
	})

	t.Run("Should skip an unequal-length false branch diamond to a join", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, branchUnequalDiamondControlDefinition())
		loopRun := controlLoopRun("looprun-branch-diamond", map[string]any{"route_enabled": false})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputEnqueued, ExecutionID: loadRun.ID},
				{Generation: 1, NodeID: "should_route", Status: generationOutputPending},
				{Generation: 1, NodeID: "short", Status: generationOutputPending},
				{Generation: 1, NodeID: "long_first", Status: generationOutputPending},
				{Generation: 1, NodeID: "long_second", Status: generationOutputPending},
				{Generation: 1, NodeID: "join", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(plan.NodeExecutions) != 0 {
			t.Fatalf("node runs = %d, want no false-diamond enqueue", len(plan.NodeExecutions))
		}
		if plan.Terminal == nil {
			t.Fatal("Terminal = nil, want done terminal")
		}
		outputs := outputsByNodeAndItemForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		for _, key := range []string{"short/0", "long_first/0", "long_second/0", "join/0"} {
			if got, want := outputs[key].OutputRef, branchSkippedOutputRef; got != want {
				t.Fatalf("%s output_ref = %q, want %q", key, got, want)
			}
		}
	})
}

// Invariant: route selection settles every unselected path before any later
// coordinator-owned node from the same planning pass can be evaluated.
func TestCoordinatorRunnerShouldNotEvaluateUnselectedRouteGate(t *testing.T) {
	t.Run("Should not evaluate an unselected route gate", func(t *testing.T) {
		t.Parallel()

		definition := dsl.Definition{Graph: dsl.Graph{
			Nodes: []dsl.Node{
				lifecycleNode("a_input"),
				{
					ID: "b_route", Class: dsl.NodeClassControl, Kind: string(dsl.ControlRoute),
					Routes:  []dsl.RouteSpec{{When: "true", To: "c_verify"}},
					Default: "z_reject",
				},
				testRouteGateNode("c_verify"),
				lifecycleNode("d_accept"),
				testRouteGateNode("z_reject"),
			},
			Edges: []dsl.Edge{
				{From: "a_input", To: "b_route"},
				{From: "b_route", To: "c_verify"},
				{From: "b_route", To: "z_reject"},
				{From: "c_verify", To: "d_accept"},
			},
		}}
		loopRun := controlLoopRun("looprun-exclusive-route-gate", nil)
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		evaluated := make([]string, 0, 1)
		runner := newCoordinatorRunnerForTestWithDefinition(
			t,
			loopRun,
			&coordinatorRun,
			nil,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "a_input", Status: generationOutputSucceeded, Attempt: 1},
				{Generation: 1, NodeID: "b_route", Status: generationOutputPending, Attempt: 1},
				{Generation: 1, NodeID: "c_verify", Status: generationOutputPending, Attempt: 1},
				{Generation: 1, NodeID: "d_accept", Status: generationOutputPending, Attempt: 1},
				{Generation: 1, NodeID: "z_reject", Status: generationOutputPending, Attempt: 1},
			}}},
			definition,
			WithCoordinatorGateEvaluator(gateEvaluatorFunc(
				func(_ context.Context, runtimeGate gate.Gate, _ gate.GateInput) (gate.Verdict, error) {
					evaluated = append(evaluated, runtimeGate.ID)
					if runtimeGate.ID == "z_reject" {
						return testRouteVerdict(gate.RouteHalt), nil
					}
					return gate.Verdict{
						Outcome: gate.VerdictOutcomeApproved,
						Criteria: []gate.CriterionResult{{
							ID: "check", Type: dsl.CriterionCommand,
							Outcome: gate.VerdictOutcomeApproved, Passed: true,
						}},
						Route: gate.RouteDecision{Placement: gate.PlacementInBody, Action: gate.RouteContinue},
					}, nil
				},
			)),
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal != nil {
			t.Fatalf("Terminal = %#v, want selected path to remain live", plan.Terminal)
		}
		if got, want := strings.Join(evaluated, ","), "c_verify"; got != want {
			t.Fatalf("evaluated gates = %q, want %q", got, want)
		}
		if len(plan.NodeExecutions) != 1 ||
			enqueueSpecCellID(plan.NodeExecutions[0]) != coordinatorNodeCellID(loopRun.ID, 1, "d_accept", 0) {
			t.Fatalf("node runs = %#v, want only selected-path accept action", plan.NodeExecutions)
		}
		outputs := outputsByNodeAndItemForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := outputs["z_reject/0"].OutputRef, routeNotTakenOutputRef("b_route"); got != want {
			t.Fatalf("unselected gate output_ref = %q, want %q", got, want)
		}
	})
}

// Invariant: a gate route that is not taken skips a downstream fan-out path even when that
// path's body never materializes, so a collect and the join it feeds still settle.
func TestCoordinatorRunnerShouldSettleJoinBehindUntakenGateRoute(t *testing.T) {
	for _, tc := range []struct {
		name        string
		withCollect bool
	}{
		{name: "Should finish done when the untaken route feeds a fan-out collect into a join", withCollect: true},
		{name: "Should finish done for the same graph without the upstream collect", withCollect: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			terminal, outputs := driveCoordinatorControlGraphForTest(
				t, untakenRouteJoinDefinitionForTest(t, tc.withCollect))
			if terminal.Status != string(StatusDone) || terminal.Cause != string(TransitionCauseContract) {
				t.Fatalf("terminal = %#v, want done/contract", terminal)
			}
			for _, key := range []string{"collect_reviews/0", "final_gate/0", "stop_phase_workers_blocked/0"} {
				if got := outputs[key]; got.Status != generationOutputSucceeded ||
					!isRouteNotTakenOutputRef(got.OutputRef) {
					t.Fatalf("%s = %#v, want route-not-taken skip", key, got)
				}
			}
			if got := outputs["phase_done/0"]; got.Status != generationOutputSucceeded || got.ExecutionID == "" {
				t.Fatalf("phase_done = %#v, want executed terminal action", got)
			}
		})
	}

	t.Run("Should name the stuck node and its unsettled dependencies when nothing can run", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, untakenRouteJoinDefinitionForTest(t, true))
		loopRun := controlLoopRun("looprun-stuck-join", map[string]any{"phase": 1})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		stuck := []GenerationOutput{}
		for _, node := range resolved.Definition.Graph.Nodes {
			output := GenerationOutput{
				Generation: 1,
				NodeID:     string(node.ID),
				Status:     generationOutputPending,
				Attempt:    1,
			}
			switch node.ID {
			case "load_tasks", "implement", "collect_impl", "phase_gate":
				output.Status = generationOutputSucceeded
			case "review_fanout":
				output.Status = generationOutputSucceeded
				output.OutputRef = routeNotTakenOutputRef("phase_gate")
			case "execute_task", "run_review":
				continue
			}
			stuck = append(stuck, output)
		}
		runner := newCoordinatorRunnerForTestWithResolvedDefinition(t, loopRun, &coordinatorRun, nil,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: stuck}}, resolved,
			WithCoordinatorGateEvaluator(untakenRouteGateEvaluatorForTest()))

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		want := &CoordinatorTerminal{
			Status: string(StatusFailed), Cause: string(TransitionCauseContract),
			ReasonCode: noReadyNodesReasonCode, NodeID: "collect_reviews",
			Message: `node "collect_reviews" can never run: dependencies never settled: run_review (missing)`,
		}
		if !reflect.DeepEqual(plan.Terminal, want) {
			t.Fatalf("Terminal = %#v, want %#v", plan.Terminal, want)
		}
	})

	t.Run("Should not blame an accepted partial dependency for a stuck node", func(t *testing.T) {
		t.Parallel()

		graph := untakenRouteJoinDefinitionForTest(t, true).Graph
		outputs := []GenerationOutput{
			{Generation: 1, NodeID: "phase_gate", Status: generationOutputPartial, Attempt: 1},
			{Generation: 1, NodeID: "stop_phase_workers", Status: generationOutputPending, Attempt: 1},
		}

		got := noReadyNodesTerminal(graph, newControlTopology(graph), outputs)

		want := &CoordinatorTerminal{
			Status: string(StatusFailed), Cause: string(TransitionCauseContract),
			ReasonCode: noReadyNodesReasonCode, NodeID: "stop_phase_workers",
			Message: `node "stop_phase_workers" can never run: dependencies never settled: final_gate (missing)`,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Terminal = %#v, want %#v", got, want)
		}
	})
}

func untakenRouteJoinDefinitionForTest(t *testing.T, withCollect bool) dsl.Definition {
	t.Helper()

	source := untakenRouteJoinYAMLForTest
	if !withCollect {
		source = strings.Replace(source, "    - {id: collect_impl, class: control, kind: collect}\n", "", 1)
		source = strings.Replace(source,
			"    - {from: execute_task, to: collect_impl}\n    - {from: collect_impl, to: phase_gate}\n",
			"    - {from: execute_task, to: phase_gate}\n", 1)
	}
	definition, err := dsl.Parse([]byte(source))
	if err != nil {
		t.Fatalf("dsl.Parse() error = %v", err)
	}
	return definition
}

// untakenRouteGateEvaluatorForTest approves every gate and follows its authored pass route.
func untakenRouteGateEvaluatorForTest() gate.GateEvaluator {
	return gateEvaluatorFunc(func(_ context.Context, runtimeGate gate.Gate, _ gate.GateInput) (gate.Verdict, error) {
		route := gate.RouteDecision{Placement: gate.PlacementInBody, Action: gate.RouteContinue}
		if pass, ok := runtimeGate.OnResult["pass"].(map[string]any); ok {
			route.Target, _ = pass["route"].(string)
		}
		return gate.Verdict{
			Outcome: gate.VerdictOutcomeApproved,
			Criteria: []gate.CriterionResult{{
				ID: "check", Type: dsl.CriterionCommand, Outcome: gate.VerdictOutcomeApproved, Passed: true,
			}},
			Route: route,
		}, nil
	})
}

// driveCoordinatorControlGraphForTest runs coordinator turns, completing every queued worker,
// until the plan selects a terminal.
func driveCoordinatorControlGraphForTest(
	t *testing.T,
	definition dsl.Definition,
) (*CoordinatorTerminal, map[string]GenerationOutput) {
	t.Helper()

	resolved := compileCoordinatorControlDefinition(t, definition)
	loopRun := controlLoopRun("looprun-untaken-route-join", map[string]any{"phase": 1})
	outputs := initialGenerationOutputs(resolved.Definition.Graph, newResolvedControlTopology(resolved), 1)
	runs := map[string]execution.Execution{}
	for turn := range 20 {
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		coordinatorRun.ID = "run-coordinator-turn-" + strconv.Itoa(turn)
		runs[coordinatorRun.ID] = coordinatorRun
		runner := newCoordinatorRunnerForTestWithResolvedDefinition(t, loopRun, &coordinatorRun, runs,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: outputs}}, resolved,
			WithCoordinatorGateEvaluator(untakenRouteGateEvaluatorForTest()))
		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("turn %d Run() error = %v", turn, err)
		}
		if plan.Terminal != nil {
			payload, ok := plan.Snapshot.Payload.(GenerationSnapshotPayload)
			if !ok {
				t.Fatalf("snapshot payload type = %T", plan.Snapshot.Payload)
			}
			return plan.Terminal, outputsByNodeAndItemForTest(payload.Outputs)
		}
		if len(plan.NodeExecutions) == 0 {
			t.Fatalf("turn %d planned no work and no terminal: %#v", turn, plan)
		}
		outputs = completeQueuedNodeRunsForTest(loopRun, plan, runs)
	}
	t.Fatal("coordinator did not reach a terminal within 20 turns")
	return nil, nil
}

func completeQueuedNodeRunsForTest(
	loopRun Run,
	plan CoordinatorCompletionPlan,
	runs map[string]execution.Execution,
) []GenerationOutput {
	payload := plan.PostReserveSnapshot.Payload.(GenerationSnapshotPayload)
	queued := make(map[string]string, len(plan.NodeExecutions))
	for _, spec := range plan.NodeExecutions {
		queued[enqueueSpecCellID(spec)] = spec.ExecutionID
		run := execution.Execution{
			ID: spec.ExecutionID, Kind: spec.Kind,
			LoopRunID: string(loopRun.ID), Status: execution.StatusCompleted,
		}
		runs[spec.ExecutionID] = run
	}
	outputs := append([]GenerationOutput(nil), payload.Outputs...)
	for index := range outputs {
		taskID := coordinatorNodeCellID(loopRun.ID, 1, dsl.NodeID(outputs[index].NodeID), outputs[index].ItemIndex)
		runID, ok := queued[taskID]
		if !ok {
			continue
		}
		outputs[index].ExecutionID = runID
		outputs[index].OutputRef = `{"status":"ok"}`
		if outputs[index].NodeID == "load_tasks" {
			outputs[index].OutputRef = `{"tasks":[{"id":"a","phase":1},{"id":"b","phase":2}]}`
		}
	}
	return outputs
}

// untakenRouteJoinYAMLForTest mirrors the reported shape: a fan-out of agent work joined by a
// collect, a gate whose fail route opens a review fan-out, and a join fed by both gates.
const untakenRouteJoinYAMLForTest = `apiVersion: compozy.loop/v1
kind: Loop
meta: {name: delivery}
inputs:
  phase: {type: number, default: 1}
contract: {goal: probe, definition_of_done: final node ran, iteration_cap: 20}
graph:
  nodes:
    - id: load_tasks
      class: action
      kind: transform
      params: {map: {tasks: {value: [{id: a, phase: 1}, {id: b, phase: 2}]}}}
      produces: {tasks: array}
    - id: implement
      class: control
      kind: fan-out
      collection: "{{ .nodes.load_tasks.output.tasks }}"
      filter: "item.phase == inputs.phase"
      batch_size: 1
      max_parallel: 1
      max_fan_out: 8
    - {id: execute_task, class: action, kind: run-agent, params: {agent: codex, prompt: work}}
    - {id: collect_impl, class: control, kind: collect}
    - id: phase_gate
      class: control
      kind: gate
      criteria: [{id: check, type: command, check: "true", expect: exit_zero}]
      verdict_policy: fixed_passes
      on_result: {pass: {route: stop_phase_workers}, fail: {route: review_fanout}}
    - id: review_fanout
      class: control
      kind: fan-out
      collection: "{{ .nodes.load_tasks.output.tasks }}"
      batch_size: 1
      max_parallel: 1
      max_fan_out: 8
    - {id: run_review, class: action, kind: transform, params: {map: {status: {value: reviewed}}}}
    - {id: collect_reviews, class: control, kind: collect}
    - id: final_gate
      class: control
      kind: gate
      criteria: [{id: check, type: command, check: "true", expect: exit_zero}]
      verdict_policy: fixed_passes
      on_result: {pass: {route: stop_phase_workers}, fail: {route: stop_phase_workers_blocked}}
    - id: stop_phase_workers
      class: control
      kind: gate
      criteria: [{id: check, type: command, check: "true", expect: exit_zero}]
      verdict_policy: fixed_passes
      on_result: {pass: {route: phase_done}, fail: {route: phase_blocked}}
    - id: stop_phase_workers_blocked
      class: control
      kind: gate
      criteria: [{id: check, type: command, check: "true", expect: exit_zero}]
      verdict_policy: fixed_passes
      on_result: {pass: {route: phase_blocked}, fail: {route: phase_blocked}}
    - {id: phase_done, class: action, kind: transform, params: {map: {status: {value: completed}}}}
    - {id: phase_blocked, class: action, kind: transform, params: {map: {status: {value: blocked}}}}
  edges:
    - {from: load_tasks, to: implement}
    - {from: implement, to: execute_task}
    - {from: execute_task, to: collect_impl}
    - {from: collect_impl, to: phase_gate}
    - {from: phase_gate, to: stop_phase_workers}
    - {from: phase_gate, to: review_fanout}
    - {from: review_fanout, to: run_review}
    - {from: run_review, to: collect_reviews}
    - {from: collect_reviews, to: final_gate}
    - {from: final_gate, to: stop_phase_workers}
    - {from: final_gate, to: stop_phase_workers_blocked}
    - {from: stop_phase_workers, to: phase_done}
    - {from: stop_phase_workers, to: phase_blocked}
    - {from: stop_phase_workers_blocked, to: phase_blocked}
start: [{kind: manual}]
`

func TestCoordinatorRunnerShouldExecuteSubLoopBody(t *testing.T) {
	t.Run("Should enqueue nested body nodes before downstream work", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, subLoopControlDefinition())
		loopRun := controlLoopRun("looprun-subloop-body", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		loadRun := controlWorkerRun(loopRun, "load", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun, loadRun.ID: loadRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputEnqueued, ExecutionID: loadRun.ID},
				{Generation: 1, NodeID: "nested", Status: generationOutputPending},
				{Generation: 1, NodeID: "nested__draft", Status: generationOutputPending},
				{Generation: 1, NodeID: "nested__review", Status: generationOutputPending},
				{Generation: 1, NodeID: "publish", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("node runs = %d, want %d", got, want)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "nested__draft", 0); got != want {
			t.Fatalf("queued task = %q, want %q", got, want)
		}
		post := outputsByNodeAndItemForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := post["nested/0"].OutputRef, subLoopEnteredOutputRef; got != want {
			t.Fatalf("sub-loop output_ref = %q, want %q", got, want)
		}
		if got, want := post["nested__draft/0"].Status, generationOutputEnqueued; got != want {
			t.Fatalf("draft status = %q, want %q", got, want)
		}
		if got, want := post["publish/0"].Status, generationOutputPending; got != want {
			t.Fatalf("publish status = %q, want %q before nested body terminal", got, want)
		}
	})

	t.Run("Should release downstream work after nested body terminal node succeeds", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, subLoopControlDefinition())
		loopRun := controlLoopRun("looprun-subloop-release", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		draftRun := controlWorkerRun(loopRun, "nested__draft", 0, execution.StatusCompleted)
		reviewRun := controlWorkerRun(loopRun, "nested__review", 0, execution.StatusCompleted)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{
				coordinatorRun.ID: coordinatorRun,
				draftRun.ID:       draftRun,
				reviewRun.ID:      reviewRun,
			},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputSucceeded},
				{
					Generation: 1,
					NodeID:     "nested",
					Status:     generationOutputSucceeded,
					OutputRef:  subLoopEnteredOutputRef,
				},
				{Generation: 1, NodeID: "nested__draft", Status: generationOutputEnqueued, ExecutionID: draftRun.ID},
				{Generation: 1, NodeID: "nested__review", Status: generationOutputEnqueued, ExecutionID: reviewRun.ID},
				{Generation: 1, NodeID: "publish", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("node runs = %d, want %d", got, want)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "publish", 0); got != want {
			t.Fatalf("queued task = %q, want %q", got, want)
		}
	})

	t.Run("Should evaluate a nested branch against a sibling body output", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, subLoopBranchControlDefinition())
		loopRun := controlLoopRun("looprun-subloop-branch", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputSucceeded},
				{
					Generation: 1,
					NodeID:     "nested",
					Status:     generationOutputSucceeded,
					OutputRef:  subLoopEnteredOutputRef,
				},
				{
					Generation: 1,
					NodeID:     "nested__draft",
					Status:     generationOutputSucceeded,
					OutputRef:  `{"approved":true}`,
				},
				{Generation: 1, NodeID: "nested__gate", Status: generationOutputPending},
				{Generation: 1, NodeID: "nested__publish_inner", Status: generationOutputPending},
				{Generation: 1, NodeID: "publish", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("node runs = %d, want %d", got, want)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "nested__publish_inner", 0); got != want {
			t.Fatalf("queued task = %q, want %q", got, want)
		}
	})

	t.Run("Should materialize nested fan-out from a sibling body output", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, subLoopFanOutControlDefinition())
		loopRun := controlLoopRun("looprun-subloop-fanout", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputSucceeded},
				{
					Generation: 1,
					NodeID:     "nested",
					Status:     generationOutputSucceeded,
					OutputRef:  subLoopEnteredOutputRef,
				},
				{
					Generation: 1,
					NodeID:     "nested__draft",
					Status:     generationOutputSucceeded,
					OutputRef:  `{"items":[{"id":"A"},{"id":"B"}]}`,
				},
				{Generation: 1, NodeID: "nested__fan", Status: generationOutputPending},
				{Generation: 1, NodeID: "nested__collect", Status: generationOutputPending},
				{Generation: 1, NodeID: "publish", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("node runs = %d, want first nested fan-out branch", got)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "nested__work", 0); got != want {
			t.Fatalf("queued task = %q, want %q", got, want)
		}
		post := outputsByNodeAndItemForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := post["nested__work/0"].Status, generationOutputEnqueued; got != want {
			t.Fatalf("nested work status = %q, want %q", got, want)
		}
		if _, materialized := post["nested__work/1"]; materialized {
			t.Fatal("nested work[1] materialized before the max_parallel slot opened")
		}
	})
}

func TestCoordinatorRunnerShouldFailWhenSubLoopBodyFails(t *testing.T) {
	t.Run("Should propagate nested body failure to the parent generation", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, subLoopControlDefinition())
		loopRun := controlLoopRun("looprun-subloop-fail", map[string]any{})
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "load", Status: generationOutputSucceeded},
				{
					Generation: 1,
					NodeID:     "nested",
					Status:     generationOutputSucceeded,
					OutputRef:  subLoopEnteredOutputRef,
				},
				{Generation: 1, NodeID: "nested__draft", Status: generationOutputFailed, OutputRef: "draft_failed"},
				{Generation: 1, NodeID: "nested__review", Status: generationOutputPending},
				{Generation: 1, NodeID: "publish", Status: generationOutputPending},
			}}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.NextCoordinator == nil {
			t.Fatal("NextCoordinator = nil, want retry after nested body failure")
		}
		next := outputsByNodeAndItemForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := next["nested__draft/0"].Status, generationOutputPending; got != want {
			t.Fatalf("draft status = %q, want rerun %q", got, want)
		}
		if got, want := next["nested__review/0"].Status, generationOutputPending; got != want {
			t.Fatalf("review status = %q, want dependent rerun %q", got, want)
		}
		if got, want := next["publish/0"].Status, generationOutputPending; got != want {
			t.Fatalf("publish status = %q, want dependent rerun %q", got, want)
		}
		if got, want := len(plan.NodeExecutions), 0; got != want {
			t.Fatalf("node runs = %d, want no enqueue after nested failure", got)
		}
	})
}

func TestCoordinatorRunnerShouldRerunOnlyFailedFanOutItem(t *testing.T) {
	t.Run("Should rerun only the failed chunk and transitive dependents", func(t *testing.T) {
		t.Parallel()

		resolved := compileCoordinatorControlDefinition(t, fanOutWithDependentDefinition())
		loopRun := controlLoopRun("looprun-failed-item-rerun", map[string]any{})
		loopRun.ReattemptStrategy = ReattemptFailedOnly
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		runner := newCoordinatorRunnerForControlTest(
			t,
			loopRun,
			&coordinatorRun,
			map[string]execution.Execution{coordinatorRun.ID: coordinatorRun},
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: failedItemOutputsForTest(t)}},
			resolved,
		)

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.NextCoordinator == nil {
			t.Fatal("NextCoordinator = nil, want retry coordinator")
		}
		next := outputsByNodeAndItemForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := next["work/0"].Status, generationOutputSucceeded; got != want {
			t.Fatalf("work[0] status = %q, want carried %q", got, want)
		}
		if got, want := next["after/0"].Status, generationOutputSucceeded; got != want {
			t.Fatalf("after[0] status = %q, want carried %q", got, want)
		}
		if got, want := next["work/1"].Status, generationOutputPending; got != want {
			t.Fatalf("work[1] status = %q, want rerun %q", got, want)
		}
		if got, want := next["after/1"].Status, generationOutputPending; got != want {
			t.Fatalf("after[1] status = %q, want rerun %q", got, want)
		}
		if got, want := next["collect/0"].Status, generationOutputPending; got != want {
			t.Fatalf("collect status = %q, want rerun %q", got, want)
		}
	})
}

func fanOutControlDefinition(batchSize int, maxParallel int, maxFanOut int) dsl.Definition {
	return dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Meta:       dsl.Meta{Name: "delivery"},
		Inputs:     map[string]dsl.Input{},
		Contract:   dsl.Contract{Goal: "test", DefinitionOfDone: "done", IterationCap: 3},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "load",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"items": map[string]any{"value": []any{}}},
					},
					Produces: dsl.Schema{
						"items": []any{map[string]any{"id": "string"}},
					},
				},
				{
					ID:          "fan",
					Class:       dsl.NodeClassControl,
					Kind:        string(dsl.ControlFanOut),
					Collection:  "{{ .nodes.load.output.items }}",
					BatchSize:   batchSize,
					MaxParallel: maxParallel,
					MaxFanOut:   maxFanOut,
				},
				{
					ID:    "work",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionRunAgent),
					Params: dsl.NodeParams{
						"agent":  "codex",
						"prompt": "Handle {{ .item }}",
					},
				},
				{ID: "collect", Class: dsl.NodeClassControl, Kind: string(dsl.ControlCollect)},
			},
			Edges: []dsl.Edge{
				{From: "load", To: "fan"},
				{From: "fan", To: "work"},
				{From: "work", To: "collect"},
			},
		},
	}
}

func fanOutWithDependentDefinition() dsl.Definition {
	def := fanOutControlDefinition(1, 2, 2)
	def.Graph.Nodes = append(def.Graph.Nodes[:3], append([]dsl.Node{
		{
			ID:    "after",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"ok": map[string]any{"value": true}},
			},
		},
	}, def.Graph.Nodes[3:]...)...)
	def.Graph.Edges = []dsl.Edge{
		{From: "load", To: "fan"},
		{From: "fan", To: "work"},
		{From: "work", To: "after"},
		{From: "after", To: "collect"},
	}
	return def
}

func branchControlDefinition() dsl.Definition {
	return dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Meta:       dsl.Meta{Name: "delivery"},
		Inputs: map[string]dsl.Input{
			"route_enabled": {Type: dsl.InputTypeBoolean},
		},
		Contract: dsl.Contract{Goal: "test", DefinitionOfDone: "done", IterationCap: 3},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{ID: "load", Class: dsl.NodeClassSource, Kind: string(dsl.SourceInput), InputRef: "route_enabled"},
				{
					ID:        "should_route",
					Class:     dsl.NodeClassControl,
					Kind:      string(dsl.ControlBranch),
					Condition: "inputs.route_enabled == true",
				},
				{
					ID:    "push",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"pushed": map[string]any{"value": true}},
					},
				},
			},
			Edges: []dsl.Edge{
				{From: "load", To: "should_route"},
				{From: "should_route", To: "push"},
			},
		},
	}
}

func branchFanOutControlDefinition() dsl.Definition {
	return dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Meta:       dsl.Meta{Name: "review-and-fix"},
		Inputs: map[string]dsl.Input{
			"has_issues": {Type: dsl.InputTypeBoolean},
		},
		Contract: dsl.Contract{Goal: "test", DefinitionOfDone: "done", IterationCap: 3},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "load",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"items": map[string]any{"value": []any{}}},
					},
					Produces: dsl.Schema{"items": []any{map[string]any{"id": "string"}}},
				},
				{
					ID:        "should_fix",
					Class:     dsl.NodeClassControl,
					Kind:      string(dsl.ControlBranch),
					Condition: "inputs.has_issues == true",
				},
				{
					ID:          "fan",
					Class:       dsl.NodeClassControl,
					Kind:        string(dsl.ControlFanOut),
					Collection:  "{{ .nodes.load.output.items }}",
					BatchSize:   1,
					MaxParallel: 1,
					MaxFanOut:   2,
				},
				{
					ID:    "work",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"ok": map[string]any{"value": true}},
					},
				},
				{ID: "collect", Class: dsl.NodeClassControl, Kind: string(dsl.ControlCollect)},
				{
					ID:    "finalize",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"ok": map[string]any{"value": true}},
					},
				},
			},
			Edges: []dsl.Edge{
				{From: "load", To: "should_fix"},
				{From: "should_fix", To: "fan"},
				{From: "fan", To: "work"},
				{From: "work", To: "collect"},
				{From: "collect", To: "finalize"},
			},
		},
	}
}

func branchJoinControlDefinition() dsl.Definition {
	def := branchControlDefinition()
	def.Graph.Nodes = append(def.Graph.Nodes[:1], append([]dsl.Node{
		{ID: "independent", Class: dsl.NodeClassSource, Kind: string(dsl.SourceInput), InputRef: "route_enabled"},
	}, def.Graph.Nodes[1:]...)...)
	def.Graph.Nodes[3] = dsl.Node{
		ID:    "join",
		Class: dsl.NodeClassAction,
		Kind:  string(dsl.ActionTransform),
		Params: dsl.NodeParams{
			"map": map[string]any{"joined": map[string]any{"value": true}},
		},
	}
	def.Graph.Edges = []dsl.Edge{
		{From: "load", To: "should_route"},
		{From: "should_route", To: "join"},
		{From: "independent", To: "join"},
	}
	return def
}

func branchTailControlDefinition() dsl.Definition {
	def := branchControlDefinition()
	def.Graph.Nodes[2] = dsl.Node{
		ID:    "first",
		Class: dsl.NodeClassAction,
		Kind:  string(dsl.ActionTransform),
		Params: dsl.NodeParams{
			"map": map[string]any{"first": map[string]any{"value": true}},
		},
	}
	def.Graph.Nodes = append(def.Graph.Nodes, dsl.Node{
		ID:    "second",
		Class: dsl.NodeClassAction,
		Kind:  string(dsl.ActionTransform),
		Params: dsl.NodeParams{
			"map": map[string]any{"second": map[string]any{"value": true}},
		},
	})
	def.Graph.Edges = []dsl.Edge{
		{From: "load", To: "should_route"},
		{From: "should_route", To: "first"},
		{From: "first", To: "second"},
	}
	return def
}

func branchUnequalDiamondControlDefinition() dsl.Definition {
	def := branchControlDefinition()
	def.Graph.Nodes[2] = dsl.Node{
		ID:    "short",
		Class: dsl.NodeClassAction,
		Kind:  string(dsl.ActionTransform),
		Params: dsl.NodeParams{
			"map": map[string]any{"short": map[string]any{"value": true}},
		},
	}
	def.Graph.Nodes = append(def.Graph.Nodes,
		dsl.Node{
			ID:    "long_first",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"long_first": map[string]any{"value": true}},
			},
		},
		dsl.Node{
			ID:    "long_second",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"long_second": map[string]any{"value": true}},
			},
		},
		dsl.Node{
			ID:    "join",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"joined": map[string]any{"value": true}},
			},
		},
	)
	def.Graph.Edges = []dsl.Edge{
		{From: "load", To: "should_route"},
		{From: "should_route", To: "short"},
		{From: "short", To: "join"},
		{From: "should_route", To: "long_first"},
		{From: "long_first", To: "long_second"},
		{From: "long_second", To: "join"},
	}
	return def
}

func subLoopControlDefinition() dsl.Definition {
	return dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Meta:       dsl.Meta{Name: "delivery"},
		Inputs:     map[string]dsl.Input{},
		Contract:   dsl.Contract{Goal: "test", DefinitionOfDone: "done", IterationCap: 3},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "load",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"items": map[string]any{"value": []any{}}},
					},
				},
				{
					ID:    "nested",
					Class: dsl.NodeClassControl,
					Kind:  string(dsl.ControlSubLoop),
					Body: &dsl.Graph{
						Nodes: []dsl.Node{
							{
								ID:    "draft",
								Class: dsl.NodeClassAction,
								Kind:  string(dsl.ActionTransform),
								Params: dsl.NodeParams{
									"map": map[string]any{"drafted": map[string]any{"value": true}},
								},
							},
							{
								ID:    "review",
								Class: dsl.NodeClassAction,
								Kind:  string(dsl.ActionTransform),
								Params: dsl.NodeParams{
									"map": map[string]any{"reviewed": map[string]any{"value": true}},
								},
							},
						},
						Edges: []dsl.Edge{{From: "draft", To: "review"}},
					},
				},
				{
					ID:    "publish",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"published": map[string]any{"value": true}},
					},
				},
			},
			Edges: []dsl.Edge{
				{From: "load", To: "nested"},
				{From: "nested", To: "publish"},
			},
		},
	}
}

func subLoopBranchControlDefinition() dsl.Definition {
	def := subLoopControlDefinition()
	nested := requireSubLoopBodyForTest(&def, "nested")
	nested.Nodes = []dsl.Node{
		{
			ID:    "draft",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"approved": map[string]any{"value": true}},
			},
			Produces: dsl.Schema{"approved": "boolean"},
		},
		{
			ID:        "gate",
			Class:     dsl.NodeClassControl,
			Kind:      string(dsl.ControlBranch),
			Condition: "nodes.draft.output.approved == true",
		},
		{
			ID:    "publish_inner",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"ok": map[string]any{"value": true}},
			},
		},
	}
	nested.Edges = []dsl.Edge{
		{From: "draft", To: "gate"},
		{From: "gate", To: "publish_inner"},
	}
	return def
}

func subLoopFanOutControlDefinition() dsl.Definition {
	def := subLoopControlDefinition()
	nested := requireSubLoopBodyForTest(&def, "nested")
	nested.Nodes = []dsl.Node{
		{
			ID:    "draft",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"items": map[string]any{"value": []any{}}},
			},
			Produces: dsl.Schema{"items": []any{map[string]any{"id": "string"}}},
		},
		{
			ID:          "fan",
			Class:       dsl.NodeClassControl,
			Kind:        string(dsl.ControlFanOut),
			Collection:  "{{ .nodes.draft.output.items }}",
			BatchSize:   1,
			MaxParallel: 1,
			MaxFanOut:   2,
		},
		{
			ID:    "work",
			Class: dsl.NodeClassAction,
			Kind:  string(dsl.ActionTransform),
			Params: dsl.NodeParams{
				"map": map[string]any{"ok": map[string]any{"value": true}},
			},
		},
		{ID: "collect", Class: dsl.NodeClassControl, Kind: string(dsl.ControlCollect)},
	}
	nested.Edges = []dsl.Edge{
		{From: "draft", To: "fan"},
		{From: "fan", To: "work"},
		{From: "work", To: "collect"},
	}
	return def
}

func requireSubLoopBodyForTest(def *dsl.Definition, nodeID dsl.NodeID) *dsl.Graph {
	for idx := range def.Graph.Nodes {
		node := &def.Graph.Nodes[idx]
		if node.ID == nodeID {
			return node.Body
		}
	}
	return nil
}

func compileCoordinatorControlDefinition(t *testing.T, def dsl.Definition) *ResolvedDefinition {
	t.Helper()

	resolved, err := NewCompiler().Compile(def)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	return resolved
}

func newCoordinatorRunnerForControlTest(
	t *testing.T,
	loopRun Run,
	coordinatorRun *execution.Execution,
	runs map[string]execution.Execution,
	outputs GenerationOutputReader,
	resolved *ResolvedDefinition,
) *CoordinatorRunner {
	t.Helper()
	defaults := LoopDefaults{
		Delivery: definitionConfigLayer(resolved.Definition),
		Watch:    definitionConfigLayer(resolved.Definition),
	}
	return newCoordinatorRunnerForControlTestWithDefaults(
		t, loopRun, coordinatorRun, runs, outputs, resolved, defaults,
	)
}

func newCoordinatorRunnerForControlTestWithDefaults(
	t *testing.T,
	loopRun Run,
	coordinatorRun *execution.Execution,
	runs map[string]execution.Execution,
	outputs GenerationOutputReader,
	resolved *ResolvedDefinition,
	defaults LoopDefaults,
) *CoordinatorRunner {
	t.Helper()
	if runs == nil {
		runs = map[string]execution.Execution{coordinatorRun.ID: *coordinatorRun}
	}
	effective, err := ResolveEffectiveConfig(resolved, defaults, nil, LoopConfig{})
	if err != nil {
		t.Fatalf("ResolveEffectiveConfig() error = %v", err)
	}
	loopRun, snapshot := pinCoordinatorResolvedForTest(t, loopRun, resolved, effective)
	runner, err := NewCoordinatorRunner(
		&coordinatorRunnerTaskRunReader{runs: runs},
		&coordinatorRunnerLoopStore{run: loopRun, snapshot: snapshot},
		outputs,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatalf("NewCoordinatorRunner() error = %v", err)
	}
	return runner
}

func controlLoopRun(id string, inputs map[string]any) Run {
	return Run{
		ID:                RunID(id),
		WorkspaceID:       "ws-1",
		LoopName:          "delivery",
		Status:            StatusRunning,
		Generation:        1,
		ReattemptStrategy: ReattemptFailedOnly,
		IterationCap:      3,
		Inputs:            inputs,
	}
}

func controlCoordinatorRun(run Run, generation int) execution.Execution {
	return execution.Execution{
		ID:        "run-coordinator-" + string(run.ID),
		Kind:      execution.KindCoordinator,
		LoopRunID: string(run.ID),
		Status:    execution.StatusClaimed,
		Metadata:  json.RawMessage(`{"generation":` + strconv.Itoa(generation) + `}`),
	}
}

func controlWorkerRun(run Run, nodeID dsl.NodeID, itemIndex int, status execution.Status) execution.Execution {
	return execution.Execution{
		ID:         coordinatorNodeRunID(run.ID, 1, nodeID, itemIndex),
		Kind:       execution.KindWorker,
		LoopRunID:  string(run.ID),
		Generation: new(int64(1)),
		NodeID:     new(string(nodeID)),
		ItemIndex:  new(int64(itemIndex)),
		Status:     status,
	}
}

func outputsByNodeAndItemForTest(outputs []GenerationOutput) map[string]GenerationOutput {
	mapped := make(map[string]GenerationOutput, len(outputs))
	for _, output := range outputs {
		mapped[output.NodeID+"/"+strconv.Itoa(output.ItemIndex)] = output
	}
	return mapped
}

func assertCoordinatorPlanContainsTaskForControlTest(
	t *testing.T,
	plan CoordinatorCompletionPlan,
	taskID string,
) {
	t.Helper()
	for _, spec := range plan.NodeCells {
		if spec.CellID == taskID {
			return
		}
	}
	t.Fatalf("NodeTasks = %#v, want task %q", plan.NodeCells, taskID)
}

func postReserveOutputsForTest(outputs map[string]GenerationOutput, workZeroRunID string) []GenerationOutput {
	next := make([]GenerationOutput, 0, len(outputs))
	for _, output := range outputs {
		if output.NodeID == "work" && output.ItemIndex == 0 {
			output.Status = generationOutputEnqueued
			output.ExecutionID = workZeroRunID
		}
		next = append(next, output)
	}
	return next
}

func failedItemOutputsForTest(t *testing.T) []GenerationOutput {
	t.Helper()

	ref, err := fanOutMaterializationRef(fanOutMaterialization{
		Kind:        fanOutMaterializationKind,
		Branches:    2,
		BatchSize:   1,
		MaxParallel: 2,
		Chunks: [][]fanOutCandidate{
			{{Index: 0, Item: map[string]any{"id": "A"}}},
			{{Index: 1, Item: map[string]any{"id": "B"}}},
		},
	})
	if err != nil {
		t.Fatalf("fanOutMaterializationRef() error = %v", err)
	}
	return []GenerationOutput{
		{
			Generation: 1,
			NodeID:     "load",
			Status:     generationOutputSucceeded,
			OutputRef:  `{"items":[{"id":"A"},{"id":"B"}]}`,
		},
		{Generation: 1, NodeID: "fan", Status: generationOutputSucceeded, OutputRef: ref},
		{
			Generation:  1,
			NodeID:      "work",
			ItemIndex:   0,
			Status:      generationOutputSucceeded,
			OutputRef:   `{"ok":true}`,
			ExecutionID: "run-work-0",
		},
		{
			Generation:  1,
			NodeID:      "work",
			ItemIndex:   1,
			Status:      generationOutputFailed,
			OutputRef:   "worker_failed",
			ExecutionID: "run-work-1",
		},
		{
			Generation:  1,
			NodeID:      "after",
			ItemIndex:   0,
			Status:      generationOutputSucceeded,
			OutputRef:   `{"ok":true}`,
			ExecutionID: "run-after-0",
		},
		{
			Generation: 1,
			NodeID:     "after",
			ItemIndex:  1,
			Status:     generationOutputPending,
		},
		{
			Generation: 1,
			NodeID:     "collect",
			Status:     generationOutputPending,
		},
	}
}

// Invariant: event waits always have a finite deadline from authored expiry or
// the effective admission horizon. Owner: coordinator control planning suite.
func TestCoordinatorRunnerShouldBoundEventWaitAdmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		horizon, expiry time.Duration
	}{
		{name: "default horizon", horizon: 168 * time.Hour},
		{name: "configured horizon", horizon: 2 * time.Hour},
		{name: "authored expiry", horizon: 2 * time.Hour, expiry: 15 * time.Minute},
	} {
		t.Run("Should honor "+tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 8, 4, 15, 0, 0, 0, time.UTC)
			params := dsl.NodeParams{"event": map[string]any{"kind": "loop.execution.completed"}}
			if tc.expiry > 0 {
				params["expires"] = map[string]any{"after": tc.expiry.String()}
			}
			resolved := compileCoordinatorControlDefinition(t, dsl.Definition{Graph: dsl.Graph{
				Nodes: []dsl.Node{
					{ID: "await_ack", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait), Params: params},
				},
			}})
			loopRun := controlLoopRun("bounded-wait", nil)
			coordinator := controlCoordinatorRun(loopRun, 1)
			defaults := DefaultLoopDefaults()
			defaults.Delivery.Lifecycle.AdmissionHorizon = new(tc.horizon)
			runner := newCoordinatorRunnerForControlTestWithDefaults(
				t,
				loopRun,
				&coordinator,
				nil,
				coordinatorRunnerOutputs{
					outputs: map[int][]GenerationOutput{
						1: {{Generation: 1, NodeID: "await_ack", Status: generationOutputPending, Attempt: 1}},
					},
				},
				resolved,
				defaults,
			)
			runner.now = func() time.Time { return now }
			plan, err := runner.Run(t.Context(), coordinator.ID)
			if err != nil {
				t.Fatal(err)
			}
			waits := coordinatorSnapshotPayloadForTest(t, plan).Waits
			want := tc.horizon
			if tc.expiry > 0 {
				want = tc.expiry
			}
			if len(waits) != 1 || waits[0].NextEscalationAt == nil || !waits[0].NextEscalationAt.Equal(now.Add(want)) {
				t.Fatalf("wait deadline = %+v, want %s", waits, now.Add(want))
			}
		})
	}
}

// Invariant: review proposals cannot edit the view, and reviewed/amended outputs use that view's contract.
func TestCoordinatorReviewResultViewContracts(t *testing.T) {
	t.Parallel()
	for _, view := range []string{"compact", "full"} {
		t.Run("Should preserve the "+view+" view through review and amendments", func(t *testing.T) {
			t.Parallel()
			snapshot := ToolSchemaSnapshot{
				ToolID: "compozy__fixture",
				InputSchema: json.RawMessage(
					`{"type":"object","properties":{"id":{"type":"string"},"result_view":{"type":"string","enum":["compact","full"]}},"required":["id"],"additionalProperties":false}`,
				),
				InputSchemaDigest:      "input",
				OutputSchemaDigest:     "compact",
				FullOutputSchemaDigest: "full",
				OutputSchema: json.RawMessage(
					`{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`,
				),
				FullOutputSchema: json.RawMessage(
					`{"type":"object","properties":{"id":{"type":"string"},"details":{"type":"string"}},"additionalProperties":false}`,
				),
			}
			node := dsl.Node{ID: "inspect", Class: dsl.NodeClassAction, Kind: snapshot.ToolID,
				Params: dsl.NodeParams{"id": "original", "result_view": view}, Review: &dsl.ReviewSpec{
					Decisions: []dsl.ReviewDecision{dsl.ReviewDecisionEdit, dsl.ReviewDecisionRespond},
				}}
			definition := dsl.Definition{Graph: dsl.Graph{Nodes: []dsl.Node{node}}}
			resolved, err := NewCompiler(
				WithCompilerToolSchemaSource(snapshotToolSchemas{snapshot.ToolID: snapshot}),
			).Compile(definition)
			if err != nil {
				t.Fatal(err)
			}
			run := controlLoopRun("looprun-view-"+view, nil)
			coordinator := controlCoordinatorRun(run, 1)
			runner := newCoordinatorRunnerForControlTest(t, run, &coordinator, nil, coordinatorRunnerOutputs{
				outputs: map[int][]GenerationOutput{
					1: {{Generation: 1, NodeID: "inspect", Status: generationOutputPending, Attempt: 1}},
				},
			}, resolved)
			plan, err := runner.Run(t.Context(), coordinator.ID)
			if err != nil {
				t.Fatal(err)
			}
			payload := coordinatorSnapshotPayloadForTest(t, plan)
			if len(payload.Requests) != 1 {
				t.Fatalf("requests = %#v", payload.Requests)
			}
			request := payload.Requests[0]
			var proposal map[string]any
			if err := json.Unmarshal(request.Proposed, &proposal); err != nil {
				t.Fatal(err)
			}
			if _, ok := proposal["result_view"]; ok {
				t.Fatalf("proposal includes selector: %s", request.Proposed)
			}
			var editSchema dsl.Schema
			if err := json.Unmarshal(request.EditSchema, &editSchema); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(request.EditSchema), "result_view") {
				t.Fatalf("edit schema includes selector: %s", request.EditSchema)
			}
			proposal["id"] = "edited"
			edited, err := json.Marshal(proposal)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ValidateActionStructured(editSchema, ActionPromptResult{Structured: edited}); err != nil {
				t.Fatal(err)
			}
			amendment, err := declaredNodeOutputSchema(resolved, node)
			if err != nil {
				t.Fatal(err)
			}
			want, _ := snapshot.OutputSchemaFor(nodeResultView(node))
			if string(request.RespondSchema) != string(want) || string(amendment) != string(want) {
				t.Fatalf("respond=%s amend=%s want=%s", request.RespondSchema, amendment, want)
			}
			var outputSchema dsl.Schema
			if err := json.Unmarshal(amendment, &outputSchema); err != nil {
				t.Fatal(err)
			}
			_, err = ValidateActionStructured(
				outputSchema,
				ActionPromptResult{Structured: json.RawMessage(`{"id":"x","details":"full-only"}`)},
			)
			if (err == nil) != (view == "full") {
				t.Fatalf("amend output validation = %v for %s", err, view)
			}
		})
	}
}

// Invariant: the tokens of every judge that a coordinator execution ran reach its settlement, for a gate
// node and for the definition of done, and for every way in which the settlement can end.
func TestCoordinatorExecutionShouldSettleJudgeTokens(t *testing.T) {
	t.Parallel()

	const reviewTokens, contractTokens = 30, 12
	busy := &store.WriteContentionError{Operation: "test", Phase: "begin", Err: errors.New("database is locked")}
	cases := []struct {
		name         string
		planErrs     []error
		commitErrs   []error
		wantCommits  []int64
		wantFailures []int64
	}{
		{name: "Should count the judges of a committed plan", wantCommits: []int64{42}},
		{
			name:        "Should count a judge that ran again after a busy database",
			planErrs:    []error{busy},
			wantCommits: []int64{84},
		},
		{
			name:        "Should count the judges of a replaced plan",
			commitErrs:  []error{staleGenerationOutputError{nodeID: "review"}},
			wantCommits: []int64{42, 42},
		},
		{
			name:         "Should count the judges of a failed coordinator",
			commitErrs:   []error{errors.New("disk is full")},
			wantCommits:  []int64{42},
			wantFailures: []int64{42},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				loopRun := controlLoopRun("looprun-judge-tokens", nil)
				coordinatorRun := controlCoordinatorRun(loopRun, 1)
				judge := criterionJudgeFunc(func(request gate.JudgeRequest) gate.JudgeResponse {
					tokens := int64(reviewTokens)
					if request.GateID == definitionOfDoneGateID {
						tokens = contractTokens
					}
					return gate.JudgeResponse{
						Raw:        `{"verdict":"approved","evidence":{"checked":["work"]}}`,
						TokensUsed: tokens, TokensReported: true,
					}
				})
				runner := newCoordinatorRunnerForTestWithDefinition(
					t,
					loopRun,
					&coordinatorRun,
					nil,
					coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
						{Generation: 1, NodeID: "work", Status: generationOutputSucceeded, OutputRef: `{}`, Attempt: 1},
						{Generation: 1, NodeID: "review", Status: generationOutputPending, Attempt: 1},
					}}},
					dsl.Definition{
						Contract: dsl.Contract{Verification: []dsl.GateCriterion{{
							ID: "done", Type: dsl.CriterionAgentJudge, Rubric: "Check the result",
						}}},
						Graph: dsl.Graph{
							Nodes: []dsl.Node{lifecycleNode("work"), {
								ID: "review", Class: dsl.NodeClassControl, Kind: string(dsl.ControlGate),
								Criteria: []dsl.GateCriterion{{
									ID: "quality", Type: dsl.CriterionAgentJudge, Rubric: "Check the work",
								}},
							}},
							Edges: []dsl.Edge{{From: "work", To: "review"}},
						},
					},
					WithCoordinatorGateEvaluator(gate.NewEvaluator(gate.WithJudgeRunner(judge))),
				)
				key := execution.Key{
					WorkspaceID: string(loopRun.WorkspaceID),
					RunID:       string(loopRun.ID),
					ExecutionID: coordinatorRun.ID,
				}
				executions := &judgeTokenExecutions{lease: execution.Lease{
					Key: key, Kind: execution.KindCoordinator, Status: execution.StatusRunning,
				}}
				plans := &judgeTokenPlanStore{errs: tc.commitErrs}
				executor, err := NewCoordinatorExecutor(
					executions,
					plans,
					&interruptedPlanner{CoordinatorPlanner: runner, errs: tc.planErrs},
					NewStoreFinalizer(),
				)
				if err != nil {
					t.Fatalf("NewCoordinatorExecutor() error = %v", err)
				}

				_, err = executor.Start(t.Context(), execution.Fence{Key: key}, actorpkg.Context{})
				if (err != nil) != (len(tc.wantFailures) > 0) {
					t.Fatalf("Start() error = %v, want an error only for a failed coordinator", err)
				}
				if !slices.Equal(plans.tokens, tc.wantCommits) || !slices.Equal(executions.tokens, tc.wantFailures) {
					t.Fatalf("settled tokens = commits:%v failures:%v, want commits:%v failures:%v",
						plans.tokens, executions.tokens, tc.wantCommits, tc.wantFailures)
				}
			})
		})
	}
}

type criterionJudgeFunc func(gate.JudgeRequest) gate.JudgeResponse

func (f criterionJudgeFunc) Judge(_ context.Context, request gate.JudgeRequest) (gate.JudgeResponse, error) {
	return f(request), nil
}

// interruptedPlanner discards the first plans with the given errors, after their gates ran.
type interruptedPlanner struct {
	CoordinatorPlanner
	errs []error
}

func (p *interruptedPlanner) Run(ctx context.Context, executionID string) (CoordinatorCompletionPlan, error) {
	plan, err := p.CoordinatorPlanner.Run(ctx, executionID)
	if err != nil || len(p.errs) == 0 {
		return plan, err
	}
	err = p.errs[0]
	p.errs = p.errs[1:]
	return CoordinatorCompletionPlan{}, err
}

// judgeTokenExecutions runs the evaluation without a lease and records the tokens of a failure.
type judgeTokenExecutions struct {
	lease  execution.Lease
	tokens []int64
}

func (e *judgeTokenExecutions) StartCoordinator(
	context.Context, execution.Fence, actorpkg.Context,
) (execution.Lease, error) {
	return e.lease, nil
}

func (e *judgeTokenExecutions) RunWithCoordinatorLease(
	ctx context.Context,
	_ execution.Fence,
	_ execution.Lease,
	_ actorpkg.Context,
	evaluate func(context.Context) error,
) error {
	return evaluate(ctx)
}

func (e *judgeTokenExecutions) GetExecution(context.Context, string) (execution.Execution, error) {
	return execution.Execution{ID: e.lease.ExecutionID, Status: e.lease.Status}, nil
}

func (e *judgeTokenExecutions) Fail(
	_ context.Context, _ execution.Fence, failure execution.Failure, _ actorpkg.Context,
) (*execution.TerminalState, error) {
	e.tokens = append(e.tokens, failure.TokensUsed)
	return &execution.TerminalState{ExecutionID: e.lease.ExecutionID, Status: execution.StatusFailed}, nil
}

// judgeTokenPlanStore records the tokens of each commit and refuses the first commits with errs.
type judgeTokenPlanStore struct {
	errs   []error
	tokens []int64
}

func (s *judgeTokenPlanStore) ApplyLoopCoordinatorPlan(
	_ context.Context, mutation *CoordinatorPlanMutation, _ GenerationStateFinalizer,
) (CoordinatorCompletionResult, error) {
	commit := len(s.tokens)
	s.tokens = append(s.tokens, mutation.TokensUsed)
	if commit < len(s.errs) {
		return CoordinatorCompletionResult{}, s.errs[commit]
	}
	return CoordinatorCompletionResult{Execution: execution.Execution{
		ID: mutation.Fence.ExecutionID, Status: execution.StatusCompleted,
	}}, nil
}
