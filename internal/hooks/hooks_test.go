package hooks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNewHooksCreatesEmptyStartedRegistry(t *testing.T) {
	t.Parallel()

	hooks := newTestHooks(t)
	if hooks.snapshot == nil {
		t.Fatal("snapshot = nil, want initialized map")
	}
	if len(hooks.snapshot) != 0 {
		t.Fatalf("len(snapshot) = %d, want 0", len(hooks.snapshot))
	}
	if hooks.pool == nil {
		t.Fatal("pool = nil, want initialized pool")
	}
	if !hooks.pool.started {
		t.Fatal("pool.started = false, want true")
	}
	if got := hooks.version.Load(); got != 0 {
		t.Fatalf("version = %d, want 0", got)
	}
}

func TestHooksRebuildPopulatesSnapshot(t *testing.T) {
	t.Parallel()

	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "native-post-create",
				Event:        HookSessionPostCreate,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
			},
		}),
		WithConfigDeclarations([]HookDecl{
			testSubprocessDecl("config-input", HookInputPreSubmit),
		}),
		WithAgentDeclarations([]HookDecl{
			testSubprocessDecl("agent-message", HookMessageEnd),
		}),
		WithSkillDeclarations([]HookDecl{
			func() HookDecl {
				decl := testSubprocessDecl("skill-tool", HookToolPostCall)
				decl.SkillSource = HookSkillSourceUser
				return decl
			}(),
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"native-post-create": NewNativeExecutor(func(context.Context, RegisteredHook, []byte) ([]byte, error) {
				return nil, nil
			}),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	if got := len(hooks.snapshot[HookSessionPostCreate]); got != 1 {
		t.Fatalf("len(snapshot[session.post_create]) = %d, want 1", got)
	}
	if got := len(hooks.snapshot[HookInputPreSubmit]); got != 1 {
		t.Fatalf("len(snapshot[input.pre_submit]) = %d, want 1", got)
	}
	if got := len(hooks.snapshot[HookMessageEnd]); got != 1 {
		t.Fatalf("len(snapshot[message.end]) = %d, want 1", got)
	}
	if got := len(hooks.snapshot[HookToolPostCall]); got != 1 {
		t.Fatalf("len(snapshot[tool.post_call]) = %d, want 1", got)
	}
	if got := hooks.version.Load(); got != 1 {
		t.Fatalf("version = %d, want 1", got)
	}

	if hooks.snapshot[HookSessionPostCreate][0].Source != HookSourceNative {
		t.Fatalf("native source = %q, want %q", hooks.snapshot[HookSessionPostCreate][0].Source, HookSourceNative)
	}
	if hooks.snapshot[HookToolPostCall][0].Decl.SkillSource != HookSkillSourceUser {
		t.Fatalf(
			"skill source = %q, want %q",
			hooks.snapshot[HookToolPostCall][0].Decl.SkillSource,
			HookSkillSourceUser,
		)
	}
}

func TestHooksRebuildInvalidDeclarationKeepsOldSnapshot(t *testing.T) {
	t.Parallel()

	configDecls := []HookDecl{testSubprocessDecl("valid-input", HookInputPreSubmit)}
	hooks := newTestHooks(
		t,
		WithConfigDeclarationProvider(func(context.Context) ([]HookDecl, error) {
			return cloneHookDecls(configDecls), nil
		}),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("initial Rebuild() error = %v, want nil", err)
	}

	beforeVersion := hooks.version.Load()
	beforeFingerprint := hooks.fingerprint
	beforeHook := hooks.snapshot[HookInputPreSubmit][0]

	configDecls = []HookDecl{
		{
			Name:    "invalid-sync-delta",
			Event:   HookMessageDelta,
			Mode:    HookModeSync,
			Command: "/bin/sh",
			Args:    []string{"-c", "printf '{}'"},
		},
	}

	err := hooks.Rebuild(t.Context())
	if err == nil {
		t.Fatal("Rebuild() error = nil, want non-nil")
	}
	if hooks.version.Load() != beforeVersion {
		t.Fatalf("version = %d, want %d", hooks.version.Load(), beforeVersion)
	}
	if hooks.fingerprint != beforeFingerprint {
		t.Fatal("fingerprint changed after failed rebuild")
	}
	if hooks.snapshot[HookInputPreSubmit][0] != beforeHook {
		t.Fatal("snapshot changed after failed rebuild")
	}
}

func TestHooksRebuildUnchangedSkipsSwap(t *testing.T) {
	t.Parallel()

	decls := []HookDecl{testSubprocessDecl("stable-input", HookInputPreSubmit)}
	hooks := newTestHooks(t, WithConfigDeclarations(decls))
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("first Rebuild() error = %v, want nil", err)
	}

	beforeVersion := hooks.version.Load()
	beforeHook := hooks.snapshot[HookInputPreSubmit][0]

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("second Rebuild() error = %v, want nil", err)
	}

	if hooks.version.Load() != beforeVersion {
		t.Fatalf("version = %d, want %d", hooks.version.Load(), beforeVersion)
	}
	if hooks.snapshot[HookInputPreSubmit][0] != beforeHook {
		t.Fatal("snapshot swapped for unchanged declarations")
	}
}

func TestHooksRebuildBumpsVersionOnSwap(t *testing.T) {
	t.Parallel()

	configDecls := []HookDecl{testSubprocessDecl("v1-input", HookInputPreSubmit)}
	hooks := newTestHooks(
		t,
		WithConfigDeclarationProvider(func(context.Context) ([]HookDecl, error) {
			return cloneHookDecls(configDecls), nil
		}),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("first Rebuild() error = %v, want nil", err)
	}

	configDecls = []HookDecl{testSubprocessDecl("v2-input", HookInputPreSubmit)}
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("second Rebuild() error = %v, want nil", err)
	}

	if got := hooks.version.Load(); got != 2 {
		t.Fatalf("version = %d, want 2", got)
	}
	if hooks.snapshot[HookInputPreSubmit][0].Name != "v2-input" {
		t.Fatalf("snapshot hook = %q, want %q", hooks.snapshot[HookInputPreSubmit][0].Name, "v2-input")
	}

	profiled := testSubprocessDecl("v2-input", HookInputPreSubmit)
	profiled = profiled.WithPlacement("profile-marketing", nil)
	configDecls = []HookDecl{profiled}
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("profile-owner Rebuild() error = %v, want nil", err)
	}

	if got, want := hooks.version.Load(), int64(3); got != want {
		t.Fatalf("version = %d, want %d", got, want)
	}
	if got, want := hooks.snapshot[HookInputPreSubmit][0].ProfileID, "profile-marketing"; got != want {
		t.Fatalf("snapshot profile = %q, want %q", got, want)
	}
}

func TestHooksConcurrentRebuildAndDispatch(t *testing.T) {
	declsA := []HookDecl{
		{
			Name:         "native-a",
			Event:        HookInputPreSubmit,
			Mode:         HookModeSync,
			ExecutorKind: HookExecutorNative,
		},
	}
	declsB := []HookDecl{
		{
			Name:         "native-a",
			Event:        HookInputPreSubmit,
			Mode:         HookModeSync,
			ExecutorKind: HookExecutorNative,
		},
		{
			Name:         "native-b",
			Event:        HookInputPreSubmit,
			Mode:         HookModeSync,
			Priority:     200,
			PrioritySet:  true,
			ExecutorKind: HookExecutorNative,
		},
	}

	var seq atomic.Int64
	hooks := newTestHooks(
		t,
		WithNativeDeclarationProvider(func(context.Context) ([]HookDecl, error) {
			if seq.Add(1)%2 == 0 {
				return cloneHookDecls(declsA), nil
			}
			return cloneHookDecls(declsB), nil
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"native-a": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, payload InputPreSubmitPayload) (InputPreSubmitPatch, error) {
					return InputPreSubmitPatch{Message: new(payload.Message + "a")}, nil
				},
			),
			"native-b": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, payload InputPreSubmitPayload) (InputPreSubmitPatch, error) {
					return InputPreSubmitPatch{Message: new(payload.Message + "b")}, nil
				},
			),
		})),
	)

	var wg sync.WaitGroup
	errCh := make(chan error, 16)

	for range 2 {
		wg.Go(func() {
			for range 100 {
				if err := hooks.Rebuild(t.Context()); err != nil {
					errCh <- err
					return
				}
			}
		})
	}

	for range 4 {
		wg.Go(func() {
			for range 100 {
				if _, err := hooks.DispatchInputPreSubmit(t.Context(), InputPreSubmitPayload{
					Event:   HookInputPreSubmit,
					Message: "seed-",
				}); err != nil {
					errCh <- err
					return
				}
			}
		})
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent hooks operation error = %v, want nil", err)
		}
	}
}

