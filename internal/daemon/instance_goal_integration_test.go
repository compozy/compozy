//go:build integration && !windows

package daemon

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// IT-013. An ordinary session can own a live Goal before it becomes the main session.
func testAdoptedGoalReplacement(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f, ws := bootLinkedGoalDaemon(t)
	if _, err := f.db.SetSchedulerPaused(ctx, "operator", "observe adoption"); err != nil {
		t.Fatal(err)
	}
	main, err := f.manager.Create(ctx, &session.CreateOpts{AgentName: "subagent-test", Workspace: ws})
	if err != nil {
		t.Fatal(err)
	}
	f.instance = agentinstance.Instance{WorkspaceID: ws, MainSessionID: main.ID}
	first := f.command(t, session.GoalCommand{Verb: "set", Objective: "Before adoption"})
	if first.Outcome != session.GoalOutcomeStarted || first.Snapshot == nil || !first.Snapshot.Live {
		t.Fatalf("initial Goal = %+v", first)
	}
	f.instance, err = f.db.Instances().Adopt(ctx, agentinstance.Instance{
		ProfileID: main.ProfileID, WorkspaceID: ws, AgentName: "subagent-test",
		PermissionCeiling: string(mustWorkLogCeiling(t, main.Info().Workspace)), CreatedByKind: "human",
	}, main.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	cmd := session.GoalCommand{Verb: "set", Objective: "After adoption", RequestKey: "replace-original"}
	if got := f.command(t, cmd); got.ReasonCode == nil || *got.ReasonCode != session.GoalReasonReplaceRequired {
		t.Fatalf("set during adoption = %+v", got)
	}
	cmd.Verb, cmd.ExpectedRunID = "replace", "stale"
	if got := f.command(t, cmd); got.ReasonCode == nil || *got.ReasonCode != session.GoalReasonReplaceStale {
		t.Fatalf("stale replacement = %+v", got)
	}
	cmd.ExpectedRunID = first.Snapshot.RunID
	assertAdoptedGoalOrder(t, f)
	got := f.command(t, cmd)
	if got.Outcome != session.GoalOutcomeReplaced || got.ReplacedRunID == nil ||
		*got.ReplacedRunID != cmd.ExpectedRunID {
		t.Fatalf("replacement = %+v", got)
	}
	snapshot := got.Snapshot
	if snapshot == nil || !snapshot.Live || snapshot.GoalSessionID == "" ||
		snapshot.GoalSessionID == main.ID || snapshot.OriginSessionID != snapshot.GoalSessionID {
		t.Fatalf("replacement session = %+v", snapshot)
	}
	replay := f.command(t, cmd)
	if replay.Outcome != got.Outcome || replay.ReplacedRunID == nil || *replay.ReplacedRunID != cmd.ExpectedRunID ||
		replay.Snapshot == nil || replay.Snapshot.RunID != got.Snapshot.RunID {
		t.Fatalf("replay = %+v", replay)
	}
	old, err := f.db.GetLoopRun(ctx, looppkg.WorkspaceID(ws), looppkg.RunID(cmd.ExpectedRunID))
	if err != nil || old.Status != looppkg.StatusCanceled {
		t.Fatalf("original Goal = %+v, %v", old, err)
	}
	var original, linked int
	err = f.db.DB().QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE origin_session_id=?),
 count(*) FILTER (WHERE goal_link_id<>'') FROM loop_runs WHERE workspace_id=? AND origin_kind='session'`,
		main.ID, ws).Scan(&original, &linked)
	if err != nil || original != 1 || linked != 1 {
		t.Fatalf("main runs=%d linked runs=%d err=%v", original, linked, err)
	}
}

// Reject a cancellation without a reservation or a new run while the main still has a live Goal.
func assertAdoptedGoalOrder(t *testing.T, f *linkedGoalDaemon) {
	t.Helper()
	_, err := f.db.DB().ExecContext(t.Context(), `CREATE TRIGGER goal_requires_reservation
 BEFORE UPDATE OF status ON loop_runs WHEN NEW.status='canceled' AND OLD.goal_link_id=''
 AND NOT EXISTS (SELECT 1 FROM agent_instance_goals WHERE state='reserved'
 AND json_extract(start_json,'$.replaces_run_id')=OLD.id)
 BEGIN SELECT RAISE(ABORT,'missing replacement reservation'); END;
 CREATE TRIGGER goal_requires_retirement BEFORE INSERT ON loop_runs WHEN NEW.goal_link_id<>''
 AND EXISTS (SELECT 1 FROM loop_runs WHERE origin_kind='session' AND goal_link_id='' AND status<>'canceled')
 BEGIN SELECT RAISE(ABORT,'original Goal still live'); END;`)
	if err != nil {
		t.Fatal(err)
	}
}

func startGoalAfterClockCorrection(t *testing.T, f *linkedGoalDaemon, first string) string {
	t.Helper()
	ctx := t.Context()
	// Simulate an earlier clock that was one hour ahead. History must stay chronological.
	_, err := f.db.DB().ExecContext(ctx, "UPDATE agent_instance_goals SET created_at=? WHERE run_id=?",
		store.FormatTimestamp(time.Now().UTC().Add(time.Hour)), first)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.start(t, "api", "second"); err != nil {
		t.Fatal(err)
	}
	second := f.command(t, session.GoalCommand{Verb: "status"}).Snapshot
	if second == nil || !second.Live || second.RunID == first {
		t.Fatalf("second = %+v", second)
	}
	history, err := f.db.Instances().Goals(ctx, f.instance.ID, 2, 0)
	if err != nil || len(history) != 2 || history[0].RunID != first || history[1].RunID != second.RunID {
		t.Fatalf("chronological history = %+v, %v", history, err)
	}
	return second.RunID
}

func testArchivedGoalRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newLinkedGoalDaemon(t, false)
	if err := f.start(t, "api", "first"); err != nil {
		t.Fatal(err)
	}
	first := f.command(t, session.GoalCommand{Verb: "stop"})
	if first.Outcome != session.GoalOutcomeStopped || first.Snapshot == nil {
		t.Fatalf("first Goal = %+v", first)
	}
	second := startGoalAfterClockCorrection(t, f, first.Snapshot.RunID)
	// Stop between archive persistence and the lifecycle callback.
	if err := f.manager.Stop(ctx, f.instance.MainSessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Instances().Archive(ctx, f.instance.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.api.recoverInstanceGoals(ctx); err != nil {
		t.Fatal(err)
	}
	assertArchivedGoalStopped(t, f, second)
}

func assertArchivedGoalStopped(t *testing.T, f *linkedGoalDaemon, id string) {
	t.Helper()
	run, err := f.db.GetLoopRun(t.Context(), looppkg.WorkspaceID(f.instance.WorkspaceID), looppkg.RunID(id))
	if err != nil || run.Status != looppkg.StatusCanceled {
		t.Fatalf("archived Goal = %+v, %v", run, err)
	}
}
