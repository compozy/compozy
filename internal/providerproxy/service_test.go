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
		}{{401, "/v1/models", StateClientKeyRefused}, {403, credentialsPath, StateManagementKeyRefused}, {404, credentialsPath, StateUpdateRequired}} {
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
		for _, v := range []any{
			route,
			*route,
			a,
			&a,
			s.Status(),
			ProblemForState(StateUnreachable, srv.URL),
			ProblemForState(StateClientKeyRefused, ""),
			ProblemForState(StateManagementKeyRefused, ""),
			ProblemForState(StateUpdateRequired, ""),
		} {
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

func TestCredentialCooldownsAndAgyQuota(t *testing.T) {
	t.Parallel()
	s, srv, _ := fixture(t)
	// CLIProxyAPI v8.1.36 projects credentials with CooldownSnapshotForAuth.
	srv.Set(credentialsPath, proxytest.Response{Status: 200, Body: `{"files":[
 {"provider":"antigravity","auth_index":"a","quota_blocked":true,"cooldowns":[{"scope":"model","model_key":"m1","reason":"quota","retry_at":"2099-01-01T10:00:00Z"}]},
 {"provider":"codex","auth_index":"b","cooldowns":[{"scope":"credential","reason":"credential_quota","retry_at":"2099-01-02T10:00:00Z"}]},
 {"provider":"codex","auth_index":"c","requires_sign_in":true,"cooldowns":null}
 ]}`})
	if _, err := s.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		family, model string
		status        PoolStatus
		day           int
	}{
		{"agy", "m1", Waiting, 1}, {"agy", "m2", Open, 0}, {"agy", "", Open, 0}, {"codex", "other", Waiting, 2},
	} {
		p, _ := s.Pool(tc.family, tc.model)
		if p.Status != tc.status || p.Total != 1 || tc.day > 0 && (p.ReopensAt == nil || p.ReopensAt.Day() != tc.day) {
			t.Fatalf("wrong cooldown for %s %s", tc.family, tc.model)
		}
	}
	const path = management + "requests/api-call"
	srv.Set(path, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{}"}`})
	a := s.Accounts("agy")[0]
	srv.ExpectUsage("https://daily-cloudcode-pa.googleapis.com/v1internal:retrieveUserQuotaSummary")
	if _, err := s.ReadUsage(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	srv.ExpectUsage("https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels")
	if _, err := s.ReadAgyModels(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	srv.Set(path, proxytest.Response{Status: 403})
	if _, err := s.ReadAgyModels(t.Context(), a); err == nil {
		t.Fatal("expected refusal")
	}
	if _, err := s.ReadUsage(t.Context(), a); err == nil || srv.Hits(path) != 3 {
		t.Fatal("management guard bypass")
	}
}