func TestDispatchInputPreSubmitRejectsNilHooksAndContext(t *testing.T) {
	t.Parallel()

	payload := InputPreSubmitPayload{
		Event:   HookInputPreSubmit,
		Message: "seed",
	}

	var nilHooks *Hooks
	if _, err := nilHooks.DispatchInputPreSubmit(
		t.Context(),
		payload,
	); err == nil ||
		!strings.Contains(err.Error(), "dispatcher is nil") {
		t.Fatalf("DispatchInputPreSubmit(nil hooks) error = %v, want nil dispatcher detail", err)
	}

	hooks := newTestHooks(t, WithConfigDeclarations([]HookDecl{
		testSubprocessDecl("input-hook", HookInputPreSubmit),
	}))
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}
	if _, err := hooks.DispatchInputPreSubmit(
		nilTestContext(),
		payload,
	); err == nil ||
		!strings.Contains(err.Error(), "dispatch context is nil") {
		t.Fatalf("DispatchInputPreSubmit(nil context) error = %v, want nil context detail", err)
	}
}

func nilTestContext() context.Context {
	var ctx context.Context
	return ctx
}

func TestDispatchInputPreSubmitReturnsOriginalPayloadWhenNoHooksMatch(t *testing.T) {
	t.Parallel()

	hooks := newTestHooks(t)
	payload := InputPreSubmitPayload{
		Event:   HookInputPreSubmit,
		Message: "unchanged",
	}

	got, err := hooks.DispatchInputPreSubmit(t.Context(), payload)
	if err != nil {
		t.Fatalf("DispatchInputPreSubmit() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(got, payload) {
		t.Fatalf("DispatchInputPreSubmit() = %#v, want %#v", got, payload)
	}
}

func TestDispatchMethodsSmokeNoHooks(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		run  func(context.Context, *Hooks) error
	}{
		{
			name: "Should dispatch session.pre_create without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchSessionPreCreate(
					ctx,
					SessionPreCreatePayload{Event: HookSessionPreCreate},
				)
				return err
			},
		},
		{
			name: "Should dispatch session.post_create without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchSessionPostCreate(
					ctx,
					SessionPostCreatePayload{Event: HookSessionPostCreate},
				)
				return err
			},
		},
		{
			name: "Should dispatch session.pre_resume without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchSessionPreResume(
					ctx,
					SessionPreResumePayload{Event: HookSessionPreResume},
				)
				return err
			},
		},
		{
			name: "Should dispatch session.post_resume without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchSessionPostResume(
					ctx,
					SessionPostResumePayload{Event: HookSessionPostResume},
				)
				return err
			},
		},
		{
			name: "Should dispatch session.pre_stop without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchSessionPreStop(
					ctx,
					SessionPreStopPayload{Event: HookSessionPreStop},
				)
				return err
			},
		},
		{
			name: "Should dispatch session.post_stop without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchSessionPostStop(
					ctx,
					SessionPostStopPayload{Event: HookSessionPostStop},
				)
				return err
			},
		},
		{
			name: "Should dispatch input.pre_submit without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchInputPreSubmit(
					ctx,
					InputPreSubmitPayload{Event: HookInputPreSubmit},
				)
				return err
			},
		},
		{
			name: "Should dispatch prompt.post_assemble without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchPromptPostAssemble(
					ctx,
					PromptPayload{Event: HookPromptPostAssemble},
				)
				return err
			},
		},
		{
			name: "Should dispatch event.pre_record without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchEventPreRecord(
					ctx,
					EventPreRecordPayload{Event: HookEventPreRecord},
				)
				return err
			},
		},
		{
			name: "Should dispatch event.post_record without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchEventPostRecord(
					ctx,
					EventPostRecordPayload{Event: HookEventPostRecord},
				)
				return err
			},
		},
		{
			name: "Should dispatch agent.pre_start without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchAgentPreStart(
					ctx,
					AgentPreStartPayload{Event: HookAgentPreStart},
				)
				return err
			},
		},
		{
			name: "Should dispatch agent.spawned without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchAgentSpawned(
					ctx,
					AgentSpawnedPayload{Event: HookAgentSpawned},
				)
				return err
			},
		},
		{
			name: "Should dispatch agent.crashed without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchAgentCrashed(
					ctx,
					AgentCrashedPayload{Event: HookAgentCrashed},
				)
				return err
			},
		},
		{
			name: "Should dispatch agent.stopped without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchAgentStopped(
					ctx,
					AgentStoppedPayload{Event: HookAgentStopped},
				)
				return err
			},
		},
		{
			name: "Should dispatch turn.start without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchTurnStart(ctx, TurnStartPayload{Event: HookTurnStart})
				return err
			},
		},
		{
			name: "Should dispatch turn.end without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchTurnEnd(ctx, TurnEndPayload{Event: HookTurnEnd})
				return err
			},
		},
		{
			name: "Should dispatch message.start without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchMessageStart(
					ctx,
					MessageStartPayload{Event: HookMessageStart},
				)
				return err
			},
		},
		{
			name: "Should dispatch message.delta without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchMessageDelta(
					ctx,
					MessageDeltaPayload{Event: HookMessageDelta},
				)
				return err
			},
		},
		{
			name: "Should dispatch message.end without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchMessageEnd(
					ctx,
					MessageEndPayload{Event: HookMessageEnd},
				)
				return err
			},
		},
		{
			name: "Should dispatch session.message_persisted without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchSessionMessagePersisted(
					ctx,
					SessionMessagePersistedPayload{Event: HookSessionMessagePersisted},
				)
				return err
			},
		},
		{
			name: "Should dispatch tool.pre_call without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchToolPreCall(
					ctx,
					ToolPreCallPayload{Event: HookToolPreCall},
				)
				return err
			},
		},
		{
			name: "Should dispatch tool.post_call without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchToolPostCall(
					ctx,
					ToolPostCallPayload{Event: HookToolPostCall},
				)
				return err
			},
		},
		{
			name: "Should dispatch tool.post_error without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchToolPostError(
					ctx,
					ToolPostErrorPayload{Event: HookToolPostError},
				)
				return err
			},
		},
		{
			name: "Should dispatch permission.request without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchPermissionRequest(
					ctx,
					PermissionRequestPayload{Event: HookPermissionRequest},
				)
				return err
			},
		},
		{
			name: "Should dispatch permission.resolved without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchPermissionResolved(
					ctx,
					PermissionResolvedPayload{Event: HookPermissionResolved},
				)
				return err
			},
		},
		{
			name: "Should dispatch permission.denied without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchPermissionDenied(
					ctx,
					PermissionDeniedPayload{Event: HookPermissionDenied},
				)
				return err
			},
		},
		{
			name: "Should dispatch context.pre_compact without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchContextPreCompact(
					ctx,
					ContextPreCompactPayload{Event: HookContextPreCompact},
				)
				return err
			},
		},
		{
			name: "Should dispatch context.post_compact without hooks",
			run: func(ctx context.Context, hooks *Hooks) error {
				_, err := hooks.DispatchContextPostCompact(
					ctx,
					ContextPostCompactPayload{Event: HookContextPostCompact},
				)
				return err
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			hooks := newTestHooks(t)
			if err := tc.run(t.Context(), hooks); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
		})
	}
}

