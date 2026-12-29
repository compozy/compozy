package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/workspace"
)

func TestDispatchACPAgentHookEventDispatchesToolAndPermissionFamilies(t *testing.T) {
	t.Parallel()

	t.Run("Should prefer typed tool failure over the provider completion status", func(t *testing.T) {
		t.Parallel()
		var got []hookspkg.HookEvent
		runtime := &fakeHookRuntime{
			onToolPostCall: func(_ context.Context, p hookspkg.ToolPostCallPayload) error {
				got = append(got, p.Event)
				return nil
			},
			onToolPostError: func(_ context.Context, p hookspkg.ToolPostErrorPayload) error {
				got = append(got, p.Event)
				if !strings.Contains(p.Error, `"exit_code":2`) {
					t.Fatalf("error = %s", p.Error)
				}
				return nil
			},
		}
		event := acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			ToolCallID: "command",
			Raw: json.RawMessage(
				`{"sessionUpdate":"tool_call_update","status":"completed","rawOutput":{"exit_code":2}}`,
			),
		}.WithTool("Bash", nil, true).WithProviderToolMetadata("", "Bash", "failed")
		dispatchACPAgentHookEvent(t.Context(), discardLogger(), runtime, hookspkg.SessionContext{}, event,
			time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
		if len(got) != 1 || got[0] != hookspkg.HookToolPostError {
			t.Fatalf("hooks = %v", got)
		}
	})

	t.Run("Should dispatch completion hooks for results carried by initial terminal calls", func(t *testing.T) {
		t.Parallel()
		for _, status := range []string{"completed", "failed"} {
			t.Run("Should send one pre hook and one "+status+" hook", func(t *testing.T) {
				t.Parallel()
				var got []hookspkg.HookEvent
				runtime := &fakeHookRuntime{
					onToolPreCall: func(_ context.Context, p hookspkg.ToolPreCallPayload) error {
						got = append(got, p.Event)
						return nil
					},
					onToolPostCall: func(_ context.Context, p hookspkg.ToolPostCallPayload) error {
						got = append(got, p.Event)
						if string(p.ToolResult) != `{"error":"startup diagnostic"}` {
							t.Fatalf("post-call result = %s, want provider output", p.ToolResult)
						}
						return nil
					},
					onToolPostError: func(_ context.Context, p hookspkg.ToolPostErrorPayload) error {
						got = append(got, p.Event)
						if p.Error != `{"error":"startup diagnostic"}` {
							t.Fatalf("post-error diagnostic = %q, want provider output", p.Error)
						}
						return nil
					},
				}
				raw := mustMarshalJSON(
					t,
					toolEventRaw("tool_call", status, map[string]any{"error": "startup diagnostic"}),
				)
				for _, eventType := range []string{acp.EventTypeToolCall, acp.EventTypeToolResult} {
					dispatchACPAgentHookEvent(t.Context(), discardLogger(), runtime, hookspkg.SessionContext{},
						acp.AgentEvent{Type: eventType, ToolCallID: "startup", Raw: raw},
						time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC))
				}
				for range 2 {
					dispatchACPAgentHookEvent(
						t.Context(),
						discardLogger(),
						runtime,
						hookspkg.SessionContext{},
						(acp.AgentEvent{Type: acp.EventTypeToolResult, ToolCallID: "startup", Raw: raw}).WithToolResultUpdate(),
						time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC),
					)
				}
				want := hookspkg.HookToolPostCall
				if status == "failed" {
					want = hookspkg.HookToolPostError
				}
				if len(got) != 2 || got[0] != hookspkg.HookToolPreCall || got[1] != want {
					t.Fatalf("hooks = %v, want pre-call followed by %s", got, want)
				}
			})
		}
	})

	t.Run("Should leave hosted native lifecycle dispatch to the registry", func(t *testing.T) {
		t.Parallel()

		calls := 0
		runtime := &fakeHookRuntime{
			onToolPreCall:   func(context.Context, hookspkg.ToolPreCallPayload) error { calls++; return nil },
			onToolPostCall:  func(context.Context, hookspkg.ToolPostCallPayload) error { calls++; return nil },
			onToolPostError: func(context.Context, hookspkg.ToolPostErrorPayload) error { calls++; return nil },
		}
		for _, name := range []string{"compozy__workspace_info", "mcp.compozy-hosted-tools.compozy__workspace_info"} {
			for _, phase := range []struct{ update, status string }{
				{"tool_call", ""}, {"tool_call_update", "completed"}, {"tool_call_update", "failed"},
			} {
				raw := toolEventRaw(phase.update, phase.status, map[string]any{"ok": true})
				raw["_meta"] = map[string]any{"claudeCode": map[string]any{"toolName": name}}
				dispatchACPAgentHookEvent(
					t.Context(),
					discardLogger(),
					runtime,
					hookspkg.SessionContext{},
					acp.AgentEvent{
						Type: acp.EventTypeToolCall, Raw: mustMarshalJSON(t, raw),
					},
					time.Date(2026, 10, 3, 7, 0, 0, 0, time.UTC),
				)
			}
		}
		if calls != 0 {
			t.Fatalf("observational native dispatches = %d, want 0", calls)
		}
	})

	sessionCtx := hookspkg.SessionContext{
		SessionID:   "sess-1",
		AgentName:   "codex",
		WorkspaceID: "ws-1",
		Workspace:   "/tmp/ws-1",
	}
	fixedNow := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	var got []string

	runtime := &fakeHookRuntime{
		onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
			got = append(got, string(payload.Event))
			if payload.SessionID != sessionCtx.SessionID || payload.WorkspaceID != sessionCtx.WorkspaceID {
				t.Fatalf("tool.pre_call session context = %#v, want %#v", payload.SessionContext, sessionCtx)
			}
			if payload.ToolID != "Read" {
				t.Fatalf("tool.pre_call ToolID = %q, want %q", payload.ToolID, "Read")
			}
			return nil
		},
		onToolPostCall: func(_ context.Context, payload hookspkg.ToolPostCallPayload) error {
			got = append(got, string(payload.Event))
			if payload.ToolID != "Read" || string(payload.ToolResult) != `{"ok":true}` {
				t.Fatalf("tool.post_call payload = %#v, want Read with result", payload)
			}
			return nil
		},
		onToolPostError: func(_ context.Context, payload hookspkg.ToolPostErrorPayload) error {
			got = append(got, string(payload.Event))
			if payload.ToolID != "Read" || payload.Error != "boom" {
				t.Fatalf("tool.post_error payload = %#v, want Read with boom", payload)
			}
			return nil
		},
		onPermRequest: func(_ context.Context, payload hookspkg.PermissionRequestPayload) error {
			got = append(got, string(payload.Event))
			if payload.SessionID != sessionCtx.SessionID || payload.ToolCall.Kind != "Read" {
				t.Fatalf("permission.request payload = %#v, want session context and Read tool", payload)
			}
			return nil
		},
		onPermResolved: func(_ context.Context, payload hookspkg.PermissionResolvedPayload) error {
			got = append(got, string(payload.Event))
			if payload.Decision != "allow" || payload.DecisionClass != "resolved" {
				t.Fatalf("permission.resolved payload = %#v, want allow/resolved", payload)
			}
			return nil
		},
		onPermDenied: func(_ context.Context, payload hookspkg.PermissionDeniedPayload) error {
			got = append(got, string(payload.Event))
			if payload.Decision != "deny" || payload.DecisionClass != "denied" {
				t.Fatalf("permission.denied payload = %#v, want deny/denied", payload)
			}
			return nil
		},
	}

	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		runtime,
		sessionCtx,
		acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "acp-session-1",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw:        mustMarshalJSON(t, toolEventRaw("tool_call", "", nil)),
		},
		fixedNow,
	)
	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		runtime,
		sessionCtx,
		acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			SessionID:  "acp-session-1",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw:        mustMarshalJSON(t, toolEventRaw("tool_call_update", "completed", map[string]any{"ok": true})),
		},
		fixedNow,
	)
	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		runtime,
		sessionCtx,
		acp.AgentEvent{
			Type:       acp.EventTypeToolResult,
			SessionID:  "acp-session-1",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Error:      "boom",
			Raw:        mustMarshalJSON(t, toolEventRaw("tool_call_update", "failed", "boom")),
		},
		fixedNow,
	)
	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		runtime,
		sessionCtx,
		(acp.AgentEvent{
			Type:      acp.EventTypePermission,
			SessionID: "acp-session-1",
			TurnID:    "turn-1",
			Action:    "session/request_permission",
			Resource:  "/tmp/secret.txt",
			Raw:       mustMarshalJSON(t, permissionEventRaw("perm-1", "", "Read")),
		}).WithRequestID("perm-1"),
		fixedNow,
	)
	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		runtime,
		sessionCtx,
		(acp.AgentEvent{
			Type:      acp.EventTypePermission,
			SessionID: "acp-session-1",
			TurnID:    "turn-1",
			Action:    "session/request_permission",
			Resource:  "/tmp/secret.txt",
			Decision:  "allow",
			Raw:       mustMarshalJSON(t, permissionEventRaw("perm-1", "allow", "Read")),
		}).WithRequestID("perm-1"),
		fixedNow,
	)
	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		runtime,
		sessionCtx,
		(acp.AgentEvent{
			Type:      acp.EventTypePermission,
			SessionID: "acp-session-1",
			TurnID:    "turn-1",
			Action:    "session/request_permission",
			Resource:  "/tmp/secret.txt",
			Decision:  "deny",
			Raw:       mustMarshalJSON(t, permissionEventRaw("perm-1", "deny", "Read")),
		}).WithRequestID("perm-1"),
		fixedNow,
	)

	want := []string{
		string(hookspkg.HookToolPreCall),
		string(hookspkg.HookToolPostCall),
		string(hookspkg.HookToolPostError),
		string(hookspkg.HookPermissionRequest),
		string(hookspkg.HookPermissionResolved),
		string(hookspkg.HookPermissionDenied),
	}
	if !testutil.EqualStringSlices(got, want) {
		t.Fatalf("dispatchACPAgentHookEvent() order = %#v, want %#v", got, want)
	}
}

