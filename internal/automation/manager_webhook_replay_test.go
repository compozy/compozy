package automation

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestManagerContractWebhookReplay(t *testing.T) {
	t.Run("Should reject replayed webhook deliveries after trigger engine restart", func(t *testing.T) {
		// not parallel: t.Setenv updates process-wide webhook secret lookup state.
		h := newManagerHarness(t)
		t.Setenv("COMPOZY_TEST_WEBHOOK_SECRET", "super-secret")
		current := time.Date(2026, 4, 12, 11, 0, 0, 0, time.UTC)
		cfg := compozyconfig.AutomationConfig{
			Enabled:           true,
			Timezone:          DefaultTimezone,
			MaxConcurrentJobs: DefaultMaxConcurrentJobs,
			DefaultFireLimit:  DefaultFireLimitConfig(),
			Triggers: []compozyconfig.AutomationTrigger{
				func() compozyconfig.AutomationTrigger {
					trigger := managerConfigTrigger(
						AutomationScopeWorkspace,
						"webhook-replay-restart",
						h.workspaceRoot,
						"webhook",
					)
					trigger.EndpointSlug = "deploy-review"
					trigger.WebhookSecretRef = "env:COMPOZY_TEST_WEBHOOK_SECRET"
					trigger.Prompt = `Review payload {{ index .Data "payload" }}`
					trigger.Filter = map[string]string{"data.payload": "deploy"}
					return trigger
				}(),
			},
		}
		firstManager := h.newManager(
			t,
			cfg,
			WithTriggerEngineOptions(
				WithTriggerEngineNow(func() time.Time { return current }),
				WithTriggerEngineWebhookFreshnessWindow(5*time.Minute),
			),
			WithDispatcherOptions(WithDispatcherNow(func() time.Time { return current })),
		)
		if err := firstManager.Start(h.ctx); err != nil {
			t.Fatalf("first manager Start() error = %v", err)
		}

		trigger, err := firstManager.resolveConfigTrigger(h.ctx, cfg.Triggers[0])
		if err != nil {
			t.Fatalf("first manager resolveConfigTrigger() error = %v", err)
		}
		endpoint, err := FormatWebhookEndpoint(trigger.EndpointSlug, trigger.WebhookID)
		if err != nil {
			t.Fatalf("FormatWebhookEndpoint() error = %v", err)
		}
		payload := []byte(`{"payload":"deploy"}`)
		signature, err := SignWebhookPayload("super-secret", current, payload)
		if err != nil {
			t.Fatalf("SignWebhookPayload() error = %v", err)
		}

		firstResult, err := firstManager.HandleWebhook(h.ctx, WebhookRequest{
			Scope:       AutomationScopeWorkspace,
			WorkspaceID: h.workspace.ID,
			Endpoint:    endpoint,
			DeliveryID:  "delivery-restart-replay",
			Timestamp:   current,
			Signature:   signature,
			Payload:     payload,
			Data: map[string]any{
				"payload": "deploy",
			},
		})
		if err != nil {
			t.Fatalf("first manager HandleWebhook() error = %v", err)
		}
		if got, want := firstResult.Matched, 1; got != want {
			t.Fatalf("first result Matched = %d, want %d", got, want)
		}
		joinOwnedRuns(t, firstManager)
		if err := firstManager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("first manager Shutdown() error = %v", err)
		}

		runs, err := firstManager.ListRuns(
			h.ctx,
			RunQuery{ReadScope: store.ReadScope{ProfileID: trigger.ProfileID}, TriggerID: trigger.ID},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) != 1 || runs[0].WorkspaceID == nil || *runs[0].WorkspaceID != trigger.WorkspaceID ||
			runs[0].Attribution != "recorded" {
			t.Fatalf("webhook attribution = %#v", runs)
		}

		secondManager := h.newManager(
			t,
			cfg,
			WithTriggerEngineOptions(
				WithTriggerEngineNow(func() time.Time { return current }),
				WithTriggerEngineWebhookFreshnessWindow(5*time.Minute),
			),
			WithDispatcherOptions(WithDispatcherNow(func() time.Time { return current })),
		)
		if err := secondManager.Start(h.ctx); err != nil {
			t.Fatalf("second manager Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := secondManager.Shutdown(testutil.Context(t)); err != nil {
				t.Fatalf("second manager Shutdown() error = %v", err)
			}
		})

		secondResult, err := secondManager.HandleWebhook(h.ctx, WebhookRequest{
			Scope:       AutomationScopeWorkspace,
			WorkspaceID: h.workspace.ID,
			Endpoint:    endpoint,
			DeliveryID:  "delivery-restart-replay",
			Timestamp:   current,
			Signature:   signature,
			Payload:     payload,
			Data: map[string]any{
				"payload": "deploy",
			},
		})
		if !errors.Is(err, ErrWebhookReplayDetected) {
			t.Fatalf("second manager HandleWebhook() error = %v, want ErrWebhookReplayDetected", err)
		}
		if got := secondResult.Matched; got != 0 {
			t.Fatalf("second result Matched = %d, want 0", got)
		}
		if got, want := h.sessions.promptCount(), 1; got != want {
			t.Fatalf("Prompt() call count = %d, want %d", got, want)
		}
	})

	t.Run("Should accept redelivery when drain closes during the first claim", func(t *testing.T) {
		h := newManagerHarness(t)
		var gate admission.Gate
		manager, request := newManagerWebhookFixture(
			t, h, fixedWebhookClock, DefaultRetryConfig(), WithDispatcherWorkAdmission(&gate),
		)
		admissionChecks := 0
		request.Admit = func(context.Context, Trigger) error {
			admissionChecks++
			if admissionChecks == 2 {
				// The first commit fence runs while SQLite is claiming the delivery.
				gate.Drain()
				if !gate.HasInFlight() {
					return errors.New("webhook claim was not tracked when admission closed")
				}
			}
			return nil
		}
		rejected, err := manager.HandleWebhook(h.ctx, request)
		if !errors.Is(err, admission.ErrDraining) || len(rejected.Runs) != 0 || gate.HasInFlight() {
			t.Fatalf("delivery during drain = %#v, %v, want rejection and a settled claim", rejected, err)
		}
		if !gate.Undrain() {
			t.Fatal("admission did not close during the delivery claim")
		}
		request.Admit = nil
		accepted, err := manager.HandleWebhook(h.ctx, request)
		if err != nil || len(accepted.Runs) != 1 {
			t.Fatalf("redelivery after undrain = %#v, %v, want one accepted run", accepted, err)
		}
		joinOwnedRuns(t, manager)
		if runs := listManagerRuns(t, h, manager); len(runs) != 1 || runs[0].ID != accepted.Runs[0].ID ||
			runs[0].Status != RunCompleted {
			t.Fatalf("runs after redelivery = %#v, want one completed run", runs)
		}
	})

	t.Run("Should let drain settle while a webhook waits to retry", func(t *testing.T) {
		h := newManagerHarness(t)
		h.sessions = newManagerSessionStub(
			sessionAttemptPlan{events: []acp.AgentEvent{{Error: "first attempt failed"}}},
		)
		var gate admission.Gate
		retryCounted := false
		manager, request := newManagerWebhookFixture(t, h, fixedWebhookClock, DefaultBackoffRetryConfig(),
			WithDispatcherWorkAdmission(&gate),
			WithDispatcherSleep(func(context.Context, time.Duration) error {
				gate.Drain()
				retryCounted = gate.HasInFlight()
				return nil
			}),
		)
		result, err := manager.HandleWebhook(h.ctx, request)
		if err != nil || len(result.Runs) != 1 {
			t.Fatalf("delivery before drain = %#v, %v, want one accepted run", result, err)
		}
		joinOwnedRuns(t, manager)
		if retryCounted {
			t.Fatal("webhook retry was counted as active work")
		}
		if runs := listManagerRuns(t, h, manager); len(runs) != 1 || runs[0].ID != result.Runs[0].ID ||
			runs[0].Status != RunFailed || runs[0].Attempt != 1 {
			t.Fatalf("runs after drain during retry = %#v, want one failed attempt", runs)
		}
		if !gate.Undrain() {
			t.Fatal("admission did not close during retry")
		}
		if _, err := manager.HandleWebhook(h.ctx, request); !errors.Is(err, ErrWebhookReplayDetected) {
			t.Fatalf("redelivery after an admitted attempt error = %v, want ErrWebhookReplayDetected", err)
		}
		if got := h.sessions.promptCount(); got != 1 {
			t.Fatalf("Prompt() call count = %d, want 1", got)
		}
	})
}

func TestManagerWebhookDeliveryIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should keep earlier runs when a sender uses one delivery id again", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		current := fixedWebhookClock()
		manager, request := newManagerWebhookFixture(
			t, h, func() time.Time { return current }, DefaultRetryConfig(),
		)
		identities := make(map[string]struct{})
		const deliveries = 5
		for index := range deliveries {
			result, err := manager.HandleWebhook(h.ctx, request)
			if err != nil || len(result.Runs) != 1 {
				t.Fatalf("delivery %d = %#v, %v, want one accepted run", index, result, err)
			}
			identities[result.Runs[0].ID] = struct{}{}
			joinOwnedRuns(t, manager)
			current = current.Add(DefaultWebhookFreshnessWindow + time.Second)
			signManagerWebhook(t, &request, current)
		}

		runs := listManagerRuns(t, h, manager)
		if len(runs) != deliveries || len(identities) != deliveries {
			t.Fatalf("stored runs = %d with %d identities, want %d", len(runs), len(identities), deliveries)
		}
		for _, run := range runs {
			if _, accepted := identities[run.ID]; !accepted || run.Status != RunCompleted {
				t.Fatalf("stored run = %#v, want a completed run of this sender", run)
			}
		}
	})

	t.Run("Should refuse a delivery id while its earlier run is active", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		started, release := make(chan struct{}, 1), make(chan struct{})
		h.sessions = newManagerSessionStub(sessionAttemptPlan{promptStarted: started, promptRelease: release})
		current := fixedWebhookClock()
		manager, request := newManagerWebhookFixture(
			t, h, func() time.Time { return current }, DefaultRetryConfig(),
		)
		first, err := manager.HandleWebhook(h.ctx, request)
		if err != nil || len(first.Runs) != 1 {
			t.Fatalf("first delivery = %#v, %v, want one accepted run", first, err)
		}
		waitForAutomationSignal(t, started, "the agent turn")

		current = current.Add(DefaultWebhookFreshnessWindow + time.Second)
		signManagerWebhook(t, &request, current)
		if _, err := manager.HandleWebhook(h.ctx, request); !errors.Is(err, ErrWebhookReplayDetected) {
			t.Fatalf("delivery during the active run error = %v, want ErrWebhookReplayDetected", err)
		}
		close(release)
		joinOwnedRuns(t, manager)
		if runs := listManagerRuns(t, h, manager); len(runs) != 1 || runs[0].ID != first.Runs[0].ID ||
			runs[0].Status != RunCompleted {
			t.Fatalf("runs = %#v, want the first run completed", runs)
		}
	})

	t.Run("Should accept identical bodies in one second only for separately signed delivery IDs", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		manager, request := newManagerWebhookFixture(t, h, fixedWebhookClock, DefaultRetryConfig())
		sign := func() {
			t.Helper()
			signature, err := SignWebhookDelivery(
				"webhook-secret",
				request.Timestamp,
				request.DeliveryID,
				request.Payload,
			)
			if err != nil {
				t.Fatal(err)
			}
			request.Signature = signature
		}
		sign()
		first, err := manager.HandleWebhook(h.ctx, request)
		if err != nil || len(first.Runs) != 1 {
			t.Fatalf("first delivery = %+v, error = %v", first, err)
		}
		joinOwnedRuns(t, manager)
		request.DeliveryID = "another.delivery"
		if _, err := manager.HandleWebhook(h.ctx, request); !errors.Is(err, ErrWebhookSignatureInvalid) {
			t.Fatalf("changed ID error = %v, want ErrWebhookSignatureInvalid", err)
		}
		sign()
		second, err := manager.HandleWebhook(h.ctx, request)
		if err != nil || len(second.Runs) != 1 || second.Runs[0].ID == first.Runs[0].ID {
			t.Fatalf("second delivery = %+v, error = %v", second, err)
		}
		joinOwnedRuns(t, manager)
		if _, err := manager.HandleWebhook(h.ctx, request); !errors.Is(err, ErrWebhookReplayDetected) {
			t.Fatalf("duplicate error = %v, want ErrWebhookReplayDetected", err)
		}
		if got := h.sessions.promptCount(); got != 2 {
			t.Fatalf("prompt count = %d, want 2", got)
		}
	})

	t.Run("Should refuse a captured message with a new delivery id", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		manager, request := newManagerWebhookFixture(t, h, fixedWebhookClock, DefaultRetryConfig())
		if _, err := manager.HandleWebhook(h.ctx, request); err != nil {
			t.Fatalf("first delivery error = %v", err)
		}
		joinOwnedRuns(t, manager)
		request.DeliveryID = "delivery-forged"
		request.Signature = webhookSignaturePrefix + strings.ToUpper(
			strings.TrimPrefix(request.Signature, webhookSignaturePrefix),
		)
		if _, err := manager.HandleWebhook(h.ctx, request); !errors.Is(err, ErrWebhookReplayDetected) {
			t.Fatalf("captured message error = %v, want ErrWebhookReplayDetected", err)
		}
		if got := h.sessions.promptCount(); got != 1 {
			t.Fatalf("Prompt() call count = %d, want 1", got)
		}
	})
}