func TestDispatchInputPreSubmitAppliesMatchingHooksInOrder(t *testing.T) {
	t.Parallel()

	var seen []string
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "append-a",
				Event:        HookInputPreSubmit,
				Mode:         HookModeSync,
				Priority:     200,
				PrioritySet:  true,
				ExecutorKind: HookExecutorNative,
			},
			{
				Name:         "append-b",
				Event:        HookInputPreSubmit,
				Mode:         HookModeSync,
				Priority:     100,
				PrioritySet:  true,
				ExecutorKind: HookExecutorNative,
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"append-a": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, payload InputPreSubmitPayload) (InputPreSubmitPatch, error) {
					seen = append(seen, payload.Message)
					return InputPreSubmitPatch{Message: new(payload.Message + "a")}, nil
				},
			),
			"append-b": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, payload InputPreSubmitPayload) (InputPreSubmitPatch, error) {
					seen = append(seen, payload.Message)
					return InputPreSubmitPatch{Message: new(payload.Message + "b")}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	wantAttachments := []InputAttachmentMetadata{{
		ID: "att_readonly", Name: "input.png", MIME: "image/png", Bytes: 12, Kind: "image",
	}}
	result, err := hooks.DispatchInputPreSubmit(t.Context(), InputPreSubmitPayload{
		Event:       HookInputPreSubmit,
		Message:     "seed-",
		Attachments: wantAttachments,
	})
	if err != nil {
		t.Fatalf("DispatchInputPreSubmit() error = %v, want nil", err)
	}
	if result.Message != "seed-ab" {
		t.Fatalf("result.Message = %q, want %q", result.Message, "seed-ab")
	}
	if !reflect.DeepEqual(result.Attachments, wantAttachments) {
		t.Fatalf("result.Attachments = %#v, want %#v", result.Attachments, wantAttachments)
	}
	if got, want := len(seen), 2; got != want {
		t.Fatalf("len(seen) = %d, want %d", got, want)
	}
	if seen[0] != "seed-" || seen[1] != "seed-a" {
		t.Fatalf("seen = %#v, want [seed- seed-a]", seen)
	}

	t.Run("Should execute only declarations owned by the payload profile", func(t *testing.T) {
		t.Parallel()

		var executed []string
		profileHooks := newTestHooks(
			t,
			WithNativeDeclarations([]HookDecl{
				{
					Name:          "default-profile",
					HookPlacement: &HookPlacement{ProfileID: "profile-default"},
					Event:         HookInputPreSubmit,
					Mode:          HookModeSync,
					ExecutorKind:  HookExecutorNative,
				},
				{
					Name:          "marketing-profile",
					HookPlacement: &HookPlacement{ProfileID: "profile-marketing"},
					Event:         HookInputPreSubmit,
					Mode:          HookModeSync,
					ExecutorKind:  HookExecutorNative,
				},
				{
					Name:          "default-execution",
					HookPlacement: &HookPlacement{ProfileID: "profile-default"},
					Event:         HookLoopExecutionPreClaim,
					Mode:          HookModeSync,
					ExecutorKind:  HookExecutorNative,
				},
				{
					Name:          "marketing-execution",
					HookPlacement: &HookPlacement{ProfileID: "profile-marketing"},
					Event:         HookLoopExecutionPreClaim,
					Mode:          HookModeSync,
					ExecutorKind:  HookExecutorNative,
				},
			}),
			WithExecutorResolver(testExecutorResolver(map[string]Executor{
				"default-profile": NewTypedNativeExecutor(
					func(context.Context, RegisteredHook, InputPreSubmitPayload) (InputPreSubmitPatch, error) {
						executed = append(executed, "default")
						return InputPreSubmitPatch{}, nil
					},
				),
				"marketing-profile": NewTypedNativeExecutor(
					func(context.Context, RegisteredHook, InputPreSubmitPayload) (InputPreSubmitPatch, error) {
						executed = append(executed, "marketing")
						return InputPreSubmitPatch{}, nil
					},
				),
				"default-execution": NewTypedNativeExecutor(
					func(context.Context, RegisteredHook, LoopExecutionPreClaimPayload) (LoopExecutionPreClaimPatch, error) {
						executed = append(executed, "default-execution")
						return LoopExecutionPreClaimPatch{}, nil
					},
				),
				"marketing-execution": NewTypedNativeExecutor(
					func(context.Context, RegisteredHook, LoopExecutionPreClaimPayload) (LoopExecutionPreClaimPatch, error) {
						executed = append(executed, "marketing-execution")
						return LoopExecutionPreClaimPatch{}, nil
					},
				),
			})),
		)
		if err := profileHooks.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}
		if _, err := profileHooks.DispatchInputPreSubmit(t.Context(), InputPreSubmitPayload{
			Event:     HookInputPreSubmit,
			ProfileID: "profile-marketing",
		}); err != nil {
			t.Fatalf("DispatchInputPreSubmit() error = %v", err)
		}
		if !reflect.DeepEqual(executed, []string{"marketing"}) {
			t.Fatalf("executed hooks = %#v, want only marketing", executed)
		}
		if _, err := profileHooks.DispatchLoopExecutionPreClaim(t.Context(), LoopExecutionPreClaimPayload{
			Event:       HookLoopExecutionPreClaim,
			ProfileID:   "profile-marketing",
			WorkspaceID: "ws-marketing",
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionPreClaim() error = %v", err)
		}
		if !reflect.DeepEqual(executed, []string{"marketing", "marketing-execution"}) {
			t.Fatalf("executed hooks = %#v, want marketing input and execution hooks", executed)
		}
	})
}

// Invariant: only unscoped hooks receive the anonymous restart totals.
func TestDaemonRestartObservation(t *testing.T) {
	t.Parallel()
	received := make(chan []byte, 2)
	executor := NewNativeExecutor(func(_ context.Context, hook RegisteredHook, payload []byte) ([]byte, error) {
		if hook.Name != "all" {
			t.Errorf("unexpected restart recipient: %s", hook.Name)
		}
		received <- append([]byte(nil), payload...)
		return []byte(`{}`), nil
	})
	runtime := newTestHooks(t, WithNativeDeclarations([]HookDecl{
		{Name: "all", Event: HookDaemonRestartSettled, Mode: HookModeAsync, ExecutorKind: HookExecutorNative},
		{
			Name:          "scoped",
			HookPlacement: &HookPlacement{ProfileID: "profile-a"},
			Event:         HookDaemonRestartSettled,
			Mode:          HookModeAsync,
			ExecutorKind:  HookExecutorNative,
		},
	}), WithExecutorResolver(testExecutorResolver(map[string]Executor{"all": executor, "scoped": executor})))
	if err := runtime.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := runtime.DispatchDaemonRestartSettled(t.Context(), DaemonRestartSettledPayload{
		RestartID: "rst-observe", Kind: "crash", PayloadBase: PayloadBase{Timestamp: time.Unix(1, 0).UTC()},
		Counts: DaemonRestartCounts{Pending: 1},
	}); err != nil {
		t.Fatal(err)
	}
	runtime.Close()
	if len(received) != 1 {
		t.Fatalf("received %d payloads, want only the unscoped one", len(received))
	}
	var payload map[string]any
	if err := json.Unmarshal(<-received, &payload); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"event":      "daemon.restart_settled",
		"timestamp":  "1970-01-01T00:00:01Z",
		"restart_id": "rst-observe",
		"kind":       "crash",
		"counts": map[string]any{
			"pending":    1.0,
			"continued":  0.0,
			"needs_you":  0.0,
			"ended":      0.0,
			"reopened":   0.0,
			"relaunched": 0.0,
		},
	}
	if !reflect.DeepEqual(payload, want) {
		t.Fatalf("unscoped restart payload = %+v, want %+v", payload, want)
	}
}

// Invariant: a hook of one profile runs for each event of that profile, also when no session caused the event.
func TestProfileHooksRunForEventsWithoutASession(t *testing.T) {
	t.Parallel()

	const owner = "profile-marketing"
	for _, tc := range []struct {
		event    HookEvent
		dispatch func(context.Context, *Hooks) error
	}{
		{event: HookWorktreePreRemove, dispatch: func(ctx context.Context, hooks *Hooks) error {
			_, err := hooks.DispatchWorktreePreRemove(ctx, WorktreePreRemovePayload{
				Worktree: WorktreeContext{ProfileID: owner, WorkspaceID: "ws-1"},
			})
			return err
		}},
		{event: HookWindowManagerWindowOpened, dispatch: func(ctx context.Context, hooks *Hooks) error {
			_, err := hooks.DispatchWindowManagerWindowOpened(
				ctx, WindowManagerPayload{ProfileID: owner, WorkspaceID: "ws-1"},
			)
			return err
		}},
		{event: HookRemotePushSent, dispatch: func(ctx context.Context, hooks *Hooks) error {
			_, err := hooks.DispatchRemotePushSent(ctx, RemotePushPayload{ProfileID: owner})
			return err
		}},
		{event: HookAgentSoulSnapshotResolved, dispatch: func(ctx context.Context, hooks *Hooks) error {
			_, err := hooks.DispatchAgentSoulSnapshotResolved(ctx, AgentSoulSnapshotResolvedPayload{ProfileID: owner})
			return err
		}},
		{event: HookAgentSoulMutationAfter, dispatch: func(ctx context.Context, hooks *Hooks) error {
			_, err := hooks.DispatchAgentSoulMutationAfter(ctx, AgentSoulMutationAfterPayload{ProfileID: owner})
			return err
		}},
		{event: HookAgentHeartbeatPolicyResolved, dispatch: func(ctx context.Context, hooks *Hooks) error {
			_, err := hooks.DispatchAgentHeartbeatPolicyResolved(
				ctx, AgentHeartbeatPolicyResolvedPayload{ProfileID: owner},
			)
			return err
		}},
	} {
		t.Run("Should run the hook of the owner for "+tc.event.String(), func(t *testing.T) {
			t.Parallel()
			seen := make(chan string, 2)
			executor := NewNativeExecutor(func(_ context.Context, hook RegisteredHook, _ []byte) ([]byte, error) {
				seen <- hook.ProfileID
				return []byte(`{}`), nil
			})
			hooks := newTestHooks(
				t,
				WithNativeDeclarations([]HookDecl{
					{
						Name: "marketing", HookPlacement: &HookPlacement{ProfileID: owner},
						Event: tc.event, Mode: HookModeAsync, ExecutorKind: HookExecutorNative,
					},
					{
						Name: "engineering", HookPlacement: &HookPlacement{ProfileID: "profile-engineering"},
						Event: tc.event, Mode: HookModeAsync, ExecutorKind: HookExecutorNative,
					},
				}),
				WithExecutorResolver(testExecutorResolver(map[string]Executor{
					"marketing": executor, "engineering": executor,
				})),
			)
			if err := hooks.Rebuild(t.Context()); err != nil {
				t.Fatalf("Rebuild() error = %v", err)
			}
			if err := tc.dispatch(t.Context(), hooks); err != nil {
				t.Fatalf("dispatch %s error = %v", tc.event, err)
			}
			hooks.Close()
			close(seen)
			var owners []string
			for profileID := range seen {
				owners = append(owners, profileID)
			}
			if !reflect.DeepEqual(owners, []string{owner}) {
				t.Fatalf("hooks ran for profiles %q, want only %q", owners, owner)
			}
		})
	}
}

