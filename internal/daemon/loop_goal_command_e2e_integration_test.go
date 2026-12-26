//go:build integration && !windows

package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	actorpkg "github.com/compozy/compozy/internal/actor"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	loopdsl "github.com/compozy/compozy/internal/loop/dsl"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const goalCommandTestIterationCap = 7

// Controls fence the next turn and interrupt held work; the public daemon Goal suite owns this contract.
func TestDaemonGoalControlHeldTurn(t *testing.T) {
	acpmock.RequireDriver(t)
	homePaths := e2etest.NewHomePaths(t)
	options := goalCommandRuntimeOptions(t, homePaths, t.TempDir())
	harness := e2etest.StartRuntimeHarness(t, &options)
	for _, operation := range []string{"pause", "stop", "clear", "session-stop"} {
		t.Run("Should settle a held turn on "+operation, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			target := createFixtureBackedSession(t, ctx, harness, "goal-controls", "goal-control-"+operation)
			status, started := callGoalCommandUDS(ctx, t, harness, target.ID, "/goal Hold until controlled")
			if status != http.StatusAccepted || started.Snapshot == nil {
				t.Fatalf("start = %d %#v", status, started)
			}
			held := waitForGoalTurns(
				ctx,
				t,
				harness,
				started.Snapshot.RunID,
				func(page compozycontract.GoalTurnPage) bool {
					return len(page.Turns) == 1 && page.Turns[0].ResultStatus == nil
				},
			)
			waitForGoalProviderEvent(ctx, t, harness, target.ID, held.Turns[0].PromptID, acp.EventTypeAgentMessage)
			if operation == "session-stop" {
				if err := harness.StopSession(ctx, target.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				status, result := callGoalCommandUDS(ctx, t, harness, target.ID, "/goal "+operation)
				if status != http.StatusOK || result.Outcome == compozycontract.GoalOutcomeError {
					t.Fatalf("%s = %d %#v", operation, status, result)
				}
			}
			if operation == "pause" || operation == "session-stop" {
				waitForGoalSnapshot(ctx, t, harness, target.ID, func(snapshot *compozycontract.GoalSnapshot) bool {
					return snapshot != nil && snapshot.RunStatus == compozycontract.LoopRunStatusPaused && snapshot.Live
				})
			}
			page := waitForGoalTurns(
				ctx,
				t,
				harness,
				started.Snapshot.RunID,
				func(page compozycontract.GoalTurnPage) bool {
					return len(page.Turns) == 1 && page.Turns[0].ResultStatus != nil
				},
			)
			if page.Turns[0].EndedAt == nil {
				t.Fatal("controlled turn lost its terminal")
			}
			waitForGoalProviderEvent(ctx, t, harness, target.ID, held.Turns[0].PromptID, "terminal")
			if operation == "session-stop" {
				status, rejected := callGoalCommandUDS(ctx, t, harness, target.ID, "/goal resume")
				if status < 400 || rejected.Outcome != compozycontract.GoalOutcomeError {
					t.Fatalf("stopped session resumed Goal: %d %#v", status, rejected)
				}
				if _, err := harness.PromptSession(
					ctx,
					target.ID,
					"Reopen the conversation; keep the Goal paused.",
				); err != nil {
					t.Fatal(err)
				}
				_, attached := callGoalCommandUDS(ctx, t, harness, target.ID, "/goal status")
				if attached.Snapshot == nil || attached.Snapshot.RunStatus != compozycontract.LoopRunStatusPaused {
					t.Fatalf("session attach resumed its Goal: %#v", attached)
				}
			}
			if operation == "pause" || operation == "session-stop" {
				status, resumed := callGoalCommandUDS(ctx, t, harness, target.ID, "/goal resume")
				if status != http.StatusOK || resumed.Outcome != compozycontract.GoalOutcomeResumed {
					t.Fatalf("resume = %d %#v", status, resumed)
				}
				completed := waitForGoalSnapshot(
					ctx,
					t,
					harness,
					target.ID,
					func(snapshot *compozycontract.GoalSnapshot) bool {
						return snapshot != nil && snapshot.RunStatus == compozycontract.LoopRunStatusDone
					},
				)
				turns := waitForGoalTurns(
					ctx,
					t,
					harness,
					completed.RunID,
					func(page compozycontract.GoalTurnPage) bool {
						return len(page.Turns) == 2 && page.Turns[1].EndedAt != nil
					},
				)
				assertMonotonicGoalTurns(t, turns)
			}
			if operation == "stop" {
				waitForGoalSnapshot(ctx, t, harness, target.ID, func(snapshot *compozycontract.GoalSnapshot) bool {
					return snapshot != nil && !snapshot.Live &&
						snapshot.RunStatus == compozycontract.LoopRunStatusCanceled
				})
			}
		})
	}
}

