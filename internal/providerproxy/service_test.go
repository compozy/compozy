package providerproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
				maps.Copy(refs, v)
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
		errs := make([]error, 10)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() {
				_, errs[i] = s.client.Accounts(t.Context())
			})
		}
		wg.Wait()
		for i, err := range errs {
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if err == nil {
				t.Fatalf("concurrent Accounts[%d] unexpectedly succeeded", i)
			}
		}
		for range 10 {
			_, err := s.Poll(t.Context())
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		}
		_, err := s.ReadUsage(t.Context(), a)
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		if srv.Hits(credentialsPath) != before+1 || srv.Hits(management+"requests/api-call") != 0 {
			t.Fatalf(
				"repeated management attempt: credentials=%d/%d apiCall=%d",
				srv.Hits(credentialsPath),
				before+1,
				srv.Hits(management+"requests/api-call"),
			)
		}
		_, err = s.Check(t.Context())
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		if srv.Hits(credentialsPath) != before+2 {
			t.Fatalf("explicit check did not retry: hits=%d want %d", srv.Hits(credentialsPath), before+2)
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
		for _, r := range []proxytest.Response{
			{Status: 302, Location: srv.URL + "/other"},
			{Status: 200, Body: strings.Repeat(" ", defaultMaxResponseBytes) + `{"data":[]}`},
		} {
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
	t.Run("Should discover routes without overriding operator choices or command facts", func(t *testing.T) {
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
		if err := s.Apply(t.Context(), &cfg, false); err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
		v, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
		)
		if err != nil || v.Providers[0].Route != RouteDirect || v.Providers[1].Route != RouteAutomatic ||
			v.Providers[2].Route != RouteDirect || !v.Providers[0].CommandOverride {
			t.Fatalf("repeat connect altered saved routes: err=%v providers=%+v", err, v.Providers)
		}
		v, err = s.Connect(
			t.Context(),
			ConnectRequest{
				BaseURL:       srv.URL,
				KeysFromVault: true,
				Providers: map[string]string{
					ProviderClaude: RouteAutomatic,
					ProviderCodex:  RouteAutomatic,
					ProviderAgy:    RouteAutomatic,
				},
			},
		)
		if err != nil || v.Providers[0].ActiveRoute != "proxy" || !v.Providers[0].CommandOverride ||
			v.Providers[1].ActiveRoute != "proxy" || v.Providers[2].ActiveRoute != "custom_command" {
			t.Fatal("lost command facts")
		}
		if _, err := s.Disconnect(t.Context()); err != nil {
			t.Fatal(err)
		}
		before := srv.Hits(credentialsPath)
		srv.Set("/v1/models", proxytest.Response{Status: 200, Body: `{"data":[{"id":"chat","owned_by":"openai"}]}`})
		v, err = s.Connect(t.Context(), ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey})
		if err != nil || v.HasManagementKey || v.Recheck.Available || v.Providers[1].ActiveRoute != "proxy" ||
			srv.Hits(credentialsPath) != before {
			t.Fatal("model discovery failed")
		}
	})
}

func TestComputePool(t *testing.T) {
	t.Parallel()
	now := time.Now()
	soon, mid, later := now.Add(time.Minute), now.Add(15*time.Minute), now.Add(time.Hour)
	quota := Block{Quota: true, RetryAt: &later}
	other := Block{RetryAt: &soon}
	account := func(blocks ...Block) Account { return Account{Family: "codex", State: "waiting", Blocks: blocks} }
	open := Account{Family: "codex", State: "available"}
	for _, tc := range []struct {
		name, model string
		accounts    []Account
		want        PoolStatus
		retry       *time.Time
	}{
		{
			"Should report no account when all accounts are off or signed out",
			"",
			[]Account{{Family: "codex", State: "off"}, {Family: "codex", State: "needs_sign_in"}},
			NoAccount,
			nil,
		},
		{"Should report open when any account is available", "", []Account{open, account(quota)}, Open, nil},
		{"Should report unknown when non-quota blocks are active", "", []Account{account(other), account(quota)}, Unknown, nil},
		{
			"Should report earliest account reopening time across accounts",
			"",
			[]Account{account(quota), account(Block{Quota: true, RetryAt: &soon})},
			Waiting,
			&soon,
		},
		{
			"Should report latest active block as reopening time for one account",
			"",
			[]Account{account(Block{Quota: true, RetryAt: &soon}, quota)},
			Waiting,
			&later,
		},
		{
			"Should keep reopening time unknown when an applicable block has no retry time",
			"",
			[]Account{account(Block{Quota: true, RetryAt: &soon}, Block{Quota: true})},
			Waiting,
			nil,
		},
		{
			"Should report earliest fully cleared account across multi-block accounts",
			"",
			[]Account{
				account(Block{Quota: true, RetryAt: &soon}, quota),
				account(Block{Quota: true, RetryAt: &soon}, Block{Quota: true, RetryAt: &mid}),
			},
			Waiting,
			&mid,
		},
		{"Should report unknown retry when single quota block has no reset", "", []Account{account(Block{Quota: true})}, Waiting, nil},
		{"Should wait when model-specific quota block matches model", "a", []Account{account(Block{Model: "a", Quota: true})}, Waiting, nil},
		{"Should stay open when model-specific block targets another model", "b", []Account{account(Block{Model: "a", Quota: true})}, Open, nil},
		{"Should stay open when model-specific block is checked without model", "", []Account{account(Block{Model: "a", Quota: true})}, Open, nil},
		{"Should wait when credential-wide quota block applies to requested model", "b", []Account{account(quota)}, Waiting, &later},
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
func assertProblemCode(t *testing.T, err error, want string) {
	t.Helper()
	prob, ok := errors.AsType[*Problem](err)
	if !ok {
		t.Fatalf("expected *Problem(%s), got %v", want, err)
	}
	if prob.Code != want {
		t.Fatalf("problem code = %q, want %q", prob.Code, want)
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
				maps.Copy(refs, v)
				return nil
			},
		})
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey,
		}); err != nil {
			t.Fatal(err)
		}
		hitsBefore := srv.Hits("/v1/models")
		route, err := s.Route(t.Context(), ProviderCodex)
		if err != nil || route == nil {
			t.Fatalf("Route(fresh) = %v, %v", route, err)
		}
		if srv.Hits("/v1/models") != hitsBefore {
			t.Fatalf("fresh route unexpectedly queried /v1/models")
		}
		for _, directID := range []string{ProviderClaude, ProviderAgy, "codex-custom-alias"} {
			r, err := s.Route(t.Context(), directID)
			if err != nil || r != nil {
				t.Fatalf("Route(%q) = %v, %v; want nil, nil", directID, r, err)
			}
		}

		clockMu.Lock()
		now = now.Add(30 * time.Second)
		clockMu.Unlock()
		route2, err := s.Route(t.Context(), ProviderCodex)
		if err != nil || route2 == nil || route2.ID != route.ID {
			t.Fatalf("Route(stale) = %v, %v", route2, err)
		}
		if srv.Hits("/v1/models") != hitsBefore+1 {
			t.Fatalf("stale route hits = %d, want %d", srv.Hits("/v1/models"), hitsBefore+1)
		}

		srv.Set("/v1/models", proxytest.Response{Status: 401})
		clockMu.Lock()
		now = now.Add(30 * time.Second)
		clockMu.Unlock()
		route3, err := s.Route(t.Context(), ProviderCodex)
		if route3 != nil || err == nil {
			t.Fatalf("Route(refused) = %v, %v; want error", route3, err)
		}
		assertProblemCode(t, err, ProblemCodeClientKeyRefused)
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
				maps.Copy(refs, v)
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
		route, err := s.Route(t.Context(), ProviderCodex)
		if err != nil || route == nil {
			t.Fatalf("Route(management refused) = %v, %v; want valid route", route, err)
		}
		if srv.Hits(credentialsPath) != mgmtHits {
			t.Fatalf("automatic route check bypassed management refusal guard")
		}
	})

	t.Run("Should retain client credential on management-only resolve failure", func(t *testing.T) {
		srv := proxytest.New(t)
		srv.Set("/v1/models", proxytest.Response{Status: 200, Body: `{"data":[{"id":"gpt-5","owned_by":"openai"}]}`})
		var failMgmt atomic.Bool
		refs := map[string]string{}
		s := New(Options{
			Config: config.DefaultProviderProxyConfig(),
			Resolve: func(_ context.Context, ref string) (string, error) {
				if ref == ManagementRef && failMgmt.Load() {
					return "", errors.New("management secret unreadable")
				}
				return refs[ref], nil
			},
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey,
		}); err != nil {
			t.Fatal(err)
		}
		failMgmt.Store(true)
		status, err := s.Poll(t.Context())
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		if status.State != StateManagementKeyRefused {
			t.Fatalf("status.State = %q, want %q", status.State, StateManagementKeyRefused)
		}
		route, err := s.Route(t.Context(), ProviderCodex)
		if err != nil || route == nil {
			t.Fatalf("Route after management resolve failure = %v, %v; want retained client route", route, err)
		}
		if owners := s.ModelOwners(); owners["gpt-5"] != "openai" {
			t.Fatalf("ModelOwners = %v, want gpt-5 owned by openai", owners)
		}
	})

	t.Run("Should bound lock wait within route check deadline", func(t *testing.T) {
		s, _, _ := fixture(t)
		s.mu.Lock()
		s.routeCheckedAt = time.Time{}
		s.mu.Unlock()
		s.op.Lock()
		defer s.op.Unlock()

		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		route, err := s.Route(ctx, ProviderCodex)
		if route != nil || err == nil {
			t.Fatalf("Route(locked) = %v, %v; want unreachable error", route, err)
		}
		assertProblemCode(t, err, ProblemCodeUnreachable)
	})

	t.Run("Should change route identity when client key rotates", func(t *testing.T) {
		s, srv, _ := fixture(t)
		first, err := s.Route(t.Context(), ProviderCodex)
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
		second, err := s.Route(t.Context(), ProviderCodex)
		if err != nil || second == nil {
			t.Fatalf("second Route = %v, %v", second, err)
		}
		if first.ID == second.ID {
			t.Fatalf("route identity did not change across connection/key update")
		}
	})
}

