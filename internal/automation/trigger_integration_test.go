//go:build integration

package automation

import (
	"bytes"
	"fmt"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"strings"
	"sync"

	"testing"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestTriggerEngineIntegrationSessionStoppedViaObserverBoundaryDispatchesOneRun(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)
	creator := newRecordingSessionCreator()
	dispatcher := newTestDispatcher(t, creator, db)
	engine := newTestTriggerEngine(t, dispatcher)

	triggerDef := testEventTrigger(AutomationScopeGlobal, "session-stopped-integration", "", "session.stopped")
	triggerDef.Filter = map[string]string{
		"data.agent_name": "researcher",
	}
	trigger, err := db.CreateTrigger(ctx, triggerDef)
	if err != nil {
		t.Fatalf("CreateTrigger() error = %v", err)
	}
	if err := engine.Register(TriggerRegistration{Trigger: trigger}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	engine.SessionObserver().OnSessionStopped(ctx, &session.Session{
		ID:        "sess-stop-source",
		Name:      "source-session",
		AgentName: "researcher",
		Type:      session.SessionTypeUser,
		State:     session.StateStopped,
		CreatedAt: time.Date(2026, 4, 11, 3, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 4, 11, 3, 5, 0, 0, time.UTC),
	})

	if got, want := len(creator.createCalls()), 1; got != want {
		t.Fatalf("len(Create calls) = %d, want %d", got, want)
	}
	if got, want := len(creator.promptCalls()), 1; got != want {
		t.Fatalf("len(Prompt calls) = %d, want %d", got, want)
	}
	promptCalls := creator.promptCalls()
	if got, want := promptCalls[0].message, "Handle sess-stop-source"; got != want {
		t.Fatalf("Prompt().message = %q, want %q", got, want)
	}

	runs, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: trigger.ProfileID},
		TriggerID: trigger.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if got, want := len(runs), 1; got != want {
		t.Fatalf("len(runs) = %d, want %d", got, want)
	}
	if got, want := runs[0].Status, RunCompleted; got != want {
		t.Fatalf("runs[0].Status = %q, want %q", got, want)
	}
}

func TestTriggerEngineIntegrationExtensionEventDispatchesOneRun(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)
	creator := newRecordingSessionCreator()
	dispatcher := newTestDispatcher(t, creator, db)
	engine := newTestTriggerEngine(t, dispatcher)

	triggerDef := testEventTrigger(AutomationScopeGlobal, "extension-event", "", "ext.test.completed")
	triggerDef.Prompt = `Digest {{ .Data.summary }}`
	trigger, err := db.CreateTrigger(ctx, triggerDef)
	if err != nil {
		t.Fatalf("CreateTrigger() error = %v", err)
	}
	if err := engine.Register(TriggerRegistration{Trigger: trigger}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	if _, err := engine.Fire(ctx, ActivationEnvelope{
		Kind: "ext.test.completed", Scope: AutomationScopeGlobal, Source: ActivationSourceObserver,
		Data: map[string]any{
			"summary": "fresh context",
		},
	}); err != nil {
		t.Fatalf("Fire(extension) error = %v", err)
	}

	if got, want := len(creator.createCalls()), 1; got != want {
		t.Fatalf("len(Create calls) = %d, want %d", got, want)
	}
	promptCalls := creator.promptCalls()
	if got, want := len(promptCalls), 1; got != want {
		t.Fatalf("len(Prompt calls) = %d, want %d", got, want)
	}
	if got, want := promptCalls[0].message, "Digest fresh context"; got != want {
		t.Fatalf("Prompt().message = %q, want %q", got, want)
	}

	runs, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: trigger.ProfileID},
		TriggerID: trigger.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if got, want := len(runs), 1; got != want {
		t.Fatalf("len(runs) = %d, want %d", got, want)
	}
	if got, want := runs[0].Status, RunCompleted; got != want {
		t.Fatalf("runs[0].Status = %q, want %q", got, want)
	}
}