func TestDispatchSessionPreCreateAppliesPatch(t *testing.T) {
	t.Parallel()

	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "session-precreate",
				Event:        HookSessionPreCreate,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{AgentName: "codex"},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"session-precreate": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ SessionPreCreatePayload) (SessionCreatePatch, error) {
					name := "renamed"
					workspace := "/tmp/next"
					return SessionCreatePatch{
						SessionName: &name,
						Workspace:   &workspace,
					}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	result, err := hooks.DispatchSessionPreCreate(t.Context(), SessionPreCreatePayload{
		Event:       HookSessionPreCreate,
		AgentName:   "codex",
		SessionName: "old",
		Workspace:   "/tmp/old",
	})
	if err != nil {
		t.Fatalf("DispatchSessionPreCreate() error = %v, want nil", err)
	}
	if result.SessionName != "renamed" {
		t.Fatalf("result.SessionName = %q, want %q", result.SessionName, "renamed")
	}
	if result.Workspace != "/tmp/next" {
		t.Fatalf("result.Workspace = %q, want %q", result.Workspace, "/tmp/next")
	}
}

func TestDispatchSessionLifecycleRejectsWorkspacePatchBeforeLaterHooks(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		event    HookEvent
		dispatch func(context.Context, *Hooks, SessionLifecyclePayload) (SessionLifecyclePayload, error)
	}{
		{
			name:  "Should isolate pre-resume hooks from an immutable workspace patch",
			event: HookSessionPreResume,
			dispatch: func(
				ctx context.Context,
				hooks *Hooks,
				payload SessionLifecyclePayload,
			) (SessionLifecyclePayload, error) {
				return hooks.DispatchSessionPreResume(ctx, payload)
			},
		},
		{
			name:  "Should isolate pre-stop hooks from an immutable workspace patch",
			event: HookSessionPreStop,
			dispatch: func(
				ctx context.Context,
				hooks *Hooks,
				payload SessionLifecyclePayload,
			) (SessionLifecyclePayload, error) {
				return hooks.DispatchSessionPreStop(ctx, payload)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			const originalWorkspaceID = "ws-session-lifecycle-original"
			const originalWorkspace = "/workspace/original"
			laterSyncPayload := make(chan SessionLifecyclePayload, 1)
			asyncPayload := make(chan SessionLifecyclePayload, 1)
			hooks := newTestHooks(
				t,
				WithNativeDeclarations([]HookDecl{
					{
						Name:         "patch-workspace",
						Event:        tc.event,
						Mode:         HookModeSync,
						Priority:     300,
						PrioritySet:  true,
						ExecutorKind: HookExecutorNative,
					},
					{
						Name:         "observe-sync",
						Event:        tc.event,
						Mode:         HookModeSync,
						Priority:     200,
						PrioritySet:  true,
						ExecutorKind: HookExecutorNative,
					},
					{
						Name:         "observe-async",
						Event:        tc.event,
						Mode:         HookModeAsync,
						ExecutorKind: HookExecutorNative,
					},
				}),
				WithExecutorResolver(testExecutorResolver(map[string]Executor{
					"patch-workspace": NewTypedNativeExecutor(
						func(
							_ context.Context,
							_ RegisteredHook,
							_ SessionLifecyclePayload,
						) (SessionCreatePatch, error) {
							patchedWorkspaceID := "ws-session-lifecycle-patched"
							patchedWorkspace := "/workspace/patched"
							return SessionCreatePatch{
								WorkspaceID: &patchedWorkspaceID,
								Workspace:   &patchedWorkspace,
							}, nil
						},
					),
					"observe-sync": NewTypedNativeExecutor(
						func(
							_ context.Context,
							_ RegisteredHook,
							payload SessionLifecyclePayload,
						) (SessionCreatePatch, error) {
							laterSyncPayload <- payload
							return SessionCreatePatch{}, nil
						},
					),
					"observe-async": NewTypedNativeExecutor(
						func(
							_ context.Context,
							_ RegisteredHook,
							payload SessionLifecyclePayload,
						) (SessionCreatePatch, error) {
							asyncPayload <- payload
							return SessionCreatePatch{}, nil
						},
					),
				})),
			)
			if err := hooks.Rebuild(t.Context()); err != nil {
				t.Fatalf("Rebuild() error = %v", err)
			}

			result, err := tc.dispatch(t.Context(), hooks, SessionLifecyclePayload{
				Event:       tc.event,
				SessionID:   "sess-session-lifecycle",
				WorkspaceID: originalWorkspaceID,
				Workspace:   originalWorkspace,
			})
			if err != nil {
				t.Fatalf("Dispatch(%s) error = %v", tc.event, err)
			}
			assertImmutableSessionWorkspacePayload(t, "result", result, originalWorkspaceID, originalWorkspace)
			select {
			case payload := <-laterSyncPayload:
				assertImmutableSessionWorkspacePayload(
					t,
					"later sync hook",
					payload,
					originalWorkspaceID,
					originalWorkspace,
				)
			case <-t.Context().Done():
				t.Fatalf("later sync hook did not run: %v", t.Context().Err())
			}
			select {
			case payload := <-asyncPayload:
				assertImmutableSessionWorkspacePayload(
					t,
					"async hook",
					payload,
					originalWorkspaceID,
					originalWorkspace,
				)
			case <-t.Context().Done():
				t.Fatalf("async hook did not run: %v", t.Context().Err())
			}
		})
	}
}

func assertImmutableSessionWorkspacePayload(
	t *testing.T,
	label string,
	payload SessionLifecyclePayload,
	wantWorkspaceID string,
	wantWorkspace string,
) {
	t.Helper()
	if payload.WorkspaceID != wantWorkspaceID || payload.Workspace != wantWorkspace {
		t.Fatalf(
			"%s workspace = {%q %q}, want {%q %q}",
			label,
			payload.WorkspaceID,
			payload.Workspace,
			wantWorkspaceID,
			wantWorkspace,
		)
	}
}

func TestRequiredToolGatewayScope(t *testing.T) {
	t.Parallel()
	decl := HookDecl{
		Name:         "block-provider",
		Event:        HookToolPreCall,
		Mode:         HookModeSync,
		Required:     true,
		ExecutorKind: HookExecutorNative,
		Matcher:      HookMatcher{WorkspaceID: "project-a", AgentName: "coder", ToolID: "Write"},
	}
	extension := decl
	extension.Name = "block-extension"
	extension.Matcher = HookMatcher{WorkspaceID: "project-b", ToolID: "ext__sample__*"}
	deny := NewTypedNativeExecutor(
		func(context.Context, RegisteredHook, ToolPreCallPayload) (ToolCallPatch, error) {
			return ToolCallPatch{Deny: true}, nil
		})
	hooks := newTestHooks(t, WithNativeDeclarations([]HookDecl{decl, extension}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{decl.Name: deny, extension.Name: deny})))
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !hooks.RequiresToolGateway(SessionContext{WorkspaceID: "project-a", AgentName: "coder"}) {
		t.Fatal("the matching session must use provider callbacks")
	}
	if hooks.RequiresToolGateway(SessionContext{WorkspaceID: "project-b", AgentName: "coder"}) ||
		hooks.RequiresToolGateway(SessionContext{WorkspaceID: "project-a", AgentName: "author"}) {
		t.Fatal("the hook policy crossed a session boundary")
	}
}

func TestDispatchToolPreCallRemoteCaller(t *testing.T) {
	t.Parallel()
	t.Run("Should isolate the caller from changes inside a native callback", func(t *testing.T) {
		t.Parallel()
		const name = "observe-origin"
		called := false
		hooks := newTestHooks(
			t,
			WithNativeDeclarations(
				[]HookDecl{
					{
						Name:         name,
						Event:        HookToolPreCall,
						Mode:         HookModeSync,
						ExecutorKind: HookExecutorNative,
						Required:     true,
					},
				},
			),
			WithExecutorResolver(testExecutorResolver(map[string]Executor{
				name: NewTypedNativeExecutor(
					func(_ context.Context, _ RegisteredHook, payload ToolPreCallPayload) (ToolCallPatch, error) {
						called = true
						payload.RemoteCaller.SessionID = "replacement"
						return ToolCallPatch{}, nil
					},
				),
			})),
		)
		if err := hooks.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}
		result, err := hooks.DispatchToolPreCall(
			t.Context(),
			ToolPreCallPayload{
				Event:        HookToolPreCall,
				ToolID:       "compozy__write",
				RemoteCaller: &ToolRemoteCaller{SessionID: "source"},
			},
		)
		if err != nil || !called || result.RemoteCaller == nil || result.RemoteCaller.SessionID != "source" {
			t.Fatalf("called=%t caller=%+v err=%v", called, result.RemoteCaller, err)
		}
	})
}

