package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func pendingWakeFixture(t *testing.T) (*harness, *Session, *globaldb.GlobalDB, string) {
	t.Helper()
	h, s, db, _ := newDeliveryHarness(t, nil)
	h.driver.promptHook = func(_ *fakeProcess, r acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		return completedSyntheticPromptEvents(r.TurnID), nil
	}
	ctx := t.Context()
	result := submitDeliveryRequest(t, h.manager, s.ID, "request:1", "Read the message")
	if result.Status != store.SessionPromptResultStatusAccepted ||
		result.Delivery != store.SessionInputDeliveryDirect ||
		result.NewTurnID == "" ||
		result.Events == nil {
		t.Fatalf("initial prompt status=%s delivery=%s turn=%q events=%v",
			result.Status, result.Delivery, result.NewTurnID, result.Events != nil)
	}
	// The buffered reply fits before the drain. The public Done event waits for durable persistence.
	drainDelivery(t, h.manager)
	requireDrainedWakePrompt(t, result.Events, result.NewTurnID)
	events, err := h.manager.Events(ctx, s.ID, store.EventQuery{Type: acp.EventTypeUserMessage, Limit: 1})
	if err != nil || len(events) != 1 || events[0].TurnID != result.NewTurnID {
		t.Fatalf("request events=%v err=%v", events, err)
	}
	main, err := db.DeliveryMain(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.DB().ExecContext(ctx, `INSERT INTO tool_approval_pending
 (approval_id,profile_id,workspace_id,invocation_id,target_kind,tool_id,target_json,args_json,approval_status,
 execution_status,result_json,requested_at,expires_at,resolved_at,executed_at,session_id,instance_id,origin,executor_key,wake_state)
 VALUES('apr_wake',?,?,'mail','tool','mail',json_object('turn_id',?), '{"to":"edited@example.com"}','approved',
 'completed','{"sent":true,"api_key":"do-not-disclose"}',1,2,2,3,?,?,'hosted_tool','mail','due')`,
		store.DefaultProfileID, h.workspaceID, events[0].TurnID, s.ID, main.InstanceID)
	if err != nil {
		t.Fatal(err)
	}
	return h, s, db, main.InstanceID
}

func requireDrainedWakePrompt(t *testing.T, events <-chan acp.AgentEvent, turnID string) {
	t.Helper()
	done := false
	for {
		select {
		case event, ok := <-events:
			switch {
			case !ok && !done:
				t.Fatalf("prompt stream closed without Done for turn %q", turnID)
			case !ok:
				return
			case done:
				t.Fatalf("unexpected event %q after Done for turn %q", event.Type, turnID)
			case event.Type == acp.EventTypeDone && event.TurnID != turnID:
				t.Fatalf("Done turn = %q, want %q", event.TurnID, turnID)
			case event.Type == acp.EventTypeDone:
				done = true
			}
		default:
			t.Fatalf("prompt stream for turn %q remained open after the drain", turnID)
		}
	}
}

func recoverWakeFixture(t *testing.T, h *harness) {
	t.Helper()
	if err := h.manager.RecoverApprovalWakes(t.Context()); err != nil {
		t.Fatal(err)
	}
	drainDelivery(t, h.manager)
}

func assertWakeState(t *testing.T, db *globaldb.GlobalDB, want, target string) {
	t.Helper()
	var state, sessionID string
	err := db.DB().
		QueryRowContext(t.Context(), `SELECT wake_state,COALESCE(wake_session_id,'') FROM tool_approval_pending WHERE approval_id='apr_wake'`).
		Scan(&state, &sessionID)
	if err != nil || state != want || sessionID != target {
		t.Fatalf("wake state=%s session=%s err=%v", state, sessionID, err)
	}
}

func TestApprovalWakeReceipt(t *testing.T) {
	t.Parallel()
	t.Run("Should omit the edit marker for an unchanged approval", func(t *testing.T) {
		t.Parallel()
		message, err := approvalWakeMessage(store.ApprovalWake{Origin: "hosted_tool", Decision: "approved"})
		if err != nil || strings.Contains(message, `"edited"`) {
			t.Fatalf("unexpected wake %q, error = %v", message, err)
		}
	})
	t.Run("Should keep approval access with the requester and its creator after replacement", func(t *testing.T) {
		t.Parallel()
		lookup := func(_ context.Context, id string) (*Info, error) {
			return &Info{
				ID: id, InstanceID: "instance", ReplacedBySessionID: "successor",
				StartedBy: store.SessionStartedBy{Kind: "session", SessionID: "creator"},
			}, nil
		}
		if CanAccessHeldApproval(t.Context(), lookup, "successor", "requester") ||
			!CanAccessHeldApproval(t.Context(), lookup, "requester", "requester") ||
			!CanAccessHeldApproval(t.Context(), lookup, "creator", "requester") {
			t.Fatal("replacement changed approval access")
		}
	})
	t.Run("Should recover the original request across a pause and replacement", func(t *testing.T) {
		t.Parallel()
		h, s, db, instance := pendingWakeFixture(t)
		ctx := t.Context()
		if _, err := db.DB().ExecContext(ctx,
			`UPDATE tool_approval_pending SET original_args_json='{"to":"draft@example.com"}' WHERE approval_id='apr_wake'`,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Instances().Pause(ctx, instance, "operator"); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "queued", s.ID)
		_, entry, err := db.ApprovalWake(ctx, "apr_wake")
		if err != nil || entry.MessageID != "approval:apr_wake" || entry.HumanIngress ||
			strings.Contains(entry.Text, "do-not-disclose") ||
			strings.Contains(entry.Text, "draft@example.com") || !strings.Contains(entry.Text, `"edited":true`) ||
			!strings.Contains(entry.Text, "edited@example.com") {
			t.Fatalf("queue entry=%+v err=%v", entry, err)
		}
		second := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, second)
		t.Cleanup(func() { reportSessionStop(t, h, second.ID) })
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE sessions SET instance_id=? WHERE id=?`, instance, second.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE agent_instances SET main_session_id=? WHERE id=?`, second.ID, instance); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "queued", second.ID)
		var old string
		if err := db.DB().
			QueryRowContext(ctx, `SELECT status FROM session_input_queue WHERE id=?`, entry.ID).
			Scan(&old); err != nil ||
			old != "canceled" {
			t.Fatalf("old status=%s err=%v", old, err)
		}
		if _, err := db.Instances().Resume(ctx, instance, 10, true); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "done", second.ID)
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		calls := h.driver.promptCalls
		if len(calls) != 2 || calls[1].Meta.Synthetic == nil {
			t.Fatalf("provider calls=%v", calls)
		}
		meta := calls[1].Meta.Synthetic
		if meta.OriginSessionID != s.ID || meta.RequestID != "request:1" || meta.WakeEventID != "apr_wake" ||
			meta.Kind != approvalResultKind {
			t.Fatalf("identity=%+v", meta)
		}
	})
	t.Run("Should deliver a stale claim only if its input event is missing", func(t *testing.T) {
		t.Parallel()
		h, s, db, _ := pendingWakeFixture(t)
		ctx := t.Context()
		h.manager.restartInputsHeld.Store(s.ID, true)
		defer h.manager.restartInputsHeld.Delete(s.ID)
		for _, persisted := range []bool{false, true} {
			recoverWakeFixture(t, h)
			claimed, ok, err := db.ClaimNextSessionInput(ctx, s.ID, h.manager.now())
			if err != nil || !ok {
				t.Fatalf("claim=%+v err=%v", claimed, err)
			}
			if persisted {
				req, err := h.manager.newQueuedInputPromptRequest(s.ID, queuedInputFromEntry(&claimed))
				if err != nil {
					t.Fatal(err)
				}
				if err := h.manager.recordPromptInputEvent(ctx, s, &req); err != nil {
					t.Fatal(err)
				}
			}
			if count, err := db.FailStaleDispatchingSessionInputs(ctx, h.manager.now()); err != nil || count != 1 {
				t.Fatalf("stale claims=%d err=%v", count, err)
			}
		}
		recoverWakeFixture(t, h)
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "done", s.ID)
		var rows int
		if err := db.DB().
			QueryRowContext(ctx, `SELECT count(*) FROM session_input_queue WHERE message_id='approval:apr_wake'`).
			Scan(&rows); err != nil ||
			rows != 2 {
			t.Fatalf("attempts=%d err=%v", rows, err)
		}
	})
	t.Run("Should bind a new receipt to the same approval after a provider refusal", func(t *testing.T) {
		t.Parallel()
		h, s, db, _ := pendingWakeFixture(t)
		ctx := t.Context()
		h.manager.restartInputsHeld.Store(s.ID, true)
		defer h.manager.restartInputsHeld.Delete(s.ID)
		recoverWakeFixture(t, h)
		first, ok, err := db.ClaimNextSessionInput(ctx, s.ID, h.manager.now())
		if err != nil || !ok {
			t.Fatalf("claim=%+v err=%v", first, err)
		}
		if err := db.MarkSessionInputSent(ctx, s.ID, first.ID, h.manager.now()); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "done", s.ID)
		for range 2 {
			h.manager.requeueRefusedWakes(s, s.ID, queuedInputFromEntry(&first))
			drainDelivery(t, h.manager)
		}
		assertWakeState(t, db, "queued", s.ID)
		_, retry, err := db.ApprovalWake(ctx, "apr_wake")
		if err != nil || retry.ID == first.ID || retry.MessageID != first.MessageID || retry.TurnID == first.TurnID {
			t.Fatalf("retry=%+v err=%v", retry, err)
		}
		var rows int
		if err := db.DB().
			QueryRowContext(ctx, `SELECT count(*) FROM session_input_queue WHERE message_id LIKE 'approval:apr_wake%'`).
			Scan(&rows); err != nil ||
			rows != 2 {
			t.Fatalf("attempts=%d err=%v", rows, err)
		}
	})
	t.Run("Should return a refused operation result to its original receipt owner", func(t *testing.T) {
		t.Parallel()
		h, s, db, instance := pendingWakeFixture(t)
		ctx := t.Context()
		h.manager.restartInputsHeld.Store(s.ID, true)
		defer h.manager.restartInputsHeld.Delete(s.ID)
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE tool_approval_pending SET wake_state='done',wake_session_id=? WHERE approval_id='apr_wake'`, s.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO external_operations
 (id,session_id,instance_id,tool_id,effect_digest,request_key,state,receipt_json,created_at)
 VALUES('op',?,?,'mail','digest','key','resolved','{"resolution":{"by":"human","sent":true,"wake_state":"due"}}',1)`, s.ID, instance); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		first, ok, err := db.ClaimNextSessionInput(ctx, s.ID, h.manager.now())
		if err != nil || !ok || first.MessageID != "operation:op" {
			t.Fatalf("claim=%+v err=%v", first, err)
		}
		if err := db.MarkSessionInputSent(ctx, s.ID, first.ID, h.manager.now()); err != nil {
			t.Fatal(err)
		}
		h.manager.requeueRefusedWakes(s, s.ID, queuedInputFromEntry(&first))
		drainDelivery(t, h.manager)
		wake, retry, err := db.ApprovalWake(ctx, first.MessageID)
		if err != nil || retry.ID == first.ID || retry.MessageID != first.MessageID || wake.State != "queued" ||
			wake.Decision != "sent" {
			t.Fatalf("retry=%+v wake=%+v err=%v", retry, wake, err)
		}
	})
	t.Run("Should cancel open approvals and queued results on archive", func(t *testing.T) {
		t.Parallel()
		h, s, db, instance := pendingWakeFixture(t)
		ctx := t.Context()
		h.manager.restartInputsHeld.Store(s.ID, true)
		defer h.manager.restartInputsHeld.Delete(s.ID)
		recoverWakeFixture(t, h)
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO tool_approval_pending
 (approval_id,profile_id,workspace_id,invocation_id,target_kind,tool_id,args_json,approval_status,requested_at,expires_at,session_id,instance_id,origin,executor_key)
 SELECT 'apr_pending',profile_id,workspace_id,'other',target_kind,tool_id,args_json,'pending',requested_at,expires_at,session_id,instance_id,origin,executor_key FROM tool_approval_pending WHERE approval_id='apr_wake'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `UPDATE sessions SET state='stopped' WHERE id=?`, s.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Instances().Archive(ctx, instance); err != nil {
			t.Fatal(err)
		}
		assertWakeState(t, db, "none", s.ID)
		var status string
		if err := db.DB().
			QueryRowContext(ctx, `SELECT approval_status FROM tool_approval_pending WHERE approval_id='apr_pending'`).
			Scan(&status); err != nil ||
			status != "canceled" {
			t.Fatalf("status=%s err=%v", status, err)
		}
	})
}

