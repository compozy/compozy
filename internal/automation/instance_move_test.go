package automation

import (
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/instancemove"
	"github.com/jonboulle/clockwork"
)

// IT-018. Each computer owns the address and the secret for the same trigger.
func TestAutomationResourceManagerMoveDefinitions(t *testing.T) {
	t.Run("Should require a local secret and restore the original webhook on return", func(t *testing.T) {
		t.Parallel()
		a, b := newManagerResourceHarness(t), newManagerResourceHarness(t)
		source := a.startFakeClockManager(t, clockwork.NewFakeClockAt(fixedWebhookClock()))
		target := b.startFakeClockManager(t, clockwork.NewFakeClockAt(fixedWebhookClock()))
		const originalSecret = "source-signing-value"
		const newSecret = "destination-signing-value"
		tr := testWebhookTrigger(AutomationScopeWorkspace, "incoming", a.workspace.ID)
		tr.TargetKind, tr.TargetInstanceScope = TargetKindAgentInstance, a.workspace.ID
		tr.WebhookID, tr.WebhookSecretRef = "", ""
		tr.Filter = map[string]string{"data.branch": "main"}
		tr.FilterRules = []FilterRule{{Field: "state", Op: "equals", Value: []string{"open"}}}
		original, err := source.CreateTrigger(a.ctx, tr, webhookSecretWrite(originalSecret))
		if err != nil {
			t.Fatal(err)
		}
		x := instancemove.Transfer{
			AgentName: original.AgentName,
			Source: instancemove.Endpoint{
				ComputerID:  "A",
				ProfileID:   original.ProfileID,
				WorkspaceID: a.workspace.ID,
			},
			Target: instancemove.Endpoint{
				ComputerID:  "B",
				ProfileID:   original.ProfileID,
				WorkspaceID: b.workspace.ID,
			},
		}
		defs := exportMoveWebhook(t, source, &x, &original, originalSecret)
		b.putWebhookSecret(t, original.WebhookSecretRef, originalSecret)
		moved := importMoveWebhook(t, target, &x, &defs)
		if moved.WebhookID == original.WebhookID || moved.EndpointSlug == original.EndpointSlug ||
			moved.WebhookSecretRef == original.WebhookSecretRef {
			t.Fatal("The new trigger reused the source address or vault reference.")
		}
		b.assertWebhookSecretMissing(t, moved.WebhookSecretRef)
		assertMoveWebhookAuth(t, target, &moved, originalSecret, ErrWebhookSecretRequired)
		write := webhookSecretWrite(newSecret)
		moved, err = target.UpdateTrigger(b.ctx, moved, &write)
		if err != nil {
			t.Fatal(err)
		}
		retry := importMoveWebhook(t, target, &x, &defs)
		assertLocalMoveWebhook(t, &retry, &moved)
		assertMoveWebhookAuth(t, target, &retry, newSecret, nil)
		assertMoveWebhookAuth(t, target, &retry, originalSecret, ErrWebhookSignatureInvalid)
		retry.Enabled = false
		retry.Prompt = "Review the new delivery."
		edited, err := target.UpdateTrigger(b.ctx, retry, nil)
		if err != nil {
			t.Fatal(err)
		}
		x.Source, x.Target = x.Target, x.Source
		back := exportMoveWebhook(t, target, &x, &edited, newSecret)
		restored := importMoveWebhook(t, source, &x, &back)
		assertLocalMoveWebhook(t, &restored, &original)
		assertMoveWebhookAuth(t, source, &restored, originalSecret, nil)
		if err := target.DeleteTrigger(b.ctx, moved.ID); err != nil {
			t.Fatal(err)
		}
		b.assertWebhookSecretMissing(t, moved.WebhookSecretRef)
		if b.resolveWebhookSecret(t, original.WebhookSecretRef) != originalSecret {
			t.Fatal("Deletion changed an unrelated vault slot.")
		}
	})
}