func TestDispatchToolPreCallReturnsDenyError(t *testing.T) {
	t.Parallel()

	t.Run("Should return a deny error when tool pre call explicitly blocks execution", func(t *testing.T) {
		t.Parallel()

		hooks := newTestHooks(
			t,
			WithNativeDeclarations([]HookDecl{{
				Name:         "tool-pre",
				Event:        HookToolPreCall,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher: HookMatcher{
					ToolID: "compozy__write",
				},
			}}),
			WithExecutorResolver(testExecutorResolver(map[string]Executor{
				"tool-pre": NewTypedNativeExecutor(
					func(_ context.Context, _ RegisteredHook, payload ToolPreCallPayload) (ToolCallPatch, error) {
						if payload.ToolID != "compozy__write" {
							t.Fatalf("payload.ToolID = %q, want compozy__write", payload.ToolID)
						}
						return ToolCallPatch{
							Deny:       true,
							DenyReason: "policy",
						}, nil
					},
				),
			})),
		)

		if err := hooks.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v, want nil", err)
		}

		result, err := hooks.DispatchToolPreCall(t.Context(), ToolPreCallPayload{
			Event:  HookToolPreCall,
			ToolID: "compozy__write",
		})
		if err == nil {
			t.Fatal("DispatchToolPreCall() error = nil, want deny error")
		}
		if !strings.Contains(err.Error(), "denied: policy") {
			t.Fatalf("DispatchToolPreCall() error = %q, want deny reason", err)
		}
		if result.ToolID != "compozy__write" {
			t.Fatalf("result.ToolID = %q, want original tool id", result.ToolID)
		}
	})
}

func TestDispatchPromptPostAssembleAppliesPatch(t *testing.T) {
	t.Parallel()

	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "prompt-post-assemble",
				Event:        HookPromptPostAssemble,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{InputClass: "chat"},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"prompt-post-assemble": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ PromptPayload) (PromptPatch, error) {
					prompt := "patched"
					return PromptPatch{
						Prompt: &prompt,
						ContextBlocks: []ContextBlock{
							{Kind: "note", Text: "ctx", Metadata: map[string]string{"k": "v"}},
						},
					}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	result, err := hooks.DispatchPromptPostAssemble(t.Context(), PromptPayload{
		Event:      HookPromptPostAssemble,
		InputClass: "chat",
		Prompt:     "original",
	})
	if err != nil {
		t.Fatalf("DispatchPromptPostAssemble() error = %v, want nil", err)
	}
	if result.Prompt != "patched" {
		t.Fatalf("result.Prompt = %q, want %q", result.Prompt, "patched")
	}
	if got := len(result.ContextBlocks); got != 1 {
		t.Fatalf("len(result.ContextBlocks) = %d, want 1", got)
	}
	if result.ContextBlocks[0].Metadata["k"] != "v" {
		t.Fatalf("metadata = %#v, want key k", result.ContextBlocks[0].Metadata)
	}
}

func TestDispatchEventPreRecordRunsAsyncHook(t *testing.T) {
	t.Parallel()

	called := make(chan string, 1)
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "event-observer",
				Event:        HookEventPreRecord,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{ACPEventType: "agent_message"},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"event-observer": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, payload EventPreRecordPayload) (EventPreRecordPatch, error) {
					called <- payload.RecordType
					return EventPreRecordPatch{}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	if _, err := hooks.DispatchEventPreRecord(t.Context(), EventPreRecordPayload{
		Event:      HookEventPreRecord,
		RecordType: "agent_message",
	}); err != nil {
		t.Fatalf("DispatchEventPreRecord() error = %v, want nil", err)
	}

	select {
	case got := <-called:
		if got != "agent_message" {
			t.Fatalf("async event payload = %q, want %q", got, "agent_message")
		}
	case <-time.After(time.Second):
		t.Fatal("async event hook was not called")
	}
}

func TestDispatchAsyncEventPanicDoesNotAffectSyncToolChain(t *testing.T) {
	t.Parallel()

	asyncStarted := make(chan struct{})
	syncCalled := false
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "panic-event",
				Event:        HookEventPostRecord,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
			},
			{
				Name:         "sync-tool",
				Event:        HookToolPreCall,
				Mode:         HookModeSync,
				Required:     true,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{ToolID: "compozy__read"},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"panic-event": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ EventPostRecordPayload) (EventPostRecordPatch, error) {
					close(asyncStarted)
					panic("aut17 async boom")
				},
			),
			"sync-tool": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ ToolPreCallPayload) (ToolCallPatch, error) {
					syncCalled = true
					return ToolCallPatch{ToolID: new("compozy__write"), ToolInput: []byte(`{"aut17":true}`)}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	if _, err := hooks.DispatchEventPostRecord(t.Context(), EventPostRecordPayload{
		Event:      HookEventPostRecord,
		RecordType: "agent_message",
	}); err != nil {
		t.Fatalf("DispatchEventPostRecord() error = %v, want nil", err)
	}
	select {
	case <-asyncStarted:
	case <-time.After(time.Second):
		t.Fatal("async event hook did not start")
	}

	result, err := hooks.DispatchToolPreCall(t.Context(), ToolPreCallPayload{
		Event:  HookToolPreCall,
		ToolID: "compozy__read",
	})
	if err != nil {
		t.Fatalf("DispatchToolPreCall() error = %v, want nil", err)
	}
	if !syncCalled {
		t.Fatal("sync tool hook was not called")
	}
	if result.ToolID != "compozy__write" || string(result.ToolInput) != `{"aut17":true}` {
		t.Fatalf("result = %#v, want sync tool patch after async panic", result)
	}
}

func TestDispatchEventPreRecordAsyncHookUsesParentCancellation(t *testing.T) {
	t.Parallel()

	canceled := make(chan error, 1)
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "event-observer",
				Event:        HookEventPreRecord,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"event-observer": NewTypedNativeExecutor(
				func(ctx context.Context, _ RegisteredHook, _ EventPreRecordPayload) (EventPreRecordPatch, error) {
					<-ctx.Done()
					canceled <- ctx.Err()
					return EventPreRecordPatch{}, ctx.Err()
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	if _, err := hooks.DispatchEventPreRecord(ctx, EventPreRecordPayload{
		Event:      HookEventPreRecord,
		RecordType: "agent_message",
	}); err != nil {
		t.Fatalf("DispatchEventPreRecord() error = %v, want nil", err)
	}
	cancel()

	select {
	case err := <-canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("async hook ctx err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("async hook did not observe parent cancellation")
	}
}

func TestDispatchInputPreSubmitSkipsAsyncHooksWhenSyncPhaseDoesNotSucceed(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name         string
		required     bool
		syncExecutor func(context.Context, RegisteredHook, InputPreSubmitPayload) (InputPreSubmitPatch, error)
		wantErr      string
	}{
		{
			name: "Should skip async hooks after a sync deny",
			syncExecutor: func(_ context.Context, _ RegisteredHook, _ InputPreSubmitPayload) (InputPreSubmitPatch, error) {
				return InputPreSubmitPatch{
					Deny: true, DenyReason: "blocked",
				}, nil
			},
			wantErr: "denied: blocked",
		},
		{
			name:     "Should skip async hooks after a sync failure",
			required: true,
			syncExecutor: func(_ context.Context, _ RegisteredHook, _ InputPreSubmitPayload) (InputPreSubmitPatch, error) {
				return InputPreSubmitPatch{}, errors.New("sync hook failed")
			},
			wantErr: "sync hook failed",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			asyncCalled := make(chan struct{}, 1)
			hooks := newTestHooks(
				t,
				WithNativeDeclarations([]HookDecl{
					{
						Name:         "sync-input",
						Event:        HookInputPreSubmit,
						Mode:         HookModeSync,
						Required:     tc.required,
						ExecutorKind: HookExecutorNative,
					},
					{
						Name:         "async-input",
						Event:        HookInputPreSubmit,
						Mode:         HookModeAsync,
						ExecutorKind: HookExecutorNative,
					},
				}),
				WithExecutorResolver(testExecutorResolver(map[string]Executor{
					"sync-input": NewTypedNativeExecutor(tc.syncExecutor),
					"async-input": NewTypedNativeExecutor(
						func(_ context.Context, _ RegisteredHook, _ InputPreSubmitPayload) (InputPreSubmitPatch, error) {
							asyncCalled <- struct{}{}
							return InputPreSubmitPatch{}, nil
						},
					),
				})),
			)

			if err := hooks.Rebuild(t.Context()); err != nil {
				t.Fatalf("Rebuild() error = %v, want nil", err)
			}

			_, err := hooks.DispatchInputPreSubmit(t.Context(), InputPreSubmitPayload{
				Event:   HookInputPreSubmit,
				Message: "seed",
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("DispatchInputPreSubmit() error = %v, want detail %q", err, tc.wantErr)
			}

			select {
			case <-asyncCalled:
				t.Fatal("async hook ran after sync phase did not succeed")
			case <-time.After(100 * time.Millisecond):
			}
		})
	}
}

func TestDispatchAgentHooksApplyPatches(t *testing.T) {
	t.Parallel()

	spawned := make(chan struct{}, 1)
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "agent-prestart",
				Event:        HookAgentPreStart,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{AgentName: "codex"},
			},
			{
				Name:         "agent-spawned",
				Event:        HookAgentSpawned,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{AgentName: "codex"},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"agent-prestart": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ AgentPreStartPayload) (AgentStartPatch, error) {
					command := "/bin/next"
					cwd := "/tmp/next"
					return AgentStartPatch{
						Command: &command,
						Args:    []string{"--next"},
						Cwd:     &cwd,
					}, nil
				},
			),
			"agent-spawned": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ AgentSpawnedPayload) (AgentSpawnedPatch, error) {
					spawned <- struct{}{}
					return AgentSpawnedPatch{}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	preStart, err := hooks.DispatchAgentPreStart(t.Context(), AgentPreStartPayload{
		Event:     HookAgentPreStart,
		AgentName: "codex",
		Command:   "/bin/original",
		Cwd:       "/tmp/original",
	})
	if err != nil {
		t.Fatalf("DispatchAgentPreStart() error = %v, want nil", err)
	}
	if preStart.Command != "/bin/next" {
		t.Fatalf("preStart.Command = %q, want %q", preStart.Command, "/bin/next")
	}
	if preStart.Cwd != "/tmp/next" {
		t.Fatalf("preStart.Cwd = %q, want %q", preStart.Cwd, "/tmp/next")
	}
	if got := len(preStart.Args); got != 1 {
		t.Fatalf("len(preStart.Args) = %d, want 1", got)
	}

	if _, err := hooks.DispatchAgentSpawned(t.Context(), AgentSpawnedPayload{
		Event:     HookAgentSpawned,
		AgentName: "codex",
	}); err != nil {
		t.Fatalf("DispatchAgentSpawned() error = %v, want nil", err)
	}

	select {
	case <-spawned:
	case <-time.After(time.Second):
		t.Fatal("spawned hook was not called")
	}
}

