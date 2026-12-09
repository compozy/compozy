//go:build integration && !windows

package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	compozycontract "github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
)

func TestDaemonE2ELoopRunEventsShouldStreamRichFramesAndResume(t *testing.T) {
	t.Parallel()

	t.Run("Should repair the incident orphan shape once across two boots E2E-002", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)

		homePaths := e2etest.NewHomePaths(t)
		harnessOptions := e2etest.RuntimeHarnessOptions{
			HomePaths: homePaths,
			Workspace: e2etest.WorkspaceSeedOptions{Root: filepath.Join(homePaths.HomeDir, "workspace")},
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath: mockFixturePath(t, "loop_events_fixture.json"), FixtureAgent: "loop_events",
				AgentName: "loop-events-agent",
			}},
		}
		harness := e2etest.StartRuntimeHarness(t, &harnessOptions)
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		createLoopViaHTTP(t, ctx, harness, loopEventsDefinition())
		runs := make([]compozycontract.LoopRunPayload, 0, 2)
		for range 2 {
			run := runLoopViaHTTP(t, ctx, harness, "loop-events-probe")
			waitForLoopRunStatus(t, ctx, harness, run.ID, compozycontract.LoopRunStatusDone)
			runs = append(runs, run)
		}
		stopRuntimeHarness(t, harness)

		db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB(seed orphan) error = %v", err)
		}
		orphanExecIDs := make(map[string]string, len(runs))
		for _, run := range runs {
			var orphanExecID string
			if err := db.DB().QueryRowContext(ctx, `SELECT id FROM loop_executions WHERE loop_run_id = ?
				AND kind = 'coordinator' ORDER BY queued_at DESC LIMIT 1`, run.ID).Scan(&orphanExecID); err != nil {
				t.Fatalf("select orphan coordinator execution error = %v", err)
			}
			orphanExecIDs[run.ID] = orphanExecID
			if _, err := db.DB().ExecContext(ctx, `UPDATE loop_executions SET status = 'queued', ended_at = NULL,
				error = NULL WHERE id = ?`, orphanExecID); err != nil {
				t.Fatalf("seed orphan coordinator execution error = %v", err)
			}
		}
		if err := db.Close(ctx); err != nil {
			t.Fatalf("Close(seed orphan DB) error = %v", err)
		}

		firstRestart := e2etest.StartRuntimeHarness(t, &harnessOptions)
		repairedEndedAt := make(map[string]string, len(runs))
		for _, run := range runs {
			live, endedAt := loopSettlementState(
				t, ctx, homePaths.DatabaseFile, run.ID, orphanExecIDs[run.ID],
			)
			if live != 0 || strings.TrimSpace(endedAt) == "" {
				t.Fatalf("first boot settlement for %s = live %d endedAt %q, want 0 and settled", run.ID, live, endedAt)
			}
			repairedEndedAt[run.ID] = endedAt
		}
		stopRuntimeHarness(t, firstRestart)

		secondRestart := e2etest.StartRuntimeHarness(t, &harnessOptions)
		for _, run := range runs {
			live, secondEndedAt := loopSettlementState(
				t, ctx, homePaths.DatabaseFile, run.ID, orphanExecIDs[run.ID],
			)
			if live != 0 || secondEndedAt != repairedEndedAt[run.ID] {
				t.Fatalf("second boot settlement for %s = live %d endedAt %q, want 0/%q",
					run.ID, live, secondEndedAt, repairedEndedAt[run.ID])
			}
		}
		stopRuntimeHarness(t, secondRestart)
	})

	t.Run("Should stream rich frames resume and isolate by workspace", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  mockFixturePath(t, "loop_events_fixture.json"),
				FixtureAgent: "loop_events",
				AgentName:    "loop-events-agent",
			}},
		})

		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		createLoopViaHTTP(t, ctx, harness, loopEventsDefinition())
		run := runLoopViaHTTP(t, ctx, harness, "loop-events-probe")
		waitForLoopRunStatus(t, ctx, harness, run.ID, compozycontract.LoopRunStatusDone)

		eventsPath := loopRunEventsPath(harness.WorkspaceID, run.ID, 0)
		events := readLoopRunSSEUntil(t, ctx, harness, eventsPath, func(events []loopRunSSEEvent) bool {
			return loopSSEKinds(events).Contains(
				string(compozycontract.LoopRunEventStatusChanged),
				string(compozycontract.LoopRunEventNodeRunning),
				string(compozycontract.LoopRunEventNodeSucceeded),
				string(compozycontract.LoopRunEventTokenTick),
			)
		})
		assertLoopSSEWorkspace(t, events, harness.WorkspaceID, run.ID)

		assertLoopSSEPayloadContains(t, events, compozycontract.LoopRunEventTokenTick, `"terminal":true`)

		afterSeq := firstLoopEventSeq(t, events, compozycontract.LoopRunEventNodeRunning)
		resumed := readLoopRunSSEUntil(
			t,
			ctx,
			harness,
			loopRunEventsPath(harness.WorkspaceID, run.ID, afterSeq),
			func(events []loopRunSSEEvent) bool {
				return loopSSEKinds(events).Contains(
					string(compozycontract.LoopRunEventNodeSucceeded),
					string(compozycontract.LoopRunEventTokenTick),
				)
			},
		)
		for _, event := range resumed {
			if event.Seq <= afterSeq {
				t.Fatalf("resumed event seq = %d, want > %d: %#v", event.Seq, afterSeq, resumed)
			}
		}

		assertLoopRunSSEStatus(
			t, ctx, harness, loopRunEventsPath("foreign-workspace", run.ID, 0), http.StatusNotFound,
		)
	})

	t.Run("Should exit a broken stop-when with a durable diagnostic", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  mockFixturePath(t, "loop_events_fixture.json"),
				FixtureAgent: "loop_events",
				AgentName:    "loop-events-agent",
			}},
		})
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		definition := loopEventsDefinition()
		definition.Meta.Name = "loop-broken-stop-when"
		definition.Contract.StopWhen = dsl.StopWhenSpec{
			Expr: "size(nodes.probe.output.summary) / 0 > 1",
		}
		definition.Contract.IterationCap = 3
		createLoopViaHTTP(t, ctx, harness, definition)
		run := runLoopViaHTTP(t, ctx, harness, definition.Meta.Name)
		waitForLoopRunStatus(t, ctx, harness, run.ID, compozycontract.LoopRunStatusDone)

		events := readLoopRunSSEUntil(
			t,
			ctx,
			harness,
			loopRunEventsPath(harness.WorkspaceID, run.ID, 0),
			func(events []loopRunSSEEvent) bool {
				return loopSSEKinds(events).Contains(
					string(compozycontract.LoopRunEventPredicateDiagnostic),
				)
			},
		)
		assertLoopSSEPayloadContains(
			t,
			events,
			compozycontract.LoopRunEventPredicateDiagnostic,
			"predicate_evaluation_failed",
		)
		assertLoopSSEPayloadContains(
			t,
			events,
			compozycontract.LoopRunEventPredicateDiagnostic,
			"contract.stop_when",
		)
	})

	t.Run("Should exhaust a Loop with a false stop_when at its authored cap", func(t *testing.T) {
		t.Parallel()

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		definition := loopEventsDefinition()
		definition.Meta.Name = "loop-authored-cap"
		definition.Contract.StopWhen = dsl.StopWhenSpec{Expr: "generation == 0"}
		definition.Contract.IterationCap = 1
		definition.Graph.Nodes = []dsl.Node{{
			ID: "probe", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
			Params: dsl.NodeParams{"map": map[string]any{"status": map[string]any{"value": "completed"}}},
		}}
		createLoopViaHTTP(t, ctx, harness, definition)

		inspectJSON, stderr, err := harness.CLI.Run(
			ctx, "loop", "inspect", "--name", definition.Meta.Name, "--workspace", harness.WorkspaceRoot, "-o", "json",
		)
		if err != nil {
			t.Fatalf("loop inspect error = %v stderr=%s", err, stderr)
		}
		var inspect compozycontract.LoopResponse
		if err := json.Unmarshal([]byte(inspectJSON), &inspect); err != nil {
			t.Fatalf("decode loop inspect: %v", err)
		}
		effective := inspect.Loop.EffectiveConfig
		if effective == nil || effective.IterationCap != 1 ||
			effective.Sources["/iteration_cap"] != looppkg.EffectiveConfigSourceDefinition {
			t.Fatalf("loop inspect effective config = %#v, want cap 1 from definition", effective)
		}

		run := runLoopViaHTTP(t, ctx, harness, definition.Meta.Name)
		if run.IterationCap != effective.IterationCap {
			t.Fatalf("admitted run cap = %d, want inspect cap %d", run.IterationCap, effective.IterationCap)
		}
		waitForLoopRunStatus(t, ctx, harness, run.ID, compozycontract.LoopRunStatusExhausted)
		_, stderr, err = harness.CLI.Run(
			ctx, "loop", "configure", "--name", definition.Meta.Name, "--workspace", harness.WorkspaceRoot,
			"--set", "iteration_cap=2",
		)
		if err != nil {
			t.Fatalf("loop configure error = %v stderr=%s", err, stderr)
		}
		overridden := runLoopViaHTTP(t, ctx, harness, definition.Meta.Name)
		if overridden.IterationCap != 2 {
			t.Fatalf("run with stored override cap = %d, want 2", overridden.IterationCap)
		}
		waitForLoopRunStatus(t, ctx, harness, overridden.ID, compozycontract.LoopRunStatusExhausted)
		overrideStatus := readLoopRunDetailViaHTTP(t, ctx, harness, overridden.ID)
		if overrideStatus.Run.Generation != 2 ||
			overrideStatus.EffectiveConfig.Sources["/iteration_cap"] != looppkg.EffectiveConfigSourceLoopConfig {
			t.Fatalf("overridden run exhausted at generation %d with cap from %q, want 2 from loop_config",
				overrideStatus.Run.Generation, overrideStatus.EffectiveConfig.Sources["/iteration_cap"])
		}

		statusJSON, stderr, err := harness.CLI.Run(
			ctx, "loop", "status", "--run-id", run.ID, "--workspace", harness.WorkspaceRoot, "-o", "json",
		)
		if err != nil {
			t.Fatalf("loop status error = %v stderr=%s", err, stderr)
		}
		var status compozycontract.LoopRunResponse
		if err := json.Unmarshal([]byte(statusJSON), &status); err != nil {
			t.Fatalf("decode loop status: %v", err)
		}
		if status.Run.Status != compozycontract.LoopRunStatusExhausted || status.Run.Generation != 1 {
			t.Fatalf("run = %s at generation %d, want exhausted at 1", status.Run.Status, status.Run.Generation)
		}
		if status.Run.IterationCap != effective.IterationCap ||
			status.EffectiveConfig.IterationCap != effective.IterationCap ||
			status.EffectiveConfig.Sources["/iteration_cap"] != looppkg.EffectiveConfigSourceDefinition {
			t.Fatalf("original run cap = %d, effective cap = %d from %q, want cap %d from definition",
				status.Run.IterationCap, status.EffectiveConfig.IterationCap,
				status.EffectiveConfig.Sources["/iteration_cap"], effective.IterationCap)
		}
	})

	t.Run("Should resume a paused Loop into its next generation after restart", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)

		homePaths := e2etest.NewHomePaths(t)
		fixturePath := writeLoopControlRestartFixture(t)
		harnessOptions := e2etest.RuntimeHarnessOptions{
			HomePaths: homePaths,
			Workspace: e2etest.WorkspaceSeedOptions{Root: filepath.Join(homePaths.HomeDir, "workspace")},
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  fixturePath,
				FixtureAgent: "loop_control_restart",
				AgentName:    "loop-control-restart-agent",
			}},
		}
		harness := e2etest.StartRuntimeHarness(t, &harnessOptions)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()

		definition := loopEventsDefinition()
		definition.Meta.Name = "loop-control-restart"
		definition.Meta.Description = "Runtime E2E probe for durable Loop resume."
		definition.Contract.StopWhen = dsl.StopWhenSpec{Expr: "generation > 1"}
		definition.Contract.IterationCap = 3
		definition.Graph.Nodes[0].Params["agent"] = "loop-control-restart-agent"
		definition.Graph.Nodes[0].Params["prompt"] = "loop control restart probe"
		createLoopViaHTTP(t, ctx, harness, definition)
		run := runLoopViaHTTP(t, ctx, harness, definition.Meta.Name)
		mutateLoopRunViaHTTP(t, ctx, harness, run.ID, "pause")
		waitForLoopRunStatus(t, ctx, harness, run.ID, compozycontract.LoopRunStatusPaused)

		stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
		if err := harness.Stop(stopCtx); err != nil {
			stopCancel()
			t.Fatalf("Stop runtime harness error = %v", err)
		}
		stopCancel()

		restarted := e2etest.StartRuntimeHarness(t, &harnessOptions)
		mutateLoopRunViaHTTP(t, ctx, restarted, run.ID, "resume")
		waitForLoopRunStatus(t, ctx, restarted, run.ID, compozycontract.LoopRunStatusDone)

		var detail compozycontract.LoopRunResponse
		path := "/api/workspaces/" + url.PathEscape(restarted.WorkspaceID) +
			"/loop-runs/" + url.PathEscape(run.ID)
		if err := restarted.HTTPJSON(ctx, http.MethodGet, path, nil, &detail); err != nil {
			t.Fatalf("HTTP get resumed loop error = %v", err)
		}
		if detail.Run.Generation != 2 {
			t.Fatalf("resumed loop generation = %d, want 2", detail.Run.Generation)
		}
	})

	t.Run("Should restore ordered awaited children after restart", func(t *testing.T) {
		t.Parallel()

		homePaths := e2etest.NewHomePaths(t)
		harnessOptions := e2etest.RuntimeHarnessOptions{
			HomePaths: homePaths,
			Workspace: e2etest.WorkspaceSeedOptions{Root: filepath.Join(homePaths.HomeDir, "workspace")},
		}
		harness := e2etest.StartRuntimeHarness(t, &harnessOptions)
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()

		createLoopViaHTTP(t, ctx, harness, awaitedChildHoldDefinition())
		createLoopViaHTTP(t, ctx, harness, awaitedParentProbeDefinition())
		parent := runLoopViaHTTP(t, ctx, harness, "await-parent-probe")
		beforeRestart, firstChildID := waitForAwaitedChildNode(
			t,
			ctx,
			harness,
			parent.ID,
			"first_child",
			1,
		)
		assertAwaitedParentNodeStatus(t, beforeRestart, "second_child", "pending")

		stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
		if err := harness.Stop(stopCtx); err != nil {
			stopCancel()
			t.Fatalf("Stop runtime harness error = %v", err)
		}
		stopCancel()

		restarted := e2etest.StartRuntimeHarness(t, &harnessOptions)
		afterRestart, restartedChildID := waitForAwaitedChildNode(
			t,
			ctx,
			restarted,
			parent.ID,
			"first_child",
			1,
		)
		if restartedChildID != firstChildID {
			t.Fatalf("restarted child id = %q, want original %q", restartedChildID, firstChildID)
		}
		assertAwaitedParentNodeStatus(t, afterRestart, "second_child", "pending")

		resumeLoopWaitViaHTTP(t, ctx, restarted, firstChildID, "hold")
		withSecondChild, secondChildID := waitForAwaitedChildNode(
			t,
			ctx,
			restarted,
			parent.ID,
			"second_child",
			2,
		)
		if secondChildID == firstChildID {
			t.Fatalf("second child id = first child id %q, want distinct run", secondChildID)
		}
		assertAwaitedParentNodeStatus(t, withSecondChild, "first_child", "succeeded")

		resumeLoopWaitViaHTTP(t, ctx, restarted, secondChildID, "hold")
		waitForLoopRunStatus(t, ctx, restarted, parent.ID, compozycontract.LoopRunStatusDone)
		children := awaitedChildRunsViaHTTP(t, ctx, restarted)
		if len(children) != 2 {
			t.Fatalf("terminal child runs = %d, want 2", len(children))
		}
		for _, child := range children {
			if child.Status != compozycontract.LoopRunStatusDone {
				t.Fatalf("terminal child %q status = %q, want done", child.ID, child.Status)
			}
		}
	})
}