func waitForGoalProviderEvent(ctx context.Context, t *testing.T, harness *e2etest.RuntimeHarness,
	sessionID, promptID, eventType string) {
	t.Helper()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		response, err := harness.SessionEvents(ctx, sessionID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range response.Events {
			if event.TurnID == promptID && (event.Type == eventType ||
				(eventType == "terminal" && (event.Type == acp.EventTypeDone || event.Type == acp.EventTypeError))) {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("provider event %s missing for %s: %v", eventType, promptID, ctx.Err())
		case <-ticker.C:
		}
	}
}

func TestDaemonE2EGoalCommandsShouldSurviveControlsDisconnectAndRestart(t *testing.T) {
	acpmock.RequireDriver(t)

	homePaths := e2etest.NewHomePaths(t)
	workspaceRoot := t.TempDir()
	options := goalCommandRuntimeOptions(t, homePaths, workspaceRoot)
	harness := e2etest.StartRuntimeHarness(t, &options)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	// Subtests 1-5 share one runtime and are intentionally sequential; the restart subtest owns its own runtime.
	t.Run("Should retry rejected Goal turns through approval", func(t *testing.T) {
		rejectionSessionID, rejectionSnapshot := runRejectedGoalToApproval(ctx, t, harness)
		run, err := getGoalLoopRun(ctx, harness, rejectionSnapshot.RunID)
		if err != nil {
			t.Fatalf("read Goal run: %v", err)
		}
		if got := run.Run.IterationCap; got != goalCommandTestIterationCap {
			t.Fatalf("Goal generation cap = %d, want workspace cap %d", got, goalCommandTestIterationCap)
		}
		audit, err := listGoalRuntimeSessions(ctx, harness)
		if err != nil {
			t.Fatal(err)
		}
		for _, judge := range audit.Sessions {
			if judge.AgentName != "goal-rejections" {
				continue
			}
			if judge.Lineage == nil || judge.Lineage.ParentSessionID != rejectionSessionID ||
				judge.Lineage.SpawnRole != "" || judge.Lineage.Kind != "provenance" || judge.StopReason != store.StopCompleted || (judge.Escalated != nil && *judge.Escalated) {
				t.Fatalf("judge ownership/completion = %#v", judge)
			}
		}
		var defaultPage compozycontract.SessionCatalogResponse
		if err := harness.UDSJSON(
			ctx,
			http.MethodGet,
			"/api/sessions?workspace_id="+url.QueryEscape(harness.WorkspaceID),
			nil,
			&defaultPage,
		); err != nil {
			t.Fatal(err)
		}
		for _, item := range defaultPage.Sessions {
			if item.Type == session.SessionTypeSystem {
				t.Fatalf("system session in default catalog: %#v", item)
			}
		}
	})

	t.Run("Should pause and resume at a durable boundary", func(t *testing.T) {
		pauseSession := createFixtureBackedSession(t, ctx, harness, "goal-pause", "goal-pause")
		startedStatus, started := callGoalCommandUDS(
			ctx,
			t,
			harness,
			pauseSession.ID,
			"/goal Pause and resume at a durable boundary",
		)
		if startedStatus != http.StatusAccepted || started.Outcome != compozycontract.GoalOutcomeStarted ||
			started.Snapshot == nil {
			t.Fatalf("pause Goal start = status:%d result:%#v", startedStatus, started)
		}
		pauseStatus, paused := callGoalCommandUDS(ctx, t, harness, pauseSession.ID, "/goal pause")
		if pauseStatus != http.StatusOK || paused.Outcome != compozycontract.GoalOutcomePaused {
			t.Fatalf("pause Goal command = status:%d result:%#v", pauseStatus, paused)
		}
		waitForGoalSnapshot(ctx, t, harness, pauseSession.ID, func(goal *compozycontract.GoalSnapshot) bool {
			return goal != nil && goal.RunStatus == compozycontract.LoopRunStatusPaused
		})
		resumeStatus, resumed := callGoalCommandUDS(ctx, t, harness, pauseSession.ID, "/goal resume")
		if resumeStatus != http.StatusOK || resumed.Outcome != compozycontract.GoalOutcomeResumed {
			t.Fatalf("resume paused Goal command = status:%d result:%#v", resumeStatus, resumed)
		}
		pauseCompleted := waitForGoalSnapshot(
			ctx,
			t,
			harness,
			pauseSession.ID,
			func(goal *compozycontract.GoalSnapshot) bool {
				return goal != nil && goal.RunStatus == compozycontract.LoopRunStatusDone
			},
		)
		pauseTurns := waitForGoalTurns(
			ctx,
			t,
			harness,
			pauseCompleted.RunID,
			func(page compozycontract.GoalTurnPage) bool {
				return len(page.Turns) >= 1 && page.Turns[len(page.Turns)-1].ResultStatus != nil
			},
		)
		assertMonotonicGoalTurns(t, pauseTurns)
		waitForStoppedGoalJudgeSessions(ctx, t, harness, "goal-pause", pauseSession.ID, countGoalVerdicts(pauseTurns))
	})

	t.Run("Should recover from refusal through explicit approval", func(t *testing.T) {
		approvalSession := createFixtureBackedSession(t, ctx, harness, "goal-approval", "goal-approval")
		approvalStartStatus, approvalStart := callGoalCommandUDS(
			ctx,
			t,
			harness,
			approvalSession.ID,
			"/goal Recover from a refused turn through an explicit approval grant",
		)
		if approvalStartStatus != http.StatusAccepted || approvalStart.Snapshot == nil {
			current, currentErr := harness.GetSession(ctx, approvalSession.ID)
			t.Fatalf(
				"approval Goal start = status:%d outcome:%q reason:%v snapshot:%#v current:%#v current_error:%v",
				approvalStartStatus,
				approvalStart.Outcome,
				goalReasonValue(approvalStart.ReasonCode),
				approvalStart.Snapshot,
				current,
				currentErr,
			)
		}
		waitForGoalSnapshot(ctx, t, harness, approvalSession.ID, func(goal *compozycontract.GoalSnapshot) bool {
			return goal != nil && goal.RunStatus == compozycontract.LoopRunStatusNeedsApproval
		})
		grantStatus, granted := callGoalCommandUDS(ctx, t, harness, approvalSession.ID, "/goal resume")
		if grantStatus != http.StatusOK || granted.Outcome != compozycontract.GoalOutcomeResumed {
			t.Fatalf("approval grant command = status:%d result:%#v", grantStatus, granted)
		}
		approvalCompleted := waitForGoalSnapshot(
			ctx,
			t,
			harness,
			approvalSession.ID,
			func(goal *compozycontract.GoalSnapshot) bool {
				return goal != nil && goal.RunStatus == compozycontract.LoopRunStatusDone
			},
		)
		approvalTurns := waitForGoalTurns(
			ctx,
			t,
			harness,
			approvalCompleted.RunID,
			func(page compozycontract.GoalTurnPage) bool {
				return len(page.Turns) >= 2 && page.Turns[len(page.Turns)-1].ResultStatus != nil
			},
		)
		assertMonotonicGoalTurns(t, approvalTurns)
		waitForStoppedGoalJudgeSessions(ctx, t, harness, "goal-approval", approvalSession.ID, 1)
	})

	// Invariant: session Stop pauses a Goal; removal cancels it and retains the independent run audit.
	// Owner: daemon lifecycle integration; canonical public Goal commands E2E suite.
	t.Run("Should pause on stop and cancel on removal through independent public reads", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			remove bool
		}{{"Should pause on stop before removal", false}, {"Should cancel on removal before manual cancellation", true}} {
			t.Run(tc.name, func(t *testing.T) {
				target := createFixtureBackedSession(t, ctx, harness, "goal-clear", "goal-lifecycle")
				status, started := callGoalCommandUDS(
					ctx,
					t,
					harness,
					target.ID,
					"/goal Keep working until I stop this session",
				)
				if status != http.StatusAccepted || started.Snapshot == nil {
					t.Fatalf("start = %d %#v", status, started)
				}
				path := "/api/workspaces/" + url.PathEscape(
					harness.WorkspaceID,
				) + "/sessions/" + url.PathEscape(
					target.ID,
				)
				if tc.remove {
					if err := harness.UDSJSON(ctx, http.MethodDelete, path, nil, nil); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := harness.StopSession(ctx, target.ID); err != nil {
						t.Fatal(err)
					}
					snapshot := waitForGoalSnapshot(
						ctx,
						t,
						harness,
						target.ID,
						func(goal *compozycontract.GoalSnapshot) bool {
							return goal != nil && goal.RunStatus == compozycontract.LoopRunStatusPaused && goal.Live
						},
					)
					if snapshot.Status == "active" {
						t.Fatalf("stopped session kept an active Goal: %#v", snapshot)
					}
					var queue compozycontract.SessionInputListResponse
					if err := harness.UDSJSON(ctx, http.MethodGet, path+"/prompt/queue", nil, &queue); err != nil {
						t.Fatal(err)
					}
					if len(queue.Inputs) != 0 {
						t.Fatalf("stopped session queue = %#v", queue)
					}
					if err := harness.UDSJSON(ctx, http.MethodDelete, path, nil, nil); err != nil {
						t.Fatalf("delete persisted stopped Goal session: %v", err)
					}
				}
				runPath := "/api/workspaces/" + url.PathEscape(
					harness.WorkspaceID,
				) + "/loop-runs/" + started.Snapshot.RunID
				runBeforeCancel, err := getGoalLoopRun(ctx, harness, started.Snapshot.RunID)
				if err != nil {
					t.Fatal(err)
				}
				if runBeforeCancel.Run.Status != compozycontract.LoopRunStatusCanceled {
					t.Fatalf("stop/remove did not cancel the run independently: %#v", runBeforeCancel)
				}
				for range 2 {
					if err := harness.UDSJSON(
						ctx,
						http.MethodPost,
						runPath+"/cancel",
						map[string]string{"reason": "Stop requested"},
						nil,
					); err != nil {
						t.Fatal(err)
					}
				}
				run, err := getGoalLoopRun(ctx, harness, started.Snapshot.RunID)
				if err != nil {
					t.Fatal(err)
				}
				if run.Run.Status != compozycontract.LoopRunStatusCanceled {
					t.Fatalf("run after stop/remove = %#v", run)
				}
			})
		}
	})

	t.Run("Should clear an active Goal without a late turn", func(t *testing.T) {
		clearSession := createFixtureBackedSession(t, ctx, harness, "goal-clear", "goal-clear")
		clearStartStatus, clearStart := callGoalCommandUDS(
			ctx,
			t,
			harness,
			clearSession.ID,
			"/goal Keep one prompt active until an explicit clear",
		)
		if clearStartStatus != http.StatusAccepted || clearStart.Snapshot == nil {
			current, currentErr := harness.GetSession(ctx, clearSession.ID)
			t.Fatalf(
				"clear Goal start = status:%d outcome:%q reason:%v snapshot:%#v current:%#v current_error:%v",
				clearStartStatus,
				clearStart.Outcome,
				goalReasonValue(clearStart.ReasonCode),
				clearStart.Snapshot,
				current,
				currentErr,
			)
		}
		clearRunID := clearStart.Snapshot.RunID
		waitForGoalTurns(ctx, t, harness, clearRunID, func(page compozycontract.GoalTurnPage) bool {
			return len(page.Turns) == 1 && page.Turns[0].ResultStatus == nil
		})
		waitForActiveGoalJudgeSession(ctx, t, harness, "goal-clear", clearSession.ID)
		staleStatus, stale := callGoalCommandUDS(
			ctx,
			t,
			harness,
			clearSession.ID,
			"/goal replace stale-run-id Replace the wrong Run",
		)
		if staleStatus != http.StatusConflict || stale.Outcome != compozycontract.GoalOutcomeError ||
			stale.ReasonCode == nil || *stale.ReasonCode != compozycontract.GoalReasonReplaceStale ||
			stale.Snapshot == nil || stale.Snapshot.RunID != clearRunID {
			t.Fatalf("stale replacement result = status:%d result:%#v", staleStatus, stale)
		}
		clearStatus, cleared := callGoalCommandUDS(ctx, t, harness, clearSession.ID, "/goal clear")
		if clearStatus != http.StatusOK || cleared.Outcome != compozycontract.GoalOutcomeCleared ||
			cleared.Snapshot != nil {
			t.Fatalf("clear active Goal result = status:%d result:%#v", clearStatus, cleared)
		}
		clearedProjection, err := getGoalSnapshot(ctx, harness, clearSession.ID)
		if err != nil {
			t.Fatalf("get cleared Goal snapshot error = %v", err)
		}
		if clearedProjection.Goal != nil {
			t.Fatalf("cleared Goal projection = %#v, want nil", clearedProjection.Goal)
		}
		clearedTurns := waitForGoalTurns(ctx, t, harness, clearRunID, func(page compozycontract.GoalTurnPage) bool {
			return len(page.Turns) == 1 && page.Turns[0].ResultStatus != nil
		})
		if clearedTurns.Turns[0].ResultStatus == nil || clearedTurns.Turns[0].ReasonCode != nil ||
			clearedTurns.Turns[0].VerdictOutcome != nil {
			t.Fatalf("cleared judging turn = %#v, want completed work without a stale verdict", clearedTurns.Turns[0])
		}
		clearedRun := waitForClearedGoalRun(ctx, t, harness, clearRunID)
		if clearedRun.Run.Status != compozycontract.LoopRunStatusFailed {
			t.Fatalf("cleared Loop Run status = %q, want failed", clearedRun.Run.Status)
		}
		afterClear, err := getGoalTurns(ctx, harness, clearRunID)
		if err != nil {
			t.Fatalf("get Goal turns after clear fence error = %v", err)
		}
		if len(afterClear.Turns) != len(clearedTurns.Turns) {
			t.Fatalf("Goal turns after clear = %d, want stable %d", len(afterClear.Turns), len(clearedTurns.Turns))
		}
		waitForStoppedGoalJudgeSessions(ctx, t, harness, "goal-clear", clearSession.ID, 1)
		judgePage, err := listGoalRuntimeSessions(ctx, harness)
		if err != nil {
			t.Fatalf("list stopped Goal judge sessions error = %v", err)
		}
		judgeSessions := goalJudgeSessions(judgePage.Sessions)
		clearJudgeCount := 0
		for _, item := range judgeSessions {
			if !isGoalJudgeSessionForParent(item, "goal-clear", clearSession.ID) {
				continue
			}
			clearJudgeCount++
			if item.State != session.StateStopped || item.StopReason != store.StopUserCanceled {
				t.Fatalf("cleared Goal judge session = %#v, want user-canceled stopped audit", item)
			}
		}
		if clearJudgeCount != 1 {
			t.Fatalf("cleared Goal judge count = %d, want 1", clearJudgeCount)
		}
	})

	stopSharedCtx, stopSharedCancel := context.WithTimeout(t.Context(), 10*time.Second)
	if err := harness.Stop(stopSharedCtx); err != nil {
		stopSharedCancel()
		t.Fatalf("Stop(shared Goal runtime before restart subtest) error = %v", err)
	}
	stopSharedCancel()

	t.Run("Should preserve Goal snapshot and turns across restart", func(t *testing.T) {
		restartCtx, restartCancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer restartCancel()

		restartHome := e2etest.NewHomePaths(t)
		restartWorkspace := t.TempDir()
		restartOptions := goalCommandRuntimeOptions(t, restartHome, restartWorkspace)
		beforeRestart := e2etest.StartRuntimeHarness(t, &restartOptions)

		rejectionSessionID, rejectionSnapshot := runRejectedGoalToApproval(restartCtx, t, beforeRestart)
		judgePage, err := listGoalRuntimeSessions(restartCtx, beforeRestart)
		if err != nil {
			t.Fatalf("list Goal judge sessions before restart error = %v", err)
		}
		judgeSessionIDsBeforeRestart := goalJudgeSessionIDs(judgePage.Sessions)
		if len(judgeSessionIDsBeforeRestart) != 3 {
			t.Fatalf("Goal judge session count before restart = %d (%#v), want 3",
				len(judgeSessionIDsBeforeRestart), judgeSessionIDsBeforeRestart)
		}

		stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
		if err := beforeRestart.Stop(stopCtx); err != nil {
			stopCancel()
			t.Fatalf("Stop(before Goal restart) error = %v", err)
		}
		stopCancel()

		restarted := e2etest.StartRuntimeHarness(t, &restartOptions)
		restartedSnapshot := waitForGoalSnapshot(
			restartCtx,
			t,
			restarted,
			rejectionSessionID,
			func(goal *compozycontract.GoalSnapshot) bool {
				return goal != nil && goal.RunID == rejectionSnapshot.RunID &&
					goal.RunStatus == compozycontract.LoopRunStatusDone
			},
		)
		if restartedSnapshot.TurnsUsed != 3 || restartedSnapshot.LastVerdict == nil ||
			restartedSnapshot.LastVerdict.Outcome != "approved" {
			t.Fatalf("restarted Goal snapshot = %#v", restartedSnapshot)
		}
		restartedTurns, err := getGoalTurns(restartCtx, restarted, rejectionSnapshot.RunID)
		if err != nil {
			t.Fatalf("get restarted Goal turns error = %v", err)
		}
		assertGoalJudgeOutcomes(t, restartedTurns, []string{"rejected", "rejected", "approved"})
		assertGoalTurnsCLIParity(restartCtx, t, restarted, restartedTurns, rejectionSnapshot.RunID)
		waitForGoalJudgeSessionIDs(restartCtx, t, restarted, judgeSessionIDsBeforeRestart)
		// Invariant: persisted stopped history with a completed Goal survives restart and can be deleted.
		// Owner: public daemon lifecycle E2E; the same fixture retains independent Loop audit history.
		path := "/api/workspaces/" + url.PathEscape(restarted.WorkspaceID) + "/sessions/" + rejectionSessionID
		var queue compozycontract.SessionInputListResponse
		if err := restarted.HTTPJSON(restartCtx, http.MethodGet, path+"/prompt/queue", nil, &queue); err != nil {
			t.Fatal(err)
		}
		if len(queue.Inputs) != 0 {
			t.Fatalf("restarted stopped queue = %#v", queue)
		}
		if err := restarted.HTTPJSON(restartCtx, http.MethodDelete, path, nil, nil); err != nil {
			t.Fatalf("delete restarted stopped session: %v", err)
		}
		request, err := http.NewRequestWithContext(restartCtx, http.MethodGet, restarted.HTTPURL(path), nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := restarted.HTTPClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		if err := response.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("deleted session status = %d, want 404", response.StatusCode)
		}
		retained, err := getGoalTurns(restartCtx, restarted, rejectionSnapshot.RunID)
		if err != nil {
			t.Fatal(err)
		}
		assertGoalJudgeOutcomes(t, retained, []string{"rejected", "rejected", "approved"})
	})
}

