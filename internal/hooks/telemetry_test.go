package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHookDispatchLogging(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		level      slog.Level
		failure    error
		optional   bool
		wantRecord bool
	}{
		{"Should keep routine dispatch out of info logs", slog.LevelInfo, nil, false, false},
		{"Should correlate successful dispatch in debug logs", slog.LevelDebug, nil, false, true},
		{"Should correlate dispatch failures in info logs", slog.LevelInfo, errors.New("unavailable"), false, true},
		{"Should keep optional failures visible without blocking dispatch", slog.LevelInfo, errors.New("unavailable"), true, true},
		{"Should keep optional timeouts visible without blocking dispatch", slog.LevelInfo, context.DeadlineExceeded, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			hooks := NewHooks(
				WithLogger(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: tc.level}))),
				WithNativeDeclarations([]HookDecl{{
					Name: "observe-message", Event: HookPromptPostAssemble,
					Mode: HookModeSync, ExecutorKind: HookExecutorNative, Required: !tc.optional,
				}}),
				WithExecutorResolver(func(HookDecl) (Executor, error) {
					return NewTypedNativeExecutor(
						func(context.Context, RegisteredHook, PromptPayload) (PromptPatch, error) {
							if tc.failure != nil {
								return PromptPatch{}, tc.failure
							}
							return PromptPatch{}, nil
						},
					), nil
				}),
			)
			t.Cleanup(hooks.Close)
			if err := hooks.Rebuild(t.Context()); err != nil {
				t.Fatalf("Rebuild() error = %v", err)
			}
			logs.Reset()
			_, err := hooks.DispatchPromptPostAssemble(t.Context(), PromptPayload{
				Event: HookPromptPostAssemble, SessionID: "sess-log", WorkspaceID: "ws-log", TurnID: "turn-log",
			})
			if tc.failure != nil && !tc.optional {
				if !errors.Is(err, tc.failure) {
					t.Fatalf("DispatchPromptPostAssemble() error = %v, want %v", err, tc.failure)
				}
			} else if err != nil {
				t.Fatalf("DispatchPromptPostAssemble() error = %v, want success", err)
			}
			found := false
			for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
				if line == "" {
					continue
				}
				var entry map[string]any
				if err := json.Unmarshal([]byte(line), &entry); err != nil {
					t.Fatalf("decode hook log: %v", err)
				}
				if entry["msg"] != "hook.dispatch.completed" && entry["msg"] != "hook.dispatch.failed" {
					continue
				}
				found = true
				if entry["session_id"] != "sess-log" || entry["workspace_id"] != "ws-log" ||
					entry["turn_id"] != "turn-log" {
					t.Fatalf("hook log lacks correlation: %s", line)
				}
				if tc.failure != nil && (entry["level"] != "WARN" || entry["failed_hook"] != "observe-message" ||
					entry["required"] != !tc.optional) {
					t.Fatalf("hook failure log = %s, want WARN with the failed hook and required policy", line)
				}
				if cause, ok := entry["error"].(string); tc.failure != nil &&
					(!ok || !strings.Contains(cause, tc.failure.Error())) {
					t.Fatalf("hook failure log = %s, want the cause %q", line, tc.failure)
				}
			}
			if found != tc.wantRecord {
				t.Fatalf("dispatch log present = %t, want %t: %s", found, tc.wantRecord, logs.String())
			}
		})
	}
}