func stopRuntimeHarness(t testing.TB, harness *e2etest.RuntimeHarness) {
	t.Helper()
	stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer stopCancel()
	if err := harness.Stop(stopCtx); err != nil {
		t.Fatalf("Stop runtime harness error = %v", err)
	}
}

func loopSettlementState(
	t testing.TB,
	ctx context.Context,
	databaseFile string,
	loopRunID string,
	executionID string,
) (int, string) {
	t.Helper()
	db, err := openDaemonTestGlobalDBAtPath(ctx, databaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB(inspect settlement) error = %v", err)
	}
	defer func() {
		if err := db.Close(ctx); err != nil {
			t.Fatalf("Close(inspect settlement DB) error = %v", err)
		}
	}()
	var live int
	if err := db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM loop_executions WHERE loop_run_id = ?
		AND status IN ('queued','claimed','starting','running','needs_attention')`, loopRunID).Scan(&live); err != nil {
		t.Fatalf("count live Loop executions error = %v", err)
	}
	var endedAt string
	if err := db.DB().QueryRowContext(ctx, `SELECT COALESCE(ended_at, '') FROM loop_executions WHERE id = ?`,
		executionID).Scan(&endedAt); err != nil {
		t.Fatalf("read settled execution ended_at error = %v", err)
	}
	return live, endedAt
}

func loopEventsDefinition() compozycontract.LoopDefinitionDocument {
	return compozycontract.LoopDefinitionDocument{
		APIVersion:  "compozy.loop/v1",
		Kind:        "Loop",
		Concurrency: "allow",
		Meta: dsl.Meta{
			Name:        "loop-events-probe",
			Description: "Runtime E2E probe for rich Loop run SSE events.",
			Catalog: dsl.CatalogMeta{
				UseWhen:  "Testing Loop run event streaming.",
				Keywords: []string{"test", "events"},
				Category: "Testing",
			},
		},
		Contract: dsl.Contract{
			Goal:             "Emit rich Loop run events.",
			DefinitionOfDone: "The probe action completes.",
			StopWhen:         dsl.StopWhenSpec{Expr: "nodes.probe.status == 'succeeded'"},
			IterationCap:     1,
			NoProgress:       dsl.NoProgress{Window: 2},
			Budget: dsl.Budget{
				Tokens:       0,
				WallClockSec: 0,
				OnExceeded:   dsl.BudgetExceededHalt,
			},
			ContractLifecycleState: &dsl.ContractLifecycleState{TerminalStates: []dsl.TerminalState{
				dsl.TerminalDone, dsl.TerminalFailed, dsl.TerminalBlocked, dsl.TerminalExhausted, dsl.TerminalStalled,
			}},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{{
				ID:    "probe",
				Class: dsl.NodeClassAction,
				Kind:  "run-agent",
				Params: map[string]any{
					"agent":  "loop-events-agent",
					"prompt": "loop event probe",
					"output_schema": map[string]any{
						"type":     "object",
						"required": []any{"summary", "message"},
						"properties": map[string]any{
							"summary": map[string]any{"type": "string"},
							"message": map[string]any{"type": "string"},
						},
					},
				},
			}},
		},
		DefinitionExtensionState: &dsl.DefinitionExtensionState{
			Start: []dsl.StartBinding{
				{Kind: "manual"},
				{Kind: "http"},
				{Kind: "uds"},
			},
		},
	}
}

func awaitedChildHoldDefinition() compozycontract.LoopDefinitionDocument {
	return compozycontract.LoopDefinitionDocument{
		APIVersion:  "compozy.loop/v1",
		Kind:        "Loop",
		Concurrency: "allow",
		Meta: dsl.Meta{
			Name:        "await-child-hold",
			Description: "Generic child Loop held by a durable wait.",
		},
		Contract: dsl.Contract{
			Goal:             "Hold a child run in a live state.",
			DefinitionOfDone: "The durable wait is released.",
			StopWhen:         dsl.StopWhenSpec{Expr: "nodes.hold.status == 'succeeded'"},
			IterationCap:     1,
			NoProgress:       dsl.NoProgress{Window: 2},
			Budget: dsl.Budget{
				OnExceeded: dsl.BudgetExceededHalt,
			},
			ContractLifecycleState: &dsl.ContractLifecycleState{TerminalStates: []dsl.TerminalState{
				dsl.TerminalDone, dsl.TerminalFailed, dsl.TerminalBlocked, dsl.TerminalExhausted, dsl.TerminalStalled,
			}},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{{
				ID:     "hold",
				Class:  dsl.NodeClassControl,
				Kind:   "wait",
				Params: map[string]any{"for": "10m"},
			}},
		},
		DefinitionExtensionState: &dsl.DefinitionExtensionState{
			Start: []dsl.StartBinding{{Kind: "manual"}, {Kind: "http"}},
		},
	}
}

func awaitedParentProbeDefinition() compozycontract.LoopDefinitionDocument {
	return compozycontract.LoopDefinitionDocument{
		APIVersion:  "compozy.loop/v1",
		Kind:        "Loop",
		Concurrency: "allow",
		Meta: dsl.Meta{
			Name:        "await-parent-probe",
			Description: "Generic parent with two sequential awaited child Loops.",
		},
		Contract: dsl.Contract{
			Goal:             "Run two child Loops in strict sequence.",
			DefinitionOfDone: "Both awaited child Loops finish in authored order.",
			StopWhen:         dsl.StopWhenSpec{Expr: "nodes.second_child.status == 'succeeded'"},
			IterationCap:     1,
			NoProgress:       dsl.NoProgress{Window: 2},
			Budget: dsl.Budget{
				OnExceeded: dsl.BudgetExceededHalt,
			},
			ContractLifecycleState: &dsl.ContractLifecycleState{TerminalStates: []dsl.TerminalState{
				dsl.TerminalDone, dsl.TerminalFailed, dsl.TerminalBlocked, dsl.TerminalExhausted, dsl.TerminalStalled,
			}},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "first_child",
					Class: dsl.NodeClassAction,
					Kind:  "run-loop",
					Params: map[string]any{
						"loop": "await-child-hold",
						"mode": "await",
					},
				},
				{
					ID:    "second_child",
					Class: dsl.NodeClassAction,
					Kind:  "run-loop",
					Params: map[string]any{
						"loop": "await-child-hold",
						"mode": "await",
					},
				},
			},
			Edges: []dsl.Edge{{From: "first_child", To: "second_child"}},
		},
		DefinitionExtensionState: &dsl.DefinitionExtensionState{
			Start: []dsl.StartBinding{{Kind: "manual"}, {Kind: "http"}},
		},
	}
}

func waitForAwaitedChildNode(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	parentRunID string,
	nodeID string,
	wantChildRuns int,
) (compozycontract.LoopRunResponse, string) {
	t.Helper()
	var detail compozycontract.LoopRunResponse
	var childRunID string
	waitForRuntimeCondition(t, "awaited child node "+nodeID, 20*time.Second, func() bool {
		childRunID = ""
		detail = readLoopRunDetailViaHTTP(t, ctx, harness, parentRunID)
		if detail.Run.Status != compozycontract.LoopRunStatusRunning {
			return false
		}
		for _, generation := range detail.Generations {
			for _, output := range generation.Outputs {
				if output.NodeID == nodeID && output.Status == "awaiting_child" {
					childRunID = output.ChildLoopRunID
				}
			}
		}
		return childRunID != "" && len(awaitedChildRunsViaHTTP(t, ctx, harness)) == wantChildRuns
	})
	return detail, childRunID
}

func awaitedChildRunsViaHTTP(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) []compozycontract.LoopRunPayload {
	t.Helper()
	var response compozycontract.LoopRunsResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/loop-runs"
	if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
		t.Fatalf("HTTP list loop runs error = %v", err)
	}
	children := make([]compozycontract.LoopRunPayload, 0, len(response.Runs))
	for _, run := range response.Runs {
		if run.LoopName == "await-child-hold" {
			children = append(children, run)
		}
	}
	return children
}

func assertAwaitedParentNodeStatus(
	t testing.TB,
	detail compozycontract.LoopRunResponse,
	nodeID string,
	want string,
) {
	t.Helper()
	for _, generation := range detail.Generations {
		for _, output := range generation.Outputs {
			if output.NodeID == nodeID {
				if output.Status != want {
					t.Fatalf("%s status = %q, want %q", nodeID, output.Status, want)
				}
				return
			}
		}
	}
	t.Fatalf("node %q missing from parent detail", nodeID)
}

func resumeLoopWaitViaHTTP(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
	nodeID string,
) {
	t.Helper()
	var response compozycontract.LoopMutationResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/loop-runs/" + url.PathEscape(runID) + "/nodes/" + url.PathEscape(nodeID) + "/resume"
	request := compozycontract.LoopNodeResumeRequest{Payload: json.RawMessage(`{}`)}
	if err := harness.HTTPJSON(ctx, http.MethodPost, path, request, &response); err != nil {
		t.Fatalf("HTTP resume loop wait error = %v", err)
	}
	if !response.OK {
		t.Fatalf("HTTP resume loop wait response = %#v, want ok", response)
	}
}

func writeLoopControlRestartFixture(t testing.TB) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "loop-control-restart-fixture.json")
	fixture := map[string]any{
		"version": 2,
		"agents": []map[string]any{{
			"name":        "loop_control_restart",
			"provider":    "acpmock",
			"permissions": "approve-all",
			"prompt":      "You are a deterministic Loop control restart worker.",
			"turns": []map[string]any{{
				"name": "loop-control-restart",
				"match": map[string]any{
					"turn_source": "user",
					"user_text":   "loop control restart probe",
				},
				"steps": []map[string]any{
					{
						"kind": "driver_control",
						"driver_control": map[string]any{
							"action":   "delay",
							"delay_ms": 750,
						},
					},
					{
						"kind": "assistant",
						"text": "```json\n{\"summary\":\"control generation complete\",\"message\":\"continue\"}\n```",
					},
				},
			}},
		}},
	}
	data, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatalf("marshal Loop control restart fixture error = %v", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write Loop control restart fixture error = %v", err)
	}
	return path
}

