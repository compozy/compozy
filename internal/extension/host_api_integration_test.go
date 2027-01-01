//go:build integration

package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	apicontract "github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/worktree"
)

func withHostAPIHooks(hooks *hookspkg.Hooks) hostAPITestEnvOption {
	return func(cfg *hostAPITestEnvConfig) {
		cfg.hooks = hooks
	}
}

func (d *hostAPIFakeDriver) promptCalls() []acp.PromptRequest {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([]acp.PromptRequest(nil), d.promptLog...)
}

func TestHostAPIIntegrationSessionLifecycleThroughHostAPI(t *testing.T) {
	t.Run("Should project the prompt-selected runtime through session status", func(t *testing.T) {
		env := newHostAPITestEnv(t)
		env.grant(
			"ext-integration",
			[]string{"sessions/create", "sessions/prompt", "sessions/status", "sessions/events"},
			[]string{"session.write", "session.read"},
		)

		createResult, err := env.call(t, "ext-integration", "sessions/create", map[string]string{
			"agent":     "coder",
			"workspace": env.workspaceID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/create) error = %v", err)
		}

		var created hostAPISessionCreateResult
		decodeResult(t, createResult, &created)
		if created.SessionID == "" {
			t.Fatal("sessions/create session_id = empty, want non-empty")
		}
		prompt, err := env.submitPromptWithRuntime(
			t,
			"ext-integration",
			created.SessionID,
			"integration prompt",
			&apicontract.PromptRuntimeSelectionPayload{Provider: "fake-alt"},
		)
		if err != nil {
			t.Fatalf("submitPrompt() error = %v", err)
		}
		if prompt.TurnID == "" {
			t.Fatal("sessions/prompt turn_id = empty, want non-empty")
		}

		statusResult, err := env.call(t, "ext-integration", "sessions/status", map[string]string{
			"workspace_id": env.workspaceID,
			"session_id":   created.SessionID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/status) error = %v", err)
		}

		var status hostAPISessionStatus
		decodeResult(t, statusResult, &status)
		if status.State == "" {
			t.Fatal("sessions/status state = empty, want non-empty")
		}
		if status.Runtime.Effective == nil || status.Runtime.Effective.Provider != "fake-alt" {
			t.Fatalf(
				"sessions/status runtime = %#v effective = %#v, want effective fake-alt provider",
				status.Runtime,
				status.Runtime.Effective,
			)
		}

		eventsResult, err := env.call(t, "ext-integration", "sessions/events", map[string]any{
			"workspace_id": env.workspaceID,
			"session_id":   created.SessionID,
			"turn_id":      prompt.TurnID,
			"limit":        10,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/events) error = %v", err)
		}

		var events []hostAPISessionEvent
		decodeResult(t, eventsResult, &events)
		if len(events) == 0 {
			t.Fatal("sessions/events len = 0, want prompt events")
		}
	})
}

func TestHostAPIIntegrationSecondResourceSessionInvalidatesOlderNonce(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-resources",
		[]string{"resources/snapshot"},
		[]string{"resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	firstNonce := "nonce-first"
	env.activateResourceSession(t, "ext-resources", firstNonce)
	if _, err := env.callResource(t, "ext-resources", firstNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("first Handle(resources/snapshot) error = %v", err)
	}

	secondNonce := "nonce-second"
	env.activateResourceSession(t, "ext-resources", secondNonce)

	if _, err := env.callResource(t, "ext-resources", secondNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace v2", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("second Handle(resources/snapshot) error = %v", err)
	}

	_, err := env.callResource(t, "ext-resources", firstNonce, "resources/snapshot", map[string]any{
		"source_version": 2,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "stale workspace search", "extension"),
			},
		},
	})
	assertRPCErrorCode(t, err, 409)
}

func TestHostAPIIntegrationResourceSnapshotReplacesToolSetAndRemovesStaleTools(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-resources",
		[]string{"resources/list", "resources/snapshot"},
		[]string{"resources.read", "resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	sessionNonce := "nonce-replace"
	env.activateResourceSession(t, "ext-resources", sessionNonce)

	if _, err := env.callResource(t, "ext-resources", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("first Handle(resources/snapshot) error = %v", err)
	}

	if _, err := env.callResource(t, "ext-resources", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 2,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "lookup",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("lookup", "lookup workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("second Handle(resources/snapshot) error = %v", err)
	}

	listResult, err := env.callResource(t, "ext-resources", sessionNonce, "resources/list", map[string]any{
		"kind": "tool",
	})
	if err != nil {
		t.Fatalf("Handle(resources/list) error = %v", err)
	}

	var listed []hostAPIResourceRecord
	decodeResult(t, listResult, &listed)
	if got, want := len(listed), 1; got != want {
		t.Fatalf("len(resources/list) = %d, want %d", got, want)
	}
	if got, want := listed[0].ID, "lookup"; got != want {
		t.Fatalf("resources/list[0].ID = %q, want %q", got, want)
	}
}

func decodeIntegrationResult(result any, target any) error {
	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("json.Marshal(result): %w", err)
	}
	if err := json.Unmarshal(encoded, target); err != nil {
		return fmt.Errorf("json.Unmarshal(result): %w", err)
	}
	return nil
}

func TestHostAPIIntegrationUnauthorizedExtensionIsDeniedForEveryMethod(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant("ext-denied", nil, nil)

	session := env.createSession(t)
	tests := []struct {
		method string
		params any
	}{
		{method: "sessions/list", params: map[string]any{"workspace": env.workspaceID}},
		{method: "sessions/create", params: map[string]any{"agent": "coder", "workspace": env.workspaceID}},
		{
			method: "sessions/prompt",
			params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID, "message": "hello"},
		},
		{method: "sessions/stop", params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID}},
		{method: "sessions/status", params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID}},
		{
			method: "sessions/events",
			params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID, "limit": 1},
		},
		{method: "observe/health", params: nil},
		{method: "logs/list", params: map[string]any{"session_id": session.ID, "limit": 1}},
		{method: "skills/list", params: map[string]any{"workspace": env.workspaceID}},
		{method: "automation/jobs", params: map[string]any{"scope": "workspace", "workspace_id": env.workspaceID}},
		{method: "automation/jobs/create", params: map[string]any{
			"name":         "integration-job",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
			"agent_name":   "coder",
			"prompt":       "run integration job",
			"schedule": map[string]any{
				"mode":     "every",
				"interval": "5m",
			},
		}},
		{method: "automation/triggers/fire", params: map[string]any{
			"event":        "ext.github.push",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			_, err := env.call(t, "ext-denied", tt.method, tt.params)
			assertCapabilityDenied(t, err, tt.method)
		})
	}
}

func TestHostAPIIntegrationAutomationTriggerFireDispatchesThroughTriggerEngine(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant(
		"ext-automation",
		[]string{"automation/triggers/create", "automation/triggers/fire"},
		[]string{"automation.write"},
	)

	createResult, err := env.call(t, "ext-automation", "automation/triggers/create", map[string]any{
		"name":         "review-push",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"agent_name":   "coder",
		"event":        "ext.github.push",
		"prompt":       `Review push to {{ index .Data "repo" }} by {{ index .Data "author" }}`,
	})
	if err != nil {
		t.Fatalf("Handle(automation/triggers/create) error = %v", err)
	}

	var trigger automationpkg.Trigger
	decodeResult(t, createResult, &trigger)
	if trigger.ID == "" {
		t.Fatal("automation/triggers/create id = empty, want non-empty")
	}

	fireResult, err := env.call(t, "ext-automation", "automation/triggers/fire", map[string]any{
		"event":        "ext.github.push",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"payload": map[string]any{
			"repo":   "acme/api",
			"author": "dev@acme.com",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/triggers/fire) error = %v", err)
	}

	var result automationpkg.TriggerResult
	decodeResult(t, fireResult, &result)
	if result.Matched != 1 {
		t.Fatalf("automation/triggers/fire matched = %d, want 1", result.Matched)
	}
	if len(result.Runs) != 1 {
		t.Fatalf("automation/triggers/fire runs = %d, want 1", len(result.Runs))
	}

	prompts := env.driver.promptCalls()
	if len(prompts) == 0 {
		t.Fatal("driver prompt calls = 0, want trigger dispatch prompt")
	}
	if got, want := prompts[len(prompts)-1].Message, "Review push to acme/api by dev@acme.com"; got != want {
		t.Fatalf("last prompt message = %q, want %q", got, want)
	}
}

func TestHostAPIIntegrationAutomationPreFireHookMutatesPrompt(t *testing.T) {
	hooks := hookspkg.NewHooks(
		hookspkg.WithNativeDeclarations([]hookspkg.HookDecl{{
			Name:         "mutate-automation-prompt",
			Event:        hookspkg.HookAutomationJobPreFire,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
		}}),
		hookspkg.WithExecutorResolver(func(decl hookspkg.HookDecl) (hookspkg.Executor, error) {
			return hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.AutomationJobPreFirePayload) (hookspkg.AutomationFirePatch, error) {
					return hookspkg.AutomationFirePatch{Prompt: new(payload.Prompt + " with hook mutation")}, nil
				},
			), nil
		}),
	)
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("hooks.Rebuild() error = %v", err)
	}
	t.Cleanup(hooks.Close)

	env := newHostAPITestEnv(t, withHostAPIHooks(hooks))
	env.grant(
		"ext-automation",
		[]string{"automation/jobs/create", "automation/jobs/trigger"},
		[]string{"automation.write"},
	)

	createResult, err := env.call(t, "ext-automation", "automation/jobs/create", map[string]any{
		"name":         "hooked-job",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"agent_name":   "coder",
		"prompt":       "Original prompt",
		"schedule": map[string]any{
			"mode":     "every",
			"interval": "5m",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/create) error = %v", err)
	}

	var created automationpkg.Job
	decodeResult(t, createResult, &created)

	if _, err := env.call(
		t,
		"ext-automation",
		"automation/jobs/trigger",
		map[string]any{"id": created.ID},
	); err != nil {
		t.Fatalf("Handle(automation/jobs/trigger) error = %v", err)
	}

	prompts := env.driver.promptCalls()
	if len(prompts) == 0 {
		t.Fatal("driver prompt calls = 0, want job dispatch prompt")
	}
	if got, want := prompts[len(prompts)-1].Message, "Original prompt with hook mutation"; got != want {
		t.Fatalf("last prompt message = %q, want %q", got, want)
	}
}

