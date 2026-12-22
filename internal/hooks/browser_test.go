package hooks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestBrowserHooks(t *testing.T) {
	t.Parallel()
	payload := BrowserPayload{
		WorkspaceID:   "ws",
		ProfileID:     "profile",
		TabID:         "brw_1",
		HomeSessionID: "parent",
		URL:           "https://user:pass@example.org/path?token=secret#fragment",
		Actor:         "human",
		FromURL:       "https://user:pass@source.example/a%2Fb?token=secret#fragment",
		ToURL:         "https://user:pass@target.example:8443/next?token=secret#fragment",
		IsRedirect:    true,
	}
	decl := HookDecl{
		Name:         "guard",
		Event:        HookBrowserPreNavigate,
		Mode:         HookModeSync,
		ExecutorKind: HookExecutorNative,
		Timeout:      4 * time.Second,
	}
	t.Run(
		"Should publish the matching deadline and change from optional to required on reload [UT-036]",
		func(t *testing.T) {
			t.Parallel()
			guard := decl
			executor := NewNativeExecutor(
				func(context.Context, RegisteredHook, []byte) ([]byte, error) { return nil, context.DeadlineExceeded },
			)
			h := newTestHooks(
				t,
				WithNativeDeclarationProvider(
					func(context.Context) ([]HookDecl, error) { return []HookDecl{guard}, nil },
				),
				WithExecutorResolver(testExecutorResolver(map[string]Executor{"guard": executor})),
			)
			if err := h.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			before := h.BrowserPolicy("profile", "ws")
			if !before.AllowsUnavailable(0) || before.ChainTimeoutMS != 5000 {
				t.Fatalf("optional policy = %+v", before)
			}
			if _, err := h.DispatchBrowserPreNavigate(t.Context(), payload); err != nil {
				t.Fatal(err)
			}
			guard.Required = true
			guard.Timeout = time.Minute
			if err := h.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			after := h.BrowserPolicy("profile", "ws")
			if after.ChainTimeoutMS != 30000 || after.PolicyVersion <= before.PolicyVersion ||
				after.AllowsUnavailable(before.PolicyVersion) || before.AllowsUnavailable(after.PolicyVersion) {
				t.Fatalf("required policy = %+v", after)
			}
			if _, err := h.DispatchBrowserPreNavigate(t.Context(), payload); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("required error = %v", err)
			}
		},
	)
	t.Run("Should allow two sequential required hooks and dispatch each only once [IT-017]", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			a, b, other := decl, decl, decl
			a.Required, b.Required = true, true
			b.Name, other.Name = "second", "other"
			other.Matcher.WorkspaceID = "other-workspace"
			var calls int
			executor := NewNativeExecutor(func(ctx context.Context, _ RegisteredHook, data []byte) ([]byte, error) {
				calls++
				if strings.Contains(string(data), "secret") {
					t.Fatal("URL query reached hook")
				}
				select {
				case <-time.After(3500 * time.Millisecond):
					return []byte(`{}`), nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			})
			h := newTestHooks(
				t,
				WithNativeDeclarations([]HookDecl{a, b, other}),
				WithExecutorResolver(
					testExecutorResolver(map[string]Executor{"guard": executor, "second": executor, "other": executor}),
				),
			)
			if err := h.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			if p := h.BrowserPolicy("profile", "ws"); p.ChainTimeoutMS != 9000 {
				t.Fatalf("policy = %+v", p)
			}
			got, err := h.DispatchBrowserPreNavigate(t.Context(), payload)
			if err != nil || got.URL != "https://example.org/path" || calls != 2 {
				t.Fatalf("navigation = %+v, calls = %d, error = %v", got, calls, err)
			}
		})
	})
	t.Run("Should remove navigation secrets and hide paths on Vault-tainted tabs", func(t *testing.T) {
		t.Parallel()
		h := newTestHooks(t)
		for _, tainted := range []bool{false, true} {
			request := payload
			request.VaultTainted = tainted
			got, err := h.DispatchBrowserPreNavigate(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			legacy, from, to := "https://example.org", "https://source.example", "https://target.example:8443"
			if !tainted {
				legacy += "/path"
				from += "/a%2Fb"
				to += "/next"
			}
			if got.URL != legacy || got.FromURL != from || got.ToURL != to ||
				got.Actor != request.Actor || !got.IsRedirect {
				t.Fatalf("navigation (tainted = %t) = %+v", tainted, got)
			}
		}
	})
	t.Run("Should stop a denied request before the network boundary", func(t *testing.T) {
		t.Parallel()
		calls := 0
		executor := NewNativeExecutor(func(context.Context, RegisteredHook, []byte) ([]byte, error) {
			calls++
			return []byte(`{"deny":true,"deny_reason":"policy"}`), nil
		})
		h := newTestHooks(
			t,
			WithNativeDeclarations([]HookDecl{decl}),
			WithExecutorResolver(testExecutorResolver(map[string]Executor{"guard": executor})),
		)
		if err := h.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := h.DispatchBrowserPreNavigate(t.Context(), payload); err == nil || calls != 1 {
			t.Fatalf("denied request calls = %d, error = %v", calls, err)
		}
	})
	t.Run("Should publish only scrubbed observations for page and tab events", func(t *testing.T) {
		t.Parallel()
		events := []HookEvent{
			HookBrowserNavigated,
			HookBrowserConsoleError,
			HookBrowserControlTaken,
			HookBrowserLoginRequested, HookBrowserTabOpened, HookBrowserTabClosed,
		}
		seen := make(chan map[string]any, len(events))
		var decls []HookDecl
		executors := make(map[string]Executor)
		for _, event := range events {
			decls = append(
				decls,
				HookDecl{Name: event.String(), Event: event, Mode: HookModeAsync, ExecutorKind: HookExecutorNative},
			)
			executors[event.String()] = terminalCaptureExecutor(t, seen)
		}
		h := newTestHooks(
			t,
			WithNativeDeclarations(decls),
			WithExecutorResolver(testExecutorResolver(executors)),
			WithAsyncWorkerCount(1),
		)
		if err := h.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}
		for i, dispatch := range []func(context.Context, BrowserPayload) (BrowserPayload, error){
			h.DispatchBrowserNavigated, h.DispatchBrowserConsoleError, h.DispatchBrowserControlTaken, h.DispatchBrowserLoginRequested, h.DispatchBrowserTabOpened, h.DispatchBrowserTabClosed,
		} {
			request := payload
			if events[i] == HookBrowserTabOpened || events[i] == HookBrowserTabClosed {
				request.Origin = &BrowserTabOrigin{CreatorKind: "agent", CreatorID: "child", SessionID: "child"}
			}
			if events[i] == HookBrowserTabClosed {
				request.Reason = "closed_by_user"
			}
			if _, err := dispatch(t.Context(), request); err != nil {
				t.Fatal(err)
			}
		}
		h.Close()
		for _, event := range events {
			select {
			case got := <-seen:
				if got["home_session_id"] != "parent" || got["event"] != event.String() {
					t.Fatalf("observation = %+v", got)
				}
				if event == HookBrowserTabOpened || event == HookBrowserTabClosed {
					origin, ok := got["origin"].(map[string]any)
					if !ok || origin["session_id"] != "child" {
						t.Fatalf("tab origin = %+v", got)
					}
				}
				if event == HookBrowserTabClosed {
					if got["url"] != nil || got["reason"] != "closed_by_user" {
						t.Fatalf("closed observation = %+v", got)
					}
				} else if got["url"] != "https://example.org" {
					t.Fatalf("observation = %+v", got)
				}
			default:
				t.Fatalf("missing observation %s", event)
			}
		}
	})
}