func TestHookTelemetrySecurityPatchPersistsAllFields(t *testing.T) {
	t.Parallel()

	writer := &captureHookRunWriter{}
	hooks := newTelemetryTestHooks(t, false, HookDecl{
		Name:         "permission-hook",
		Event:        HookPermissionRequest,
		Mode:         HookModeSync,
		ExecutorKind: HookExecutorNative,
	}, map[string]Executor{
		"permission-hook": NewTypedNativeExecutor(
			func(_ context.Context, _ RegisteredHook, _ PermissionRequestPayload) (PermissionRequestPatch, error) {
				deny := "deny"
				return PermissionRequestPatch{
					Decision: &deny,
					Reason:   new("policy"),
				}, nil
			},
		),
	})

	ctx := WithHookRunWriter(t.Context(), writer)
	_, err := hooks.DispatchPermissionRequest(ctx, PermissionRequestPayload{
		Event:     HookPermissionRequest,
		SessionID: "sess-security",
		Decision:  "allow",
	})
	if err != nil {
		t.Fatalf("DispatchPermissionRequest() error = %v", err)
	}

	record := writer.singleRecord(t)
	if record.HookName != "permission-hook" {
		t.Fatalf("record.HookName = %q, want permission-hook", record.HookName)
	}
	if record.Event != HookPermissionRequest {
		t.Fatalf("record.Event = %q, want %q", record.Event, HookPermissionRequest)
	}
	if record.Source != HookSourceNative {
		t.Fatalf("record.Source = %q, want %q", record.Source, HookSourceNative)
	}
	if record.Mode != HookModeSync {
		t.Fatalf("record.Mode = %q, want %q", record.Mode, HookModeSync)
	}
	if record.Outcome != HookRunOutcomeDenied {
		t.Fatalf("record.Outcome = %q, want %q", record.Outcome, HookRunOutcomeDenied)
	}
	if record.DispatchDepth != 1 {
		t.Fatalf("record.DispatchDepth = %d, want 1", record.DispatchDepth)
	}
	if len(record.PatchApplied) == 0 {
		t.Fatal("record.PatchApplied = nil, want captured security patch")
	}
	if record.Duration <= 0 {
		t.Fatalf("record.Duration = %s, want > 0", record.Duration)
	}
	if record.RecordedAt.IsZero() {
		t.Fatal("record.RecordedAt is zero")
	}
}

func TestHookTelemetryOmitsNonSecurityPatchOutsideDebug(t *testing.T) {
	t.Parallel()

	writer := &captureHookRunWriter{}
	hooks := newTelemetryTestHooks(t, false, HookDecl{
		Name:         "session-hook",
		Event:        HookSessionPostCreate,
		Mode:         HookModeSync,
		ExecutorKind: HookExecutorNative,
	}, map[string]Executor{
		"session-hook": NewTypedNativeExecutor(
			func(_ context.Context, _ RegisteredHook, _ SessionPostCreatePayload) (SessionPostCreatePatch, error) {
				return SessionPostCreatePatch{SessionName: new("patched")}, nil
			},
		),
	})

	ctx := WithHookRunWriter(t.Context(), writer)
	_, err := hooks.DispatchSessionPostCreate(ctx, SessionPostCreatePayload{
		Event:     HookSessionPostCreate,
		SessionID: "sess-normal",
	})
	if err != nil {
		t.Fatalf("DispatchSessionPostCreate() error = %v", err)
	}

	if patch := writer.singleRecord(t).PatchApplied; len(patch) != 0 {
		t.Fatalf("PatchApplied = %s, want omitted in normal mode", patch)
	}
}

func TestHookTelemetryCapturesNonSecurityPatchInDebugMode(t *testing.T) {
	t.Parallel()

	writer := &captureHookRunWriter{}
	hooks := newTelemetryTestHooks(t, true, HookDecl{
		Name:         "session-hook",
		Event:        HookSessionPostCreate,
		Mode:         HookModeSync,
		ExecutorKind: HookExecutorNative,
	}, map[string]Executor{
		"session-hook": NewTypedNativeExecutor(
			func(_ context.Context, _ RegisteredHook, _ SessionPostCreatePayload) (SessionPostCreatePatch, error) {
				return SessionPostCreatePatch{SessionName: new("patched")}, nil
			},
		),
	})

	ctx := WithHookRunWriter(t.Context(), writer)
	_, err := hooks.DispatchSessionPostCreate(ctx, SessionPostCreatePayload{
		Event:     HookSessionPostCreate,
		SessionID: "sess-debug",
	})
	if err != nil {
		t.Fatalf("DispatchSessionPostCreate() error = %v", err)
	}

	record := writer.singleRecord(t)
	if len(record.PatchApplied) == 0 {
		t.Fatal("PatchApplied = nil, want captured patch in debug mode")
	}
}