const promptTestExtension = "ext-prompt-invocation"

// Simulate a host exit between the durable reservation and dispatch.
type interruptedPromptReservation struct {
	*globaldb.GlobalDB
}

func (s interruptedPromptReservation) ClaimSessionPromptAdmission(
	ctx context.Context, req storepkg.SessionPromptAdmissionRequest,
) (storepkg.SessionPromptAdmission, bool, error) {
	receipt, created, err := s.GlobalDB.ClaimSessionPromptAdmission(ctx, req)
	if err == nil && created {
		return storepkg.SessionPromptAdmission{}, false, context.DeadlineExceeded
	}
	return receipt, created, err
}

func TestHostAPIIntegrationPromptInvocationOrigin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		notice        bool
		requireSender bool
	}{
		{"a member message", false, false},
		{"an invocation notice", true, false},
		{"a guarded member message", false, true},
		{"a guarded invocation notice", true, true},
	} {
		t.Run("Should recover "+tc.name+" only for the same extension and request", func(t *testing.T) {
			t.Parallel()
			env := newHostAPITestEnv(t, func(cfg *hostAPITestEnvConfig) {
				cfg.promptQueue = true
				cfg.admissionStore = func(db *globaldb.GlobalDB) storepkg.SessionPromptAdmissionStore {
					return interruptedPromptReservation{db}
				}
			})
			for _, name := range []string{promptTestExtension, "other"} {
				env.grant(
					name,
					[]string{"sessions/prompt", "sessions/prompt/status"},
					[]string{"session.read", "session.write"},
				)
			}
			sender, target := env.createSession(t), env.createSession(t)
			id, finish := beginPromptHostInvocation(t, env, sender.ID)
			params := promptHostAPIParams(target.ID, env.workspaceID, "swarm-reservation")
			params.Wait, params.WhenBusy = extensioncontract.PromptWaitAdmission, extensioncontract.PromptWhenBusyQueue
			params.InvocationID, params.ExtensionNotice = id, tc.notice
			params.RefuseIfStoppedBy = []string{"human"}
			_, err := env.call(t, promptTestExtension, "sessions/prompt", params)
			finish()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("interrupted reservation error = %v, want context.DeadlineExceeded", err)
			}
			reserved, found, err := env.registry.LookupSessionPromptAdmission(
				t.Context(), env.workspaceID, target.ID, params.IdempotencyKey,
			)
			if err != nil || !found || reserved.State != storepkg.SessionPromptAdmissionReserved ||
				reserved.TurnID == "" || len(env.driver.promptCalls()) != 0 {
				t.Fatalf("expected an undispatched reservation, got %+v, %v", reserved, err)
			}
			params.InvocationID, params.ExtensionNotice = "", false
			params.RequireSenderReservation = tc.requireSender
			_, err = env.call(t, "other", "sessions/prompt", params)
			assertPromptHostError(t, err, HostAPIInvalidParamsCode, "session_prompt_idempotency_conflict")
			scoped := withHostAPIInstanceKey(
				t.Context(),
				InstanceKey{Name: promptTestExtension, WorkspaceID: env.workspaceID},
			)
			_, err = env.callWithContext(scoped, t, promptTestExtension, "sessions/prompt", params)
			assertPromptHostError(t, err, HostAPIInvalidParamsCode, "session_prompt_idempotency_conflict")
			changed := params
			changed.Message = "different request"
			_, err = env.call(t, promptTestExtension, "sessions/prompt", changed)
			assertPromptHostError(t, err, HostAPIInvalidParamsCode, "session_prompt_idempotency_conflict")
			changed = params
			changed.RefuseIfStoppedBy = nil
			_, err = env.call(t, promptTestExtension, "sessions/prompt", changed)
			assertPromptHostError(t, err, HostAPIInvalidParamsCode, "session_prompt_idempotency_conflict")

			started := holdHostAPIPrompts(env)
			receipt := submitHostPrompt(t, env, params)
			held := testutil.Receive(t, "recovered turn", 5*time.Second, started)
			defer completeHeldHostPrompt(held)
			origin := held.request.Meta.Origin
			if origin.DeliverySessionID() != sender.ID || origin.IsExtension() != tc.notice ||
				origin.IsSessionMessage() == tc.notice || origin.Hop != 1 || !origin.AfterTurnOnly ||
				receipt.TurnID != reserved.TurnID || held.request.TurnID != reserved.TurnID ||
				len(env.driver.promptCalls()) != 1 {
				t.Fatalf(
					"recovered receipt = %+v, origin = %+v, want turn %s from %s",
					receipt,
					origin,
					reserved.TurnID,
					sender.ID,
				)
			}
		})
	}
	t.Run(
		"Should enforce the sender budget and distinguish background extension prompts",
		func(t *testing.T) {
			t.Parallel()
			env := newPromptAdmissionHostAPIEnv(t)
			sender, target := env.createSession(t), env.createSession(t)
			invocationID, finish := beginPromptHostInvocation(t, env, sender.ID)
			defer finish()

			for index := range 30 {
				params := promptHostAPIParams(target.ID, env.workspaceID, fmt.Sprintf("message-%d", index))
				params.InvocationID = invocationID
				params.ExtensionNotice = index == 29
				result := submitHostPrompt(t, env, params)
				if result.TurnID == "" {
					t.Fatalf("message %d missing turn identity: %+v", index, result)
				}
			}
			prompt := env.driver.promptCalls()[0]
			if prompt.Meta.Origin == nil || prompt.Meta.Origin.SessionID != sender.ID ||
				prompt.Meta.Origin.Hop != 1 || !strings.Contains(prompt.Message, sender.ID) {
				t.Fatalf("agent origin or sender header missing: %+v %q", prompt.Meta.Origin, prompt.Message)
			}
			params := promptHostAPIParams(target.ID, env.workspaceID, "over-budget")
			params.InvocationID = invocationID
			_, err := env.call(t, promptTestExtension, "sessions/prompt", params)
			assertPromptHostError(t, err, HostAPIRateLimitedCode, "message_rate_limited")
			params.ExtensionNotice = true
			_, err = env.call(t, promptTestExtension, "sessions/prompt", params)
			assertPromptHostError(t, err, HostAPIRateLimitedCode, "message_rate_limited")
			params.ExtensionNotice = false
			replay := promptHostAPIParams(target.ID, env.workspaceID, "message-0")
			replay.InvocationID = invocationID
			if result := submitHostPrompt(t, env, replay); !result.Replayed {
				t.Fatalf("receipt replay = %+v", result)
			}
			params.InvocationID = ""
			recovery := params
			recovery.Wait = extensioncontract.PromptWaitAdmission
			recovery.WhenBusy = extensioncontract.PromptWhenBusyQueue
			recovery.RequireSenderReservation = true
			_, err = env.call(t, promptTestExtension, "sessions/prompt", recovery)
			assertPromptHostError(t, err, HostAPIInvalidParamsCode, "session_prompt_idempotency_conflict")
			_, found, err := env.registry.LookupSessionPromptAdmission(
				t.Context(), env.workspaceID, target.ID, recovery.IdempotencyKey,
			)
			if err != nil || found || len(env.driver.promptCalls()) != 30 {
				t.Fatalf("recovery created an admission after a rate refusal: found=%t, err=%v", found, err)
			}
			submitHostPrompt(t, env, params)
			prompts := env.driver.promptCalls()
			if len(prompts) != 31 {
				t.Fatalf("got %d prompts, want 30 from the session and one from the extension", len(prompts))
			}
			background := prompts[30]
			if background.Meta.Origin == nil ||
				*background.Meta.Origin != *acp.ExtensionPromptOrigin(promptTestExtension) ||
				!strings.Contains(background.Message, `Automated message from extension "ext-prompt-invocation"`) {
				t.Fatalf("background origin = %+v, prompt = %q", background.Meta.Origin, background.Message)
			}
			finish()
			params.InvocationID = invocationID
			_, err = env.call(t, promptTestExtension, "sessions/prompt", params)
			assertPromptHostError(t, err, HostAPINotFoundCode, "invocation_not_found")
		},
	)

	t.Run("Should validate a notice invocation without attributing its content to the resumer", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		sender, target := env.createSession(t), env.createSession(t)
		id, finish := beginPromptHostInvocation(t, env, sender.ID)
		defer finish()
		params := promptHostAPIParams(target.ID, env.workspaceID, "held-message")
		params.InvocationID, params.ExtensionNotice = id, true
		params.WhenBusy = extensioncontract.PromptWhenBusyQueue
		submitHostPrompt(t, env, params)
		prompt := env.driver.promptCalls()[0]
		origin := prompt.Meta.Origin
		if !origin.IsExtension() || origin.Provenance != "extension:"+promptTestExtension ||
			origin.SessionID != "" || origin.InvocationSessionID != sender.ID || origin.Hop != 1 || !origin.AfterTurnOnly {
			t.Fatalf("notice origin = %+v", origin)
		}
		if retry := submitHostPrompt(t, env, params); !retry.Replayed || len(env.driver.promptCalls()) != 1 {
			t.Fatalf("notice replay = %+v", retry)
		}
		other := params
		otherID, finishOther := beginPromptHostInvocation(t, env, env.createSession(t).ID)
		defer finishOther()
		other.InvocationID = otherID
		_, conflict := env.call(t, promptTestExtension, "sessions/prompt", other)
		assertPromptHostError(t, conflict, HostAPIInvalidParamsCode, "session_prompt_idempotency_conflict")
		finish()
		_, err := env.call(t, promptTestExtension, "sessions/prompt", params)
		assertPromptHostError(t, err, HostAPINotFoundCode, "invocation_not_found")
	})

	t.Run("Should refuse a ninth hop after a session-triggered notice carries hop eight", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		source, sender := env.createSession(t), env.createSession(t)
		receiver, unrelated := env.createSession(t), env.createSession(t)
		started := holdHostAPIPrompts(env)
		seed, err := env.sessions.SendPrompt(t.Context(), sender.ID, session.SendPromptOpts{
			Message: "seventh hop", MessageID: "seventh", IdempotencyKey: "seventh",
			Origin: &acp.PromptOriginMeta{
				Kind: acp.PromptOriginKindSession, SessionID: source.ID, WorkspaceID: env.workspaceID,
				Hop: compozyconfig.DefaultSessionMessageHops - 1,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		held := testutil.Receive(t, "seventh-hop turn", 5*time.Second, started)
		defer completeHeldHostPrompt(held)
		if seed.Outcome().TurnID != held.request.TurnID {
			t.Fatalf("seed turn = %q, want %q", seed.Outcome().TurnID, held.request.TurnID)
		}
		senderID, finishSender := beginPromptHostInvocation(t, env, sender.ID)
		defer finishSender()
		notice := promptHostAPIParams(receiver.ID, env.workspaceID, "eighth")
		notice.InvocationID, notice.ExtensionNotice = senderID, true
		notice.Wait, notice.WhenBusy = extensioncontract.PromptWaitAdmission, extensioncontract.PromptWhenBusyQueue
		receipt := submitHostPrompt(t, env, notice)
		eighth := testutil.Receive(t, "eighth-hop notice", 5*time.Second, started)
		defer completeHeldHostPrompt(eighth)
		if receipt.TurnID != eighth.request.TurnID || !eighth.request.Meta.Origin.IsExtension() ||
			eighth.request.Meta.Origin.Hop != compozyconfig.DefaultSessionMessageHops {
			t.Fatalf("notice turn = %q, origin = %+v", receipt.TurnID, eighth.request.Meta.Origin)
		}
		if replay := submitHostPrompt(t, env, notice); !replay.Replayed || replay.TurnID != receipt.TurnID {
			t.Fatalf("eighth-hop replay = %+v", replay)
		}
		env.grant("ext-reader", []string{"sessions/events"}, []string{"session.read"})
		raw, err := env.call(t, "ext-reader", "sessions/events", extensioncontract.SessionEventsParams{
			WorkspaceID: env.workspaceID,
			SessionID:   receiver.ID,
			TurnID:      receipt.TurnID,
			Type:        acp.EventTypeUserMessage,
		})
		if err != nil {
			t.Fatal(err)
		}
		var events []struct {
			Data struct {
				Origin map[string]string `json:"origin"`
			} `json:"data"`
		}
		decodeResult(t, raw, &events)
		if len(events) != 1 {
			t.Fatalf("eighth-hop inputs after replay = %d, want one", len(events))
		}
		if got := events[0].Data.Origin; len(got) != 2 || got["kind"] != "extension" ||
			got["provenance"] != "extension:"+promptTestExtension {
			t.Fatalf("public eighth-hop origin = %+v", got)
		}
		receiverID, finishReceiver := beginPromptHostInvocation(t, env, receiver.ID)
		defer finishReceiver()
		params := promptHostAPIParams(unrelated.ID, env.workspaceID, "ninth")
		params.InvocationID, params.Wait = receiverID, extensioncontract.PromptWaitAdmission
		_, err = env.call(t, promptTestExtension, "sessions/prompt", params)
		assertPromptHostError(t, err, HostAPIInvalidParamsCode, "message_hop_limit")
		params.ExtensionNotice = true
		_, err = env.call(t, promptTestExtension, "sessions/prompt", params)
		assertPromptHostError(t, err, HostAPIInvalidParamsCode, "message_hop_limit")
		assertHostPromptState(t, env, params, session.PromptAdmissionUnknown, "", "")
	})

	t.Run("Should keep coordinated group lead prompts at hop one while refusing peer hop nine", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		lead, memberA, memberB := env.createSession(t), env.createSession(t), env.createSession(t)
		annotate := func(id, kind, name string) {
			t.Helper()
			if err := env.registry.CompareAndSetSessionAnnotation(t.Context(), storepkg.SessionAnnotationUpdate{
				SessionID: id, WorkspaceID: env.workspaceID, ProfileID: storepkg.DefaultProfileID,
				Namespace: promptTestExtension,
				Annotation: &storepkg.SessionAnnotation{
					Namespace: promptTestExtension, Key: "sw_host", Kind: kind, Name: name,
				},
			}); err != nil {
				t.Fatal(err)
			}
		}
		annotate(lead.ID, "lead", "lead")
		annotate(memberA.ID, "member", "api")
		annotate(memberB.ID, "member", "ui")
		started := holdHostAPIPrompts(env)
		if _, err := env.sessions.SendPrompt(t.Context(), lead.ID, session.SendPromptOpts{
			Message: "member report", MessageID: "member-hop8", IdempotencyKey: "member-hop8",
			Origin: &acp.PromptOriginMeta{
				Kind: acp.PromptOriginKindSession, SessionID: memberA.ID, WorkspaceID: env.workspaceID,
				Hop: compozyconfig.DefaultSessionMessageHops,
			},
		}); err != nil {
			t.Fatal(err)
		}
		heldLead := testutil.Receive(t, "lead hop-8 turn", 5*time.Second, started)
		defer completeHeldHostPrompt(heldLead)
		leadInv, finishLead := beginPromptHostInvocation(t, env, lead.ID)
		defer finishLead()
		leadParams := promptHostAPIParams(memberB.ID, env.workspaceID, "lead-to-ui")
		leadParams.InvocationID = leadInv
		leadParams.Wait = extensioncontract.PromptWaitAdmission
		submitHostPrompt(t, env, leadParams)
		heldB := testutil.Receive(t, "memberB wake", 5*time.Second, started)
		defer completeHeldHostPrompt(heldB)
		if heldB.request.Meta.Origin == nil || heldB.request.Meta.Origin.SessionID != lead.ID ||
			heldB.request.Meta.Origin.Hop != 1 {
			t.Fatalf("coordinated lead -> member origin = %+v, want hop 1 from lead", heldB.request.Meta.Origin)
		}
		// Peer memberA at hop 8 cannot forward to memberB through the same extension.
		if _, err := env.sessions.SendPrompt(t.Context(), memberA.ID, session.SendPromptOpts{
			Message: "peer hop 8", MessageID: "peer-hop8", IdempotencyKey: "peer-hop8",
			Origin: &acp.PromptOriginMeta{
				Kind: acp.PromptOriginKindSession, SessionID: lead.ID, WorkspaceID: env.workspaceID,
				Hop: compozyconfig.DefaultSessionMessageHops,
			},
		}); err != nil {
			t.Fatal(err)
		}
		heldA := testutil.Receive(t, "memberA hop-8 turn", 5*time.Second, started)
		defer completeHeldHostPrompt(heldA)
		memberInv, finishMember := beginPromptHostInvocation(t, env, memberA.ID)
		defer finishMember()
		peerParams := promptHostAPIParams(memberB.ID, env.workspaceID, "peer-hop9")
		peerParams.InvocationID = memberInv
		_, err := env.call(t, promptTestExtension, "sessions/prompt", peerParams)
		assertPromptHostError(t, err, HostAPIInvalidParamsCode, "message_hop_limit")
	})

	t.Run("Should stamp operator origin for an active invocation without a session", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		id, finish := beginPromptHostInvocation(t, env, "")
		defer finish()
		params := promptHostAPIParams(target.ID, env.workspaceID, "operator")
		params.InvocationID = id
		submitHostPrompt(t, env, params)
		prompt := env.driver.promptCalls()[0]
		if prompt.Meta.Origin == nil || prompt.Meta.Origin.Kind != acp.PromptOriginKindOperator ||
			prompt.Meta.Origin.SessionID != "" || !strings.Contains(prompt.Message, "Message from the operator") {
			t.Fatalf("operator origin or header missing: %+v %q", prompt.Meta.Origin, prompt.Message)
		}
	})
}