func TestCredentialCooldownsAndAgyQuota(t *testing.T) {
	t.Parallel()
	t.Run("Should parse cooldowns, read AGY quota, and suppress refused management calls", func(t *testing.T) {
		s, srv, _ := fixture(t)
		// CLIProxyAPI v8.1.36 projects credentials with CooldownSnapshotForAuth.
		srv.Set(credentialsPath, proxytest.Response{Status: 200, Body: `{"files":[
 {"provider":"antigravity","auth_index":"a","project_id":"proj-agy","quota_blocked":true,"cooldowns":[{"scope":"model","model_key":"m1","reason":"quota","retry_at":"2099-01-01T10:00:00Z"}]},
 {"provider":"codex","auth_index":"b","cooldowns":[{"scope":"credential","reason":"credential_quota","retry_at":"2099-01-02T09:00:00Z"},{"scope":"credential","reason":"credential_quota","retry_at":"2099-01-02T10:00:00Z"}]},
 {"provider":"codex","auth_index":"c","requires_sign_in":true,"cooldowns":null}
 ]}`})
		if _, err := s.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			family, model string
			status        PoolStatus
			day, hour     int
		}{
			{"agy", "m1", Waiting, 1, 10}, {"agy", "m2", Open, 0, 0}, {"agy", "", Open, 0, 0},
			{"codex", "other", Waiting, 2, 10},
		} {
			p, _ := s.Pool(tc.family, tc.model)
			if p.Status != tc.status || p.Total != 1 ||
				tc.day > 0 && (p.ReopensAt == nil || p.ReopensAt.Day() != tc.day || p.ReopensAt.Hour() != tc.hour) {
				t.Fatalf("wrong cooldown for %s %s: %+v", tc.family, tc.model, p)
			}
		}
		const path = management + "requests/api-call"
		srv.Set(path, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{}"}`})
		a := s.Accounts("agy")[0]
		srv.ExpectUsage(
			"https://daily-cloudcode-pa.googleapis.com/v1internal:retrieveUserQuotaSummary",
			`{"project":"proj-agy"}`,
		)
		if _, err := s.ReadUsage(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		srv.ExpectUsage("https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels", "{}")
		if _, err := s.ReadAgyModels(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		srv.Set(path, proxytest.Response{Status: 403})
		_, err := s.ReadAgyModels(t.Context(), a)
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		_, err = s.ReadUsage(t.Context(), a)
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		if srv.Hits(path) != 3 {
			t.Fatalf("management guard bypass: hits=%d", srv.Hits(path))
		}
	})
	t.Run("Should reject usage bodies leaking client or management keys through JSON escapes", func(t *testing.T) {
		t.Parallel()
		s, srv, _ := fixture(t)
		a := s.Accounts(ProviderCodex)[0]
		// The keys are hexadecimal. An escape of only the first digit ends with that digit, so the body would still
		// contain the raw key.
		escapeEach := func(secret string) string {
			var escaped strings.Builder
			for _, char := range secret {
				fmt.Fprintf(&escaped, `\u%04x`, char)
			}
			return escaped.String()
		}
		// The JSON escapes must reach the server unchanged, so %q is not correct here.
		quote := func(escaped string) string { return `"` + escaped + `"` }
		escapedClient := escapeEach(srv.ClientKey)
		escapedManagement := escapeEach(srv.ManagementKey)
		cases := []struct {
			name        string
			body        string
			wantLeak    bool
			wantEscaped bool
		}{
			{
				name:        "escaped client key in nested object value",
				body:        fmt.Sprintf(`{"plan_type":"pro","nested":{"items":[{"note":"token=%s"}]}}`, escapedClient),
				wantLeak:    true,
				wantEscaped: true,
			},
			{
				name:        "escaped management key in nested object key",
				body:        fmt.Sprintf(`{"outer":[{%s:"ok"}]}`, quote(escapedManagement)),
				wantLeak:    true,
				wantEscaped: true,
			},
			{
				name:        "escaped client key after huge JSON number",
				body:        fmt.Sprintf(`{"huge":1e999999,"plan_type":%s}`, quote(escapedClient)),
				wantLeak:    true,
				wantEscaped: true,
			},
			{
				name:     "raw client key in non-JSON body",
				body:     "<html>error " + srv.ClientKey + "</html>",
				wantLeak: true,
			},
			{
				name:     "clean JSON body",
				body:     `{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":10}}}`,
				wantLeak: false,
			},
			{
				name:     "clean non-JSON body",
				body:     "<html>upstream busy</html>",
				wantLeak: false,
			},
		}
		for _, tc := range cases {
			if tc.wantEscaped &&
				(strings.Contains(tc.body, srv.ClientKey) || strings.Contains(tc.body, srv.ManagementKey)) {
				t.Fatalf("%s: test body must not contain raw secret", tc.name)
			}
			envelope, err := json.Marshal(map[string]any{"status_code": http.StatusOK, "body": tc.body})
			if err != nil {
				t.Fatalf("%s: marshal envelope: %v", tc.name, err)
			}
			srv.Set(apiCallPathSuffix, proxytest.Response{Status: http.StatusOK, Body: string(envelope)})
			resp, err := s.ReadUsage(t.Context(), a)
			if tc.wantLeak {
				assertProblemCode(t, err, ProblemCodeUnreachable)
				if resp.Body != "" {
					t.Fatalf("%s: leaked response body returned on error", tc.name)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s: unexpected ReadUsage error: %v", tc.name, err)
			}
			if resp.Body != tc.body {
				t.Fatalf("%s: body = %q, want %q", tc.name, resp.Body, tc.body)
			}
		}
	})
}

func TestOriginScopedRefusalAndReconnect(t *testing.T) {
	t.Parallel()
	t.Run("Should scope management key refusals to origin while allowing explicit connect retries", func(t *testing.T) {
		s, srvA, _ := fixture(t)
		srvB := proxytest.New(t)
		srvB.ManagementKey = srvA.ManagementKey
		srvB.Set(credentialsPath, proxytest.Response{Status: 401})
		_, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srvB.URL, ClientKey: srvB.ClientKey, ManagementKey: srvB.ManagementKey},
		)
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		hitsB := srvB.Hits(credentialsPath)
		if hitsB != 1 {
			t.Fatalf("origin B management hits = %d, want 1", hitsB)
		}
		if _, err := s.Poll(t.Context()); err != nil {
			t.Fatalf("failed candidate poisoned saved origin: %v", err)
		}
		srvA.Set(credentialsPath, proxytest.Response{Status: 401})
		hitsABeforeRefusal := srvA.Hits(credentialsPath)
		_, err = s.Poll(t.Context())
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		hitsAAfterRefusal := srvA.Hits(credentialsPath)
		if hitsAAfterRefusal != hitsABeforeRefusal+1 {
			t.Fatalf("origin A management hits = %d, want %d", hitsAAfterRefusal, hitsABeforeRefusal+1)
		}
		// Automatic polling on refused origin A stays suppressed without hitting upstream again.
		_, err = s.Poll(t.Context())
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		if srvA.Hits(credentialsPath) != hitsAAfterRefusal {
			t.Fatalf(
				"automatic polling bypassed refusal gate: hits=%d want=%d",
				srvA.Hits(credentialsPath),
				hitsAAfterRefusal,
			)
		}
		// Explicit Connect to restored origin B clears only origin B's refusal and retries once.
		srvB.Set(credentialsPath, proxytest.Response{Status: 200, Body: `{"files":[]}`})
		if _, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srvB.URL, ClientKey: srvB.ClientKey, ManagementKey: srvB.ManagementKey},
		); err != nil {
			t.Fatalf("explicit reconnect to restored origin B failed: %v", err)
		}
		if srvB.Hits(credentialsPath) != hitsB+1 {
			t.Fatalf("origin B management hits = %d, want %d", srvB.Hits(credentialsPath), hitsB+1)
		}
		// Origin A's refusal entry was not cleared by reconnecting to origin B, and fresh origin C connects cleanly.
		if !s.gate.isRefused(srvA.URL, srvA.ManagementKey) {
			t.Fatal("explicit connect to origin B cleared unrelated refusal for origin A")
		}
		srvC := proxytest.New(t)
		srvC.ManagementKey = srvA.ManagementKey
		srvC.Set(credentialsPath, proxytest.Response{Status: 200, Body: `{"files":[]}`})
		if _, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srvC.URL, ClientKey: srvC.ClientKey, ManagementKey: srvC.ManagementKey},
		); err != nil {
			t.Fatalf("refusal on origin A blocked fresh origin C: %v", err)
		}
	})
	t.Run("Should preserve recheck and resume settings across reconnect", func(t *testing.T) {
		s, srv, _ := fixture(t)
		disabled := false
		v, err := s.Update(t.Context(), Patch{RecheckAccounts: &disabled, ResumeSessions: &disabled})
		if err != nil || v.Recheck.Enabled || v.ResumeSessions {
			t.Fatalf("update failed: err=%v status=%+v", err, v)
		}
		other := proxytest.New(t)
		v, err = s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: other.URL, ClientKey: other.ClientKey, ManagementKey: other.ManagementKey},
		)
		if err != nil || v.Recheck.Enabled || v.ResumeSessions {
			t.Fatalf("reconnect reset settings: err=%v status=%+v", err, v)
		}
		if _, err := s.Disconnect(t.Context()); err != nil {
			t.Fatal(err)
		}
		v, err = s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
		)
		if err != nil || !v.Recheck.Enabled || !v.ResumeSessions {
			t.Fatalf("disconnect did not restore defaults: err=%v status=%+v", err, v)
		}
	})
}

