package providerproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
)

const credentialsPath = "/v8/management/credentials"

func fixture(t *testing.T) (*Service, *proxytest.Server, *bytes.Buffer) {
	t.Helper()
	srv := proxytest.New(t)
	var logs bytes.Buffer
	refs := map[string]string{}
	s := New(
		Options{
			Config:  config.DefaultProviderProxyConfig(),
			Logger:  slog.New(slog.NewJSONHandler(&logs, nil)),
			Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				for k, x := range v {
					refs[k] = x
				}
				return nil
			},
		},
	)
	v, err := s.Connect(
		t.Context(),
		ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
	)
	if err != nil || v.State != "connected" || v.Version != "8.1.36" {
		t.Fatal("connection failed")
	}
	return s, srv, &logs
}

func TestConnection(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the connection after a refused or obsolete candidate", func(t *testing.T) {
		s, srv, _ := fixture(t)
		for _, tc := range []struct {
			code        int
			path, state string
		}{{401, "/v1/models", "client_key_refused"}, {403, credentialsPath, "management_key_refused"}, {404, credentialsPath, "update_required"}} {
			srv.Set(tc.path, proxytest.Response{Status: tc.code})
			_, err := s.Check(t.Context())
			if err == nil || s.Status().State != tc.state {
				t.Fatal(tc.state)
			}
			srv.Set("/v1/models", proxytest.Response{Status: 200, Body: `{"data":[]}`})
		}
	})
	t.Run("Should stop concurrent management calls after the first refusal", func(t *testing.T) {
		s, srv, _ := fixture(t)
		a := s.Accounts("codex")[0]
		srv.Set(credentialsPath, proxytest.Response{Status: 401})
		before := srv.Hits(credentialsPath)
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() { _, _ = s.client.Accounts(t.Context()) })
		}
		wg.Wait()
		for range 10 {
			_, _ = s.Poll(t.Context())
		}
		_, _ = s.ReadUsage(t.Context(), a)
		if srv.Hits(credentialsPath) != before+1 || srv.Hits(management+"requests/api-call") != 0 {
			t.Fatal("repeated management attempt")
		}
		_, _ = s.Check(t.Context())
		if srv.Hits(credentialsPath) != before+2 {
			t.Fatal("explicit check did not retry")
		}
		other := proxytest.New(t)
		if _, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: other.URL, ClientKey: other.ClientKey, ManagementKey: other.ManagementKey},
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should refuse redirects and oversized bodies and disable absent verification", func(t *testing.T) {
		s, srv, _ := fixture(t)
		if err := s.Recheck(t.Context(), s.Accounts("codex")[0].ID); err == nil || s.Status().Recheck.Available {
			t.Fatal("unexpected verification")
		}
		for _, r := range []proxytest.Response{{Status: 302, Location: srv.URL + "/other"}, {Status: 200, Body: strings.Repeat(" ", maxBody) + `{"data":[]}`}} {
			srv.Set("/v1/models", r)
			if _, err := s.Check(t.Context()); err == nil || srv.Hits("/other") != 0 {
				t.Fatal("unsafe response")
			}
		}
	})
	t.Run("Should refresh stale pools and adapt to activity", func(t *testing.T) {
		s, srv, _ := fixture(t)
		if s.Interval() != 5*time.Minute {
			t.Fatal("idle interval")
		}
		release := s.Active()
		if s.Interval() != 30*time.Second {
			t.Fatal("active interval")
		}
		release()
		srv.Set(credentialsPath, proxytest.Response{Status: 503})
		for i, want := range []PoolStatus{Open, Open, Unknown} {
			_, _ = s.Poll(t.Context())
			if p, ok := s.Pool("codex", ""); !ok || p.Status != want {
				t.Fatalf("poll %d: %v", i, p.Status)
			}
		}
		srv.Set(
			credentialsPath,
			proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"codex","auth_index":"one","quota_blocked":true}]}`,
			},
		)
		if _, err := s.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		if p, _ := s.Pool("codex", ""); p.Status != Waiting || s.Interval() != 30*time.Second {
			t.Fatal("pool did not recover")
		}
	})
	t.Run("Should exclude credentials and private identifiers from all projections", func(t *testing.T) {
		s, srv, logs := fixture(t)
		route, err := s.Route(t.Context(), "codex")
		if err != nil || route == nil {
			t.Fatal("missing route")
		}
		a := s.Accounts("codex")[0]
		for _, v := range []any{route, *route, a, &a, s.Status(), Failure("unreachable", srv.URL), Failure("client_key_refused", ""), Failure("management_key_refused", ""), Failure("update_required", "")} {
			data, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(logs, "%v %+v %#v %s", v, v, v, data)
			s.opt.Logger.Info("projection", "value", v)
		}
		for _, needle := range []string{srv.ClientKey, srv.ManagementKey, "fixture-index", "fixture-private"} {
			if strings.Contains(logs.String(), needle) {
				t.Fatal("private data in output")
			}
		}
	})
}

func TestRouteDiscovery(t *testing.T) {
	t.Parallel()
	s, srv, _ := fixture(t)
	srv.Set(
		credentialsPath,
		proxytest.Response{
			Status: 200,
			Body:   `{"files":[{"provider":"claude","auth_index":"a"},{"provider":"antigravity","auth_index":"b"}]}`,
		},
	)
	if _, err := s.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p, routed := s.Pool("codex", ""); !routed || p.Status != NoAccount {
		t.Fatal("lost configured route")
	}
	if _, routed := s.Pool("claude", ""); routed {
		t.Fatal("adopted a new provider without consent")
	}
	cfg := config.Config{
		Providers: map[string]config.ProviderConfig{"claude": {Command: "custom"}, "agy": {Command: "custom"}},
	}
	s.Apply(t.Context(), &cfg, false)
	v, err := s.Connect(
		t.Context(),
		ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
	)
	if err != nil || v.Providers[0].ActiveRoute != "proxy" || !v.Providers[0].CommandOverride ||
		v.Providers[2].ActiveRoute != "custom_command" {
		t.Fatal("lost command facts")
	}
	before := srv.Hits(credentialsPath)
	srv.Set("/v1/models", proxytest.Response{Status: 200, Body: `{"data":[{"id":"chat","owned_by":"openai"}]}`})
	v, err = s.Connect(t.Context(), ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey})
	if err != nil || v.HasManagementKey || v.Recheck.Available || v.Providers[1].ActiveRoute != "proxy" ||
		srv.Hits(credentialsPath) != before {
		t.Fatal("model discovery failed")
	}
}

func TestComputePool(t *testing.T) {
	t.Parallel()
	now := time.Now()
	soon, later := now.Add(time.Minute), now.Add(time.Hour)
	quota := Block{Quota: true, RetryAt: &later}
	other := Block{RetryAt: &soon}
	account := func(b Block) Account { return Account{Family: "codex", State: "waiting", Blocks: []Block{b}} }
	open := Account{Family: "codex", State: "available"}
	for _, tc := range []struct {
		name, model string
		accounts    []Account
		want        PoolStatus
		retry       *time.Time
	}{
		{"signed out", "", []Account{{Family: "codex", State: "off"}, {Family: "codex", State: "needs_sign_in"}}, NoAccount, nil},
		{"available", "", []Account{open, account(quota)}, Open, nil},
		{"mixed", "", []Account{account(other), account(quota)}, Unknown, nil},
		{"first reset", "", []Account{account(quota), account(Block{Quota: true, RetryAt: &soon})}, Waiting, &soon},
		{"no reset", "", []Account{account(Block{Quota: true})}, Waiting, nil},
		{"match", "a", []Account{account(Block{Model: "a", Quota: true})}, Waiting, nil},
		{"other model", "b", []Account{account(Block{Model: "a", Quota: true})}, Open, nil},
		{"unmatched", "", []Account{account(Block{Model: "a", Quota: true})}, Open, nil},
		{"complete", "b", []Account{account(quota)}, Waiting, &later},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ComputePool(tc.accounts, "codex", tc.model, now)
			if p.Status != tc.want || (p.ReopensAt == nil) != (tc.retry == nil) ||
				tc.retry != nil && !tc.retry.Equal(*p.ReopensAt) {
				t.Fatalf("pool=%+v", p)
			}
		})
	}
}

func TestRouteFreshnessAndSelection(t *testing.T) {
	t.Parallel()
	t.Run("Should reuse fresh check within 30s and recheck once stale", func(t *testing.T) {
		srv := proxytest.New(t)
		now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		var clockMu sync.Mutex
		refs := map[string]string{}
		s := New(Options{
			Config: config.DefaultProviderProxyConfig(),
			Now: func() time.Time {
				clockMu.Lock()
				defer clockMu.Unlock()
				return now
			},
			Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				for k, x := range v {
					refs[k] = x
				}
				return nil
			},
		})
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey,
		}); err != nil {
			t.Fatal(err)
		}
		hitsBefore := srv.Hits("/v1/models")
		route, err := s.Route(t.Context(), "codex")
		if err != nil || route == nil {
			t.Fatalf("Route(fresh) = %v, %v", route, err)
		}
		if srv.Hits("/v1/models") != hitsBefore {
			t.Fatalf("fresh route unexpectedly queried /v1/models")
		}
		// Unrouted provider, alias, and agy stay direct (nil, nil).
		for _, directID := range []string{"claude", "agy", "codex-custom-alias"} {
			r, err := s.Route(t.Context(), directID)
			if err != nil || r != nil {
				t.Fatalf("Route(%q) = %v, %v; want nil, nil", directID, r, err)
			}
		}

		// Advance 30s: stale route triggers a live check.
		clockMu.Lock()
		now = now.Add(30 * time.Second)
		clockMu.Unlock()
		route2, err := s.Route(t.Context(), "codex")
		if err != nil || route2 == nil || route2.ID != route.ID {
			t.Fatalf("Route(stale) = %v, %v", route2, err)
		}
		if srv.Hits("/v1/models") != hitsBefore+1 {
			t.Fatalf("stale route hits = %d, want %d", srv.Hits("/v1/models"), hitsBefore+1)
		}

		// Advance 30s with client key refused: must fail with Problem, never fall back to nil, nil.
		srv.Set("/v1/models", proxytest.Response{Status: 401})
		clockMu.Lock()
		now = now.Add(30 * time.Second)
		clockMu.Unlock()
		route3, err := s.Route(t.Context(), "codex")
		if route3 != nil || err == nil {
			t.Fatalf("Route(refused) = %v, %v; want error", route3, err)
		}
		if p, ok := err.(*Problem); !ok || p.Code != "provider_proxy_client_key_refused" {
			t.Fatalf("Route(refused) err = %v", err)
		}
	})

	t.Run("Should keep management refusal guard closed during automatic route checks", func(t *testing.T) {
		srv := proxytest.New(t)
		now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		var clockMu sync.Mutex
		refs := map[string]string{}
		s := New(Options{
			Config: config.DefaultProviderProxyConfig(),
			Now: func() time.Time {
				clockMu.Lock()
				defer clockMu.Unlock()
				return now
			},
			Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				for k, x := range v {
					refs[k] = x
				}
				return nil
			},
		})
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey,
		}); err != nil {
			t.Fatal(err)
		}
		srv.Set(credentialsPath, proxytest.Response{Status: 401})
		if _, err := s.Poll(t.Context()); err == nil {
			t.Fatal("expected management_key_refused from Poll")
		}
		mgmtHits := srv.Hits(credentialsPath)

		clockMu.Lock()
		now = now.Add(31 * time.Second)
		clockMu.Unlock()
		route, err := s.Route(t.Context(), "codex")
		if err != nil || route == nil {
			t.Fatalf("Route(management refused) = %v, %v; want valid route", route, err)
		}
		if srv.Hits(credentialsPath) != mgmtHits {
			t.Fatalf("automatic route check bypassed management refusal guard")
		}
	})

	t.Run("Should bound lock wait within route check deadline", func(t *testing.T) {
		s, _, _ := fixture(t)
		s.mu.Lock()
		s.routeCheckedAt = time.Time{}
		s.mu.Unlock()
		// Hold operation lock to simulate an in-flight slow poll.
		s.lockOpBlocking()
		defer s.unlockOp()

		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		route, err := s.Route(ctx, "codex")
		if route != nil || err == nil {
			t.Fatalf("Route(locked) = %v, %v; want unreachable error", route, err)
		}
		if p, ok := err.(*Problem); !ok || p.Code != "provider_proxy_unreachable" {
			t.Fatalf("Route(locked) err = %v", err)
		}
	})

	t.Run("Should change route identity when client key rotates", func(t *testing.T) {
		s, srv, _ := fixture(t)
		first, err := s.Route(t.Context(), "codex")
		if err != nil || first == nil {
			t.Fatalf("first Route = %v, %v", first, err)
		}
		other := proxytest.New(t)
		other.ClientKey = srv.ClientKey + "-rotated"
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL: other.URL, ClientKey: other.ClientKey, ManagementKey: other.ManagementKey,
		}); err != nil {
			t.Fatal(err)
		}
		second, err := s.Route(t.Context(), "codex")
		if err != nil || second == nil {
			t.Fatalf("second Route = %v, %v", second, err)
		}
		if first.ID == second.ID {
			t.Fatalf("route identity did not change across connection/key update")
		}
	})
}
