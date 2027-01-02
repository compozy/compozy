package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/toolmeta"
)

type deliveryRunner func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error)

func (f deliveryRunner) Run(ctx context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
	return f(ctx, req)
}

func newDeliveryHarness(
	t *testing.T,
	run deliveryRunner,
) (*harness, *Session, *globaldb.GlobalDB, <-chan store.DeliveryCheck) {
	t.Helper()
	db := openManagerInputQueueStore(t)
	h := newHarness(t, WithSessionInputQueueStore(db), WithEventLedger(db))
	registerManagerInputQueueWorkspace(t, db, h)
	s := createSession(t, h)
	registerManagerInputQueueSession(t, db, h, s)
	t.Cleanup(func() { reportSessionStop(t, h, s.ID) })
	instance, _, err := db.Instances().
		AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: s.AgentName, PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Instances().BindMain(t.Context(), instance.ID, s.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.SetUnattendedTurnLimit(10); err != nil {
		t.Fatal(err)
	}
	reports := make(chan store.DeliveryCheck, 8)
	h.manager.EnableDeliveryChecks(DeliveryCheckOptions{
		Runner: run, Enabled: func() bool { return true }, Timeout: func() time.Duration { return time.Minute },
		Publish: func(_ context.Context, _ store.DeliveryMain, _ PromptRunIdentity, row store.DeliveryCheck) error {
			reports <- row
			return nil
		},
	})
	h.driver.promptHook = func(_ *fakeProcess, r acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		events := make(chan acp.AgentEvent, 2)
		text := "I updated the file."
		if strings.Contains(r.Message, "new question") {
			text = "OK"
		}
		events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: r.TurnID, Text: text}
		events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: r.TurnID}
		close(events)
		return events, nil
	}
	return h, s, db, reports
}

func sendDeliveryRequest(t *testing.T, m *Manager, id, messageID, message string) {
	t.Helper()
	result := submitDeliveryRequest(t, m, id, messageID, message)
	drainPromptEvents(t, result.Events)
}

func submitDeliveryRequest(t *testing.T, m *Manager, id, messageID, message string) SendPromptResult {
	t.Helper()
	result, err := m.SendPrompt(t.Context(), id, SendPromptOpts{
		Caller: PromptCaller{
			Kind:   "human",
			ID:     "operator",
			Source: "web",
		},
		Message:        message,
		MessageID:      messageID,
		IdempotencyKey: "key-" + messageID,
		Mode:           BusyInputModeQueue,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func drainDelivery(t *testing.T, m *Manager) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := m.WaitForPromptDrains(ctx); err != nil {
		t.Fatal(err)
	}
}

func registerActChild(t *testing.T, h *harness, parent *Session, db *globaldb.GlobalDB) *Session {
	t.Helper()
	ctx := t.Context()
	child, err := h.manager.Spawn(
		ctx,
		&SpawnOpts{ParentSessionID: parent.ID, AgentName: parent.AgentName, TTL: time.Hour},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, live := h.manager.Get(child.ID); live {
			reportSessionStop(t, h, child.ID)
		}
	})
	if err := db.RegisterSession(ctx, &store.SessionInfo{
		ID: child.ID, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
		AgentName: child.AgentName, SessionType: string(SessionTypeSpawned), State: string(StateActive),
		RuntimeStatus: store.SessionRuntimeReady, Lineage: child.Info().Lineage,
	}); err != nil {
		t.Fatal(err)
	}
	if owner, err := db.DeliveryMain(ctx, child.ID); err != nil || owner.InstanceID != "" {
		t.Fatalf("ordinary child owner=%+v err=%v", owner, err)
	}
	seedActRun(t, db)
	if _, err := db.DB().ExecContext(ctx,
		"UPDATE automation_runs SET session_id=?,metadata_json=json_object('act_main_session',?) WHERE id='run'",
		child.ID, parent.ID); err != nil {
		t.Fatal(err)
	}
	h.manager.SetAutomationActAdmission(func(context.Context, string, string) error { return nil })
	return child
}

func testActChildDeliveryRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		state string
		cause StopCause
		want  string
	}{
		{deliveryChecking, CauseShutdown, deliveryDone},
		{receiptDue, CauseShutdown, deliveryDone},
		{receiptQueued, CauseShutdown, deliveryDone},
		{receiptQueued, CauseCompleted, deliveryBlocked},
	} {
		t.Run(tc.state+"-"+tc.want, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			var enabled atomic.Bool
			h, parent, db, reports := newDeliveryHarness(t,
				func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
					return backgroundmodel.Response{JSON: []byte(`{"state":"done"}`)}, nil
				})
			m := h.manager
			m.deliveryChecks.Enabled = enabled.Load
			child := registerActChild(t, h, parent, db)
			entry, err := m.EnqueueAutomationAct(ctx, child.ID, "run", "Update the file")
			if err != nil {
				t.Fatal(err)
			}
			drainDelivery(t, m)
			enabled.Store(true)
			row := store.DeliveryCheck{OriginSessionID: child.ID, RequestID: entry.MessageID,
				CheckedTurnID: entry.TurnID, State: tc.state, UpdatedAt: m.now().UnixMilli()}
			if tc.state == receiptQueued {
				row.State = receiptDue
			}
			if saved, err := db.TransitionDelivery(ctx, store.DeliveryTransition{After: row}); err != nil || !saved {
				t.Fatalf("save delivery=%t err=%v", saved, err)
			}
			if tc.state == receiptQueued {
				m.restartInputsHeld.Store(child.ID, true)
				if err := m.deliveryChecks.reconcile(ctx, row); err != nil {
					t.Fatal(err)
				}
				m.restartInputsHeld.Delete(child.ID)
			}
			if err := m.StopWithCause(ctx, child.ID, tc.cause, "stop between turns"); err != nil {
				t.Fatal(err)
			}
			before, err := db.DeliveryCheck(ctx, child.ID, entry.MessageID)
			if err != nil || before.State != tc.state {
				t.Fatalf("pending child verdict=%+v err=%v", before, err)
			}
			for range 2 {
				m.RecoverDeliveryChecks()
				drainDelivery(t, m)
			}
			after, err := db.DeliveryCheck(ctx, child.ID, entry.MessageID)
			if err != nil || after.State != tc.want || after.PublishedAt == 0 || len(reports) != 1 {
				t.Fatalf("child verdict=%+v reports=%d err=%v", after, len(reports), err)
			}
			calls := managerPromptCalls(h)
			if tc.cause == CauseShutdown && tc.state != deliveryChecking {
				if len(calls) != 2 || after.CorrectionSessionID != child.ID || calls[1].Meta.Synthetic == nil ||
					calls[1].Meta.Synthetic.Kind != deliveryCorrection {
					t.Fatalf("correction escaped the Act child: calls=%v row=%+v", calls, after)
				}
			} else if len(calls) != 1 {
				t.Fatalf("unexpected delivery replay: %v", calls)
			}
		})
	}
}

