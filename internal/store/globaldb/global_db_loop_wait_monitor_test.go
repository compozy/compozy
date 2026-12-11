package globaldb

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

// Invariant: only a monitor wait whose run, control, output status, and epoch all
// still agree is re-armed; a stale cell is never observed again.
func TestGlobalDBLoopWaitMonitorShouldListOnlyParkedWaits(t *testing.T) {
	t.Parallel()

	globalDB := openLoopTestGlobalDB(t, "ws-1")
	ctx := testutil.Context(t)
	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
	created, err := globalDB.CreateLoopRunForStart(
		ctx,
		testLoopRun("looprun-monitor-park", now, looppkg.StatusRunning),
		dsl.ConcurrencyAllow,
	)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart() error = %v", err)
	}
	spec := `{"kind":"pull_request","branch":"feature/ci","until":"checks_settled"}`
	if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO loop_generation_outputs (
		loop_run_id, generation, node_id, item_index, status, attempt, first_scheduled_at, epoch
	) VALUES (?, 1, 'ci_wait', 0, 'waiting', 1, ?, 1)`, created.ID, now); err != nil {
		t.Fatalf("seed monitor output error = %v", err)
	}
	if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO loop_node_waits (
		loop_run_id, generation, node_id, item_index, kind, claim_state, issued_epoch,
		monitor_spec_json, next_escalation_at, created_at
	) VALUES (?, 1, 'ci_wait', 0, 'monitor', 'waiting', 1, ?, ?, ?)`,
		created.ID, spec, now.Add(time.Hour), now); err != nil {
		t.Fatalf("seed monitor wait error = %v", err)
	}

	waits, err := globalDB.ListParkedMonitorWaits(ctx)
	if err != nil {
		t.Fatalf("ListParkedMonitorWaits() error = %v", err)
	}
	if len(waits) != 1 {
		t.Fatalf("parked monitor waits = %#v, want one", waits)
	}
	wait := waits[0]
	if wait.WorkspaceID != "ws-1" || wait.LoopRunID != string(created.ID) ||
		wait.Generation != 1 || wait.NodeID != "ci_wait" || wait.ItemIndex != 0 ||
		wait.IssuedEpoch != 1 || string(wait.Spec) != spec {
		t.Fatalf("parked monitor wait = %#v, want the seeded identity and spec", wait)
	}
	if wait.NextEscalationAt == nil || !wait.NextEscalationAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("parked monitor expiry = %v, want %s", wait.NextEscalationAt, now.Add(time.Hour))
	}

	nodeWaits, err := globalDB.ListNodeWaits(ctx, created.WorkspaceID, created.ID)
	if err != nil || len(nodeWaits) != 1 || string(nodeWaits[0].MonitorSpec) != spec {
		t.Fatalf("ListNodeWaits() = %#v, %v, want the persisted monitor spec", nodeWaits, err)
	}

	if _, err := globalDB.db.ExecContext(ctx, `UPDATE loop_generation_outputs SET status = 'succeeded'
		WHERE loop_run_id = ? AND generation = 1 AND node_id = 'ci_wait' AND item_index = 0`,
		created.ID); err != nil {
		t.Fatalf("resolve monitor output error = %v", err)
	}
	waits, err = globalDB.ListParkedMonitorWaits(ctx)
	if err != nil || len(waits) != 0 {
		t.Fatalf("parked monitor waits after settle = %#v, %v, want none", waits, err)
	}
}

