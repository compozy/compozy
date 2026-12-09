package automation

import (
	"context"
	"errors"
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
		manager, request := newDrainWebhookFixture(
			h.ctx, t, h, DefaultRetryConfig(), WithDispatcherWorkAdmission(&gate),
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
		if err != nil || len(accepted.Runs) != 1 || accepted.Runs[0].Status != RunCompleted {
			t.Fatalf("redelivery after undrain = %#v, %v, want one completed run", accepted, err)
		}
	})

	t.Run("Should let drain settle while a webhook waits to retry", func(t *testing.T) {
		h := newManagerHarness(t)
		h.sessions = newManagerSessionStub(
			sessionAttemptPlan{events: []acp.AgentEvent{{Error: "first attempt failed"}}},
		)
		var gate admission.Gate
		manager, request := newDrainWebhookFixture(h.ctx, t, h, DefaultBackoffRetryConfig(),
			WithDispatcherWorkAdmission(&gate),
			WithDispatcherSleep(func(context.Context, time.Duration) error {
				gate.Drain()
				if gate.HasInFlight() {
					return errors.New("webhook retry was counted as active work")
				}
				return nil
			}),
		)
		result, err := manager.HandleWebhook(h.ctx, request)
		if !errors.Is(err, admission.ErrDraining) || len(result.Runs) != 1 ||
			result.Runs[0].Status != RunFailed || result.Runs[0].Attempt != 1 {
			t.Fatalf("delivery after drain during retry = %#v, %v, want one failed attempt", result, err)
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

func newDrainWebhookFixture(
	ctx context.Context,
	t *testing.T,
	h *managerHarness,
	retry RetryConfig,
	options ...DispatcherOption,
) (*Manager, WebhookRequest) {
	t.Helper()

	current := time.Date(2026, 4, 12, 11, 0, 0, 0, time.UTC)
	configured := managerConfigTrigger(AutomationScopeWorkspace, "webhook-during-drain", h.workspaceRoot, "webhook")
	configured.Prompt = "Review deploy webhook"
	configured.EndpointSlug = "deploy-review"
	configured.WebhookSecretRef = defaultAutomationWebhookSecretRef("webhook-during-drain")
	configured.Retry = retry
	if _, err := h.webhookSecretStore(t).PutSecret(
		ctx, configured.WebhookSecretRef, "webhook_secret", "webhook-secret",
	); err != nil {
		t.Fatal(err)
	}
	cfg := compozyconfig.AutomationConfig{
		Enabled:           true,
		Timezone:          DefaultTimezone,
		MaxConcurrentJobs: DefaultMaxConcurrentJobs,
		DefaultFireLimit:  DefaultFireLimitConfig(),
		Triggers:          []compozyconfig.AutomationTrigger{configured},
	}
	manager := h.newManager(t, cfg,
		WithTriggerEngineOptions(WithTriggerEngineNow(func() time.Time { return current })),
		WithDispatcherOptions(options...),
	)
	if err := manager.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})

	trigger, err := manager.resolveConfigTrigger(ctx, configured)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := FormatWebhookEndpoint(trigger.EndpointSlug, trigger.WebhookID)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"payload":"deploy"}`)
	signature, err := SignWebhookPayload("webhook-secret", current, payload)
	if err != nil {
		t.Fatal(err)
	}
	return manager, WebhookRequest{
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: h.workspace.ID,
		Endpoint:    endpoint,
		DeliveryID:  "delivery-during-drain",
		Timestamp:   current,
		Signature:   signature,
		Payload:     payload,
	}
}