func TestManagerWebhookSenderDisconnect(t *testing.T) {
	t.Parallel()

	t.Run("Should finish an accepted run after the sender disconnects", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		started, release := make(chan struct{}, 1), make(chan struct{})
		h.sessions = newManagerSessionStub(sessionAttemptPlan{promptStarted: started, promptRelease: release})
		manager, request := newManagerWebhookFixture(t, h, fixedWebhookClock, DefaultRetryConfig())
		// The route authorization ends with the request, and the run must still store its result.
		var disconnected atomic.Bool
		request.Admit = func(context.Context, Trigger) error {
			if disconnected.Load() {
				return errors.New("webhook request ended")
			}
			return nil
		}
		sender, disconnect := context.WithCancel(h.ctx)
		defer disconnect()
		result, err := manager.HandleWebhook(sender, request)
		if err != nil || len(result.Runs) != 1 || result.Runs[0].ID == "" || result.Runs[0].EndedAt != nil {
			t.Fatalf("delivery = %#v, %v, want one accepted run", result, err)
		}
		waitForAutomationSignal(t, started, "the agent turn")
		disconnected.Store(true)
		disconnect()
		close(release)
		joinOwnedRuns(t, manager)

		stored, err := manager.GetRun(h.ctx, result.Runs[0].ID)
		if err != nil || stored.Status != RunCompleted {
			t.Fatalf("run after disconnect = %#v, %v, want completed", stored, err)
		}
	})

	t.Run("Should release a delivery that the sender leaves before acceptance", func(t *testing.T) {
		t.Parallel()

		h := newManagerHarness(t)
		manager, request := newManagerWebhookFixture(t, h, fixedWebhookClock, DefaultRetryConfig())
		sender, disconnect := context.WithCancel(h.ctx)
		defer disconnect()
		admissionChecks := 0
		request.Admit = func(ctx context.Context, _ Trigger) error {
			admissionChecks++
			if admissionChecks < 3 {
				return nil
			}
			// The delivery is claimed now, and this commit fence runs while SQLite reserves the run.
			disconnect()
			<-ctx.Done()
			return ctx.Err()
		}
		if result, err := manager.HandleWebhook(sender, request); err == nil {
			t.Fatalf("HandleWebhook() = %#v, want an error before acceptance", result)
		}
		joinOwnedRuns(t, manager)
		if got := h.sessions.promptCount(); got != 0 {
			t.Fatalf("Prompt() call count = %d, want 0", got)
		}

		request.Admit = nil
		if result, err := manager.HandleWebhook(h.ctx, request); err != nil || len(result.Runs) != 1 {
			t.Fatalf("second delivery = %#v, %v, want one accepted run", result, err)
		}
		joinOwnedRuns(t, manager)
		if runs := listManagerRuns(t, h, manager); len(runs) != 1 || runs[0].Status != RunCompleted {
			t.Fatalf("runs = %#v, want one completed run", runs)
		}
	})
}