// Invariant: a monitor wait whose node deadline passes routes through the authored
// expiry route and is no longer a candidate for re-arming.
func TestGlobalDBLoopWaitMonitorShouldExpireThroughDeclaredRoute(t *testing.T) {
	t.Parallel()

	globalDB := openLoopTestGlobalDB(t, "ws-1")
	ctx := testutil.Context(t)
	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
	created, err := globalDB.CreateLoopRunForStart(
		ctx, monitorWaitExpiryLoopRun("looprun-monitor-expiry", now), dsl.ConcurrencyAllow,
	)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart() error = %v", err)
	}
	completeInitialCoordinatorForParkedFixture(t, globalDB, created, now)
	nextEscalationAt := now.Add(time.Minute)
	seedLoopWaitCellForTest(
		t, globalDB, created, "ci_wait", 0, looppkg.NodeWaitKindMonitor, 1, nil, nil,
		&nextEscalationAt, now,
	)
	spec := `{"kind":"pull_request","branch":"feature/ci","until":"checks_settled"}`
	if _, err := globalDB.db.ExecContext(ctx, `UPDATE loop_node_waits SET monitor_spec_json = ?
		WHERE loop_run_id = ? AND generation = 1 AND node_id = 'ci_wait'`, spec, created.ID); err != nil {
		t.Fatalf("seed monitor spec error = %v", err)
	}
	if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO loop_generation_outputs (
		loop_run_id, generation, node_id, item_index, status, attempt, epoch
	) VALUES (?, 1, 'normal', 0, 'pending', 1, 0), (?, 1, 'ci_timeout', 0, 'pending', 1, 0)`,
		created.ID, created.ID); err != nil {
		t.Fatalf("insert monitor route outputs error = %v", err)
	}
	if _, err := globalDB.EscalateDueLoopWaitsPage(
		ctx, now.Add(2*time.Minute), looppkg.WaitEscalationCursor{}, 10,
	); err != nil {
		t.Fatalf("EscalateDueLoopWaitsPage() error = %v", err)
	}
	var claimState, claimedByKind, claimedByID, outputStatus, outputRef string
	if err := globalDB.db.QueryRowContext(ctx, `SELECT wait.claim_state, wait.claimed_by_kind,
		wait.claimed_by_id, output.status, output.output_ref FROM loop_node_waits AS wait
		JOIN loop_generation_outputs AS output ON output.loop_run_id = wait.loop_run_id
		 AND output.generation = wait.generation AND output.node_id = wait.node_id
		 AND output.item_index = wait.item_index
		WHERE wait.loop_run_id = ? AND wait.node_id = 'ci_wait'`, created.ID).
		Scan(&claimState, &claimedByKind, &claimedByID, &outputStatus, &outputRef); err != nil {
		t.Fatalf("read expired monitor wait error = %v", err)
	}
	if claimState != string(looppkg.WaitClaimResumed) || claimedByKind != "expiry" ||
		claimedByID != "ci_timeout" || outputStatus != "succeeded" ||
		outputRef != looppkg.WaitExpiryRouteOutputRef("ci_timeout") {
		t.Fatalf("expired monitor wait = %s/%s/%s output %s/%s, want expiry route ci_timeout",
			claimState, claimedByKind, claimedByID, outputStatus, outputRef)
	}
	waits, err := globalDB.ListParkedMonitorWaits(ctx)
	if err != nil || len(waits) != 0 {
		t.Fatalf("parked monitor waits after expiry = %#v, %v, want none", waits, err)
	}
}

// A result arriving at the deadline must atomically take the expiry route.
func TestGlobalDBLoopWaitMonitorShouldExpireWhenLateResultArrives(t *testing.T) {
	t.Parallel()

	globalDB := openLoopTestGlobalDB(t, "ws-1")
	ctx := testutil.Context(t)
	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
	created, err := globalDB.CreateLoopRunForStart(
		ctx, monitorWaitExpiryLoopRun("looprun-monitor-late-result", now), dsl.ConcurrencyAllow,
	)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart() error = %v", err)
	}
	completeInitialCoordinatorForParkedFixture(t, globalDB, created, now)
	nextEscalationAt := now.Add(time.Minute)
	seedLoopWaitCellForTest(
		t, globalDB, created, "ci_wait", 0, looppkg.NodeWaitKindMonitor, 1, nil, nil,
		&nextEscalationAt, now,
	)
	spec := `{"kind":"pull_request","branch":"feature/ci","until":"checks_settled"}`
	if _, err := globalDB.db.ExecContext(ctx, `UPDATE loop_node_waits SET monitor_spec_json = ?
		WHERE loop_run_id = ? AND generation = 1 AND node_id = 'ci_wait'`, spec, created.ID); err != nil {
		t.Fatalf("seed monitor spec error = %v", err)
	}
	if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO loop_generation_outputs (
		loop_run_id, generation, node_id, item_index, status, attempt, epoch
	) VALUES (?, 1, 'normal', 0, 'pending', 1, 0), (?, 1, 'ci_timeout', 0, 'pending', 1, 0)`,
		created.ID, created.ID); err != nil {
		t.Fatalf("insert monitor route outputs error = %v", err)
	}
	result, err := globalDB.ResumeWait(ctx, looppkg.WaitResumeMutation{
		WorkspaceID: created.WorkspaceID, RunID: created.ID, Generation: 1,
		NodeID: "ci_wait", ItemIndex: 0, Payload: []byte(`{"status":"settled"}`),
		ClaimedByKind: "monitor", ClaimedByID: "late-result", AdmissionAttempts: 1,
		RequestedAt: nextEscalationAt,
	})
	if err != nil || result.Won {
		t.Fatalf("late ResumeWait() = %#v, %v, want expiry to win", result, err)
	}
	if result.Wait.ClaimState != looppkg.WaitClaimResumed || result.Wait.ClaimedByKind != "expiry" ||
		result.Wait.ClaimedByID != "ci_timeout" || result.Wait.NextEscalationAt != nil {
		t.Fatalf("late ResumeWait() wait = %#v, want the committed expiry provenance", result.Wait)
	}

	var claimState, claimedByKind, claimedByID, outputStatus, outputRef string
	if err := globalDB.db.QueryRowContext(ctx, `SELECT wait.claim_state, wait.claimed_by_kind,
		wait.claimed_by_id, output.status, output.output_ref FROM loop_node_waits AS wait
		JOIN loop_generation_outputs AS output ON output.loop_run_id = wait.loop_run_id
		 AND output.generation = wait.generation AND output.node_id = wait.node_id
		 AND output.item_index = wait.item_index
		WHERE wait.loop_run_id = ? AND wait.node_id = 'ci_wait'`, created.ID).
		Scan(&claimState, &claimedByKind, &claimedByID, &outputStatus, &outputRef); err != nil {
		t.Fatalf("read expired monitor wait error = %v", err)
	}
	if claimState != string(looppkg.WaitClaimResumed) || claimedByKind != "expiry" ||
		claimedByID != "ci_timeout" || outputStatus != "succeeded" ||
		outputRef != looppkg.WaitExpiryRouteOutputRef("ci_timeout") {
		t.Fatalf("expired monitor wait = %s/%s/%s output %s/%s, want expiry route ci_timeout",
			claimState, claimedByKind, claimedByID, outputStatus, outputRef)
	}
	waits, err := globalDB.ListParkedMonitorWaits(ctx)
	if err != nil || len(waits) != 0 {
		t.Fatalf("parked monitor waits after expiry = %#v, %v, want none", waits, err)
	}
}