func TestTriggerEngineIntegrationWebhookDispatchesExactlyOnce(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)
	creator := newRecordingSessionCreator()
	now := time.Date(2026, 4, 11, 4, 30, 0, 0, time.UTC)
	dispatcher := newTestDispatcher(t, creator, db, WithDispatcherNow(func() time.Time { return now }))
	engine := newTestTriggerEngine(t, dispatcher, WithTriggerEngineNow(func() time.Time { return now }))

	triggerDef := testWebhookTrigger(AutomationScopeGlobal, "webhook-dispatch", "")
	trigger, err := db.CreateTrigger(ctx, triggerDef)
	if err != nil {
		t.Fatalf("CreateTrigger() error = %v", err)
	}
	if err := engine.Register(TriggerRegistration{Trigger: trigger}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	payload := []byte(`{"payload":"deploy"}`)
	signature, err := SignWebhookPayload(testWebhookSecretValue(trigger.WebhookSecretRef), now, payload)
	if err != nil {
		t.Fatalf("SignWebhookPayload() error = %v", err)
	}

	result, err := engine.HandleWebhook(ctx, WebhookRequest{
		Scope:      AutomationScopeGlobal,
		Endpoint:   "deploy-review--" + trigger.WebhookID,
		DeliveryID: "delivery-1",
		Timestamp:  now,
		Signature:  signature,
		Payload:    payload,
		Data: map[string]any{
			"payload": "deploy",
		},
	})
	if err != nil {
		t.Fatalf("HandleWebhook() error = %v", err)
	}
	if got, want := result.Matched, 1; got != want {
		t.Fatalf("result.Matched = %d, want %d", got, want)
	}
	if got, want := len(result.Runs), 1; got != want {
		t.Fatalf("len(result.Runs) = %d, want %d", got, want)
	}
	if got, want := len(creator.createCalls()), 1; got != want {
		t.Fatalf("len(Create calls) = %d, want %d", got, want)
	}
	promptCalls := creator.promptCalls()
	if got, want := len(promptCalls), 1; got != want {
		t.Fatalf("len(Prompt calls) = %d, want %d", got, want)
	}
	if got, want := promptCalls[0].message, "Review payload deploy"; got != want {
		t.Fatalf("Prompt().message = %q, want %q", got, want)
	}

	runs, err := db.ListRuns(ctx, RunQuery{
		ReadScope: store.ReadScope{ProfileID: trigger.ProfileID},
		TriggerID: trigger.ID,
	})
	if err != nil {
		t.Fatalf("ListRuns() error = %v", err)
	}
	if got, want := len(runs), 1; got != want {
		t.Fatalf("len(runs) = %d, want %d", got, want)
	}
	if got, want := runs[0].Status, RunCompleted; got != want {
		t.Fatalf("runs[0].Status = %q, want %q", got, want)
	}
}

// IT-011. Two operator requests share the reservation and decode only the original body.
func TestDiscardedWebhookReplay(t *testing.T) {
	t.Parallel()
	for _, size := range []int{600 << 10, 1 << 20} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx := testutil.Context(t)
			db := openAutomationIntegrationDB(t, ctx)
			creator := newRecordingSessionCreator()
			dispatcher := newTestDispatcher(t, creator, db, WithDispatcherNow(time.Now))
			engine := newTestTriggerEngine(t, dispatcher, WithTriggerEngineWebhookDeliveryStore(db))
			def := testWebhookTrigger(AutomationScopeGlobal, "discard", "")
			def.Prompt = "Process {{ .Data.title }}"
			def.FilterRules = []FilterRule{{Field: "title", Op: "equals", Value: []string{"accept"}}}
			trigger, err := db.CreateTrigger(ctx, def)
			if err != nil {
				t.Fatal(err)
			}
			if err := engine.Register(TriggerRegistration{Trigger: trigger}); err != nil {
				t.Fatal(err)
			}
			const prefix = `{"title":"original","padding":"`
			body := []byte(prefix + strings.Repeat(" ", size-len(prefix)-2) + `"}`)
			at := time.Now().UTC().Truncate(time.Second)
			signature, err := SignWebhookPayload(testWebhookSecretValue(trigger.WebhookSecretRef), at, body)
			if err != nil {
				t.Fatal(err)
			}
			req := WebhookRequest{Scope: trigger.Scope, Endpoint: "deploy-review--" + trigger.WebhookID, DeliveryID: "first",
				Timestamp: at, Signature: signature, Payload: body, Data: DecodeWebhookPayloadData(body)}
			for range 2 {
				result, err := engine.HandleWebhook(ctx, req)
				if err != nil || result.Matched != 0 {
					t.Fatalf("filtered: %+v %v", result, err)
				}
			}
			m := &Manager{store: db, dispatcher: dispatcher, now: time.Now, logger: dispatcher.logger, running: true,
				runtimeCtx: ctx, ownedRuns: &sync.WaitGroup{}}
			events, err := m.ListDiscardedEvents(ctx, "", trigger.ID)
			if err != nil || len(events) != 1 {
				t.Fatalf("discards: %+v %v", events, err)
			}
			event, err := m.GetDiscardedEvent(ctx, events[0].ID)
			if err != nil || !bytes.Equal(event.Payload, body) {
				t.Fatalf("saved body: %d %v", len(event.Payload), err)
			}
			req.Data["title"] = "replacement"
			verifyReplayOnce(t, m, event.ID)
			if calls := creator.promptCalls(); len(calls) != 1 || calls[0].message != "Process original" {
				t.Fatalf("prompts: %+v", calls)
			}
		})
	}
}