type overlappingPromptStatus struct {
	hostAPISessionManager
	duringLookup func()
	reserved     bool
}

func (s overlappingPromptStatus) PromptAdmissionStatus(
	context.Context, string, string, string,
) (session.PromptAdmissionStatus, error) {
	s.duringLookup()
	return session.PromptAdmissionStatus{
		State: session.PromptAdmissionUnknown, ReceiptMissing: !s.reserved, ReservationRetryable: s.reserved,
	}, nil
}

func TestHostAPIIntegrationPromptAdmissionStatus(t *testing.T) {
	t.Parallel()
	t.Run("Should withhold missing receipts across dispatch delays and overlapping admissions", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		params := promptHostAPIParams(target.ID, env.workspaceID, "late")
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		manager := NewManager(nil, WithHostAPIHandlers(env.handler))
		owner := GlobalInstanceKey(promptTestExtension)
		registerFor := func(instance InstanceKey) func() {
			t.Helper()
			release := manager.inboundTrackerFor(instance)("sessions/prompt", raw)
			if release == nil {
				t.Fatal("prompt was not registered")
			}
			return release
		}
		register := func() func() { return registerFor(owner) }
		status := func(wantMissing, wantRetryable bool) {
			t.Helper()
			value, err := env.call(t, promptTestExtension, "sessions/prompt/status",
				extensioncontract.SessionPromptStatusParams{
					SessionID: target.ID, WorkspaceID: env.workspaceID, IdempotencyKey: params.IdempotencyKey,
				})
			if err != nil {
				t.Fatal(err)
			}
			var got extensioncontract.SessionPromptStatusResult
			decodeResult(t, value, &got)
			if got.State != session.PromptAdmissionUnknown || got.ReceiptMissing != wantMissing ||
				got.ReservationRetryable != wantRetryable {
				t.Fatalf("receipt = %+v, want missing %v, retryable %v", got, wantMissing, wantRetryable)
			}
		}
		// An unrelated reader can send identical bytes before the handler
		// denies its request. It must not suppress either recovery signal.
		for _, foreign := range []InstanceKey{
			GlobalInstanceKey("other"),
			ProfileInstanceKey(promptTestExtension, "other-profile", ""),
			ProfileInstanceKey(promptTestExtension, "", env.workspaceID),
		} {
			release := registerFor(foreign)
			status(true, false)
			release()
		}
		first, second := register(), register()
		first()
		status(false, false)
		second()
		status(true, false)
		source := overlappingPromptStatus{hostAPISessionManager: env.handler.sessions, duringLookup: func() {
			release := register()
			release()
		}}
		env.handler.sessions = source
		status(false, false)
		source.reserved = true
		env.handler.sessions = source
		status(false, false)
		source.duringLookup = func() {
			release := registerFor(GlobalInstanceKey("other"))
			release()
		}
		env.handler.sessions = source
		status(false, true)
		source.duringLookup = func() {}
		env.handler.sessions = source
		release := register()
		status(false, false)
		release()
		status(false, true)
	})
	t.Run("Should return admission early and read the queued, running, and completed receipt", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		sender, target := env.createSession(t), env.createSession(t)
		invocationID, finish := beginPromptHostInvocation(t, env, sender.ID)
		defer finish()
		started := holdHostAPIPrompts(env)

		active := promptHostAPIParams(target.ID, env.workspaceID, "active")
		active.Wait = extensioncontract.PromptWaitAdmission
		first := submitHostPrompt(t, env, active)
		held := testutil.Receive(t, "active turn", 5*time.Second, started)
		queued := promptHostAPIParams(target.ID, env.workspaceID, "queued")
		queued.InvocationID = invocationID
		queued.Wait, queued.WhenBusy = extensioncontract.PromptWaitAdmission, extensioncontract.PromptWhenBusyQueue
		receipt := submitHostPrompt(t, env, queued)
		if first.Disposition != session.DispositionDirect || first.TurnID != held.request.TurnID ||
			receipt.Disposition != session.DispositionQueued || receipt.QueueEntryID == "" {
			t.Fatalf("unexpected admissions: active=%+v queued=%+v", first, receipt)
		}
		assertHostPromptState(t, env, queued, session.PromptAdmissionQueued, "", receipt.QueueEntryID)
		missing := promptHostAPIParams(target.ID, env.workspaceID, "missing")
		assertHostPromptState(t, env, missing, session.PromptAdmissionUnknown, "", "")
		end := env.handler.trackPromptAdmission(
			GlobalInstanceKey(promptTestExtension), missing.SessionID, missing.IdempotencyKey,
		)
		value, err := env.call(
			t,
			promptTestExtension,
			"sessions/prompt/status",
			extensioncontract.SessionPromptStatusParams{
				SessionID: target.ID, WorkspaceID: env.workspaceID, IdempotencyKey: missing.IdempotencyKey,
			},
		)
		end()
		if err != nil {
			t.Fatal(err)
		}
		var unresolved extensioncontract.SessionPromptStatusResult
		decodeResult(t, value, &unresolved)
		if unresolved.State != session.PromptAdmissionUnknown || unresolved.ReceiptMissing {
			t.Fatalf("in-flight admission reported as missing: %+v", unresolved)
		}
		assertHostPromptState(t, env, missing, session.PromptAdmissionUnknown, "", "")
		completeHeldHostPrompt(held)

		next := testutil.Receive(t, "queued turn", 5*time.Second, started)
		if origin := next.request.Meta.Origin; origin == nil || origin.SessionID != sender.ID || !origin.AfterTurnOnly {
			t.Fatalf("queued prompt lost its durable sender or after-turn policy: %+v", origin)
		}
		assertHostPromptState(t, env, queued, session.PromptAdmissionRunning, next.request.TurnID, receipt.QueueEntryID)
		completeHeldHostPrompt(next)
		assertHostPromptState(
			t,
			env,
			queued,
			session.PromptAdmissionCompleted,
			next.request.TurnID,
			receipt.QueueEntryID,
		)
	})

	for _, tc := range []struct {
		name      string
		interrupt bool
	}{
		{name: "Should preserve invocation limits when dispatching a queued extension notice"},
		{name: "Should defer a session-triggered interrupt notice without canceling an active turn", interrupt: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := newPromptAdmissionHostAPIEnv(t)
			sender, target := env.createSession(t), env.createSession(t)
			id, finish := beginPromptHostInvocation(t, env, sender.ID)
			defer finish()
			started := holdHostAPIPrompts(env)
			active := promptHostAPIParams(target.ID, env.workspaceID, "active")
			active.Wait = extensioncontract.PromptWaitAdmission
			submitHostPrompt(t, env, active)
			held := testutil.Receive(t, "active turn", 5*time.Second, started)
			notice := promptHostAPIParams(target.ID, env.workspaceID, "resumed-notice")
			notice.InvocationID, notice.ExtensionNotice = id, true
			notice.Wait = extensioncontract.PromptWaitAdmission
			if tc.interrupt {
				notice.Mode, notice.ExpectedTurnID = apicontract.PromptModeInterrupt, held.request.TurnID
			} else {
				notice.WhenBusy = extensioncontract.PromptWhenBusyQueue
			}
			receipt := submitHostPrompt(t, env, notice)
			if receipt.Delivery != apicontract.PromptDeliveryAfterTurn || receipt.QueueEntryID == "" {
				t.Fatalf("notice delivery = %+v", receipt)
			}
			if tc.interrupt {
				if receipt.Disposition != session.DispositionSteering || receipt.Mode != apicontract.PromptModeSteer {
					t.Fatalf("unsafe interruption = %+v", receipt)
				}
			} else if receipt.Disposition != session.DispositionQueued {
				t.Fatalf("notice disposition = %+v", receipt)
			}
			retry := submitHostPrompt(t, env, notice)
			if !retry.Replayed || retry.QueueEntryID != receipt.QueueEntryID || retry.Delivery != receipt.Delivery {
				t.Fatalf("notice retry = %+v, want %+v", retry, receipt)
			}
			assertHostPromptState(t, env, active, session.PromptAdmissionRunning, held.request.TurnID, "")
			assertHostPromptState(t, env, notice, session.PromptAdmissionQueued, "", receipt.QueueEntryID)
			completeHeldHostPrompt(held)
			next := testutil.Receive(t, "queued notice", 5*time.Second, started)
			defer completeHeldHostPrompt(next)
			origin := next.request.Meta.Origin
			if !origin.IsExtension() || origin.SessionID != "" || origin.InvocationSessionID != sender.ID ||
				origin.Hop != 1 || origin.AfterTurnOnly != (notice.WhenBusy == extensioncontract.PromptWhenBusyQueue) {
				t.Fatalf("queued notice lost policy = %+v", origin)
			}
			hop, err := env.sessions.CurrentTurnEffectiveHop(t.Context(), target.ID)
			if err != nil || hop != 1 {
				t.Fatalf("notice turn hop = %d, %v", hop, err)
			}
			canReply, err := env.sessions.CanReplyToSession(t.Context(), target.ID, sender.ID, notice.MessageID)
			if err != nil || canReply {
				t.Fatalf("notice became replyable to its resumer = %t, %v", canReply, err)
			}
			assertHostPromptState(t, env, active, session.PromptAdmissionCompleted, held.request.TurnID, "")
			assertHostPromptState(
				t,
				env,
				notice,
				session.PromptAdmissionRunning,
				next.request.TurnID,
				receipt.QueueEntryID,
			)
			assertVisibleHostNotice(t, env, notice)
		})
	}

	t.Run("Should retain a batched notice through queue admission, retry and dispatch", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		started := holdHostAPIPrompts(env)
		active := promptHostAPIParams(target.ID, env.workspaceID, "active")
		active.Wait = extensioncontract.PromptWaitAdmission
		submitHostPrompt(t, env, active)
		held := testutil.Receive(t, "active turn", 5*time.Second, started)
		notice := promptHostAPIParams(target.ID, env.workspaceID, "swarm:test:wake-notice:1")
		notice.Message = "[swarm test] Updates for the lead"
		notice.Wait, notice.WhenBusy = extensioncontract.PromptWaitAdmission, extensioncontract.PromptWhenBusyQueue
		receipt := submitHostPrompt(t, env, notice)
		retry := submitHostPrompt(t, env, notice)
		if receipt.QueueEntryID == "" || !retry.Replayed || retry.QueueEntryID != receipt.QueueEntryID {
			t.Fatalf("unexpected notice receipts: %+v and %+v", receipt, retry)
		}
		entries, err := env.sessions.ListPendingInputs(t.Context(), target.ID)
		if err != nil || len(entries) != 1 || entries[0].ID != receipt.QueueEntryID ||
			entries[0].Text != notice.Message {
			t.Fatalf("queued notices: %+v, %v", entries, err)
		}
		var origin acp.PromptOriginMeta
		if err := json.Unmarshal(
			entries[0].Origin,
			&origin,
		); err != nil ||
			origin != *acp.ExtensionPromptOrigin(promptTestExtension) {
			t.Fatalf("queue origin = %+v, %v", origin, err)
		}
		completeHeldHostPrompt(held)
		next := testutil.Receive(t, "notice dispatch", 5*time.Second, started)
		defer completeHeldHostPrompt(next)
		if got := next.request.Meta.Origin; got == nil || *got != origin {
			t.Fatalf("dispatched notice origin = %+v, want %+v", got, origin)
		}
		assertHostPromptState(t, env, notice, session.PromptAdmissionRunning, next.request.TurnID, receipt.QueueEntryID)
		assertVisibleHostNotice(t, env, notice)
	})
	t.Run("Should reject mode together with when_busy", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		params := promptHostAPIParams(target.ID, env.workspaceID, "conflict")
		params.Mode, params.WhenBusy = "queue", extensioncontract.PromptWhenBusyQueue
		_, err := env.call(t, promptTestExtension, "sessions/prompt", params)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertHostPromptState(t, env, params, session.PromptAdmissionUnknown, "", "")
	})

	t.Run("Should start a stopped target and rebind a released target", func(t *testing.T) {
		t.Parallel()
		supervision := compozyconfig.DefaultSessionSupervisionConfig()
		supervision.IdleReleaseAfter = time.Minute
		env := newPromptAdmissionHostAPIEnv(t, session.WithSessionSupervision(supervision))
		env.driver.canLoad = true
		for _, name := range session.WorkSignalKindValues() {
			kind := session.WorkSignalKind(name)
			if kind != session.WorkSignalAgentProgress {
				env.sessions.SetWorkSignalSources(session.WorkSignalSource{
					Kind: kind, Source: session.SignalSourceFunc(
						func(context.Context, string) ([]session.WorkSignal, error) { return nil, nil },
					),
				})
			}
		}
		target := env.createSession(t)
		for range 3 {
			if err := env.sessions.Supervise(t.Context(), env.advanceTime(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		info, err := env.sessions.Status(t.Context(), target.ID)
		if err != nil || info.RuntimeStatus != session.RuntimeStatusUnbound {
			t.Fatalf("expected released runtime: %+v, %v", info, err)
		}
		params := promptHostAPIParams(target.ID, env.workspaceID, "released")
		params.WhenBusy = extensioncontract.PromptWhenBusyQueue
		if result := submitHostPrompt(t, env, params); result.Disposition != session.DispositionDirect {
			t.Fatalf("released prompt = %+v, want direct", result)
		}
		if err := env.sessions.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		params = promptHostAPIParams(target.ID, env.workspaceID, "stopped")
		params.WhenBusy = extensioncontract.PromptWhenBusyQueue
		if result := submitHostPrompt(t, env, params); result.Disposition != session.DispositionDirect {
			t.Fatalf("stopped prompt = %+v, want direct", result)
		}
	})

	t.Run("Should wait for legacy turn completion", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		started := holdHostAPIPrompts(env)
		params := promptHostAPIParams(target.ID, env.workspaceID, "legacy")
		raw, err := marshalParams(params)
		if err != nil {
			t.Fatal(err)
		}
		type response struct {
			value any
			err   error
		}
		finished := make(chan response, 1)
		ctx := t.Context()
		go func() {
			value, callErr := env.handler.Handle(ctx, promptTestExtension, "sessions/prompt", raw)
			finished <- response{value: value, err: callErr}
		}()
		held := testutil.Receive(t, "legacy turn", 5*time.Second, started)
		assertHostPromptState(t, env, params, session.PromptAdmissionRunning, held.request.TurnID, "")
		select {
		case result := <-finished:
			t.Fatalf("legacy prompt returned while its turn was running: %+v", result)
		default:
		}
		completeHeldHostPrompt(held)
		result := testutil.Receive(t, "legacy prompt response", 5*time.Second, finished)
		if result.err != nil {
			t.Fatal(result.err)
		}
		var receipt hostAPISessionPromptResult
		decodeResult(t, result.value, &receipt)
		if receipt.TurnID != held.request.TurnID {
			t.Fatalf("legacy result = %+v, want turn %q", receipt, held.request.TurnID)
		}
	})
}

func newPromptAdmissionHostAPIEnv(t *testing.T, opts ...session.Option) *hostAPITestEnv {
	t.Helper()
	env := newHostAPITestEnv(t, func(cfg *hostAPITestEnvConfig) {
		cfg.sessionOpts = opts
		cfg.promptQueue = true
	})
	env.handler.limiter = newHostAPIRateLimiter(0, 0, env.currentTime)
	env.grant(promptTestExtension, []string{"sessions/prompt", "sessions/prompt/status"},
		[]string{"session.read", "session.write"})
	return env
}

func promptHostAPIParams(sessionID, workspaceID, key string) hostAPISessionPromptParams {
	return hostAPISessionPromptParams{
		SessionID: sessionID, WorkspaceID: workspaceID, Message: key, MessageID: key, IdempotencyKey: key,
	}
}

func beginPromptHostInvocation(t *testing.T, env *hostAPITestEnv, senderID string) (string, func()) {
	t.Helper()
	id, finish, err := env.handler.BeginExtensionToolCall(
		t.Context(), GlobalInstanceKey(promptTestExtension), toolspkg.ExtensionToolCallRequest{SessionID: senderID},
	)
	if err != nil {
		t.Fatal(err)
	}
	return id, finish
}

func submitHostPrompt(t *testing.T, env *hostAPITestEnv, params hostAPISessionPromptParams) hostAPISessionPromptResult {
	t.Helper()
	raw, err := marshalParams(params)
	if err != nil {
		t.Fatal(err)
	}
	type response struct {
		value any
		err   error
	}
	responses := make(chan response, 1)
	ctx := t.Context()
	go func() {
		value, callErr := env.handler.Handle(ctx, promptTestExtension, "sessions/prompt", raw)
		responses <- response{value: value, err: callErr}
	}()
	result := testutil.Receive(t, "prompt response", 5*time.Second, responses)
	if result.err != nil {
		t.Fatal(result.err)
	}
	var receipt hostAPISessionPromptResult
	decodeResult(t, result.value, &receipt)
	return receipt
}

func assertHostPromptState(
	t *testing.T, env *hostAPITestEnv, params hostAPISessionPromptParams,
	state session.PromptAdmissionState, turnID, entryID string,
) {
	t.Helper()
	want := extensioncontract.SessionPromptStatusResult{
		State: state, TurnID: turnID, QueueEntryID: entryID, ReceiptMissing: state == session.PromptAdmissionUnknown,
	}
	testutil.Eventually(t, fmt.Sprintf("prompt receipt %+v", want), 5*time.Second, func() bool {
		value, err := env.call(
			t,
			promptTestExtension,
			"sessions/prompt/status",
			extensioncontract.SessionPromptStatusParams{
				SessionID: params.SessionID, WorkspaceID: params.WorkspaceID, IdempotencyKey: params.IdempotencyKey,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		var result extensioncontract.SessionPromptStatusResult
		decodeResult(t, value, &result)
		return result == want
	})
}

func assertVisibleHostNotice(t *testing.T, env *hostAPITestEnv, notice hostAPISessionPromptParams) {
	t.Helper()
	env.grant("ext-reader", []string{"sessions/read"}, []string{"session.read"})
	raw, err := env.call(t, "ext-reader", "sessions/read", extensioncontract.SessionReadParams{
		WorkspaceID: env.workspaceID, SessionID: notice.SessionID,
	})
	if err != nil {
		t.Fatal(err)
	}
	var conversation extensioncontract.SessionReadResult
	decodeResult(t, raw, &conversation)
	want := extensioncontract.SessionInputOrigin{Kind: "extension", Provenance: "extension:" + promptTestExtension}
	var count int
	for _, message := range conversation.Messages {
		if message.Role == "user" && message.Text == notice.Message {
			if message.Origin == nil || *message.Origin != want {
				t.Fatalf("visible notice origin = %+v, want %+v", message.Origin, want)
			}
			count++
		}
	}
	if count != 1 {
		t.Fatalf("visible notices after retry = %d, want one", count)
	}
}

func assertPromptHostError(t *testing.T, err error, code int, reason string) {
	t.Helper()
	rpcErr, ok := errors.AsType[*subprocess.RPCError](err)
	if !ok || rpcErr.Code != code {
		t.Fatalf("RPC error = %v, want %d", err, code)
	}
	var data map[string]string
	decodeResult(t, rpcErr.Data, &data)
	if data["code"] != reason {
		t.Fatalf("RPC data = %+v, want code %q", data, reason)
	}
}

type heldHostAPIPrompt struct {
	request acp.PromptRequest
	events  chan acp.AgentEvent
}

func holdHostAPIPrompts(env *hostAPITestEnv) <-chan heldHostAPIPrompt {
	started := make(chan heldHostAPIPrompt, 4)
	env.driver.promptHook = func(_ context.Context, request acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		held := heldHostAPIPrompt{request: request, events: make(chan acp.AgentEvent, 1)}
		started <- held
		return held.events, nil
	}
	return started
}

func completeHeldHostPrompt(held heldHostAPIPrompt) {
	held.events <- acp.AgentEvent{
		Type: acp.EventTypeDone, TurnID: held.request.TurnID, PromptStopReason: acp.PromptStopReasonEndTurn,
	}
	close(held.events)
}

// IT-026. The Host API admission suite owns the refusal and the session facts exposed to providers.
func TestHostAPIIntegrationStopActorAdmission(t *testing.T) {
	t.Parallel()
	env := newPromptAdmissionHostAPIEnv(t)
	env.grant(
		promptTestExtension,
		[]string{"sessions/prompt", "sessions/prompt/status", "sessions/stop", "sessions/list"},
		[]string{"session.read", "session.write"},
	)
	target, sender := env.createSession(t), env.createSession(t)
	ctx := t.Context()
	if err := env.sessions.Stop(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	assertHostStopFacts(t, env, target.ID, "human", 1)
	guarded := promptHostAPIParams(target.ID, env.workspaceID, "stop-actor-refuse")
	guarded.RefuseIfStoppedBy = []string{"human"}
	guarded.WhenBusy = extensioncontract.PromptWhenBusyQueue
	_, err := env.call(t, promptTestExtension, "sessions/prompt", guarded)
	assertPromptHostError(t, err, HostAPIInvalidParamsCode, "session_stopped")
	assertHostPromptState(t, env, guarded, session.PromptAdmissionUnknown, "", "")
	if calls := env.driver.promptCalls(); len(calls) != 0 {
		t.Fatalf("refusal started a prompt: %+v", calls)
	}

	restart := promptHostAPIParams(target.ID, env.workspaceID, "stop-actor-restart")
	submitHostPrompt(t, env, restart)
	assertHostStopFacts(t, env, target.ID, "human", 1)
	if err := env.sessions.Stop(session.WithActingSession(ctx, sender.ID), target.ID); err != nil {
		t.Fatal(err)
	}
	assertHostStopFacts(t, env, target.ID, "agent_session", 2)
	allowed := promptHostAPIParams(target.ID, env.workspaceID, "stop-actor-allow")
	allowed.RefuseIfStoppedBy = guarded.RefuseIfStoppedBy
	allowed.WhenBusy = extensioncontract.PromptWhenBusyQueue
	if result := submitHostPrompt(t, env, allowed); result.TurnID == "" {
		t.Fatalf("agent-stopped session did not start: %+v", result)
	}
	_, err = env.call(t, promptTestExtension, "sessions/stop", map[string]string{
		"workspace_id": env.workspaceID, "session_id": target.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertHostStopFacts(t, env, target.ID, "extension:"+promptTestExtension, 3)
}

func assertHostStopFacts(t *testing.T, env *hostAPITestEnv, id, actor string, seq int64) {
	t.Helper()
	infos, err := env.registry.ListSessions(t.Context(), storepkg.SessionListQuery{
		ID: id, ReadScope: storepkg.ReadScope{ProfileID: storepkg.DefaultProfileID},
	})
	if err != nil || len(infos) != 1 || infos[0].StopActor != actor || infos[0].StopSeq != seq {
		t.Fatalf("durable stop facts = %+v, %v; want %s at %d", infos, err, actor, seq)
	}
	value, err := env.call(t, promptTestExtension, "sessions/list", map[string]string{"workspace": env.workspaceID})
	if err != nil {
		t.Fatal(err)
	}
	var summaries []hostAPISessionSummary
	decodeResult(t, value, &summaries)
	for _, summary := range summaries {
		if summary.ID == id && summary.StoppedBy == actor && summary.StopSeq == seq {
			return
		}
	}
	t.Fatalf("sessions/list = %+v; want %s stopped by %s at %d", summaries, id, actor, seq)
}

// IT-010. Drive the persistent session lifecycle and observe provider notification routing and coalescing.
func TestHostAPIIntegrationSessionChangedLifecycle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, activity, reason string
		state                  session.RestartState
	}{
		{
			"Should notify subscribers when a pending restart expires",
			"failed", "interruption_too_old", session.RestartStateInterrupted,
		},
		{
			"Should notify subscribers when a turn completed during shutdown",
			"idle", "", session.RestartStateIdle,
		},
		{
			"Should notify subscribers when the operator stops the daemon",
			"failed", "operator_stop", session.RestartStateInterrupted,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			env := newPromptAdmissionHostAPIEnv(t)
			expired := tc.reason == "interruption_too_old"
			restart := tc.reason != "operator_stop"
			if expired {
				env.sessions.SetRestartPolicy(env.currentTime().Add(25*time.Hour), time.Time{}, false)
			}
			target := env.createSession(t)
			started := holdHostAPIPrompts(env)
			capture := &sessionNoticeProcess{frames: make(chan extensioncontract.SessionChangedNotification, 32)}
			startSessionNoticeManager(t, env, capture)
			annotateNoticeSession(t, env, target.ID, "subscriber")
			stream, err := env.sessions.Prompt(ctx, target.ID, "Run until restart")
			if err != nil {
				t.Fatal(err)
			}
			held := testutil.Receive(t, "running prompt", 5*time.Second, started)
			if err := env.sessions.PrepareDaemonShutdown(ctx, restart); err != nil {
				completeHeldHostPrompt(held)
				t.Fatal(err)
			}
			if tc.state == session.RestartStateIdle {
				completeHeldHostPrompt(held)
			} else {
				held.events <- acp.AgentEvent{
					Type: acp.EventTypeDone, TurnID: held.request.TurnID, PromptStopReason: acp.PromptStopReasonCancelled,
				}
				close(held.events)
			}
			drainAgentEvents(stream)
			cause, detail := session.DaemonShutdownStopCause(restart)
			if err := env.sessions.StopWithCause(
				session.WithDaemonStopActor(ctx),
				target.ID,
				cause,
				detail,
			); err != nil {
				t.Fatal(err)
			}
			notice := nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
				return frame.StoppedBy == "daemon" && frame.StopSeq == 1 && frame.Restart != nil
			})
			if notice.Restart.InterruptionID == "" || notice.Restart.TurnID != held.request.TurnID {
				t.Fatalf("shutdown interruption = %+v", notice.Restart)
			}
			if restart {
				if notice.Restart.State != session.RestartStateContinuing || notice.Activity != "working" ||
					notice.LastProviderError != "" {
					t.Fatalf("pending restart notice = %+v, restart = %+v", notice, notice.Restart)
				}
				if ok, err := env.sessions.HasPendingRestart(ctx, target.ID); err != nil || ok != expired {
					t.Fatalf("pending restart = %t, %v, want %t", ok, err, expired)
				}
				var wantErr error
				if expired {
					wantErr = session.ErrRestartContinuationSkipped
				}
				if ok, err := env.sessions.QualifyRestartContinuation(ctx, target.ID); ok || !errors.Is(err, wantErr) {
					t.Fatalf("restart qualification = %t, %v, want false, %v", ok, err, wantErr)
				}
				notice = nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
					return frame.Revision > notice.Revision && frame.StopSeq == notice.StopSeq &&
						frame.Restart != nil && frame.Restart.State == tc.state
				})
			}
			if notice.StoppedBy != "daemon" || notice.Activity != tc.activity ||
				notice.LastProviderError != tc.reason ||
				notice.Restart.State != tc.state ||
				notice.Restart.Reason != tc.reason {
				t.Fatalf("restart decision notice = %+v, restart = %+v", notice, notice.Restart)
			}
		})
	}
	t.Run("Should report an idle daemon stop to subscribers", func(t *testing.T) {
		t.Parallel()
		env := newPromptAdmissionHostAPIEnv(t)
		target := env.createSession(t)
		capture := &sessionNoticeProcess{frames: make(chan extensioncontract.SessionChangedNotification, 32)}
		startSessionNoticeManager(t, env, capture)
		annotateNoticeSession(t, env, target.ID, "subscriber")
		if err := env.sessions.StopWithCause(t.Context(), target.ID, session.CauseShutdown, "restart"); err != nil {
			t.Fatal(err)
		}
		frame := nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
			return frame.StopSeq == 1 && frame.StoppedBy == "daemon" && frame.Activity == "idle"
		})
		if frame.LastProviderError != "" {
			t.Fatalf("idle shutdown notice = %+v", frame)
		}
	})
	env := newPromptAdmissionHostAPIEnv(t)
	target := env.createSession(t)
	started := holdHostAPIPrompts(env)
	capture := &sessionNoticeProcess{
		frames:    make(chan extensioncontract.SessionChangedNotification, 32),
		blockNext: make(chan sessionNoticeGate, 1),
	}
	manager := startSessionNoticeManager(t, env, capture)
	annotateNoticeSession(t, env, target.ID, "subscriber")

	params := promptHostAPIParams(target.ID, env.workspaceID, "session-changed")
	params.Wait = extensioncontract.PromptWaitAdmission
	submitHostPrompt(t, env, params)
	held := testutil.Receive(t, "running prompt", 5*time.Second, started)
	first := nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
		return frame.Activity == "working" && frame.Turn != nil
	})
	if first.Turn.ID != held.request.TurnID || first.Turn.State != "running" {
		t.Fatalf("started notice = %+v, want turn %s", first, held.request.TurnID)
	}
	completeHeldHostPrompt(held)
	nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
		return frame.Activity == "idle" && frame.Turn != nil && frame.Turn.State == "completed"
	})

	block := sessionNoticeGate{entered: make(chan struct{}), release: make(chan struct{})}
	capture.blockNext <- block
	env.sessions.PublishSessionCatalogChanged(t.Context(), target.ID)
	testutil.Receive(t, "blocked subscriber", 5*time.Second, block.entered)
	for range 50 {
		env.sessions.PublishSessionCatalogChanged(t.Context(), target.ID)
	}
	if err := env.sessions.Stop(t.Context(), target.ID); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	pending := len(manager.sessionChanges.pending)
	manager.mu.Unlock()
	close(block.release)
	if pending != 1 {
		t.Fatalf("coalescing retained %d pending notices for one session", pending)
	}
	stopped := nextSessionNotice(t, capture, func(frame extensioncontract.SessionChangedNotification) bool {
		return frame.Activity == "stopped" && frame.StopSeq == 1
	})
	if stopped.StoppedBy != "human" || stopped.Turn == nil || stopped.Turn.ID != first.Turn.ID {
		t.Fatalf("stopped notice = %+v", stopped)
	}
	if _, err := env.sessions.Archive(t.Context(), env.workspaceID, target.ID); err != nil {
		t.Fatal(err)
	}
	nextSessionNotice(
		t,
		capture,
		func(frame extensioncontract.SessionChangedNotification) bool { return frame.Archived },
	)
	if err := env.sessions.Delete(t.Context(), target.ID); err != nil {
		t.Fatal(err)
	}
	deleted := nextSessionNotice(
		t,
		capture,
		func(frame extensioncontract.SessionChangedNotification) bool { return frame.Deleted },
	)
	if deleted.Turn == nil || deleted.Turn.ID != first.Turn.ID || deleted.StopSeq != 1 {
		t.Fatalf("deleted notice = %+v", deleted)
	}
	assertSessionSubscriberScope(t, env, manager)
}