func TestHookTelemetryRecordsFailureOutcomeAndDuration(t *testing.T) {
	t.Parallel()

	writer := &captureHookRunWriter{}
	hooks := newTelemetryTestHooks(t, false, HookDecl{
		Name:         "failing-hook",
		Event:        HookSessionPostCreate,
		Mode:         HookModeSync,
		ExecutorKind: HookExecutorNative,
	}, map[string]Executor{
		"failing-hook": NewTypedNativeExecutor(
			func(_ context.Context, _ RegisteredHook, _ SessionPostCreatePayload) (SessionPostCreatePatch, error) {
				return SessionPostCreatePatch{}, errors.New("boom")
			},
		),
	})

	ctx := WithHookRunWriter(t.Context(), writer)
	_, err := hooks.DispatchSessionPostCreate(ctx, SessionPostCreatePayload{
		Event:     HookSessionPostCreate,
		SessionID: "sess-failure",
	})
	if err != nil {
		t.Fatalf("DispatchSessionPostCreate() error = %v, want nil for non-required failure", err)
	}

	record := writer.singleRecord(t)
	if record.Outcome != HookRunOutcomeFailed {
		t.Fatalf("record.Outcome = %q, want %q", record.Outcome, HookRunOutcomeFailed)
	}
	if record.Error != "boom" {
		t.Fatalf("record.Error = %q, want boom", record.Error)
	}
	if record.Duration <= 0 {
		t.Fatalf("record.Duration = %s, want > 0", record.Duration)
	}
}

func TestHookTelemetryRecordsAfterTheHookContextEnds(t *testing.T) {
	t.Parallel()

	for _, mode := range []HookMode{HookModeSync, HookModeAsync} {
		t.Run("Should record the timeout of an optional hook in mode "+string(mode), func(t *testing.T) {
			t.Parallel()

			writer := &captureHookRunWriter{}
			completions := &completionContextEmitter{}
			hooks := newTelemetryTestHooks(t, false, HookDecl{
				Name:         "slow-hook",
				Event:        HookSessionPostCreate,
				Mode:         mode,
				Timeout:      time.Millisecond,
				ExecutorKind: HookExecutorNative,
			}, map[string]Executor{
				"slow-hook": NewTypedNativeExecutor(
					func(ctx context.Context, _ RegisteredHook, _ SessionPostCreatePayload) (SessionPostCreatePatch, error) {
						<-ctx.Done()
						return SessionPostCreatePatch{}, ctx.Err()
					},
				),
			})
			t.Cleanup(hooks.Close)

			ctx := WithDispatchEventEmitter(WithHookRunWriter(t.Context(), writer), completions)
			if _, err := hooks.DispatchSessionPostCreate(ctx, SessionPostCreatePayload{
				Event:     HookSessionPostCreate,
				SessionID: "sess-timeout",
			}); err != nil {
				t.Fatalf("DispatchSessionPostCreate() error = %v, want nil for an optional hook", err)
			}
			hooks.Close()

			if record := writer.singleRecord(t); record.Outcome != HookRunOutcomeFailed || record.Error == "" {
				t.Fatalf("record = %#v, want the failure of the hook", record)
			}
			if mode == HookModeAsync {
				return
			}
			if len(completions.errs) != 1 || completions.errs[0] != nil {
				t.Fatalf("completion context errors = %v, want one usable context", completions.errs)
			}
		})
	}

	t.Run("Should send the record to the sink after the session closes its store", func(t *testing.T) {
		t.Parallel()

		writer := &captureHookRunWriter{closed: true}
		sink := &captureTelemetrySink{sessions: make(chan string, 2)}
		hooks := newTelemetryTestHooks(t, false, HookDecl{
			Name:         "late-hook",
			Event:        HookSessionPostCreate,
			Mode:         HookModeSync,
			ExecutorKind: HookExecutorNative,
		}, map[string]Executor{
			"late-hook": NewTypedNativeExecutor(
				func(context.Context, RegisteredHook, SessionPostCreatePayload) (SessionPostCreatePatch, error) {
					return SessionPostCreatePatch{}, nil
				},
			),
		}, WithTelemetrySink(sink))
		if _, err := hooks.DispatchSessionPostCreate(
			WithHookRunWriter(t.Context(), writer),
			SessionPostCreatePayload{Event: HookSessionPostCreate, SessionID: "sess-closed"},
		); err != nil {
			t.Fatalf("DispatchSessionPostCreate() error = %v", err)
		}
		if got := len(sink.sessions); got != 1 {
			t.Fatalf("sink calls = %d, want 1", got)
		}
		if got := <-sink.sessions; got != "sess-closed" {
			t.Fatalf("sink session = %q, want sess-closed", got)
		}
	})
}