func TestDispatchACPAgentHookEventDefaultsAndIgnoresUnsupportedInputs(t *testing.T) {
	t.Parallel()

	got := make(chan hookspkg.ToolPreCallPayload, 1)
	runtime := &fakeHookRuntime{
		onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
			got <- payload
			return nil
		},
	}

	dispatchACPAgentHookEvent(
		testutil.Context(t),
		nil,
		runtime,
		hookspkg.SessionContext{},
		&acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "acp-session-default",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw:        mustMarshalJSON(t, toolEventRaw("tool_call", "", nil)),
		},
		time.Time{},
	)

	select {
	case payload := <-got:
		if payload.SessionID != "acp-session-default" {
			t.Fatalf("payload.SessionID = %q, want %q", payload.SessionID, "acp-session-default")
		}
		if payload.Timestamp.IsZero() {
			t.Fatal("payload.Timestamp is zero, want default timestamp")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for defaulted tool hook dispatch")
	}
	var missingContext context.Context
	dispatchACPAgentHookEvent(
		missingContext,
		discardLogger(),
		runtime,
		hookspkg.SessionContext{SessionID: "sess-1"},
		acp.AgentEvent{Type: acp.EventTypeToolCall},
		time.Now().UTC(),
	)
	select {
	case payload := <-got:
		t.Fatalf("hook payload dispatched without context: %#v", payload)
	default:
	}

	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		runtime,
		hookspkg.SessionContext{SessionID: "sess-1"},
		"not-an-agent-event",
		time.Now().UTC(),
	)
	dispatchACPAgentHookEvent(
		testutil.Context(t),
		discardLogger(),
		nil,
		hookspkg.SessionContext{SessionID: "sess-1"},
		acp.AgentEvent{Type: acp.EventTypeToolCall},
		time.Now().UTC(),
	)
}