type sessionNoticeGate struct {
	entered chan struct{}
	release chan struct{}
}

type sessionNoticeProcess struct {
	processHandle
	frames    chan extensioncontract.SessionChangedNotification
	blockNext chan sessionNoticeGate
}

func (p *sessionNoticeProcess) Notify(ctx context.Context, method string, params any) error {
	if method != "sessions/changed" {
		return fmt.Errorf("unexpected notification method %s", method)
	}
	frame, ok := params.(extensioncontract.SessionChangedNotification)
	if !ok {
		return fmt.Errorf("unexpected notification payload %T", params)
	}
	select {
	case gate := <-p.blockNext:
		close(gate.entered)
		select {
		case <-gate.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	default:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case p.frames <- frame:
		return nil
	}
}

func startSessionNoticeManager(t *testing.T, env *hostAPITestEnv, capture *sessionNoticeProcess) *Manager {
	t.Helper()
	manager := NewManager(nil)
	ctx, cancel := context.WithCancel(t.Context())
	manager.started, manager.lifecycleCtx = true, ctx
	manager.extensions = map[string]*managedExtension{
		"subscriber": {
			key: GlobalInstanceKey("subscriber"), active: true, process: capture,
			info:       ExtensionInfo{Capabilities: CapabilitiesConfig{Provides: []string{"session.subscriber"}}},
			initialize: &subprocess.InitializeResponse{ImplementedMethods: []string{"sessions/changed"}},
		},
		"no-subscription": {
			key: GlobalInstanceKey("no-subscription"), active: true,
			process:    &sessionNoticeProcess{frames: make(chan extensioncontract.SessionChangedNotification, 8)},
			initialize: &subprocess.InitializeResponse{ImplementedMethods: []string{"sessions/changed"}},
		},
	}
	env.sessions.SetExtensionSessionCatalogObserver(func(event session.CatalogEvent) {
		manager.QueueSessionChange(env.sessions, event)
	})
	t.Cleanup(func() {
		env.sessions.SetExtensionSessionCatalogObserver(nil)
		cancel()
		manager.wg.Wait()
	})
	return manager
}

func annotateNoticeSession(t *testing.T, env *hostAPITestEnv, id, namespace string) {
	t.Helper()
	if err := env.registry.CompareAndSetSessionAnnotation(t.Context(), storepkg.SessionAnnotationUpdate{
		SessionID: id, WorkspaceID: env.workspaceID, ProfileID: storepkg.DefaultProfileID, Namespace: namespace,
		Annotation: &storepkg.SessionAnnotation{Namespace: namespace, Key: "roster", Kind: "member", Name: id},
	}); err != nil {
		t.Fatal(err)
	}
}

func nextSessionNotice(
	t *testing.T, p *sessionNoticeProcess, match func(extensioncontract.SessionChangedNotification) bool,
) extensioncontract.SessionChangedNotification {
	t.Helper()
	for {
		frame := testutil.Receive(t, "session change notification", 5*time.Second, p.frames)
		if match(frame) {
			return frame
		}
	}
}

func assertSessionSubscriberScope(t *testing.T, env *hostAPITestEnv, manager *Manager) {
	t.Helper()
	for _, namespace := range []string{"other-namespace", "no-subscription"} {
		other := env.createSession(t)
		annotateNoticeSession(t, env, other.ID, namespace)
		env.sessions.PublishSessionCatalogChanged(t.Context(), other.ID)
	}
	manager.wg.Wait()
	for _, provider := range manager.extensions {
		select {
		case unexpected := <-noticeFrames(t, provider.process):
			t.Fatalf("unscoped notification = %+v", unexpected)
		default:
		}
	}
}

func noticeFrames(t *testing.T, process processHandle) <-chan extensioncontract.SessionChangedNotification {
	t.Helper()
	p, ok := process.(*sessionNoticeProcess)
	if !ok {
		t.Fatalf("unexpected session subscriber process %T", process)
	}
	return p.frames
}

// IT-009. This Host API boundary exercises production checkout operations against real Git and SQLite.
func TestHostAPIIntegrationExtensionWorktreeFacts(t *testing.T) {
	t.Parallel()
	t.Run("Should check the managed landing branch independently of the root", func(t *testing.T) {
		t.Parallel()
		env, service, git := setupHostWorktreeFacts(t)
		create := func(name, owner string) *worktree.Worktree {
			t.Helper()
			item, err := service.Create(
				t.Context(),
				env.workspaceID,
				worktree.CreateOptions{ProfileID: storepkg.DefaultProfileID, Name: name, ExtensionOwner: owner},
			)
			if err != nil {
				t.Fatal(err)
			}
			return item
		}
		landing := create("integration", "")
		item := create("builder", "checkout-provider")
		// Keep this branch at the landing HEAD so ancestry cannot cause the refusal.
		git(item.Path, "push", "origin", "HEAD:refs/heads/"+item.Branch)
		target := extensioncontract.WorktreesRemoveParams{
			WorkspaceID: env.workspaceID,
			WorktreeID:  item.ID,
			LandedIn:    &extensioncontract.WorktreeLandedIn{WorktreeID: landing.ID},
		}
		_, err := env.call(t, "checkout-provider", "worktrees/remove", target)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)

		env.grant("swarm", []string{"worktrees/remove"}, []string{"session.write"})
		builder := create("swarm-builder", "swarm")
		git(builder.Path, "commit", "--allow-empty", "-m", "swarm slice")
		git(builder.Path, "push", "origin", "HEAD:refs/heads/"+builder.Branch)
		target.WorktreeID = builder.ID
		_, err = env.call(t, "swarm", "worktrees/remove", target)
		assertPromptHostError(t, err, HostAPIInvalidParamsCode, "worktree_unmerged")
		git(landing.Path, "merge", "--no-ff", "-m", "merge slice", builder.Branch)
		value, err := env.call(t, "swarm", "worktrees/remove", target)
		if err != nil || value != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
			t.Fatalf("remove integrated checkout = %+v, %v", value, err)
		}
	})
	env, service, git := setupHostWorktreeFacts(t)
	item, err := service.Create(t.Context(), env.workspaceID, worktree.CreateOptions{
		ProfileID: storepkg.DefaultProfileID, Name: "extension-checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	target := extensioncontract.WorktreesRemoveParams{WorkspaceID: env.workspaceID, WorktreeID: item.ID}
	seedWorktreeOwner(t, env, item)
	assertWorktreeRefusal(t, env, target, "worktree_session_active")
	setHostWorktreeSessionState(t, env, item, string(session.StateStopped))
	assertWorktreeRefusal(t, env, target, "worktree_session_bound")
	if _, err := env.registry.SetSessionArchived(
		t.Context(),
		env.workspaceID,
		"worktree-owner-"+item.ID,
		true,
	); err != nil {
		t.Fatal(err)
	}
	assertUnreadableWorktreeRefusal(t, env, git, item, target)
	if err := os.WriteFile(filepath.Join(item.Path, "member.txt"), []byte("member work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertWorktreeRefusal(t, env, target, "worktree_dirty_requires_force")
	_, err = env.call(t, "checkout-provider", "worktrees/remove", map[string]any{
		"workspace_id": env.workspaceID, "worktree_id": item.ID, "force": true,
	})
	assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	git(item.Path, "add", "member.txt")
	git(item.Path, "commit", "-m", "member")
	assertWorktreeRefusal(t, env, target, "worktree_unpushed_requires_force")

	git(item.Path, "push", "origin", "HEAD:refs/heads/"+item.Branch)
	assertHostWorktreeFacts(t, env, item)
	target.LandedIn = &extensioncontract.WorktreeLandedIn{SessionID: "missing-landing-session"}
	assertWorktreeRefusal(t, env, target, "worktree_safety_check_failed")
	target.LandedIn.SessionID = "landing-session"
	assertWorktreeRefusal(t, env, target, "worktree_unmerged")
	git(env.workspace.RootDir, "merge", "--ff-only", item.Branch)
	value, err := env.call(t, "checkout-provider", "worktrees/remove", target)
	if err != nil || value != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
		t.Fatalf("remove landed worktree = %+v, error = %v", value, err)
	}
	if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed working copy remains: %v", err)
	}
}

func setupHostWorktreeFacts(t *testing.T) (*hostAPITestEnv, *worktree.Service, func(string, ...string) string) {
	t.Helper()
	env := newHostAPITestEnv(t)
	runner, err := worktree.NewRealGitRunner(0)
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		stdout, stderr, err := runner.Run(t.Context(), dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, stderr)
		}
		return strings.TrimSpace(string(stdout))
	}
	root, remote := env.workspace.RootDir, t.TempDir()
	git(root, "init", "-b", "main")
	git(root, "config", "user.name", "Compozy Integration")
	git(root, "config", "user.email", "integration@compozy.test")
	git(root, "commit", "--allow-empty", "-m", "initial")
	git(remote, "init", "--bare", "-b", "main")
	git(root, "remote", "add", "origin", remote)
	git(root, "push", "-u", "origin", "main")
	service := worktree.NewService(env.registry.WorktreeStore(), runner,
		worktree.WithWorkspaceResolver(hostWorktreeResolver{
			workspace: worktree.Workspace{ID: env.workspaceID, Root: root, Name: env.workspace.Name},
		}),
		worktree.WithConfig(compozyconfig.DefaultWorktreesConfig(), t.TempDir()),
		worktree.WithSessionGuard(hostWorktreeGuard{env: env}),
	)
	t.Cleanup(service.Close)
	WithHostAPIWorktrees(service, env.registry)(env.handler)
	env.grant(
		"checkout-provider",
		[]string{"worktrees/get", "worktrees/remove"},
		[]string{"session.read", "session.write"},
	)
	return env, service, git
}