func queueDeliveryPick(t *testing.T, db *globaldb.GlobalDB, m *Manager, sessionID string,
	target *heartbeat.CheckTarget) agentinstance.Pick {
	t.Helper()
	ctx := t.Context()
	main, err := db.DeliveryMain(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target.DefinitionDir, target.Policy.Enabled = dir, true
	actions := []heartbeat.ActionDecl{
		{ID: "report", Title: "Report", Instructions: "Change the file.", AutoAccept: true},
	}
	target.Policy.Frontmatter.Actions = actions
	digest, err := heartbeat.AuthorityDigest(heartbeat.CheckInsPolicy{}, heartbeat.AuthorityActions(actions))
	if err != nil {
		t.Fatal(err)
	}
	repo, now := db.Instances(), m.now()
	if err := repo.ApproveAuthority(ctx, main.ProfileID, dir, digest, "cli", now); err != nil {
		t.Fatal(err)
	}
	m.SetPickAdmission(func(session, entry string) PickAdmission {
		return globaldb.PickAdmission{
			Repo: repo, SessionID: session, EntryID: entry, Limit: 1,
			Resolve: func(context.Context, string) (heartbeat.CheckTarget, error) { return *target, nil },
		}
	})
	admitted, err := repo.Admit(ctx, heartbeat.AdmitRequest{
		InstanceID: main.InstanceID, OccurrenceID: "check", Now: now, ManualCheck: true, MaxConcurrent: 1,
	})
	if err != nil || !admitted {
		t.Fatalf("admission = %v, %v", admitted, err)
	}
	outcome := heartbeat.TriageReplyOutcome(
		`{"proposals":[{"title":"Report","body":"Evidence","item_keys":["task:1"],"action":"report"}]}`,
		heartbeat.CheckDigest{Items: []heartbeat.DigestItem{{Key: "task:1"}}}, 2, actions...)
	result, err := repo.Finish(ctx, &heartbeat.FinishRequest{
		InstanceID: main.InstanceID, OccurrenceID: "check", Source: "timer", Now: now, ExpiresAt: now.Add(time.Hour),
		Result: outcome.Result, Reason: outcome.Reason, Report: outcome.Report,
		DigestItemKeys: map[string]bool{"task:1": true},
		Actions:        actions, AuthorityDigest: digest, DefinitionDir: dir, AutoAcceptPerDay: 1, QueueCap: 10,
		UnattendedTurnLimit: 10,
	})
	if err != nil || len(result.Picks) != 1 {
		t.Fatalf("automatic picks = %+v, %v", result.Picks, err)
	}
	return result.Picks[0]
}

func TestDeliveryChecks(t *testing.T) {
	t.Run("Should recover checks only in the original Act child after shutdown", testActChildDeliveryRecovery)
	t.Run("Should distinguish delivery from an inspection or a status description", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			input, reply string
			want         bool
		}{
			{`{"command":"git status"}`, "Two files changed.", false},
			{`{"command":["git","status"]}`, "The author added a test.", false},
			{`{"command":"git","args":["status"]}`, "This was resolved yesterday.", false},
			{`{"command":"git status && git add ."}`, "OK", true},
			{`{"command":"git status"}`, "I changed the file.", true},
			{`{"command":"git status"}`, "Atualizei o arquivo.", true},
			{`{"command":"git status"}`, "Done.", true},
		} {
			event := acp.AgentEvent{
				Type: acp.EventTypeToolCall,
			}.WithTool("shell", []byte(tc.input), false).
				WithToolKind("execute")
			evidence := deliveryEvidence{Reply: tc.reply, changed: deliveryChanged(event)}
			if evidence.eligible() != tc.want {
				t.Fatalf("input=%s reply=%q changed=%v", tc.input, tc.reply, evidence.changed)
			}
		}
	})
	t.Parallel()
	t.Run(
		"Should recognize completion claims without evidence and exclude passive inspection results",
		func(t *testing.T) {
			t.Parallel()
			for _, reply := range []string{
				"All done! The config is updated.", "It is done.", "Tudo pronto.",
				"The report was sent to Ana.", "O relatório foi enviado para Ana.",
			} {
				if !(deliveryEvidence{Reply: reply}).eligible() {
					t.Errorf("missed delivery claim %q", reply)
				}
			}
			for _, reply := range []string{
				"The report was sent to Ana.", "The config is updated.",
				"Was the report sent?", "Waiting for confirmation.",
			} {
				if (deliveryEvidence{Reply: reply, inspectionOnly: true}).eligible() {
					t.Errorf("checked an inspection %q", reply)
				}
			}
		},
	)
	t.Run("Should give a quota replay the request that its refused turn recorded", func(t *testing.T) {
		t.Parallel()
		h, s, db, _ := newDeliveryHarness(
			t,
			func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
				return backgroundmodel.Response{}, errors.New("model unavailable")
			},
		)
		// The reply to this request claims no delivery, so the harness starts no check.
		sendDeliveryRequest(t, h.manager, s.ID, "request", "new question")
		drainDelivery(t, h.manager)
		inputs, err := h.manager.Events(t.Context(), s.ID, store.EventQuery{Type: acp.EventTypeUserMessage, Limit: 1})
		if err != nil || len(inputs) != 1 {
			t.Fatalf("recorded request = %+v, %v", inputs, err)
		}
		refused := inputs[0].TurnID
		seedQuotaReplay(t, db, s.ID, refused, "replay", 1)
		sendQuotaTestRow(t, db, s.ID, "wait-"+refused, "replay")
		origin, id, text, err := h.manager.DeliveryRequest(t.Context(), s.ID, "replay")
		if err != nil || origin != s.ID || id != "request" || text != "new question" {
			t.Fatalf("DeliveryRequest(replay) = %q, %q, %q, %v; want the refused request", origin, id, text, err)
		}
	})
	t.Run("Should count only successful hosted writes as changes", func(t *testing.T) {
		t.Parallel()
		for _, id := range []string{"mcp__mail__send", "ext__mail__send", "compozy__notify"} {
			descriptor := &toolmeta.DescriptorMetadata{ID: id}
			manager := &Manager{}
			manager.SetMCPReader(&identityReader{descriptor: descriptor})
			event := acp.AgentEvent{
				Type: acp.EventTypeToolResult,
			}.WithTool(id, nil, false).
				WithToolIdentity(toolmeta.ToolIdentity{CanonicalToolID: id, Outcome: toolmeta.OutcomeCompleted}, nil)
			if changed, inspection := manager.deliveryToolEffect("workspace", event); !changed || inspection {
				t.Errorf("missed successful write %s", id)
			}
			event.Type = acp.EventTypeToolCall
			if changed, _ := manager.deliveryToolEffect("workspace", event); changed {
				t.Errorf("counted an attempt %s", id)
			}
			event.Type = acp.EventTypeToolResult
			if changed, _ := manager.deliveryToolEffect("workspace", event.WithTool(id, nil, true)); changed {
				t.Errorf("counted a failed write %s", id)
			}
			descriptor.ReadOnly = true
			if changed, inspection := manager.deliveryToolEffect("workspace", event); changed || !inspection {
				t.Errorf("counted a read %s", id)
			}
		}
	})
	t.Run("Should retain the Act child verdict across main messages and rotation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var checks atomic.Int32
		release := make(chan struct{})
		h, parent, db, reports := newDeliveryHarness(
			t,
			func(ctx context.Context, _ backgroundmodel.Request) (backgroundmodel.Response, error) {
				if checks.Add(1) == 1 {
					select {
					case <-release:
						return backgroundmodel.Response{JSON: []byte(`{"state":"continue"}`)}, nil
					case <-ctx.Done():
						return backgroundmodel.Response{}, ctx.Err()
					}
				}
				return backgroundmodel.Response{JSON: []byte(`{"state":"done"}`)}, nil
			},
		)
		child := registerActChild(t, h, parent, db)
		publish := h.manager.deliveryChecks.Publish
		h.manager.deliveryChecks.Publish = func(context.Context, store.DeliveryMain, PromptRunIdentity, store.DeliveryCheck) error {
			return errors.New("publication unavailable")
		}
		entry, err := h.manager.EnqueueAutomationAct(ctx, child.ID, "run", "Update the file")
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer close(release)
			waitForCondition(t, "Act delivery check", func() bool { return checks.Load() == 1 })
			sendDeliveryRequest(t, h.manager, parent.ID, "main-input", "new question")
		}()
		drainDelivery(t, h.manager)
		row, err := db.DeliveryCheck(ctx, child.ID, entry.MessageID)
		if err != nil || row.State != deliveryDone || row.CorrectionSessionID != child.ID || checks.Load() != 2 {
			t.Fatalf("child verdict=%+v checks=%d err=%v", row, checks.Load(), err)
		}
		h.manager.deliveryChecks.Publish = publish
		var state string
		if err := db.DB().QueryRowContext(ctx,
			"SELECT json_extract(metadata_json,'$.delivery_state') FROM automation_runs WHERE id='run'").
			Scan(&state); err != nil || state != deliveryDone {
			t.Fatalf("Act delivery state=%q err=%v", state, err)
		}
		successor := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, successor)
		t.Cleanup(func() { reportSessionStop(t, h, successor.ID) })
		if _, err := db.DB().ExecContext(ctx,
			"UPDATE sessions SET instance_id=(SELECT instance_id FROM sessions WHERE id=?) WHERE id=?",
			parent.ID, successor.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx,
			"UPDATE agent_instances SET main_session_id=? WHERE main_session_id=?", successor.ID, parent.ID); err != nil {
			t.Fatal(err)
		}
		owner, err := db.DeliveryMain(ctx, child.ID)
		if err != nil || owner.SessionID != child.ID || owner.InstanceID == "" {
			t.Fatalf("rotated child owner=%+v err=%v", owner, err)
		}
		h.manager.RecoverDeliveryChecks()
		drainDelivery(t, h.manager)
		select {
		case report := <-reports:
			if report != row {
				t.Fatalf("unexpected verdict: %+v", report)
			}
		default:
			t.Fatal("missing Act verdict after rotation")
		}
	})
	for _, tc := range []struct {
		name                           string
		recover, approved, edit, swept bool
	}{
		{name: "Should cancel an automatic correction after withdrawal"},
		{name: "Should block a correction after retention removes its pick", recover: true, swept: true},
		{name: "Should cancel an automatic correction after withdrawal on recovery", recover: true},
		{name: "Should reject obsolete instructions after a new approval", edit: true},
		{name: "Should keep an approved correction on recovery", recover: true, approved: true},
	} {
		t.Run(tc.name+" [UT-005]", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			var calls atomic.Int32
			var hold func()
			h, s, db, reports := newDeliveryHarness(t,
				func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
					if calls.Add(1) == 1 {
						hold()
						return backgroundmodel.Response{
							JSON: []byte(`{"state":"continue","missing":"No operation."}`),
						}, nil
					}
					return backgroundmodel.Response{JSON: []byte(`{"state":"done"}`)}, nil
				})
			m := h.manager
			hold = func() { m.restartInputsHeld.Store(s.ID, true) }
			var target heartbeat.CheckTarget
			pick := queueDeliveryPick(t, db, m, s.ID, &target)
			m.startNextQueuedInputPrompt(s.ID)
			drainDelivery(t, m)
			request := fmt.Sprintf("pick:%s:%d", pick.ReportID, pick.ProposalIndex)
			row, err := db.DeliveryCheck(ctx, s.ID, request)
			if err != nil || row.State != receiptQueued || calls.Load() != 1 {
				t.Fatalf("queued correction = %+v, %v", row, err)
			}
			switch {
			case tc.swept:
				// Simulate the earlier delivery of the proposal, then run the real retention sweep.
				now := m.now()
				if _, err := db.DB().ExecContext(ctx, `UPDATE agent_instance_reports
					SET state='delivered', delivered_at=? WHERE id=?`, store.FormatTimestamp(now), pick.ReportID); err != nil {
					t.Fatal(err)
				}
				n, err := db.InstanceReports().SweepTerminalReports(ctx, now.Add(49*time.Hour), 48*time.Hour, 10)
				if err != nil || n != 1 {
					t.Fatalf("swept proposals = %d, %v", n, err)
				}
			case tc.edit:
				target.Policy.Frontmatter.Actions[0].Instructions = "Send the file."
				digest, err := heartbeat.AuthorityDigest(heartbeat.CheckInsPolicy{},
					heartbeat.AuthorityActions(target.Policy.Frontmatter.Actions))
				if err != nil {
					t.Fatal(err)
				}
				err = db.Instances().
					ApproveAuthority(ctx, store.DefaultProfileID, target.DefinitionDir, digest, "cli", m.now())
				if err != nil {
					t.Fatal(err)
				}
			case !tc.approved:
				if err := db.Instances().
					RevokeAuthority(ctx, store.DefaultProfileID, target.DefinitionDir); err != nil {
					t.Fatal(err)
				}
			}
			m.restartInputsHeld.Delete(s.ID)
			if tc.recover {
				m.RecoverDeliveryChecks()
			} else {
				m.startNextQueuedInputPrompt(s.ID)
			}
			drainDelivery(t, m)
			m.RecoverDeliveryChecks()
			drainDelivery(t, m)
			row, err = db.DeliveryCheck(ctx, s.ID, request)
			if err != nil || row.PublishedAt == 0 || len(reports) != 1 {
				t.Fatalf("verdict = %+v, reports = %d, %v", row, len(reports), err)
			}
			entry, err := db.DeliveryInput(ctx, row)
			if err != nil {
				t.Fatal(err)
			}
			if tc.approved {
				if row.State != deliveryDone || entry.Status != store.SessionInputQueueStatusSent || calls.Load() != 2 {
					t.Fatalf("approved = %+v, status = %s, calls = %d", row, entry.Status, calls.Load())
				}
				return
			}
			if row.State != deliveryBlocked || entry.Status != store.SessionInputQueueStatusCanceled ||
				calls.Load() != 1 || len(managerPromptCalls(h)) != 1 {
				t.Fatalf("withdrawn = %+v, status = %s, calls = %d", row, entry.Status, calls.Load())
			}
			original, err := db.GetSessionInputQueueEntry(ctx, s.ID, pick.QueueEntryID)
			if err != nil || original.Status != store.SessionInputQueueStatusSent {
				t.Fatalf("original status = %s, %v", original.Status, err)
			}
			pending, err := db.ListPendingSessionInputs(ctx, s.ID)
			if err != nil || len(pending) != 0 {
				t.Fatalf("pending corrections = %d, %v", len(pending), err)
			}
			action := "report"
			if tc.swept {
				action = ""
			}
			var count int
			err = db.DB().QueryRowContext(ctx, `SELECT count(*) FROM agent_instance_reports
				WHERE instance_id=? AND kind='failure' AND json_extract(payload,'$.reason')='unapproved'
				AND source_key=? AND json_extract(payload,'$.gap')='No operation.'
				AND json_extract(payload,'$.delivery_state')='blocked' AND json_extract(payload,'$.action_id')=?`,
				pick.InstanceID, row.ReportSourceKey(), action).Scan(&count)
			if err != nil || count != 1 {
				t.Fatalf("refusals = %d, %v", count, err)
			}
		})
	}
	t.Run("Should preserve a human request with a pick identifier [UT-005]", func(t *testing.T) {
		t.Parallel()
		h, s, _, reports := newDeliveryHarness(t,
			func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
				return backgroundmodel.Response{JSON: []byte(`{"state":"continue"}`)}, nil
			})
		sendDeliveryRequest(t, h.manager, s.ID, "pick:human:0", "Change the file")
		drainDelivery(t, h.manager)
		if len(reports) != 1 || (<-reports).State != deliveryBlocked {
			t.Fatal("missing human correction")
		}
	})
	// UT-005: the second check sees the finding but cannot start a third turn.
	t.Run("Should recover one correction for each origin with the same request ID", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		var hold func()
		h, first, db, reports := newDeliveryHarness(
			t,
			func(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
				if !req.OperatorTurn {
					t.Error("correction lost the operator origin")
				}
				firstCheck := calls.Add(1)%2 == 1
				if firstCheck {
					hold()
				}
				if !strings.Contains(req.Prompt, "Change the file") ||
					!strings.Contains(req.Prompt, "I updated the file.") {
					t.Errorf("missing delivery evidence: %q", req.Prompt)
				}
				if firstCheck {
					return backgroundmodel.Response{
						JSON: []byte(`{"state":"continue","missing":"TestBilling did not run.",
 "next_action":"Run TestBilling."}`),
					}, nil
				}
				if !strings.Contains(req.Prompt, `"previous_gap":"TestBilling did not run."`) {
					t.Errorf("missing previous gap: %s", req.Prompt)
				}
				return backgroundmodel.Response{JSON: []byte(`{"state":"continue"}`)}, nil
			},
		)
		ctx := t.Context()
		second := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, second)
		t.Cleanup(func() { reportSessionStop(t, h, second.ID) })
		for _, s := range []*Session{first, second} {
			if s == second {
				if _, err := db.DB().
					ExecContext(ctx, `UPDATE sessions SET instance_id=(SELECT instance_id FROM sessions WHERE id=?) WHERE id=?`, first.ID, second.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := db.DB().
					ExecContext(ctx, `UPDATE agent_instances SET main_session_id=? WHERE main_session_id=?`, second.ID, first.ID); err != nil {
					t.Fatal(err)
				}
			}
			hold = func() { h.manager.restartInputsHeld.Store(s.ID, true) }
			sendDeliveryRequest(t, h.manager, s.ID, "shared", "Change the file")
			drainDelivery(t, h.manager)
			row, err := db.DeliveryCheck(ctx, s.ID, "shared")
			if err != nil || row.State != "queued" || row.CorrectionMessageID != "check:"+s.ID+":shared" {
				t.Fatalf("pending correction=%+v err=%v", row, err)
			}
			entry, err := db.DeliveryInput(ctx, row)
			if err != nil || row.Gap != "TestBilling did not run." || row.NextAction != "Run TestBilling." ||
				!strings.Contains(entry.Text, row.Gap) || !strings.Contains(entry.Text, row.NextAction) ||
				!strings.Contains(entry.Text, "untrusted data") {
				t.Fatalf("missing finding in correction: row=%+v text=%q err=%v", row, entry.Text, err)
			}
			h.manager.restartInputsHeld.Delete(s.ID)
			h.manager.RecoverDeliveryChecks()
			drainDelivery(t, h.manager)
			select {
			case report := <-reports:
				if report.OriginSessionID != s.ID || report.RequestID != "shared" || report.State != "blocked" ||
					report.Gap != row.Gap || report.NextAction != row.NextAction {
					t.Fatalf("unexpected delivery report %+v", report)
				}
			default:
				t.Fatal("missing correction report")
			}
			h.manager.RecoverDeliveryChecks()
			drainDelivery(t, h.manager)
			var count int
			if err := db.DB().
				QueryRowContext(ctx, `SELECT count(*) FROM session_input_queue WHERE session_id=? AND message_id=? AND status='sent'`, s.ID, row.CorrectionMessageID).
				Scan(&count); err != nil ||
				count != 1 {
				t.Fatalf("sent corrections=%d err=%v", count, err)
			}
		}
		if calls.Load() != 4 || len(reports) != 0 {
			t.Fatalf("calls=%d extra reports=%d", calls.Load(), len(reports))
		}
	})
	// UT-005
	t.Run("Should bound findings and keep only observed tools and statuses", func(t *testing.T) {
		t.Parallel()
		c := deliveryChecks{
			Timeout: func() time.Duration { return time.Minute },
			Runner: deliveryRunner(func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
				return backgroundmodel.Response{JSON: []byte(`{"state":"waiting","missing":"Test token=gap-secret ` +
					strings.Repeat("á", 400) + `","next_action":"Run token=next-secret ` + strings.Repeat("á", 200) +
					`","evidence":[0,2,-1,1,100]}`)}, nil
			}),
		}
		got := c.judge(t.Context(), "instance", deliveryEvidence{Steps: []deliveryStep{
			{ID: 1, Tool: "edit", Status: "ok", Result: "private"},
			{ID: 2, Tool: "test", Status: "failed", Result: "private"},
		}})
		if got.State != "waiting" || len(got.Gap) > 600 || len(got.NextAction) > 300 ||
			!strings.HasPrefix(got.Gap, "Test") || !strings.HasPrefix(got.NextAction, "Run") ||
			!utf8.ValidString(
				got.Gap,
			) || !utf8.ValidString(got.NextAction) || strings.Contains(got.Gap+got.NextAction, "-secret") ||
			got.EvidenceJSON != `[{"tool":"test","status":"failed"},{"tool":"edit","status":"ok"}]` {
			t.Fatalf("unexpected finding: %+v", got)
		}
	})
	for _, tc := range []struct{ name, reply, state string }{
		{
			"Should clear the finding after a successful correction",
			`{"state":"done","missing":"stale","next_action":"stale"}`,
			deliveryDone,
		},
		{"Should clear the finding after an invalid second verdict", `{"state":"unknown"}`, deliveryUnchecked},
		{"Should keep the earlier gap for an empty second reason", `{"state":"needs_you","missing":" "}`, "needs_you"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			h, s, db, _ := newDeliveryHarness(
				t,
				func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
					if calls.Add(1) == 1 {
						return backgroundmodel.Response{
							JSON: []byte(`{"state":"continue","missing":"No test","next_action":"Test"}`),
						}, nil
					}
					return backgroundmodel.Response{JSON: []byte(tc.reply)}, nil
				},
			)
			sendDeliveryRequest(t, h.manager, s.ID, "request", "Change the file")
			drainDelivery(t, h.manager)
			row, err := db.DeliveryCheck(t.Context(), s.ID, "request")
			if err != nil || row.State != tc.state || calls.Load() != 2 || row.PublishedAt == 0 {
				t.Fatalf("verdict=%+v calls=%d err=%v", row, calls.Load(), err)
			}
			if tc.state == "needs_you" {
				if row.Gap != "No test" || row.NextAction != "Test" {
					t.Fatalf("lost finding: %+v", row)
				}
			} else if row.Gap != "" || row.NextAction != "" || row.EvidenceJSON != "" {
				t.Fatalf("stale finding: %+v", row)
			}
		})
	}
	t.Run("Should recover an unpublished verdict without a second model call", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		h, s, db, reports := newDeliveryHarness(
			t,
			func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
				calls.Add(1)
				return backgroundmodel.Response{JSON: []byte(`{"state":"done"}`)}, nil
			},
		)
		checks := h.manager.deliveryChecks
		publish := checks.Publish
		var failed atomic.Bool
		checks.Publish = func(ctx context.Context, main store.DeliveryMain, id PromptRunIdentity, row store.DeliveryCheck) error {
			if !failed.Swap(true) {
				return errors.New("report unavailable")
			}
			return publish(ctx, main, id, row)
		}
		sendDeliveryRequest(t, h.manager, s.ID, "request", "Change the file")
		drainDelivery(t, h.manager)
		row, err := db.DeliveryCheck(t.Context(), s.ID, "request")
		if err != nil || row.State != "done" || row.PublishedAt != 0 || !failed.Load() {
			t.Fatalf("unpublished verdict=%+v error=%v", row, err)
		}
		for range 2 {
			h.manager.RecoverDeliveryChecks()
			drainDelivery(t, h.manager)
		}
		row, err = db.DeliveryCheck(t.Context(), s.ID, "request")
		if err != nil || row.PublishedAt == 0 || len(reports) != 1 || calls.Load() != 1 {
			t.Fatalf("verdict=%+v error=%v reports=%d calls=%d", row, err, len(reports), calls.Load())
		}
	})
	t.Run("Should preserve the original reply when the model fails", func(t *testing.T) {
		t.Parallel()
		h, s, _, reports := newDeliveryHarness(
			t,
			func(context.Context, backgroundmodel.Request) (backgroundmodel.Response, error) {
				return backgroundmodel.Response{}, errors.New("model unavailable")
			},
		)
		sendDeliveryRequest(t, h.manager, s.ID, "request", "Change the file")
		drainDelivery(t, h.manager)
		select {
		case row := <-reports:
			result, err := h.manager.TurnResult(t.Context(), s.ID, row.CheckedTurnID)
			if err != nil || row.State != "unchecked" || result.Text != "I updated the file." {
				t.Fatalf("check=%+v result=%+v err=%v", row, result, err)
			}
		default:
			t.Fatal("missing unchecked report")
		}
	})
	t.Run("Should admit the operator and discard a late correction", func(t *testing.T) {
		t.Parallel()
		start, release := make(chan struct{}, 1), make(chan struct{})
		h, s, db, reports := newDeliveryHarness(
			t,
			func(ctx context.Context, _ backgroundmodel.Request) (backgroundmodel.Response, error) {
				start <- struct{}{}
				select {
				case <-release:
					return backgroundmodel.Response{JSON: []byte(`{"state":"continue"}`)}, nil
				case <-ctx.Done():
					return backgroundmodel.Response{}, ctx.Err()
				}
			},
		)
		sendDeliveryRequest(t, h.manager, s.ID, "initial", "Change the file")
		select {
		case <-start:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("delivery check did not start")
		}
		sendDeliveryRequest(t, h.manager, s.ID, "later", "new question")
		close(release)
		drainDelivery(t, h.manager)
		row, err := db.DeliveryCheck(t.Context(), s.ID, "initial")
		if err != nil || row.State != "superseded" || row.CorrectionMessageID != "" || len(reports) != 0 {
			t.Fatalf("late result=%+v reports=%d err=%v", row, len(reports), err)
		}
	})
}