func runRejectedGoalToApproval(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
) (string, compozycontract.GoalSnapshot) {
	t.Helper()
	rejectionSession := createFixtureBackedSession(t, ctx, harness, "goal-rejections", "goal-rejections")
	status := startGoalThroughHTTPAndDisconnect(
		ctx,
		t,
		harness,
		rejectionSession.ID,
		"Complete after two evidence-backed revisions",
	)
	if status != http.StatusAccepted {
		t.Fatalf("HTTP disconnected Goal start status = %d, want %d", status, http.StatusAccepted)
	}
	rejectionSnapshot := waitForGoalSnapshot(
		ctx,
		t,
		harness,
		rejectionSession.ID,
		func(goal *compozycontract.GoalSnapshot) bool {
			if goal != nil && goal.RunStatus == compozycontract.LoopRunStatusNeedsApproval {
				events, eventsErr := harness.SessionEvents(ctx, rejectionSession.ID)
				t.Fatalf(
					"rejection Goal unexpectedly requires approval: snapshot=%#v cause=%v events=%#v events_error=%v",
					*goal,
					goalReasonValue(goal.Cause),
					events.Events,
					eventsErr,
				)
			}
			return goal != nil && goal.RunStatus == compozycontract.LoopRunStatusDone && goal.Status == "complete"
		},
	)
	rejectionTurns := waitForGoalTurns(
		ctx,
		t,
		harness,
		rejectionSnapshot.RunID,
		func(page compozycontract.GoalTurnPage) bool {
			return len(page.Turns) == 3 && page.Turns[2].ResultStatus != nil
		},
	)
	assertGoalJudgeOutcomes(t, rejectionTurns, []string{"rejected", "rejected", "approved"})
	waitForStoppedGoalJudgeSessions(ctx, t, harness, "goal-rejections", rejectionSession.ID, 3)
	return rejectionSession.ID, rejectionSnapshot
}