func TestProviderWakeGrant(t *testing.T) {
	t.Parallel()
	t.Run("Should activate a waiting grant after downtime without renewing it on replay", func(t *testing.T) {
		t.Parallel()
		h, s, db, instance := pendingWakeFixture(t)
		ctx := t.Context()
		if _, err := db.DB().ExecContext(ctx, `UPDATE tool_approval_pending SET origin='provider_request',
 target_kind='provider_action',tool_id=NULL,execution_status=NULL,executed_at=NULL,result_json=NULL,
 grant_state='waiting' WHERE approval_id='apr_wake'`); err != nil {
			t.Fatal(err)
		}
		h.manager.restartInputsHeld.Store(s.ID, true)
		defer h.manager.restartInputsHeld.Delete(s.ID)
		recoverWakeFixture(t, h)
		entry, ok, err := db.ClaimNextSessionInput(ctx, s.ID, h.manager.now())
		if err != nil || !ok {
			t.Fatalf("claim=%+v err=%v", entry, err)
		}
		req, err := h.manager.newQueuedInputPromptRequest(s.ID, queuedInputFromEntry(&entry))
		if err != nil {
			t.Fatal(err)
		}
		event := h.manager.preparePromptInputEvent(s, &req)
		event.Timestamp = h.manager.now().Add(-time.Hour)
		if _, err := h.manager.recordPromptInputWithAuthoredText(
			ctx, s, event, req.authoredMessage, req.eventID, req.inputIdempotent,
		); err != nil {
			t.Fatal(err)
		}
		if count, err := db.FailStaleDispatchingSessionInputs(ctx, h.manager.now()); err != nil || count != 1 {
			t.Fatalf("stale=%d err=%v", count, err)
		}
		if _, err := db.Instances().Pause(ctx, instance, "operator"); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "queued", s.ID)
		if _, err := db.Instances().Resume(ctx, instance, 10, true); err != nil {
			t.Fatal(err)
		}
		earliest := h.manager.now().Add(30 * time.Minute).UnixMilli()
		recoverWakeFixture(t, h)
		latest := h.manager.now().Add(30 * time.Minute).UnixMilli()
		assertWakeState(t, db, "done", s.ID)
		if err := db.ReadyProviderGrant(ctx, "apr_wake", s.ID, h.manager.now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		var deadline int64
		err = db.DB().QueryRowContext(ctx, `SELECT grant_expires_at FROM tool_approval_pending
 WHERE approval_id='apr_wake' AND grant_state='ready'`).Scan(&deadline)
		if err != nil || deadline < earliest || deadline > latest {
			t.Fatalf("deadline=%d range=[%d,%d] err=%v", deadline, earliest, latest, err)
		}
	})
	t.Run("Should start the grant clock only when the provider receives the wake turn", func(t *testing.T) {
		t.Parallel()
		h, s, db, instance := pendingWakeFixture(t)
		ctx := t.Context()
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE tool_approval_pending SET origin='provider_request',target_json=json_set(target_json,'$.tool_name','send_mail','$.cwd','/work'),target_kind='provider_action',tool_id=NULL,execution_status=NULL,executed_at=NULL,result_json=NULL,grant_state='waiting' WHERE approval_id='apr_wake'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Instances().Pause(ctx, instance, "operator"); err != nil {
			t.Fatal(err)
		}
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "queued", s.ID)
		_, initial, err := db.ApprovalWake(ctx, "apr_wake")
		if err != nil {
			t.Fatal(err)
		}
		grant := func() (string, int64, error) {
			var state string
			var deadline int64
			err := db.DB().
				QueryRowContext(ctx, `SELECT grant_state,COALESCE(grant_expires_at,0) FROM tool_approval_pending WHERE approval_id='apr_wake'`).
				Scan(&state, &deadline)
			return state, deadline, err
		}
		if state, deadline, err := grant(); err != nil || state != "waiting" || deadline != 0 {
			t.Fatalf("paused grant=%s deadline=%d err=%v", state, deadline, err)
		}
		observed := make(chan int64, 1)
		h.driver.promptHook = func(_ *fakeProcess, r acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if !strings.Contains(r.Message, "send_mail") || !strings.Contains(r.Message, "/work") {
				t.Errorf("missing provider identity: %s", r.Message)
			}
			state, deadline, err := grant()
			if err != nil || state != "ready" {
				t.Errorf("grant at dispatch=%s err=%v", state, err)
			}
			observed <- deadline
			return completedSyntheticPromptEvents(r.TurnID), nil
		}
		if _, err := db.Instances().Resume(ctx, instance, 10, true); err != nil {
			t.Fatal(err)
		}
		earliest := h.manager.now().Add(30 * time.Minute).UnixMilli()
		recoverWakeFixture(t, h)
		latest := h.manager.now().Add(30 * time.Minute).UnixMilli()
		assertWakeState(t, db, "done", s.ID)
		select {
		case expiry := <-observed:
			if expiry < earliest || expiry > latest {
				t.Fatalf("grant deadline=%d range=[%d,%d]", expiry, earliest, latest)
			}
		default:
			t.Fatal("missing provider prompt")
		}
		h.manager.restartInputsHeld.Store(s.ID, true)
		defer h.manager.restartInputsHeld.Delete(s.ID)
		h.manager.requeueRefusedWakes(s, s.ID, queuedInputFromEntry(&initial))
		drainDelivery(t, h.manager)
		assertWakeState(t, db, "queued", s.ID)
		if state, deadline, err := grant(); err != nil || state != "waiting" || deadline != 0 {
			t.Fatalf("refused grant=%s deadline=%d err=%v", state, deadline, err)
		}
		h.manager.restartInputsHeld.Delete(s.ID)
		recoverWakeFixture(t, h)
		assertWakeState(t, db, "done", s.ID)
		if state, deadline, err := grant(); err != nil || state != "ready" || deadline == 0 {
			t.Fatalf("resumed grant=%s deadline=%d err=%v", state, deadline, err)
		}
	})
}