func createLoopViaHTTP(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	def compozycontract.LoopDefinitionDocument,
) {
	t.Helper()
	var response compozycontract.LoopResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/loops"
	if err := harness.HTTPJSON(
		ctx,
		http.MethodPost,
		path,
		compozycontract.CreateLoopRequest{Definition: &def},
		&response,
	); err != nil {
		t.Fatalf("HTTP create loop error = %v", err)
	}
	if response.Loop.Name != def.Meta.Name {
		t.Fatalf("created loop = %#v, want %q", response.Loop, def.Meta.Name)
	}
}

func waitForLoopCatalogEntry(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	name string,
) {
	t.Helper()
	waitForRuntimeCondition(t, "loop catalog entry "+name, 20*time.Second, func() bool {
		var response compozycontract.LoopsResponse
		path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/loops"
		if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
			return false
		}
		for _, item := range response.Loops {
			if item.Name == name {
				return true
			}
		}
		return false
	})
}

func runLoopViaHTTP(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	name string,
) compozycontract.LoopRunPayload {
	t.Helper()
	var response compozycontract.RunLoopResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/loops/" + url.PathEscape(name) + "/run"
	if err := harness.HTTPJSON(ctx, http.MethodPost, path, compozycontract.RunLoopRequest{}, &response); err != nil {
		t.Fatalf("HTTP run loop error = %v", err)
	}
	if response.Run == nil {
		t.Fatalf("HTTP run loop response = %#v, want run", response)
	}
	return *response.Run
}