type hostWorktreeResolver struct{ workspace worktree.Workspace }

func (r hostWorktreeResolver) ResolveWorktreeWorkspace(context.Context, string, string) (worktree.Workspace, error) {
	return r.workspace, nil
}

func (r hostWorktreeResolver) ListWorktreeWorkspaces(context.Context) ([]worktree.Workspace, error) {
	return []worktree.Workspace{r.workspace}, nil
}

type hostWorktreeGuard struct{ env *hostAPITestEnv }

func (g hostWorktreeGuard) HasActiveSession(ctx context.Context, workspace, id string) (bool, error) {
	return g.env.registry.HasActiveWorktreeSession(ctx, workspace, id)
}

func (g hostWorktreeGuard) ActiveSessionWorktrees(ctx context.Context) (map[string]bool, error) {
	return g.env.registry.ActiveSessionWorktrees(ctx)
}

func (g hostWorktreeGuard) HasUnarchivedSession(ctx context.Context, workspace, id string) (bool, error) {
	return g.env.registry.HasUnarchivedWorktreeSession(ctx, workspace, id)
}

func (g hostWorktreeGuard) LandingSessionWorktree(ctx context.Context, workspace, profile, id string) (string, error) {
	rows, err := g.env.registry.ListSessions(ctx, storepkg.SessionListQuery{
		ID: id, WorkspaceID: workspace, ReadScope: storepkg.ReadScope{ProfileID: profile},
	})
	if err != nil {
		return "", err
	}
	if len(rows) != 1 {
		return "", worktree.ErrNotFound
	}
	return rows[0].WorktreeID, nil
}