func TestCancellationAndBudgets(t *testing.T) {
	t.Parallel()
	t.Run("Should honor context cancellation and request timeout while gate is held", func(t *testing.T) {
		srv := proxytest.New(t)
		refs := map[string]string{}
		s := New(Options{
			Config:         config.DefaultProviderProxyConfig(),
			RequestTimeout: 40 * time.Millisecond,
			Resolve:        func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		if _, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
		); err != nil {
			t.Fatal(err)
		}
		s.gate.mu.Lock()
		defer s.gate.mu.Unlock()
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := s.client.Accounts(canceled); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		_, err := s.client.Accounts(t.Context())
		assertProblemCode(t, err, ProblemCodeUnreachable)
	})
	t.Run("Should honor context cancellation while operation lock is held", func(t *testing.T) {
		s, _, _ := fixture(t)
		s.op.Lock()
		defer s.op.Unlock()
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := s.Check(canceled); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled from Check, got %v", err)
		}
		if _, err := s.Poll(canceled); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled from Poll, got %v", err)
		}
	})
	t.Run("Should preserve healthy status and saved update on caller cancellation", func(t *testing.T) {
		var blockModels atomic.Bool
		started := make(chan struct{}, 2)
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-CPA-VERSION", "8.1.36")
			if r.URL.Path == "/v1/models" {
				if blockModels.Load() {
					select {
					case started <- struct{}{}:
					default:
					}
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"m","owned_by":"openai"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"files":[{"provider":"codex","auth_index":"a"}]}`))
		}))
		t.Cleanup(srv.Close)
		t.Cleanup(func() { close(release) })
		refs := map[string]string{}
		s := New(Options{
			Config:  config.DefaultProviderProxyConfig(),
			Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: "c-key", ManagementKey: "m-key",
		}); err != nil {
			t.Fatal(err)
		}
		blockModels.Store(true)
		ctx, cancel := context.WithCancel(t.Context())
		errCh := make(chan error, 1)
		go func() {
			_, err := s.Check(ctx)
			errCh <- err
		}()
		<-started
		cancel()
		if err := <-errCh; !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if st := s.Status(); st.State != StateConnected || st.Error != nil {
			t.Fatalf("caller cancellation clobbered status: %+v", st)
		}
		if route, err := s.Route(t.Context(), ProviderCodex); err != nil || route == nil {
			t.Fatalf("caller cancellation broke route: route=%v err=%v", route, err)
		}
		updCtx, updCancel := context.WithCancel(t.Context())
		disabled := false
		type updateResult struct {
			st  Status
			err error
		}
		statusCh := make(chan updateResult, 1)
		go func() {
			st, err := s.Update(updCtx, Patch{RecheckAccounts: &disabled})
			statusCh <- updateResult{st: st, err: err}
		}()
		<-started
		updCancel()
		res := <-statusCh
		if res.err != nil || res.st.State != StateConnected || res.st.Error != nil || res.st.Recheck.Enabled {
			t.Fatalf("canceled update lost saved config or clobbered health: err=%v status=%+v", res.err, res.st)
		}
	})
	t.Run("Should enforce configured option budgets", func(t *testing.T) {
		srv := proxytest.New(t)
		refs := map[string]string{}
		s := New(Options{
			Config:             config.DefaultProviderProxyConfig(),
			IdlePollInterval:   10 * time.Second,
			ActivePollInterval: 2 * time.Second,
			FailureThreshold:   1,
			MaxResponseBytes:   16,
			Resolve:            func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		if s.Interval() != 10*time.Second {
			t.Fatalf("idle interval = %v", s.Interval())
		}
		_, err := s.Connect(t.Context(), ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey})
		assertProblemCode(t, err, ProblemCodeUnreachable)
	})
	t.Run("Should apply configured route freshness window and route check deadline", func(t *testing.T) {
		var blockModels atomic.Bool
		var modelsHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/models":
				modelsHits.Add(1)
				if blockModels.Load() {
					<-r.Context().Done()
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5"}]}`))
			case credentialsPath:
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"files":[{"provider":"codex","auth_index":"a"}]}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(srv.Close)

		var nowMu sync.Mutex
		now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
		refs := map[string]string{}
		s := New(Options{
			Config:               config.DefaultProviderProxyConfig(),
			RouteFreshnessWindow: 50 * time.Millisecond,
			RouteCheckDeadline:   120 * time.Millisecond,
			Now: func() time.Time {
				nowMu.Lock()
				defer nowMu.Unlock()
				return now
			},
			Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		if _, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srv.URL, ClientKey: "client-k", ManagementKey: "mgmt-k"},
		); err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		hitsAfterConnect := modelsHits.Load()
		if route, err := s.Route(t.Context(), ProviderCodex); err != nil || route == nil {
			t.Fatalf("fresh Route() route=%v err=%v", route, err)
		}
		if modelsHits.Load() != hitsAfterConnect {
			t.Fatalf("fresh Route() triggered upstream check: hits=%d want=%d", modelsHits.Load(), hitsAfterConnect)
		}
		nowMu.Lock()
		now = now.Add(60 * time.Millisecond)
		nowMu.Unlock()
		if route, err := s.Route(t.Context(), ProviderCodex); err != nil || route == nil {
			t.Fatalf("stale Route() route=%v err=%v", route, err)
		}
		if modelsHits.Load() != hitsAfterConnect+1 {
			t.Fatalf("stale Route() did not refresh: hits=%d want=%d", modelsHits.Load(), hitsAfterConnect+1)
		}
		nowMu.Lock()
		now = now.Add(60 * time.Millisecond)
		nowMu.Unlock()
		blockModels.Store(true)
		start := time.Now()
		route, err := s.Route(t.Context(), ProviderCodex)
		elapsed := time.Since(start)
		if route != nil {
			t.Fatalf("Route() route=%v on stale timeout, want nil", route)
		}
		assertProblemCode(t, err, ProblemCodeUnreachable)
		if elapsed > time.Second {
			t.Fatalf("Route() ignored RouteCheckDeadline: elapsed=%v", elapsed)
		}
	})
}