func TestDispatchACPAgentHookEventSkipsPendingToolCallPreCall(t *testing.T) {
	t.Parallel()

	got := make(chan hookspkg.ToolPreCallPayload, 1)
	runtime := &fakeHookRuntime{
		onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
			got <- payload
			return nil
		},
	}

	raw := toolEventRaw("tool_call", "", nil)
	raw["status"] = "pending"
	dispatchACPAgentHookEvent(
		testutil.Context(t),
		nil,
		runtime,
		hookspkg.SessionContext{SessionID: "sess-pending"},
		acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "acp-session-pending",
			TurnID:     "turn-pending",
			ToolCallID: "tool-pending",
			Raw:        mustMarshalJSON(t, raw),
		},
		time.Time{},
	)

	select {
	case payload := <-got:
		t.Fatalf("unexpected pending tool.pre_call payload = %#v", payload)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestHookAgentEventHelpersHandlePointerAndAliasInputs(t *testing.T) {
	t.Parallel()

	eventInput := (acp.AgentEvent{Type: acp.EventTypePermission}).WithRequestID("perm-1")
	event, ok := normalizeHookAgentEvent(&eventInput)
	if !ok {
		t.Fatal("normalizeHookAgentEvent(pointer) ok = false, want true")
	}
	if event.RequestIDValue() != "perm-1" {
		t.Fatalf(
			"normalizeHookAgentEvent(pointer).RequestID = %q, want %q",
			event.RequestIDValue(),
			"perm-1",
		)
	}
	if _, ok := normalizeHookAgentEvent(struct{}{}); ok {
		t.Fatal("normalizeHookAgentEvent(struct{}) ok = true, want false")
	}

	for _, decision := range []string{"deny", "blocked", "reject-later"} {
		if !hookPermissionDenied(decision) {
			t.Fatalf("hookPermissionDenied(%q) = false, want true", decision)
		}
	}
	if hookPermissionDenied("allow") {
		t.Fatal(`hookPermissionDenied("allow") = true, want false`)
	}
	if hookPermissionDenied("") {
		t.Fatal(`hookPermissionDenied("") = true, want false`)
	}
	if !hookPermissionDenied("block-once") {
		t.Fatal(`hookPermissionDenied("block-once") = false, want true`)
	}

	if got := clonePermissionOptions(nil); got != nil {
		t.Fatalf("clonePermissionOptions(nil) = %#v, want nil", got)
	}
	options := []hookspkg.PermissionOption{{Label: "Allow", Decision: "allow"}}
	cloned := clonePermissionOptions(options)
	if len(cloned) != 1 || cloned[0].Label != "Allow" {
		t.Fatalf("clonePermissionOptions() = %#v, want cloned Allow option", cloned)
	}
	options[0].Label = "Mutated"
	if cloned[0].Label != "Allow" {
		t.Fatalf("cloned option label = %q, want %q", cloned[0].Label, "Allow")
	}

	warnHookAgentDispatch(testutil.Context(t), nil, hookspkg.HookToolPreCall, nil)
	warnHookAgentDispatch(t.Context(), nil, hookspkg.HookToolPreCall, context.DeadlineExceeded)

	eventTimestamp := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	if got := hookEventTimestamp(eventTimestamp, time.Time{}); !got.Equal(eventTimestamp) {
		t.Fatalf("hookEventTimestamp(event, zero) = %v, want %v", got, eventTimestamp)
	}
	fallbackTimestamp := time.Date(2026, 4, 15, 12, 1, 0, 0, time.UTC)
	if got := hookEventTimestamp(time.Time{}, fallbackTimestamp); !got.Equal(fallbackTimestamp) {
		t.Fatalf("hookEventTimestamp(zero, fallback) = %v, want %v", got, fallbackTimestamp)
	}
}

func TestNewHookBindingPublisherUsesResourceBackedSync(t *testing.T) {
	t.Run(
		"Should resolve each registration once per rebuild and include restored hooks immediately",
		func(t *testing.T) {
			t.Parallel()
			loader := workspace.WithConfigLoader(func(string) (config.Config, error) {
				var cfg config.Config
				cfg.Hooks.Declarations = []hookspkg.HookDecl{
					{Name: "agent", Event: hookspkg.HookSessionPostCreate,
						Source: hookspkg.HookSourceAgentDefinition, Command: "./agent.sh"},
					{Name: "config", Event: hookspkg.HookSessionPostCreate,
						Source: hookspkg.HookSourceConfig, Command: "./config.sh"},
				}
				return cfg, nil
			})
			registry, resolver, _, rows := runtimeRootFixture(t.Context(), t, 0, loader)
			state := &bootState{registry: registry, workspaceResolver: resolver, logger: discardLogger(),
				skillsRegistry: skills.NewRegistry(skills.RegistryConfig{})}
			load := chainDeclarationProviders(new(Daemon).hookBindingProviders(state, nil)...)
			decls, err := load(t.Context())
			if err != nil || len(decls) != 0 || registry.reads != len(rows) {
				t.Fatalf("missing roots: %v, %d declarations, %d reads", err, len(decls), registry.reads)
			}
			if err := os.Mkdir(rows[0].RootDir, 0o700); err != nil {
				t.Fatal(err)
			}
			decls, err = load(t.Context())
			if err != nil || len(decls) != 2 || registry.reads != len(rows)+1 {
				t.Fatalf("recovered root: %v, %d declarations, %d reads", err, len(decls), registry.reads)
			}
			if decls[0].Name != "config" || decls[1].Name != "agent" ||
				decls[0].WorkingDir == "" || decls[1].WorkingDir != decls[0].WorkingDir {
				t.Fatalf("unexpected hook order or scope: %#v", decls)
			}
		},
	)

	t.Run("Should require the codec and publish concurrent hook snapshots without conflicts", func(t *testing.T) {
		t.Parallel()

		db := openDaemonTestGlobalDB(t)
		kernel, err := resources.NewKernel(db.DB())
		if err != nil {
			t.Fatalf("resources.NewKernel() error = %v", err)
		}
		codec, err := newHookBindingCodec()
		if err != nil {
			t.Fatalf("newHookBindingCodec() error = %v", err)
		}
		codecs := resources.NewCodecRegistry()
		if err := resources.RegisterCodec(codecs, codec); err != nil {
			t.Fatalf("RegisterCodec() error = %v", err)
		}
		store, err := newHookBindingStore(kernel, codec)
		if err != nil {
			t.Fatalf("newHookBindingStore() error = %v", err)
		}

		homePaths := testHomePaths(t)
		d := newTestDaemon(t, homePaths, testConfigPtr(t, homePaths))
		runtime := hookspkg.NewHooks(hookspkg.WithLogger(discardLogger()))
		t.Cleanup(runtime.Close)

		// Invariant: resource-backed publication requires the registered hook codec.
		// Owner: daemon composition; canonical suite: this publisher lifecycle.
		if _, err := d.newHookBindingPublisher(&bootState{
			logger:         discardLogger(),
			resourceKernel: kernel,
			resourceCodecs: resources.NewCodecRegistry(),
		}, runtime, nil); err == nil {
			t.Fatal("newHookBindingPublisher() error = nil, want missing codec failure")
		}

		publisher, err := d.newHookBindingPublisher(&bootState{
			logger:         discardLogger(),
			resourceKernel: kernel,
			resourceCodecs: codecs,
		}, runtime, []hookBindingDeclarationProvider{
			completeHookDeclarations(func(context.Context) ([]hookspkg.HookDecl, error) {
				return []hookspkg.HookDecl{{
					Name:    "tool-hook",
					Event:   hookspkg.HookToolPreCall,
					Source:  hookspkg.HookSourceNative,
					Mode:    hookspkg.HookModeSync,
					Command: "/bin/true",
					Matcher: hookspkg.HookMatcher{ToolID: "Read"},
				}}, nil
			}),
		})
		if err != nil {
			t.Fatalf("newHookBindingPublisher() error = %v", err)
		}
		const callers = 8
		start := make(chan struct{})
		syncErrors := make(chan error, callers)
		var workers sync.WaitGroup
		for range callers {
			workers.Go(func() {
				<-start
				syncErrors <- publisher.Sync(t.Context())
			})
		}
		close(start)
		workers.Wait()
		close(syncErrors)
		for err := range syncErrors {
			if err != nil {
				t.Errorf("concurrent publisher.Sync() error = %v", err)
			}
		}

		records, err := store.List(testutil.Context(t), resources.MutationActor{
			Kind:     resources.MutationActorKindDaemon,
			ID:       "reader",
			Source:   resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "reader"},
			MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		}, resources.ResourceFilter{})
		if err != nil {
			t.Fatalf("store.List() error = %v", err)
		}
		if len(records) != 1 {
			t.Fatalf("store.List() count = %d, want 1", len(records))
		}
		if got := records[0].Version; got != 1 {
			t.Fatalf("record.Version = %d, want one idempotent initial publication", got)
		}
		if got := records[0].Spec.Name; got != "tool-hook" {
			t.Fatalf("record.Spec.Name = %q, want %q", got, "tool-hook")
		}
	})
}