func runLoopViaHTTPWithInputs(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	name string,
	inputs map[string]any,
) compozycontract.LoopRunPayload {
	t.Helper()
	var response compozycontract.RunLoopResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/loops/" + url.PathEscape(name) + "/run"
	request := compozycontract.RunLoopRequest{Inputs: inputs}
	if err := harness.HTTPJSON(ctx, http.MethodPost, path, request, &response); err != nil {
		t.Fatalf("HTTP run loop with inputs error = %v", err)
	}
	if response.Run == nil {
		t.Fatalf("HTTP run loop response = %#v, want run", response)
	}
	return *response.Run
}

func mutateLoopRunViaHTTP(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
	action string,
) {
	t.Helper()
	var response struct {
		OK bool `json:"ok"`
	}
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/loop-runs/" + url.PathEscape(runID) + "/" + url.PathEscape(action)
	if err := harness.HTTPJSON(ctx, http.MethodPost, path, nil, &response); err != nil {
		t.Fatalf("HTTP %s loop error = %v", action, err)
	}
	if !response.OK {
		t.Fatalf("HTTP %s loop response = %#v, want ok", action, response)
	}
}

func readLoopRunDetailViaHTTP(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
) compozycontract.LoopRunResponse {
	t.Helper()
	var response compozycontract.LoopRunResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/loop-runs/" + url.PathEscape(runID)
	if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
		t.Fatalf("HTTP get loop detail error = %v", err)
	}
	return response
}