func TestApprovalWakeChildRouting(t *testing.T) {
	t.Parallel()
	for _, decision := range []string{"pending", "approved", "denied"} {
		t.Run("Should report a stopped child's "+decision+" provider action without a grant", func(t *testing.T) {
			t.Parallel()
			h, main, db, _ := pendingWakeFixture(t)
			ctx := t.Context()
			child := createSession(t, h)
			registerManagerInputQueueSession(t, db, h, child)
			t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
			if _, err := db.DB().
				ExecContext(ctx, `UPDATE sessions SET root_session_id=?,parent_session_id=? WHERE id=?`,
					main.ID, main.ID, child.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(ctx, `UPDATE tool_approval_pending SET session_id=?,origin='provider_request',
 target_kind='provider_action',tool_id=NULL,execution_status=NULL,executed_at=NULL,result_json=NULL,
 approval_status=?, resolved_at=CASE WHEN ?='pending' THEN NULL ELSE 2 END,
 wake_state=CASE WHEN ?='pending' THEN 'none' ELSE 'due' END,
 grant_state=CASE WHEN ?='approved' THEN 'waiting' ELSE NULL END WHERE approval_id='apr_wake'`,
					child.ID, decision, decision, decision, decision); err != nil {
				t.Fatal(err)
			}
			stop := func(reason string) {
				t.Helper()
				if err := db.UpdateSessionState(
					ctx,
					store.SessionStateUpdate{ID: child.ID, State: "stopped", StopReasonSet: true,
						StopReason: &reason},
				); err != nil {
					t.Fatal(err)
				}
			}
			stop("shutdown")
			if decision != "pending" {
				w, _, err := db.ApprovalWake(ctx, "apr_wake")
				if err != nil || w.Target != child.ID {
					t.Fatalf("shutdown wake=%+v err=%v", w, err)
				}
			}
			stop("completed")
			w, _, err := db.ApprovalWake(ctx, "apr_wake")
			want := decision
			if decision == "pending" {
				want = "canceled"
			}
			if err != nil || w.Target != main.ID || w.Decision != want ||
				decision == "approved" && w.Grant != "expired" {
				t.Fatalf("wake=%+v err=%v", w, err)
			}
			recoverWakeFixture(t, h)
			recoverWakeFixture(t, h)
			assertWakeState(t, db, "done", main.ID)
			h.driver.mu.Lock()
			defer h.driver.mu.Unlock()
			calls := h.driver.promptCalls
			if len(calls) != 2 || !strings.Contains(calls[1].Message, want) ||
				!strings.Contains(calls[1].Message, "Do not repeat") {
				t.Fatalf("provider calls=%v", calls)
			}
		})
	}
	t.Run(
		"Should return a finished child result to its main without transferring a provider grant",
		func(t *testing.T) {
			t.Parallel()
			h, main, db, _ := pendingWakeFixture(t)
			ctx := t.Context()
			child := createSession(t, h)
			registerManagerInputQueueSession(t, db, h, child)
			t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
			if _, err := db.DB().
				ExecContext(ctx, `UPDATE sessions SET root_session_id=?,parent_session_id=? WHERE id=?`, main.ID, main.ID, child.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(ctx, `UPDATE tool_approval_pending SET session_id=? WHERE approval_id='apr_wake'`, child.ID); err != nil {
				t.Fatal(err)
			}
			target := func(want string) {
				t.Helper()
				row, _, err := db.ApprovalWake(ctx, "apr_wake")
				if err != nil || row.Target != want {
					t.Fatalf("wake target=%s want=%s err=%v", row.Target, want, err)
				}
			}
			target(child.ID)
			if _, err := db.DB().
				ExecContext(ctx, `UPDATE sessions SET state='stopped' WHERE id=?`, child.ID); err != nil {
				t.Fatal(err)
			}
			target(main.ID)
			if _, err := db.DB().
				ExecContext(ctx, `UPDATE tool_approval_pending SET origin='provider_request',target_kind='provider_action',tool_id=NULL,execution_status=NULL,executed_at=NULL,result_json=NULL,grant_state='waiting' WHERE approval_id='apr_wake'`); err != nil {
				t.Fatal(err)
			}
			target("")
			if _, err := db.DB().
				ExecContext(ctx, `UPDATE sessions SET state='active' WHERE id=?`, child.ID); err != nil {
				t.Fatal(err)
			}
			target(child.ID)
		},
	)
}