func fixedWebhookClock() time.Time { return time.Date(2026, 4, 12, 11, 0, 0, 0, time.UTC) }

func signManagerWebhook(t *testing.T, request *WebhookRequest, timestamp time.Time) {
	t.Helper()
	signature, err := SignWebhookPayload("webhook-secret", timestamp, request.Payload)
	if err != nil {
		t.Fatal(err)
	}
	request.Timestamp, request.Signature = timestamp, signature
}

func newManagerWebhookFixture(
	t *testing.T,
	h *managerHarness,
	now func() time.Time,
	retry RetryConfig,
	options ...DispatcherOption,
) (*Manager, WebhookRequest) {
	t.Helper()

	configured := managerConfigTrigger(AutomationScopeWorkspace, "webhook-fixture", h.workspaceRoot, "webhook")
	configured.Prompt = "Review deploy webhook"
	configured.EndpointSlug = "deploy-review"
	configured.WebhookSecretRef = defaultAutomationWebhookSecretRef("webhook-fixture")
	configured.Retry = retry
	h.putWebhookSecret(t, configured.WebhookSecretRef, "webhook-secret")
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Triggers:          []compozyconfig.AutomationTrigger{configured},
	}
	manager := h.newManager(t, cfg,
		WithTriggerEngineOptions(WithTriggerEngineNow(now)),
		WithDispatcherOptions(options...),
	)
	if err := manager.Start(h.ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})

	trigger, err := manager.resolveConfigTrigger(h.ctx, configured)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := FormatWebhookEndpoint(trigger.EndpointSlug, trigger.WebhookID)
	if err != nil {
		t.Fatal(err)
	}
	request := WebhookRequest{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Endpoint:    endpoint,
		DeliveryID:  "delivery-fixture",
		Payload:     []byte(`{"payload":"deploy"}`),
	}
	signManagerWebhook(t, &request, now())
	return manager, request
}