func TestDispatchTurnAndMessageHooksApplyPatches(t *testing.T) {
	t.Parallel()

	turnCalled := make(chan struct{}, 1)
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "turn-start",
				Event:        HookTurnStart,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{InputClass: "chat"},
			},
			{
				Name:         "message-start",
				Event:        HookMessageStart,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{MessageRole: "assistant"},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"turn-start": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ TurnStartPayload) (TurnStartPatch, error) {
					turnCalled <- struct{}{}
					return TurnStartPatch{}, nil
				},
			),
			"message-start": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ MessageStartPayload) (MessageStartPatch, error) {
					role := "tool"
					delta := "replacement"
					text := "patched"
					return MessageStartPatch{
						Role:      &role,
						DeltaType: &delta,
						Text:      &text,
					}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	if _, err := hooks.DispatchTurnStart(t.Context(), TurnStartPayload{
		Event:      HookTurnStart,
		InputClass: "chat",
	}); err != nil {
		t.Fatalf("DispatchTurnStart() error = %v, want nil", err)
	}
	select {
	case <-turnCalled:
	case <-time.After(time.Second):
		t.Fatal("turn-start hook was not called")
	}

	result, err := hooks.DispatchMessageStart(t.Context(), MessageStartPayload{
		Event: HookMessageStart,
		Role:  "assistant",
	})
	if err != nil {
		t.Fatalf("DispatchMessageStart() error = %v, want nil", err)
	}
	if result.Role != "tool" || result.DeltaType != "replacement" || result.Text != "patched" {
		t.Fatalf("message result = %#v, want patched role/delta/text", result)
	}
}

func TestDispatchToolHooksApplyPatches(t *testing.T) {
	t.Parallel()

	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "tool-pre",
				Event:        HookToolPreCall,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{ToolID: "compozy__read"},
			},
			{
				Name:         "tool-post",
				Event:        HookToolPostCall,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{ToolID: "compozy__read"},
			},
			{
				Name:         "tool-error",
				Event:        HookToolPostError,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{ToolID: "compozy__read"},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"tool-pre": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ ToolPreCallPayload) (ToolCallPatch, error) {
					id := "compozy__write"
					readOnly := false
					return ToolCallPatch{
						ToolID:    &id,
						ReadOnly:  &readOnly,
						ToolInput: []byte(`{"patched":true}`),
					}, nil
				},
			),
			"tool-post": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ ToolPostCallPayload) (ToolResultPatch, error) {
					title := "patched-result"
					return ToolResultPatch{
						Title:      &title,
						ToolResult: []byte(`{"ok":true}`),
					}, nil
				},
			),
			"tool-error": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ ToolPostErrorPayload) (ToolPostErrorPatch, error) {
					title := "patched-error"
					errText := "patched failure"
					return ToolPostErrorPatch{
						Title: &title,
						Error: &errText,
					}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	pre, err := hooks.DispatchToolPreCall(t.Context(), ToolPreCallPayload{
		Event:  HookToolPreCall,
		ToolID: "compozy__read",
	})
	if err != nil {
		t.Fatalf("DispatchToolPreCall() error = %v, want nil", err)
	}
	if pre.ToolID != "compozy__write" || pre.ReadOnly {
		t.Fatalf("pre = %#v, want patched tool identity", pre)
	}
	if string(pre.ToolInput) != `{"patched":true}` {
		t.Fatalf("pre.ToolInput = %s, want patched json", pre.ToolInput)
	}

	post, err := hooks.DispatchToolPostCall(t.Context(), ToolPostCallPayload{
		Event:  HookToolPostCall,
		ToolID: "compozy__read",
	})
	if err != nil {
		t.Fatalf("DispatchToolPostCall() error = %v, want nil", err)
	}
	if post.Title != "patched-result" || string(post.ToolResult) != `{"ok":true}` {
		t.Fatalf("post = %#v, want patched title/result", post)
	}

	postErr, err := hooks.DispatchToolPostError(t.Context(), ToolPostErrorPayload{
		Event:  HookToolPostError,
		ToolID: "compozy__read",
	})
	if err != nil {
		t.Fatalf("DispatchToolPostError() error = %v, want nil", err)
	}
	if postErr.Title != "patched-error" || postErr.Error != "patched failure" {
		t.Fatalf("postErr = %#v, want patched title/error", postErr)
	}
}

