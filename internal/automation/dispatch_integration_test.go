//go:build integration

package automation

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestDispatcherIntegrationDifferentActivationKindsShareConcurrencyGate(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)

	job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "integration-job", ""))
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	trigger, err := db.CreateTrigger(ctx, testTrigger(AutomationScopeGlobal, "integration-trigger", ""))
	if err != nil {
		t.Fatalf("CreateTrigger() error = %v", err)
	}

	promptStarted := make(chan struct{}, 1)
	promptRelease := make(chan struct{})
	creator := newRecordingSessionCreator(sessionAttemptPlan{
		promptStarted: promptStarted,
		promptRelease: promptRelease,
	})
	dispatcher := newTestDispatcher(t, creator, db, WithDispatcherMaxConcurrent(1))

	firstErrCh := make(chan error, 1)
	go func() {
		_, err := dispatcher.Dispatch(ctx, DispatchRequest{
			Kind: DispatchKindSchedule,
			Job:  &job,
		})
		firstErrCh <- err
	}()

	select {
	case <-promptStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first dispatch did not reach Prompt() in time")
	}

	_, err = dispatcher.Dispatch(ctx, DispatchRequest{
		Kind:     DispatchKindTrigger,
		Trigger:  &trigger,
		Envelope: new(testEnvelope(AutomationScopeGlobal, "")),
	})
	if !errors.Is(err, ErrConcurrencyLimitReached) {
		t.Fatalf("Dispatch(trigger) error = %v, want ErrConcurrencyLimitReached", err)
	}

	close(promptRelease)
	select {
	case err := <-firstErrCh:
		if err != nil {
			t.Fatalf("Dispatch(job) error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first dispatch did not finish after prompt release")
	}
}

func TestDispatcherIntegrationRunLifecycleStateTransitionsPersist(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)

	job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "integration-lifecycle", ""))
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}

	createStarted := make(chan struct{}, 1)
	createRelease := make(chan struct{})
	promptStarted := make(chan struct{}, 1)
	promptRelease := make(chan struct{})
	creator := newRecordingSessionCreator(sessionAttemptPlan{
		createStarted: createStarted,
		createRelease: createRelease,
		promptStarted: promptStarted,
		promptRelease: promptRelease,
	})
	dispatcher := newTestDispatcher(t, creator, db)

	resultCh := make(chan *Run, 1)
	errCh := make(chan error, 1)
	go func() {
		run, err := dispatcher.Dispatch(ctx, DispatchRequest{
			Kind: DispatchKindSchedule,
			Job:  &job,
		})
		resultCh <- run
		errCh <- err
	}()

	select {
	case <-createStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch did not reach Create() in time")
	}

	scheduledRuns, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		JobID:     job.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns(scheduled) error = %v", err)
	}
	if got, want := len(scheduledRuns), 1; got != want {
		t.Fatalf("len(scheduledRuns) = %d, want %d", got, want)
	}
	if scheduledRuns[0].WorkspaceID == nil || *scheduledRuns[0].WorkspaceID != job.WorkspaceID ||
		scheduledRuns[0].Attribution != "recorded" {
		t.Fatalf("reserved source attribution = %#v", scheduledRuns[0])
	}
	if got, want := scheduledRuns[0].Status, RunScheduled; got != want {
		t.Fatalf("scheduledRuns[0].Status = %q, want %q", got, want)
	}
	if got := scheduledRuns[0].SessionID; got != "" {
		t.Fatalf("scheduledRuns[0].SessionID = %q, want empty", got)
	}
	if scheduledRuns[0].EndedAt != nil {
		t.Fatalf("scheduledRuns[0].EndedAt = %v, want nil", *scheduledRuns[0].EndedAt)
	}

	close(createRelease)

	select {
	case <-promptStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch did not reach Prompt() in time")
	}

	runningRuns, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: job.ProfileID},
		JobID:     job.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns(running) error = %v", err)
	}
	if got, want := runningRuns[0].Status, RunRunning; got != want {
		t.Fatalf("runningRuns[0].Status = %q, want %q", got, want)
	}
	if got := runningRuns[0].SessionID; got == "" {
		t.Fatal("runningRuns[0].SessionID = empty, want populated")
	}

	close(promptRelease)

	var completedRun *Run
	select {
	case completedRun = <-resultCh:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch did not finish after prompt release")
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Dispatch() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch error channel did not return")
	}

	reloaded, err := db.GetRun(ctx, completedRun.ID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got, want := reloaded.Status, RunCompleted; got != want {
		t.Fatalf("GetRun().Status = %q, want %q", got, want)
	}
	if reloaded.EndedAt == nil {
		t.Fatal("GetRun().EndedAt = nil, want populated")
	}
}

