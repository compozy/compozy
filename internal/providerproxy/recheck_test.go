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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
)

const (
	verifyPath        = management + "credentials/verify"
	apiCallPath       = management + "requests/api-call"
	cooldownResetPath = management + "routing/cooldown/reset"
)

func (s *Service) recheckDue(ctx context.Context) bool {
	accountID, dueAt, ok := s.nextAutoRecheck(s.now())
	if !ok || s.now().Before(dueAt) {
		return false
	}
	s.autoRecheckAccount(ctx, accountID)
	return true
}

type recheckTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func newRecheckTestClock(start time.Time) *recheckTestClock {
	return &recheckTestClock{now: start.UTC()}
}

func (c *recheckTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *recheckTestClock) Advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func recheckFixture(
	t *testing.T,
	clock *recheckTestClock,
	quotaFn func(family string, statusCode int, body, agyModelsBody []byte, blocks []Block) bool,
	credsBody string,
) (*Service, *proxytest.Server, *syncBuffer) {
	t.Helper()
	srv := proxytest.New(t)
	srv.Set("/v1/models", proxytest.Response{
		Status: 200,
		Body:   `{"data":[{"id":"claude-sonnet-5","owned_by":"anthropic"},{"id":"gpt-5","owned_by":"openai"}]}`,
	})
	if credsBody != "" {
		srv.Set(credentialsPath, proxytest.Response{Status: 200, Body: credsBody})
	}
	logs := &syncBuffer{}
	refs := map[string]string{}
	s := New(Options{
		Config:         config.DefaultProviderProxyConfig(),
		Logger:         slog.New(slog.NewJSONHandler(logs, nil)),
		Now:            clock.Now,
		QuotaAvailable: quotaFn,
		Resolve:        func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
		Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
			maps.Copy(refs, v)
			return nil
		},
	})
	v, err := s.Connect(
		t.Context(),
		ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey, ManagementKey: srv.ManagementKey},
	)
	if err != nil || v.State != StateConnected {
		t.Fatalf("Connect() status=%+v err=%v", v, err)
	}
	return s, srv, logs
}

func quotaBlockedCredJSON(provider, name, idx, email string, retryAt time.Time) string {
	return fmt.Sprintf(
		`{"provider":%q,"name":%q,"auth_index":%q,"email":%q,"quota_blocked":true,"cooldowns":[{"scope":"credential","reason":"quota","retry_at":%q}]}`,
		provider,
		name,
		idx,
		email,
		retryAt.UTC().Format(time.RFC3339),
	)
}

func simplePercentQuota(family string, statusCode int, body, _ []byte, _ []Block) bool {
	if statusCode != http.StatusOK || family == "" {
		return false
	}
	var payload struct {
		Used    *float64 `json:"used"`
		Blocked bool     `json:"blocked"`
	}
	if json.Unmarshal(body, &payload) != nil || payload.Used == nil || payload.Blocked {
		return false
	}
	return *payload.Used < 100
}