func TestDispatchPermissionAndContextHooksApplyPatches(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver held and executed states without arguments", func(t *testing.T) {
		t.Parallel()
		for _, event := range []HookEvent{HookApprovalHeld, HookApprovalExecuted} {
			received := make(chan ApprovalObservationPayload, 1)
			observer := newTestHooks(t, WithNativeDeclarations([]HookDecl{{
				Name: "approval-observer", Event: event, Mode: HookModeAsync, ExecutorKind: HookExecutorNative,
				Matcher: HookMatcher{ToolName: "compozy__terminal_exec"},
			}}), WithExecutorResolver(testExecutorResolver(map[string]Executor{
				"approval-observer": NewTypedNativeExecutor(
					func(_ context.Context, _ RegisteredHook, p ApprovalObservationPayload) (ApprovalObservationPatch, error) {
						received <- p
						return ApprovalObservationPatch{}, nil
					},
				),
			})))
			if err := observer.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			request := ApprovalObservationPayload{
				Event: event, ApprovalID: "apr_example",
				ToolID: "compozy__terminal_exec", ApprovalStatus: "pending",
			}
			if event == HookApprovalExecuted {
				request.ApprovalStatus, request.ExecutionStatus = "approved", "completed"
			}
			if err := observer.DispatchApprovalObservation(t.Context(), request); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-received:
				if got.Event != event || got.ApprovalID != request.ApprovalID ||
					got.ExecutionStatus != request.ExecutionStatus {
					t.Fatalf("approval event: %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("the observer did not receive the approval event")
			}
		}
	})
	t.Run("Should observe uncertainty for the matching tool", func(t *testing.T) {
		t.Parallel()
		received := make(chan OperationUncertainPayload, 1)
		observer := newTestHooks(t, WithNativeDeclarations([]HookDecl{
			{
				Name:         "operation-observer",
				Event:        HookOperationUncertain,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{ToolName: "compozy__terminal_exec"},
			},
		}), WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"operation-observer": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, p OperationUncertainPayload) (OperationUncertainPatch, error) {
					received <- p
					return OperationUncertainPatch{}, nil
				},
			),
		})))
		if err := observer.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := observer.DispatchOperationUncertain(t.Context(), OperationUncertainPayload{
			Event:       HookOperationUncertain,
			OperationID: "op-example",
			ToolID:      "compozy__terminal_exec",
			ReadTool:    "read",
		}); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-received:
			if got.OperationID != "op-example" || got.ReadTool != "read" {
				t.Fatalf("operation: %+v", got)
			}
		case <-time.After(time.Second):
			t.Fatal("observer did not receive the operation")
		}
	})
	t.Run("Should observe a review for the matching tool without a decision patch", func(t *testing.T) {
		t.Parallel()
		received := make(chan PermissionReviewedPayload, 1)
		observer := newTestHooks(t, WithNativeDeclarations([]HookDecl{
			{
				Name:         "review-observer",
				Event:        HookPermissionReviewed,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{ToolName: "compozy__terminal_exec"},
			},
		}), WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"review-observer": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, p PermissionReviewedPayload) (PermissionReviewedPatch, error) {
					received <- p
					return PermissionReviewedPatch{}, nil
				},
			),
		})))
		if err := observer.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := observer.DispatchPermissionReviewed(t.Context(), PermissionReviewedPayload{
			Event:      HookPermissionReviewed,
			DecisionID: "adec-example",
			ToolID:     "compozy__terminal_exec",
			Verdict:    "run",
			Reason:     "Inspection",
		}); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-received:
			if got.DecisionID != "adec-example" || got.Reason != "Inspection" || got.Verdict != "run" {
				t.Fatalf("review: %+v", got)
			}
		case <-time.After(time.Second):
			t.Fatal("review observer did not receive the decision")
		}
	})
	resolvedCalled := make(chan struct{}, 1)
	deniedCalled := make(chan struct{}, 1)
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "permission-request",
				Event:        HookPermissionRequest,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{DecisionClass: "tool"},
			},
			{
				Name:         "permission-resolved",
				Event:        HookPermissionResolved,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{DecisionClass: "tool"},
			},
			{
				Name:         "permission-denied",
				Event:        HookPermissionDenied,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{DecisionClass: "tool"},
			},
			{
				Name:         "context-pre",
				Event:        HookContextPreCompact,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
				Matcher:      HookMatcher{CompactionMatcher: &CompactionMatcher{Trigger: "agent"}},
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"permission-request": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ PermissionRequestPayload) (PermissionRequestPatch, error) {
					decision := "allow-once"
					decisionClass := "tool-patched"
					return PermissionRequestPatch{
						Decision:      &decision,
						DecisionClass: &decisionClass,
					}, nil
				},
			),
			"permission-resolved": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ PermissionResolvedPayload) (PermissionResolvedPatch, error) {
					resolvedCalled <- struct{}{}
					return PermissionResolvedPatch{}, nil
				},
			),
			"permission-denied": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ PermissionDeniedPayload) (PermissionDeniedPatch, error) {
					deniedCalled <- struct{}{}
					return PermissionDeniedPatch{}, nil
				},
			),
			"context-pre": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ ContextPreCompactPayload) (ContextPreCompactPatch, error) {
					return ContextPreCompactPatch{Labels: map[string]string{"k": "v"}}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	permission, err := hooks.DispatchPermissionRequest(t.Context(), PermissionRequestPayload{
		Event:         HookPermissionRequest,
		DecisionClass: "tool",
		Decision:      "allow",
	})
	if err != nil {
		t.Fatalf("DispatchPermissionRequest() error = %v, want nil", err)
	}
	if permission.Decision != "allow-once" || permission.DecisionClass != "tool-patched" {
		t.Fatalf("permission = %#v, want patched decision fields", permission)
	}

	if _, err := hooks.DispatchPermissionResolved(t.Context(), PermissionResolvedPayload{
		Event:         HookPermissionResolved,
		DecisionClass: "tool",
	}); err != nil {
		t.Fatalf("DispatchPermissionResolved() error = %v, want nil", err)
	}
	if _, err := hooks.DispatchPermissionDenied(t.Context(), PermissionDeniedPayload{
		Event:         HookPermissionDenied,
		DecisionClass: "tool",
	}); err != nil {
		t.Fatalf("DispatchPermissionDenied() error = %v, want nil", err)
	}

	select {
	case <-resolvedCalled:
	case <-time.After(time.Second):
		t.Fatal("permission-resolved async hook was not called")
	}
	select {
	case <-deniedCalled:
	case <-time.After(time.Second):
		t.Fatal("permission-denied async hook was not called")
	}

	t.Run("Should annotate matching observed compaction [UT-040]", func(t *testing.T) {
		t.Parallel()
		payload, err := hooks.DispatchContextPreCompact(
			t.Context(),
			ContextPreCompactPayload{Event: HookContextPreCompact, CompactionID: "c1", Trigger: "agent"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if payload.CompactionID != "c1" || payload.Trigger != "agent" {
			t.Fatalf("payload = %#v", payload)
		}
	})
	t.Run("Should leave unmatched compaction unchanged", func(t *testing.T) {
		t.Parallel()
		payload, err := hooks.DispatchContextPreCompact(
			t.Context(),
			ContextPreCompactPayload{Event: HookContextPreCompact, CompactionID: "c1", Trigger: "requested"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if payload.Trigger != "requested" {
			t.Fatalf("payload = %#v", payload)
		}
	})
}

func TestHooksDispatchSessionPostCreate(t *testing.T) {
	t.Parallel()

	called := make(chan SessionLifecyclePayload, 1)
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "observe-create",
				Event:        HookSessionPostCreate,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"observe-create": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, payload SessionLifecyclePayload) (SessionPostCreatePatch, error) {
					called <- payload
					return SessionPostCreatePatch{}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	_, err := hooks.DispatchSessionPostCreate(t.Context(), SessionPostCreatePayload{
		Event:       HookSessionPostCreate,
		Timestamp:   time.Unix(123, 0).UTC(),
		SessionID:   "sess-created",
		SessionName: "demo",
		AgentName:   "codex",
		WorkspaceID: "ws-1",
		Workspace:   "/tmp/ws",
		SessionType: "user",
		State:       "active",
	})
	if err != nil {
		t.Fatalf("DispatchSessionPostCreate() error = %v, want nil", err)
	}

	select {
	case payload := <-called:
		if payload.Event != HookSessionPostCreate {
			t.Fatalf("payload.Event = %q, want %q", payload.Event, HookSessionPostCreate)
		}
		if payload.SessionID != "sess-created" {
			t.Fatalf("payload.SessionID = %q, want %q", payload.SessionID, "sess-created")
		}
		if payload.Timestamp != time.Unix(123, 0).UTC() {
			t.Fatalf("payload.Timestamp = %s, want fixed clock", payload.Timestamp)
		}
	case <-time.After(time.Second):
		t.Fatal("post-create hook was not called")
	}
}

func TestHooksDispatchSessionPostStop(t *testing.T) {
	t.Parallel()

	called := make(chan SessionLifecyclePayload, 1)
	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "observe-stop",
				Event:        HookSessionPostStop,
				Mode:         HookModeSync,
				ExecutorKind: HookExecutorNative,
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"observe-stop": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, payload SessionLifecyclePayload) (SessionPostStopPatch, error) {
					called <- payload
					return SessionPostStopPatch{}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	_, err := hooks.DispatchSessionPostStop(t.Context(), SessionPostStopPayload{
		Event:       HookSessionPostStop,
		SessionID:   "sess-stopped",
		SessionName: "demo",
		AgentName:   "codex",
		SessionType: "system",
		State:       "stopped",
	})
	if err != nil {
		t.Fatalf("DispatchSessionPostStop() error = %v, want nil", err)
	}

	select {
	case payload := <-called:
		if payload.Event != HookSessionPostStop {
			t.Fatalf("payload.Event = %q, want %q", payload.Event, HookSessionPostStop)
		}
		if payload.State != "stopped" {
			t.Fatalf("payload.State = %q, want %q", payload.State, "stopped")
		}
	case <-time.After(time.Second):
		t.Fatal("post-stop hook was not called")
	}
}

func TestHooksCloseDrainsAsyncPool(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})

	hooks := newTestHooks(
		t,
		WithNativeDeclarations([]HookDecl{
			{
				Name:         "async-input",
				Event:        HookInputPreSubmit,
				Mode:         HookModeAsync,
				ExecutorKind: HookExecutorNative,
			},
		}),
		WithExecutorResolver(testExecutorResolver(map[string]Executor{
			"async-input": NewTypedNativeExecutor(
				func(_ context.Context, _ RegisteredHook, _ InputPreSubmitPayload) (InputPreSubmitPatch, error) {
					close(started)
					<-release
					close(done)
					return InputPreSubmitPatch{}, nil
				},
			),
		})),
	)

	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v, want nil", err)
	}

	if _, err := hooks.DispatchInputPreSubmit(t.Context(), InputPreSubmitPayload{
		Event:   HookInputPreSubmit,
		Message: "seed",
	}); err != nil {
		t.Fatalf("DispatchInputPreSubmit() error = %v, want nil", err)
	}

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("async hook did not start")
	}

	closed := make(chan struct{})
	go func() {
		hooks.Close()
		close(closed)
	}()

	select {
	case <-closed:
		t.Fatal("Close() returned before async hook completed")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("async hook did not finish")
	}

	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close() did not return after async hook completion")
	}
}