func goalCommandRuntimeOptions(
	t testing.TB,
	homePaths compozyconfig.HomePaths,
	workspaceRoot string,
) e2etest.RuntimeHarnessOptions {
	t.Helper()
	fixturePath := mockFixturePath(t, "goal_command_fixture.json")
	agents := []struct {
		fixture string
		name    string
	}{
		{fixture: "goal_rejections", name: "goal-rejections"},
		{fixture: "goal_pause", name: "goal-pause"},
		{fixture: "goal_approval", name: "goal-approval"},
		{fixture: "goal_clear", name: "goal-clear"},
		{fixture: "goal_controls", name: "goal-controls"},
	}
	mockAgents := make([]e2etest.MockAgentSpec, 0, len(agents))
	for _, agent := range agents {
		mockAgents = append(mockAgents, e2etest.MockAgentSpec{
			FixturePath: fixturePath, FixtureAgent: agent.fixture, AgentName: agent.name,
		})
	}
	return e2etest.RuntimeHarnessOptions{
		HomePaths:  homePaths,
		MockAgents: mockAgents,
		Workspace: e2etest.WorkspaceSeedOptions{
			Root: workspaceRoot,
			Files: map[string]string{
				filepath.Join(compozyconfig.DirName, compozyconfig.ConfigName): fmt.Sprintf(`
[loops.defaults.delivery]
iteration_cap = %d

[loops.defaults.delivery.runtime_defaults.judge]
model = "goal-e2e-judge"
`, goalCommandTestIterationCap),
			},
		},
		StartTimeout: 30 * time.Second,
	}
}

func goalSessionPromptPath(harness *e2etest.RuntimeHarness, sessionID string) string {
	return "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/sessions/" + url.PathEscape(strings.TrimSpace(sessionID)) + "/prompt"
}