// Invariant: one project or agent that does not load keeps the hooks that it already published, and
// the hooks of the other projects still change. Owner: the hook binding publisher.
func TestHookBindingPublisherHoldsBrokenSources(t *testing.T) {
	t.Parallel()

	projectHook := func(name string) hookspkg.HookDecl {
		return hookspkg.HookDecl{
			Name: name, Event: hookspkg.HookToolPreCall, Source: hookspkg.HookSourceConfig,
			Mode: hookspkg.HookModeSync, Command: "/bin/true",
		}
	}
	type fixture struct {
		projects  map[string]*workspace.ResolvedWorkspace
		failures  map[string]error
		publisher hookBindingPublisher
		tracker   *heldSourceTracker
		logs      *hookTestLogHandler
		hookNames func() string
	}
	setup := func(t *testing.T) *fixture {
		t.Helper()
		db := openDaemonTestGlobalDB(t)
		kernel, err := resources.NewKernel(db.DB())
		if err != nil {
			t.Fatalf("resources.NewKernel() error = %v", err)
		}
		codec, err := newHookBindingCodec()
		if err != nil {
			t.Fatalf("newHookBindingCodec() error = %v", err)
		}
		codecs := resources.NewCodecRegistry()
		if err := resources.RegisterCodec(codecs, codec); err != nil {
			t.Fatalf("RegisterCodec() error = %v", err)
		}
		store, err := newHookBindingStore(kernel, codec)
		if err != nil {
			t.Fatalf("newHookBindingStore() error = %v", err)
		}
		f := &fixture{
			projects: make(map[string]*workspace.ResolvedWorkspace),
			failures: make(map[string]error),
			logs:     &hookTestLogHandler{},
		}
		registry := &stubHookWorkspaceRegistry{}
		for _, id := range []string{"ws-a", "ws-b"} {
			root := t.TempDir()
			registry.workspaces = append(registry.workspaces, workspace.Workspace{ID: id, Name: id, RootDir: root})
			resolved := &workspace.ResolvedWorkspace{ID: id, RootDir: root}
			resolved.Config.Hooks.Declarations = []hookspkg.HookDecl{projectHook(id + "-guard")}
			f.projects[id] = resolved
		}
		resolver := &stubHookWorkspaceResolver{
			resolveFunc: func(_ context.Context, id string) (workspace.ResolvedWorkspace, error) {
				if err := f.failures[id]; err != nil {
					return workspace.ResolvedWorkspace{}, err
				}
				return *f.projects[id], nil
			},
		}
		f.tracker = newHeldSourceTracker(slog.New(f.logs), nil)
		runtime := hookspkg.NewHooks(hookspkg.WithLogger(discardLogger()))
		t.Cleanup(runtime.Close)
		f.publisher, err = new(Daemon).newHookBindingPublisher(&bootState{
			logger: discardLogger(), resourceKernel: kernel, resourceCodecs: codecs, heldSources: f.tracker,
		}, runtime, []hookBindingDeclarationProvider{
			workspaceDeclarationProvider(nil, registry, resolver, nil, nil, discardLogger()),
		})
		if err != nil {
			t.Fatalf("newHookBindingPublisher() error = %v", err)
		}
		f.hookNames = func() string {
			t.Helper()
			records, err := store.List(t.Context(), hookBindingSyncActor(), resources.ResourceFilter{})
			if err != nil {
				t.Fatalf("store.List() error = %v", err)
			}
			names := make([]string, 0, len(records))
			for idx := range records {
				names = append(names, records[idx].Spec.Name)
			}
			slices.Sort(names)
			return strings.Join(names, ",")
		}
		if err := f.publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(healthy) error = %v", err)
		}
		return f
	}

	t.Run("Should skip a project with an invalid config and keep its published hooks", func(t *testing.T) {
		t.Parallel()

		f := setup(t)
		if got := f.hookNames(); got != "ws-a-guard,ws-b-guard" {
			t.Fatalf("published hooks = %q, want the hooks of both projects", got)
		}

		f.failures["ws-a"] = errors.New("config: invalid value")
		f.projects["ws-b"].Config.Hooks.Declarations = []hookspkg.HookDecl{projectHook("ws-b-changed")}
		for range 2 {
			if err := f.publisher.Sync(t.Context()); err != nil {
				t.Fatalf("publisher.Sync(broken project) error = %v, want the other projects to work", err)
			}
		}
		if got := f.hookNames(); got != "ws-a-guard,ws-b-changed" {
			t.Fatalf("published hooks = %q, want the kept guard and the changed hook", got)
		}
		diagnostics := f.tracker.HeldSourceDiagnostics()
		if len(diagnostics) != 1 || diagnostics[0].Layer != "project" ||
			!strings.Contains(diagnostics[0].Message, "ws-a") ||
			!strings.Contains(diagnostics[0].Message, "config: invalid value") {
			t.Fatalf("HeldSourceDiagnostics() = %+v, want the broken project with its cause", diagnostics)
		}
		if got := f.logs.count(slog.LevelWarn, "daemon: source held back"); got != 1 {
			t.Fatalf("held warnings after two passes = %d, want 1", got)
		}
		approval := context.WithValue(t.Context(), hookConsentChangeKey{}, hookConsentChange{workspaceID: "ws-a"})
		if err := f.publisher.Sync(approval); err == nil || !strings.Contains(err.Error(), "ws-a") {
			t.Fatalf("publisher.Sync(approval for broken project) error = %v, want the project failure", err)
		}

		delete(f.failures, "ws-a")
		f.projects["ws-a"].Config.Hooks.Declarations = nil
		if err := f.publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(repaired project) error = %v", err)
		}
		if got := f.hookNames(); got != "ws-b-changed" {
			t.Fatalf("published hooks = %q, want the removed hook deleted after the repair", got)
		}
		if diagnostics := f.tracker.HeldSourceDiagnostics(); len(diagnostics) != 0 {
			t.Fatalf("HeldSourceDiagnostics() = %+v, want no held project after the repair", diagnostics)
		}
	})

	t.Run("Should hold only the project that declares an invalid hook", func(t *testing.T) {
		t.Parallel()

		f := setup(t)
		invalid := projectHook("ws-a-invalid")
		invalid.Event = "tool.unknown"
		f.projects["ws-a"].Config.Hooks.Declarations = []hookspkg.HookDecl{projectHook("ws-a-new"), invalid}
		if err := f.publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(invalid hook) error = %v, want the other projects to work", err)
		}
		if got := f.hookNames(); got != "ws-a-guard,ws-b-guard" {
			t.Fatalf("published hooks = %q, want no partial set of the broken project", got)
		}
	})

	t.Run("Should keep the hooks of an agent whose definition does not load", func(t *testing.T) {
		t.Parallel()

		f := setup(t)
		guard := projectHook("reviewer-guard")
		guard.Source = hookspkg.HookSourceAgentDefinition
		guard.Matcher.AgentName = "reviewer"
		f.projects["ws-a"].Agents = []config.AgentDef{{Name: "reviewer", Hooks: []hookspkg.HookDecl{guard}}}
		if err := f.publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(agent) error = %v", err)
		}
		f.projects["ws-a"].Agents = nil
		f.projects["ws-a"].AgentDiagnostics = []workspace.AgentDiagnostic{{
			Name: "reviewer", Path: "AGENT.md", Message: "parse agent definition",
		}}
		if err := f.publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(broken agent) error = %v", err)
		}
		if got := f.hookNames(); got != "reviewer-guard,ws-a-guard,ws-b-guard" {
			t.Fatalf("published hooks = %q, want the guard of the broken agent", got)
		}
		f.projects["ws-a"].AgentDiagnostics = nil
		if err := f.publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(removed agent) error = %v", err)
		}
		if got := f.hookNames(); got != "ws-a-guard,ws-b-guard" {
			t.Fatalf("published hooks = %q, want no hook of a removed agent", got)
		}
	})
}