func TestDispatcherIntegrationCancelledPromptPersistsCancelledRunState(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)

	job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "integration-cancelled", ""))
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}

	promptStarted := make(chan struct{}, 1)
	promptRelease := make(chan struct{})
	creator := newRecordingSessionCreator(sessionAttemptPlan{
		promptStarted: promptStarted,
		promptRelease: promptRelease,
	})
	dispatcher := newTestDispatcher(t, creator, db)

	dispatchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	runCh := make(chan *Run, 1)
	errCh := make(chan error, 1)
	go func() {
		run, err := dispatcher.Dispatch(dispatchCtx, DispatchRequest{
			Kind: DispatchKindSchedule,
			Job:  &job,
		})
		runCh <- run
		errCh <- err
	}()

	select {
	case <-promptStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch did not reach Prompt() in time")
	}

	cancel()

	var run *Run
	select {
	case run = <-runCh:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch did not return after cancellation")
	}
	if run == nil {
		t.Fatal("Dispatch() run = nil, want populated")
	}

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Dispatch() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch error channel did not return")
	}

	reloaded, err := db.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got, want := reloaded.Status, RunCancelled; got != want {
		t.Fatalf("GetRun().Status = %q, want %q", got, want)
	}
	if reloaded.EndedAt == nil {
		t.Fatal("GetRun().EndedAt = nil, want populated")
	}
}

func openAutomationIntegrationDB(t *testing.T, ctx context.Context) *globaldb.GlobalDB {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
	db, err := globaldb.OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})
	return db
}

type actTestRuntime struct {
	lastPrompt string
	db         *globaldb.GlobalDB
	state      string
	result     session.TurnResult
	deliveries int
	stops      int
	admission  error
	selection  error
	resumeErr  error
}

var _ ActRuntime = (*actTestRuntime)(nil)

func (r *actTestRuntime) SelectActSession(context.Context, Job, string) (string, string, error) {
	return "child", "main", r.selection
}
func (r *actTestRuntime) AdmitAct(context.Context, Job, Run) error { return r.admission }

func (r *actTestRuntime) EnqueueAutomationAct(
	ctx context.Context,
	id, runID, prompt string,
) (store.SessionInputQueueEntry, error) {
	r.deliveries++
	r.lastPrompt = prompt
	if prompt == "" {
		return store.SessionInputQueueEntry{}, errors.New("missing instruction")
	}
	_, err := r.db.DB().
		ExecContext(ctx, `UPDATE automation_runs SET queue_session_id=?, queue_message_id=?, turn_id='turn'
        WHERE id=? AND status='running' AND queue_message_id IS NULL`, id, "job:"+runID, runID)
	r.state = "queued"
	return store.SessionInputQueueEntry{SessionID: id, MessageID: "job:" + runID, TurnID: "turn"}, err
}
func (r *actTestRuntime) AutomationActReceipt(context.Context, string, string) (string, string, error) {
	return r.state, "turn", nil
}
func (r *actTestRuntime) TurnResult(context.Context, string, string) (session.TurnResult, error) {
	return r.result, nil
}
func (r *actTestRuntime) EndAct(context.Context, Run) error { r.stops++; return nil }

func (r *actTestRuntime) ResumeInterruptedAct(context.Context, string, string) error {
	return r.resumeErr
}

func (r *actTestRuntime) ResumeQueuedAct(context.Context, string, string) error {
	return r.resumeErr
}

func TestDispatcherIntegrationActRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should leave the schedule enabled after five gated occurrences", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openAutomationIntegrationDB(t, ctx)
		job := testJob(AutomationScopeGlobal, "gated", "")
		job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
		job.DeliveryMode, job.AuthoredBy = DeliveryModeAct, "operator"
		job.SetAuthorEvidence("", "[]")
		job.FailureLimit = 5
		job, err := db.CreateJob(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		dispatcher := newTestDispatcher(t, newRecordingSessionCreator(), db)
		manager := &Manager{dispatcher: dispatcher, store: db, now: dispatcher.now, logger: dispatcher.logger}
		runtime := &actTestRuntime{db: db}
		manager.BindActRuntime(runtime)
		for _, gate := range []error{agentinstance.ErrPaused, store.ErrDailyBudgetTurnBlocked,
			ErrActQuietWindow, agentinstance.ErrStarting, store.ErrDailyBudgetRecoveryPending} {
			runtime.selection = gate
			run, err := dispatcher.Dispatch(ctx, DispatchRequest{Job: &job, Kind: DispatchKindSchedule})
			if !errors.Is(err, gate) || run == nil || run.Status != RunCancelled || run.Error != gate.Error() {
				t.Fatalf("gate=%v run=%+v err=%v", gate, run, err)
			}
			if err := manager.applyFailureLimit(ctx, run.ID); err != nil {
				t.Fatal(err)
			}
		}
		enabled, err := db.GetJob(ctx, job.ID)
		if err != nil || !enabled.Enabled || runtime.deliveries != 0 {
			t.Fatalf("job=%+v deliveries=%d err=%v", enabled, runtime.deliveries, err)
		}
	})
	for _, tc := range []struct {
		name     string
		cancel   bool
		terminal error
		want     RunStatus
	}{
		{name: "Should retry a failed resume and release a superseded occurrence", want: RunCancelled},
		{name: "Should let the operator cancel a superseded occurrence", cancel: true, want: RunCancelled},
		{name: "Should cancel a queued occurrence after archive", terminal: session.ErrSessionArchived, want: RunCancelled},
		{name: "Should cancel a queued occurrence after replacement", terminal: &store.SessionReplacedError{SuccessorID: "other"}, want: RunCancelled},
		{name: "Should fail a queued occurrence with a dead runtime", terminal: store.ErrSessionNotAttachable, want: RunFailed},
		{name: "Should fail a queued occurrence after session removal", terminal: session.ErrSessionNotFound, want: RunFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openAutomationIntegrationDB(t, ctx)
			job := testJob(AutomationScopeGlobal, "interrupted", "")
			job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
			job.DeliveryMode, job.AuthoredBy = DeliveryModeAct, "operator"
			job.SetAuthorEvidence("", "[]")
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			dispatcher := newTestDispatcher(t, newRecordingSessionCreator(), db)
			manager := &Manager{dispatcher: dispatcher, store: db, now: dispatcher.now, logger: dispatcher.logger}
			runtime := &actTestRuntime{db: db}
			manager.BindActRuntime(runtime)
			req := DispatchRequest{Job: &job, Kind: DispatchKindSchedule}
			run, err := dispatcher.Dispatch(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			runtime.resumeErr = session.ErrActDeferred
			if tc.terminal == nil {
				runtime.state = "interrupted"
			}
			if err := manager.reconcileRuns(ctx); err != nil {
				t.Fatal(err)
			}
			if err := manager.RecoverActRuns(ctx); !errors.Is(err, session.ErrActDeferred) {
				t.Fatalf("missing retry: %v", err)
			}
			if _, err := manager.CancelRun(ctx, run.ID); !errors.Is(err, ErrRunActive) {
				t.Fatalf("pending checkpoint: %v", err)
			}
			reason := "restart_skipped"
			if tc.terminal != nil {
				runtime.resumeErr = tc.terminal
				reason = tc.terminal.Error()
			} else {
				runtime.state = "skipped"
			}
			if tc.cancel {
				reason = "operator_canceled"
				if _, err := manager.CancelRun(ctx, run.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := manager.RecoverActRuns(ctx); err != nil {
				t.Fatal(err)
			}
			old, err := manager.GetRun(ctx, run.ID)
			if err != nil || old.Status != tc.want || old.Error != reason || runtime.deliveries != 1 {
				t.Fatalf("old run=%+v deliveries=%d err=%v", old, runtime.deliveries, err)
			}
			next, err := dispatcher.Dispatch(ctx, req)
			if err != nil || next.ID == run.ID || runtime.deliveries != 2 {
				t.Fatalf("next=%+v deliveries=%d err=%v", next, runtime.deliveries, err)
			}
		})
	}
	t.Run("Should recover independent schedules after one receipt or turn read fails", testIndependentActRecovery)
	for _, tc := range []struct {
		name           string
		beforeQueue    bool
		deny           error
		wait           bool
		bootSettlement bool
	}{
		{name: "Should resume the original reservation before the queue receipt", beforeQueue: true},
		{name: "Should retain the waiting prompt until its own turn ends"},
		{name: "Should settle a sent prompt from its durable result on restart", bootSettlement: true},
		{name: "Should preserve a pause reason at delivery", deny: agentinstance.ErrPaused, wait: true},
		{name: "Should preserve a budget refusal at delivery", deny: store.ErrDailyBudgetTurnBlocked, wait: true},
		{name: "Should wait until quiet hours end", deny: ErrActQuietWindow, wait: true},
		{name: "Should retry a temporary store error", deny: errors.New("read busy"), wait: true},
		{name: "Should record a permanent refusal", deny: agentinstance.ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openAutomationIntegrationDB(t, ctx)
			job := testJob(AutomationScopeGlobal, "act-recovery", "")
			job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
			job.DeliveryMode, job.AuthoredBy, job.AuthorLevel = DeliveryModeAct, "agent", "approve-edits"
			job.SetAuthorEvidence("", "[]")
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			runtime := &actTestRuntime{db: db, state: "due"}
			fresh := func() *Manager {
				dispatcher := newTestDispatcher(t, newRecordingSessionCreator(), db)
				manager := &Manager{dispatcher: dispatcher, store: db, now: dispatcher.now, logger: dispatcher.logger}
				manager.BindActRuntime(runtime)
				return manager
			}
			manager := fresh()
			req := DispatchRequest{Job: &job, Kind: DispatchKindSchedule}
			var run *Run
			if tc.beforeQueue {
				run, err = manager.dispatcher.reserveRun(ctx, req, 1)
			} else {
				run, err = manager.dispatcher.Dispatch(ctx, req)
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.bootSettlement {
				runtime.state = "done"
				runtime.result.Outcome = store.ReplyOutcomeCompleted
			}
			manager = fresh()
			if err := manager.reconcileRuns(ctx); err != nil {
				t.Fatal(err)
			}
			if err := manager.RecoverActRuns(ctx); err != nil {
				t.Fatal(err)
			}
			current, err := manager.GetRun(ctx, run.ID)
			if err != nil || runtime.deliveries != 1 || current.QueueMessageID != "job:"+run.ID ||
				current.SessionID != "child" ||
				current.Metadata["act_prompt"] != nil {
				t.Fatalf("receipt=%+v, deliveries=%d err=%v", current, runtime.deliveries, err)
			}
			if !tc.bootSettlement {
				if current.Status != RunRunning || current.EndedAt != nil {
					t.Fatalf("premature settlement: %+v", current)
				}
				runtime.admission = tc.deny
				if err := manager.AdmitActTurn(ctx, "child", run.ID); !errors.Is(err, tc.deny) {
					t.Fatalf("admission=%v", err)
				}
				if tc.wait {
					waiting, readErr := manager.GetRun(ctx, run.ID)
					if readErr != nil || waiting.Status != RunRunning || waiting.TurnID != current.TurnID ||
						waiting.QueueMessageID != current.QueueMessageID || runtime.stops != 0 {
						t.Fatalf("lost receipt: %+v err=%v", waiting, readErr)
					}
					runtime.admission = nil
					if err := manager.AdmitActTurn(ctx, "child", run.ID); err != nil {
						t.Fatal(err)
					}
				}
				if tc.deny == nil || tc.wait {
					if err := db.AppendActCall(ctx, current, agentinstance.CheckInToolCall{
						ToolID: "file_edit", Decision: "allowed", Outcome: "ok", Access: "write",
					}); err != nil {
						t.Fatal(err)
					}
					runtime.result.Outcome = store.ReplyOutcomeCompleted
					if err := manager.SettleActTurn(
						ctx,
						session.PromptRunIdentity{SessionID: "child", TurnID: "operator"},
					); err != nil {
						t.Fatal(err)
					}
					if runtime.stops != 0 {
						t.Fatal("an unrelated turn settled the schedule")
					}
				}
			}
			for range 2 {
				if err := manager.SettleActTurn(
					ctx,
					session.PromptRunIdentity{SessionID: "child", TurnID: "turn"},
				); err != nil {
					t.Fatal(err)
				}
			}
			runs, err := manager.ListRuns(
				ctx,
				RunQuery{JobID: job.ID, ReadScope: store.ReadScope{ProfileID: job.ProfileID}},
			)
			if err != nil || len(runs) != 1 || runs[0].EndedAt == nil || runtime.stops != 1 {
				t.Fatalf("runs=%+v stops=%d err=%v", runs, runtime.stops, err)
			}
			if tc.deny != nil && !tc.wait {
				if runs[0].Status != RunFailed || runs[0].Error != tc.deny.Error() {
					t.Fatalf("refusal=%+v", runs[0])
				}
			} else if runs[0].Status != RunCompleted || runs[0].Metadata["turn_id"] != "turn" {
				t.Fatalf("completed run=%+v", runs[0])
			} else if !tc.bootSettlement {
				actions, ok := runs[0].Metadata["actions"].([]any)
				if !ok || len(actions) != 1 {
					t.Fatalf("actions=%+v", actions)
				}
			}
		})
	}
}

// Assign a separate session to each job so each receipt resolves only its own turn.
type independentActRuntime struct {
	*actTestRuntime
	unavailable           string
	receiptErr, resultErr error
	reads                 map[string]int
}

func (r *independentActRuntime) SelectActSession(_ context.Context, _ Job, runID string) (string, string, error) {
	return runID, runID, nil
}

func (r *independentActRuntime) AutomationActReceipt(_ context.Context, id, runID string) (string, string, error) {
	r.reads[runID]++
	if id == r.unavailable && r.receiptErr != nil {
		return "", "", r.receiptErr
	}
	return "done", "turn", nil
}

func (r *independentActRuntime) TurnResult(_ context.Context, id, _ string) (session.TurnResult, error) {
	if id == r.unavailable && r.resultErr != nil {
		return session.TurnResult{}, r.resultErr
	}
	return session.TurnResult{Outcome: store.ReplyOutcomeCompleted}, nil
}

func testIndependentActRecovery(t *testing.T) {
	t.Parallel()
	transient := errors.New("temporary session read failure")
	for _, tc := range []struct {
		name            string
		receipt, result error
		retry           bool
	}{
		{name: "missing session at receipt", receipt: session.ErrSessionNotFound},
		{name: "missing session at settlement", result: store.ErrSessionNotFound},
		{name: "transient receipt error", receipt: transient, retry: true},
		{name: "transient result error", result: transient, retry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openAutomationIntegrationDB(t, ctx)
			runtime := &independentActRuntime{
				actTestRuntime: &actTestRuntime{db: db}, reads: make(map[string]int),
				receiptErr: tc.receipt, resultErr: tc.result,
			}
			dispatcher := newTestDispatcher(t, newRecordingSessionCreator(), db)
			manager := &Manager{dispatcher: dispatcher, store: db, now: dispatcher.now, logger: dispatcher.logger}
			manager.BindActRuntime(runtime)
			for _, name := range []string{"report", "summary"} {
				job := testJob(AutomationScopeGlobal, name, "")
				job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
				job.DeliveryMode, job.AuthoredBy = DeliveryModeAct, "operator"
				job.SetAuthorEvidence("", "[]")
				created, err := db.CreateJob(ctx, job)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := dispatcher.Dispatch(
					ctx,
					DispatchRequest{Job: &created, Kind: DispatchKindSchedule},
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := manager.reconcileRuns(ctx); err != nil || len(manager.pendingActs) != 2 {
				t.Fatalf("pending runs=%v, error=%v", manager.pendingActs, err)
			}
			first, second := manager.pendingActs[0], manager.pendingActs[1]
			runtime.unavailable = first
			err := manager.RecoverActRuns(ctx)
			if tc.retry && !errors.Is(err, transient) || !tc.retry && err != nil {
				t.Fatalf("initial recovery error=%v", err)
			}
			assertRun := func(id string, want RunStatus) {
				t.Helper()
				run, err := db.GetRun(ctx, id)
				if err != nil || run.Status != want || (run.EndedAt == nil) != (want == RunRunning) ||
					(want == RunFailed && run.Error == "") {
					t.Fatalf("run=%+v, want %s, error=%v", run, want, err)
				}
			}
			assertRun(second, RunCompleted)
			wantReads := 1
			if tc.retry {
				assertRun(first, RunRunning)
				runtime.unavailable = ""
				wantReads++
			} else {
				assertRun(first, RunFailed)
			}
			if err := manager.RecoverActRuns(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.retry {
				assertRun(first, RunCompleted)
			}
			if runtime.reads[first] != wantReads || runtime.reads[second] != 1 || runtime.deliveries != 2 ||
				runtime.stops != 2 {
				t.Fatalf("reads=%v deliveries=%d stops=%d", runtime.reads, runtime.deliveries, runtime.stops)
			}
		})
	}
}

// IT-010
func TestDispatchPrecheckHandover(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openAutomationIntegrationDB(t, ctx)
	now := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
	job := testJob(AutomationScopeGlobal, "precheck", "")
	job.Precheck = &Precheck{Kind: "http", With: jsontext.Value(`{"url":"https://example.org"}`)}
	job, err := db.CreateJob(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	checks := &SourceChecks{
		Store:    db,
		Now:      func() time.Time { return now },
		Settings: config.DefaultAutomationPrechecks,
		Slots:    make(chan struct{}, 1),
		Read: func(_ context.Context, _ PrecheckOwner, _ jsontext.Value, dry bool) (source.Result, error) {
			if !dry {
				reads++
			}
			return source.Result{
				State: jsontext.Value(fmt.Sprintf(`{"at":%d}`, reads)),
				Items: []source.Item{{Key: "1", Title: "saved change"}},
			}, nil
		},
	}
	creator := newRecordingSessionCreator(sessionAttemptPlan{promptErr: errors.New("provider unavailable")})
	dispatcher := newTestDispatcher(
		t,
		creator,
		db,
		WithDispatcherNow(checks.Now),
		WithPrechecker(checks),
		WithDispatcherMaxConcurrent(1),
	)
	scheduled := now
	fire := func(current func() bool) (*Run, error) {
		t.Helper()
		scheduled = scheduled.Add(time.Minute)
		now = scheduled
		if reads == 0 {
			now = now.Add(200 * time.Millisecond)
		}
		run, err := db.CreateRun(
			ctx,
			Run{JobID: job.ID, ProfileID: job.ProfileID, WorkspaceID: new(""), Attribution: "recorded",
				Status: RunScheduled, Attempt: 1, ScheduledAt: new(scheduled), StartedAt: new(now)},
		)
		if err != nil {
			t.Fatal(err)
		}
		return dispatcher.Dispatch(
			ctx,
			DispatchRequest{Kind: DispatchKindSchedule, Job: &job, ReservedRun: &run, jobCurrent: current},
		)
	}
	if _, err := checks.Poll(ctx, jobOwner(&job), ""); err != nil {
		t.Fatal(err)
	}
	before, err := db.AutomationPosition(ctx, "job", job.ID)
	if err != nil || before.Generation != 0 {
		t.Fatalf("test changed state: %+v, %v", before, err)
	}
	run, err := fire(nil)
	if err != nil || run.Status != RunCancelled || len(creator.createCalls()) != 0 {
		t.Fatalf("baseline: %+v %v", run, err)
	}
	if run, err = fire(func() bool { return false }); err != nil || run.Status != RunCancelled {
		t.Fatalf("changed definition: %+v %v", run, err)
	}
	if reads != 2 {
		t.Fatalf("two one-minute fires after a late first check made %d reads", reads)
	}
	if run, err = fire(nil); err == nil || run.Status != RunFailed {
		t.Fatalf("provider failure: %+v %v", run, err)
	}
	pending, err := db.AutomationPosition(ctx, "job", job.ID)
	if err != nil || pending.PendingRunID != run.ID || pending.PendingItems == "" {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	dispatcher = newTestDispatcher(t, creator, db, WithDispatcherNow(checks.Now), WithPrechecker(checks))
	if run, err = fire(nil); err != nil || run.Status != RunCompleted || reads != 3 {
		t.Fatalf("resume: %+v %v reads=%d", run, err, reads)
	}
	after, err := db.AutomationPosition(ctx, "job", job.ID)
	if err != nil || after.PendingItems != "" || after.State != pending.PendingState {
		t.Fatalf("receipt: %+v %v", after, err)
	}
	if _, err := dispatcher.Dispatch(
		ctx,
		DispatchRequest{Job: &job, Kind: DispatchKindManual},
	); err != nil ||
		reads != 3 {
		t.Fatalf("manual dispatch: reads=%d err=%v", reads, err)
	}
	if got := creator.promptCalls(); len(got) != 3 || !strings.Contains(got[1].message, "saved change") ||
		strings.Contains(got[2].message, "saved change") {
		t.Fatalf("prompts: %+v", got)
	}
}

func TestPrecheckedActSeparatesData(t *testing.T) {
	t.Parallel()
	req := DispatchRequest{
		Job: &Job{TargetKind: TargetKindAgentInstance, DeliveryMode: DeliveryModeAct},
		reading: &PrecheckResult{
			PrecheckTestResult: PrecheckTestResult{ChangeCount: 1},
			Items:              []source.Item{{Title: "external"}},
			Continuation:       "confirmed-write",
		},
	}
	prompt, err := req.withReading("approved")
	if err != nil || strings.Contains(prompt, "external") || !strings.Contains(prompt, "confirmed-write") ||
		!strings.Contains(prompt, "1") ||
		len(req.envelopeData()) != 1 {
		t.Fatalf("Act data: %q %+v %v", prompt, req.envelopeData(), err)
	}
}

// IT-010. A retry can use a receipt after the original session ends.
func TestAutomationChangeEffectsAcrossRuns(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openAutomationIntegrationDB(t, ctx)
	job, err := db.CreateJob(ctx, testJob(AutomationScopeGlobal, "effects", ""))
	if err != nil {
		t.Fatal(err)
	}
	start := func(sessionID string) Run {
		t.Helper()
		now := time.Now().UTC()
		run, err := db.CreateRun(
			ctx,
			Run{JobID: job.ID, ProfileID: job.ProfileID, SessionID: sessionID, WorkspaceID: new(""),
				Attribution: "recorded", Status: RunRunning, Attempt: 1, StartedAt: &now},
		)
		if err != nil {
			t.Fatal(err)
		}
		pos, err := db.AutomationPosition(ctx, "job", job.ID)
		if err != nil {
			t.Fatal(err)
		}
		update := model.PositionUpdate{Before: pos, After: pos}
		update.After.PendingRunID, update.After.PendingItems, update.After.ChangeKey = run.ID, "[{}]", "one"
		if err := db.SaveAutomationPosition(ctx, &update); err != nil {
			t.Fatal(err)
		}
		return run
	}
	run := start("session-first")
	for range 2 {
		confirm, receipt, err := db.BeginAutomationEffect(ctx, run.SessionID, "", "comment", "comment", "issue-1")
		if err != nil || confirm == nil || receipt != nil {
			t.Fatalf("first write: %q, %v", receipt, err)
		}
		if err := confirm(ctx, []byte(`{"id":"123"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := db.BeginAutomationEffect(ctx, run.SessionID, "", "unknown", "publish", "issue-2"); err != nil {
		t.Fatal(err)
	}
	run.Status, run.EndedAt, run.Error = RunFailed, new(time.Now().UTC()), "provider failure"
	if _, err := db.UpdateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	retry := start("session-second")
	confirm, receipt, err := db.BeginAutomationEffect(ctx, retry.SessionID, "", "comment", "comment", "issue-1")
	if err != nil || confirm != nil || string(receipt) != `{"id":"123"}` {
		t.Fatalf("retry: %q, %v", receipt, err)
	}
	if _, _, err := db.BeginAutomationEffect(
		ctx,
		retry.SessionID,
		"",
		"unknown",
		"publish",
		"issue-2",
	); !errors.Is(
		err,
		operations.ErrUncertain,
	) {
		t.Fatalf("unknown: %v", err)
	}
	prompt, err := db.AutomationContinuation(ctx, job.ID, "one")
	if err != nil || strings.Count(prompt, "comment issue-1") != 2 || strings.Contains(prompt, "123\"") {
		t.Fatalf("continuation: %s, %v", prompt, err)
	}
	retry.Status, retry.EndedAt = RunCompleted, new(time.Now().UTC())
	if _, err := db.UpdateRun(ctx, retry); err != nil {
		t.Fatal(err)
	}
	if prompt, err := db.AutomationContinuation(ctx, job.ID, "one"); err != nil || prompt != "" {
		t.Fatalf("committed: %s, %v", prompt, err)
	}
}

// IT-010. Exercise the SQLite receipt before the dispatcher records its return.
type precheckLoopStarter struct {
	*recordingLoopStarter
	db        *globaldb.GlobalDB
	committed bool
}

func (s *precheckLoopStarter) StartLoop(ctx context.Context, req LoopStartRequest) (LoopStartResult, error) {
	_, err := s.db.DB().ExecContext(ctx, `INSERT INTO loop_runs
		(id,profile_id,workspace_id,loop_name,status,last_progress_at,inputs_json,start_metadata_json)
		VALUES ('loop-precheck',?,?,?,'running',CURRENT_TIMESTAMP,'{}',json_object('automation_run_id',?))`,
		req.ProfileID, req.WorkspaceID, req.LoopName, req.AutomationRunID)
	if err != nil {
		return LoopStartResult{}, err
	}
	pos, err := s.db.AutomationPosition(ctx, "job", req.SourceKey)
	s.committed = pos.State == "1" && pos.PendingItems == ""
	return LoopStartResult{RunID: "loop-precheck"}, err
}

func TestPrecheckTargetReceipts(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"Loop", "Act"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openAutomationIntegrationDB(t, ctx)
			job := testJob(AutomationScopeGlobal, "receipts", "")
			job.Precheck = &Precheck{Kind: "http", With: []byte(`{"url":"https://example.org"}`), RunOnFirst: true}
			if target == "Act" {
				job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
				job.DeliveryMode, job.AuthoredBy = DeliveryModeAct, "operator"
				job.SetAuthorEvidence("", "[]")
			} else {
				ws := workspacepkg.Workspace{ID: "ws_alpha", Name: "alpha", RootDir: t.TempDir()}
				if err := db.InsertWorkspace(ctx, ws); err != nil {
					t.Fatal(err)
				}
				job.AgentName, job.Prompt, job.TargetKind = "", "", TargetKindLoop
				job.LoopTarget = &LoopTarget{WorkspaceID: ws.ID, LoopName: "triage"}
			}
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			reads := 0
			runtime := &actTestRuntime{db: db}
			starter := &precheckLoopStarter{recordingLoopStarter: &recordingLoopStarter{}, db: db}
			fire := func() Run {
				t.Helper()
				now = now.Add(time.Minute)
				checks := &SourceChecks{
					Store:    db,
					Now:      func() time.Time { return now },
					Settings: config.DefaultAutomationPrechecks,
					Slots: make(
						chan struct{},
						1,
					),
					Read: func(context.Context, PrecheckOwner, jsontext.Value, bool) (source.Result, error) {
						reads++
						return source.Result{
							State: []byte("1"),
							Items: []source.Item{{Key: "one", Title: "untrusted-issue"}},
						}, nil
					},
				}
				d := newTestDispatcher(t, newRecordingSessionCreator(), db, WithDispatcherNow(checks.Now),
					WithPrechecker(checks), WithDispatcherLoopStarter(starter))
				d.act = runtime
				reserved, err := db.CreateRun(ctx, Run{
					JobID:       job.ID,
					ProfileID:   job.ProfileID,
					WorkspaceID: new(""),
					Attribution: "recorded",
					Status:      RunScheduled,
					Attempt:     1,
					ScheduledAt: new(now),
					StartedAt:   new(now),
					Metadata:    map[string]any{"act_revision": actRevision(job)},
				})
				if err != nil {
					t.Fatal(err)
				}
				run, err := d.Dispatch(
					ctx,
					DispatchRequest{Job: &job, Kind: DispatchKindSchedule, ReservedRun: &reserved},
				)
				if err != nil {
					t.Fatal(err)
				}
				return *run
			}
			run := fire()
			if target == "Loop" {
				if run.Status != RunDelegated || !starter.committed || reads != 1 {
					t.Fatalf("Loop receipt: %+v, committed=%t, reads=%d", run, starter.committed, reads)
				}
				return
			}
			if run.Status != RunRunning || strings.Contains(runtime.lastPrompt, "untrusted-issue") ||
				!strings.Contains(runtime.lastPrompt, "Changed items: 1") {
				t.Fatalf("Act: %+v, prompt=%q", run, runtime.lastPrompt)
			}
			confirm, _, err := db.BeginAutomationEffect(ctx, run.SessionID, "turn", "comment", "comment", "issue-1")
			if err != nil || confirm == nil {
				t.Fatalf("reserve comment: %v", err)
			}
			if err := confirm(ctx, []byte(`{"id":"done"}`)); err != nil {
				t.Fatal(err)
			}
			run.Status, run.Error, run.EndedAt = RunFailed, "provider failed", new(now)
			if ok, err := db.FinishAct(ctx, run, nil); !ok || err != nil {
				t.Fatalf("failure: %v", err)
			}
			retry := fire()
			confirm, result, err := db.BeginAutomationEffect(
				ctx,
				retry.SessionID,
				"turn",
				"comment",
				"comment",
				"issue-1",
			)
			if err != nil || confirm != nil || string(result) != `{"id":"done"}` || reads != 1 ||
				!strings.Contains(
					runtime.lastPrompt,
					"comment issue-1",
				) || strings.Contains(runtime.lastPrompt, "untrusted-issue") {
				t.Fatalf("resume: result=%q, reads=%d, prompt=%q, error=%v", result, reads, runtime.lastPrompt, err)
			}
			retry.Status, retry.EndedAt = RunCompleted, new(now)
			if ok, err := db.FinishAct(ctx, retry, nil); !ok || err != nil {
				t.Fatalf("completion: %v", err)
			}
			pos, err := db.AutomationPosition(ctx, "job", job.ID)
			if err != nil || pos.State != "1" || pos.PendingItems != "" {
				t.Fatalf("Act receipt: %+v, %v", pos, err)
			}
		})
	}
}