func startGoalThroughHTTPAndDisconnect(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	objective string,
) int {
	t.Helper()
	messageID, err := store.NewID("msg")
	if err != nil {
		t.Fatalf("generate disconnected Goal message id error = %v", err)
	}
	idempotencyKey, err := store.NewID("idem")
	if err != nil {
		t.Fatalf("generate disconnected Goal idempotency key error = %v", err)
	}
	payload, err := json.Marshal(compozycontract.SendPromptRequest{
		Message:        "/goal " + strings.TrimSpace(objective),
		MessageID:      messageID,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		t.Fatalf("marshal disconnected Goal start error = %v", err)
	}
	requestCtx, cancel := context.WithCancel(ctx)
	request, err := http.NewRequestWithContext(
		requestCtx,
		http.MethodPost,
		harness.HTTPURL(goalSessionPromptPath(harness, sessionID)),
		bytes.NewReader(payload),
	)
	if err != nil {
		cancel()
		t.Fatalf("create disconnected Goal start request error = %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := harness.HTTPClient.Do(request)
	if err != nil {
		cancel()
		t.Fatalf("send disconnected Goal start request error = %v", err)
	}
	if response.StatusCode != http.StatusAccepted {
		body, readErr := io.ReadAll(response.Body)
		closeErr := response.Body.Close()
		cancel()
		if err := errors.Join(readErr, closeErr); err != nil {
			t.Fatalf("read failed Goal start response error = %v", err)
		}
		t.Fatalf("HTTP Goal start status = %d; body=%s", response.StatusCode, body)
	}
	cancel()
	if err := response.Body.Close(); err != nil {
		t.Fatalf("close disconnected Goal start response error = %v", err)
	}
	return response.StatusCode
}

func callGoalCommandUDS(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	command string,
) (int, compozycontract.GoalCommandResult) {
	t.Helper()
	messageID, err := store.NewID("msg")
	if err != nil {
		t.Fatalf("generate Goal command message id error = %v", err)
	}
	idempotencyKey, err := store.NewID("idem")
	if err != nil {
		t.Fatalf("generate Goal command idempotency key error = %v", err)
	}
	payload, err := json.Marshal(compozycontract.SendPromptRequest{
		Message:        strings.TrimSpace(command),
		MessageID:      messageID,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		t.Fatalf("marshal Goal command error = %v", err)
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		harness.UDSURL(goalSessionPromptPath(harness, sessionID)),
		bytes.NewReader(payload),
	)
	if err != nil {
		t.Fatalf("create Goal command request error = %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := harness.UDSClient.Do(request)
	if err != nil {
		t.Fatalf("send Goal command request error = %v", err)
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatalf("read Goal command response error = %v", err)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("Goal command content type = %q, want application/json", contentType)
	}
	var result compozycontract.SendPromptResultResponse
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode Goal command result error = %v; body=%s", err, body)
	}
	if result.Prompt.Status != "goal" || result.Prompt.Goal == nil || result.Prompt.Goal.Outcome == "" {
		t.Fatalf("Goal command returned no structured result; status=%d body=%s", response.StatusCode, body)
	}
	if strings.TrimSpace(result.Prompt.MessageID) == "" || strings.TrimSpace(result.Prompt.IdempotencyKey) == "" {
		t.Fatalf("Goal command returned no durable identity; status=%d body=%s", response.StatusCode, body)
	}
	return response.StatusCode, *result.Prompt.Goal
}

func getGoalSnapshot(
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) (compozycontract.SessionGoalResponse, error) {
	var response compozycontract.SessionGoalResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/sessions/" + url.PathEscape(strings.TrimSpace(sessionID)) + "/goal"
	err := harness.UDSJSON(ctx, http.MethodGet, path, nil, &response)
	return response, err
}

func getGoalTurns(
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
) (compozycontract.GoalTurnPage, error) {
	var response compozycontract.GoalTurnPage
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/loop-runs/" + url.PathEscape(strings.TrimSpace(runID)) + "/turns"
	err := harness.UDSJSON(ctx, http.MethodGet, path, nil, &response)
	return response, err
}

func getGoalLoopRun(
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
) (compozycontract.LoopRunResponse, error) {
	var response compozycontract.LoopRunResponse
	path := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/loop-runs/" + url.PathEscape(strings.TrimSpace(runID))
	err := harness.UDSJSON(ctx, http.MethodGet, path, nil, &response)
	return response, err
}

func listGoalRuntimeSessions(
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) (compozycontract.SessionCatalogResponse, error) {
	var response compozycontract.SessionCatalogResponse
	path := "/api/sessions?workspace_id=" + url.QueryEscape(harness.WorkspaceID) + "&limit=100&type=system"
	err := harness.UDSJSON(ctx, http.MethodGet, path, nil, &response)
	return response, err
}

func isGoalJudgeSessionForParent(
	item compozycontract.SessionPayload,
	agentName string,
	parentSessionID string,
) bool {
	return item.Type == session.SessionTypeSystem &&
		strings.HasPrefix(item.Name, "loop gate ") &&
		item.AgentName == agentName &&
		item.Lineage != nil &&
		item.Lineage.ParentSessionID == parentSessionID
}

func waitForStoppedGoalJudgeSessions(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	agentName string,
	parentSessionID string,
	want int,
) {
	t.Helper()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var last []compozycontract.SessionPayload
	var lastErr error
	for {
		page, err := listGoalRuntimeSessions(ctx, harness)
		if err == nil {
			last = last[:0]
			for _, item := range page.Sessions {
				if !isGoalJudgeSessionForParent(item, agentName, parentSessionID) {
					continue
				}
				last = append(last, item)
			}
			if len(last) == want && allGoalJudgeSessionsStopped(last) {
				return
			}
			lastErr = nil
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			t.Fatalf(
				"wait for stopped Goal judge session context error = %v; agent=%s parent=%s last=%#v err=%v",
				ctx.Err(),
				agentName,
				parentSessionID,
				last,
				lastErr,
			)
		case <-deadline.C:
			t.Fatalf(
				"timed out waiting for stopped Goal judge sessions; agent=%s parent=%s want=%d last=%#v err=%v",
				agentName,
				parentSessionID,
				want,
				last,
				lastErr,
			)
		case <-ticker.C:
		}
	}
}

func waitForActiveGoalJudgeSession(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	agentName string,
	parentSessionID string,
) {
	t.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var last []compozycontract.SessionPayload
	var lastErr error
	for {
		page, err := listGoalRuntimeSessions(ctx, harness)
		if err == nil {
			last = last[:0]
			for _, item := range page.Sessions {
				if isGoalJudgeSessionForParent(item, agentName, parentSessionID) {
					last = append(last, item)
					if item.State == session.StateActive {
						return
					}
				}
			}
			lastErr = nil
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			t.Fatalf(
				"wait for active Goal judge context error = %v; agent=%s parent=%s last=%#v err=%v",
				ctx.Err(),
				agentName,
				parentSessionID,
				last,
				lastErr,
			)
		case <-deadline.C:
			t.Fatalf(
				"timed out waiting for active Goal judge; agent=%s parent=%s last=%#v err=%v",
				agentName,
				parentSessionID,
				last,
				lastErr,
			)
		case <-ticker.C:
		}
	}
}

func allGoalJudgeSessionsStopped(sessions []compozycontract.SessionPayload) bool {
	for _, item := range sessions {
		if item.State != session.StateStopped {
			return false
		}
	}
	return true
}

func waitForGoalJudgeSessionIDs(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	want []string,
) {
	t.Helper()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var last []string
	var lastStopped bool
	var lastErr error
	for {
		page, err := listGoalRuntimeSessions(ctx, harness)
		if err == nil {
			judges := goalJudgeSessions(page.Sessions)
			last = goalJudgeSessionIDs(judges)
			lastStopped = allGoalJudgeSessionsStopped(judges)
			if slices.Equal(last, want) && lastStopped {
				return
			}
			lastErr = nil
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			t.Fatalf(
				"wait for stable stopped Goal judge sessions context error = %v; want=%#v last=%#v stopped=%t err=%v",
				ctx.Err(),
				want,
				last,
				lastStopped,
				lastErr,
			)
		case <-deadline.C:
			t.Fatalf(
				"timed out waiting for stable stopped Goal judge sessions; want=%#v last=%#v stopped=%t err=%v",
				want,
				last,
				lastStopped,
				lastErr,
			)
		case <-ticker.C:
		}
	}
}

func goalJudgeSessions(sessions []compozycontract.SessionPayload) []compozycontract.SessionPayload {
	judges := make([]compozycontract.SessionPayload, 0, len(sessions))
	for _, item := range sessions {
		if item.Type == session.SessionTypeSystem && strings.HasPrefix(item.Name, "loop gate ") {
			judges = append(judges, item)
		}
	}
	return judges
}

func goalJudgeSessionIDs(sessions []compozycontract.SessionPayload) []string {
	judges := goalJudgeSessions(sessions)
	ids := make([]string, 0, len(judges))
	for _, item := range judges {
		ids = append(ids, item.ID)
	}
	slices.Sort(ids)
	return ids
}

func waitForClearedGoalRun(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	runID string,
) compozycontract.LoopRunResponse {
	t.Helper()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var last compozycontract.LoopRunResponse
	var lastErr error
	for {
		last, lastErr = getGoalLoopRun(ctx, harness, runID)
		if lastErr == nil && last.Run.Status == compozycontract.LoopRunStatusFailed {
			return last
		}
		select {
		case <-ctx.Done():
			t.Fatalf("wait for cleared Goal run context error = %v; last=%#v err=%v", ctx.Err(), last, lastErr)
		case <-deadline.C:
			t.Fatalf("timed out waiting for cleared Goal run; last=%#v err=%v", last, lastErr)
		case <-ticker.C:
		}
	}
}

func waitForGoalSnapshot(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	predicate func(*compozycontract.GoalSnapshot) bool,
) compozycontract.GoalSnapshot {
	t.Helper()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var last compozycontract.SessionGoalResponse
	var lastErr error
	for {
		last, lastErr = getGoalSnapshot(ctx, harness, sessionID)
		if lastErr == nil && predicate(last.Goal) {
			return *last.Goal
		}
		select {
		case <-ctx.Done():
			t.Fatalf(
				"wait for Goal snapshot context error = %v; last=%#v; last_error=%v",
				ctx.Err(),
				goalSnapshotValue(last),
				lastErr,
			)
		case <-deadline.C:
			t.Fatalf(
				"timed out waiting for Goal snapshot; last=%#v; last_error=%v",
				goalSnapshotValue(last),
				lastErr,
			)
		case <-ticker.C:
		}
	}
}

func goalSnapshotValue(response compozycontract.SessionGoalResponse) any {
	if response.Goal == nil {
		return nil
	}
	return map[string]any{"snapshot": *response.Goal, "cause": goalReasonValue(response.Goal.Cause)}
}

func goalReasonValue(reason *compozycontract.GoalReasonCode) any {
	if reason == nil {
		return nil
	}
	return *reason
}

func waitForGoalTurns(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	runID string,
	predicate func(compozycontract.GoalTurnPage) bool,
) compozycontract.GoalTurnPage {
	t.Helper()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var last compozycontract.GoalTurnPage
	var lastErr error
	for {
		last, lastErr = getGoalTurns(ctx, harness, runID)
		if lastErr == nil && predicate(last) {
			return last
		}
		select {
		case <-ctx.Done():
			t.Fatalf("wait for Goal turns context error = %v; last=%#v; last_error=%v", ctx.Err(), last, lastErr)
		case <-deadline.C:
			t.Fatalf("timed out waiting for Goal turns; last=%#v; last_error=%v", last, lastErr)
		case <-ticker.C:
		}
	}
}

func assertGoalJudgeOutcomes(t testing.TB, page compozycontract.GoalTurnPage, want []string) {
	t.Helper()
	if len(page.Turns) != len(want) {
		t.Fatalf("Goal turn count = %d, want %d: %#v", len(page.Turns), len(want), page)
	}
	for index, outcome := range want {
		if page.Turns[index].VerdictOutcome == nil || string(*page.Turns[index].VerdictOutcome) != outcome {
			t.Fatalf("Goal turn %d verdict = %#v, want %q", index+1, page.Turns[index].VerdictOutcome, outcome)
		}
	}
	assertMonotonicGoalTurns(t, page)
}

func countGoalVerdicts(page compozycontract.GoalTurnPage) int {
	count := 0
	for _, turn := range page.Turns {
		if turn.VerdictOutcome != nil {
			count++
		}
	}
	return count
}

func assertMonotonicGoalTurns(t testing.TB, page compozycontract.GoalTurnPage) {
	t.Helper()
	type streamKey struct {
		generation int64
		nodeID     string
		itemIndex  int
	}
	var previousSeq int64
	lastTurnByStream := make(map[streamKey]int)
	for index, turn := range page.Turns {
		key := streamKey{generation: turn.Generation, nodeID: turn.NodeID, itemIndex: turn.ItemIndex}
		expectedTurn := lastTurnByStream[key] + 1
		if turn.Seq <= previousSeq || turn.Turn != expectedTurn {
			t.Fatalf("Goal turn ordering changed at %d: %#v", index, page.Turns)
		}
		previousSeq = turn.Seq
		lastTurnByStream[key] = turn.Turn
	}
}

func assertGoalTurnsCLIParity(
	ctx context.Context,
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	want compozycontract.GoalTurnPage,
	runID string,
) {
	t.Helper()
	var jsonPage compozycontract.GoalTurnPage
	if err := harness.CLI.RunJSON(
		ctx,
		&jsonPage,
		"loop",
		"turns",
		"--workspace",
		harness.WorkspaceID,
		"--run",
		runID,
		"-o",
		"json",
	); err != nil {
		t.Fatalf("CLI Goal turns JSON error = %v", err)
	}
	if len(jsonPage.Turns) != len(want.Turns) {
		t.Fatalf("CLI Goal turns JSON = %#v, want parity with %#v", jsonPage, want)
	}
	if len(jsonPage.Turns) > 0 && jsonPage.Turns[0].Seq != want.Turns[0].Seq {
		t.Fatalf("CLI Goal turns JSON = %#v, want parity with %#v", jsonPage, want)
	}
	stdout, stderr, err := harness.CLI.Run(
		ctx,
		"loop",
		"turns",
		"--workspace",
		harness.WorkspaceID,
		"--run",
		runID,
		"-o",
		"jsonl",
	)
	if err != nil {
		t.Fatalf("CLI Goal turns JSONL error = %v; stderr=%s", err, strings.TrimSpace(stderr))
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != len(want.Turns) {
		t.Fatalf("CLI Goal turns JSONL lines = %d, want %d; stdout=%s", len(lines), len(want.Turns), stdout)
	}
	for index, line := range lines {
		var turn compozycontract.GoalTurn
		if err := json.Unmarshal([]byte(line), &turn); err != nil {
			t.Fatalf("decode CLI Goal turn JSONL line %d error = %v; line=%s", index, err, line)
		}
		if turn.Seq != want.Turns[index].Seq || turn.PromptID != want.Turns[index].PromptID {
			t.Fatalf("CLI Goal turn JSONL line %d = %#v, want %#v", index, turn, want.Turns[index])
		}
	}
}

// IT-032 invariant: a native terminal observed before managed settlement survives
// daemon/runtime shutdown and database reopen with the exact executor-issued ID.
// Owner: daemon managed Goal persistence; canonical Goal command integration suite.
func TestGoalCompactionRestart(t *testing.T) {
	t.Run("Should recover an inflight ticket once after reopening the daemon and session store", func(t *testing.T) {
		// Serial: integrationHomePaths uses t.Setenv.
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		command := acpmock.BuildCommand(
			acpmock.RequireDriver(t),
			mockFixturePath(t, "native_compaction_fixture.json"),
			"compaction-claude",
			filepath.Join(t.TempDir(), "restart-driver.jsonl"),
		)
		fixture := newLoopGoalManagedRuntimeFixture(
			t,
			"restart-compaction",
			nil,
			withGoalRuntimeProviderCommand(command),
		)
		baseline, err := fixture.manager.Prompt(ctx, fixture.binding.SessionID, "baseline")
		if err != nil {
			t.Fatal(err)
		}
		drainHarnessIntegrationEvents(baseline)
		connection, ok := fixture.goalStore.(interface{ DB() *sql.DB })
		if !ok {
			t.Fatal("Goal store lacks real SQL connection")
		}
		// The managed fixture begins after generation 1 dispatch; persist its live
		// Goal output so boot sees the same active worker as the checkpoint.
		_, err = connection.DB().ExecContext(ctx, `INSERT INTO loop_generation_outputs
		 (loop_run_id, generation, node_id, item_index, status, execution_id)
		 VALUES (?, 1, 'converge', 0, 'running', ?)`, string(fixture.run.ID), fixture.taskRunID)
		if err != nil {
			t.Fatal(err)
		}
		// Fail only the durable terminal write. Native ACP/event persistence remains real.
		// Both terminal and ambiguity writes must fail, leaving the same dispatched ticket.
		_, err = connection.DB().
			ExecContext(ctx, `CREATE TRIGGER interrupt_goal_terminal BEFORE UPDATE OF terminal_at ON session_input_queue
   WHEN NEW.owner_kind = 'goal' AND OLD.terminal_at IS NULL AND NEW.terminal_at IS NOT NULL
   BEGIN SELECT RAISE(ABORT, 'restart before managed settlement'); END`)
		if err != nil {
			t.Fatal(err)
		}
		node := compileManagedGoalDefinition(t, "restart-compaction", fixture.agentName, "restart-compaction").Definition.Graph.Nodes[0]
		executor, err := goalpkg.NewExecutor(goalpkg.Dependencies{
			Store: fixture.goalStore, Binder: fixture.runtime, Budget: fixture.goalStore,
			Context: fixture.runtime, Recovery: fixture.runtime,
			Judge: loopGoalJudgeEvaluatorFunc(func(context.Context, goalpkg.JudgeRequest) (goalpkg.JudgeResult, error) {
				return goalpkg.JudgeResult{}, errors.New("judge must not run before compaction settlement")
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		executionCtx, stopExecution := context.WithCancel(ctx)
		defer stopExecution()
		finished := make(chan error, 1)
		go func() {
			_, executionErr := executor.Execute(executionCtx, node, looppkg.ActionExecutionInput{
				WorkspaceID:           fixture.run.WorkspaceID,
				LoopRunID:             fixture.run.ID,
				Generation:            1,
				NodeID:                node.ID,
				CorrelationID:         fixture.taskRunID,
				ToolScope:             toolspkg.Scope{ProfileID: store.DefaultProfileID},
				RuntimeSelection:      &looppkg.ActionRuntimeSelection{Catalog: integrationRuntimeCatalog{}},
				Environment:           &loopdsl.EnvironmentSpec{Mode: loopdsl.EnvironmentRoot},
				GoalSegmentEpoch:      1,
				GoalContextNudgeRatio: new(0.8),
				Actor: &actorpkg.Context{
					Actor: actorpkg.Identity{Kind: actorpkg.KindDaemon, Ref: "goal-managed-test"},
				},
			})
			finished <- executionErr
		}()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		var checkpoint goalpkg.Checkpoint
		for {
			checkpoint, err = fixture.goalStore.LoadCheckpoint(ctx, fixture.key)
			if err != nil {
				t.Fatal(err)
			}
			if checkpoint.PromptID != "" {
				events, readErr := fixture.manager.Events(
					ctx,
					fixture.binding.SessionID,
					store.EventQuery{TurnID: checkpoint.PromptID},
				)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if len(events) > 0 && events[len(events)-1].Type == acp.EventTypeDone {
					break
				}
			}
			select {
			case <-ctx.Done():
				t.Fatal("native compaction terminal never persisted")
			case <-ticker.C:
			}
		}
		if err := fixture.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		stopExecution()
		select {
		case executionErr := <-finished:
			if executionErr == nil || !strings.Contains(executionErr.Error(), "restart before managed settlement") {
				t.Fatalf("injected terminal write failure = %v", executionErr)
			}
		case <-ctx.Done():
			t.Fatal("executor failed to stop at interrupted settlement")
		}
		ticket := looppkg.ActionPromptTicket{PromptID: checkpoint.PromptID, QueueEntryID: checkpoint.QueueEntryID}
		entry, err := fixture.goalStore.GetSessionInputQueueEntryByID(ctx, ticket.QueueEntryID)
		if err != nil {
			t.Fatal(err)
		}
		if managedGoalEntrySettled(&entry) || !strings.HasPrefix(ticket.PromptID, "goal-prompt:") {
			t.Fatalf("ticket before restart = %#v checkpoint=%#v", entry, checkpoint)
		}
		if err := fixture.manager.Stop(ctx, fixture.binding.SessionID); err != nil {
			t.Fatal(err)
		}
		if err := fixture.manager.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		if err := fixture.daemonInstance.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}

		restarted, deps := bootHarnessPolicyDaemon(t, fixture.homePaths, &fixture.config)
		t.Cleanup(func() {
			if err := restarted.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		reopened, ok := restarted.registry.(loopGoalProductionStore)
		if !ok {
			t.Fatal("reopened registry lacks Goal production store")
		}
		queue, ok := restarted.registry.(store.SessionInputQueueStore)
		if !ok {
			t.Fatal("reopened registry lacks queue store")
		}
		reopenedSQL, ok := reopened.(interface{ DB() *sql.DB })
		if !ok {
			t.Fatal("reopened Goal store lacks SQL connection")
		}
		_, err = reopenedSQL.DB().ExecContext(ctx, `DROP TRIGGER interrupt_goal_terminal;
   CREATE TABLE goal_restart_settlements (count INTEGER NOT NULL);
   INSERT INTO goal_restart_settlements VALUES (0);
   CREATE TRIGGER count_goal_restart_settlement AFTER UPDATE OF terminal_at ON session_input_queue
   WHEN NEW.owner_kind = 'goal' AND OLD.terminal_at IS NULL AND NEW.terminal_at IS NOT NULL
   BEGIN UPDATE goal_restart_settlements SET count = count + 1; END`)
		if err != nil {
			t.Fatal(err)
		}
		manager := newHarnessIntegrationManager(t, fixture.homePaths, deps, fixture.resolvedWorkspace,
			session.NewACPDriverAdapter(acp.New(acp.WithProviderPreStarter(restarted.providerPreStarter))),
			session.WithHostedMCPLauncher(deps.HostedMCP), session.WithSessionCatalog(restarted.registry),
			session.WithSessionCreationStore(reopened), session.WithSessionInputQueueStore(queue))
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		runtime := newLoopGoalProductionRuntime(
			reopened,
			manager,
			&loopSessionPolicyGate{
				workspaceResolver: &harnessIntegrationWorkspaceResolver{resolved: fixture.resolvedWorkspace},
			},
			time.Now,
			discardLogger(),
			nil,
		)
		identity := goalpkg.PromptRecoveryIdentity{Key: fixture.key, ExpectedControlEpoch: checkpoint.ControlEpoch,
			ExpectedBindingEpoch: checkpoint.BindingEpoch, QueueEntryID: ticket.QueueEntryID, PromptID: ticket.PromptID,
			SessionID: fixture.binding.SessionID}
		for range 2 {
			result, found, recoveryErr := runtime.ReconcileTerminalFromEvents(ctx, identity)
			if recoveryErr != nil || !found || result.PromptID != ticket.PromptID || result.Compaction == nil ||
				result.Compaction.CompactionID != "native-1" || result.Compaction.Status != "completed" {
				t.Fatalf("reopened terminal = %#v found=%v err=%v", result, found, recoveryErr)
			}
			awaited, awaitErr := runtime.AwaitActionPrompt(ctx, ticket)
			if awaitErr != nil || awaited.PromptID != ticket.PromptID || awaited.Compaction == nil ||
				awaited.Compaction.Status != "completed" {
				t.Fatalf("reopened ticket = %#v err=%v", awaited, awaitErr)
			}
		}
		var settlements int
		if err := reopenedSQL.DB().
			QueryRowContext(ctx, "SELECT count FROM goal_restart_settlements").
			Scan(&settlements); err != nil {
			t.Fatal(err)
		}
		if settlements != 1 {
			t.Fatalf("durable ticket settlements=%d, want 1", settlements)
		}
	})
}

// Invariant: a Goal whose only outstanding work is a delegated child survives a daemon restart. The
// bound session revives without a Goal prompt, the wait spends no turn or judge attempt while the
// child lives, and the next work turn starts only after the child's wake was delivered, even when
// the child settles inside the bound session's start window.
// Owner: daemon Goal wait recovery; canonical Goal command integration suite.
func TestGoalDelegatedChildWaitRestart(t *testing.T) {
	// Compile the shared executable before each restart scenario starts its own deadline.
	binary := e2etest.BuildCompozyBinary(t)
	for _, tc := range []struct {
		name              string
		settleDuringStart bool
	}{
		{name: "Should hold the waiting Goal while the child lives and advance after its wake"},
		{name: "Should deliver the wake of a child settled while the bound session starts", settleDuringStart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Serial: the daemon home helpers use t.Setenv.
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			d, manager, _ := newSubagentDaemonWithExecutable(t, nil, binary)
			release := filepath.Join(t.TempDir(), "release-child")
			if err := syscall.Mkfifo(release, 0o600); err != nil {
				t.Fatal(err)
			}
			loadDelayMS := 0
			if tc.settleDuringStart {
				loadDelayMS = 4000 // Parks the bound session in Starting while the child settles.
			}
			installGoalChildWaitFixture(t, d.homePaths, release, loadDelayMS)
			root := e2etest.SeedWorkspace(t, e2etest.WorkspaceSeedOptions{
				Files: map[string]string{
					filepath.Join(compozyconfig.DirName, compozyconfig.ConfigName): `
[loops.defaults.delivery.runtime_defaults.judge]
model = "goal-e2e-judge"
`,
				},
			})
			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, root)
			parent, err := manager.Create(ctx, new(session.CreateOpts{
				AgentName: "subagent-test", Workspace: workspace.ID, Type: session.SessionTypeUser,
			}))
			if err != nil {
				t.Fatal(err)
			}
			client := goalDaemonClient(d, workspace.ID)
			status, started := callGoalCommandUDS(ctx, t, client, parent.ID, "/goal Finish after the child reports")
			if status != http.StatusAccepted || started.Snapshot == nil {
				t.Fatalf("Goal start = %d %#v", status, started)
			}
			runID := started.Snapshot.RunID
			waitForGoalSnapshot(ctx, t, client, parent.ID, func(goal *compozycontract.GoalSnapshot) bool {
				return goal != nil && goal.Status == compozycontract.GoalStatusWaiting
			})
			child := requireGoalDelegatedChild(ctx, t, d, workspace.ID, parent.ID)
			waitForRuntimeCondition(t, "child turn held before restart", 15*time.Second, func() bool {
				active, ok := manager.Get(child)
				return ok && active.IsPrompting()
			})
			requireGoalWaitSpentNothing(ctx, t, client, d, parent.ID, runID, child)

			home, cfg := d.homePaths, d.config
			requestDaemonIntegrationRestart(t, d)
			if err := d.Shutdown(testutil.Context(t)); err != nil {
				t.Fatal(err)
			}
			restarted := reopenSubagentIntegrationDaemon(t, home, &cfg, binary)
			client = goalDaemonClient(restarted, workspace.ID)
			// The FIFO only opens against a reader, so this proves the child's turn is live again.
			var hold *os.File
			waitForRuntimeCondition(t, "resumed child holding its turn", 30*time.Second, func() bool {
				hold, err = os.OpenFile(release, os.O_WRONLY|syscall.O_NONBLOCK, 0)
				return err == nil
			})
			bindingState := func() session.State {
				info, statusErr := restarted.sessions.Status(ctx, parent.ID)
				if statusErr != nil {
					t.Fatal(statusErr)
				}
				return info.State
			}
			if tc.settleDuringStart {
				waitForRuntimeCondition(t, "bound session starting", 30*time.Second, func() bool {
					return bindingState() == session.StateStarting
				})
				if err := hold.Close(); err != nil {
					t.Fatal(err)
				}
				waitForRuntimeCondition(t, "child settled during start", 30*time.Second, func() bool {
					row, rowErr := restarted.registry.(store.SubagentStore).GetSubagentByChild(ctx, child)
					return rowErr == nil && store.IsSubagentStatusTerminal(row.Status)
				})
				if state := bindingState(); state != session.StateStarting {
					t.Fatalf("bound session state at child settlement = %s, want starting", state)
				}
			} else {
				waitForRuntimeCondition(t, "bound session revived", 30*time.Second, func() bool {
					return bindingState() == session.StateActive
				})
				// The executor rechecks every five seconds; the start check and at least two
				// rechecks must leave every Goal counter untouched.
				deadline := time.Now().Add(11 * time.Second)
				for time.Now().Before(deadline) {
					requireGoalWaitSpentNothing(ctx, t, client, restarted, parent.ID, runID, child)
					time.Sleep(100 * time.Millisecond)
				}
				if err := hold.Close(); err != nil {
					t.Fatal(err)
				}
			}

			waitForGoalSnapshot(ctx, t, client, parent.ID, func(goal *compozycontract.GoalSnapshot) bool {
				return goal != nil && goal.RunStatus == compozycontract.LoopRunStatusDone
			})
			turns := waitForGoalTurns(ctx, t, client, runID, func(page compozycontract.GoalTurnPage) bool {
				return len(page.Turns) == 2 && page.Turns[1].ResultStatus != nil
			})
			assertMonotonicGoalTurns(t, turns)
			if turns.Turns[0].VerdictOutcome != nil || countGoalVerdicts(turns) != 1 ||
				string(*turns.Turns[1].VerdictOutcome) != "approved" {
				t.Fatalf("Goal verdicts = %#v", turns.Turns)
			}
			// Provider order proves the wake ran first and no Goal prompt was replayed.
			want := []string{"goal-work-1", "wake", "goal-work-2"}
			if got := goalSessionProviderTurns(t, home, parent.ID); !slices.Equal(got, want) {
				t.Fatalf("bound session provider turns = %q, want %q", got, want)
			}
			settled, err := restarted.registry.(store.SubagentStore).GetSubagentByChild(ctx, child)
			if err != nil || settled.Status != store.SubagentStatusCompleted ||
				settled.Delivery != store.SubagentDeliveryDelivered || settled.Result == nil ||
				*settled.Result != "child finished after restart" {
				t.Fatalf("settled child = %+v, err = %v", settled, err)
			}
		})
	}
}

// installGoalChildWaitFixture scripts the provider only: Goal turn 1 delegates a real child that holds
// until cancel, and the child's restart continuation holds until the release FIFO reaches EOF.
func installGoalChildWaitFixture(t *testing.T, home compozyconfig.HomePaths, release string, loadDelayMS int) {
	t.Helper()
	path := filepath.Join(home.HomeDir, "subagents-fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture acpmock.Fixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	delegate, err := json.Marshal(map[string]any{"task": "hold parent", "title": "Outlive the restart"})
	if err != nil {
		t.Fatal(err)
	}
	agent := &fixture.Agents[0]
	agent.LoadDelayMS = loadDelayMS
	agent.ConfigOptions = []acpmock.SessionConfigOptionFixture{{
		ID: "model", Name: "Model", Current: "goal-e2e-judge",
		Values: []acpmock.SessionConfigOptionValueFixture{{Value: "goal-e2e-judge", Label: "Goal E2E judge"}},
	}}
	// The driver takes the first match, so these precede the generic synthetic wake turn.
	agent.Turns = append([]acpmock.TurnFixture{
		{
			Name: "goal-work-1",
			Match: acpmock.TurnMatch{
				TurnSource: acp.PromptTurnSourceSynthetic, Goal: &acpmock.TurnMatchGoal{Turn: new(1)},
			},
			Steps: []acpmock.Step{
				{
					Kind: acpmock.StepKindNativeToolCall, ToolID: "compozy__subagent_delegate",
					ToolCallID: "goal-delegate-child", RawInput: delegate,
				},
				{Kind: acpmock.StepKindAssistant, Text: "Delegated; the child reports through its wake."},
			},
		},
		{
			Name: "goal-work-2",
			Match: acpmock.TurnMatch{
				TurnSource: acp.PromptTurnSourceSynthetic, Goal: &acpmock.TurnMatchGoal{Turn: new(2)},
			},
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "```json\n{\"status\":\"complete\"}\n```"}},
		},
		{
			Name: "goal-judge",
			Match: acpmock.TurnMatch{
				TurnSource: acp.PromptTurnSourceUser, Judge: &acpmock.TurnMatchJudge{Role: "agent-judge"},
			},
			Steps: []acpmock.Step{{
				Kind: acpmock.StepKindAssistant,
				Text: `{"verdict":"pass","blocking_issues":[],"evidence":{"child":"reported"}}`,
			}},
		},
		{
			Name:  "child-held-after-restart",
			Match: acpmock.TurnMatch{UserTextContains: "The daemon restarted while your previous turn was running."},
			Steps: []acpmock.Step{
				{
					Kind: acpmock.StepKindCommand, Command: "cat", Args: []string{release},
					ToolCallID: "child-release", ExpectExitCode: new(0),
				},
				{Kind: acpmock.StepKindAssistant, Text: "child finished after restart"},
			},
		},
	}, agent.Turns...)
	writeSessionOriginFixture(t, path, fixture)
}

// goalDaemonClient addresses an in-process daemon through the same public UDS helpers as the harness.
func goalDaemonClient(d *Daemon, workspaceID string) *e2etest.RuntimeHarness {
	return &e2etest.RuntimeHarness{
		WorkspaceID: workspaceID,
		UDSBaseURL:  "http://unix",
		UDSClient:   daemonIntegrationUDSClient(d.homePaths.DaemonSocket),
	}
}

func requireGoalDelegatedChild(ctx context.Context, t *testing.T, d *Daemon, workspaceID, parentID string) string {
	t.Helper()
	page, err := d.registry.(store.SubagentStore).ListSubagents(ctx, store.SubagentListQuery{
		WorkspaceID: workspaceID, ParentSessionID: parentID,
	})
	if err != nil || len(page.Items) != 1 || page.Items[0].ChildSessionID == nil ||
		page.Items[0].Origin != store.SubagentOriginDelegated || page.Items[0].Status != store.SubagentStatusRunning {
		t.Fatalf("delegated children = %+v, err = %v", page.Items, err)
	}
	return *page.Items[0].ChildSessionID
}

// requireGoalWaitSpentNothing reads public state plus the provider's own prompt record.
func requireGoalWaitSpentNothing(
	ctx context.Context,
	t *testing.T,
	client *e2etest.RuntimeHarness,
	d *Daemon,
	parentID, runID, child string,
) {
	t.Helper()
	row, err := d.registry.(store.SubagentStore).GetSubagentByChild(ctx, child)
	if err != nil || row.Status != store.SubagentStatusRunning {
		t.Fatalf("waited-on child = %+v, err = %v", row, err)
	}
	snapshot, err := getGoalSnapshot(ctx, client, parentID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Goal == nil || snapshot.Goal.Status != compozycontract.GoalStatusWaiting ||
		snapshot.Goal.TurnsUsed != 1 || snapshot.Goal.LastVerdict != nil {
		t.Fatalf("waiting Goal = %#v", goalSnapshotValue(snapshot))
	}
	turns, err := getGoalTurns(ctx, client, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns.Turns) != 1 || countGoalVerdicts(turns) != 0 {
		t.Fatalf("waiting Goal turns = %#v", turns)
	}
	judges, err := listGoalRuntimeSessions(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if found := goalJudgeSessions(judges.Sessions); len(found) != 0 {
		t.Fatalf("waiting Goal spent a judge session: %#v", found)
	}
	if got := goalSessionProviderTurns(t, d.homePaths, parentID); !slices.Equal(got, []string{"goal-work-1"}) {
		t.Fatalf("waiting bound session provider turns = %q", got)
	}
}

// goalSessionProviderTurns lists the prompts the provider itself received for one session.
func goalSessionProviderTurns(t *testing.T, home compozyconfig.HomePaths, sessionID string) []string {
	t.Helper()
	records, err := acpmock.ReadDiagnostics(filepath.Join(home.LogsDir, "acpmock", "subagent-test.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(records))
	for _, record := range acpmock.DiagnosticsForCompozySession(records, sessionID) {
		if record.TurnName != "" {
			names = append(names, record.TurnName)
		}
	}
	return names
}