func TestHookTelemetryRecordsDroppedAsyncSubmission(t *testing.T) {
	t.Parallel()

	writer := &captureHookRunWriter{}
	blocked := make(chan struct{})
	hooks := NewHooks(
		WithLogger(discardPoolLogger()),
		WithAsyncWorkerCount(1),
		WithAsyncQueueCapacity(1),
		WithNativeDeclarations([]HookDecl{{
			Name:         "async-event",
			Event:        HookEventPreRecord,
			Mode:         HookModeAsync,
			ExecutorKind: HookExecutorNative,
		}}),
		WithExecutorResolver(func(decl HookDecl) (Executor, error) {
			if decl.Name != "async-event" {
				return nil, errors.New("missing executor")
			}
			return NewTypedNativeExecutor(
				func(context.Context, RegisteredHook, EventPreRecordPayload) (EventPreRecordPatch, error) {
					<-blocked
					return EventPreRecordPatch{}, nil
				},
			), nil
		}),
	)
	t.Cleanup(hooks.Close)
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}

	ctx := WithHookRunWriter(t.Context(), writer)
	payload := EventPreRecordPayload{Event: HookEventPreRecord, RecordType: "agent_message"}
	for i := range 3 {
		if _, err := hooks.DispatchEventPreRecord(ctx, payload); err != nil {
			t.Fatalf("DispatchEventPreRecord() #%d error = %v", i+1, err)
		}
	}

	deadline := time.After(time.Second)
	for {
		records := writer.recordsSnapshot()
		if len(records) > 0 {
			record := records[0]
			if record.Outcome != HookRunOutcomeDropped {
				t.Fatalf("record.Outcome = %q, want %q", record.Outcome, HookRunOutcomeDropped)
			}
			if record.Error != errAsyncHookDropped.Error() {
				t.Fatalf("record.Error = %q, want %q", record.Error, errAsyncHookDropped.Error())
			}
			close(blocked)
			return
		}

		select {
		case <-deadline:
			close(blocked)
			t.Fatal("expected dropped async hook telemetry record")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestHookRunObserver(t *testing.T) {
	t.Parallel()

	newObservedHooks := func(t *testing.T, mode HookMode, opts ...Option) *Hooks {
		t.Helper()
		hooks := NewHooks(append([]Option{
			WithLogger(discardPoolLogger()),
			WithNativeDeclarations([]HookDecl{{
				Name: "observed-hook", Event: HookSessionPostCreate, Mode: mode, ExecutorKind: HookExecutorNative,
			}}),
			WithExecutorResolver(func(HookDecl) (Executor, error) {
				return NewTypedNativeExecutor(
					func(context.Context, RegisteredHook, SessionPostCreatePayload) (SessionPostCreatePatch, error) {
						return SessionPostCreatePatch{}, nil
					},
				), nil
			}),
		}, opts...)...)
		t.Cleanup(hooks.Close)
		if err := hooks.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}
		return hooks
	}
	payload := SessionPostCreatePayload{Event: HookSessionPostCreate, SessionID: "sess-observed"}

	t.Run("Should observe a run that the session writer persisted", func(t *testing.T) {
		t.Parallel()

		writer := &captureHookRunWriter{}
		sink := &captureTelemetrySink{sessions: make(chan string, 2)}
		observer := &captureTelemetrySink{sessions: make(chan string, 2)}
		hooks := newObservedHooks(t, HookModeSync, WithTelemetrySink(sink), WithHookRunObserver(observer))
		ctx := WithHookRunWriter(t.Context(), writer)
		if _, err := hooks.DispatchSessionPostCreate(ctx, payload); err != nil {
			t.Fatalf("DispatchSessionPostCreate() error = %v", err)
		}

		writer.singleRecord(t)
		if got := len(sink.sessions); got != 0 {
			t.Fatalf("fallback persistence calls = %d, want 0", got)
		}
		if got := len(observer.sessions); got != 1 {
			t.Fatalf("observer calls = %d, want 1", got)
		}
		if got := <-observer.sessions; got != "sess-observed" {
			t.Fatalf("observed session = %q, want sess-observed", got)
		}
	})

	t.Run("Should observe a run that the fallback sink persisted", func(t *testing.T) {
		t.Parallel()

		sink := &captureTelemetrySink{sessions: make(chan string, 2)}
		observer := &captureTelemetrySink{sessions: make(chan string, 2)}
		hooks := newObservedHooks(t, HookModeSync, WithTelemetrySink(sink), WithHookRunObserver(observer))
		if _, err := hooks.DispatchSessionPostCreate(t.Context(), payload); err != nil {
			t.Fatalf("DispatchSessionPostCreate() error = %v", err)
		}
		if got, want := len(sink.sessions), 1; got != want {
			t.Fatalf("fallback persistence calls = %d, want %d", got, want)
		}
		if got, want := len(observer.sessions), 1; got != want {
			t.Fatalf("observer calls = %d, want %d", got, want)
		}
	})

	t.Run("Should not observe a hook that the nesting limit refused", func(t *testing.T) {
		t.Parallel()

		writer := &captureHookRunWriter{}
		observer := &captureTelemetrySink{sessions: make(chan string, 2)}
		hooks := newObservedHooks(t, HookModeAsync, WithHookRunObserver(observer))
		ctx := context.WithValue(t.Context(), dispatchDepthContextKey{}, maxDispatchDepth)
		if _, err := hooks.DispatchSessionPostCreate(WithHookRunWriter(ctx, writer), payload); err != nil {
			t.Fatalf("DispatchSessionPostCreate() error = %v", err)
		}
		hooks.Close()

		if got, want := writer.singleRecord(t).Outcome, HookRunOutcomeSkipped; got != want {
			t.Fatalf("record.Outcome = %q, want %q", got, want)
		}
		if got := len(observer.sessions); got != 0 {
			t.Fatalf("observer calls = %d, want 0", got)
		}
	})
}

func TestContinueDispatch(t *testing.T) {
	t.Parallel()

	t.Run("Should count detached work toward the nesting limit", func(t *testing.T) {
		t.Parallel()

		source, depth, err := enterDispatch(t.Context(), HookSessionPostCreate)
		if err != nil {
			t.Fatalf("enterDispatch() error = %v", err)
		}
		detached, err := ContinueDispatch(t.Context(), source, 0)
		if err != nil {
			t.Fatalf("ContinueDispatch() error = %v", err)
		}
		if got := DispatchDepth(detached); got != depth {
			t.Fatalf("DispatchDepth() = %d, want %d", got, depth)
		}
	})

	t.Run("Should refuse detached work that leaves no level for its own hooks", func(t *testing.T) {
		t.Parallel()

		if _, err := ContinueDispatch(t.Context(), t.Context(), maxDispatchDepth); !errors.Is(
			err, ErrDispatchDepthExceeded,
		) {
			t.Fatalf("ContinueDispatch() error = %v, want %v", err, ErrDispatchDepthExceeded)
		}
	})
}

type captureHookRunWriter struct {
	mu      sync.Mutex
	records []HookRunRecord
	closed  bool
}

// RecordHookRun refuses an ended context and a closed store, as the session store does.
func (c *captureHookRunWriter) RecordHookRun(ctx context.Context, record HookRunRecord) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return ErrHookRunWriterClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.records = append(c.records, cloneTelemetryRecord(record))
	return nil
}

