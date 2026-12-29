package remoteproto

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHostedProbeDescriptor(t *testing.T) {
	t.Parallel()
	const hostname = "host.example.com"
	origin := &url.URL{Scheme: "https", Host: hostname}

	for _, tc := range []struct {
		name, body, kind, model string
	}{
		{"Should accept a peer without machine fields", `{"computer_id":"cmp_fixture"}`, "", ""},
		{"Should ignore an unknown kind", `{"device_kind":"phone","model":"  Mac mini "}`, "", "Mac mini"},
		{"Should discard private values", `{"device_kind":"server","model":"serial: 123"}`, "server", ""},
		{
			"Should bound the model by characters",
			`{"model":"` + strings.Repeat("é", 65) + `"}`, "", strings.Repeat("é", 64),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &http.Client{Transport: probeRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body)), Request: req,
				}, nil
			})}
			got, err := FetchDescriptor(t.Context(), origin, client)
			if err != nil || got.DeviceKind != tc.kind || got.Model != tc.model {
				t.Fatalf("machine = %q %q, error = %v", got.DeviceKind, got.Model, err)
			}
		})
	}

	t.Run(
		"Should recover from a cached negative answer with verified TLS for the assigned hostname",
		func(t *testing.T) {
			t.Parallel()
			edge := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Host != hostname || req.TLS.ServerName != hostname || req.URL.Path != DescriptorPath {
					t.Errorf(
						"unexpected edge request: host %q, SNI %q, path %q",
						req.Host,
						req.TLS.ServerName,
						req.URL.Path,
					)
					http.NotFound(w, req)
					return
				}
				if _, err := io.WriteString(w, `{"computer_id":"cmp_fixture","browser_sign_in":true}`); err != nil {
					t.Errorf("write descriptor: %v", err)
				}
			}))
			t.Cleanup(edge.Close)
			edgeTransport, ok := edge.Client().Transport.(*http.Transport)
			if !ok {
				t.Fatal("TLS fixture did not supply an HTTP transport")
			}
			public := edgeTransport.Clone()
			t.Cleanup(public.CloseIdleConnections)
			dialer := &net.Dialer{}
			public.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, edge.Listener.Addr().String())
			}
			client := &http.Client{Timeout: time.Second, Transport: hostedProbeTransport{
				system: probeDNSFailure(hostname), public: public,
			}}
			descriptor, err := FetchDescriptor(t.Context(), origin, client)
			if err != nil || descriptor.ComputerID != "cmp_fixture" || !descriptor.BrowserSignIn {
				t.Fatalf("descriptor = %+v, error = %v", descriptor, err)
			}
		},
	)

	t.Run("Should report that the assigned hostname has no address when both resolvers fail", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{Transport: hostedProbeTransport{
			system: probeDNSFailure(hostname), public: probeDNSFailure(hostname),
		}}
		if _, err := FetchDescriptor(t.Context(), origin, client); !errors.Is(err, ErrDescriptorDNS) {
			t.Fatalf("descriptor error = %v, want %v", err, ErrDescriptorDNS)
		}
	})

	t.Run("Should keep the wait that a rate-limited route asks for", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			status int
			header string
			want   time.Duration
		}{
			{"a relay limit", http.StatusTooManyRequests, "90", 90 * time.Second},
			{"an overloaded computer", http.StatusServiceUnavailable, "5", 5 * time.Second},
			{"a limit without a time", http.StatusTooManyRequests, "", 0},
			{"another failure", http.StatusBadGateway, "90", 0},
		} {
			client := &http.Client{Transport: probeRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: tc.status, Header: http.Header{"Retry-After": {tc.header}},
					Body: http.NoBody, Request: req,
				}, nil
			})}
			_, err := FetchDescriptor(t.Context(), origin, client)
			var wait time.Duration
			if refusal, ok := errors.AsType[*DescriptorRefusal](err); ok {
				wait = refusal.RetryAfter
			}
			if !errors.Is(err, ErrDescriptorUnavailable) || wait != tc.want {
				t.Fatalf("%s: error = %v, wait = %s, want %s", tc.name, err, wait, tc.want)
			}
		}
	})

	t.Run("Should keep an unrelated proxy DNS failure out of the public resolver", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{Transport: hostedProbeTransport{
			system: probeDNSFailure("proxy.example.com"),
			public: probeRoundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("unexpected public lookup for the proxy")
				return nil, ErrDescriptorUnavailable
			}),
		}}
		if _, err := FetchDescriptor(t.Context(), origin, client); !errors.Is(err, ErrDescriptorUnavailable) {
			t.Fatalf("descriptor error = %v, want %v", err, ErrDescriptorUnavailable)
		}
	})
}

type probeRoundTripFunc func(*http.Request) (*http.Response, error)

func (f probeRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func probeDNSFailure(name string) probeRoundTripFunc {
	return func(*http.Request) (*http.Response, error) {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
}
