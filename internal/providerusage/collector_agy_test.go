package providerusage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/zalando/go-keyring"
	ss "github.com/zalando/go-keyring/secret_service"
)

const agyQuotaFixture = `{"groups":[{"displayName":"Claude and GPT models","buckets":[` +
	`{"bucketId":"3p-weekly","displayName":"Weekly Limit Remaining","window":"weekly",` +
	`"remainingFraction":0.75,"resetTime":"2026-10-27T00:00:00Z"},` +
	`{"bucketId":"3p-5h","displayName":"Five Hour Limit Remaining","window":"5h",` +
	`"remainingFraction":0.4,"resetTime":"2026-10-21T03:00:00Z"},` +
	`{"bucketId":"3p-off","window":"weekly","remainingFraction":1,"disabled":true}]}],` +
	`"buckets":[{"bucketId":"burst","displayName":"Burst","window":"10m","remainingFraction":0}]}`

const agyAvailableModelsFixture = `{"models":{` +
	`"gemini-3.1-pro-high":{"displayName":"Gemini 3.1 Pro (High)","modelProvider":"MODEL_PROVIDER_GOOGLE",` +
	`"quotaInfo":{"remainingFraction":0.8,"resetTime":"2026-10-21T05:00:00Z"}},` +
	`"gemini-3-flash":{"displayName":"Gemini 3 Flash","modelProvider":"MODEL_PROVIDER_GOOGLE",` +
	`"quotaInfo":{"remainingFraction":0.95,"resetTime":"2026-10-21T06:00:00Z"}},` +
	`"gemini-disabled":{"displayName":"Gemini Disabled","modelProvider":"MODEL_PROVIDER_GOOGLE","disabled":true,` +
	`"quotaInfo":{"remainingFraction":0.1,"resetTime":"2026-10-21T05:00:00Z"}},` +
	`"claude-sonnet":{"displayName":"Claude Sonnet","modelProvider":"MODEL_PROVIDER_ANTHROPIC",` +
	`"quotaInfo":{"remainingFraction":0.4,"resetTime":"2026-10-21T03:00:00Z"}}}}`

func agyKeychainItem(t *testing.T, email string, expiry time.Time) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"token": map[string]any{
			"access_token":  "fixture-access-secret",
			"refresh_token": "never-redeem",
			"token_type":    "Bearer",
			"expiry":        expiry.Format(time.RFC3339Nano),
		},
		"auth_method":    "consumer",
		"id_token_email": email,
	})
	requireNoError(t, err)
	return agyKeyringPrefix + base64.StdEncoding.EncodeToString(data)
}

func agyTestTarget(consent bool) Target {
	return Target{
		ProfileID:    "profile",
		ProviderID:   agyProviderID,
		ProviderName: "Google Antigravity",
		Route:        ResolvedRoute{KeychainAccess: consent, NativeCommand: "/fixture/bin/agy"},
	}
}

func agyTestCollector(t *testing.T, url string, keychain KeychainReader, platform string) *AgyCollector {
	t.Helper()
	return NewAgyCollector(
		[]CollectorOption{WithCollectorBaseURL(url), WithCollectorClock(fixtureClock(t).Now)},
		WithAgyKeychain(keychain),
		WithAgyPlatform(platform),
	)
}