func waitForLoopRunStatus(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
	want compozycontract.LoopRunStatus,
) {
	t.Helper()
	var lastRun compozycontract.LoopRunPayload
	var lastErr error
	waitBudget := 20 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		waitBudget = time.Until(deadline)
		if waitBudget <= 0 {
			t.Fatalf("context deadline already expired while waiting for loop run status %s", want)
		}
	}
	timer := time.NewTimer(waitBudget)
	defer timer.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var response compozycontract.LoopRunResponse
		path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/loop-runs/" + url.PathEscape(runID)
		if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
			lastErr = err
		} else {
			lastRun = response.Run
			lastErr = nil
			if response.Run.Status == want {
				return
			}
			if loopRunStatusTerminal(response.Run.Status) {
				logLoopRunTimeoutDebug(t, harness, runID, lastRun)
				t.Fatalf(
					"loop run reached terminal status %s while waiting for %s; run=%#v",
					response.Run.Status,
					want,
					response.Run,
				)
			}
		}
		select {
		case <-timer.C:
			logLoopRunTimeoutDebug(t, harness, runID, lastRun)
			t.Fatalf(
				"timed out waiting for loop run status %s; last status=%s run=%#v err=%v",
				want,
				lastRun.Status,
				lastRun,
				lastErr,
			)
		case <-ticker.C:
		}
	}
}