func verifyReplayOnce(t *testing.T, m *Manager, id string) {
	t.Helper()
	ctx := testutil.Context(t)
	agent := workspaceaccess.WithOrigin(ctx, workspaceaccess.Origin{Kind: workspaceaccess.ActorAgentSession})
	if _, err := m.ReplayDiscardedEvent(agent, id); err == nil {
		t.Fatal("agent replay succeeded")
	}
	human := workspaceaccess.WithOrigin(ctx, workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman})
	var group sync.WaitGroup
	var runs [2]Run
	for i := range runs {
		group.Go(func() {
			run, err := m.ReplayDiscardedEvent(human, id)
			if err != nil {
				t.Error(err)
			}
			runs[i] = run
		})
	}
	group.Wait()
	m.ownedRuns.Wait()
	if runs[0].ID == "" || runs[0].ID != runs[1].ID || runs[0].FireID != "replay:"+id {
		t.Fatalf("replays: %+v", runs)
	}
}

// IT-011. A manual replay does not change a scheduled job's source position.
func TestDiscardedJobReplay(t *testing.T) {
	t.Parallel()
	for _, act := range []bool{false, true} {
		t.Run(fmt.Sprint(act), func(t *testing.T) {
			ctx := testutil.Context(t)
			db := openAutomationIntegrationDB(t, ctx)
			job := testJob(AutomationScopeGlobal, "discard-job", "")
			job.Precheck = &Precheck{Kind: "http", Filter: []FilterRule{{Field: "title", Op: "equals", Value: []string{"accept"}}}}
			if act {
				job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
				job.DeliveryMode, job.AuthoredBy, job.AuthorWordsJSON = DeliveryModeAct, "operator", "[]"
			}
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			creator := newRecordingSessionCreator()
			dispatcher := newTestDispatcher(t, creator, db, WithDispatcherNow(time.Now))
			m := &Manager{store: db, dispatcher: dispatcher, now: time.Now, logger: dispatcher.logger, running: true,
				runtimeCtx: ctx, ownedRuns: &sync.WaitGroup{}}
			runtime := &actTestRuntime{db: db}
			m.BindActRuntime(runtime)
			for i := range 51 {
				event, err := discardItem(jobOwner(&job), fmt.Sprint(i), source.Item{Title: "original", Key: "saved"}, 0, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				if err := db.SaveDiscard(ctx, event); err != nil {
					t.Fatal(err)
				}
			}
			events, err := m.ListDiscardedEvents(ctx, job.ID, "")
			if err != nil || len(events) != 50 {
				t.Fatalf("count: %d %v", len(events), err)
			}
			verifyReplayOnce(t, m, events[0].ID)
			if act {
				if runtime.deliveries != 1 {
					t.Fatalf("deliveries: %d", runtime.deliveries)
				}
			} else if got := creator.promptCalls(); len(got) != 1 || !strings.Contains(got[0].message, "original") {
				t.Fatalf("prompts: %+v", got)
			}
			position, err := db.AutomationPosition(ctx, "job", job.ID)
			if err != nil || position.Generation != 0 {
				t.Fatalf("position: %+v %v", position, err)
			}
		})
	}
}