func exportMoveWebhook(
	t *testing.T, from *Manager, x *instancemove.Transfer, local *Trigger, secret string,
) MoveDefinitions {
	t.Helper()
	ids := []string{local.ID}
	defs, err := from.ExportMoveDefinitions(t.Context(), nil, ids, map[string]bool{local.ID: local.Enabled})
	if err != nil {
		t.Fatal(err)
	}
	if err := defs.ValidateMove(x, nil, ids); err != nil {
		t.Fatal(err)
	}
	got := &defs.Triggers[0]
	if got.Enabled != local.Enabled || got.Prompt != local.Prompt || !maps.Equal(got.Filter, local.Filter) ||
		!reflect.DeepEqual(got.FilterRules, local.FilterRules) {
		t.Fatal("Export changed the trigger switch, prompt template or filters.")
	}
	raw := string(mustAutomationJSON(t, defs))
	for _, value := range []string{local.WebhookID, local.EndpointSlug, local.WebhookSecretRef, secret} {
		if value == "" || strings.Contains(raw, value) {
			t.Fatal("The move must omit each local webhook field.")
		}
	}
	for _, field := range []func(*Trigger){
		func(tr *Trigger) { tr.WebhookID = local.WebhookID },
		func(tr *Trigger) { tr.EndpointSlug = local.EndpointSlug },
		func(tr *Trigger) { tr.WebhookSecretRef = local.WebhookSecretRef },
		func(tr *Trigger) { tr.Source = JobSourceConfig },
		func(tr *Trigger) { tr.Source = JobSourcePackage },
	} {
		bad := MoveDefinitions{Triggers: []Trigger{defs.Triggers[0]}}
		field(&bad.Triggers[0])
		if err := bad.ValidateMove(x, nil, ids); !errors.Is(err, ErrDefinitionReadOnly) {
			t.Fatalf("invalid move definition = %v", err)
		}
	}
	return defs
}

func importMoveWebhook(t *testing.T, to *Manager, x *instancemove.Transfer, defs *MoveDefinitions) Trigger {
	t.Helper()
	ctx := t.Context()
	want := &defs.Triggers[0]
	if err := to.AdmitMoveDefinitions(ctx, x, defs); err != nil {
		t.Fatal(err)
	}
	if _, err := to.ImportMoveDefinitions(ctx, x, defs); err != nil {
		t.Fatal(err)
	}
	if err := defs.ValidateMove(x, nil, []string{want.ID}); err != nil {
		t.Fatalf("import changed the portable definition: %v", err)
	}
	got, err := to.GetTrigger(ctx, want.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.WorkspaceID != x.Target.WorkspaceID || got.TargetInstanceScope != x.Target.WorkspaceID ||
		got.Enabled != want.Enabled || got.Prompt != want.Prompt || !maps.Equal(got.Filter, want.Filter) ||
		!reflect.DeepEqual(got.FilterRules, want.FilterRules) {
		t.Fatal("The move changed the trigger definition or target.")
	}
	return got
}

func assertLocalMoveWebhook(t *testing.T, got, want *Trigger) {
	t.Helper()
	if got.WebhookID != want.WebhookID || got.EndpointSlug != want.EndpointSlug ||
		got.WebhookSecretRef != want.WebhookSecretRef {
		t.Fatal("The move replaced the local webhook address or vault reference.")
	}
}

func assertMoveWebhookAuth(t *testing.T, m *Manager, local *Trigger, secret string, want error) {
	t.Helper()
	endpoint, err := FormatWebhookEndpoint(local.EndpointSlug, local.WebhookID)
	if err != nil {
		t.Fatal(err)
	}
	engine := m.triggerEngineSnapshot()
	req := WebhookRequest{
		Scope: local.Scope, WorkspaceID: local.WorkspaceID, Endpoint: endpoint,
		Timestamp: engine.now(), DeliveryID: "move-delivery", Payload: []byte(`{"branch":"main"}`),
	}
	req.Signature, err = SignWebhookDelivery(secret, req.Timestamp, req.DeliveryID, req.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if errors.Is(want, ErrWebhookSecretRequired) {
		for range 2 {
			result, err := m.HandleWebhook(t.Context(), req)
			if !errors.Is(err, want) || len(result.Runs) != 0 {
				t.Fatalf("delivery before secret setup = %v, runs = %d", err, len(result.Runs))
			}
		}
		req.Signature = ""
		if result, err := m.HandleWebhook(t.Context(), req); err == nil || len(result.Runs) != 0 {
			t.Fatal("The manager accepted an unsigned webhook.")
		}
		return
	}
	_, release, err := engine.authenticateWebhook(t.Context(), req)
	if release != nil {
		release()
	}
	if !errors.Is(err, want) {
		t.Fatalf("webhook authentication = %v, want %v", err, want)
	}
}