func loopRunStatusTerminal(status compozycontract.LoopRunStatus) bool {
	switch status {
	case compozycontract.LoopRunStatusDone,
		compozycontract.LoopRunStatusNoOp,
		compozycontract.LoopRunStatusBlocked,
		compozycontract.LoopRunStatusFailed,
		compozycontract.LoopRunStatusExhausted,
		compozycontract.LoopRunStatusStalled:
		return true
	default:
		return false
	}
}

func logLoopRunTimeoutDebug(
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	runID string,
	lastRun compozycontract.LoopRunPayload,
) {
	t.Helper()
	events := readLoopRunSSEForDuration(
		t,
		harness,
		loopRunEventsPath(harness.WorkspaceID, runID, 0),
		200*time.Millisecond,
	)
	t.Logf("loop run timeout status = %s, events = %v", lastRun.Status, compactLoopRunEvents(events))
	logPayload, err := os.ReadFile(harness.HomePaths.LogFile)
	if err != nil {
		t.Logf("loop run timeout daemon log error = %v", err)
		return
	}
	debugLines := make([]string, 0)
	for line := range strings.SplitSeq(string(logPayload), "\n") {
		if strings.Contains(line, `"msg":"httpapi: request"`) {
			continue
		}
		debugLines = append(debugLines, line)
	}
	const maxDebugLogBytes = 32 << 10
	debugLog := strings.Join(debugLines, "\n")
	if len(debugLog) > maxDebugLogBytes {
		debugLog = debugLog[len(debugLog)-maxDebugLogBytes:]
	}
	t.Logf("loop run timeout daemon log tail = %s", debugLog)
}

