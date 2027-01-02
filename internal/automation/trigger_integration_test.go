//go:build integration

package automation

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/workspaceaccess"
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
			req := WebhookRequest{
				Scope:      trigger.Scope,
				Endpoint:   "deploy-review--" + trigger.WebhookID,
				DeliveryID: "first",
				Timestamp:  at,
				Signature:  signature,
				Payload:    body,
				Data:       DecodeWebhookPayloadData(body),
			}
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
			job.Precheck = &Precheck{
				Kind:   "http",
				Filter: []FilterRule{{Field: "title", Op: "equals", Value: []string{"accept"}}},
			}
			if act {
				job.TargetKind, job.TargetInstanceScope = TargetKindAgentInstance, "global"
				job.DeliveryMode, job.AuthoredBy = DeliveryModeAct, "operator"
				job.SetAuthorEvidence("", "[]")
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
				event, err := discardItem(
					jobOwner(&job),
					fmt.Sprint(i),
					source.Item{Title: "original", Key: "saved"},
					0,
					time.Now(),
				)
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

type templateSink struct {
	fail      string
	delivered []string
}

func (s *templateSink) Deliver(
	_ context.Context,
	_ InstanceTarget,
	event InstanceEvent,
) (InstanceEventDelivery, error) {
	if s.fail != "" && strings.Contains(event.Summary, s.fail) {
		return InstanceEventDelivery{}, errors.New("instance_moving")
	}
	s.delivered = append(s.delivered, event.Summary)
	return InstanceEventDelivery{InstanceID: "instance", EventID: "event-" + event.RunID}, nil
}

// IT-011. The source drops the second issue during a restart. Its saved reading remains available.
func TestTemplatePendingItems(t *testing.T) {
	t.Parallel()
	for _, moving := range []string{"first", "second"} {
		t.Run(moving, func(t *testing.T) {
			ctx := testutil.Context(t)
			db := openAutomationIntegrationDB(t, ctx)
			now := time.Now().UTC()
			def := testEventTrigger(AutomationScopeGlobal, "issues", "", "source.changed")
			def.TargetKind, def.TargetInstanceScope = TargetKindAgentInstance, "global"
			def.Prompt, def.TemplateID, def.TemplateConfig = "{{ .Data.title }}", issueOpenedTemplate, []byte(
				`{"repo":"org/repo"}`,
			)
			def.FilterRules = []FilterRule{{Field: "title", Op: "not_equals", Value: []string{"ignore"}}}
			def, err := db.CreateTrigger(ctx, def)
			if err != nil {
				t.Fatal(err)
			}
			reads := 0
			checks := &SourceChecks{
				Store:    db,
				Settings: config.DefaultAutomationPrechecks,
				Now:      func() time.Time { return now },
				Slots: make(
					chan struct{},
					1,
				),
				Read: func(_ context.Context, o PrecheckOwner, _ jsontext.Value, _ bool) (source.Result, error) {
					reads++
					if o.Precheck.Kind != "github/issues" {
						return source.Result{}, errors.New("wrong reader")
					}
					switch reads {
					case 1:
						return source.Result{State: []byte("1")}, nil
					case 2:
						return source.Result{
							State: []byte("2"),
							Items: []source.Item{
								{Key: "0", Title: "ignore"},
								{Key: "1", Title: "first"},
								{Key: "2", Title: "second"},
							},
						}, nil
					default:
						return source.Result{}, source.Failure("source_kind_unavailable", "extension removed")
					}
				},
			}
			sink := &templateSink{fail: moving}
			poll := func() error {
				d := newTestDispatcher(
					t,
					newRecordingSessionCreator(),
					db,
					WithDispatcherNow(checks.Now),
					WithPrechecker(checks),
					WithDispatcherInstanceEvents(sink),
				)
				e := newTestTriggerEngine(
					t,
					d,
					WithTriggerEngineWebhookDeliveryStore(db),
					WithTriggerEngineNow(checks.Now),
				)
				reg := TriggerRegistration{Trigger: def}
				if err := e.Register(reg); err != nil {
					return err
				}
				m := &Manager{
					store:      db,
					dispatcher: d,
					now:        checks.Now,
					logger:     d.logger,
					running:    true,
					triggers:   e,
					runtimeCtx: ctx,
					ownedRuns:  &sync.WaitGroup{},
				}
				defer m.ownedRuns.Wait()
				return m.pollTemplate(ctx, e, &reg)
			}
			if err := poll(); err != nil || len(sink.delivered) != 0 {
				t.Fatalf("baseline: %v", err)
			}
			now = now.Add(5 * time.Minute)
			if err := poll(); err == nil {
				t.Fatal("moving target completed the reading")
			}
			// Each poll builds a new dispatcher. A restart must not reset the retry window.
			delivered := len(sink.delivered)
			now = now.Add(10 * time.Second)
			if err := poll(); err != nil || len(sink.delivered) != delivered || reads != 2 {
				t.Fatalf("early retry: reads=%d events=%v err=%v", reads, sink.delivered, err)
			}
			now = now.Add(5*time.Minute - 10*time.Second)
			if err := poll(); err == nil {
				t.Fatal("the pending item did not retry at its deadline")
			}
			sink.fail = ""
			now = now.Add(5*time.Minute - time.Millisecond)
			if err := poll(); err != nil || len(sink.delivered) != delivered || reads != 2 {
				t.Fatalf("second retry was early: reads=%d events=%v err=%v", reads, sink.delivered, err)
			}
			now = now.Add(time.Millisecond)
			if err := poll(); err != nil || reads != 2 || len(sink.delivered) != 2 ||
				!strings.Contains(sink.delivered[1], "second") {
				t.Fatalf("resume: reads=%d events=%+v err=%v", reads, sink.delivered, err)
			}
			events, err := db.ListDiscards(ctx, "", def.ID)
			if err != nil || len(events) != 1 {
				t.Fatalf("discarded: %+v %v", events, err)
			}
			now = now.Add(5 * time.Minute)
			if err := poll(); err != nil {
				t.Fatal(err)
			}
			disabled, err := db.GetTrigger(ctx, def.ID)
			if err != nil || disabled.Enabled {
				t.Fatalf("removed extension: %+v %v", disabled, err)
			}
		})
	}
}

// IT-011. Each trigger owns its own file position even when paths overlap.
func TestFileTemplateDelivery(t *testing.T) {
	t.Parallel()
	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)
	root := t.TempDir()
	now := time.Now().UTC()
	checks := &SourceChecks{
		Store:    db,
		Now:      func() time.Time { return now },
		Slots:    make(chan struct{}, 1),
		Settings: config.DefaultAutomationPrechecks,
		Read: func(ctx context.Context, owner PrecheckOwner, state jsontext.Value, _ bool) (source.Result, error) {
			reader := source.PrecheckReader{}
			return reader.Read(
				ctx,
				source.Request{
					Version:   1,
					SourceID:  owner.ID,
					Kind:      owner.Precheck.Kind,
					Params:    owner.Precheck.With,
					State:     state,
					Workspace: source.WorkspaceRef{ID: owner.WorkspaceID, RootDir: root},
					Limits: source.Limits{
						MaxItems:        20,
						MaxStateBytes:   65536,
						MaxSummaryBytes: 1024,
						MaxOutputBytes:  65536,
					},
				},
			)
		},
	}
	sink := &templateSink{}
	d := newTestDispatcher(
		t,
		newRecordingSessionCreator(),
		db,
		WithPrechecker(checks),
		WithDispatcherNow(checks.Now),
		WithDispatcherInstanceEvents(sink),
	)
	e := newTestTriggerEngine(t, d, WithTriggerEngineWebhookDeliveryStore(db), WithTriggerEngineNow(checks.Now))
	m := &Manager{
		store:      db,
		dispatcher: d,
		now:        checks.Now,
		logger:     d.logger,
		running:    true,
		triggers:   e,
		runtimeCtx: ctx,
		ownedRuns:  &sync.WaitGroup{},
	}
	defer m.ownedRuns.Wait()
	var registrations []TriggerRegistration
	for i, path := range []string{"a.md", "a.md", "b.md"} {
		trigger := testEventTrigger(AutomationScopeWorkspace, fmt.Sprintf("files%d", i), "ws_files", "source.changed")
		trigger.TargetKind, trigger.TargetInstanceScope = TargetKindAgentInstance, trigger.WorkspaceID
		trigger.Prompt, trigger.TemplateID, trigger.TemplateConfig = "{{ .Data.path }}", fileChangedTemplate, []byte(
			`{"path":"`+path+`"}`,
		)
		trigger.FilterRules = []FilterRule{{Field: "change", Op: "not_equals", Value: []string{"deleted"}}}
		reg := TriggerRegistration{Trigger: trigger}
		if err := e.Register(reg); err != nil {
			t.Fatal(err)
		}
		registrations = append(registrations, reg)
	}
	poll := func(expected int) {
		t.Helper()
		now = now.Add(time.Minute)
		for i := range registrations {
			if err := m.pollTemplate(ctx, e, &registrations[i]); err != nil {
				t.Fatal(err)
			}
		}
		if len(sink.delivered) != expected {
			t.Fatalf("deliveries=%+v want=%d", sink.delivered, expected)
		}
	}
	poll(0)
	for i, content := range []string{"A", "B", "A"} {
		if err := os.WriteFile(filepath.Join(root, "a.md"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		poll(2 * (i + 1))
	}
	if err := os.Remove(filepath.Join(root, "a.md")); err != nil {
		t.Fatal(err)
	}
	poll(6)
	for i := range registrations {
		rows, err := db.ListDiscards(ctx, "", registrations[i].Trigger.ID)
		if err != nil || (len(rows) == 1) != (i < 2) {
			t.Fatalf("owner %d: %+v %v", i, rows, err)
		}
	}
}

type failingDiscardStore struct {
	WebhookDeliveryStore
	discardStore
	owner string
}

func (s *failingDiscardStore) SaveDiscard(_ context.Context, event DiscardedEvent) error {
	s.owner = event.TriggerID
	return errors.New("discard unavailable")
}

// IT-011. An observer must still dispatch other matches when history is unavailable.
func TestDiscardFailureDoesNotBlockMatchingTrigger(t *testing.T) {
	t.Parallel()
	ctx := testutil.Context(t)
	db := openAutomationIntegrationDB(t, ctx)
	history := &failingDiscardStore{WebhookDeliveryStore: db, discardStore: db}
	creator := newRecordingSessionCreator()
	engine := newTestTriggerEngine(t, newTestDispatcher(t, creator, db), WithTriggerEngineWebhookDeliveryStore(history))
	var ids []string
	for _, name := range []string{"a", "b"} {
		def := testEventTrigger(AutomationScopeGlobal, name, "", "ext.test.completed")
		def.Prompt = "Handle {{ .Data.title }}"
		def.FilterRules = []FilterRule{{Field: "title", Op: "equals", Value: []string{name}}}
		trigger, err := db.CreateTrigger(ctx, def)
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Register(TriggerRegistration{Trigger: trigger}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, trigger.ID)
	}
	result, err := engine.Fire(ctx, ActivationEnvelope{
		Kind: "ext.test.completed", Scope: AutomationScopeGlobal, Source: ActivationSourceObserver,
		Data: map[string]any{"title": "b"},
	})
	if err != nil || history.owner != ids[0] || len(result.Runs) != 1 || result.Runs[0].TriggerID != ids[1] ||
		len(creator.createCalls()) != 1 {
		t.Fatalf("discard=%q result=%+v error=%v", history.owner, result, err)
	}
}