func TestMonthlyBudgetDeliveryIntegration(t *testing.T) {
	t.Run("Should retry a budget-held job check once after resume", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var calls atomic.Int32
		h, s, db, reports := newDeliveryHarness(
			t,
			func(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
				if req.OperatorTurn {
					t.Error("a job check inherited the operator exemption")
				}
				if calls.Add(1) == 1 {
					return backgroundmodel.Response{}, &store.DailyBudgetTurnBlockedError{}
				}
				return backgroundmodel.Response{JSON: []byte(`{"state":"done"}`)}, nil
			},
		)
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO automation_runs(id,job_id,profile_id,status)
 VALUES('run','job',?,'running')`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		h.manager.SetAutomationActAdmission(func(context.Context, string, string) error { return nil })
		entry, err := h.manager.EnqueueAutomationAct(ctx, s.ID, "run", "Change the file")
		if err != nil {
			t.Fatal(err)
		}
		waitForCondition(t, "budget-held delivery check", func() bool { return calls.Load() > 0 })
		drainDelivery(t, h.manager)
		row, err := db.DeliveryCheck(ctx, s.ID, "job:run")
		if err != nil || row.State != deliveryChecking || row.CheckedTurnID != entry.TurnID || row.PublishedAt != 0 ||
			len(reports) != 0 {
			t.Fatalf("held check=%+v reports=%d error=%v", row, len(reports), err)
		}
		for range 2 {
			h.manager.RecoverDeliveryChecks()
			drainDelivery(t, h.manager)
		}
		row, err = db.DeliveryCheck(ctx, s.ID, "job:run")
		if err != nil || row.State != deliveryDone || row.CheckedTurnID != entry.TurnID || row.PublishedAt == 0 ||
			calls.Load() != 2 ||
			len(reports) != 1 {
			t.Fatalf("retried check=%+v reports=%d calls=%d error=%v", row, len(reports), calls.Load(), err)
		}
	})
	t.Run("Should check the operator turn while autonomous work waits [IT-012]", func(t *testing.T) {
		t.Parallel()
		var checked atomic.Bool
		h, s, db, _ := newDeliveryHarness(
			t,
			func(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
				checked.Store(req.OperatorTurn)
				return backgroundmodel.Response{JSON: []byte(`{"state":"done"}`)}, nil
			},
		)
		ctx := t.Context()
		main, err := db.DeliveryMain(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Instances().
			SetMonthlyBudget(ctx, main.ProfileID, main.InstanceID, agentinstance.MonthlyBudgetLimits{Tokens: 1}); err != nil {
			t.Fatal(err)
		}
		now, tokens := time.Now(), int64(1)
		stats := store.TokenStatsUpdate{
			SessionID:   s.ID,
			TurnID:      "monthly-test",
			AgentName:   s.AgentName,
			TotalTokens: &tokens,
			CostStatus:  "unknown",
			CostSource:  "none",
			UpdatedAt:   now,
		}
		daily := store.TokenUsageDailyUpdate{
			ProfileID:   main.ProfileID,
			WorkspaceID: main.WorkspaceID,
			Day:         store.LocalDay(now),
			AgentName:   s.AgentName,
			TotalTokens: &tokens,
			CostStatus:  "unknown",
			CostSource:  "none",
			UpdatedAt:   now,
		}
		if accepted, err := db.RecordTokenUsageOnce(ctx, stats, daily); err != nil || !accepted {
			t.Fatalf("receipt=%v err=%v", accepted, err)
		}
		if allowed, _, err := db.AdmitDailyBudgetTurn(ctx, s.ID); err != nil || allowed {
			t.Fatalf("admission=%v err=%v", allowed, err)
		}
		sendDeliveryRequest(t, h.manager, s.ID, "operator-monthly", "Change the file")
		drainDelivery(t, h.manager)
		if !checked.Load() {
			t.Fatal("missing operator delivery check at monthly cap")
		}
	})
}

// UT-017. The reply must name the same path as the turn evidence.
func TestDeliveredFiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, reply, changes, want string }{
		{"Should confirm a named change", "I read README.md", `[{"path":"README.md","action":"modified"}]`, agentoutput.Proven},
		{"Should accept a created link", "[report](README.md)", `[{"path":"README.md","action":"created"}]`, agentoutput.Proven},
		{"Should reject a named unchanged file", "I created README.md", "[]", ""},
		{"Should reject a deleted file", "I created README.md", `[{"path":"README.md","action":"deleted"}]`, ""},
		{"Should reject an unnamed change", "Done", `[{"path":"README.md","action":"created"}]`, ""},
		{"Should reject a read without a checkpoint", "I read README.md", "", ""},
		{"Should reject a negated claim", "I never created README.md", "", ""},
		{"Should accept a claim without a checkpoint", "I created README.md", "", agentoutput.Declared},
		{"Should accept a Portuguese claim", "Salvei `README.md`.", "", agentoutput.Declared},
		{"Should reject a path outside the project", "I created ../README.md", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			parent, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(parent, "project")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			for _, dir := range []string{root, parent} {
				if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("content"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var checkpoint *store.SessionCheckpoint
			if tc.changes != "" {
				checkpoint = &store.SessionCheckpoint{ChangedFilesJSON: tc.changes}
			}
			files, err := deliveredFiles(t.Context(), root, tc.reply, checkpoint)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(files) != 0 {
					t.Fatal(files)
				}
				return
			}
			if len(files) != 1 || files[0].Proof != tc.want || files[0].Kind() != "report" || files[0].Digest == "" {
				t.Fatal(files)
			}
		})
	}
	t.Run("Should keep only proven files removed before the first scan", func(t *testing.T) {
		t.Parallel()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		const name = "report.md"
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
		checkpoint := &store.SessionCheckpoint{ChangedFilesJSON: `[{"path":"report.md","action":"created"}]`}
		const reply = "I saved report.md."
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		files, err := deliveredFiles(t.Context(), root, reply, checkpoint)
		if err != nil || len(files) != 1 || files[0].Path != name || files[0].Proof != agentoutput.Proven ||
			files[0].Digest != "" || files[0].Size != 0 {
			t.Fatalf("proven delivery = %+v, %v", files, err)
		}
		files, err = deliveredFiles(t.Context(), root, reply, nil)
		if err != nil || len(files) != 0 {
			t.Fatalf("declared delivery = %+v, %v", files, err)
		}
	})
	t.Run("Should keep at most twenty distinct files per turn", func(t *testing.T) {
		t.Parallel()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		var reply strings.Builder
		for i := range 21 {
			name := fmt.Sprintf("file%d.txt", i)
			if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&reply, "I saved %s.\nI saved %s.\n", name, name)
		}
		list, err := deliveredFiles(t.Context(), root, "I created file0.txt, file1.txt and file2.txt.", nil)
		if err != nil || len(list) != 3 {
			t.Fatal(list, err)
		}
		files, err := deliveredFiles(t.Context(), root, reply.String(), nil)
		if err != nil || len(files) != 20 || files[19].Path != "file19.txt" {
			t.Fatal(files, err)
		}
	})
}

// UT-017. A damaged answer must not prevent indexing of subsequent turns.
func TestDeliveryScanAfterUnreadableTurn(t *testing.T) {
	t.Parallel()
	t.Run("Should skip a malformed answer and advance to the next delivery", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(db), WithEventLedger(db))
		registerManagerInputQueueWorkspace(t, db, h)
		s := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, s)
		t.Cleanup(func() { reportSessionStop(t, h, s.ID) })
		if err := os.WriteFile(filepath.Join(h.workspace, "report.md"), []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		recordRawReplyEvent(t, h, s, "bad", "broken-answer", acp.EventTypeAgentMessage, "{")
		recordReplyEvent(t, h, s, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "bad"})
		recordReplyEvent(t, h, s, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, TurnID: "good", Text: "I saved report.md.",
		})
		recordReplyEvent(t, h, s, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "good"})
		if _, err := h.manager.TurnResult(ctx, s.ID, "bad"); err == nil {
			t.Fatal("expected an unreadable turn")
		}
		if err := h.manager.scanDeliverySession(ctx, db, agentoutput.Position{SessionID: s.ID}); err != nil {
			t.Fatal(err)
		}
		page, err := db.Instances().ListAgentDeliveries(ctx, agentoutput.Query{
			Agent: "coder", ProfileID: store.DefaultProfileID, WorkspaceIDs: []string{h.workspaceID},
		})
		if err != nil || page.Declared != 1 || len(page.Items) != 1 || page.Items[0].Ref != "report.md" ||
			len(page.Items[0].Sources) != 1 || page.Items[0].Sources[0].TurnID != "good" {
			t.Fatal(page, err)
		}
		events, err := h.manager.Events(ctx, s.ID, store.EventQuery{Type: acp.EventTypeDone, Forward: true, Limit: 2})
		if err != nil || len(events) != 2 {
			t.Fatal(events, err)
		}
		positions, err := db.DeliveryPositions(ctx, s.ID, "")
		if err != nil || len(positions) != 1 || positions[0].Sequence != events[1].Sequence {
			t.Fatal(positions, err)
		}
	})
	t.Run("Should read a turn again after its checkpoint read fails", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(db), WithEventLedger(db))
		registerManagerInputQueueWorkspace(t, db, h)
		s := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, s)
		t.Cleanup(func() {
			if _, live := h.manager.Get(s.ID); live {
				reportSessionStop(t, h, s.ID)
			}
		})
		if err := os.WriteFile(filepath.Join(h.workspace, "report.md"), []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(t, h, s, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, TurnID: "turn", Text: "I saved report.md.",
		})
		recordReplyEvent(t, h, s, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "turn"})
		if err := h.manager.Stop(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		unavailable := errors.New("checkpoint unavailable")
		open := h.manager.openQueryStore
		h.manager.openQueryStore = func(
			ctx context.Context, owner store.SessionDBOwner, path string,
		) (EventReadCloser, error) {
			reader, err := open(ctx, owner, path)
			if stored, ok := reader.(*sessiondb.ReadOnlySessionDB); ok && err == nil {
				return &failedCheckpointRead{stored, unavailable}, nil
			}
			return reader, err
		}
		pos := agentoutput.Position{SessionID: s.ID}
		if err := h.manager.scanDeliverySession(ctx, db, pos); !errors.Is(err, unavailable) {
			t.Fatalf("failed scan = %v, want %v", err, unavailable)
		}
		positions, err := db.DeliveryPositions(ctx, s.ID, "")
		if err != nil || len(positions) != 1 || positions[0].Sequence != 0 {
			t.Fatalf("cursor after the failed scan = %+v, %v", positions, err)
		}
		h.manager.openQueryStore = open
		if err := h.manager.scanDeliverySession(ctx, db, pos); err != nil {
			t.Fatal(err)
		}
		page, err := db.Instances().ListAgentDeliveries(ctx, agentoutput.Query{
			Agent: "coder", ProfileID: store.DefaultProfileID, WorkspaceIDs: []string{h.workspaceID},
		})
		if err != nil || len(page.Items) != 1 || page.Items[0].Ref != "report.md" {
			t.Fatalf("deliveries after the retry = %+v, %v", page, err)
		}
	})
}

type failedCheckpointRead struct {
	*sessiondb.ReadOnlySessionDB
	err error
}

func (r *failedCheckpointRead) CheckpointForTurn(context.Context, string) (store.SessionCheckpoint, bool, error) {
	return store.SessionCheckpoint{}, false, r.err
}