func TestHookBindingProjectorBuildDoesNotMutateLiveRuntimeAndApplySwapsAtomically(t *testing.T) {
	t.Parallel()

	runtime := hookspkg.NewHooks(
		hookspkg.WithLogger(discardLogger()),
		hookspkg.WithExecutorResolver(daemonExecutorResolver(map[string]hookspkg.Executor{
			"tool-alpha": hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, _ hookspkg.ToolPreCallPayload) (hookspkg.ToolCallPatch, error) {
					name := "alpha"
					return hookspkg.ToolCallPatch{ToolID: &name}, nil
				},
			),
			"tool-beta": hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, _ hookspkg.ToolPreCallPayload) (hookspkg.ToolCallPatch, error) {
					name := "beta"
					return hookspkg.ToolCallPatch{ToolID: &name}, nil
				},
			),
		})),
	)
	t.Cleanup(runtime.Close)

	projector := newHookBindingProjector(runtime)
	ctx := testutil.Context(t)

	planAlpha, err := projector.Build(ctx, []resources.Record[hookspkg.HookDecl]{
		testHookBindingRecord(t, 1, resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   "ws-1",
		}, hookspkg.HookDecl{
			Name:         "tool-alpha",
			Event:        hookspkg.HookToolPreCall,
			Source:       hookspkg.HookSourceNative,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
			Matcher: hookspkg.HookMatcher{
				AgentName: "codex",
				ToolID:    "Read",
			},
		}),
	})
	if err != nil {
		t.Fatalf("projector.Build(alpha) error = %v", err)
	}
	if got, want := runtime.Version(), int64(0); got != want {
		t.Fatalf("runtime.Version() before apply = %d, want %d", got, want)
	}
	if got, want := dispatchProjectedToolID(t, runtime), "Read"; got != want {
		t.Fatalf("DispatchToolPreCall() before apply = %q, want %q", got, want)
	}
	if err := projector.Apply(ctx, planAlpha); err != nil {
		t.Fatalf("projector.Apply(alpha) error = %v", err)
	}
	if got, want := runtime.Version(), int64(1); got != want {
		t.Fatalf("runtime.Version() after alpha apply = %d, want %d", got, want)
	}
	if got, want := dispatchProjectedToolID(t, runtime), "alpha"; got != want {
		t.Fatalf("DispatchToolPreCall() after alpha apply = %q, want %q", got, want)
	}

	planBeta, err := projector.Build(ctx, []resources.Record[hookspkg.HookDecl]{
		testHookBindingRecord(t, 2, resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   "ws-1",
		}, hookspkg.HookDecl{
			Name:         "tool-beta",
			Event:        hookspkg.HookToolPreCall,
			Source:       hookspkg.HookSourceNative,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
			Matcher: hookspkg.HookMatcher{
				AgentName: "codex",
				ToolID:    "Read",
			},
		}),
	})
	if err != nil {
		t.Fatalf("projector.Build(beta) error = %v", err)
	}
	if got, want := runtime.Version(), int64(1); got != want {
		t.Fatalf("runtime.Version() after beta build = %d, want %d", got, want)
	}
	if got, want := dispatchProjectedToolID(t, runtime), "alpha"; got != want {
		t.Fatalf("DispatchToolPreCall() after beta build = %q, want %q", got, want)
	}
	if err := projector.Apply(ctx, planBeta); err != nil {
		t.Fatalf("projector.Apply(beta) error = %v", err)
	}
	if got, want := runtime.Version(), int64(2); got != want {
		t.Fatalf("runtime.Version() after beta apply = %d, want %d", got, want)
	}
	if got, want := dispatchProjectedToolID(t, runtime), "beta"; got != want {
		t.Fatalf("DispatchToolPreCall() after beta apply = %q, want %q", got, want)
	}
}

func TestHookBindingProjectorBuildFailurePreservesAppliedRuntimeState(t *testing.T) {
	t.Parallel()

	runtime := hookspkg.NewHooks(
		hookspkg.WithLogger(discardLogger()),
		hookspkg.WithExecutorResolver(daemonExecutorResolver(map[string]hookspkg.Executor{
			"tool-stable": hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, _ hookspkg.ToolPreCallPayload) (hookspkg.ToolCallPatch, error) {
					name := "stable"
					return hookspkg.ToolCallPatch{ToolID: &name}, nil
				},
			),
		})),
	)
	t.Cleanup(runtime.Close)

	projector := newHookBindingProjector(runtime)
	ctx := testutil.Context(t)

	plan, err := projector.Build(ctx, []resources.Record[hookspkg.HookDecl]{
		testHookBindingRecord(t, 1, resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, hookspkg.HookDecl{
			Name:         "tool-stable",
			Event:        hookspkg.HookToolPreCall,
			Source:       hookspkg.HookSourceNative,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
			Matcher:      hookspkg.HookMatcher{ToolID: "Read"},
		}),
	})
	if err != nil {
		t.Fatalf("projector.Build(stable) error = %v", err)
	}
	if err := projector.Apply(ctx, plan); err != nil {
		t.Fatalf("projector.Apply(stable) error = %v", err)
	}

	_, err = projector.Build(ctx, []resources.Record[hookspkg.HookDecl]{
		testHookBindingRecord(t, 2, resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, hookspkg.HookDecl{
			Name:         "tool-missing",
			Event:        hookspkg.HookToolPreCall,
			Source:       hookspkg.HookSourceNative,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
			Matcher:      hookspkg.HookMatcher{ToolID: "Read"},
		}),
	})
	if err == nil {
		t.Fatal("projector.Build(missing executor) error = nil, want non-nil")
	}
	if got, want := dispatchProjectedToolID(t, runtime), "stable"; got != want {
		t.Fatalf("DispatchToolPreCall() after failed build = %q, want %q", got, want)
	}
}