// completionContextEmitter keeps the state of the context of each completion event.
type completionContextEmitter struct {
	errs []error
}

func (e *completionContextEmitter) EmitHookDispatchEvent(
	ctx context.Context,
	_ any,
	_ RegisteredHook,
	phase DispatchPhase,
	_ HookRunOutcome,
	_ error,
	_ int,
	_ time.Time,
) {
	if phase == DispatchPhaseComplete {
		e.errs = append(e.errs, ctx.Err())
	}
}

func (c *captureHookRunWriter) singleRecord(t *testing.T) HookRunRecord {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if got, want := len(c.records), 1; got != want {
		t.Fatalf("len(records) = %d, want %d", got, want)
	}
	return c.records[0]
}

func (c *captureHookRunWriter) recordsSnapshot() []HookRunRecord {
	c.mu.Lock()
	defer c.mu.Unlock()

	records := make([]HookRunRecord, len(c.records))
	for i, record := range c.records {
		records[i] = cloneTelemetryRecord(record)
	}
	return records
}

func newTelemetryTestHooks(
	t *testing.T,
	debug bool,
	decl HookDecl,
	executors map[string]Executor,
	opts ...Option,
) *Hooks {
	t.Helper()

	hooks := NewHooks(append([]Option{
		WithLogger(discardPoolLogger()),
		WithDebugPatchAudit(debug),
		WithNativeDeclarations([]HookDecl{decl}),
		WithExecutorResolver(func(decl HookDecl) (Executor, error) {
			executor, ok := executors[decl.Name]
			if !ok {
				return nil, errors.New("missing executor")
			}
			return executor, nil
		}),
	}, opts...)...)
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}
	return hooks
}

func cloneTelemetryRecord(src HookRunRecord) HookRunRecord {
	cloned := src
	cloned.PatchApplied = append(json.RawMessage(nil), src.PatchApplied...)
	return cloned
}