func compactLoopRunEvents(events []loopRunSSEEvent) []string {
	out := make([]string, 0, len(events))
	for _, event := range events {
		out = append(out, fmt.Sprintf("%d:%s:%s", event.Seq, event.Kind, string(event.Payload)))
	}
	return out
}

func loopRunEventsPath(workspaceID string, runID string, afterSeq int64) string {
	path := "/api/workspaces/" + url.PathEscape(workspaceID) + "/loop-runs/" + url.PathEscape(runID) + "/events"
	if afterSeq > 0 {
		path += "?after_sequence=" + strconv.FormatInt(afterSeq, 10)
	}
	return path
}

type loopRunSSEEvent struct {
	ID          string
	Event       string
	LoopRunID   string
	WorkspaceID string
	Seq         int64
	Kind        compozycontract.LoopRunEventKind
	Payload     json.RawMessage
}

func readLoopRunSSEUntil(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	path string,
	done func([]loopRunSSEEvent) bool,
) []loopRunSSEEvent {
	t.Helper()
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	events, err := streamLoopRunSSE(streamCtx, harness, path, func(events []loopRunSSEEvent) bool {
		if done(events) {
			cancel()
			return true
		}
		return false
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("streamLoopRunSSE(%q) error = %v", path, err)
	}
	if !done(events) {
		t.Fatalf("streamLoopRunSSE(%q) events = %#v, predicate not satisfied", path, events)
	}
	return events
}

func readLoopRunSSEForDuration(
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	path string,
	duration time.Duration,
) []loopRunSSEEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), duration)
	defer cancel()
	events, err := streamLoopRunSSE(ctx, harness, path, func([]loopRunSSEEvent) bool { return false })
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("streamLoopRunSSE(%q) error = %v", path, err)
	}
	return events
}