func TestAgyCollector(t *testing.T) {
	t.Run("Should hide unused resets and order Gemini before third party windows", func(t *testing.T) {
		t.Parallel()
		keychain := &fakeClaudeKeychain{
			data: agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour)),
		}
		server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1internal:loadCodeAssist":
				writeCollectorResponse(t, w, `{}`)
			case "/v1internal:retrieveUserQuotaSummary":
				writeCollectorResponse(t, w, `{"buckets":[
 {"bucketId":"other","remainingFraction":1,"resetTime":"2026-10-21T03:00:00Z"},
 {"bucketId":"3p-weekly","window":"weekly","remainingFraction":0.5,"resetTime":"2026-10-27T00:00:00Z"},
 {"bucketId":"gemini-weekly","window":"weekly","remainingFraction":1,"resetTime":"2026-10-27T00:00:00Z"},
 {"bucketId":"3p-5h","window":"5h","remainingFraction":1,"resetTime":"2026-10-21T03:00:00Z"},
 {"bucketId":"gemini-5h","window":"5h","remainingFraction":0.5,"resetTime":"2026-10-21T03:00:00Z"}]}`)
			case "/v1internal:fetchAvailableModels":
				writeCollectorResponse(
					t,
					w,
					`{"models":{"gemini-test":{"quotaInfo":{"remainingFraction":1,"resetTime":"2026-10-21T03:00:00Z"}}}}`,
				)
			default:
				t.Errorf("unexpected path: %s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		snapshot, err := collectorRun(t, agyTestCollector(t, server.URL, keychain, "darwin"), agyTestTarget(true))
		requireNoError(t, err)
		want := []string{
			"bucket:gemini-5h",
			"bucket:gemini-weekly",
			"model:gemini-test",
			"bucket:3p-5h",
			"bucket:3p-weekly",
			"bucket:other",
		}
		requireEqual(t, len(want), len(snapshot.Windows))
		for index, window := range snapshot.Windows {
			requireEqual(t, want[index], window.ID)
			if *window.UsedPercent == 0 && window.ResetsAt != nil {
				t.Fatalf("unused window has reset: %+v", window)
			}
			if *window.UsedPercent > 0 && window.ResetsAt == nil {
				t.Fatalf("used window lost reset: %+v", window)
			}
		}
	})
	for _, platform := range []string{keychainPlatform, "linux", "windows"} {
		t.Run("Should translate quota from the CLI login on "+platform, func(t *testing.T) {
			t.Parallel()
			item := agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour))
			keychain := &fakeClaudeKeychain{
				read: func(_ context.Context, service, account string, _ bool) ([]byte, error) {
					requireEqual(t, "gemini", service)
					requireEqual(t, "antigravity", account)
					return []byte(item), nil
				},
			}
			server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				requireEqual(t, http.MethodPost, r.Method)
				requireEqual(t, "Bearer fixture-access-secret", r.Header.Get(headerAuthorization))
				requireEqual(t, agyUserAgent, r.Header.Get("User-Agent"))
				switch r.URL.Path {
				case "/v1internal:loadCodeAssist":
					writeCollectorResponse(
						t,
						w,
						`{"currentTier":{"id":"free-tier"},"paidTier":{"name":"Google AI Pro"}}`,
					)
				case "/v1internal:retrieveUserQuotaSummary":
					writeCollectorResponse(t, w, agyQuotaFixture)
				case "/v1internal:fetchAvailableModels":
					writeCollectorResponse(t, w, agyAvailableModelsFixture)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			collector := agyTestCollector(t, server.URL, keychain, platform)
			for _, intent := range []Intent{IntentBackground, IntentExplicit} {
				_, err := collector.Identity(t.Context(), agyTestTarget(false), intent)
				requireEqual(t, ErrorCodeKeychainConsentRequired, AsUsageError(err, agyLabel).Code)
			}
			requireEqual(t, int32(0), keychain.calls.Load())
			snapshot, err := collectorRun(t, collector, agyTestTarget(true))
			requireNoError(t, err)
			requireEqual(t, StatusOK, snapshot.Status)
			requireEqual(t, ConfidencePercentOnly, snapshot.Confidence)
			requireEqual(t, "fixture@example.test", snapshot.Account.Label)
			requireEqual(t, "Google AI Pro", snapshot.Account.Plan)
			requireEqual(t, int32(0), keychain.interactive.Load())
			requireEqual(t, 5, len(snapshot.Windows))
			byID := map[string]Window{}
			for _, window := range snapshot.Windows {
				byID[window.ID] = window
			}
			session := byID["bucket:3p-5h"]
			requireEqual(t, WindowKindSession, session.Kind)
			requireEqual(t, "Claude and GPT models · Session", session.Label)
			requireEqual(t, 60.0, *session.UsedPercent)
			requireEqual(t, int64(18000), *session.DurationSeconds)
			requireEqual(t, time.Date(2026, 10, 21, 3, 0, 0, 0, time.UTC), *session.ResetsAt)
			weekly := byID["bucket:3p-weekly"]
			requireEqual(t, WindowKindWeekly, weekly.Kind)
			requireEqual(t, 25.0, *weekly.UsedPercent)
			burst := byID["bucket:burst"]
			requireEqual(t, WindowKindOther, burst.Kind)
			requireEqual(t, "Burst", burst.Label)
			requireEqual(t, 100.0, *burst.UsedPercent)
			geminiPro := byID["model:gemini-3-1-pro-high"]
			requireEqual(t, WindowKindModel, geminiPro.Kind)
			requireEqual(t, "Gemini 3.1 Pro (High)", geminiPro.Label)
			requireEqual(t, 20.0, *geminiPro.UsedPercent)
			requireEqual(t, time.Date(2026, 10, 21, 5, 0, 0, 0, time.UTC), *geminiPro.ResetsAt)
			geminiFlash := byID["model:gemini-3-flash"]
			requireEqual(t, WindowKindModel, geminiFlash.Kind)
			requireEqual(t, "Gemini 3 Flash", geminiFlash.Label)
			requireEqual(t, 5.0, *geminiFlash.UsedPercent)
			if _, disabled := byID["bucket:3p-off"]; disabled {
				t.Fatal("disabled bucket was published")
			}
			if _, disabled := byID["model:gemini-disabled"]; disabled {
				t.Fatal("disabled Gemini model was published")
			}
			if _, thirdParty := byID["model:claude-sonnet"]; thirdParty {
				t.Fatal("non-Gemini model from fetchAvailableModels duplicated 3P summary")
			}
		})
	}

	t.Run(
		"Should fall back to retrieveUserQuota for Gemini windows when fetchAvailableModels omits them",
		func(t *testing.T) {
			t.Parallel()
			keychain := &fakeClaudeKeychain{
				data: agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour)),
			}
			server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1internal:loadCodeAssist":
					writeCollectorResponse(
						t,
						w,
						`{"cloudaicompanionProject":"proj-agy","paidTier":{"name":"Google AI Pro"}}`,
					)
				case "/v1internal:retrieveUserQuotaSummary":
					request, err := io.ReadAll(r.Body)
					requireNoError(t, err)
					requireEqual(t, `{"project":"proj-agy"}`, string(request))
					writeCollectorResponse(t, w, agyQuotaFixture)
				case "/v1internal:fetchAvailableModels":
					writeCollectorResponse(t, w, `{"models":{}}`)
				case "/v1internal:retrieveUserQuota":
					writeCollectorResponse(
						t,
						w,
						`{"buckets":[{"modelId":"gemini-3-pro","remainingFraction":0.65,"resetTime":"2026-10-21T07:00:00Z"}]}`,
					)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			snapshot, err := collectorRun(t, agyTestCollector(t, server.URL, keychain, "darwin"), agyTestTarget(true))
			requireNoError(t, err)
			requireEqual(t, StatusOK, snapshot.Status)
			requireEqual(t, 4, len(snapshot.Windows))
			byID := map[string]Window{}
			for _, window := range snapshot.Windows {
				byID[window.ID] = window
			}
			gemini := byID["model:gemini-3-pro"]
			requireEqual(t, WindowKindModel, gemini.Kind)
			requireEqual(t, "gemini-3-pro", gemini.Label)
			requireEqual(t, 35.0, *gemini.UsedPercent)
			requireEqual(t, time.Date(2026, 10, 21, 7, 0, 0, 0, time.UTC), *gemini.ResetsAt)
		},
	)

	t.Run(
		"Should preserve valid Gemini windows when a sibling model has a malformed fraction",
		func(t *testing.T) {
			t.Parallel()
			keychain := &fakeClaudeKeychain{
				data: agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour)),
			}
			mixedModels := `{"models":{` +
				`"gemini-valid":{"displayName":"Gemini Valid","modelProvider":"MODEL_PROVIDER_GOOGLE",` +
				`"quotaInfo":{"remainingFraction":0.7,"resetTime":"2026-10-21T05:00:00Z"}},` +
				`"gemini-bad":{"displayName":"Gemini Bad","modelProvider":"MODEL_PROVIDER_GOOGLE",` +
				`"quotaInfo":{"remainingFraction":1.5,"resetTime":"2026-10-21T06:00:00Z"}}}}`
			server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1internal:loadCodeAssist":
					writeCollectorResponse(t, w, `{"cloudaicompanionProject":"proj-agy"}`)
				case "/v1internal:retrieveUserQuotaSummary":
					writeCollectorResponse(t, w, agyQuotaFixture)
				case "/v1internal:fetchAvailableModels":
					writeCollectorResponse(t, w, mixedModels)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			snapshot, err := collectorRun(t, agyTestCollector(t, server.URL, keychain, "darwin"), agyTestTarget(true))
			requireNoError(t, err)
			requireEqual(t, StatusOK, snapshot.Status)
			byID := map[string]Window{}
			for _, window := range snapshot.Windows {
				byID[window.ID] = window
			}
			gemini, ok := byID["model:gemini-valid"]
			if !ok {
				t.Fatalf("missing valid Gemini window in %#v", snapshot.Windows)
			}
			requireEqual(t, 30.0, *gemini.UsedPercent)
			if _, bad := byID["model:gemini-bad"]; bad {
				t.Fatal("malformed Gemini model was published")
			}
		},
	)

	t.Run(
		"Should fall back to retrieveUserQuota when all fetchAvailableModels Gemini fractions are malformed",
		func(t *testing.T) {
			t.Parallel()
			keychain := &fakeClaudeKeychain{
				data: agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour)),
			}
			badModels := `{"models":{"gemini-bad":{"displayName":"Gemini Bad","modelProvider":"MODEL_PROVIDER_GOOGLE",` +
				`"quotaInfo":{"remainingFraction":2.5,"resetTime":"2026-10-21T06:00:00Z"}}}}`
			server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1internal:loadCodeAssist":
					writeCollectorResponse(t, w, `{"cloudaicompanionProject":"proj-agy"}`)
				case "/v1internal:retrieveUserQuotaSummary":
					writeCollectorResponse(t, w, agyQuotaFixture)
				case "/v1internal:fetchAvailableModels":
					writeCollectorResponse(t, w, badModels)
				case "/v1internal:retrieveUserQuota":
					writeCollectorResponse(
						t,
						w,
						`{"buckets":[{"modelId":"gemini-3-pro","remainingFraction":0.6,"resetTime":"2026-10-21T07:00:00Z"}]}`,
					)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			snapshot, err := collectorRun(t, agyTestCollector(t, server.URL, keychain, "darwin"), agyTestTarget(true))
			requireNoError(t, err)
			requireEqual(t, StatusOK, snapshot.Status)
			byID := map[string]Window{}
			for _, window := range snapshot.Windows {
				byID[window.ID] = window
			}
			gemini, ok := byID["model:gemini-3-pro"]
			if !ok {
				t.Fatalf("missing fallback Gemini window in %#v", snapshot.Windows)
			}
			requireEqual(t, 40.0, *gemini.UsedPercent)
		},
	)

	t.Run("Should keep 3P summary windows when Gemini model lookup fails", func(t *testing.T) {
		t.Parallel()
		keychain := &fakeClaudeKeychain{
			data: agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour)),
		}
		server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1internal:loadCodeAssist":
				writeCollectorResponse(t, w, `{"paidTier":{"name":"Google AI Pro"}}`)
			case "/v1internal:retrieveUserQuotaSummary":
				writeCollectorResponse(t, w, agyQuotaFixture)
			case "/v1internal:fetchAvailableModels":
				w.WriteHeader(http.StatusNotFound)
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		snapshot, err := collectorRun(t, agyTestCollector(t, server.URL, keychain, "darwin"), agyTestTarget(true))
		requireNoError(t, err)
		requireEqual(t, StatusOK, snapshot.Status)
		requireEqual(t, 3, len(snapshot.Windows))
	})

	t.Run(
		"Should bound optional Gemini lookup to remaining flight budget so summary still publishes",
		func(t *testing.T) {
			t.Parallel()
			clock := fixtureClock(t)
			keychain := &fakeClaudeKeychain{
				data: agyKeychainItem(t, "fixture@example.test", clock.Now().Add(time.Hour)),
			}
			geminiEntered := make(chan struct{})
			server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1internal:loadCodeAssist":
					writeCollectorResponse(t, w, `{"paidTier":{"name":"Google AI Pro"}}`)
				case "/v1internal:retrieveUserQuotaSummary":
					clock.Advance(15 * time.Second)
					writeCollectorResponse(t, w, agyQuotaFixture)
				case "/v1internal:fetchAvailableModels":
					if _, readErr := io.Copy(io.Discard, r.Body); readErr != nil {
						t.Errorf("read fetchAvailableModels body: %v", readErr)
						return
					}
					close(geminiEntered)
					<-r.Context().Done()
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			collector := NewAgyCollector(
				[]CollectorOption{WithCollectorBaseURL(server.URL), WithCollectorClock(clock.Now)},
				WithAgyKeychain(keychain),
				WithAgyPlatform("darwin"),
			)
			target := agyTestTarget(true)
			cred, err := collector.Identity(t.Context(), target, IntentBackground)
			requireNoError(t, err)

			flightCtx, flightCancel := context.WithCancel(t.Context())
			defer flightCancel()
			flightTimer := clock.AfterFunc(30*time.Second, flightCancel)
			defer flightTimer.Stop()
			budgetCtx := withFlightBudget(flightCtx, clock, 30*time.Second)

			type collectResult struct {
				snapshot Snapshot
				err      error
			}
			collectDone := make(chan collectResult, 1)
			go func() {
				snapshot, collectErr := collector.Collect(budgetCtx, target, IntentBackground, cred)
				collectDone <- collectResult{snapshot: snapshot, err: collectErr}
			}()

			select {
			case <-geminiEntered:
				// Advance past the 7.5s optional budget (half of 15s remaining) while staying below the 30s flight budget.
				clock.Advance(8 * time.Second)
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for optional Gemini request")
			}

			// Collection must finish promptly from the fake-clock optional cancellation,
			// well before the 20s HTTP client timeout could provide an alternate exit.
			var res collectResult
			select {
			case res = <-collectDone:
			case <-time.After(2 * time.Second):
				t.Fatal("Collect waited past the optional fake-clock budget")
			}
			requireNoError(t, res.err)
			if flightCtx.Err() != nil {
				t.Fatalf("flight context canceled before summary could publish: %v", flightCtx.Err())
			}
			requireEqual(t, StatusOK, res.snapshot.Status)
			requireEqual(t, 3, len(res.snapshot.Windows))
		},
	)

	t.Run("Should keep the account when the quota summary is refused", func(t *testing.T) {
		t.Parallel()
		keychain := &fakeClaudeKeychain{
			data: agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour)),
		}
		server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1internal:loadCodeAssist" {
				writeCollectorResponse(t, w, `{"paidTier":{"name":"Google AI Pro"}}`)
				return
			}
			w.WriteHeader(http.StatusForbidden)
		})
		snapshot, err := collectorRun(t, agyTestCollector(t, server.URL, keychain, "darwin"), agyTestTarget(true))
		requireEqual(t, ErrorCodeProviderUnavailable, AsUsageError(err, agyLabel).Code)
		requireEqual(t, StatusError, snapshot.Status)
		requireEqual(t, "Google AI Pro", snapshot.Account.Plan)
		if snapshot.MeasuredAt != nil {
			t.Fatal("refused quota reported a measurement")
		}
	})

	t.Run("Should reject unavailable logins before requesting quota", func(t *testing.T) {
		t.Parallel()
		now := fixtureClock(t).Now()
		cases := []struct {
			name     string
			target   Target
			platform string
			keychain *fakeClaudeKeychain
			want     ErrorCode
			reads    int32
		}{
			{"Should require consent", agyTestTarget(false), "darwin",
				&fakeClaudeKeychain{}, ErrorCodeKeychainConsentRequired, 0},
			{
				"Should refuse an unsupported host",
				agyTestTarget(true),
				"freebsd",
				&fakeClaudeKeychain{},
				ErrorCodeNoCollector,
				0,
			},
			{
				"Should refuse an alias",
				Target{ProviderID: "agy-work", Route: ResolvedRoute{KeychainAccess: true}},
				"darwin",
				&fakeClaudeKeychain{},
				ErrorCodeNoCollector,
				0,
			},
			{"Should refuse a missing CLI even with consent",
				Target{ProviderID: agyProviderID, Route: ResolvedRoute{KeychainAccess: true}}, "darwin",
				&fakeClaudeKeychain{}, ErrorCodeNoCollector, 0},
			{"Should require a login", agyTestTarget(true), "darwin", &fakeClaudeKeychain{err: os.ErrNotExist},
				ErrorCodeAuthMissing, 1},
			{"Should report a denied Keychain read", agyTestTarget(true), "darwin",
				&fakeClaudeKeychain{err: os.ErrPermission}, ErrorCodeKeychainDenied, 1},
			{"Should report a background read timeout", agyTestTarget(true), "darwin",
				&fakeClaudeKeychain{err: NewUsageError(ErrorCodeKeychainReadTimeout, "Claude")},
				ErrorCodeKeychainReadTimeout, 1},
			{"Should report a Keychain reader failure", agyTestTarget(true), "darwin",
				&fakeClaudeKeychain{err: errors.New("security exited")}, ErrorCodeProviderUnavailable, 1},
			{"Should report an expired token", agyTestTarget(true), "darwin",
				&fakeClaudeKeychain{data: agyKeychainItem(t, "fixture@example.test", now.Add(30*time.Second))},
				ErrorCodeAuthExpired, 1},
			{"Should report a corrupt Keychain item", agyTestTarget(true), "darwin",
				&fakeClaudeKeychain{data: agyKeyringPrefix + "%%%"}, ErrorCodeParseError, 1},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				server := fixtureServer(t, func(_ http.ResponseWriter, r *http.Request) {
					t.Errorf("unexpected request %s", r.URL.Path)
				})
				collector := agyTestCollector(t, server.URL, tc.keychain, tc.platform)
				_, err := collector.Collect(t.Context(), tc.target, IntentBackground, CredentialIdentity{})
				usage := AsUsageError(err, agyLabel)
				requireEqual(t, tc.want, usage.Code)
				requireEqual(t, tc.reads, tc.keychain.calls.Load())
			})
		}
	})

	t.Run("Should classify system keyring failures", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, platform, guidance string
			err                      error
			code                     ErrorCode
			status                   Status
		}{
			{"Should report missing D-Bus", "linux", "Check D-Bus and Secret Service",
				errors.New("no session bus"), ErrorCodeProviderUnavailable, StatusError},
			{"Should report a locked keyring", "linux", "Unlock the system keyring",
				os.ErrPermission, ErrorCodeProviderUnavailable, StatusError},
			{"Should report a keyring read timeout", "linux", "System keyring read timed out",
				context.DeadlineExceeded, ErrorCodeKeychainReadTimeout, StatusNeedsConsent},
			{"Should report unavailable Credential Manager", "windows", "Windows Credential Manager",
				errors.New("backend failed"), ErrorCodeProviderUnavailable, StatusError},
			{"Should report a missing login", "windows", "Sign in to the Antigravity CLI",
				keyring.ErrNotFound, ErrorCodeAuthMissing, StatusSignedOut},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				collector := agyTestCollector(t, "http://127.0.0.1:1", &fakeClaudeKeychain{err: tc.err}, tc.platform)
				_, err := collector.Identity(t.Context(), agyTestTarget(true), IntentBackground)
				usage := AsUsageError(err, agyLabel)
				requireEqual(t, tc.code, usage.Code)
				requireEqual(t, tc.status, usage.Status())
				if !strings.Contains(usage.Message, tc.guidance) {
					t.Fatalf("usage message %q does not contain %q", usage.Message, tc.guidance)
				}
			})
		}
	})

	t.Run("Should read the same Secret Service collection as go-keyring", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name    string
			login   bool
			locked  bool
			missing bool
			expired bool
			wantErr error
		}{
			{name: "Should read the login collection when it exists", login: true},
			{name: "Should read the default collection when login is absent"},
			{name: "Should refuse a locked collection", locked: true, wantErr: os.ErrPermission},
			{name: "Should report a missing item in an unlocked collection", missing: true, wantErr: keyring.ErrNotFound},
			{name: "Should pass the deadline to the bus", expired: true, wantErr: context.DeadlineExceeded},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				if tc.expired {
					deadlineCtx, cancel := context.WithDeadline(ctx, time.Time{})
					defer cancel()
					ctx = deadlineCtx
				}
				store := fakeAgySecretService{t: t, login: tc.login, locked: tc.locked, missing: tc.missing}
				data, err := lookupAgySecret(ctx, store, "fixture-service", "fixture-account")
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) || data != nil {
						t.Fatalf("read result = (%v, %v), want (nil, %v)", data, err, tc.wantErr)
					}
					return
				}
				requireNoError(t, err)
				requireEqual(t, "fixture-login", string(data))
			})
		}
	})

	t.Run("Should read the Keychain interactively only for explicit refreshes", func(t *testing.T) {
		t.Parallel()
		var item string
		keychain := &fakeClaudeKeychain{
			read: func(_ context.Context, service, account string, _ bool) ([]byte, error) {
				requireEqual(t, agyKeychainService, service)
				requireEqual(t, agyKeychainAccount, account)
				return []byte(item), nil
			},
		}
		item = agyKeychainItem(t, "fixture@example.test", fixtureClock(t).Now().Add(time.Hour))
		collector := agyTestCollector(t, "http://127.0.0.1:1", keychain, "darwin")
		_, err := collector.Identity(t.Context(), agyTestTarget(true), IntentExplicit)
		requireNoError(t, err)
		requireEqual(t, int32(1), keychain.interactive.Load())
	})

	t.Run("Should keep ownership across CLI token renewals of the same account", func(t *testing.T) {
		t.Parallel()
		expiry := fixtureClock(t).Now().Add(time.Hour)
		first, err := parseAgyCredential(
			[]byte(agyKeychainItem(t, "fixture@example.test", expiry)),
			fixtureClock(t).Now(),
		)
		requireNoError(t, err)
		renewed := first
		renewed.token = "renewed-access-secret"
		requireEqual(t, true, first.identity().Same(renewed.identity()))
		other := renewed
		other.email = "other@example.test"
		requireEqual(t, false, first.identity().Same(other.identity()))
	})

	t.Run("Should read an omitted fraction with a reset time as an exhausted quota", func(t *testing.T) {
		t.Parallel()
		var summary agyQuotaSummary
		requireNoError(t, json.Unmarshal([]byte(`{"groups":[{"displayName":"Claude and GPT models","buckets":[`+
			`{"bucketId":"3p-5h","window":"5h","resetTime":"2026-10-21T03:00:00Z"}]}]}`), &summary))
		windows, err := summary.windows()
		requireNoError(t, err)
		requireEqual(t, 1, len(windows))
		requireEqual(t, 100.0, *windows[0].UsedPercent)
		requireEqual(t, time.Date(2026, 10, 21, 3, 0, 0, 0, time.UTC), *windows[0].ResetsAt)

		var models agyAvailableModelsResponse
		requireNoError(t, json.Unmarshal([]byte(`{"models":{`+
			`"gemini-3-flash":{"displayName":"Gemini 3 Flash","modelProvider":"MODEL_PROVIDER_GOOGLE",`+
			`"quotaInfo":{"resetTime":"2026-10-21T05:00:00Z"}},`+
			`"gemini-unmetered":{"displayName":"Gemini Unmetered","modelProvider":"MODEL_PROVIDER_GOOGLE",`+
			`"quotaInfo":{}}}}`), &models))
		modelWindows, err := models.geminiWindows()
		requireNoError(t, err)
		requireEqual(t, 1, len(modelWindows))
		requireEqual(t, "model:gemini-3-flash", modelWindows[0].ID)
		requireEqual(t, 100.0, *modelWindows[0].UsedPercent)
		requireEqual(t, time.Date(2026, 10, 21, 5, 0, 0, 0, time.UTC), *modelWindows[0].ResetsAt)
	})

	t.Run("Should reject malformed quota buckets", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ name, body string }{
			{"Should reject a missing quota envelope", `{}`},
			{"Should reject a missing quota fraction", `{"buckets":[{"bucketId":"a","window":"5h"}]}`},
			{"Should reject a response containing only disabled buckets", `{"buckets":[{"bucketId":"a","disabled":true}]}`},
			{"Should reject a fraction over one", `{"buckets":[{"bucketId":"a","window":"5h","remainingFraction":1.5}]}`},
			{"Should reject a missing bucket ID", `{"buckets":[{"window":"5h","remainingFraction":0.5}]}`},
			{"Should reject duplicate bucket IDs",
				`{"buckets":[{"bucketId":"a","remainingFraction":0.5},{"bucketId":"A","remainingFraction":0.2}]}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var summary agyQuotaSummary
				requireNoError(t, json.Unmarshal([]byte(tc.body), &summary))
				_, err := summary.windows()
				requireEqual(t, ErrorCodeParseError, AsUsageError(err, agyLabel).Code)
			})
		}
	})
}

const (
	fakeAgyLoginCollection   = dbus.ObjectPath("/org/freedesktop/secrets/collection/login")
	fakeAgyDefaultCollection = dbus.ObjectPath("/org/freedesktop/secrets/aliases/default")
	fakeAgyItem              = dbus.ObjectPath("/org/freedesktop/secrets/collection/test/entry")
	fakeAgySession           = dbus.ObjectPath("/org/freedesktop/secrets/session/test")
)

type fakeAgySecretService struct {
	t                      *testing.T
	login, locked, missing bool
}

func (f fakeAgySecretService) collection() dbus.ObjectPath {
	if f.login {
		return fakeAgyLoginCollection
	}
	return fakeAgyDefaultCollection
}

func (f fakeAgySecretService) Object(destination string, path dbus.ObjectPath) dbus.BusObject {
	requireEqual(f.t, "org.freedesktop.secrets", destination)
	return fakeAgyBusObject{store: f, path: path}
}

func (f fakeAgySecretService) SearchItems(collection dbus.BusObject, search any) ([]dbus.ObjectPath, error) {
	requireEqual(f.t, f.collection(), collection.Path())
	requireEqual(f.t, false, f.locked)
	attributes, ok := search.(map[string]string)
	if !ok {
		f.t.Fatalf("expected Secret Service search attributes, got %T", search)
	}
	requireEqual(f.t, "fixture-service", attributes["service"])
	requireEqual(f.t, "fixture-account", attributes["username"])
	if f.missing {
		return nil, nil
	}
	return []dbus.ObjectPath{fakeAgyItem}, nil
}

func (f fakeAgySecretService) GetSecret(item, session dbus.ObjectPath) (*ss.Secret, error) {
	requireEqual(f.t, fakeAgyItem, item)
	requireEqual(f.t, fakeAgySession, session)
	secret := ss.NewSecret(session, "fixture-login")
	return &secret, nil
}

type fakeAgyBusObject struct {
	dbus.BusObject
	store fakeAgySecretService
	path  dbus.ObjectPath
}

func (o fakeAgyBusObject) Path() dbus.ObjectPath { return o.path }

func (o fakeAgyBusObject) CallWithContext(ctx context.Context, method string, _ dbus.Flags, args ...any) *dbus.Call {
	if err := ctx.Err(); err != nil {
		return &dbus.Call{Err: err}
	}
	switch method {
	case "org.freedesktop.DBus.Properties.Get":
		requireEqual(o.store.t, 2, len(args))
		if args[1] == "Collections" {
			requireEqual(o.store.t, dbus.ObjectPath("/org/freedesktop/secrets"), o.path)
			requireEqual(o.store.t, any("org.freedesktop.Secret.Service"), args[0])
			collections := []dbus.ObjectPath{"/org/freedesktop/secrets/collection/custom"}
			if o.store.login {
				collections = append(collections, fakeAgyLoginCollection)
			}
			return &dbus.Call{Body: []any{dbus.MakeVariant(collections)}}
		}
		requireEqual(o.store.t, any("Locked"), args[1])
		requireEqual(o.store.t, any("org.freedesktop.Secret.Collection"), args[0])
		requireEqual(o.store.t, o.store.collection(), o.path)
		return &dbus.Call{Body: []any{dbus.MakeVariant(o.store.locked)}}
	case "org.freedesktop.Secret.Service.OpenSession":
		requireEqual(o.store.t, false, o.store.locked || o.store.missing)
		requireEqual(o.store.t, 2, len(args))
		requireEqual(o.store.t, dbus.ObjectPath("/org/freedesktop/secrets"), o.path)
		requireEqual(o.store.t, any("plain"), args[0])
		return &dbus.Call{Body: []any{dbus.MakeVariant(""), fakeAgySession}}
	default:
		o.store.t.Fatalf("unexpected Secret Service method %q", method)
		return nil
	}
}