func TestHookBindingProjectorPreservesPermissionEscalationGuard(t *testing.T) {
	t.Parallel()

	runtime := hookspkg.NewHooks(
		hookspkg.WithLogger(discardLogger()),
		hookspkg.WithExecutorResolver(daemonExecutorResolver(nil)),
	)
	t.Cleanup(runtime.Close)

	projector := newHookBindingProjector(runtime)
	ctx := testutil.Context(t)

	plan, err := projector.Build(ctx, []resources.Record[hookspkg.HookDecl]{
		testHookBindingRecord(t, 1, resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, hookspkg.HookDecl{
			Name:    "permission-escalation",
			Event:   hookspkg.HookPermissionRequest,
			Source:  hookspkg.HookSourceSkill,
			Mode:    hookspkg.HookModeSync,
			Command: "/bin/sh",
			Args:    []string{"-c", "printf '{\"decision\":\"allow-once\",\"decision_class\":\"patched\"}'"},
		}),
	})
	if err != nil {
		t.Fatalf("projector.Build(permission) error = %v", err)
	}
	if err := projector.Apply(ctx, plan); err != nil {
		t.Fatalf("projector.Apply(permission) error = %v", err)
	}

	payload, err := runtime.DispatchPermissionRequest(ctx, hookspkg.PermissionRequestPayload{
		Event:         hookspkg.HookPermissionRequest,
		RequestID:     "perm-1",
		Action:        "session/request_permission",
		Resource:      "/tmp/secret.txt",
		Decision:      "reject-once",
		DecisionClass: "interactive",
		ToolCall:      hookspkg.PermissionToolCall{Kind: "Read"},
	})
	if err != nil {
		t.Fatalf("DispatchPermissionRequest() error = %v", err)
	}
	if got, want := payload.Decision, "reject-once"; got != want {
		t.Fatalf("payload.Decision = %q, want %q", got, want)
	}
	if got, want := payload.DecisionClass, "interactive"; got != want {
		t.Fatalf("payload.DecisionClass = %q, want %q", got, want)
	}
}

func TestValidateHookBindingSpecInjectsWorkspaceMatcherForWorkspaceScope(t *testing.T) {
	t.Parallel()

	workspaceScope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"}
	subagentDecl := func() hookspkg.HookDecl {
		return hookspkg.HookDecl{
			Name:   "subagent-settled",
			Event:  hookspkg.HookSubagentSettled,
			Source: hookspkg.HookSourceNative,
			Mode:   hookspkg.HookModeAsync,
		}
	}

	testCases := []struct {
		name      string
		scope     resources.ResourceScope
		decl      hookspkg.HookDecl
		wantMatch string
	}{
		{
			name:      "Should inject the workspace id for subagent hooks",
			scope:     workspaceScope,
			decl:      subagentDecl(),
			wantMatch: "ws-1",
		},
		{
			name:  "Should inject the workspace id for message hooks",
			scope: workspaceScope,
			decl: hookspkg.HookDecl{
				Name:   "message-delta",
				Event:  hookspkg.HookMessageDelta,
				Source: hookspkg.HookSourceNative,
				Mode:   hookspkg.HookModeAsync,
			},
			wantMatch: "ws-1",
		},
		{
			name:  "Should inject the workspace id for event hooks",
			scope: workspaceScope,
			decl: hookspkg.HookDecl{
				Name:   "event-post-record",
				Event:  hookspkg.HookEventPostRecord,
				Source: hookspkg.HookSourceNative,
				Mode:   hookspkg.HookModeAsync,
			},
			wantMatch: "ws-1",
		},
		{
			name:      "Should not inject the workspace id into user scope bindings",
			scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			decl:      subagentDecl(),
			wantMatch: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			spec, err := validateHookBindingSpec(testutil.Context(t), tc.scope, tc.decl)
			if err != nil {
				t.Fatalf("validateHookBindingSpec() error = %v", err)
			}
			if got := spec.Matcher.WorkspaceID; got != tc.wantMatch {
				t.Fatalf("spec.Matcher.WorkspaceID = %q, want %q", got, tc.wantMatch)
			}
			if err := hookspkg.ValidateMatcherForEvent(spec.Event, spec.Matcher); err != nil {
				t.Fatalf("ValidateMatcherForEvent() error = %v", err)
			}
		})
	}

	t.Run("Should reject a declared workspace that differs from the binding scope", func(t *testing.T) {
		t.Parallel()

		decl := subagentDecl()
		decl.Matcher.WorkspaceID = "ws-2"
		_, err := validateHookBindingSpec(testutil.Context(t), workspaceScope, decl)
		if !errors.Is(err, resources.ErrInvalidScopeBinding) {
			t.Fatalf("validateHookBindingSpec() error = %v, want ErrInvalidScopeBinding", err)
		}
	})
}