func streamLoopRunSSE(
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	path string,
	done func([]loopRunSSEEvent) bool,
) (events []loopRunSSEEvent, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, harness.HTTPURL(path), nil)
	if err != nil {
		return nil, err
	}
	resp, err := harness.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close loop SSE response body: %w", closeErr)
		}
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		payload, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, fmt.Errorf("read loop SSE failure response: %w", readErr)
		}
		return nil, fmt.Errorf("loop SSE status %d: %s", resp.StatusCode, bytes.TrimSpace(payload))
	}
	return readLoopRunSSERecords(resp.Body, done)
}

func assertLoopRunSSEStatus(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	path string,
	want int,
) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, harness.HTTPURL(path), nil)
	if err != nil {
		t.Fatalf("create Loop SSE request error = %v", err)
	}
	response, err := harness.HTTPClient.Do(req)
	if err != nil {
		t.Fatalf("request Loop SSE status error = %v", err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("close Loop SSE status body error = %v", closeErr)
		}
	}()
	if response.StatusCode != want {
		body, readErr := io.ReadAll(response.Body)
		if readErr != nil {
			t.Fatalf("read Loop SSE status body error = %v", readErr)
		}
		t.Fatalf("Loop SSE status = %d body=%s, want %d", response.StatusCode, bytes.TrimSpace(body), want)
	}
}

func readLoopRunSSERecords(
	reader io.Reader,
	done func([]loopRunSSEEvent) bool,
) ([]loopRunSSEEvent, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 1024), 1024*1024)
	events := make([]loopRunSSEEvent, 0, 8)
	var id string
	var name string
	var data strings.Builder
	flush := func() error {
		if data.Len() == 0 {
			id = ""
			name = ""
			return nil
		}
		event, err := decodeLoopRunSSEEvent(id, name, data.String())
		if err != nil {
			return err
		}
		events = append(events, event)
		id = ""
		name = ""
		data.Reset()
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flush(); err != nil {
				return events, err
			}
			if done(events) {
				return events, nil
			}
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "id":
			id = value
		case "event":
			name = value
		case "data":
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(value)
		}
	}
	if err := flush(); err != nil {
		return events, err
	}
	if err := scanner.Err(); err != nil {
		return events, err
	}
	return events, nil
}

func decodeLoopRunSSEEvent(id string, name string, raw string) (loopRunSSEEvent, error) {
	var payload compozycontract.LoopRunEventPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return loopRunSSEEvent{}, err
	}
	return loopRunSSEEvent{
		ID:          id,
		Event:       name,
		LoopRunID:   payload.LoopRunID,
		WorkspaceID: payload.WorkspaceID,
		Seq:         payload.Seq,
		Kind:        payload.Kind,
		Payload:     payload.Payload,
	}, nil
}

type loopEventKindSet map[string]struct{}

func loopSSEKinds(events []loopRunSSEEvent) loopEventKindSet {
	kinds := make(loopEventKindSet, len(events))
	for _, event := range events {
		kinds[event.Event] = struct{}{}
		kinds[string(event.Kind)] = struct{}{}
	}
	return kinds
}

func (s loopEventKindSet) Contains(kinds ...string) bool {
	for _, kind := range kinds {
		if _, ok := s[kind]; !ok {
			return false
		}
	}
	return true
}

func assertLoopSSEWorkspace(t testing.TB, events []loopRunSSEEvent, workspaceID string, runID string) {
	t.Helper()
	for _, event := range events {
		if event.ID != strconv.FormatInt(event.Seq, 10) {
			t.Fatalf("event id/seq = %q/%d, want matching SSE id", event.ID, event.Seq)
		}
		if event.Event != string(event.Kind) {
			t.Fatalf("event name/kind = %q/%q, want matching named SSE kind", event.Event, event.Kind)
		}
		if event.WorkspaceID != workspaceID || event.LoopRunID != runID {
			t.Fatalf("event workspace/run = %s/%s, want %s/%s", event.WorkspaceID, event.LoopRunID, workspaceID, runID)
		}
	}
}

func assertLoopSSEPayloadContains(
	t testing.TB,
	events []loopRunSSEEvent,
	kind compozycontract.LoopRunEventKind,
	fragment string,
) {
	t.Helper()
	matched := make([]loopRunSSEEvent, 0)
	for _, event := range events {
		if event.Kind != kind {
			continue
		}
		matched = append(matched, event)
		if strings.Contains(string(event.Payload), fragment) {
			return
		}
	}
	if len(matched) > 0 {
		t.Fatalf("%s payloads = %#v, want fragment %q", kind, matched, fragment)
	}
	t.Fatalf("events = %#v, want kind %s", events, kind)
}

func firstLoopEventSeq(
	t testing.TB,
	events []loopRunSSEEvent,
	kind compozycontract.LoopRunEventKind,
) int64 {
	t.Helper()
	for _, event := range events {
		if event.Kind == kind {
			return event.Seq
		}
	}
	t.Fatalf("events = %#v, want kind %s", events, kind)
	return 0
}
