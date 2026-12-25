package loop

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/loop/dsl"
)

// Invariant: a templated session target list is bounded after rendering, because
// the linter can only bound a literal list.
func TestRenderedMonitorTargetsShouldEnforceSessionRange(t *testing.T) {
	t.Parallel()
	node := dsl.Node{ID: "wait"}
	if err := validateRenderedMonitorTargets(node, nil); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty target error = %v, want validation", err)
	}
	oversized := make([]string, 0, maxMonitorSessionTargets+1)
	for index := range maxMonitorSessionTargets + 1 {
		oversized = append(oversized, fmt.Sprintf("sess-%d", index))
	}
	if err := validateRenderedMonitorTargets(node, oversized); !errors.Is(err, ErrValidation) {
		t.Fatalf("oversized target error = %v, want validation", err)
	}
	if err := validateRenderedMonitorTargets(node, oversized[:maxMonitorSessionTargets]); err != nil {
		t.Fatalf("bounded target error = %v, want nil", err)
	}
}

// Invariant: a declared head that renders to no commit id fails the node, because an empty head
// would accept the result of each commit.
func TestRenderedMonitorHeadShouldRequireCommitID(t *testing.T) {
	t.Parallel()
	namespace := map[string]any{"inputs": map[string]any{"head": " "}}
	monitor := &dsl.MonitorWait{Kind: dsl.MonitorKindPullRequest, Head: "{{ .inputs.head }}"}
	if err := renderMonitorHead(dsl.Node{ID: "wait"}, monitor, namespace); !errors.Is(err, ErrValidation) {
		t.Fatalf("blank rendered head error = %v, want validation", err)
	}
}

// Invariant: the persisted monitor spec carries the canonical kind and states the
// watcher compares, not the authored padding.
func TestWaitIntentShouldCanonicalizeMonitorFields(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
	intent, err := buildNodeWaitIntent(dsl.Node{ID: "wait"}, GenerationOutput{NodeID: "wait"}, dsl.WaitParams{
		Monitor: &dsl.MonitorWait{
			Kind: " session ", Until: " all ", Targets: []string{"sess-a"},
			States: []string{" idle ", "idle"},
		},
		Expires: &dsl.WaitExpiry{After: "1h"},
	}, now)
	if err != nil {
		t.Fatalf("buildNodeWaitIntent() error = %v", err)
	}
	var spec dsl.MonitorWait
	if err := json.Unmarshal(intent.MonitorSpec, &spec); err != nil {
		t.Fatalf("decode monitor spec error = %v", err)
	}
	if spec.Kind != dsl.MonitorKindSession {
		t.Fatalf("persisted kind = %q, want session", spec.Kind)
	}
	if len(spec.States) != 2 || spec.States[0] != "idle" || spec.States[1] != "idle" {
		t.Fatalf("persisted states = %#v, want trimmed values", spec.States)
	}
}

// Invariant: a wait.monitor node parks with the rendered spec, no timer resume,
// and the node deadline; it is a fourth discriminator, not a second timer.
func TestCoordinatorRunnerShouldParkMonitorWaitControl(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
	definition := dsl.Definition{
		Inputs: map[string]dsl.Input{
			"branch": {Type: dsl.InputTypeString, Required: true},
			"head":   {Type: dsl.InputTypeString, Required: true},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{ID: "ci_wait", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait),
					Params: dsl.NodeParams{
						"monitor": map[string]any{
							"kind": "pull_request", "branch": "{{ .inputs.branch }}",
							"head": "{{ .inputs.head }}", "until": "checks_settled",
						},
						"expires": map[string]any{"after": "1h"},
					}},
				{ID: "publish", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
					Params: dsl.NodeParams{"map": map[string]any{"published": map[string]any{"value": true}}}},
			},
			Edges: []dsl.Edge{{From: "ci_wait", To: "publish"}},
		},
	}
	resolved := compileCoordinatorControlDefinition(t, definition)
	loopRun := controlLoopRun("looprun-monitor-wait", map[string]any{
		"branch": "feature/ci", "head": "bbbbbbbb22",
	})
	coordinatorRun := controlCoordinatorRun(loopRun, 1)
	runner := newCoordinatorRunnerForControlTest(
		t,
		loopRun,
		&coordinatorRun,
		nil,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
			{Generation: 1, NodeID: "ci_wait", Status: generationOutputPending, Attempt: 1},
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
		t.Fatalf("monitor wait plan = terminal:%#v runs:%d yield:%v live:%v, want parked in-flight yield",
			plan.Terminal, len(plan.NodeExecutions), plan.Yield, plan.GenerationInFlight)
	}
	payload := coordinatorSnapshotPayloadForTest(t, plan)
	outputs := outputsByNodeAndItemForTest(payload.Outputs)
	waitOutput := outputs["ci_wait/0"]
	if waitOutput.Status != generationOutputWaiting || waitOutput.Epoch != 1 || waitOutput.ExecutionID != "" {
		t.Fatalf("wait output = %#v, want waiting epoch 1 without worker", waitOutput)
	}
	if len(payload.Waits) != 1 {
		t.Fatalf("wait intents = %#v, want one monitor wait", payload.Waits)
	}
	intent := payload.Waits[0]
	if intent.Kind != NodeWaitKindMonitor || intent.ResumeAt != nil {
		t.Fatalf("monitor intent = %#v, want kind monitor without resume_at", intent)
	}
	if intent.NextEscalationAt == nil || !intent.NextEscalationAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("monitor intent escalation = %v, want %s", intent.NextEscalationAt, now.Add(time.Hour))
	}
	var monitor dsl.MonitorWait
	if err := json.Unmarshal(intent.MonitorSpec, &monitor); err != nil {
		t.Fatalf("decode persisted monitor spec error = %v", err)
	}
	if monitor.Kind != dsl.MonitorKindPullRequest || monitor.Branch != "feature/ci" ||
		monitor.Head != "bbbbbbbb22" || monitor.Until != dsl.MonitorPRChecksSettled {
		t.Fatalf("persisted monitor spec = %#v, want rendered pull_request branch and head", monitor)
	}
	if len(payload.Events) != 1 || payload.Events[0].Kind != GenerationLifecycleEventNodeWaitStarted ||
		payload.Events[0].WaitKind != NodeWaitKindMonitor {
		t.Fatalf("wait events = %#v, want node_wait_started with monitor kind", payload.Events)
	}
}
