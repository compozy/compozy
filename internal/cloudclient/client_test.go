package cloudclient

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

func TestCloudProxyEnvironment(t *testing.T) {
	// UT-133. ProxyFromEnvironment caches the process environment, so each case runs in a fresh process.
	if mode := os.Getenv("COMPOZY_TEST_CLOUD_PROXY_MODE"); mode != "" {
		testCloudProxyTransport(t, mode)
		return
	}
	t.Parallel()
	for _, tc := range []struct{ name, mode string }{
		{"Should send all cloud traffic through the HTTPS proxy", "proxy"},
		{"Should bypass the proxy for the cloud origin in NO_PROXY", "direct"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			child := exec.CommandContext(t.Context(), path, "-test.run=^TestCloudProxyEnvironment$")
			child.Env = append(os.Environ(), "COMPOZY_TEST_CLOUD_PROXY_MODE="+tc.mode)
			if output, err := child.CombinedOutput(); err != nil {
				t.Fatalf("cloud proxy fixture: %v\n%s", err, output)
			}
		})
	}
}

func testCloudProxyTransport(t *testing.T, mode string) {
	t.Helper()
	const cloudAddress = "cloud.fixture.test:443"
	var mu sync.Mutex
	var connections []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != cloudAddress {
			t.Errorf("proxy got %s %s", r.Method, r.Host)
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(proxy.Close)
	t.Setenv("COMPOZY_CLOUD_URL", "https://"+cloudAddress)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	if mode == "direct" {
		t.Setenv("NO_PROXY", "cloud.fixture.test")
	}
	client, err := newClient(false)
	if err != nil {
		t.Fatal(err)
	}
	transport := client.http.Transport.(*http.Transport)
	t.Cleanup(transport.CloseIdleConnections)
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		mu.Lock()
		connections = append(connections, address)
		mu.Unlock()
		if address == cloudAddress {
			return nil, errors.New("direct cloud connection observed")
		}
		return dial(ctx, network, address)
	}
	if _, err := client.Refresh(t.Context(), "refresh", nil, remoteproto.DeviceRefreshRequest{}); err == nil {
		t.Fatal("expected stubbed refresh failure")
	}
	if _, err := client.PollDeviceFlow(t.Context(), "grant"); err == nil {
		t.Fatal("expected stubbed poll failure")
	}
	if _, err := client.GatePolicy(t.Context()); err == nil {
		t.Fatal("expected stubbed gate-policy failure")
	}
	if _, err := client.OpenComputerControl(t.Context(), "cmp_fixture"); err == nil {
		t.Fatal("expected stubbed WebSocket failure")
	}
	want := proxy.Listener.Addr().String()
	if mode == "direct" {
		want = cloudAddress
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(connections, []string{want, want, want, want}) {
		t.Fatalf("cloud connections = %v, want four requests to %s", connections, want)
	}
}

func TestCloudOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, origin string
		required     bool
	}{
		{name: "Should use staging on development builds", origin: "https://staging.cloud.compozy.com"},
		{name: "Should use production on sign-in-required builds", origin: productionURL, required: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// UT-131. Every operation goes through the same origin and HTTP transport.
			t.Setenv("COMPOZY_CLOUD_URL", "https://staging.cloud.compozy.com")
			client, err := newClient(tc.required)
			if err != nil {
				t.Fatal(err)
			}
			client.http.Transport = accountRoundTrip(func(req *http.Request) (*http.Response, error) {
				got := req.URL.Scheme + "://" + req.URL.Host
				if got != tc.origin {
					t.Errorf("cloud origin = %s, want %s", got, tc.origin)
				}
				return &http.Response{
					StatusCode: http.StatusNoContent,
					Body:       http.NoBody,
					Header:     make(http.Header),
				}, nil
			})
			if err := client.CancelDeviceFlow(t.Context(), "grant"); err != nil {
				t.Fatal(err)
			}
			if err := client.RevokeDevice(t.Context(), Credentials{}, "dev_test"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCloudClientWithBaseURL(t *testing.T) {
	t.Parallel()
	t.Run("Should override origin explicitly without mutating environment", func(t *testing.T) {
		t.Parallel()
		client, err := newClient(true, WithBaseURL("http://127.0.0.1:48481"))
		if err != nil {
			t.Fatalf("newClient(WithBaseURL) error = %v", err)
		}
		if got := client.Origin(); got != "http://127.0.0.1:48481" {
			t.Fatalf("client.Origin() = %q, want %q", got, "http://127.0.0.1:48481")
		}
	})
	t.Run("Should reject invalid explicit base URLs", func(t *testing.T) {
		t.Parallel()
		_, err := newClient(false, WithBaseURL("https://cloud.test/path?q=1"))
		if err == nil || !strings.Contains(err.Error(), "COMPOZY_CLOUD_URL must be an HTTP or HTTPS origin") {
			t.Fatalf("newClient(invalid base URL) error = %v, want HTTP/HTTPS origin validation error", err)
		}
	})
}

func TestCloudBackoff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, code string
		status     int
	}{
		{name: "Should honor rate limiting", code: "rate_limited", status: http.StatusTooManyRequests},
		{name: "Should map cloud unavailability and honor its retry window", code: "account_cloud_unreachable", status: http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
			client, err := newClient(true, WithClock(func() time.Time { return now }))
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			client.http.Transport = accountRoundTrip(func(_ *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return &http.Response{
						StatusCode: tc.status,
						Header:     http.Header{"Retry-After": {"120"}},
						Body:       http.NoBody,
					}, nil
				}
				return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
			})
			_, err = client.StartDeviceFlow(t.Context(), remoteproto.DeviceFlowRequest{})
			failure, ok := errors.AsType[*Failure](err)
			if !ok || failure.Code != tc.code || RetryDelay(now, err) != 120*time.Second {
				t.Fatalf("cloud error = %#v, want %s and 120-second retry", failure, tc.code)
			}
			now = now.Add(119 * time.Second)
			if err := client.CancelDeviceFlow(t.Context(), "grant"); err != failure || calls != 1 {
				t.Fatalf("before retry window: error %v, network calls %d", err, calls)
			}
			now = now.Add(time.Second)
			if err := client.CancelDeviceFlow(t.Context(), "grant"); err != nil || calls != 2 {
				t.Fatalf("after retry window: error %v, network calls %d", err, calls)
			}
		})
	}
}