// UT-023: automatic and manual account rechecks, scheduling, decoder authority, serialization,
// failure cooldowns, missing verify endpoint, route replacement, cancellation, rate limits,
// management refusal suppression, redacted events, and metrics.
func TestAccountRecheck(t *testing.T) {
	t.Parallel()

	t.Run("Should skip disabled, needs-sign-in, available, and non-quota blocked accounts", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		retry := start.Add(5 * time.Minute)
		creds := fmt.Sprintf(`{"files":[
			{"provider":"claude","name":"off-acct","auth_index":"idx-off","disabled":true,"quota_blocked":true},
			{"provider":"claude","name":"login-acct","auth_index":"idx-login","requires_sign_in":true,"quota_blocked":true},
			{"provider":"claude","name":"open-acct","auth_index":"idx-open"},
			{"provider":"claude","name":"mixed-acct","auth_index":"idx-mixed","quota_blocked":true,"cooldowns":[
				{"scope":"credential","reason":"quota","retry_at":%q},
				{"scope":"credential","reason":"error","retry_at":%q}
			]},
			{"provider":"claude","name":"nonquota-acct","auth_index":"idx-err","cooldowns":[
				{"scope":"credential","reason":"error","retry_at":%q}
			]}
		]}`, retry.Format(time.RFC3339), retry.Add(time.Hour).Format(time.RFC3339), retry.Format(time.RFC3339))

		s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
		srv.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":10}"}`})
		srv.Set(verifyPath, proxytest.Response{Status: 200, Body: `{"success":true}`})

		clock.Advance(30 * time.Minute)
		if s.recheckDue(t.Context()) {
			t.Fatal("expected no eligible account to run automatic recheck")
		}
		if srv.Hits(apiCallPath) != 0 || srv.Hits(verifyPath) != 0 {
			t.Fatalf("unexpected requests: apiCall=%d verify=%d", srv.Hits(apiCallPath), srv.Hits(verifyPath))
		}
	})

	t.Run("Should check usage every 15 minutes and at expected return time without spin-looping", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		returnAt := start.Add(20 * time.Minute)
		creds := `{"files":[` + quotaBlockedCredJSON("claude", "acct-1", "idx-1", "one@example.test", returnAt) + `]}`

		var seenRawBody string
		quotaFn := func(family string, statusCode int, body, _ []byte, blocks []Block) bool {
			seenRawBody = string(body)
			return simplePercentQuota(family, statusCode, body, nil, blocks)
		}
		s, srv, _ := recheckFixture(t, clock, quotaFn, creds)
		srv.Set(apiCallPath, proxytest.Response{
			Status: 200,
			Body:   `{"status_code":200,"body":"{\"used\":100}"}`,
		})
		srv.Set(verifyPath, proxytest.Response{Status: 200, Body: `{"success":true}`})

		// Before 15m -> not due yet.
		clock.Advance(14 * time.Minute)
		if s.recheckDue(t.Context()) || srv.Hits(apiCallPath) != 0 {
			t.Fatalf("checked too early: hits=%d", srv.Hits(apiCallPath))
		}

		// At 15m -> periodic usage check runs, sees 100% -> does NOT verify.
		clock.Advance(time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected periodic 15m check to run")
		}
		if srv.Hits(apiCallPath) != 1 || srv.Hits(verifyPath) != 0 {
			t.Fatalf("at 15m: apiCall=%d verify=%d, want 1/0", srv.Hits(apiCallPath), srv.Hits(verifyPath))
		}
		if seenRawBody != `{"used":100}` {
			t.Fatalf("raw body = %q, want pre-masking provider response", seenRawBody)
		}

		// At 19m -> neither periodic (30m) nor returnAt (20m) is due.
		clock.Advance(4 * time.Minute)
		if s.recheckDue(t.Context()) || srv.Hits(apiCallPath) != 1 {
			t.Fatalf("checked before returnAt: hits=%d", srv.Hits(apiCallPath))
		}

		// At 20m (returnAt) -> usage still unknown (null) -> never proves recovery, no verify, no spin-loop.
		srv.Set(apiCallPath, proxytest.Response{
			Status: 200,
			Body:   `{"status_code":200,"body":"{}"}`,
		})
		clock.Advance(time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected returnAt check to run")
		}
		if srv.Hits(apiCallPath) != 2 || srv.Hits(verifyPath) != 0 {
			t.Fatalf("at returnAt: apiCall=%d verify=%d, want 2/0", srv.Hits(apiCallPath), srv.Hits(verifyPath))
		}
		// Immediately calling recheckDue again at the same timestamp must NOT spin-loop.
		if s.recheckDue(t.Context()) || srv.Hits(apiCallPath) != 2 {
			t.Fatalf("spin-looped at returnAt: hits=%d", srv.Hits(apiCallPath))
		}

		// 15m after returnAt (t+35m) -> usage reports 20% -> verifies ONCE and polls immediately.
		srv.Set(apiCallPath, proxytest.Response{
			Status: 200,
			Body:   `{"status_code":200,"body":"{\"used\":20}"}`,
		})
		var verifyPayload map[string]string
		srv.SetHandler(verifyPath, func(r *http.Request) proxytest.Response {
			_ = json.NewDecoder(r.Body).Decode(&verifyPayload)
			srv.Set(credentialsPath, proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"claude","name":"acct-1","auth_index":"idx-1","email":"one@example.test"}]}`,
			})
			return proxytest.Response{Status: 200, Body: `{"success":true}`}
		})
		beforeCredHits := srv.Hits(credentialsPath)
		clock.Advance(15 * time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected recovery check to run")
		}
		if srv.Hits(verifyPath) != 1 {
			t.Fatalf("verify hits = %d, want 1", srv.Hits(verifyPath))
		}
		if verifyPayload["name"] != "acct-1" {
			t.Fatalf("verify payload = %+v, want name=acct-1", verifyPayload)
		}
		if srv.Hits(cooldownResetPath) != 0 {
			t.Fatalf("cooldown reset called %d times, want 0", srv.Hits(cooldownResetPath))
		}
		if srv.Hits(credentialsPath) != beforeCredHits+1 {
			t.Fatalf(
				"expected immediate poll after verify: cred hits before=%d after=%d",
				beforeCredHits,
				srv.Hits(credentialsPath),
			)
		}
		pool, _ := s.Pool(ProviderClaude, "")
		if pool.Status != Open || pool.Available != 1 {
			t.Fatalf("pool after recheck = %+v, want open with 1 available", pool)
		}
	})

	t.Run("Should delay next automatic test by at least 30 minutes after verify failure", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		returnAt := start.Add(5 * time.Minute)
		creds := `{"files":[` + quotaBlockedCredJSON("codex", "codex-1", "idx-1", "two@example.test", returnAt) + `]}`

		s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
		srv.Set(apiCallPath, proxytest.Response{
			Status: 200,
			Body:   `{"status_code":200,"body":"{\"used\":10}"}`,
		})
		srv.Set(verifyPath, proxytest.Response{Status: 409, Body: `{"error":"verification_not_applied"}`})

		clock.Advance(5 * time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected initial verify attempt")
		}
		if srv.Hits(verifyPath) != 1 {
			t.Fatalf("verify hits = %d, want 1", srv.Hits(verifyPath))
		}

		// At +29m after failure -> still inside 30m failure cooldown.
		clock.Advance(29 * time.Minute)
		if s.recheckDue(t.Context()) || srv.Hits(verifyPath) != 1 {
			t.Fatalf("retested before 30m failure cooldown: verify hits=%d", srv.Hits(verifyPath))
		}

		// At +30m after failure -> eligible again and succeeds.
		srv.Set(verifyPath, proxytest.Response{Status: 200, Body: `{"success":true}`})
		clock.Advance(time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected retry after 30m failure cooldown")
		}
		if srv.Hits(verifyPath) != 2 {
			t.Fatalf("verify hits = %d, want 2", srv.Hits(verifyPath))
		}
	})

	t.Run(
		"Should respect recheck_accounts false for automatic checks while preserving manual recheck",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newRecheckTestClock(start)
			returnAt := start.Add(5 * time.Minute)
			creds := `{"files":[` + quotaBlockedCredJSON(
				"claude",
				"acct-1",
				"idx-1",
				"three@example.test",
				returnAt,
			) + `]}`

			s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
			srv.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":5}"}`})
			srv.Set(verifyPath, proxytest.Response{Status: 200, Body: `{"success":true}`})

			disabled := false
			st, err := s.Update(t.Context(), Patch{RecheckAccounts: &disabled})
			if err != nil || st.Recheck.Enabled {
				t.Fatalf("Update(recheck_accounts=false) status=%+v err=%v", st, err)
			}

			clock.Advance(30 * time.Minute)
			if s.recheckDue(t.Context()) || srv.Hits(apiCallPath) != 0 || srv.Hits(verifyPath) != 0 {
				t.Fatalf(
					"auto recheck ran while disabled: apiCall=%d verify=%d",
					srv.Hits(apiCallPath),
					srv.Hits(verifyPath),
				)
			}

			acctID := s.Accounts(ProviderClaude)[0].ID
			beforeCreds := srv.Hits(credentialsPath)
			if err := s.Recheck(t.Context(), acctID); err != nil {
				t.Fatalf("manual Recheck() error = %v", err)
			}
			if srv.Hits(verifyPath) != 1 || srv.Hits(credentialsPath) != beforeCreds+1 {
				t.Fatalf(
					"manual recheck did not verify and poll: verify=%d creds=%d/%d",
					srv.Hits(verifyPath),
					srv.Hits(credentialsPath),
					beforeCreds+1,
				)
			}
		},
	)

	t.Run("Should serialize concurrent automatic and manual rechecks and honor cancellation", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		returnAt := start.Add(5 * time.Minute)
		creds := `{"files":[` +
			quotaBlockedCredJSON("claude", "acct-1", "idx-1", "a@example.test", returnAt) + `,` +
			quotaBlockedCredJSON("claude", "acct-2", "idx-2", "b@example.test", returnAt) +
			`]}`

		s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
		srv.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":5}"}`})

		entered := make(chan struct{}, 2)
		release := make(chan struct{})
		var inFlight, maxInFlight atomic.Int32
		srv.SetHandler(verifyPath, func(_ *http.Request) proxytest.Response {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			entered <- struct{}{}
			<-release
			inFlight.Add(-1)
			return proxytest.Response{Status: 200, Body: `{"success":true}`}
		})

		accounts := s.Accounts(ProviderClaude)
		clock.Advance(5 * time.Minute)

		autoDone := make(chan struct{})
		go func() {
			defer close(autoDone)
			s.recheckDue(t.Context())
		}()
		<-entered

		// A canceled manual caller waiting behind the active check returns context.Canceled immediately.
		cancelCtx, cancel := context.WithCancel(t.Context())
		manualCanceled := make(chan error, 1)
		go func() {
			manualCanceled <- s.Recheck(cancelCtx, accounts[1].ID)
		}()
		cancel()
		if err := <-manualCanceled; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled manual Recheck() err = %v, want context.Canceled", err)
		}

		// A live manual caller queues behind the active automatic verify and never overlaps.
		manualDone := make(chan error, 1)
		go func() {
			manualDone <- s.Recheck(t.Context(), accounts[1].ID)
		}()
		close(release)
		<-autoDone
		if err := <-manualDone; err != nil {
			t.Fatalf("queued manual Recheck() err = %v", err)
		}
		if got := maxInFlight.Load(); got != 1 {
			t.Fatalf("max concurrent verify requests = %d, want 1", got)
		}
	})

	t.Run("Should disable automatic rechecks with explicit reason when verify endpoint is missing", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		returnAt := start.Add(5 * time.Minute)
		creds := `{"files":[` + quotaBlockedCredJSON(
			"claude",
			"acct-1",
			"idx-1",
			"missing@example.test",
			returnAt,
		) + `]}`

		s, srv, logs := recheckFixture(t, clock, simplePercentQuota, creds)
		srv.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":5}"}`})
		srv.Set(verifyPath, proxytest.Response{Status: 404})

		var notified atomic.Int32
		unsub := s.Subscribe(func(string) { notified.Add(1) })
		defer unsub()

		clock.Advance(5 * time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected verify attempt")
		}
		st := s.Status()
		if st.Recheck.Available || st.Recheck.Reason != RecheckReasonEndpointUnavailable {
			t.Fatalf(
				"recheck status = %+v, want unavailable with reason %q",
				st.Recheck,
				RecheckReasonEndpointUnavailable,
			)
		}
		if notified.Load() == 0 {
			t.Fatal("expected subscriber notification when verify endpoint is missing")
		}

		// Automatic recheck must not run again on later ticks.
		clock.Advance(time.Hour)
		if s.recheckDue(t.Context()) || srv.Hits(verifyPath) != 1 || srv.Hits(apiCallPath) != 1 {
			t.Fatalf(
				"auto recheck kept running after 404: apiCall=%d verify=%d",
				srv.Hits(apiCallPath),
				srv.Hits(verifyPath),
			)
		}
		if !strings.Contains(logs.String(), RecheckReasonEndpointUnavailable) {
			t.Fatalf("expected %q in logs: %s", RecheckReasonEndpointUnavailable, logs.String())
		}
	})

	t.Run(
		"Should keep automatic rechecks enabled when verify returns 404 for deleted account or upstream error",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newRecheckTestClock(start)
			returnAt := start.Add(5 * time.Minute)
			creds := `{"files":[` + quotaBlockedCredJSON(
				"claude",
				"deleted-acct",
				"idx-del",
				"del@example.test",
				returnAt,
			) + `]}`

			s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
			srv.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":5}"}`})
			srv.Set(verifyPath, proxytest.Response{Status: 404, Body: `{"error":"auth file not found"}`})

			// Deleted credential 404 during automatic recheck must NOT disable rechecks globally.
			clock.Advance(5 * time.Minute)
			if !s.recheckDue(t.Context()) {
				t.Fatal("expected verify attempt for deleted credential")
			}
			st := s.Status()
			if !st.Recheck.Available || st.Recheck.Reason != "" {
				t.Fatalf("deleted credential 404 disabled automatic rechecks: %+v", st.Recheck)
			}

			// Manual recheck on the deleted credential maps to ProblemCodeAccountNotFound without disabling rechecks.
			acctID := s.Accounts(ProviderClaude)[0].ID
			err := s.Recheck(t.Context(), acctID)
			assertProblemCode(t, err, ProblemCodeAccountNotFound)
			if st := s.Status(); !st.Recheck.Available || st.Recheck.Reason != "" {
				t.Fatalf("manual deleted credential 404 disabled automatic rechecks: %+v", st.Recheck)
			}

			// Upstream verify 404 payload ({"status":"error","verified":false}) also keeps automatic rechecks enabled.
			srv.Set(verifyPath, proxytest.Response{
				Status: 404,
				Body:   `{"status":"error","verified":false,"error":"model not found"}`,
			})
			err = s.Recheck(t.Context(), acctID)
			assertProblemCode(t, err, ProblemCodeUnreachable)
			if st := s.Status(); !st.Recheck.Available || st.Recheck.Reason != "" {
				t.Fatalf("upstream verify 404 disabled automatic rechecks: %+v", st.Recheck)
			}
		},
	)

	t.Run(
		"Should treat verify 401/403 with verified:false as account cooldown while keeping management-key 401/403 refused",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newRecheckTestClock(start)
			returnAt := start.Add(5 * time.Minute)
			creds := `{"files":[` +
				quotaBlockedCredJSON("claude", "acct-1", "idx-1", "one@example.test", returnAt) + `,` +
				quotaBlockedCredJSON("claude", "acct-2", "idx-2", "two@example.test", returnAt) +
				`]}`

			s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
			srv.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":5}"}`})

			// 1. Account 1 receives 401 with verified:false -> failed account test, NOT a management-key refusal.
			srv.Set(verifyPath, proxytest.Response{
				Status: 401,
				Body:   `{"status":"error","verified":false,"error":"upstream token expired"}`,
			})
			clock.Advance(5 * time.Minute)
			if !s.recheckDue(t.Context()) {
				t.Fatal("expected auto recheck for acct-1")
			}
			if st := s.Status(); st.State != StateConnected || !st.Recheck.Available || st.Recheck.Reason != "" {
				t.Fatalf("verify 401 verified:false corrupted proxy state: %+v", st)
			}

			// 2. Account 2 still runs on the very next auto recheck (management key is still active);
			//    receiving 403 with verified:false puts only account 2 on cooldown.
			srv.Set(verifyPath, proxytest.Response{
				Status: 403,
				Body:   `{"status":"error","verified":false,"error":"account forbidden"}`,
			})
			if !s.recheckDue(t.Context()) {
				t.Fatal("expected auto recheck for acct-2 while acct-1 is on cooldown")
			}
			if st := s.Status(); st.State != StateConnected || !st.Recheck.Available || st.Recheck.Reason != "" {
				t.Fatalf("verify 403 verified:false corrupted proxy state: %+v", st)
			}
			if srv.Hits(verifyPath) != 2 {
				t.Fatalf("verify hits = %d, want 2", srv.Hits(verifyPath))
			}

			// Both accounts are now in 30m failure cooldown while management key stays active.
			clock.Advance(29 * time.Minute)
			if s.recheckDue(t.Context()) || srv.Hits(verifyPath) != 2 {
				t.Fatalf("accounts bypassed 30m cooldown after verified:false: hits=%d", srv.Hits(verifyPath))
			}

			// 3. Management-key 401 ("invalid management key", no verified field) stops all further management calls.
			srv.Set(verifyPath, proxytest.Response{
				Status: 401,
				Body:   `{"error":"invalid management key"}`,
			})
			accounts := s.Accounts(ProviderClaude)
			err := s.Recheck(t.Context(), accounts[0].ID)
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if st := s.Status(); st.State != StateManagementKeyRefused || st.Recheck.Available ||
				st.Recheck.Reason != RecheckReasonManagementKeyRefused {
				t.Fatalf("status after invalid management key 401 = %+v, want management_key_refused", st)
			}
			beforeVerify := srv.Hits(verifyPath)
			err = s.Recheck(t.Context(), accounts[1].ID)
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if srv.Hits(verifyPath) != beforeVerify {
				t.Fatalf(
					"management refusal suppression failed after 401: hits=%d/%d",
					srv.Hits(verifyPath),
					beforeVerify,
				)
			}

			// 4. Separate service: 403 blocked-address (no verified field) also refuses and stops after one attempt.
			s2, srv2, _ := recheckFixture(t, newRecheckTestClock(start), simplePercentQuota, creds)
			srv2.Set(verifyPath, proxytest.Response{
				Status: 403,
				Body:   `{"error":"too many failed management key attempts"}`,
			})
			acct2 := s2.Accounts(ProviderClaude)[0].ID
			err = s2.Recheck(t.Context(), acct2)
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if srv2.Hits(verifyPath) != 1 {
				t.Fatalf("403 blocked address verify hits = %d, want 1", srv2.Hits(verifyPath))
			}
			err = s2.Recheck(t.Context(), acct2)
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if srv2.Hits(verifyPath) != 1 {
				t.Fatalf("403 blocked address was not suppressed: hits=%d, want 1", srv2.Hits(verifyPath))
			}
		},
	)

	t.Run("Should invalidate in-flight recheck on route replacement without corrupting new route", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		returnAt := start.Add(5 * time.Minute)
		creds := `{"files":[` + quotaBlockedCredJSON("claude", "acct-1", "idx-1", "swap@example.test", returnAt) + `]}`

		s, srv1, _ := recheckFixture(t, clock, simplePercentQuota, creds)
		srv1.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":5}"}`})

		verifyStarted := make(chan struct{})
		releaseVerify := make(chan struct{})
		srv1.SetHandler(verifyPath, func(_ *http.Request) proxytest.Response {
			close(verifyStarted)
			<-releaseVerify
			// Old server returns 404 after replacement; must NOT disable recheck on the new route.
			return proxytest.Response{Status: 404}
		})

		clock.Advance(5 * time.Minute)
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.recheckDue(t.Context())
		}()
		<-verifyStarted

		srv2 := proxytest.New(t)
		srv2.Set("/v1/models", proxytest.Response{
			Status: 200,
			Body:   `{"data":[{"id":"claude-sonnet-5","owned_by":"anthropic"}]}`,
		})
		srv2.Set(credentialsPath, proxytest.Response{Status: 200, Body: creds})
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv2.URL,
			ClientKey:     srv2.ClientKey,
			ManagementKey: srv2.ManagementKey,
		}); err != nil {
			t.Fatalf("Connect(srv2) error = %v", err)
		}

		close(releaseVerify)
		<-done

		st := s.Status()
		if st.BaseURL != srv2.URL || !st.Recheck.Available || st.Recheck.Reason != "" {
			t.Fatalf("stale verify corrupted new route status: %+v", st)
		}
		if got := s.RecheckMetrics()[recheckResultStaleRoute]; got != 1 {
			t.Fatalf("stale_route metric = %d, want 1", got)
		}
	})

	t.Run("Should preserve management refusal suppression and usage 429 cooldown with Retry-After", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		returnAt := start.Add(5 * time.Minute)
		creds := `{"files":[` + quotaBlockedCredJSON("claude", "acct-1", "idx-1", "limit@example.test", returnAt) + `]}`

		s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
		srv.Set(apiCallPath, proxytest.Response{
			Status: 200,
			Body:   `{"status_code":429,"header":{"Retry-After":["1200"]},"body":"{}"}`,
		})
		srv.Set(verifyPath, proxytest.Response{Status: 200, Body: `{"success":true}`})

		// First check at returnAt observes 429 with Retry-After=20m.
		clock.Advance(5 * time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected usage check at returnAt")
		}
		if srv.Hits(apiCallPath) != 1 || srv.Hits(verifyPath) != 0 {
			t.Fatalf("after 429: apiCall=%d verify=%d, want 1/0", srv.Hits(apiCallPath), srv.Hits(verifyPath))
		}

		// 19 minutes later -> still within 20m Retry-After cooldown (exceeds normal 15m interval).
		clock.Advance(19 * time.Minute)
		if s.recheckDue(t.Context()) || srv.Hits(apiCallPath) != 1 {
			t.Fatalf("violated 429 Retry-After cooldown: hits=%d", srv.Hits(apiCallPath))
		}

		// At 20m -> cooldown expires; management key now returns 401 -> suppression stops all future management calls.
		srv.Set(apiCallPath, proxytest.Response{Status: 401})
		clock.Advance(time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected usage check after 429 cooldown")
		}
		st := s.Status()
		if st.State != StateManagementKeyRefused || st.Recheck.Reason != RecheckReasonManagementKeyRefused {
			t.Fatalf("status after 401 = %+v, want management_key_refused", st)
		}
		beforeHits := srv.Hits(apiCallPath)
		clock.Advance(time.Hour)
		if s.recheckDue(t.Context()) || srv.Hits(apiCallPath) != beforeHits {
			t.Fatalf(
				"auto recheck ignored management refusal suppression: hits=%d/%d",
				srv.Hits(apiCallPath),
				beforeHits,
			)
		}
		acctID := s.Accounts(ProviderClaude)[0].ID
		if err := s.Recheck(t.Context(), acctID); err == nil || srv.Hits(verifyPath) != 0 {
			t.Fatalf("manual recheck bypassed management refusal gate: err=%v verifyHits=%d", err, srv.Hits(verifyPath))
		}
	})

	t.Run("Should reject unknown, off, and needs-sign-in accounts on manual recheck", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		creds := `{"files":[
			{"provider":"claude","name":"off-acct","auth_index":"idx-off","disabled":true},
			{"provider":"claude","name":"login-acct","auth_index":"idx-login","requires_sign_in":true}
		]}`
		s, srv, _ := recheckFixture(t, clock, simplePercentQuota, creds)
		srv.Set(verifyPath, proxytest.Response{Status: 200, Body: `{"success":true}`})

		errNotFound := s.Recheck(t.Context(), "acc_missing")
		if p, ok := errors.AsType[*Problem](errNotFound); !ok || p.Code != ProblemCodeAccountNotFound {
			t.Fatalf("unknown account err = %v, want %s", errNotFound, ProblemCodeAccountNotFound)
		}
		for _, a := range s.Accounts(ProviderClaude) {
			errInelig := s.Recheck(t.Context(), a.ID)
			if p, ok := errors.AsType[*Problem](errInelig); !ok || p.Code != ProblemCodeAccountRecheckIneligible {
				t.Fatalf(
					"account %s (%s) err = %v, want %s",
					a.ID,
					a.State,
					errInelig,
					ProblemCodeAccountRecheckIneligible,
				)
			}
		}
		if srv.Hits(verifyPath) != 0 {
			t.Fatalf("verify called %d times for ineligible accounts, want 0", srv.Hits(verifyPath))
		}
	})

	t.Run(
		"Should report management_key_missing without requests or state changes when no management key is set",
		func(t *testing.T) {
			t.Parallel()
			srv := proxytest.New(t)
			srv.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"claude-sonnet-5","owned_by":"anthropic"}]}`,
			})
			refs := map[string]string{}
			s := New(Options{
				Config:  config.DefaultProviderProxyConfig(),
				Resolve: func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
				Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
					maps.Copy(refs, v)
					return nil
				},
			})
			st, err := s.Connect(t.Context(), ConnectRequest{BaseURL: srv.URL, ClientKey: srv.ClientKey})
			if err != nil || st.State != StateConnected || st.HasManagementKey {
				t.Fatalf("Connect(no management key) status=%+v err=%v", st, err)
			}

			assertMissingKeyProblem := func(t *testing.T, label string, err error) {
				t.Helper()
				p, ok := errors.AsType[*Problem](err)
				if !ok || p.Code != ProblemCodeManagementKeyMissing ||
					p.Message != "The provider proxy has no management key." ||
					p.Action != "Add the management key to test accounts and see limits." {
					t.Fatalf("%s err = %#v, want management_key_missing problem", label, err)
				}
			}

			assertMissingKeyProblem(t, "Recheck", s.Recheck(t.Context(), "acc_any"))
			_, err = s.ReadUsage(t.Context(), Account{ID: "acc_any", Family: ProviderClaude})
			assertMissingKeyProblem(t, "ReadUsage", err)
			_, err = s.client.Accounts(t.Context())
			assertMissingKeyProblem(t, "client.Accounts", err)
			_, err = s.client.ReadUsage(t.Context(), Account{ID: "acc_any", Family: ProviderClaude, authIndex: "idx-1"})
			assertMissingKeyProblem(t, "client.ReadUsage", err)
			err = s.client.Verify(t.Context(), Account{ID: "acc_any", Family: ProviderClaude, name: "acct-1"})
			assertMissingKeyProblem(t, "client.Verify", err)

			if srv.Hits(credentialsPath) != 0 || srv.Hits(apiCallPath) != 0 || srv.Hits(verifyPath) != 0 {
				t.Fatalf(
					"empty management key sent requests: credentials=%d apiCall=%d verify=%d",
					srv.Hits(credentialsPath),
					srv.Hits(apiCallPath),
					srv.Hits(verifyPath),
				)
			}
			after := s.Status()
			if after.State != StateConnected || after.Error != nil || after.HasManagementKey ||
				after.Recheck.Available || after.Recheck.Reason != RecheckReasonManagementKeyMissing {
				t.Fatalf("status mutated after missing-key calls: %+v", after)
			}
			if s.gate.isRefused(srv.URL, "") {
				t.Fatal("empty management key poisoned refusal gate")
			}
		},
	)

	t.Run("Should emit redacted account_recheck events and expose recheck metrics", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newRecheckTestClock(start)
		returnAt := start.Add(5 * time.Minute)
		secretEmail := "private-fixture@example.test"
		secretAuthIdx := "fixture-auth-index-secret"
		creds := `{"files":[` + quotaBlockedCredJSON("claude", "acct-1", secretAuthIdx, secretEmail, returnAt) + `]}`

		s, srv, logs := recheckFixture(t, clock, simplePercentQuota, creds)
		srv.Set(apiCallPath, proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":25}"}`})
		srv.Set(verifyPath, proxytest.Response{Status: 200, Body: `{"success":true}`})

		clock.Advance(5 * time.Minute)
		if !s.recheckDue(t.Context()) {
			t.Fatal("expected auto recheck")
		}

		logged := logs.String()
		if !strings.Contains(logged, "provider_proxy.account_recheck") {
			t.Fatalf("missing provider_proxy.account_recheck event in logs: %s", logged)
		}
		for _, forbidden := range []string{secretEmail, secretAuthIdx, srv.ClientKey, srv.ManagementKey} {
			if strings.Contains(logged, forbidden) {
				t.Fatalf("log leaked sensitive value %q: %s", forbidden, logged)
			}
		}
		metrics := s.RecheckMetrics()
		if metrics[recheckResultSuccess] != 1 {
			t.Fatalf("recheck metrics = %+v, want success=1", metrics)
		}
	})

	t.Run(
		"Should discard automatic recheck usage snapshot when blocked models or family change during read",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newRecheckTestClock(start)
			returnAt := start.Add(5 * time.Minute)
			modelBlockCred := func(provider, model string) string {
				return fmt.Sprintf(
					`{"files":[{"provider":%q,"name":"acct-stale","auth_index":"idx-stale","cooldowns":[{"scope":"model","model_key":%q,"reason":"quota","retry_at":%q}]}]}`,
					provider,
					model,
					returnAt.Format(time.RFC3339),
				)
			}

			var (
				quotaMu     sync.Mutex
				seenBlocks  [][]Block
				seenFamily  []string
				verifyMu    sync.Mutex
				verifyModel string
			)
			quotaFn := func(family string, statusCode int, body, _ []byte, blocks []Block) bool {
				quotaMu.Lock()
				seenFamily = append(seenFamily, family)
				cp := make([]Block, len(blocks))
				copy(cp, blocks)
				seenBlocks = append(seenBlocks, cp)
				quotaMu.Unlock()
				return simplePercentQuota(family, statusCode, body, nil, blocks)
			}
			s, srv, _ := recheckFixture(t, clock, quotaFn, modelBlockCred("codex", "model-x"))
			srv.SetHandler(verifyPath, func(r *http.Request) proxytest.Response {
				var payload map[string]string
				if json.NewDecoder(r.Body).Decode(&payload) == nil {
					verifyMu.Lock()
					verifyModel = payload["model"]
					verifyMu.Unlock()
				}
				return proxytest.Response{Status: 200, Body: `{"success":true}`}
			})

			usageEntered := make(chan struct{})
			releaseUsage := make(chan struct{})
			var firstCall atomic.Bool
			srv.SetHandler(apiCallPath, func(*http.Request) proxytest.Response {
				if firstCall.CompareAndSwap(false, true) {
					close(usageEntered)
					<-releaseUsage
				}
				return proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":10}"}`}
			})

			clock.Advance(5 * time.Minute)
			ranCh := make(chan bool, 1)
			go func() {
				ranCh <- s.recheckDue(t.Context())
			}()
			select {
			case <-usageEntered:
			case <-time.After(2 * time.Second):
				t.Fatal("auto recheck did not start usage read")
			}

			// Replace model-x block with model-y block while the usage read is in flight.
			srv.Set(credentialsPath, proxytest.Response{Status: 200, Body: modelBlockCred("codex", "model-y")})
			if _, err := s.Poll(t.Context()); err != nil {
				t.Fatalf("Poll(model-y) error = %v", err)
			}
			close(releaseUsage)
			if ran := <-ranCh; !ran {
				t.Fatal("expected recheckDue to execute due check")
			}

			quotaMu.Lock()
			callsAfterModelChange := len(seenBlocks)
			quotaMu.Unlock()
			if callsAfterModelChange != 0 || srv.Hits(verifyPath) != 0 {
				t.Fatalf(
					"stale usage snapshot was not discarded on model change: quotaCalls=%d verifyHits=%d",
					callsAfterModelChange,
					srv.Hits(verifyPath),
				)
			}
			if got := s.RecheckMetrics()[recheckResultStaleRoute]; got != 1 {
				t.Fatalf("stale_route metric = %d, want 1", got)
			}

			// Now change the account's family during the next in-flight usage read; it must also discard.
			familyEntered := make(chan struct{})
			releaseFamily := make(chan struct{})
			var secondCall atomic.Bool
			srv.SetHandler(apiCallPath, func(*http.Request) proxytest.Response {
				if secondCall.CompareAndSwap(false, true) {
					close(familyEntered)
					<-releaseFamily
				}
				return proxytest.Response{Status: 200, Body: `{"status_code":200,"body":"{\"used\":10}"}`}
			})
			go func() {
				ranCh <- s.recheckDue(t.Context())
			}()
			select {
			case <-familyEntered:
			case <-time.After(2 * time.Second):
				t.Fatal("second auto recheck did not start usage read")
			}
			srv.Set(credentialsPath, proxytest.Response{Status: 200, Body: modelBlockCred("claude", "model-y")})
			if _, err := s.Poll(t.Context()); err != nil {
				t.Fatalf("Poll(claude) error = %v", err)
			}
			close(releaseFamily)
			if ran := <-ranCh; !ran {
				t.Fatal("expected second recheckDue to execute due check")
			}
			quotaMu.Lock()
			callsAfterFamilyChange := len(seenBlocks)
			quotaMu.Unlock()
			if callsAfterFamilyChange != 0 || srv.Hits(verifyPath) != 0 {
				t.Fatalf(
					"stale usage snapshot was not discarded on family change: quotaCalls=%d verifyHits=%d",
					callsAfterFamilyChange,
					srv.Hits(verifyPath),
				)
			}
			if got := s.RecheckMetrics()[recheckResultStaleRoute]; got != 2 {
				t.Fatalf("stale_route metric after family change = %d, want 2", got)
			}

			// A fresh read for the stable current target (claude, model-y) proceeds and verifies model-y.
			if !s.recheckDue(t.Context()) {
				t.Fatal("expected fresh recheck for current target to run")
			}
			quotaMu.Lock()
			gotFamilies := append([]string(nil), seenFamily...)
			gotBlocks := append([][]Block(nil), seenBlocks...)
			quotaMu.Unlock()
			if len(gotFamilies) != 1 || gotFamilies[0] != ProviderClaude ||
				len(gotBlocks[0]) != 1 || gotBlocks[0][0].Model != "model-y" {
				t.Fatalf("QuotaAvailable evaluated (%v, %+v), want (claude, model-y)", gotFamilies, gotBlocks)
			}
			verifyMu.Lock()
			gotVerifyModel := verifyModel
			verifyMu.Unlock()
			if srv.Hits(verifyPath) != 1 || gotVerifyModel != "model-y" {
				t.Fatalf("verify hits=%d model=%q, want 1 / model-y", srv.Hits(verifyPath), gotVerifyModel)
			}
		},
	)

	t.Run(
		"Should record management refusal when 401 or 403 verify body read is canceled while preserving cancellation",
		func(t *testing.T) {
			t.Parallel()
			for _, statusCode := range []int{http.StatusUnauthorized, http.StatusForbidden} {
				t.Run(fmt.Sprintf("status_%d", statusCode), func(t *testing.T) {
					t.Parallel()
					const (
						clientKey = "fixture-a17-client-key"
						mgmtKey   = "fixture-a17-mgmt-key"
						// Larger than the socket buffers of both ends.
						partialBodyBytes = 32 << 20
					)
					var credHits, verifyHits atomic.Int32
					verifyBodyRead := make(chan struct{})
					var signalOnce sync.Once
					srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("X-CPA-VERSION", "8.1.36")
						w.Header().Set("X-CPA-SERVER-ID", "fixture-a17-server")
						switch r.URL.Path {
						case "/v1/models":
							w.WriteHeader(http.StatusOK)
							if _, err := w.Write([]byte(`{"data":[{"id":"gpt-5","owned_by":"openai"}]}`)); err != nil {
								return
							}
						case credentialsPath:
							credHits.Add(1)
							w.WriteHeader(http.StatusOK)
							if _, err := w.Write([]byte(
								`{"files":[{"provider":"codex","name":"acct-a17","auth_index":"idx-a17"}]}`,
							)); err != nil {
								return
							}
						case verifyPath:
							verifyHits.Add(1)
							w.WriteHeader(statusCode)
							// The write ends only after the client reads the body, so the client has the status.
							if _, err := w.Write(bytes.Repeat([]byte("x"), partialBodyBytes)); err != nil {
								return
							}
							signalOnce.Do(func() { close(verifyBodyRead) })
							<-r.Context().Done()
						default:
							w.WriteHeader(http.StatusNotFound)
						}
					}))
					t.Cleanup(srv.Close)

					refs := map[string]string{}
					s := New(Options{
						Config:           config.DefaultProviderProxyConfig(),
						MaxResponseBytes: 2 * partialBodyBytes,
						Logger:           slog.New(slog.NewJSONHandler(&syncBuffer{}, nil)),
						Resolve:          func(_ context.Context, ref string) (string, error) { return refs[ref], nil },
						Save: func(_ context.Context, _ config.ProviderProxyConfig, v map[string]string) error {
							maps.Copy(refs, v)
							return nil
						},
					})
					if _, err := s.Connect(t.Context(), ConnectRequest{
						BaseURL:       srv.URL,
						ClientKey:     clientKey,
						ManagementKey: mgmtKey,
					}); err != nil {
						t.Fatalf("Connect() error = %v", err)
					}
					acctID := s.Accounts(ProviderCodex)[0].ID
					credsBefore := credHits.Load()

					callCtx, cancelCall := context.WithCancel(t.Context())
					defer cancelCall()
					errCh := make(chan error, 1)
					go func() {
						errCh <- s.Recheck(callCtx, acctID)
					}()
					select {
					case <-verifyBodyRead:
					case <-time.After(10 * time.Second):
						t.Fatal("client did not read the verify body")
					}
					cancelCall()

					select {
					case err := <-errCh:
						if !errors.Is(err, context.Canceled) {
							t.Fatalf("Recheck() error = %v, want context.Canceled", err)
						}
					case <-time.After(2 * time.Second):
						t.Fatal("Recheck() did not return after cancellation")
					}

					if !s.gate.isRefused(srv.URL, mgmtKey) {
						t.Fatal("expected management key to be marked refused on canceled 401/403 verify")
					}
					if st := s.Status(); st.State != StateManagementKeyRefused {
						t.Fatalf("Status().State = %q, want %q", st.State, StateManagementKeyRefused)
					}
					if _, err := s.Poll(t.Context()); err == nil {
						t.Fatal("expected Poll() to return management_key_refused without retrying")
					} else {
						assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
					}
					if credHits.Load() != credsBefore || verifyHits.Load() != 1 {
						t.Fatalf(
							"management refusal guard bypassed: credHits=%d/%d verifyHits=%d",
							credHits.Load(),
							credsBefore,
							verifyHits.Load(),
						)
					}
				})
			}
		},
	)
}
