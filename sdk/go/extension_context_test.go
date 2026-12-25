package compozysdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestReadyCallbackLifecycleDrain(t *testing.T) {
	t.Parallel()

	t.Run("Should exclude callback errors accepted after the deadline decision", func(t *testing.T) {
		t.Parallel()

		lifecycle := newReadyCallbackLifecycle()
		started := make(chan struct{})
		release := make(chan struct{})
		released := false
		t.Cleanup(func() {
			if !released {
				close(release)
			}
		})
		lateErr := errors.New("late callback failure")
		lifecycle.start(func(context.Context) error {
			close(started)
			<-release
			return lateErr
		})
		waitForReadyLifecycleSignal(t, started, "ready callback did not start")

		lifecycle.stop()
		deadlineCtx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
		defer cancel()
		result := lifecycle.drain(deadlineCtx)
		if !errors.Is(result.waitErr, context.DeadlineExceeded) {
			t.Fatalf("drain wait error = %v, want context.DeadlineExceeded", result.waitErr)
		}
		if result.callbackErr != nil {
			t.Fatalf("drain callback error = %v, want nil before late completion", result.callbackErr)
		}

		close(release)
		released = true
		waitForReadyLifecycleSignal(t, lifecycle.done, "ready callback did not complete")
		if result.callbackErr != nil {
			t.Fatalf("drain callback error changed to %v after decision", result.callbackErr)
		}
	})

	t.Run("Should prefer observable completion when deadline and done are ready", func(t *testing.T) {
		t.Parallel()

		lifecycle := newReadyCallbackLifecycle()
		callbackErr := errors.New("callback failure")
		lifecycle.start(func(context.Context) error {
			return callbackErr
		})
		lifecycle.stop()
		waitForReadyLifecycleSignal(t, lifecycle.done, "ready callback did not complete")

		deadlineCtx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
		defer cancel()
		result := lifecycle.drain(deadlineCtx)
		if result.waitErr != nil {
			t.Fatalf("drain wait error = %v, want completed lifecycle", result.waitErr)
		}
		if !errors.Is(result.callbackErr, callbackErr) {
			t.Fatalf("drain callback error = %v, want %v", result.callbackErr, callbackErr)
		}
	})
}

func waitForReadyLifecycleSignal(t *testing.T, signal <-chan struct{}, failure string) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(time.Second):
		t.Fatal(failure)
	}
}

func TestExtensionHookDispatch(t *testing.T) {
	t.Parallel()
	t.Run("Should run a single hook without initialization", func(t *testing.T) {
		t.Parallel()
		extension := NewExtension(
			ExtensionDefinition{Name: "sample", Version: "1.0.0", Subprocess: DescribeSubprocess{Command: "./bin"}},
		)
		err := extension.Hook(
			"prompt.post_assemble",
			HookOptions{Profile: "finance"},
			func(_ context.Context, input json.RawMessage) (any, error) {
				return map[string]json.RawMessage{"patch": input}, nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		description, err := extension.Describe()
		if err != nil {
			t.Fatal(err)
		}
		if len(description.HookEvents) != 1 || !description.HookEvents[0].Handler ||
			description.HookEvents[0].Profile != "finance" {
			t.Fatalf("hook descriptions = %#v", description.HookEvents)
		}
		var output bytes.Buffer
		if err := extension.runHook(
			t.Context(),
			"prompt.post_assemble",
			strings.NewReader(`{"prompt":"hello"}`),
			&output,
		); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(output.String()); got != `{"patch":{"prompt":"hello"}}` {
			t.Fatalf("hook output = %s", got)
		}
		if err := extension.runHook(
			t.Context(),
			"prompt.post_assemble",
			strings.NewReader(`{}{}`),
			&output,
		); err == nil {
			t.Fatal("expected trailing input rejection")
		}
	})
}