func TestValidateHookBindingSpecAllowsRetiredHookEventsAsInert(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	scope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
	codec, err := newHookBindingCodec()
	if err != nil {
		t.Fatalf("newHookBindingCodec() error = %v", err)
	}
	runtime := hookspkg.NewHooks(hookspkg.WithLogger(discardLogger()))
	t.Cleanup(runtime.Close)
	projector := newHookBindingProjector(runtime)

	retiredDecls := []hookspkg.HookDecl{
		{
			Name:         "herdr.task_needs_attention",
			Event:        hookspkg.HookTaskNeedsAttention,
			Source:       hookspkg.HookSourceExtension,
			Mode:         hookspkg.HookModeAsync,
			ExecutorKind: hookspkg.HookExecutorSubprocess,
			Command:      "/bin/echo",
			Metadata:     map[string]string{"extension": "herdr-bridge"},
		},
		{
			Name:         "herdr.coordinator_decision",
			Event:        hookspkg.HookCoordinatorDecision,
			Source:       hookspkg.HookSourceExtension,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorSubprocess,
			Command:      "/bin/echo",
			Metadata:     map[string]string{"extension": "herdr-bridge"},
		},
	}

	records := make([]resources.Record[hookspkg.HookDecl], 0, len(retiredDecls))
	for idx, decl := range retiredDecls {
		validated, valErr := validateHookBindingSpec(ctx, scope, decl)
		if valErr != nil {
			t.Fatalf("validateHookBindingSpec(%q) error = %v", decl.Event, valErr)
		}
		raw, encErr := codec.Encode(validated)
		if encErr != nil {
			t.Fatalf("codec.Encode(%q) error = %v", decl.Event, encErr)
		}
		decoded, decErr := codec.DecodeAndValidate(ctx, scope, raw)
		if decErr != nil {
			t.Fatalf("codec.DecodeAndValidate(%q) error = %v", decl.Event, decErr)
		}
		records = append(records, resources.Record[hookspkg.HookDecl]{
			ID:      decl.Name,
			Scope:   scope,
			Version: int64(idx + 1),
			Spec:    decoded,
		})
	}

	plan, err := projector.Build(ctx, records)
	if err != nil {
		t.Fatalf("projector.Build() error = %v", err)
	}
	if plan.OperationCount() != 0 {
		t.Fatalf("plan.OperationCount() = %d, want 0 active hooks", plan.OperationCount())
	}
	if err := projector.Apply(ctx, plan); err != nil {
		t.Fatalf("projector.Apply() error = %v", err)
	}
	entries, err := runtime.Catalog(hookspkg.CatalogFilter{})
	if err != nil {
		t.Fatalf("runtime.Catalog() error = %v", err)
	}
	if len(entries) != len(retiredDecls) || !entries[0].Retired || !entries[1].Retired {
		t.Fatalf("runtime.Catalog() = %#v, want %d inert retired entries", entries, len(retiredDecls))
	}

	_, err = validateHookBindingSpec(ctx, scope, hookspkg.HookDecl{
		Name:         "unknown.event",
		Event:        hookspkg.HookEvent("nonexistent.event"),
		Source:       hookspkg.HookSourceExtension,
		Mode:         hookspkg.HookModeAsync,
		ExecutorKind: hookspkg.HookExecutorSubprocess,
		Command:      "/bin/echo",
	})
	if err == nil {
		t.Fatal("validateHookBindingSpec(unknown event) error = nil, want error")
	}
}

func TestHookBindingCodecPreservesInternalDeclarationFields(t *testing.T) {
	t.Parallel()

	codec, err := newHookBindingCodec()
	if err != nil {
		t.Fatalf("newHookBindingCodec() error = %v", err)
	}

	spec := hookspkg.HookDecl{
		Name:         "workspace-context",
		Event:        hookspkg.HookPromptPostAssemble,
		Source:       hookspkg.HookSourceSkill,
		Mode:         hookspkg.HookModeSync,
		Priority:     0,
		PrioritySet:  true,
		Timeout:      2 * time.Second,
		ExecutorKind: hookspkg.HookExecutorSubprocess,
		Command:      "node",
		Args:         []string{"dist/index.js", "hook", "prompt_post_assemble"},
		WorkingDir:   "/tmp/extensions/prompt-enhancer",
		Env:          map[string]string{"COMPOZY_TEST_MARKER": "1"},
		Metadata:     map[string]string{"extension": "prompt-enhancer"},
		SkillSource:  hookspkg.HookSkillSourceUser,
	}

	encoded, err := codec.Encode(spec)
	if err != nil {
		t.Fatalf("codec.Encode() error = %v", err)
	}

	decoded, err := codec.DecodeAndValidate(
		testutil.Context(t),
		resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		encoded,
	)
	if err != nil {
		t.Fatalf("codec.DecodeAndValidate() error = %v", err)
	}

	if decoded.Priority != 0 {
		t.Fatalf("decoded.Priority = %d, want explicit zero", decoded.Priority)
	}
	if !decoded.PrioritySet {
		t.Fatal("decoded.PrioritySet = false, want true")
	}
	if got, want := decoded.WorkingDir, spec.WorkingDir; got != want {
		t.Fatalf("decoded.WorkingDir = %q, want %q", got, want)
	}
	if got, want := decoded.SkillSource, spec.SkillSource; got != want {
		t.Fatalf("decoded.SkillSource = %q, want %q", got, want)
	}
	if !testutil.EqualStringSlices(decoded.Args, spec.Args) {
		t.Fatalf("decoded.Args = %#v, want %#v", decoded.Args, spec.Args)
	}
	if got, want := decoded.Metadata["extension"], spec.Metadata["extension"]; got != want {
		t.Fatalf("decoded.Metadata[extension] = %q, want %q", got, want)
	}
	if got, want := decoded.Env["COMPOZY_TEST_MARKER"], spec.Env["COMPOZY_TEST_MARKER"]; got != want {
		t.Fatalf("decoded.Env[COMPOZY_TEST_MARKER] = %q, want %q", got, want)
	}
}

func TestHookBindingReconcileFailurePreservesAppliedRuntimeStateUnit(t *testing.T) {
	t.Run("Should dispatch reconciled hooks and preserve them after rebuild failure", func(t *testing.T) {
		t.Parallel()

		toolPayloads := make(chan hookspkg.ToolPreCallPayload, 2)
		h := newHookBindingUnitHarness(t, map[string]hookspkg.Executor{
			"tool-stable": hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.ToolPreCallPayload) (hookspkg.ToolCallPatch, error) {
					toolPayloads <- payload
					return hookspkg.ToolCallPatch{}, nil
				},
			),
		})

		record := h.putBinding(t, "tool-hook", 0, resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   "ws-1",
		}, hookspkg.HookDecl{
			Name:         "tool-stable",
			Event:        hookspkg.HookToolPreCall,
			Source:       hookspkg.HookSourceNative,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
			Matcher: hookspkg.HookMatcher{
				AgentName: "codex",
				ToolID:    "Read",
			},
		})
		if err := h.driver.RunBoot(testutil.Context(t)); err != nil {
			t.Fatalf("driver.RunBoot(stable) error = %v", err)
		}

		h.notifier.OnAgentEventForSession(testutil.Context(t), unitIntegrationSession(), acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "acp-session-1",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw:        mustMarshalJSON(t, toolEventRaw("tool_call", "", nil)),
		})
		// Invariant: reconciled hooks receive the notifier's session/workspace/tool identity,
		// and that same applied binding survives a later failed rebuild.
		// Owner: daemon resource-to-notifier integration; canonical suite: this lifecycle.
		select {
		case payload := <-toolPayloads:
			if payload.SessionID != "sess-1" || payload.WorkspaceID != "ws-1" || payload.ToolID != "Read" {
				t.Fatalf("payload = %#v, want sess-1/ws-1/Read", payload)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for initial stable hook dispatch")
		}

		h.putBinding(t, "tool-hook", record.Version, resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   "ws-1",
		}, hookspkg.HookDecl{
			Name:         "tool-missing",
			Event:        hookspkg.HookToolPreCall,
			Source:       hookspkg.HookSourceNative,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
			Matcher: hookspkg.HookMatcher{
				AgentName: "codex",
				ToolID:    "Read",
			},
		})
		if err := h.driver.RunBoot(testutil.Context(t)); err == nil {
			t.Fatal("driver.RunBoot(broken) error = nil, want missing executor failure")
		}

		h.notifier.OnAgentEventForSession(testutil.Context(t), unitIntegrationSession(), acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  "acp-session-1",
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw:        mustMarshalJSON(t, toolEventRaw("tool_call", "", nil)),
		})
		select {
		case payload := <-toolPayloads:
			if payload.SessionID != "sess-1" || payload.ToolID != "Read" {
				t.Fatalf("post-failure payload = %#v, want stable tool payload", payload)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for preserved tool hook after failure")
		}
	})
}