func TestPollingSchedule(t *testing.T) {
	t.Parallel()
	t.Run("Should not extend poll deadline when usage streams repeatedly reopen", func(t *testing.T) {
		srv := proxytest.New(t)
		refs := map[string]string{}
		s := New(Options{
			Config:             config.DefaultProviderProxyConfig(),
			IdlePollInterval:   250 * time.Millisecond,
			ActivePollInterval: 50 * time.Millisecond,
			Resolve:            func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		if _, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
		); err != nil {
			t.Fatal(err)
		}
		runCtx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.Run(runCtx)
		}()
		deadline := time.Now().Add(time.Second)
		for srv.Hits(credentialsPath) < 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		baseline := srv.Hits(credentialsPath)
		for range 8 {
			release := s.Active()
			time.Sleep(20 * time.Millisecond)
			release()
		}
		cancel()
		<-done
		if srv.Hits(credentialsPath) <= baseline {
			t.Fatalf("repeated wakes postponed polling: hits=%d baseline=%d", srv.Hits(credentialsPath), baseline)
		}
	})
}

func TestAgyRoutingAndWarnings(t *testing.T) {
	t.Parallel()

	t.Run("Should route builtin agy through bridge when proxy advertises Antigravity models", func(t *testing.T) {
		t.Parallel()
		srv := proxytest.New(t)
		srv.Set("/v1/models", proxytest.Response{
			Status: 200,
			Body: `{"data":[
				{"id":"gemini-3.1-pro-high","owned_by":"antigravity"},
				{"id":"claude-opus-4-6-thinking","owned_by":"antigravity"},
				{"id":"gpt-5.4","owned_by":"openai"}
			]}`,
		})
		srv.Set(credentialsPath, proxytest.Response{
			Status: 200,
			Body:   `{"files":[{"provider":"antigravity","auth_index":"agy-1"}]}`,
		})
		refs := map[string]string{}
		s := New(Options{
			Config: config.DefaultProviderProxyConfig(),
			Providers: map[string]config.ProviderConfig{
				ProviderAgy: {Command: "agy acp", CommandIsBuiltin: true},
			},
			Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		st, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey,
		})
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		if st.Providers[2].ProviderID != ProviderAgy || st.Providers[2].ActiveRoute != ActiveRouteProxy {
			t.Fatalf("agy provider status = %+v, want active_route=proxy", st.Providers[2])
		}
		if len(st.Warnings) != 0 {
			t.Fatalf("unexpected warnings = %v", st.Warnings)
		}
		route, err := s.Route(t.Context(), ProviderAgy)
		if err != nil || route == nil {
			t.Fatalf("Route(agy) = %v, %v", route, err)
		}
		if !route.Bridge || route.APIType != "genai" || route.BaseURL != srv.URL || route.ClientKey() != srv.ClientKey {
			t.Fatalf("unexpected agy route: %+v", route)
		}
		wantModels := []string{"claude-opus-4-6-thinking", "gemini-3.1-pro-high"}
		if !slices.Equal(route.Models(), wantModels) {
			t.Fatalf("route.Models() = %v, want %v", route.Models(), wantModels)
		}
		models := AgyModels(s.ModelOwners())
		if !slices.Equal(models, wantModels) {
			t.Fatalf("AgyModels(ModelOwners()) = %v, want %v", models, wantModels)
		}
		data, err := json.Marshal(route)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(fmt.Sprintf("%v %+v %s", route, *route, data), srv.ClientKey) {
			t.Fatal("agy route projection leaked client key")
		}
	})

	t.Run(
		"Should save agy direct with warning on connect without Antigravity models and reject Use the proxy",
		func(t *testing.T) {
			t.Parallel()
			srv := proxytest.New(t)
			srv.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"gpt-5.4","owned_by":"openai"}]}`,
			})
			srv.Set(credentialsPath, proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"antigravity","auth_index":"agy-1"}]}`,
			})
			refs := map[string]string{}
			var savedCfg config.ProviderProxyConfig
			s := New(Options{
				Config: config.DefaultProviderProxyConfig(),
				Providers: map[string]config.ProviderConfig{
					ProviderAgy: {Command: "agy acp", CommandIsBuiltin: true},
				},
				Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
				Save: func(_ context.Context, cfg config.ProviderProxyConfig, v map[string]string) error {
					savedCfg = cfg
					maps.Copy(refs, v)
					return nil
				},
			})
			st, err := s.Connect(t.Context(), ConnectRequest{
				BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey,
			})
			if err != nil {
				t.Fatalf("Connect() error = %v", err)
			}
			if savedCfg.Providers[ProviderAgy] != RouteDirect {
				t.Fatalf("saved agy route = %q, want %q", savedCfg.Providers[ProviderAgy], RouteDirect)
			}
			if st.Providers[2].Route != RouteDirect || st.Providers[2].ActiveRoute != RouteDirect {
				t.Fatalf("agy status = %+v, want route=direct active_route=direct", st.Providers[2])
			}
			if !slices.Contains(st.Warnings, WarningAgyNoModels) {
				t.Fatalf("warnings = %v, want %q", st.Warnings, WarningAgyNoModels)
			}
			route, err := s.Route(t.Context(), ProviderAgy)
			if err != nil || route != nil {
				t.Fatalf("Route(agy direct) = %v, %v; want nil, nil", route, err)
			}

			// Operator action "Use the proxy" without Antigravity models returns the cause instead of silent direct.
			_, err = s.Update(t.Context(), Patch{
				Providers: map[string]string{ProviderAgy: RouteAutomatic},
			})
			assertProblemCode(t, err, ProblemCodeNoAccount)
			if !strings.Contains(strings.ToLower(err.Error()), "antigravity") {
				t.Fatalf("Update(agy=automatic) error = %q, want Antigravity cause", err.Error())
			}
			if savedCfg.Providers[ProviderAgy] != RouteDirect {
				t.Fatalf("rejected Update mutated saved agy route to %q", savedCfg.Providers[ProviderAgy])
			}

			// Explicit Connect request for agy=automatic without models also refuses with the cause.
			_, err = s.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				KeysFromVault: true,
				Providers:     map[string]string{ProviderAgy: RouteAutomatic},
			})
			assertProblemCode(t, err, ProblemCodeNoAccount)
			if savedCfg.Providers[ProviderAgy] != RouteDirect {
				t.Fatalf("rejected Connect mutated saved agy route to %q", savedCfg.Providers[ProviderAgy])
			}

			// Once the proxy advertises an Antigravity model, "Use the proxy" succeeds.
			srv.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"gemini-3.1-pro-high","owned_by":"antigravity"}]}`,
			})
			st, err = s.Update(t.Context(), Patch{
				Providers: map[string]string{ProviderAgy: RouteAutomatic},
			})
			if err != nil {
				t.Fatalf("Update(agy=automatic after models appear) error = %v", err)
			}
			if st.Providers[2].Route != RouteAutomatic || st.Providers[2].ActiveRoute != ActiveRouteProxy {
				t.Fatalf("agy status after enabling = %+v, want automatic/proxy", st.Providers[2])
			}
			if slices.Contains(st.Warnings, WarningAgyNoModels) {
				t.Fatalf("warnings = %v, should not include %q once active", st.Warnings, WarningAgyNoModels)
			}
		},
	)

	t.Run(
		"Should keep automatic agy on proxy and fail start with cause when models disappear later",
		func(t *testing.T) {
			t.Parallel()
			srv := proxytest.New(t)
			srv.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"gemini-3.1-pro-high","owned_by":"antigravity"}]}`,
			})
			srv.Set(credentialsPath, proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"antigravity","auth_index":"agy-1"}]}`,
			})
			refs := map[string]string{}
			s := New(Options{
				Config: config.DefaultProviderProxyConfig(),
				Providers: map[string]config.ProviderConfig{
					ProviderAgy: {Command: "agy acp", CommandIsBuiltin: true},
				},
				Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
				Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
					maps.Copy(refs, v)
					return nil
				},
			})
			st, err := s.Connect(t.Context(), ConnectRequest{
				BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey,
			})
			if err != nil {
				t.Fatalf("Connect() error = %v", err)
			}
			if st.Providers[2].Route != RouteAutomatic || st.Providers[2].ActiveRoute != ActiveRouteProxy {
				t.Fatalf("initial agy status = %+v, want automatic/proxy", st.Providers[2])
			}

			// Antigravity models disappear later: agy stays routed through the proxy (never silent direct).
			srv.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"gpt-5.4","owned_by":"openai"}]}`,
			})
			st, err = s.Poll(t.Context())
			if err != nil {
				t.Fatalf("Poll() error = %v", err)
			}
			if st.Providers[2].Route != RouteAutomatic || st.Providers[2].ActiveRoute != ActiveRouteProxy {
				t.Fatalf("agy status after models disappear = %+v, want automatic/proxy", st.Providers[2])
			}
			if slices.Contains(st.Warnings, WarningAgyNoModels) {
				t.Fatalf("warnings = %v, automatic agy must not report silent direct fallback", st.Warnings)
			}

			// Starting an agy session fails with no_account problem naming the missing models (never nil/direct).
			route, err := s.Route(t.Context(), ProviderAgy)
			if route != nil {
				t.Fatalf("Route(agy without models) = %+v, want nil route with problem", route)
			}
			assertProblemCode(t, err, ProblemCodeNoAccount)
			if !strings.Contains(strings.ToLower(err.Error()), "antigravity") {
				t.Fatalf("Route(agy without models) error = %q, want Antigravity cause", err.Error())
			}

			// When models return, the existing automatic route works again without reconnecting.
			srv.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"gemini-3-flash","owned_by":"antigravity"}]}`,
			})
			if _, err := s.Poll(t.Context()); err != nil {
				t.Fatalf("Poll(models restored) error = %v", err)
			}
			route, err = s.Route(t.Context(), ProviderAgy)
			if err != nil || route == nil || !slices.Equal(route.Models(), []string{"gemini-3-flash"}) {
				t.Fatalf("Route(agy restored) = (%+v, %v), want gemini-3-flash", route, err)
			}
		},
	)

	t.Run("Should keep custom agy command unrouted", func(t *testing.T) {
		t.Parallel()
		srv := proxytest.New(t)
		srv.Set("/v1/models", proxytest.Response{
			Status: 200,
			Body:   `{"data":[{"id":"gemini-3-flash","owned_by":"antigravity"}]}`,
		})
		refs := map[string]string{}
		s := New(Options{
			Config: config.DefaultProviderProxyConfig(),
			Providers: map[string]config.ProviderConfig{
				ProviderAgy: {Command: "/custom/agy-wrapper acp", CommandIsBuiltin: false},
			},
			Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		st, err := s.Connect(t.Context(), ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey})
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		if st.Providers[2].ActiveRoute != ActiveRouteCustomCommand || !st.Providers[2].CommandOverride {
			t.Fatalf("agy status = %+v, want custom_command with CommandOverride", st.Providers[2])
		}
		route, err := s.Route(t.Context(), ProviderAgy)
		if err != nil || route != nil {
			t.Fatalf("Route(agy custom command) = %v, %v; want nil, nil", route, err)
		}
	})

	t.Run(
		"Should capture agy models with launch route and reject stale route ID after replacement",
		func(t *testing.T) {
			t.Parallel()
			srv1 := proxytest.New(t)
			srv1.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body: `{"data":[
					{"id":"gemini-3.1-pro-high","owned_by":"antigravity"},
					{"id":"claude-opus-4-6-thinking","owned_by":"antigravity"}
				]}`,
			})
			srv1.Set(credentialsPath, proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"antigravity","auth_index":"agy-1"}]}`,
			})

			srv2 := proxytest.New(t)
			srv2.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"gemini-3-flash","owned_by":"antigravity"}]}`,
			})
			srv2.Set(credentialsPath, proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"antigravity","auth_index":"agy-2"}]}`,
			})

			refs := map[string]string{}
			s := New(Options{
				Config: config.DefaultProviderProxyConfig(),
				Providers: map[string]config.ProviderConfig{
					ProviderAgy: {Command: "agy acp", CommandIsBuiltin: true},
				},
				Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
				Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
					maps.Copy(refs, v)
					return nil
				},
			})

			if _, err := s.Connect(t.Context(), ConnectRequest{
				BaseURL: srv1.URL, ClientKey: srv1.ClientKey, ManagementKey: srv1.ManagementKey,
			}); err != nil {
				t.Fatalf("Connect(srv1) error = %v", err)
			}
			route1, err := s.Route(t.Context(), ProviderAgy)
			if err != nil || route1 == nil {
				t.Fatalf("Route(srv1) = %v, %v", route1, err)
			}
			wantInitial := []string{"claude-opus-4-6-thinking", "gemini-3.1-pro-high"}
			gotRoute1Models := route1.Models()
			if !slices.Equal(gotRoute1Models, wantInitial) {
				t.Fatalf("route1.Models() = %v, want %v", gotRoute1Models, wantInitial)
			}
			gotRoute1Models[0] = "mutated"
			if !slices.Equal(route1.Models(), wantInitial) {
				t.Fatalf("mutating route1.Models() copy leaked into Route: %v", route1.Models())
			}
			if models, ok := s.AgyModelsForRoute(route1.RuntimeIdentity()); !ok || !slices.Equal(models, wantInitial) {
				t.Fatalf("AgyModelsForRoute(route1) = (%v, %v), want (%v, true)", models, ok, wantInitial)
			}

			// Refreshing models on the same route updates AgyModelsForRoute while preserving route1.Models().
			srv1.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body: `{"data":[
					{"id":"gemini-3.1-pro-high","owned_by":"antigravity"},
					{"id":"gemini-3-flash","owned_by":"antigravity"},
					{"id":"claude-opus-4-6-thinking","owned_by":"antigravity"}
				]}`,
			})
			if _, err := s.Check(t.Context()); err != nil {
				t.Fatalf("Check(srv1) error = %v", err)
			}
			wantExpanded := []string{"claude-opus-4-6-thinking", "gemini-3-flash", "gemini-3.1-pro-high"}
			if models, ok := s.AgyModelsForRoute(route1.RuntimeIdentity()); !ok || !slices.Equal(models, wantExpanded) {
				t.Fatalf("AgyModelsForRoute(route1 expanded) = (%v, %v), want (%v, true)", models, ok, wantExpanded)
			}
			if !slices.Equal(route1.Models(), wantInitial) {
				t.Fatalf("route1 launch snapshot changed after Check: %v", route1.Models())
			}

			// Replacing the proxy with srv2 invalidates route1 and binds route2 to srv2's models.
			if _, err := s.Connect(t.Context(), ConnectRequest{
				BaseURL: srv2.URL, ClientKey: srv2.ClientKey, ManagementKey: srv2.ManagementKey,
			}); err != nil {
				t.Fatalf("Connect(srv2) error = %v", err)
			}
			route2, err := s.Route(t.Context(), ProviderAgy)
			if err != nil || route2 == nil {
				t.Fatalf("Route(srv2) = %v, %v", route2, err)
			}
			if route2.ID == route1.ID || route2.RuntimeIdentity() == route1.RuntimeIdentity() {
				t.Fatal("expected distinct durable and runtime route IDs after replacing upstream server")
			}
			wantSrv2 := []string{"gemini-3-flash"}
			if !slices.Equal(route2.Models(), wantSrv2) {
				t.Fatalf("route2.Models() = %v, want %v", route2.Models(), wantSrv2)
			}
			if models, ok := s.AgyModelsForRoute(route1.RuntimeIdentity()); ok || len(models) != 0 {
				t.Fatalf("stale route1 ID accepted after server replacement: (%v, %v)", models, ok)
			}
			if models, ok := s.AgyModelsForRoute(route2.RuntimeIdentity()); !ok || !slices.Equal(models, wantSrv2) {
				t.Fatalf("AgyModelsForRoute(route2) = (%v, %v), want (%v, true)", models, ok, wantSrv2)
			}

			// Same-origin key rotation preserves durable route.ID while advancing in-memory RuntimeIdentity.
			const rotatedAgyKey = "rotated-agy-client-key-s10"
			srv2.SetClientKey(rotatedAgyKey)
			if _, err := s.Connect(t.Context(), ConnectRequest{
				BaseURL: srv2.URL, ClientKey: rotatedAgyKey, ManagementKey: srv2.ManagementKey,
			}); err != nil {
				t.Fatalf("Connect(srv2 rotated) error = %v", err)
			}
			route3, err := s.Route(t.Context(), ProviderAgy)
			if err != nil || route3 == nil {
				t.Fatalf("Route(srv2 rotated) = %v, %v", route3, err)
			}
			if route3.ID != route2.ID {
				t.Fatalf("durable route ID changed on same-origin key rotation: %q != %q", route3.ID, route2.ID)
			}
			if route3.RuntimeIdentity() == route2.RuntimeIdentity() {
				t.Fatal("expected distinct runtime route ID after same-origin key rotation")
			}
			if strings.Contains(route3.RuntimeIdentity(), rotatedAgyKey) {
				t.Fatal("runtime route identity leaked client key")
			}
			encodedRoute3, err := json.Marshal(route3)
			if err != nil {
				t.Fatalf("json.Marshal(route3) error = %v", err)
			}
			if strings.Contains(string(encodedRoute3), route3.RuntimeIdentity()) ||
				strings.Contains(fmt.Sprintf("%v", route3), route3.RuntimeIdentity()) {
				t.Fatal("route JSON/Format exposed in-memory runtime route identity")
			}
			if models, ok := s.AgyModelsForRoute(route2.RuntimeIdentity()); ok || len(models) != 0 {
				t.Fatalf("stale route2 runtime ID accepted after key rotation: (%v, %v)", models, ok)
			}
			if models, ok := s.AgyModelsForRoute(route3.RuntimeIdentity()); !ok || !slices.Equal(models, wantSrv2) {
				t.Fatalf("AgyModelsForRoute(route3) = (%v, %v), want (%v, true)", models, ok, wantSrv2)
			}

			// Disconnecting invalidates route3 runtime ID and rejects empty route IDs.
			if _, err := s.Disconnect(t.Context()); err != nil {
				t.Fatalf("Disconnect() error = %v", err)
			}
			if models, ok := s.AgyModelsForRoute(route3.RuntimeIdentity()); ok || len(models) != 0 {
				t.Fatalf("stale route3 runtime ID accepted after disconnect: (%v, %v)", models, ok)
			}
			if models, ok := s.AgyModelsForRoute(""); ok || len(models) != 0 {
				t.Fatalf("empty route ID accepted: (%v, %v)", models, ok)
			}
		},
	)
}