func monitorWaitExpiryLoopRun(id string, at time.Time) looppkg.Run {
	source := `{"apiVersion":"compozy.loop/v1","kind":"Loop","meta":{"name":"delivery","version":1},"contract":{"goal":"test","definition_of_done":"done","iteration_cap":7,"no_progress":{"window":1},"budget":{"tokens":100,"wall_clock_sec":3600}},"graph":{"nodes":[{"id":"ci_wait","class":"control","kind":"wait","params":{"monitor":{"kind":"pull_request","branch":"feature/ci","until":"checks_settled"},"expires":{"after":"1m","route":"ci_timeout"}}},{"id":"normal","class":"action","kind":"transform","params":{"map":{"path":{"value":"normal"}}}},{"id":"ci_timeout","class":"action","kind":"transform","params":{"map":{"path":{"value":"timeout"}}}}],"edges":[{"from":"ci_wait","to":"normal"},{"from":"ci_wait","to":"ci_timeout"}]}}`
	definition, err := dsl.Parse([]byte(source))
	if err != nil {
		panic(fmt.Sprintf("parse monitor expiry Loop definition: %v", err))
	}
	resolved, err := looppkg.NewCompiler().Compile(definition)
	if err != nil {
		panic(fmt.Sprintf("compile monitor expiry Loop definition: %v", err))
	}
	effective, err := looppkg.ResolveEffectiveConfig(
		resolved, looppkg.DefaultLoopDefaults(), nil, looppkg.LoopConfig{},
	)
	if err != nil {
		panic(fmt.Sprintf("resolve monitor expiry Loop config: %v", err))
	}
	snapshot, digest, err := looppkg.BuildExecutedDefinitionSnapshot(resolved, effective)
	if err != nil {
		panic(fmt.Sprintf("build monitor expiry executed definition snapshot: %v", err))
	}
	run := looppkg.Run{
		ID: looppkg.RunID(id), WorkspaceID: "ws-1", LoopName: "delivery", Status: looppkg.StatusRunning,
		ReattemptStrategy: looppkg.ReattemptFailedOnly, CreatedAt: at, StartedAt: at,
		LastProgressAt: at, DefinitionVersion: resolved.DefinitionVersion,
		DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		StartMetadata: map[string]any{}, IterationCap: 7, BudgetOnExceeded: dsl.BudgetExceededHalt,
		ProfileID: storepkg.DefaultProfileID,
		Origin:    &looppkg.RunOrigin{Kind: looppkg.RunOriginCatalog}, Inputs: map[string]any{"request": "42"},
	}
	run.SetActiveHumanCriteria(json.RawMessage(`[]`))
	return run
}