func TestNewHooksAppliesOptionsAndDefaultResolver(t *testing.T) {
	t.Parallel()

	logger := discardPoolLogger()
	hooks := newTestHooks(
		t,
		WithLogger(logger),
		WithAsyncWorkerCount(2),
		WithAsyncQueueCapacity(3),
		WithAsyncDrainTimeout(4*time.Second),
	)

	if hooks.logger != logger {
		t.Fatal("logger option was not applied")
	}
	if hooks.pool.workerCount != 2 {
		t.Fatalf("workerCount = %d, want 2", hooks.pool.workerCount)
	}
	if hooks.pool.queueCapacity != 3 {
		t.Fatalf("queueCapacity = %d, want 3", hooks.pool.queueCapacity)
	}
	if hooks.pool.drainTimeout != 4*time.Second {
		t.Fatalf("drainTimeout = %s, want 4s", hooks.pool.drainTimeout)
	}
	if hooks.Version() != 0 {
		t.Fatalf("Version() = %d, want 0", hooks.Version())
	}

	executor, err := defaultExecutorResolver(HookDecl{
		Name:         "wasm-stub",
		ExecutorKind: HookExecutorWASM,
	})
	if err != nil {
		t.Fatalf("defaultExecutorResolver(wasm) error = %v, want nil", err)
	}
	if executor.Kind() != HookExecutorWASM {
		t.Fatalf("executor.Kind() = %q, want %q", executor.Kind(), HookExecutorWASM)
	}
	if _, err := defaultExecutorResolver(HookDecl{
		Name:         "native-missing",
		ExecutorKind: HookExecutorNative,
	}); err == nil {
		t.Fatal("defaultExecutorResolver(native) error = nil, want non-nil")
	}
	subprocessExecutor, err := defaultExecutorResolver(HookDecl{
		Name:         "subprocess-cwd",
		ExecutorKind: HookExecutorSubprocess,
		Command:      "/bin/sh",
		Args:         []string{"-c", "true"},
		WorkingDir:   "/tmp/hook-cwd",
	})
	if err != nil {
		t.Fatalf("defaultExecutorResolver(subprocess) error = %v, want nil", err)
	}
	resolvedSubprocess, ok := subprocessExecutor.(*SubprocessExecutor)
	if !ok {
		t.Fatalf("defaultExecutorResolver(subprocess) = %T, want *SubprocessExecutor", subprocessExecutor)
	}
	if got, want := resolvedSubprocess.dir, "/tmp/hook-cwd"; got != want {
		t.Fatalf("subprocess executor dir = %q, want %q", got, want)
	}

	hooks.OnAgentEvent(t.Context(), SessionContext{SessionID: "session-id"}, struct{ Type string }{Type: "done"})
}

func newTestHooks(t *testing.T, opts ...Option) *Hooks {
	t.Helper()

	hooks := NewHooks(opts...)
	t.Cleanup(hooks.Close)
	return hooks
}

func testExecutorResolver(native map[string]Executor) ExecutorResolver {
	return func(decl HookDecl) (Executor, error) {
		if decl.ExecutorKind == HookExecutorNative {
			executor := native[decl.Name]
			if executor == nil {
				return nil, errors.New("missing native executor")
			}
			return executor, nil
		}
		return defaultExecutorResolver(decl)
	}
}

func testSubprocessDecl(name string, event HookEvent) HookDecl {
	return HookDecl{
		Name:    name,
		Event:   event,
		Mode:    HookModeAsync,
		Command: "/bin/sh",
		Args:    []string{"-c", "printf '{}'"},
	}
}

// Invariant: native compaction observations accept labels and reject behavioral patches in the hook dispatch layer.
func TestDispatchCompactionObservationPatches(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`{"deny":true}`, `{"deny_reason":"x"}`, `{"summary":"x"}`, `{"context_blocks":[]}`, `{"labels":{"k":"v"}}`} {
		t.Run("Should validate observation patch "+raw, func(t *testing.T) {
			t.Parallel()
			hooks := newTestHooks(
				t,
				WithNativeDeclarations(
					[]HookDecl{
						{
							Name:         "observation",
							Event:        HookContextPreCompact,
							Mode:         HookModeSync,
							ExecutorKind: HookExecutorNative,
						},
					},
				),
				WithExecutorResolver(
					testExecutorResolver(
						map[string]Executor{
							"observation": NewNativeExecutor(
								func(context.Context, RegisteredHook, []byte) ([]byte, error) { return []byte(raw), nil },
							),
						},
					),
				),
			)
			if err := hooks.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			original := ContextPreCompactPayload{Event: HookContextPreCompact, CompactionID: "c1", Trigger: "agent"}
			writer := &captureHookRunWriter{}
			payload, err := hooks.DispatchContextPreCompact(WithHookRunWriter(t.Context(), writer), original)
			if err != nil {
				t.Fatal(err)
			}
			if payload.CompactionID != original.CompactionID || payload.Trigger != original.Trigger {
				t.Fatalf("payload = %#v", payload)
			}
			if strings.Contains(raw, "labels") {
				record := writer.singleRecord(t)
				if record.Error != "" || record.Outcome != HookRunOutcomeApplied {
					t.Fatalf("accepted labels telemetry = %#v", record)
				}
			} else {
				record := writer.singleRecord(t)
				if !strings.Contains(record.Error, "unknown field") {
					t.Fatalf("record = %#v", record)
				}
			}
		})
	}
}

func TestHeartbeatWakeCancellation(t *testing.T) {
	for _, tc := range []struct {
		name, source, reason string
		dryRun, denied       bool
	}{
		{name: "Should veto timer checks", source: "timer", denied: true},
		{name: "Should veto explicit checks", source: "instance_check", denied: true},
		{name: "Should redact cancellation reasons", source: "timer", denied: true, reason: "maintenance claim_token=compozy_claim_hook_secret"},
		{name: "Should bound multibyte cancellation reasons", source: "timer", denied: true, reason: strings.Repeat("界", 400)},
		{name: "Should ignore cancellation for scheduler wakes", source: "scheduler"},
		{name: "Should ignore cancellation for manual wakes", source: "manual"},
		{name: "Should ignore cancellation for harness wakes", source: "harness_reentry"},
		{name: "Should ignore cancellation for dry runs", source: "timer", dryRun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reason := tc.reason
			if reason == "" {
				reason = " maintenance_window "
			}
			// Invariant: durable debug audit redacts cancellation reasons; owner: hook telemetry.
			writer := &captureHookRunWriter{}
			hooks := newTestHooks(
				t,
				WithDebugPatchAudit(true),
				WithNativeDeclarations(
					[]HookDecl{
						{
							Name:         "veto",
							Event:        HookAgentHeartbeatWakeBefore,
							Mode:         HookModeSync,
							ExecutorKind: HookExecutorNative,
						},
					},
				),
				WithExecutorResolver(
					testExecutorResolver(
						map[string]Executor{
							"veto": NewTypedNativeExecutor(
								func(context.Context, RegisteredHook, AgentHeartbeatWakeBeforePayload) (AgentHeartbeatWakePatch, error) {
									return AgentHeartbeatWakePatch{Cancel: true, Reason: reason}, nil
								},
							),
						},
					),
				),
			)
			if err := hooks.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			_, err := hooks.DispatchAgentHeartbeatWakeBefore(
				WithHookRunWriter(t.Context(), writer),
				AgentHeartbeatWakeBeforePayload{Source: tc.source, DryRun: tc.dryRun},
			)
			record := writer.singleRecord(t)
			var patch AgentHeartbeatWakePatch
			if decodeErr := json.Unmarshal(record.PatchApplied, &patch); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if !patch.Cancel || len(patch.Reason) > 300 || !utf8.ValidString(patch.Reason) ||
				strings.Contains(patch.Reason, "compozy_claim_hook_secret") {
				t.Fatalf("persisted patch=%+v", patch)
			}
			if errors.Is(err, ErrHeartbeatWakeCancelled) != tc.denied {
				t.Fatalf("denied=%v error=%v", tc.denied, err)
			}
			if tc.denied {
				denied, ok := errors.AsType[*DeniedError](err)
				if !ok || denied.HookName != "veto" || len(denied.Reason) > 300 || !utf8.ValidString(denied.Reason) ||
					strings.Contains(denied.Reason, "compozy_claim_hook_secret") {
					t.Fatalf("denial=%+v error=%v", denied, err)
				}
				if tc.reason == "" && denied.Reason != "maintenance_window" {
					t.Fatalf("denial=%+v error=%v", denied, err)
				}
			}
			if !tc.denied && err != nil {
				t.Fatal(err)
			}
		})
	}
}