func TestPoolSnapshot(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should read coherent pool, route ID, resume setting, and routed flag across route rotation, disabled resume, and proxy off",
		func(t *testing.T) {
			t.Parallel()
			srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
			srv.setCredentialsBody(`{"files":[{"provider":"codex","auth_index":"a"}]}`)
			h := newConnectHarness(nil)
			if _, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				ClientKey:     "client-v1",
				ManagementKey: "mgmt-v1",
			}); err != nil {
				t.Fatalf("initial Connect() error = %v", err)
			}

			snap := h.svc.PoolSnapshot(ProviderCodex, "")
			if !snap.Routed || snap.Pool.Status != Open || snap.Pool.Total != 1 || snap.Pool.Available != 1 ||
				!snap.ResumeSessions || snap.RouteID == "" || snap.RuntimeRouteID == "" {
				t.Fatalf("initial PoolSnapshot(codex) = %+v", snap)
			}
			if got := h.svc.ActiveRouteID(ProviderCodex); snap.RouteID != got {
				t.Fatalf("PoolSnapshot RouteID = %q, ActiveRouteID = %q", snap.RouteID, got)
			}
			if got := h.svc.ActiveRuntimeRouteID(ProviderCodex); snap.RuntimeRouteID != got {
				t.Fatalf("PoolSnapshot RuntimeRouteID = %q, ActiveRuntimeRouteID = %q", snap.RuntimeRouteID, got)
			}
			if compatPool, compatRouted := h.svc.Pool(ProviderCodex, ""); compatPool != snap.Pool ||
				compatRouted != snap.Routed {
				t.Fatalf("Pool() = (%+v, %v), want (%+v, %v)", compatPool, compatRouted, snap.Pool, snap.Routed)
			}
			if claudeSnap := h.svc.PoolSnapshot(ProviderClaude, ""); claudeSnap.Routed ||
				claudeSnap.RouteID != "" || claudeSnap.RuntimeRouteID != "" || !claudeSnap.ResumeSessions {
				t.Fatalf("unrouted PoolSnapshot(claude) = %+v", claudeSnap)
			}

			// Same-origin client key rotation keeps durable RouteID stable while advancing RuntimeRouteID.
			srv.setKeys("client-v2", "mgmt-v1")
			if _, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				ClientKey:     "client-v2",
				KeysFromVault: true,
			}); err != nil {
				t.Fatalf("client key rotation Connect() error = %v", err)
			}
			snap2 := h.svc.PoolSnapshot(ProviderCodex, "")
			if !snap2.Routed || snap2.Pool.Status != Open || !snap2.ResumeSessions ||
				snap2.RouteID != snap.RouteID ||
				snap2.RuntimeRouteID == "" || snap2.RuntimeRouteID == snap.RuntimeRouteID {
				t.Fatalf("after key rotation PoolSnapshot = %+v (prev=%+v)", snap2, snap)
			}

			// A fresh service instance (daemon restart) with the same origin and new key keeps the durable RouteID.
			restarted := New(Options{
				Config: h.lastCfg,
				Resolve: func(_ context.Context, ref string) (string, error) {
					return h.vault[ref], nil
				},
			})
			if _, err := restarted.Poll(t.Context()); err != nil {
				t.Fatalf("restarted Poll() error = %v", err)
			}
			if got := restarted.PoolSnapshot(ProviderCodex, "").RouteID; got != snap.RouteID {
				t.Fatalf("restarted durable RouteID = %q, want %q", got, snap.RouteID)
			}

			// Server replacement rotates both durable RouteID and RuntimeRouteID.
			srv2 := newRotatableProxy(t, "client-v3", "mgmt-v2")
			srv2.setCredentialsBody(`{"files":[{"provider":"codex","auth_index":"b"}]}`)
			if _, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv2.URL,
				ClientKey:     "client-v3",
				ManagementKey: "mgmt-v2",
			}); err != nil {
				t.Fatalf("server replacement Connect() error = %v", err)
			}
			snap3 := h.svc.PoolSnapshot(ProviderCodex, "")
			if !snap3.Routed || !snap3.ResumeSessions ||
				snap3.RouteID == "" || snap3.RouteID == snap2.RouteID ||
				snap3.RuntimeRouteID == "" || snap3.RuntimeRouteID == snap2.RuntimeRouteID {
				t.Fatalf("after server replacement PoolSnapshot = %+v (prev=%+v)", snap3, snap2)
			}

			// Disabling ResumeSessions is reflected atomically while keeping route identities and open pool.
			disabled := false
			if _, err := h.svc.Update(t.Context(), Patch{ResumeSessions: &disabled}); err != nil {
				t.Fatalf("Update(ResumeSessions=false) error = %v", err)
			}
			snapNoResume := h.svc.PoolSnapshot(ProviderCodex, "")
			if !snapNoResume.Routed || snapNoResume.Pool.Status != Open ||
				snapNoResume.RouteID != snap3.RouteID ||
				snapNoResume.RuntimeRouteID != snap3.RuntimeRouteID ||
				snapNoResume.ResumeSessions {
				t.Fatalf("disabled resume PoolSnapshot = %+v", snapNoResume)
			}

			// Turning proxy off clears routing, route IDs, and reports Unknown pool.
			off := false
			if _, err := h.svc.Update(t.Context(), Patch{Enabled: &off}); err != nil {
				t.Fatalf("Update(Enabled=false) error = %v", err)
			}
			snapOff := h.svc.PoolSnapshot(ProviderCodex, "")
			if snapOff.Routed || snapOff.RouteID != "" || snapOff.RuntimeRouteID != "" ||
				snapOff.Pool.Status != Unknown || snapOff.ResumeSessions {
				t.Fatalf("proxy off PoolSnapshot = %+v", snapOff)
			}

			// Re-enabling and disconnecting clears routing and restores default resume flag.
			on := true
			if _, err := h.svc.Update(t.Context(), Patch{Enabled: &on}); err != nil {
				t.Fatalf("Update(Enabled=true) error = %v", err)
			}
			if _, err := h.svc.Disconnect(t.Context()); err != nil {
				t.Fatalf("Disconnect() error = %v", err)
			}
			snapDisc := h.svc.PoolSnapshot(ProviderCodex, "")
			if snapDisc.Routed || snapDisc.RouteID != "" || snapDisc.RuntimeRouteID != "" ||
				snapDisc.Pool.Status != Unknown || !snapDisc.ResumeSessions {
				t.Fatalf("disconnected PoolSnapshot = %+v", snapDisc)
			}
		},
	)

	t.Run(
		"Should notify subscribers when resume_sessions toggles in either direction with unchanged pool data",
		func(t *testing.T) {
			t.Parallel()
			s, _, _ := fixture(t)

			var mu sync.Mutex
			var notified []string
			unsub := s.Subscribe(func(providerID string) {
				mu.Lock()
				notified = append(notified, providerID)
				mu.Unlock()
			})
			defer unsub()
			drain := func() []string {
				mu.Lock()
				defer mu.Unlock()
				out := slices.Clone(notified)
				notified = nil
				return out
			}

			// Disabling resume_sessions via Update notifies even though pool and accounts are unchanged.
			disabled := false
			if _, err := s.Update(t.Context(), Patch{ResumeSessions: &disabled}); err != nil {
				t.Fatalf("Update(ResumeSessions=false) error = %v", err)
			}
			gotOff := drain()
			if !slices.Contains(gotOff, ProviderCodex) {
				t.Fatalf("Update(ResumeSessions=false) notifications = %v, want codex", gotOff)
			}
			if s.PoolSnapshot(ProviderCodex, "").ResumeSessions {
				t.Fatal("PoolSnapshot still reported resume=true after Update(false)")
			}

			// Identical Poll with unchanged flag and pool does not spuriously notify.
			if _, err := s.Poll(t.Context()); err != nil {
				t.Fatalf("Poll() error = %v", err)
			}
			if gotIdle := drain(); len(gotIdle) != 0 {
				t.Fatalf("identical Poll() notifications = %v, want none", gotIdle)
			}

			// Re-enabling resume_sessions via Update notifies with equal open pool data.
			enabled := true
			if _, err := s.Update(t.Context(), Patch{ResumeSessions: &enabled}); err != nil {
				t.Fatalf("Update(ResumeSessions=true) error = %v", err)
			}
			gotOn := drain()
			if !slices.Contains(gotOn, ProviderCodex) {
				t.Fatalf("Update(ResumeSessions=true) notifications = %v, want codex", gotOn)
			}
			if !s.PoolSnapshot(ProviderCodex, "").ResumeSessions {
				t.Fatal("PoolSnapshot still reported resume=false after Update(true)")
			}

			// Apply also notifies on both directions via publishResult with identical pool data.
			cfgOff := config.Config{ProviderProxy: s.cfg}
			cfgOff.ProviderProxy.ResumeSessions = false
			if err := s.Apply(t.Context(), &cfgOff, true); err != nil {
				t.Fatalf("Apply(ResumeSessions=false) error = %v", err)
			}
			if gotApplyOff := drain(); !slices.Contains(gotApplyOff, ProviderCodex) {
				t.Fatalf("Apply(ResumeSessions=false) notifications = %v, want codex", gotApplyOff)
			}

			cfgOn := config.Config{ProviderProxy: s.cfg}
			cfgOn.ProviderProxy.ResumeSessions = true
			if err := s.Apply(t.Context(), &cfgOn, true); err != nil {
				t.Fatalf("Apply(ResumeSessions=true) error = %v", err)
			}
			if gotApplyOn := drain(); !slices.Contains(gotApplyOn, ProviderCodex) {
				t.Fatalf("Apply(ResumeSessions=true) notifications = %v, want codex", gotApplyOn)
			}
		},
	)
}

func TestUsageGateIsolationAndApplyCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should allow fresh route check while a usage read is stalled", func(t *testing.T) {
		t.Parallel()
		srv := proxytest.New(t)
		now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
		var clockMu sync.Mutex
		currentNow := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		}
		refs := map[string]string{}
		s := New(Options{
			Config:               config.DefaultProviderProxyConfig(),
			Now:                  currentNow,
			RequestTimeout:       2 * time.Second,
			RouteFreshnessWindow: 30 * time.Second,
			RouteCheckDeadline:   3 * time.Second,
			Resolve:              func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
			Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
				maps.Copy(refs, v)
				return nil
			},
		})
		if _, err := s.Connect(
			t.Context(),
			ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
		); err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		acct := s.Accounts(ProviderCodex)[0]

		usageEntered := make(chan struct{})
		releaseUsage := make(chan struct{})
		srv.SetHandler(apiCallPathSuffix, func(_ *http.Request) proxytest.Response {
			close(usageEntered)
			<-releaseUsage
			return proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{}"}`}
		})

		usageDone := make(chan error, 1)
		go func() {
			_, err := s.ReadUsage(t.Context(), acct)
			usageDone <- err
		}()
		<-usageEntered

		// Expire the cached route so Route() must perform a fresh upstream Check() while ReadUsage is stalled.
		clockMu.Lock()
		now = now.Add(time.Minute)
		clockMu.Unlock()

		route, err := s.Route(t.Context(), ProviderCodex)
		if err != nil || route == nil {
			close(releaseUsage)
			<-usageDone
			t.Fatalf("Route() while usage stalled = (%+v, %v), want fresh route", route, err)
		}
		close(releaseUsage)
		if err := <-usageDone; err != nil {
			t.Fatalf("ReadUsage() error = %v", err)
		}
	})

	t.Run(
		"Should allow fresh route check and queued usage read past request timeout while verify is stalled",
		func(t *testing.T) {
			t.Parallel()
			srv := proxytest.New(t)
			now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
			var clockMu sync.Mutex
			currentNow := func() time.Time {
				clockMu.Lock()
				defer clockMu.Unlock()
				return now
			}
			refs := map[string]string{}
			s := New(Options{
				Config:               config.DefaultProviderProxyConfig(),
				Now:                  currentNow,
				RequestTimeout:       time.Second,
				VerifyTimeout:        10 * time.Second,
				RouteFreshnessWindow: 30 * time.Second,
				RouteCheckDeadline:   3 * time.Second,
				Resolve:              func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
				Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
					maps.Copy(refs, v)
					return nil
				},
			})
			if _, err := s.Connect(
				t.Context(),
				ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
			); err != nil {
				t.Fatalf("Connect() error = %v", err)
			}
			acct := s.Accounts(ProviderCodex)[0]

			verifyEntered := make(chan struct{})
			releaseVerify := make(chan struct{})
			srv.SetHandler(verifyPathSuffix, func(_ *http.Request) proxytest.Response {
				close(verifyEntered)
				<-releaseVerify
				return proxytest.Response{Status: 200, Body: `{"status":"ok","verified":true}`}
			})
			srv.Set(apiCallPathSuffix, proxytest.Response{
				Status: 200,
				Body:   `{"status_code":200,"body":"{\"ok\":true}"}`,
			})

			verifyDone := make(chan error, 1)
			go func() {
				verifyDone <- s.Recheck(t.Context(), acct.ID)
			}()
			<-verifyEntered

			// Queue a usage read behind the stalled verify and hold verify longer than RequestTimeout.
			usageDone := make(chan error, 1)
			go func() {
				_, err := s.ReadUsage(t.Context(), acct)
				usageDone <- err
			}()

			// Expire the cached route and prove Route() still completes a fresh Check() on the control path.
			clockMu.Lock()
			now = now.Add(time.Minute)
			clockMu.Unlock()

			route, err := s.Route(t.Context(), ProviderCodex)
			if err != nil || route == nil {
				close(releaseVerify)
				<-verifyDone
				<-usageDone
				t.Fatalf("Route() while verify stalled = (%+v, %v), want fresh route", route, err)
			}

			// Wait longer than RequestTimeout (1s) before releasing verify; the queued usage read must still succeed
			// because its request timeout begins after acquiring auxMu.
			timer := time.NewTimer(1300 * time.Millisecond)
			select {
			case err := <-usageDone:
				timer.Stop()
				close(releaseVerify)
				<-verifyDone
				t.Fatalf("ReadUsage() finished while verify still held auxMu: err=%v", err)
			case <-timer.C:
			}
			close(releaseVerify)
			if err := <-verifyDone; err != nil {
				t.Fatalf("Recheck() error = %v", err)
			}
			if err := <-usageDone; err != nil {
				t.Fatalf("queued ReadUsage() after verify wait longer than RequestTimeout failed: %v", err)
			}
		},
	)

	t.Run("Should bound concurrent usage and control refusals and suppress subsequent calls", func(t *testing.T) {
		t.Parallel()
		s, srv, _ := fixture(t)
		acct := s.Accounts(ProviderCodex)[0]
		beforeCreds := srv.Hits(credentialsPath)
		srv.Set(credentialsPath, proxytest.Response{Status: 401})
		srv.Set(apiCallPathSuffix, proxytest.Response{Status: 401})

		controlErrs := make([]error, 6)
		usageErrs := make([]error, 6)
		var wg sync.WaitGroup
		for i := range controlErrs {
			wg.Go(func() {
				_, controlErrs[i] = s.client.Accounts(t.Context())
			})
			wg.Go(func() {
				_, usageErrs[i] = s.ReadUsage(t.Context(), acct)
			})
		}
		wg.Wait()

		for i, err := range controlErrs {
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if err == nil {
				t.Fatalf("controlErrs[%d] unexpectedly nil", i)
			}
		}
		for i, err := range usageErrs {
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if err == nil {
				t.Fatalf("usageErrs[%d] unexpectedly nil", i)
			}
		}
		credHits := srv.Hits(credentialsPath) - beforeCreds
		usageHits := srv.Hits(apiCallPathSuffix)
		if credHits > 1 || usageHits > 1 || credHits+usageHits == 0 {
			t.Fatalf("refused hits out of bounds: credentials=%d usage=%d (each must be <=1, sum >=1)",
				credHits, usageHits)
		}

		// Subsequent calls on both paths must be fully suppressed with zero additional upstream hits.
		_, err := s.Poll(t.Context())
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		_, err = s.ReadUsage(t.Context(), acct)
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		if srv.Hits(credentialsPath)-beforeCreds != credHits || srv.Hits(apiCallPathSuffix) != usageHits {
			t.Fatalf("refusal suppression broken: credentials=%d/%d usage=%d/%d",
				srv.Hits(credentialsPath)-beforeCreds, credHits, srv.Hits(apiCallPathSuffix), usageHits)
		}
	})

	t.Run(
		"Should invalidate connection data on canceled origin change while preserving options-only caches",
		func(t *testing.T) {
			t.Parallel()
			s, srv1, _ := fixture(t)
			acct := s.Accounts(ProviderCodex)[0]
			beforeStatus := s.Status()
			if beforeStatus.State != StateConnected || beforeStatus.CheckedAt == nil {
				t.Fatalf("initial status = %+v, want connected with CheckedAt", beforeStatus)
			}

			// Canceled options-only Apply must preserve client, accounts, CheckedAt, and connected state.
			canceledOpt, cancelOpt := context.WithCancel(t.Context())
			cancelOpt()
			optCfg := config.Config{
				ProviderProxy: s.cfg,
			}
			optCfg.ProviderProxy.ResumeSessions = false
			if err := s.Apply(canceledOpt, &optCfg, true); err != nil {
				t.Fatalf("canceled options Apply() error = %v", err)
			}
			afterOpt := s.Status()
			if afterOpt.State != StateConnected || afterOpt.CheckedAt == nil || afterOpt.ResumeSessions ||
				len(s.Accounts(ProviderCodex)) != 1 {
				t.Fatalf("options-only canceled Apply() lost cached connection state: status=%+v accounts=%d",
					afterOpt, len(s.Accounts(ProviderCodex)))
			}

			// Canceled origin-changing Apply must clear client, inventory, CheckedAt, and enter checking state.
			srv2 := proxytest.New(t)
			canceledOrigin, cancelOrigin := context.WithCancel(t.Context())
			cancelOrigin()
			originCfg := config.Config{
				ProviderProxy: s.cfg,
			}
			originCfg.ProviderProxy.BaseURL = srv2.URL
			if err := s.Apply(canceledOrigin, &originCfg, true); err != nil {
				t.Fatalf("canceled origin Apply() error = %v", err)
			}
			afterOrigin := s.Status()
			if afterOrigin.BaseURL != srv2.URL || afterOrigin.State != StateChecking || afterOrigin.CheckedAt != nil ||
				len(s.Accounts(ProviderCodex)) != 0 || afterOrigin.Error != nil {
				t.Fatalf("origin-changing canceled Apply() kept stale data: status=%+v accounts=%d",
					afterOrigin, len(s.Accounts(ProviderCodex)))
			}
			beforeOldUsage := srv1.Hits(apiCallPathSuffix)
			if _, err := s.ReadUsage(t.Context(), acct); err == nil {
				t.Fatal("ReadUsage succeeded against invalidated old server after canceled origin change")
			}
			if srv1.Hits(apiCallPathSuffix) != beforeOldUsage {
				t.Fatalf("ReadUsage hit old server after canceled origin change: hits=%d", srv1.Hits(apiCallPathSuffix))
			}
		},
	)
}