// Invariant: Cloud retries stay within their group, except for the shared outage wait across ordinary calls.
func TestCloudBackoffGroups(t *testing.T) {
	t.Parallel()
	calls := []struct {
		name string
		send func(context.Context, *Client) error
	}{
		{"sign-in start", func(ctx context.Context, c *Client) error {
			_, err := c.StartDeviceFlow(ctx, remoteproto.DeviceFlowRequest{})
			return err
		}},
		{"sign-in cancel", func(ctx context.Context, c *Client) error { return c.CancelDeviceFlow(ctx, "grant") }},
		{"sign-in poll", func(ctx context.Context, c *Client) error {
			_, err := c.PollDeviceFlow(ctx, "grant")
			return err
		}},
		{"sign-in enroll", func(ctx context.Context, c *Client) error {
			_, err := c.Enroll(ctx, "token", nil, remoteproto.DeviceEnrollRequest{})
			return err
		}},
		{
			"account",
			func(ctx context.Context, c *Client) error { return c.RevokeDevice(ctx, Credentials{}, "dev_test") },
		},
		{"computer", func(ctx context.Context, c *Client) error {
			return c.UpdateRemoteAccess(ctx, "cmp_test", nil, true, nil)
		}},
		{"control link", func(ctx context.Context, c *Client) error {
			_, err := c.OpenComputerControl(ctx, "cmp_test")
			return err
		}},
		{"hosted tunnel", func(ctx context.Context, c *Client) error {
			return c.DeleteHostedTunnel(ctx, "cmp_test", nil)
		}},
		{"push", func(ctx context.Context, c *Client) error {
			_, err := c.PushOutcome(ctx, "cmp_test", nil, "event")
			return err
		}},
	}
	ordinaryCalls := []string{
		"sign-in start",
		"sign-in cancel",
		"account",
		"computer",
		"control link",
		"hosted tunnel",
		"push",
	}
	continuationCalls := []string{"sign-in poll", "sign-in enroll"}
	for _, tc := range []struct {
		name, limited string
		status        int
		blocked       []string
	}{
		{"Should continue an issued grant during a grant creation limit", "sign-in start", http.StatusTooManyRequests,
			[]string{"sign-in start", "sign-in cancel"}},
		{"Should respect rate limiting within grant continuation", "sign-in poll", http.StatusTooManyRequests, continuationCalls},
		{"Should respect service unavailability within grant continuation", "sign-in enroll", http.StatusServiceUnavailable,
			continuationCalls},
		{"Should limit the control link with the other computer calls", "computer", http.StatusTooManyRequests,
			[]string{"computer", "control link"}},
		{"Should limit only phone notifications", "push", http.StatusTooManyRequests, []string{"push"}},
		{"Should stop only hosted tunnel calls when Cloudflare fails", "hosted tunnel", http.StatusServiceUnavailable,
			[]string{"hosted tunnel"}},
		{"Should continue an issued grant during an unrelated outage wait", "account", http.StatusServiceUnavailable, ordinaryCalls},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
			client, err := newClient(true, WithClock(func() time.Time { return now }))
			if err != nil {
				t.Fatal(err)
			}
			limit := true
			requests := 0
			client.http.Transport = accountRoundTrip(func(*http.Request) (*http.Response, error) {
				requests++
				response := &http.Response{StatusCode: http.StatusOK, Header: http.Header{},
					Body: io.NopCloser(strings.NewReader("{}"))}
				if limit {
					response.StatusCode = tc.status
					response.Header.Set("Retry-After", "3600")
				}
				return response, nil
			})
			for _, call := range calls {
				if call.name == tc.limited {
					if err := call.send(t.Context(), client); err == nil {
						t.Fatal("the limited call succeeded")
					}
				}
			}
			limit = false
			var blocked []string
			for _, call := range calls {
				before := requests
				err := call.send(t.Context(), client)
				if requests == before {
					blocked = append(blocked, call.name)
					if RetryDelay(now, err) != time.Hour {
						t.Errorf("%s call failed with %v, want the wait that the cloud asked for", call.name, err)
					}
				} else if slices.Contains(continuationCalls, call.name) && err != nil {
					t.Errorf("%s reached the Cloud but failed: %v", call.name, err)
				}
			}
			if !slices.Equal(blocked, tc.blocked) {
				t.Fatalf("blocked calls = %v, want %v", blocked, tc.blocked)
			}
		})
	}
}