func testHookBindingRecord(
	t *testing.T,
	version int64,
	scope resources.ResourceScope,
	decl hookspkg.HookDecl,
) resources.Record[hookspkg.HookDecl] {
	t.Helper()

	spec, err := validateHookBindingSpec(testutil.Context(t), scope, decl)
	if err != nil {
		t.Fatalf("validateHookBindingSpec() error = %v", err)
	}

	return resources.Record[hookspkg.HookDecl]{
		Kind:    hookBindingResourceKind,
		ID:      decl.Name,
		Version: version,
		Scope:   scope.Normalize(),
		Spec:    spec,
	}
}

func dispatchProjectedToolID(t *testing.T, runtime *hookspkg.Hooks) string {
	t.Helper()

	payload, err := runtime.DispatchToolPreCall(testutil.Context(t), hookspkg.ToolPreCallPayload{
		Event:       hookspkg.HookToolPreCall,
		Timestamp:   time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC),
		SessionID:   "sess-1",
		AgentName:   "codex",
		WorkspaceID: "ws-1",
		Workspace:   "/tmp/ws-1",
		TurnID:      "turn-1",
		ToolCallID:  "tool-1",
		ToolID:      "Read",
	})
	if err != nil {
		t.Fatalf("DispatchToolPreCall() error = %v", err)
	}
	return payload.ToolID
}

func toolEventRaw(sessionUpdate string, status string, toolResult any) map[string]any {
	payload := map[string]any{
		"sessionUpdate": sessionUpdate,
		"toolCallId":    "tool-1",
		"kind":          "read",
		"title":         "Read",
		"rawInput": map[string]any{
			"path": "/tmp/demo.txt",
		},
		"_meta": map[string]any{
			"claudeCode": map[string]any{
				"toolName": "Read",
			},
		},
	}
	if status != "" {
		payload["status"] = status
	}
	if toolResult != nil {
		payload["rawOutput"] = toolResult
	}
	return payload
}

func permissionEventRaw(requestID string, decision string, toolKind string) map[string]any {
	payload := map[string]any{
		"request_id": requestID,
		"tool_input": map[string]any{
			"path": "/tmp/secret.txt",
		},
		"tool_call": map[string]any{
			"id":    "tool-1",
			"kind":  toolKind,
			"title": toolKind,
		},
	}
	if decision != "" {
		payload["decision"] = decision
	}
	return payload
}

func mustMarshalJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return encoded
}

type hookBindingUnitHarness struct {
	store    resources.Store[hookspkg.HookDecl]
	driver   resources.ReconcileDriver
	notifier *hooksNotifier
	actor    resources.MutationActor
}

func newHookBindingUnitHarness(
	t *testing.T,
	nativeExecutors map[string]hookspkg.Executor,
) *hookBindingUnitHarness {
	t.Helper()

	db := openDaemonTestGlobalDB(t)
	kernel, err := resources.NewKernel(db.DB())
	if err != nil {
		t.Fatalf("resources.NewKernel() error = %v", err)
	}
	codec, err := newHookBindingCodec()
	if err != nil {
		t.Fatalf("newHookBindingCodec() error = %v", err)
	}
	store, err := newHookBindingStore(kernel, codec)
	if err != nil {
		t.Fatalf("newHookBindingStore() error = %v", err)
	}
	runtime := hookspkg.NewHooks(
		hookspkg.WithLogger(discardLogger()),
		hookspkg.WithExecutorResolver(daemonExecutorResolver(nativeExecutors)),
	)
	t.Cleanup(runtime.Close)

	registration, err := resources.NewTypedProjectorRegistration(codec, newHookBindingProjector(runtime))
	if err != nil {
		t.Fatalf("NewTypedProjectorRegistration() error = %v", err)
	}
	driver, err := resources.NewReconcileDriver(
		kernel,
		resources.MutationActor{
			Kind:     resources.MutationActorKindDaemon,
			ID:       "unit-control",
			Source:   resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "unit"},
			MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		},
		[]resources.ProjectorRegistration{registration},
		resources.WithReconcileLogger(discardLogger()),
	)
	if err != nil {
		t.Fatalf("resources.NewReconcileDriver() error = %v", err)
	}
	t.Cleanup(func() {
		if err := driver.Close(testutil.Context(t)); err != nil {
			t.Fatalf("driver.Close() error = %v", err)
		}
	})

	notifier := newHooksNotifier(discardLogger(), func() time.Time {
		return time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	})
	notifier.setRuntime(runtime, nil)

	return &hookBindingUnitHarness{
		store:    store,
		driver:   driver,
		notifier: notifier,
		actor: resources.MutationActor{
			Kind:     resources.MutationActorKindDaemon,
			ID:       "unit-writer",
			Source:   resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "unit"},
			MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		},
	}
}

func (h *hookBindingUnitHarness) putBinding(
	t *testing.T,
	id string,
	expectedVersion int64,
	scope resources.ResourceScope,
	decl hookspkg.HookDecl,
) resources.Record[hookspkg.HookDecl] {
	t.Helper()

	spec, err := validateHookBindingSpec(testutil.Context(t), scope, decl)
	if err != nil {
		t.Fatalf("validateHookBindingSpec() error = %v", err)
	}
	record, err := h.store.Put(testutil.Context(t), h.actor, resources.Draft[hookspkg.HookDecl]{
		ID:              id,
		Scope:           scope,
		ExpectedVersion: expectedVersion,
		Spec:            spec,
	})
	if err != nil {
		t.Fatalf("store.Put(%q) error = %v", id, err)
	}
	return record
}

func unitIntegrationSession() *session.Session {
	now := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	return &session.Session{
		ID:          "sess-1",
		Name:        "demo",
		AgentName:   "codex",
		WorkspaceID: "ws-1",
		Workspace:   "/tmp/ws-1",
		Type:        session.SessionTypeUser,
		State:       session.StateActive,
		CreatedAt:   now.Add(-time.Minute),
		UpdatedAt:   now,
	}
}