func seedWorktreeOwner(t *testing.T, env *hostAPITestEnv, item *worktree.Worktree) {
	t.Helper()
	lead := storepkg.SessionInfo{
		ID: "landing-session", ProfileID: storepkg.DefaultProfileID, WorkspaceID: env.workspaceID,
		State: string(session.StateActive), SessionType: string(session.SessionTypeUser), AgentName: "coder",
		RuntimeStatus: storepkg.SessionRuntimeUnbound,
	}
	owner := lead
	owner.ID, owner.WorktreeID = "worktree-owner-"+item.ID, item.ID
	owner.InitiatorKind, owner.InitiatorID = "extension", "checkout-provider"
	owner.Annotation = &storepkg.SessionAnnotation{
		Namespace: owner.InitiatorID,
		Key:       "group",
		Kind:      "member",
		Name:      "worker",
	}
	owner.AnnotationIntent = fmt.Sprintf(`{"intent":{"worktree_id":%q}}`, item.ID)
	for _, info := range []*storepkg.SessionInfo{&lead, &owner} {
		if err := env.registry.RegisterSession(t.Context(), info); err != nil {
			t.Fatal(err)
		}
	}
}

func setHostWorktreeSessionState(t *testing.T, env *hostAPITestEnv, item *worktree.Worktree, state string) {
	t.Helper()
	if err := env.registry.UpdateSessionState(t.Context(), storepkg.SessionStateUpdate{
		ID: "worktree-owner-" + item.ID, State: state,
	}); err != nil {
		t.Fatalf("update %s session state: %v", item.ID, err)
	}
}