// Only the emitter can check the recipients again after the relay rejects a signed event.
func TestCloudPushRelay(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, kind string
		lifetime   time.Duration
	}{
		{"Should return an alert refusal", remoteproto.PushKindNeedsYou, remoteproto.PushDeliveryLifetime},
		{"Should return a withdrawal refusal", remoteproto.PushKindResolved, remoteproto.PushDeliveryLifetime},
		{"Should preserve a shorter deadline", remoteproto.PushKindNeedsYou, time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
			client, err := newClient(true, WithClock(func() time.Time { return now }))
			if err != nil {
				t.Fatal(err)
			}
			public, key, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			jwk, err := remoteproto.NewPublicJWK(public)
			if err != nil {
				t.Fatal(err)
			}
			event := remoteproto.PushRelayRequest{
				EventID:     "event",
				Kind:        tc.kind,
				SessionID:   "session",
				WorkspaceID: "workspace",
				RequestID:   "crq_card",
				GroupKey:    "group",
				Seq:         now.UnixMilli(),
				ExpiresAt:   now.Add(tc.lifetime),
				Envelopes: []remoteproto.PushEnvelope{
					{DeviceID: "phone"},
				},
				Silent: tc.kind == remoteproto.PushKindResolved,
			}
			if !event.Silent {
				event.Envelopes[0].Fallback = remoteproto.PushFallbackNamed
			}
			calls := 0
			client.http.Transport = accountRoundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				defer req.Body.Close()
				body, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}
				proof := req.Header.Get(remoteproto.ComputerProofHeader)
				if _, err := remoteproto.VerifyComputerProof(
					proof,
					jwk,
					req.Method,
					req.URL.String(),
					body,
					now,
				); err != nil {
					t.Errorf("invalid proof on attempt %d", calls)
				}
				var got remoteproto.PushRelayRequest
				if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got, event) {
					t.Errorf("unexpected notification on attempt %d: %v", calls, err)
				}
				return &http.Response{StatusCode: http.StatusBadRequest,
					Body: io.NopCloser(strings.NewReader(`{"code":"invalid_request"}`))}, nil
			})
			_, err = client.RelayPush(t.Context(), "cmp_test", key, event)
			failure, ok := errors.AsType[*Failure](err)
			if calls != 1 || !ok || failure.Status != http.StatusBadRequest || failure.Code != "invalid_request" {
				t.Fatalf("relay: %d calls, %v", calls, err)
			}
		})
	}
}

type accountRoundTrip func(*http.Request) (*http.Response, error)

func (r accountRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return r(req) }
