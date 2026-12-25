package browser

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

func requireCode(t *testing.T, err error, code ErrorCode) {
	t.Helper()
	if !errors.Is(err, &Error{Code: code}) {
		t.Fatalf("error = %v, want %s", err, code)
	}
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type hookRecorder struct{ calls []string }

func (h *hookRecorder) PreNavigate(_ context.Context, hook NavigationHook, _ NavigationRequest) (bool, error) {
	h.calls = append(h.calls, hook.Name)
	if hook.Name == "offline" {
		return false, context.DeadlineExceeded
	}
	return hook.Name != "deny", nil
}

func TestNavGuardOriginBlock(t *testing.T) {
	t.Parallel()
	t.Run("Should protect wildcard listeners from interface aliases and DNS changes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		g := NavGuard{
			Origins: []string{"http://0.0.0.0:4190", "http://[::]:4191"},
			interfaceAddrs: func() ([]net.Addr, error) {
				return []net.Addr{
					&net.IPNet{IP: net.ParseIP("192.0.2.3")},
					&net.IPNet{IP: net.ParseIP("2001:db8::3")},
				}, nil
			},
			LookupIP: func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("192.0.2.9"), netip.MustParseAddr("192.0.2.3")}, nil
			},
		}
		for _, raw := range []string{"http://192.0.2.3:4190", "http://[2001:db8::3]:4191", "http://alias.test:4190"} {
			requireCode(t, g.CheckURL(ctx, raw, true), ErrorCodeNavigationBlocked)
		}
		requireOK(t, g.CheckURL(ctx, "http://192.0.2.9:4190", true))
		requireOK(t, g.CheckURL(ctx, "http://192.0.2.3:5173", true))
		g.LookupIP = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("192.0.2.9")}, nil
		}
		const raw = "http://alias.test:4190"
		requireOK(t, g.CheckURL(ctx, raw, true))
		requireCode(t, g.Check(ctx, NavigationRequest{URL: raw}, nil), ErrorCodeNavigationBlocked)
		page := &servicePage{}
		tab := &liveTab{driver: page}
		p := pageEvent{Type: resourceDocument}
		p.Response.URL, p.Response.RemoteIPAddress = raw, "::ffff:192.0.2.3"
		requireOK(
			t,
			tab.handlePageEvent(ctx, &ServiceConfig{Guard: g}, CDPEvent{Method: cdpNetworkResponseReceived}, p),
		)
		methods := page.recordedMethods()
		if tab.blockedCount() != 1 || !slices.Equal(methods, []string{"Page.stopLoading"}) {
			t.Fatalf("response handling = %v", methods)
		}
		// A frame of another renderer stops with its page. Its response is not the navigation of the tab.
		stops := 0
		tab.driver = mockPage{call: func(_ context.Context, sid string, _ uint64, method string, _, _ any) error {
			if sid != "" || method != "Page.stopLoading" {
				return invalidAction()
			}
			stops++
			return nil
		}}
		tab.logs = NewLogBuffers("tab", &RedactedValues{})
		frame := CDPEvent{SessionID: "frame", Method: cdpNetworkResponseReceived}
		requireOK(t, tab.handlePageEvent(ctx, &ServiceConfig{Guard: g}, frame, p))
		logs, err := tab.logs.Read(LogsRequest{FailedOnly: true})
		requireOK(t, err)
		if tab.blockedCount() != 1 || stops != 1 || len(logs.Entries) != 1 ||
			logs.Entries[0].URL != raw || logs.Entries[0].ErrorText != loadBlocked {
			t.Fatalf("Frame response: blocked %d, logs %+v", tab.blockedCount(), logs.Entries)
		}
	})
	t.Run("Should stop a blocked response across a commit and a new navigation attempt", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			cfg := &ServiceConfig{Guard: NavGuard{Origins: []string{"http://127.0.0.1:4190"}}}
			tab := &liveTab{}
			stops := 0
			tab.driver = mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, _ any) error {
				if method != "Page.stopLoading" {
					return invalidAction()
				}
				stops++
				if stops == 1 {
					tab.nav.attempt = &navigationAttempt{}
					return cdp.ErrInactivePage
				}
				return nil
			}}
			response := pageEvent{Type: resourceDocument}
			response.Response.URL, response.Response.RemoteIPAddress = "http://alias.test:4190", "127.0.0.1"
			event := CDPEvent{Method: cdpNetworkResponseReceived}
			commitDuringPageRetry(t, tab, response.Response.URL, func() error {
				return tab.handlePageEvent(t.Context(), cfg, event, response)
			})
			blocked, visit := tab.blockedCount(), tab.nav.visitGeneration
			if stops != 2 || blocked != 1 || visit != 1 {
				t.Fatalf("Stop calls = %d, blocked = %d, visit = %d", stops, blocked, visit)
			}
		})
	})
	t.Run("Should block disallowed schemes and protected origins before hook dispatch", func(t *testing.T) {
		t.Parallel()
		hooks := &hookRecorder{}
		g := NavGuard{
			Origins:    []string{"http://127.0.0.1:4190", "https://hosted.example", "https://product.example:8181"},
			Dispatcher: hooks,
			LookupIP: func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			},
		}
		for _, raw := range []string{
			"JavaScript:1",
			"file:///tmp",
			"chrome://settings",
			"devtools://x",
			"view-source:https://x",
			"filesystem:https://x",
			"data:,x",
			"ws://localhost.:4190",
			"http://127.1:4190",
			"https://[::ffff:127.0.0.1]:4190",
			"http://[::1]:4190",
			"http://alias.example:4190",
			"http://2130706433:4190",
			"https://hosted.example.:0443",
			"https://PRODUCT.example:8181/",
			"blob:https://hosted.example/id",
		} {
			requireCode(
				t,
				g.Check(t.Context(), NavigationRequest{URL: raw, TopLevel: true}, []NavigationHook{{Name: "audit"}}),
				ErrorCodeNavigationBlocked,
			)
		}
		requireCode(t, g.CheckURL(t.Context(), "http://localhost:4190/api", false), ErrorCodeNavigationBlocked)
		requireOK(t, g.CheckURL(t.Context(), "data:image/png;base64,x", false))
		requireOK(t, g.CheckURL(t.Context(), "http://localhost:5173", true))
		if len(hooks.calls) != 0 {
			t.Fatal(hooks.calls)
		}
	})
	t.Run(
		"Should preserve chain order and fail closed only for explicit denials and required failures",
		func(t *testing.T) {
			t.Parallel()
			h := &hookRecorder{}
			g := NavGuard{Dispatcher: h}
			req := NavigationRequest{URL: "https://example.org"}
			hooks := []NavigationHook{
				{Name: "offline", Timeout: 3500 * time.Millisecond},
				{Name: "allow", Required: true, Timeout: 3500 * time.Millisecond},
			}
			if HookChainDeadline(hooks) != 8*time.Second ||
				HookChainDeadline([]NavigationHook{{Timeout: time.Hour}}) != 30*time.Second {
				t.Fatal("wrong chain budget")
			}
			requireOK(t, g.Check(t.Context(), req, hooks))
			if !slices.Equal(h.calls, []string{"offline", "allow"}) {
				t.Fatal(h.calls)
			}
			hooks[0].Required = true
			requireCode(t, g.Check(t.Context(), req, hooks), ErrorCodeNavigationBlocked)
			requireCode(t, g.Check(t.Context(), req, []NavigationHook{{Name: "deny"}}), ErrorCodeNavigationBlocked)
		},
	)
}