func assertHostWorktreeFacts(t *testing.T, env *hostAPITestEnv, item *worktree.Worktree) {
	t.Helper()
	value, err := env.call(t, "checkout-provider", "worktrees/get", extensioncontract.WorktreesGetParams{
		WorkspaceID: env.workspaceID, WorktreeID: item.ID,
	})
	facts, ok := value.(extensioncontract.WorktreesGetResult)
	if err != nil || !ok || facts.Ahead != 1 || facts.ChangedFiles != 0 || !facts.ExistsOnRemote ||
		facts.BaseCommit != item.CreatedHead || facts.Branch != item.Branch {
		t.Fatalf("checkout facts = %+v, error = %v", value, err)
	}
}

func assertWorktreeRefusal(
	t *testing.T, env *hostAPITestEnv, target extensioncontract.WorktreesRemoveParams, code string,
) {
	t.Helper()
	_, err := env.call(t, "checkout-provider", "worktrees/remove", target)
	assertPromptHostError(t, err, HostAPIInvalidParamsCode, code)
}

// IT-009. Existing safe removal allows a committed, published branch when landed_in is omitted.
func TestHostAPIIntegrationWorktreeRemovalWithoutLanding(t *testing.T) {
	t.Parallel()
	env, service, git := setupHostWorktreeFacts(t)
	item, err := service.Create(t.Context(), env.workspaceID, worktree.CreateOptions{
		ProfileID: storepkg.DefaultProfileID, Name: "published-checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	git(item.Path, "commit", "--allow-empty", "-m", "published but unmerged")
	git(item.Path, "push", "origin", "HEAD:refs/heads/"+item.Branch)
	seedWorktreeOwner(t, env, item)
	setHostWorktreeSessionState(t, env, item, string(session.StateStopped))
	if _, err := env.registry.SetSessionArchived(
		t.Context(),
		env.workspaceID,
		"worktree-owner-"+item.ID,
		true,
	); err != nil {
		t.Fatal(err)
	}
	target := extensioncontract.WorktreesRemoveParams{WorkspaceID: env.workspaceID, WorktreeID: item.ID}
	env.grant("different-provider", []string{"worktrees/remove"}, []string{"session.write"})
	_, err = env.call(t, "different-provider", "worktrees/remove", target)
	assertPromptHostError(t, err, HostAPINotFoundCode, "worktree_not_found")
	value, err := env.call(t, "checkout-provider", "worktrees/remove", target)
	if err != nil || value != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
		t.Fatalf("remove published worktree = %+v, error = %v", value, err)
	}
	if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed working copy remains: %v", err)
	}
}

func assertUnreadableWorktreeRefusal(
	t *testing.T, env *hostAPITestEnv, git func(string, ...string) string,
	item *worktree.Worktree, target extensioncontract.WorktreesRemoveParams,
) {
	t.Helper()
	git(item.Path, "read-tree", "HEAD")
	index := filepath.Join(item.GitDir, "index")
	original, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, []byte("corrupt index"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertWorktreeRefusal(t, env, target, "worktree_status_unreadable")
	if err := os.WriteFile(index, original, 0o600); err != nil {
		t.Fatal(err)
	}
}
