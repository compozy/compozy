package providerusage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type collectorFixture struct {
	id        string
	responses map[string]string
	windows   int
}

func collectorFixtures() []collectorFixture {
	return []collectorFixture{
		{
			"openrouter",
			map[string]string{
				"/api/v1/key":     `{"data":{"limit":100,"usage":37.5}}`,
				"/api/v1/credits": `{"data":{"total_credits":50,"total_usage":12.5}}`,
			},
			0,
		},
		{"vercel-ai-gateway", map[string]string{"/v1/credits": `{"balance":"84.20","total_used":"15.80"}`}, 0},
		{
			"zai",
			map[string]string{
				"/api/monitor/usage/quota/limit": `{"success":true,"code":200,"data":{"planName":"Pro","limits":[{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":40,"nextResetTime":1792548000000},{"type":"TOKENS_LIMIT","unit":6,"number":1,"percentage":10}]}}`,
			},
			2,
		},
		{
			"moonshot",
			map[string]string{
				"/coding/v1/usages": `{"usages":{"limit_5h":{"used_ratio":0.4},"limit_7d":{"used_ratio":0.1},"limit_month_total":{"used_ratio":1.12,"reset_time":"2026-11-01T00:00:00Z"}}}`,
			},
			3,
		},
		{
			"kimi-cli",
			map[string]string{
				"/coding/v1/usages": `{"usages":{"limit_5h":{"used_ratio":0.4},"limit_7d":{"used_ratio":0.1},"limit_month_total":{"used_ratio":0.7}}}`,
			},
			3,
		},
		{
			"cursor",
			map[string]string{
				"/api/usage-summary": `{"membershipType":"pro","billingCycleEnd":"2026-11-01T00:00:00Z","individualUsage":{"plan":{"totalPercentUsed":62},"onDemand":{"used":810,"limit":2000}}}`,
				"/api/auth/me":       `{"email":"fixture@example.test","sub":"fixture-user"}`,
			},
			1,
		},
		{
			"gemini",
			map[string]string{
				"/v1internal:loadCodeAssist":    `{"cloudaicompanionProject":"fixture-project","paidTier":{"name":"Code Assist"}}`,
				"/v1internal:retrieveUserQuota": `{"buckets":[{"modelId":"pro","remainingFraction":0.25,"resetTime":"2026-10-22T00:00:00Z"},{"modelId":"flash","remainingFraction":0.9,"resetTime":"2026-10-22T00:00:00Z"}]}`,
			},
			2,
		},
	}
}
func collectorTestTarget(t *testing.T, id string, expired bool) Target {
	t.Helper()
	home := t.TempDir()
	now := fixtureClock(t).Now()
	expiry := now.Add(time.Hour)
	if expired {
		expiry = now.Add(-time.Hour)
	}
	claims, err := json.Marshal(
		map[string]any{"sub": "fixture-user", "email": "fixture@example.test", "exp": expiry.Unix()},
	)
	requireNoError(t, err)
	token := "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(claims) + ".fixture"
	target := Target{
		ProviderID:   id,
		ProviderName: id,
		Route: ResolvedRoute{
			Env:          []string{"HOME=" + home},
			BoundSecrets: map[string]string{"api_key": "fixture-bound-secret"},
		},
	}
	var path string
	var payload any
	switch id {
	case "cursor":
		path = filepath.Join(home, ".config", "cursor", "auth.json")
		payload = map[string]any{"accessToken": token}
	case "gemini":
		path = filepath.Join(home, ".gemini", "oauth_creds.json")
		payload = map[string]any{
			"access_token":  "fixture-access-secret",
			"id_token":      token,
			"refresh_token": "never-redeem",
			"expiry_date":   expiry.UnixMilli(),
		}
	case "kimi-cli":
		path = filepath.Join(home, ".kimi-code", "credentials", "kimi-code.json")
		payload = map[string]any{"access_token": token, "refresh_token": "never-redeem", "expires_at": expiry.Unix()}
	default:
		return target
	}
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	data, err := json.Marshal(payload)
	requireNoError(t, err)
	requireNoError(t, os.WriteFile(path, data, 0o600))
	return target
}
func collectorTestRegistry(t *testing.T, url string) Registry {
	t.Helper()
	bases := map[string]string{}
	for _, id := range []string{"codex", "claude", "openrouter", "vercel-ai-gateway", "zai", "moonshot", "kimi-cli", "cursor", "gemini"} {
		bases[id] = url
	}
	return DefaultRegistry(RegistryOptions{BaseURLs: bases, Now: fixtureClock(t).Now})
}
func collectorRun(t *testing.T, c Collector, target Target) (Snapshot, error) {
	t.Helper()
	cred, err := c.Identity(t.Context(), target, IntentBackground)
	if err != nil {
		return Snapshot{}, err
	}
	return c.Collect(t.Context(), target, IntentBackground, cred)
}
func writeCollectorResponse(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	_, err := w.Write([]byte(body))
	requireNoError(t, err)
}
func TestCollectors(t *testing.T) {
	t.Run("Should register every supported provider without probing credentials", func(t *testing.T) {
		t.Parallel()
		registry := DefaultRegistry(RegistryOptions{})
		ids := []string{
			"codex",
			"claude",
			"openrouter",
			"vercel-ai-gateway",
			"zai",
			"moonshot",
			"kimi-cli",
			"cursor",
			"gemini",
			"agy",
			openCodeID,
		}
		requireEqual(t, len(ids), len(registry))
		for _, id := range ids {
			collector := registry[id]
			if collector == nil {
				t.Fatalf("missing collector %s", id)
			}
			requireEqual(t, id, collector.ProviderID())
		}
	})

	t.Run("Should map all OpenCode Go windows with their reset timestamps", func(t *testing.T) {
		t.Parallel()
		collector := newOpenCodeCollector(fixtureClock(t).Now)
		collector.query = func(context.Context, Target) ([]byte, error) {
			return []byte(openCodeLimitsFixture), nil
		}
		snapshot, err := collectorRun(t, collector, openCodeTestTarget(t, true))
		requireNoError(t, err)
		requireEqual(t, "Test workspace", snapshot.Account.Label)
		requireEqual(t, ConfidencePercentOnly, snapshot.Confidence)
		requireEqual(t, 3, len(snapshot.Windows))
		for index, want := range []struct {
			id      string
			kind    WindowKind
			percent float64
			reset   int64
		}{
			{"rolling", WindowKindSession, 0, 1795906800123},
			{"weekly", WindowKindWeekly, 100, 1795993200222},
			{"monthly", WindowKindMonthly, 25, 1796083200333},
		} {
			window := snapshot.Windows[index]
			requireEqual(t, want.id, window.ID)
			requireEqual(t, want.kind, window.Kind)
			requireEqual(t, want.percent, *window.UsedPercent)
			requireEqual(t, want.reset, window.ResetsAt.UnixMilli())
		}
	})

	for _, fixture := range collectorFixtures() {
		t.Run("Should translate "+fixture.id+" usage from its resolved credential", func(t *testing.T) {
			t.Parallel()
			target := collectorTestTarget(t, fixture.id, false)
			server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				body, ok := fixture.responses[r.URL.Path]
				if !ok {
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
					return
				}
				if fixture.id == "cursor" {
					if !strings.HasPrefix(r.Header.Get("Cookie"), "WorkosCursorSessionToken=fixture-user%3A%3A") {
						t.Error("missing derived CLI session")
					}
				} else if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
					t.Error("missing bearer")
				}
				if fixture.id == "kimi-cli" {
					requireEqual(t, "kimi_code_cli", r.Header.Get("X-Msh-Platform"))
				}
				if fixture.id == "gemini" {
					requireEqual(t, http.MethodPost, r.Method)
					if r.URL.Path == "/v1internal:retrieveUserQuota" {
						var body struct {
							Project string `json:"project"`
						}
						requireNoError(t, json.NewDecoder(r.Body).Decode(&body))
						requireEqual(t, "fixture-project", body.Project)
					}
				}
				writeCollectorResponse(t, w, body)
			})
			snapshot, err := collectorRun(t, collectorTestRegistry(t, server.URL)[fixture.id], target)
			requireNoError(t, err)
			requireEqual(t, StatusOK, snapshot.Status)
			requireEqual(t, fixture.windows, len(snapshot.Windows))
			requireEqual(t, fixtureClock(t).Now(), *snapshot.MeasuredAt)
			switch fixture.id {
			case "openrouter":
				requireEqual(t, "37.50", snapshot.Balances[0].Remaining.Value)
				requireEqual(t, "37.5", snapshot.SpendCaps[0].Used.Value)
				requireEqual(t, "100", snapshot.SpendCaps[0].Limit.Value)
			case "vercel-ai-gateway":
				requireEqual(t, "84.20", snapshot.Balances[0].Remaining.Value)
				requireEqual(t, "15.80", snapshot.SpendCaps[0].Used.Value)
				requireEqual(t, (*Amount)(nil), snapshot.SpendCaps[0].Limit)
			case "zai":
				requireEqual(t, 40.0, *snapshot.Windows[0].UsedPercent)
				requireEqual(t, "weekly", snapshot.Windows[1].ID)
			case "moonshot", "kimi-cli":
				requireEqual(t, "Kimi Coding", snapshot.ProviderName)
				requireEqual(t, (*Amount)(nil), snapshot.Windows[0].Used)
				requireEqual(t, (*int64)(nil), snapshot.Windows[2].DurationSeconds)
			case "cursor":
				requireEqual(t, 62.0, *snapshot.Windows[0].UsedPercent)
				requireEqual(t, "8.10", snapshot.SpendCaps[0].Used.Value)
				requireEqual(t, "20.00", snapshot.SpendCaps[0].Limit.Value)
				requireEqual(t, "2026-11-01T00:00:00Z", snapshot.Windows[0].ResetsAt.Format(time.RFC3339))
			case "gemini":
				requireEqual(t, "model:flash", snapshot.Windows[0].ID)
				if math.Abs(*snapshot.Windows[0].UsedPercent-10) > 1e-9 {
					t.Fatal("wrong fraction conversion")
				}
				requireEqual(t, 75.0, *snapshot.Windows[1].UsedPercent)
				requireEqual(t, (*int64)(nil), snapshot.Windows[0].DurationSeconds)
			}
		})
	}
	for _, fixture := range collectorFixtures() {
		for _, failure := range []struct {
			name   string
			status int
			body   string
			code   ErrorCode
		}{
			{"unauthorized", 401, `fixture-private-body`, ErrorCodeAuthMissing},
			{"rate limited", 429, `fixture-private-body`, ErrorCodeProviderRateLimited},
			{"unavailable", 503, `fixture-private-body`, ErrorCodeProviderUnavailable},
			{"malformed", 200, `{`, ErrorCodeParseError},
			{"unknown shape", 200, `{"unexpected":true}`, ErrorCodeParseError},
			{"oversized", 200, strings.Repeat("x", MaxResponseBytes+1), ErrorCodeParseError},
		} {
			t.Run("Should classify "+fixture.id+" "+failure.name, func(t *testing.T) {
				t.Parallel()
				server := fixtureServer(t, func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Retry-After", "120")
					w.WriteHeader(failure.status)
					writeCollectorResponse(t, w, failure.body)
				})
				_, err := collectorRun(
					t,
					collectorTestRegistry(t, server.URL)[fixture.id],
					collectorTestTarget(t, fixture.id, false),
				)
				if err == nil {
					t.Fatal("expected typed error")
				}
				usage := AsUsageError(err, fixture.id)
				requireEqual(t, failure.code, usage.Code)
				if failure.status == 401 {
					requireEqual(t, StatusSignedOut, usage.Status())
				}
				if failure.status == 429 {
					requireEqual(t, fixtureClock(t).Now().Add(2*time.Minute), *usage.RetryAfter)
				}
				if strings.Contains(usage.Message, "fixture-") {
					t.Fatal("private response leaked")
				}
			})
		}
	}
}
func TestCollectorCredentials(t *testing.T) {
	for _, id := range []string{"cursor", "gemini", "kimi-cli"} {
		t.Run("Should reject expired "+id+" credentials without writing or requesting", func(t *testing.T) {
			t.Parallel()
			target := collectorTestTarget(t, id, true)
			before := map[string]string{}
			mtimes := map[string]time.Time{}
			home := routeEnv(target, "HOME")
			requireNoError(t, filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				info, err := entry.Info()
				if err != nil {
					return err
				}
				before[path] = string(data)
				mtimes[path] = info.ModTime()
				return nil
			}))
			server := fixtureServer(
				t,
				func(w http.ResponseWriter, _ *http.Request) { t.Error("expired credential sent"); w.WriteHeader(500) },
			)
			_, err := collectorRun(t, collectorTestRegistry(t, server.URL)[id], target)
			requireEqual(t, ErrorCodeAuthExpired, AsUsageError(err, id).Code)
			for path, content := range before {
				data, err := os.ReadFile(path)
				requireNoError(t, err)
				requireEqual(t, content, string(data))
				info, err := os.Stat(path)
				requireNoError(t, err)
				requireEqual(t, mtimes[path], info.ModTime())
			}
		})
	}
	t.Run("Should fence a replaced bound key before sending it", func(t *testing.T) {
		t.Parallel()
		target := collectorTestTarget(t, "openrouter", false)
		c := NewOpenRouterCollector()
		a, err := c.Identity(t.Context(), target, IntentBackground)
		requireNoError(t, err)
		target.Route.BoundSecrets["api_key"] = "replacement"
		b, err := c.Identity(t.Context(), target, IntentBackground)
		requireNoError(t, err)
		requireEqual(t, false, a.Same(b))
		_, err = c.Collect(t.Context(), target, IntentBackground, a)
		requireEqual(t, ErrorCodeAuthMissing, AsUsageError(err, "OpenRouter").Code)
	})
	t.Run("Should never fall back to credential environment variables", func(t *testing.T) {
		t.Parallel()
		for _, id := range []string{"openrouter", "vercel-ai-gateway", "zai", "moonshot"} {
			target := Target{ProviderID: id, Route: ResolvedRoute{Env: []string{"OPENROUTER_API_KEY=ambient"}}}
			_, err := collectorTestRegistry(t, "")[id].Identity(t.Context(), target, IntentBackground)
			requireEqual(t, ErrorCodeAuthMissing, AsUsageError(err, id).Code)
		}
	})
}
func TestCollectorBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, limits string
		signedIn     bool
		code         ErrorCode
	}{
		{"Should report OpenCode sign-out", "", false, ErrorCodeAuthMissing},
		{"Should report an OpenCode workspace without a Go plan",
			`{"data":{"workspace":{"id":"ws-test"}}}`, true, ErrorCodeNoPlan},
		{"Should report a signed-out OpenCode usage response", `{"data":null}`, true, ErrorCodeAuthMissing},
		{"Should reject incomplete OpenCode Go windows",
			`{"data":{"workspace":{"id":"ws-test"},"go":{}}}`, true, ErrorCodeParseError},
		{"Should reject a changed OpenCode usage envelope", `{}`, true, ErrorCodeParseError},
		{"Should reject an OpenCode response for a different workspace",
			`{"data":{"workspace":{"id":"ws-other"}}}`, true, ErrorCodeAuthMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			collector := newOpenCodeCollector(fixtureClock(t).Now)
			collector.query = func(context.Context, Target) ([]byte, error) {
				return []byte(tc.limits), nil
			}
			snapshot, err := collectorRun(t, collector, openCodeTestTarget(t, tc.signedIn))
			requireEqual(t, tc.code, AsUsageError(err, openCodeID).Code)
			requireEqual(t, 0, len(snapshot.Windows))
		})
	}

	t.Run("Should report OpenCode unavailable when the binary is missing", func(t *testing.T) {
		t.Parallel()
		target := openCodeTestTarget(t, false)
		target.Route.NativeCommand = ""
		collector := newOpenCodeCollector(fixtureClock(t).Now)
		_, err := collectorRun(t, collector, target)
		requireEqual(t, ErrorCodeProviderUnavailable, AsUsageError(err, openCodeID).Code)
	})

	t.Run("Should report OpenCode sign-out without creating a missing database", func(t *testing.T) {
		t.Parallel()
		target := openCodeTestTarget(t, false)
		target.Route.Env = []string{openCodeDataHome + "=" + t.TempDir()}
		collector := newOpenCodeCollector(fixtureClock(t).Now)
		_, err := collectorRun(t, collector, target)
		requireEqual(t, ErrorCodeAuthMissing, AsUsageError(err, openCodeID).Code)
		if _, err := os.Stat(openCodeDatabase(target)); !os.IsNotExist(err) {
			t.Fatalf("expected an absent OpenCode database, got %v", err)
		}
	})

	for _, tc := range []struct {
		name, automationState string
	}{
		{"Should skip OpenCode standalone collection with an active automation",
			`INSERT INTO automation VALUES ('active', NULL)`},
		{"Should skip OpenCode standalone collection with a pending automation prompt",
			`INSERT INTO automation VALUES ('done', 'queued'); INSERT INTO session_inbox VALUES ('queued')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			target := openCodeTestTarget(t, true, tc.automationState)
			collector := newOpenCodeCollector(fixtureClock(t).Now)
			collector.query = func(context.Context, Target) ([]byte, error) {
				t.Fatal("collection must leave OpenCode automation state unchanged")
				return nil, nil
			}
			_, err := collectorRun(t, collector, target)
			requireEqual(t, ErrorCodeProviderUnavailable, AsUsageError(err, openCodeID).Code)
		})
	}

	for _, tc := range []struct {
		name, command string
		code          ErrorCode
	}{
		{"Should report an OpenCode CLI failure", "exit 4", ErrorCodeProviderUnavailable},
		{"Should reject oversized OpenCode CLI output", "printf '%1048577s' ''", ErrorCodeParseError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			target := openCodeTestTarget(t, true)
			writeOpenCodeCommand(t, target, tc.command)
			_, err := collectorRun(t, newOpenCodeCollector(fixtureClock(t).Now), target)
			requireEqual(t, tc.code, AsUsageError(err, openCodeID).Code)
		})
	}
	for _, tc := range []struct {
		name, id, path, body string
		code                 ErrorCode
		check                func(*testing.T, Snapshot)
	}{
		{"unknown Cursor total from partial percentages", "cursor", "/api/usage-summary", `{"individualUsage":{"plan":{"autoPercentUsed":100,"apiPercentUsed":0}}}`, "", func(t *testing.T, s Snapshot) {
			t.Helper()
			requireEqual(t, (*float64)(nil), s.Windows[0].UsedPercent)
		}},
		{"no z.ai plan", "zai", "/api/monitor/usage/quota/limit", `{"success":true,"code":200,"data":{}}`, ErrorCodeNoPlan, nil},
		{"uncapped Cursor spend", "cursor", "/api/usage-summary", `{"individualUsage":{"onDemand":{"used":0}}}`, "", func(t *testing.T, s Snapshot) {
			t.Helper()
			requireEqual(t, (*Amount)(nil), s.SpendCaps[0].Limit)
			requireEqual(t, "0.00", s.SpendCaps[0].Used.Value)
		}},
		{"uncapped OpenRouter spend", "openrouter", "/api/v1/key", `{"data":{"limit":null,"usage":0}}`, "", func(t *testing.T, s Snapshot) {
			t.Helper()
			requireEqual(t, (*Amount)(nil), s.SpendCaps[0].Limit)
			requireEqual(t, (*float64)(nil), s.SpendCaps[0].UsedPercent)
		}},
		{"negative Vercel balance", "vercel-ai-gateway", "/v1/credits", `{"balance":"-0.123456789012345678","total_used":"10.20"}`, "", func(t *testing.T, s Snapshot) {
			t.Helper()
			requireEqual(t, "-0.123456789012345678", s.Balances[0].Remaining.Value)
		}},
		{"legacy Kimi counts", "moonshot", "/coding/v1/usages", `{"usage":{"limit":"100","used":"25"},"limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{"limit":"20","used":"5"}}]}`, "", func(t *testing.T, s Snapshot) {
			t.Helper()
			requireEqual(t, 2, len(s.Windows))
			requireEqual(t, "requests", s.Windows[0].Used.Unit)
			requireEqual(t, 25.0, *s.Windows[0].UsedPercent)
		}},
	} {
		t.Run("Should preserve "+tc.name, func(t *testing.T) {
			t.Parallel()
			server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				body := tc.body
				if r.URL.Path != tc.path {
					switch r.URL.Path {
					case "/api/auth/me":
						body = `{"sub":"fixture-user"}`
					case "/api/v1/credits":
						body = `{"data":{"total_credits":0,"total_usage":0}}`
					default:
						t.Errorf("unexpected %s", r.URL.Path)
					}
				}
				writeCollectorResponse(t, w, body)
			})
			snapshot, err := collectorRun(
				t,
				collectorTestRegistry(t, server.URL)[tc.id],
				collectorTestTarget(t, tc.id, false),
			)
			if tc.code != "" {
				requireEqual(t, tc.code, AsUsageError(err, tc.id).Code)
				requireEqual(t, string(ActionConfigure), AsUsageError(err, tc.id).Action)
				return
			}
			requireNoError(t, err)
			tc.check(t, snapshot)
		})
	}
	t.Run("Should retain Gemini plan when quota is unavailable", func(t *testing.T) {
		t.Parallel()
		server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "loadCodeAssist") {
				writeCollectorResponse(t, w, `{"paidTier":{"name":"Code Assist"}}`)
				return
			}
			w.WriteHeader(http.StatusForbidden)
		})
		snapshot, err := collectorRun(
			t,
			collectorTestRegistry(t, server.URL)["gemini"],
			collectorTestTarget(t, "gemini", false),
		)
		requireEqual(t, ErrorCodeProviderUnavailable, AsUsageError(err, "Gemini").Code)
		requireEqual(t, StatusError, snapshot.Status)
		requireEqual(t, "Code Assist", snapshot.Account.Plan)
	})
	t.Run("Should subtract decimal balances without float rounding", func(t *testing.T) {
		t.Parallel()
		requireEqual(t, "0.10", string(collectorSubtract("0.30", "0.20", 2)))
		requireEqual(t, "1.2345", collectorCents("123.45").Value)
		requireEqual(
			t,
			"[redacted credential identity]",
			fmt.Sprint(NewCredentialIdentity(SourceKindAPIKeyHTTP, []byte("secret"), "")),
		)
	})
}

const openCodeLimitsFixture = `{"data":{"workspace":{"id":"ws-test","name":"Test workspace"},"go":{` +
	`"rolling":{"percent":0,"limited":false,"resetsAt":1795906800123},` +
	`"weekly":{"percent":100,"limited":true,"resetsAt":1795993200222},` +
	`"monthly":{"percent":25,"limited":false,"resetsAt":1796083200333}}}}`

func openCodeTestTarget(t *testing.T, signedIn bool, fixtureStatements ...string) Target {
	t.Helper()
	home := t.TempDir()
	target := Target{
		ProfileID:    "personal",
		ProviderID:   openCodeID,
		ProviderName: openCodeLabel,
		Route: ResolvedRoute{
			NativeCommand: filepath.Join(t.TempDir(), "opencode"),
			Env:           []string{openCodeDataHome + "=" + home},
		},
	}
	path := openCodeDatabase(target)
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	db, err := sql.Open("sqlite", path)
	requireNoError(t, err)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	_, err = db.ExecContext(t.Context(), `CREATE TABLE credential (
		id TEXT PRIMARY KEY, integration_id TEXT, active INTEGER, time_created INTEGER, value TEXT);
		CREATE TABLE automation (status TEXT, last_message_id TEXT);
		CREATE TABLE session_inbox (id TEXT PRIMARY KEY)`)
	requireNoError(t, err)
	if signedIn {
		_, err := db.ExecContext(t.Context(), `INSERT INTO credential VALUES
			('other', 'opencode', 0, 2, '{"metadata":{"orgID":"ws-other"}}'),
			('active', 'opencode', 1, 1, '{"metadata":{"orgID":"ws-test"}}')`)
		requireNoError(t, err)
	}
	for _, statement := range fixtureStatements {
		_, err := db.ExecContext(t.Context(), statement)
		requireNoError(t, err)
	}
	return target
}

func writeOpenCodeCommand(t *testing.T, target Target, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixture requires a POSIX shell")
	}
	script := `#!/bin/sh
[ "$PWD" -ef "${OPENCODE_DB%/*}" ] || exit 2
[ "$*" = 'api --standalone get /api/experimental/usage/limits' ] || exit 3
[ "$OPENCODE_CONFIG_CONTENT" = '{"automations":false}' ] || exit 5
[ "$OPENCODE_CONFIG_PROJECT_DISABLE" = '1' ] || exit 6
` + body + "\n"
	requireNoError(t, os.WriteFile(target.Route.NativeCommand, []byte(script), 0o700))
}

func TestAccountSelector(t *testing.T) {
	t.Parallel()
	registry := DefaultRegistry(RegistryOptions{})
	cases := []struct {
		name, collector, key, path string
		env                        []string
	}{
		{
			"Should select Claude's own config dir UT-008", "claude", "CLAUDE_CONFIG_DIR", "/b/.credentials.json",
			[]string{"HOME=/h", "CLAUDE_CONFIG_DIR=/b"},
		},
		{
			"Should require CLAUDE_CONFIG_DIR over the HOME default UT-008", "claude", "CLAUDE_CONFIG_DIR",
			"/h/.claude/.credentials.json", []string{"HOME=/h"},
		},
		{
			"Should prefer a present secure-storage dir for Claude UT-008", "claude",
			"CLAUDE_SECURESTORAGE_CONFIG_DIR", "/c/.credentials.json",
			[]string{"HOME=/h", "CLAUDE_CONFIG_DIR=/b", "CLAUDE_SECURESTORAGE_CONFIG_DIR=/c"},
		},
		{
			"Should select Codex's own home UT-008", "codex", "CODEX_HOME", "/b/auth.json",
			[]string{"HOME=/h", "CODEX_HOME=/b"},
		},
		{
			"Should require CODEX_HOME over the HOME default UT-008", "codex", "CODEX_HOME", "/h/.codex/auth.json",
			[]string{"HOME=/h"},
		},
		{
			"Should select Cursor's XDG config home UT-008", "cursor", "XDG_CONFIG_HOME", "/x/cursor/auth.json",
			[]string{"HOME=/h", "XDG_CONFIG_HOME=/x"},
		},
		{
			"Should fall back to HOME for an empty Cursor XDG config home UT-008", "cursor", "HOME",
			"/h/.config/cursor/auth.json", []string{"HOME=/h", "XDG_CONFIG_HOME="},
		},
		{
			"Should select Gemini's HOME UT-008", "gemini", "HOME", "/h/.gemini/oauth_creds.json",
			[]string{"HOME=/h"},
		},
		{
			"Should select Gemini's USERPROFILE when HOME is empty UT-008", "gemini", "USERPROFILE",
			"/u/.gemini/oauth_creds.json", []string{"HOME=", "USERPROFILE=/u"},
		},
		{
			"Should select Kimi's own code home UT-008", "kimi-cli", "KIMI_CODE_HOME",
			"/k/credentials/kimi-code.json", []string{"HOME=/h", "KIMI_CODE_HOME=/k"},
		},
		{
			"Should require KIMI_CODE_HOME over the HOME default UT-008", "kimi-cli", "KIMI_CODE_HOME",
			"/h/.kimi-code/credentials/kimi-code.json", []string{"HOME=/h"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			selector, ok := registry[tc.collector].(AccountSelector)
			requireEqual(t, true, ok)
			requireEqual(t, tc.key, selector.SelectorKey(tc.env))
			target := Target{ProviderID: tc.collector + "-alias", CollectorID: tc.collector}
			target.Route.Env = tc.env
			requireEqual(t, tc.path, credentialEvidencePaths(target)[0])
		})
	}
	t.Run("Should expose no account selector for bound-secret Moonshot", func(t *testing.T) {
		t.Parallel()
		moonshot, _ := registry["moonshot"].(AccountSelector)
		if moonshot != nil && moonshot.SelectorKey([]string{"KIMI_CODE_HOME=/k"}) != "" {
			t.Fatal("bound-secret Moonshot must not expose an account selector")
		}
	})
}

func TestCollectorIsolation(t *testing.T) {
	for _, id := range []string{"cursor", "gemini", "kimi-cli"} {
		t.Run("Should reject absent and malformed "+id+" stores without ambient fallback", func(t *testing.T) {
			t.Parallel()
			collector := collectorTestRegistry(t, "http://unused.invalid")[id]
			for _, target := range []Target{{ProviderID: id}, {ProviderID: id, Route: ResolvedRoute{Env: []string{"HOME=relative"}}}, {ProviderID: id, Route: ResolvedRoute{Env: []string{"HOME=" + t.TempDir()}}}} {
				_, err := collector.Identity(t.Context(), target, IntentExplicit)
				requireEqual(t, ErrorCodeAuthMissing, AsUsageError(err, id).Code)
			}
			target := collectorTestTarget(t, id, false)
			requireNoError(
				t,
				filepath.WalkDir(routeEnv(target, "HOME"), func(path string, entry os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if !entry.IsDir() {
						return os.WriteFile(path, []byte(`{`), 0o600)
					}
					return nil
				}),
			)
			_, err := collector.Identity(t.Context(), target, IntentExplicit)
			requireEqual(t, ErrorCodeParseError, AsUsageError(err, id).Code)
		})
	}
	t.Run("Should use the explicit Cursor config home and reject a changed account", func(t *testing.T) {
		t.Parallel()
		target := collectorTestTarget(t, "cursor", false)
		home := routeEnv(target, "HOME")
		target.Route.Env = []string{"HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + filepath.Join(home, ".config")}
		collector := NewCursorCollector(WithCollectorClock(fixtureClock(t).Now))
		cred, err := collector.Identity(t.Context(), target, IntentExplicit)
		requireNoError(t, err)
		foreign := NewCredentialIdentity(SourceKindOAuthHTTP, []byte("other"), "different-account")
		requireEqual(t, false, cred.Same(foreign))
		_, err = collector.Collect(t.Context(), target, IntentExplicit, foreign)
		requireEqual(t, ErrorCodeAuthMissing, AsUsageError(err, "Cursor").Code)
	})
	t.Run("Should prefer z.ai counts and omit implausible five hour reset", func(t *testing.T) {
		t.Parallel()
		now := fixtureClock(t).Now()
		body := fmt.Sprintf(
			`{"success":true,"code":200,"data":{"limits":[{"type":"CREDIT_LIMIT","unit":3,"number":5,"percentage":5,"usage":100,"currentValue":120,"remaining":10,"nextResetTime":%d}]}}`,
			now.Add(6*time.Hour).UnixMilli(),
		)
		server := fixtureServer(t, func(w http.ResponseWriter, _ *http.Request) { writeCollectorResponse(t, w, body) })
		snapshot, err := collectorRun(
			t,
			collectorTestRegistry(t, server.URL)["zai"],
			collectorTestTarget(t, "zai", false),
		)
		requireNoError(t, err)
		requireEqual(t, 120.0, *snapshot.Windows[0].UsedPercent)
		requireEqual(t, (*time.Time)(nil), snapshot.Windows[0].ResetsAt)
	})
	t.Run("Should reconcile Kimi counts only within the same reset window", func(t *testing.T) {
		t.Parallel()
		body := `{"usages":{"limit_7d":{"used_ratio":0.2,"reset_time":"2026-10-28T00:00:00Z"}},"usage":{"limit":"100","remaining":"70","resetTime":"2026-10-28T00:00:01Z"}}`
		server := fixtureServer(t, func(w http.ResponseWriter, _ *http.Request) { writeCollectorResponse(t, w, body) })
		snapshot, err := collectorRun(
			t,
			collectorTestRegistry(t, server.URL)["moonshot"],
			collectorTestTarget(t, "moonshot", false),
		)
		requireNoError(t, err)
		requireEqual(t, 1, len(snapshot.Windows))
		requireEqual(t, 30.0, *snapshot.Windows[0].UsedPercent)
	})
	t.Run("Should choose the tightest Gemini bucket without inventing a duration", func(t *testing.T) {
		t.Parallel()
		server := fixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "loadCodeAssist") {
				writeCollectorResponse(
					t,
					w,
					`{"currentTier":{"id":"standard-tier"},"cloudaicompanionProject":{"id":"project"}}`,
				)
				return
			}
			writeCollectorResponse(
				t,
				w,
				`{"buckets":[{"modelId":"gemini-pro","remainingFraction":0.9},{"modelId":"gemini-pro","remainingFraction":0.2}]}`,
			)
		})
		snapshot, err := collectorRun(
			t,
			collectorTestRegistry(t, server.URL)["gemini"],
			collectorTestTarget(t, "gemini", false),
		)
		requireNoError(t, err)
		requireEqual(t, 1, len(snapshot.Windows))
		requireEqual(t, 80.0, *snapshot.Windows[0].UsedPercent)
		requireEqual(t, "standard-tier", snapshot.Account.Plan)
	})
}

type fakeProxySource struct {
	mu            sync.Mutex
	status        ProxyStatus
	pools         map[string]ProxyPool
	routed        map[string]bool
	accounts      map[string][]ProxyAccount
	readUsage     func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error)
	readAgyModels func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error)
}

func (f *fakeProxySource) Status() ProxyStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeProxySource) Pool(providerID, _ string) (ProxyPool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pools[providerID], f.routed[providerID]
}

func (f *fakeProxySource) Accounts(providerID string) []ProxyAccount {
	f.mu.Lock()
	defer f.mu.Unlock()
	src := f.accounts[providerID]
	out := make([]ProxyAccount, len(src))
	copy(out, src)
	return out
}

func (f *fakeProxySource) ReadUsage(ctx context.Context, account ProxyAccount) (ProxyUpstreamResponse, error) {
	f.mu.Lock()
	fn := f.readUsage
	f.mu.Unlock()
	if fn == nil {
		return ProxyUpstreamResponse{StatusCode: http.StatusNotFound}, nil
	}
	return fn(ctx, account)
}

func (f *fakeProxySource) ReadAgyModels(ctx context.Context, account ProxyAccount) (ProxyUpstreamResponse, error) {
	f.mu.Lock()
	fn := f.readAgyModels
	f.mu.Unlock()
	if fn == nil {
		return ProxyUpstreamResponse{}, nil
	}
	return fn(ctx, account)
}

// UT-015: proxy collection reuses the family decoders with exact parity and exposes recovery checks.
func TestProxyCollectorDecoderParity(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 20, 20, 0, 0, 0, time.UTC)

	t.Run("Should match Claude direct decoder including scoped limits and spend cap", func(t *testing.T) {
		t.Parallel()
		body := []byte(`{
			"five_hour":{"utilization":42.5,"resets_at":"2026-10-20T22:00:00Z"},
			"seven_day":{"utilization":71,"resets_at":"2026-10-25T00:00:00Z"},
			"seven_day_opus":{"utilization":15,"resets_at":"2026-10-25T00:00:00Z"},
			"seven_day_sonnet":{"utilization":30,"resets_at":"2026-10-25T00:00:00Z"},
			"seven_day_routines":{"utilization":10,"resets_at":"2026-10-21T00:00:00Z"},
			"limits":[{"kind":"weekly_scoped","group":"weekly","percent":55,"resets_at":"2026-10-25T00:00:00Z","scope":{"model":{"id":"claude-haiku","display_name":"Haiku"}}}],
			"extra_usage":{"is_enabled":true,"monthly_limit":5000,"used_credits":1234,"utilization":24.68,"currency":"USD"}
		}`)
		want, err := decodeClaudeUsage(body)
		requireNoError(t, err)

		src := &fakeProxySource{
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pools:  map[string]ProxyPool{"claude": {State: PoolStateOpen, Total: 1, Available: 1}},
			routed: map[string]bool{"claude": true},
			accounts: map[string][]ProxyAccount{
				"claude": {
					{
						ID:     "acc-1",
						Family: "claude",
						Label:  "pedro@example.test",
						Plan:   "max_20x",
						State:  PoolAccountAvailable,
					},
				},
			},
			readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
				return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: body}, nil
			},
		}
		collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
		target := Target{ProviderID: "claude", CollectorID: ProviderProxyCollectorID, ProviderName: "Claude Code"}
		cred, err := collector.Identity(t.Context(), target, IntentExplicit)
		requireNoError(t, err)
		got, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
		requireNoError(t, err)

		requireEqual(t, 1, len(got.Accounts))
		requireEqual(t, len(want.Windows), len(got.Accounts[0].Windows))
		for i := range want.Windows {
			requireEqual(t, want.Windows[i].ID, got.Accounts[0].Windows[i].ID)
			requireEqual(t, want.Windows[i].Label, got.Accounts[0].Windows[i].Label)
			requireEqual(t, *want.Windows[i].UsedPercent, *got.Accounts[0].Windows[i].UsedPercent)
		}
		requireEqual(t, len(want.SpendCaps), len(got.Accounts[0].SpendCaps))
		requireEqual(t, want.SpendCaps[0].Used.Value, got.Accounts[0].SpendCaps[0].Used.Value)
		requireEqual(t, want.SpendCaps[0].Limit.Value, got.Accounts[0].SpendCaps[0].Limit.Value)
	})

	t.Run("Should match Codex direct decoder including additional limits and credits", func(t *testing.T) {
		t.Parallel()
		body := []byte(`{
			"plan_type":"pro",
			"rate_limit":{
				"allowed":true,
				"limit_reached":false,
				"primary_window":{"used_percent":35,"limit_window_seconds":18000,"reset_at":1792533600},
				"secondary_window":{"used_percent":62,"limit_window_seconds":604800,"reset_at":1792972800}
			},
			"additional_rate_limits":[{
				"limit_name":"Spark",
				"rate_limit":{"primary_window":{"used_percent":12,"limit_window_seconds":18000,"reset_at":1792533600}}
			}],
			"credits":{"balance":"18.50"}
		}`)
		want, err := decodeCodexHTTP(body)
		requireNoError(t, err)

		src := &fakeProxySource{
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pools:  map[string]ProxyPool{"codex": {State: PoolStateOpen, Total: 1, Available: 1}},
			routed: map[string]bool{"codex": true},
			accounts: map[string][]ProxyAccount{
				"codex": {{ID: "acc-c1", Family: "codex", Label: "work@example.test", State: PoolAccountAvailable}},
			},
			readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
				return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: body}, nil
			},
		}
		collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
		target := Target{ProviderID: "codex", CollectorID: ProviderProxyCollectorID, ProviderName: "Codex"}
		cred, err := collector.Identity(t.Context(), target, IntentExplicit)
		requireNoError(t, err)
		got, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
		requireNoError(t, err)

		requireEqual(t, 1, len(got.Accounts))
		requireEqual(t, "pro", got.Accounts[0].Plan)
		requireEqual(t, len(want.Windows), len(got.Accounts[0].Windows))
		for i := range want.Windows {
			requireEqual(t, want.Windows[i].ID, got.Accounts[0].Windows[i].ID)
			requireEqual(t, *want.Windows[i].UsedPercent, *got.Accounts[0].Windows[i].UsedPercent)
		}
		requireEqual(t, len(want.Balances), len(got.Accounts[0].Balances))
		requireEqual(t, "18.50", got.Accounts[0].Balances[0].Remaining.Value)
	})

	t.Run("Should match Antigravity summary and models merged windows", func(t *testing.T) {
		t.Parallel()
		summaryBody := []byte(
			`{"buckets":[{"bucketId":"claude_5h","displayName":"Claude","window":"5h","remainingFraction":0.6,"resetTime":"2026-10-20T23:00:00Z"},{"bucketId":"zero_used","displayName":"Unused","window":"5h","remainingFraction":1.0,"resetTime":"2026-10-20T23:00:00Z"}]}`,
		)
		modelsBody := []byte(
			`{"models":{"gemini-2.5-pro":{"displayName":"Gemini 2.5 Pro","modelProvider":"MODEL_PROVIDER_GOOGLE","quotaInfo":{"remainingFraction":0.25,"resetTime":"2026-10-21T00:00:00Z"}}}}`,
		)
		want, err := decodeProxyAgyUsage(summaryBody, modelsBody)
		requireNoError(t, err)

		src := &fakeProxySource{
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pools:  map[string]ProxyPool{"agy": {State: PoolStateOpen, Total: 1, Available: 1}},
			routed: map[string]bool{"agy": true},
			accounts: map[string][]ProxyAccount{
				"agy": {{ID: "acc-a1", Family: "agy", Label: "agy@example.test", State: PoolAccountAvailable}},
			},
			readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
				return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: summaryBody}, nil
			},
			readAgyModels: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
				return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: modelsBody}, nil
			},
		}
		collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
		target := Target{ProviderID: "agy", CollectorID: ProviderProxyCollectorID, ProviderName: "Google Antigravity"}
		cred, err := collector.Identity(t.Context(), target, IntentExplicit)
		requireNoError(t, err)
		got, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
		requireNoError(t, err)

		requireEqual(t, 1, len(got.Accounts))
		requireEqual(t, len(want.Windows), len(got.Accounts[0].Windows))
		for i := range want.Windows {
			requireEqual(t, want.Windows[i].ID, got.Accounts[0].Windows[i].ID)
			requireEqual(t, *want.Windows[i].UsedPercent, *got.Accounts[0].Windows[i].UsedPercent)
			if *got.Accounts[0].Windows[i].UsedPercent == 0 && got.Accounts[0].Windows[i].ResetsAt != nil {
				t.Fatalf("zero-used agy window should clear resets_at: %+v", got.Accounts[0].Windows[i])
			}
		}
	})

	t.Run("Should evaluate ProxyQuotaAvailable and MaskAccountLabel", func(t *testing.T) {
		t.Parallel()
		accountBlock := []ProxyAccountBlock{{Quota: true}}
		opusModelBlock := []ProxyAccountBlock{{Model: "claude-opus-5-6", Quota: true}}
		sonnetModelBlock := []ProxyAccountBlock{{Model: "claude-sonnet-5-6", Quota: true}}
		unmatchedModelBlock := []ProxyAccountBlock{{Model: "claude-haiku-4", Quota: true}}
		gpt5ModelBlock := []ProxyAccountBlock{{Model: "gpt-5", Quota: true}}
		o3ModelBlock := []ProxyAccountBlock{{Model: "o3", Quota: true}}

		requireEqual(
			t,
			true,
			ProxyQuotaAvailable("claude", 200, []byte(`{"five_hour":{"utilization":40}}`), nil, accountBlock),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable("claude", 200, []byte(`{"five_hour":{"utilization":100}}`), nil, accountBlock),
		)
		// Point 1 (Claude): exhausted weekly Opus model window does not block recovery of an account-level block,
		// while a model-only block on Opus is held until Opus recovers.
		claudeOpenAcctExhaustedOpus := []byte(
			`{"five_hour":{"utilization":20},"seven_day_opus":{"utilization":100},"seven_day_sonnet":{"utilization":30}}`,
		)
		requireEqual(t, true, ProxyQuotaAvailable("claude", 200, claudeOpenAcctExhaustedOpus, nil, accountBlock))
		requireEqual(t, false, ProxyQuotaAvailable("claude", 200, claudeOpenAcctExhaustedOpus, nil, opusModelBlock))
		requireEqual(t, true, ProxyQuotaAvailable("claude", 200, claudeOpenAcctExhaustedOpus, nil, sonnetModelBlock))
		requireEqual(t, true, ProxyQuotaAvailable("claude", 200, claudeOpenAcctExhaustedOpus, nil, unmatchedModelBlock))
		// Point 2 (Claude): unmeasured (nil) windows are unknown, not exhausted; refuse only when zero account windows are measured.
		requireEqual(
			t,
			true,
			ProxyQuotaAvailable(
				"claude",
				200,
				[]byte(`{"five_hour":{"utilization":20},"seven_day":{"utilization":null}}`),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable(
				"claude",
				200,
				[]byte(`{"five_hour":{"utilization":null},"seven_day":{"utilization":null}}`),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable(
				"claude",
				200,
				[]byte(`{"extra_usage":{"is_enabled":true,"used_credits":100,"monthly_limit":1000}}`),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable("claude", 429, []byte(`{"five_hour":{"utilization":10}}`), nil, accountBlock),
		)
		requireEqual(
			t,
			true,
			ProxyQuotaAvailable(
				"codex",
				200,
				[]byte(`{"rate_limit":{"allowed":true,"limit_reached":false,"primary_window":{"used_percent":50}}}`),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable(
				"codex",
				200,
				[]byte(`{"rate_limit":{"allowed":true,"limit_reached":true,"primary_window":{"used_percent":50}}}`),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable(
				"codex",
				200,
				[]byte(`{"rate_limit":{"allowed":false,"primary_window":{"used_percent":50}}}`),
				nil,
				accountBlock,
			),
		)
		// Point 1 (Codex): additional_rate_limits block does not prevent recovery of an account-level block,
		// while a model-only block matching GPT-5 is held.
		codexBlockedAdditionalLimitReached := []byte(
			`{"rate_limit":{"allowed":true,"primary_window":{"used_percent":20}},"additional_rate_limits":[{"limit_name":"GPT-5","rate_limit":{"limit_reached":true,"primary_window":{"used_percent":10}}}]}`,
		)
		codexBlockedAdditionalDisallowed := []byte(
			`{"rate_limit":{"allowed":true,"primary_window":{"used_percent":20}},"additional_rate_limits":[{"limit_name":"GPT-5","rate_limit":{"allowed":false,"primary_window":{"used_percent":10}}}]}`,
		)
		requireEqual(t, true, ProxyQuotaAvailable("codex", 200, codexBlockedAdditionalLimitReached, nil, accountBlock))
		requireEqual(t, true, ProxyQuotaAvailable("codex", 200, codexBlockedAdditionalDisallowed, nil, accountBlock))
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable("codex", 200, codexBlockedAdditionalLimitReached, nil, gpt5ModelBlock),
		)
		requireEqual(t, false, ProxyQuotaAvailable("codex", 200, codexBlockedAdditionalDisallowed, nil, gpt5ModelBlock))
		requireEqual(t, true, ProxyQuotaAvailable("codex", 200, codexBlockedAdditionalLimitReached, nil, o3ModelBlock))
		// Point 2 (Codex): unmeasured secondary window is ignored when primary is measured; refuse when none is measured.
		requireEqual(
			t,
			true,
			ProxyQuotaAvailable(
				"codex",
				200,
				[]byte(
					`{"rate_limit":{"allowed":true,"primary_window":{"used_percent":20},"secondary_window":{"reset_at":1770000000}}}`,
				),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable(
				"codex",
				200,
				[]byte(`{"rate_limit":{"allowed":true,"primary_window":{"reset_at":1770000000}}}`),
				nil,
				accountBlock,
			),
		)
		// Agy has model windows only: keep checking all measured model windows.
		requireEqual(
			t,
			true,
			ProxyQuotaAvailable(
				"agy",
				200,
				[]byte(`{"buckets":[{"bucketId":"b1","window":"5h","remainingFraction":0.5}]}`),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable(
				"agy",
				200,
				[]byte(`{"buckets":[{"bucketId":"b1","window":"5h","remainingFraction":0}]}`),
				nil,
				accountBlock,
			),
		)
		requireEqual(
			t,
			false,
			ProxyQuotaAvailable(
				"agy",
				200,
				[]byte(`{"buckets":[{"bucketId":"b1","window":"5h","remainingFraction":0.5}]}`),
				[]byte(
					`{"models":{"gemini-3-pro":{"displayName":"Gemini 3 Pro","quotaInfo":{"resetTime":"2026-10-21T00:00:00Z"}}}}`,
				),
				accountBlock,
			),
		)
		retryAt := time.Date(2026, 10, 20, 20, 30, 0, 0, time.UTC)
		rateErr := classifyProxyStatusCode(http.StatusTooManyRequests, &retryAt, "Claude")
		requireEqual(t, ErrorCodeProviderRateLimited, rateErr.Code)
		if rateErr.RetryAfter == nil || !rateErr.RetryAfter.Equal(retryAt) {
			t.Fatalf("RetryAfter = %v, want %v", rateErr.RetryAfter, retryAt)
		}

		requireEqual(t, "pe***@***.com", MaskAccountLabel("person@example.com"))
		requireEqual(t, "a***@***.org", MaskAccountLabel("ab@example.org"))
		requireEqual(t, "***@***.io", MaskAccountLabel("a@x.io"))
		requireEqual(t, "or***", MaskAccountLabel("org-name"))
		requireEqual(t, "", MaskAccountLabel("   "))
	})

	t.Run(
		"Should sanitize proxy Codex plan_type and limit_name while preserving unknown plans and models",
		func(t *testing.T) {
			t.Parallel()
			collectCodex := func(accounts []ProxyAccount, body []byte) Snapshot {
				t.Helper()
				src := &fakeProxySource{
					status: ProxyStatus{
						Enabled:          true,
						BaseURL:          "http://127.0.0.1:8317",
						State:            "connected",
						HasManagementKey: true,
					},
					pools: map[string]ProxyPool{
						"codex": {State: PoolStateOpen, Total: len(accounts), Available: len(accounts)},
					},
					routed:   map[string]bool{"codex": true},
					accounts: map[string][]ProxyAccount{"codex": accounts},
					readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
						return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: body}, nil
					},
				}
				collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
				target := Target{ProviderID: "codex", CollectorID: ProviderProxyCollectorID, ProviderName: "Codex"}
				cred, err := collector.Identity(t.Context(), target, IntentExplicit)
				requireNoError(t, err)
				got, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
				requireNoError(t, err)
				return got
			}

			// Escaped address in plan_type must keep the account plan (or empty) and never expose the address.
			escapedPlanBody := []byte(`{
				"plan_type":"alice\u0040example.test",
				"rate_limit":{"primary_window":{"used_percent":35,"limit_window_seconds":18000}}
			}`)
			gotPlan := collectCodex(
				[]ProxyAccount{
					{
						ID:     "acc-p1",
						Family: "codex",
						Label:  "work@example.test",
						Plan:   "plus",
						State:  PoolAccountAvailable,
					},
					{ID: "acc-p2", Family: "codex", Label: "other@example.test", State: PoolAccountAvailable},
				},
				escapedPlanBody,
			)
			requireEqual(t, 2, len(gotPlan.Accounts))
			requireEqual(t, "plus", gotPlan.Accounts[0].Plan)
			requireEqual(t, "", gotPlan.Accounts[1].Plan)

			// Escaped address in limit_name must drop that window without breaking other windows,
			// non-@ control text falls back to its safe model slug, and empty-slug labels drop cleanly.
			escapedLimitBody := []byte(`{
				"plan_type":"pro",
				"rate_limit":{
					"primary_window":{"used_percent":25,"limit_window_seconds":18000},
					"secondary_window":{"used_percent":50,"limit_window_seconds":604800}
				},
				"additional_rate_limits":[
					{"limit_name":"bob\u0040example.test","rate_limit":{"primary_window":{"used_percent":90,"limit_window_seconds":18000}}},
					{"limit_name":"GPT-6\tMini","rate_limit":{"primary_window":{"used_percent":14,"limit_window_seconds":18000}}},
					{"limit_name":"!!!","rate_limit":{"primary_window":{"used_percent":88,"limit_window_seconds":18000}}},
					{"limit_name":"Spark","rate_limit":{"primary_window":{"used_percent":12,"limit_window_seconds":18000}}}
				]
			}`)
			gotLimits := collectCodex(
				[]ProxyAccount{
					{ID: "acc-l1", Family: "codex", Label: "work@example.test", State: PoolAccountAvailable},
				},
				escapedLimitBody,
			)
			requireEqual(t, 1, len(gotLimits.Accounts))
			requireEqual(t, 4, len(gotLimits.Accounts[0].Windows))
			requireEqual(t, "session", gotLimits.Accounts[0].Windows[0].ID)
			requireEqual(t, "weekly", gotLimits.Accounts[0].Windows[1].ID)
			requireEqual(t, "model:gpt-6-mini:session", gotLimits.Accounts[0].Windows[2].ID)
			requireEqual(t, "Session · gpt-6-mini", gotLimits.Accounts[0].Windows[2].Label)
			requireEqual(t, "model:spark:session", gotLimits.Accounts[0].Windows[3].ID)
			requireEqual(t, "Session · Spark", gotLimits.Accounts[0].Windows[3].Label)
			for _, w := range gotLimits.Accounts[0].Windows {
				if strings.Contains(w.ID, "bob") || strings.Contains(w.Label, "bob") ||
					strings.Contains(w.Label, "@") {
					t.Fatalf("unexpected leaked window: %+v", w)
				}
			}
			requireEqual(
				t,
				true,
				ProxyQuotaAvailable("codex", http.StatusOK, escapedLimitBody, nil, []ProxyAccountBlock{{Quota: true}}),
			)

			// Unknown normal plan and unknown normal model name still show without any fixed allowlist.
			unknownBody := []byte(`{
				"plan_type":"enterprise-ultra-2027",
				"rate_limit":{"primary_window":{"used_percent":18,"limit_window_seconds":18000}},
				"additional_rate_limits":[
					{"limit_name":"GPT-6.5-Nova-Mini","rate_limit":{"primary_window":{"used_percent":9,"limit_window_seconds":18000}}}
				]
			}`)
			gotUnknown := collectCodex(
				[]ProxyAccount{
					{
						ID:     "acc-u1",
						Family: "codex",
						Label:  "work@example.test",
						Plan:   "plus",
						State:  PoolAccountAvailable,
					},
				},
				unknownBody,
			)
			requireEqual(t, 1, len(gotUnknown.Accounts))
			requireEqual(t, "enterprise-ultra-2027", gotUnknown.Accounts[0].Plan)
			requireEqual(t, 2, len(gotUnknown.Accounts[0].Windows))
			requireEqual(t, "model:gpt-6-5-nova-mini:session", gotUnknown.Accounts[0].Windows[1].ID)
			requireEqual(t, "Session · GPT-6.5-Nova-Mini", gotUnknown.Accounts[0].Windows[1].Label)

			// Direct Codex decoding without the proxy keeps its present behavior.
			directBody := []byte(`{
				"plan_type":"alice\u0040example.test",
				"rate_limit":{"primary_window":{"used_percent":35,"limit_window_seconds":18000}},
				"additional_rate_limits":[
					{"limit_name":"bob\u0040example.test","rate_limit":{"primary_window":{"used_percent":90,"limit_window_seconds":18000}}}
				]
			}`)
			directSnap, err := decodeCodexHTTP(directBody)
			requireNoError(t, err)
			requireEqual(t, "alice@example.test", directSnap.Account.Plan)
			requireEqual(t, 2, len(directSnap.Windows))
			requireEqual(t, "Session · bob@example.test", directSnap.Windows[1].Label)
		},
	)
}

// UT-016: pool counts, pool window, passive block updates, bounded concurrency, and offline stale behavior.
func TestProxyCollectorPoolCountsAndLimits(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 20, 20, 0, 0, 0, time.UTC)
	reopenSoon := now.Add(42 * time.Minute)
	reopenLater := now.Add(2 * time.Hour)

	cases := []struct {
		name        string
		status      ProxyStatus
		pool        ProxyPool
		accounts    []ProxyAccount
		wantErr     bool
		wantCode    ErrorCode
		wantAction  string
		wantState   PoolState
		wantWindows int
		wantLabel   string
		wantPercent float64
		wantReset   *time.Time
		wantReads   int
	}{
		{
			name: "open pool with waiting accounts",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pool: ProxyPool{State: PoolStateOpen, Total: 5, Available: 3},
			accounts: []ProxyAccount{
				{ID: "a1", Family: "claude", Label: "one@example.test", State: PoolAccountAvailable},
				{
					ID:          "a2",
					Family:      "claude",
					Label:       "two@example.test",
					State:       PoolAccountWaiting,
					AvailableAt: &reopenLater,
				},
				{
					ID:          "a3",
					Family:      "claude",
					Label:       "three@example.test",
					State:       PoolAccountWaiting,
					AvailableAt: &reopenSoon,
				},
				{ID: "a4", Family: "claude", Label: "off@example.test", State: PoolAccountOff},
				{ID: "a5", Family: "claude", Label: "signin@example.test", State: PoolAccountNeedsSignIn},
			},
			wantState:   PoolStateOpen,
			wantWindows: 1,
			wantLabel:   "3 of 5 available",
			wantPercent: 40,
			wantReset:   &reopenSoon,
			wantReads:   3,
		},
		{
			name: "all waiting",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pool: ProxyPool{State: PoolStateWaiting, Total: 2, Available: 0, ReopensAt: &reopenSoon},
			accounts: []ProxyAccount{
				{
					ID:          "a1",
					Family:      "claude",
					Label:       "one@example.test",
					State:       PoolAccountWaiting,
					AvailableAt: &reopenSoon,
				},
				{
					ID:          "a2",
					Family:      "claude",
					Label:       "two@example.test",
					State:       PoolAccountWaiting,
					AvailableAt: &reopenLater,
				},
			},
			wantState:   PoolStateWaiting,
			wantWindows: 1,
			wantLabel:   "0 of 2 available",
			wantPercent: 100,
			wantReset:   &reopenSoon,
			wantReads:   2,
		},
		{
			name: "single available account",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pool: ProxyPool{State: PoolStateOpen, Total: 1, Available: 1},
			accounts: []ProxyAccount{
				{ID: "a1", Family: "claude", Label: "solo@example.test", State: PoolAccountAvailable},
			},
			wantState:   PoolStateOpen,
			wantWindows: 1,
			wantLabel:   "1 of 1 available",
			wantPercent: 0,
			wantReads:   1,
		},
		{
			name: "no account leaves windows empty",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pool:        ProxyPool{State: PoolStateNoAccount, Total: 0, Available: 0},
			wantState:   PoolStateNoAccount,
			wantWindows: 0,
		},
		{
			name: "unknown mixed block leaves windows empty",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pool: ProxyPool{State: PoolStateUnknown, Total: 1, Available: 0},
			accounts: []ProxyAccount{
				{ID: "a1", Family: "claude", Label: "one@example.test", State: PoolAccountWaiting},
			},
			wantState:   PoolStateUnknown,
			wantWindows: 0,
			wantReads:   1,
		},
		{
			name: "missing management key returns configure error and empty accounts",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: false,
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyManagementKeyMissing,
			wantAction: string(ActionConfigure),
			wantState:  PoolStateUnknown,
		},
		{
			name: "checking takes priority over missing management key",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "checking",
				HasManagementKey: false,
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyChecking,
			wantAction: string(ActionRetry),
			wantState:  PoolStateUnknown,
		},
		{
			name: "unreachable takes priority over missing management key and hides address",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "unreachable",
				HasManagementKey: false,
				ErrorCode:        "provider_proxy_unreachable",
				ErrorMessage:     "The provider proxy at http://127.0.0.1:8317 does not answer.",
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyUnreachable,
			wantAction: string(ActionRetry),
			wantState:  PoolStateUnknown,
		},
		{
			name: "client key refused takes priority over missing management key",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "client_key_refused",
				HasManagementKey: false,
				ErrorCode:        "provider_proxy_client_key_refused",
				ErrorMessage:     "The provider proxy refused the client key.",
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyClientKeyRefused,
			wantAction: string(ActionConfigure),
			wantState:  PoolStateUnknown,
		},
		{
			name: "management key refused maps to S1 problem code",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "management_key_refused",
				HasManagementKey: true,
				ErrorCode:        "provider_proxy_management_key_refused",
				ErrorMessage:     "The provider proxy refused the management key.",
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyManagementKeyRefused,
			wantAction: string(ActionConfigure),
			wantState:  PoolStateUnknown,
		},
		{
			name: "update required takes priority over missing management key",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "update_required",
				HasManagementKey: false,
				ErrorCode:        "provider_proxy_update_required",
				ErrorMessage:     "This CLIProxyAPI version has no v8 management API.",
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyUpdateRequired,
			wantAction: string(ActionConfigure),
			wantState:  PoolStateUnknown,
		},
		{
			name: "address not allowed state takes priority over missing management key",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "address_not_allowed",
				HasManagementKey: false,
				ErrorCode:        "provider_proxy_address_not_allowed",
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyAddressNotAllowed,
			wantAction: string(ActionConfigure),
			wantState:  PoolStateUnknown,
		},
		{
			name: "address not allowed error code maps when state is unreachable",
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "unreachable",
				HasManagementKey: false,
				ErrorCode:        "provider_proxy_address_not_allowed",
				ErrorMessage:     "http://127.0.0.1:8317 is not allowed",
			},
			pool:       ProxyPool{State: PoolStateUnknown},
			wantErr:    true,
			wantCode:   ErrorCodeProviderProxyAddressNotAllowed,
			wantAction: string(ActionConfigure),
			wantState:  PoolStateUnknown,
		},
	}

	for _, tc := range cases {
		t.Run("Should handle "+tc.name, func(t *testing.T) {
			t.Parallel()
			var reads atomic.Int32
			src := &fakeProxySource{
				status:   tc.status,
				pools:    map[string]ProxyPool{"claude": tc.pool},
				routed:   map[string]bool{"claude": true},
				accounts: map[string][]ProxyAccount{"claude": tc.accounts},
				readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
					reads.Add(1)
					return ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body:       []byte(`{"five_hour":{"utilization":25,"resets_at":"2026-10-20T23:00:00Z"}}`),
					}, nil
				},
			}
			collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
			target := Target{ProviderID: "claude", CollectorID: ProviderProxyCollectorID, ProviderName: "Claude Code"}
			cred, err := collector.Identity(t.Context(), target, IntentExplicit)
			requireNoError(t, err)
			snap, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				usage := AsUsageError(err, "Claude Code")
				requireEqual(t, tc.wantCode, usage.Code)
				requireEqual(t, StatusError, snap.Status)
				requireEqual(t, tc.wantAction, usage.Action)
				requireEqual(t, false, strings.Contains(usage.Message, "127.0.0.1"))
				requireEqual(t, false, strings.Contains(usage.Message, "8317"))
				requireEqual(t, 0, len(snap.Accounts))
				requireEqual(t, 0, len(snap.Windows))
				return
			}
			requireNoError(t, err)
			requireEqual(t, tc.wantState, snap.Pool.State)
			requireEqual(t, tc.wantWindows, len(snap.Windows))
			requireEqual(t, int32(tc.wantReads), reads.Load())
			if tc.wantWindows == 1 {
				requireEqual(t, "pool", snap.Windows[0].ID)
				requireEqual(t, tc.wantLabel, snap.Windows[0].Label)
				requireEqual(t, tc.wantPercent, *snap.Windows[0].UsedPercent)
				if tc.wantReset == nil {
					requireEqual(t, (*time.Time)(nil), snap.Windows[0].ResetsAt)
				} else {
					requireEqual(
						t,
						true,
						snap.Windows[0].ResetsAt != nil && snap.Windows[0].ResetsAt.Equal(*tc.wantReset),
					)
				}
			}
		})
	}

	t.Run(
		"Should apply passive quota blocks without re-reading upstream and cap concurrency at two",
		func(t *testing.T) {
			t.Parallel()
			current := now
			var inFlight, maxInFlight, reads atomic.Int32
			gate := make(chan struct{})
			accounts := make([]ProxyAccount, 6)
			for i := range accounts {
				accounts[i] = ProxyAccount{
					ID:     fmt.Sprintf("acc-%d", i),
					Family: "claude",
					Label:  fmt.Sprintf("user%d@example.test", i),
					State:  PoolAccountAvailable,
				}
			}
			src := &fakeProxySource{
				status: ProxyStatus{
					Enabled:          true,
					BaseURL:          "http://127.0.0.1:8317",
					State:            "connected",
					HasManagementKey: true,
				},
				pools:    map[string]ProxyPool{"claude": {State: PoolStateOpen, Total: 6, Available: 6}},
				routed:   map[string]bool{"claude": true},
				accounts: map[string][]ProxyAccount{"claude": accounts},
				readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
					reads.Add(1)
					cur := inFlight.Add(1)
					for {
						prev := maxInFlight.Load()
						if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
							break
						}
					}
					<-gate
					inFlight.Add(-1)
					return ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body:       []byte(`{"five_hour":{"utilization":40,"resets_at":"2026-10-20T23:00:00Z"}}`),
					}, nil
				},
			}
			collector := NewProxyCollector(ProxyCollectorOptions{
				Source:          src,
				Now:             func() time.Time { return current },
				RefreshInterval: 5 * time.Minute,
			})
			target := Target{ProviderID: "claude", CollectorID: ProviderProxyCollectorID, ProviderName: "Claude Code"}
			cred, err := collector.Identity(t.Context(), target, IntentExplicit)
			requireNoError(t, err)

			close(gate)
			first, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
			requireNoError(t, err)
			if maxInFlight.Load() > 2 {
				t.Fatalf("max concurrent ReadUsage = %d, want <= 2", maxInFlight.Load())
			}
			requireEqual(t, 6, len(first.Accounts))
			for i, acc := range first.Accounts {
				requireEqual(t, fmt.Sprintf("acc-%d", i), acc.ID)
			}

			// Passive update 30 seconds later must not call ReadUsage again.
			current = current.Add(30 * time.Second)
			retry := current.Add(20 * time.Minute)
			src.mu.Lock()
			src.accounts["claude"][0].State = PoolAccountWaiting
			src.accounts["claude"][0].AvailableAt = &retry
			src.accounts["claude"][0].Blocks = []ProxyAccountBlock{{Quota: true, RetryAt: &retry}}
			src.pools["claude"] = ProxyPool{State: PoolStateOpen, Total: 6, Available: 5}
			src.mu.Unlock()

			second, err := collector.Collect(t.Context(), target, IntentBackground, cred)
			requireNoError(t, err)
			requireEqual(t, int32(6), reads.Load())
			requireEqual(t, 100.0, *second.Accounts[0].Windows[0].UsedPercent)
			requireEqual(t, true, second.Accounts[0].Windows[0].ResetsAt.Equal(retry))
			requireEqual(t, "5 of 6 available", second.Windows[0].Label)
		},
	)

	t.Run("Should preserve last-known pool snapshot as stale when proxy goes offline", func(t *testing.T) {
		t.Parallel()
		clock := fixtureClock(t)
		src := &fakeProxySource{
			status: ProxyStatus{
				Enabled:          true,
				BaseURL:          "http://127.0.0.1:8317",
				State:            "connected",
				HasManagementKey: true,
			},
			pools:  map[string]ProxyPool{"claude": {State: PoolStateOpen, Total: 2, Available: 2}},
			routed: map[string]bool{"claude": true},
			accounts: map[string][]ProxyAccount{
				"claude": {{ID: "a1", Family: "claude", Label: "one@example.test", State: PoolAccountAvailable}},
			},
			readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
				return ProxyUpstreamResponse{
					StatusCode: http.StatusOK,
					Body:       []byte(`{"five_hour":{"utilization":30}}`),
				}, nil
			},
		}
		collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: clock.Now})
		catalog := &TargetCatalog{}
		catalog.Replace("default", []Target{{
			ProfileID:        "default",
			ProviderID:       "claude",
			CollectorID:      ProviderProxyCollectorID,
			ProviderName:     "Claude Code",
			RouteFingerprint: "proxy-fp-1",
		}})
		manager := NewService(Options{
			Resolver:   catalog,
			Collectors: Registry{ProviderProxyCollectorID: collector},
			Clock:      clock,
		})
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Errorf("manager.Shutdown() error = %v", err)
			}
		})

		env, err := manager.Refresh(t.Context(), RefreshRequest{
			ProfileID: "default", Intent: IntentExplicit, Wait: 5 * time.Second,
		})
		requireNoError(t, err)
		requireEqual(t, StatusOK, env.Targets[0].Status)
		requireEqual(t, "", env.Targets[0].CollectorID)
		requireEqual(t, 1, len(env.Targets[0].Accounts))

		src.mu.Lock()
		src.status.State = "unreachable"
		src.status.ErrorCode = "provider_proxy_unreachable"
		src.status.ErrorMessage = "The provider proxy at http://127.0.0.1:8317 does not answer."
		src.mu.Unlock()
		clock.Advance(time.Minute)

		env, err = manager.Refresh(t.Context(), RefreshRequest{
			ProfileID: "default", Intent: IntentExplicit, Wait: 5 * time.Second,
		})
		requireNoError(t, err)
		requireEqual(t, StatusStale, env.Targets[0].Status)
		requireEqual(t, true, env.Targets[0].Error != nil)
		requireEqual(t, ErrorCodeProviderProxyUnreachable, env.Targets[0].Error.Code)
		requireEqual(t, string(ActionRetry), env.Targets[0].Error.Action)
		requireEqual(t, false, strings.Contains(env.Targets[0].Error.Message, "127.0.0.1"))
		requireEqual(t, false, strings.Contains(env.Targets[0].Error.Message, "8317"))
		requireEqual(t, 1, len(env.Targets[0].Accounts))
		requireEqual(t, 1, len(env.Targets[0].Windows))
		requireEqual(t, 0.0, *env.Targets[0].Windows[0].UsedPercent)
		requireEqual(t, true, env.Targets[0].MeasuredAt != nil)
	})
}

// UT-017: per-account failure preserves last known reading and 429 cooldowns stay per account.
func TestProxyCollectorAccountFailureAndCooldown(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 20, 20, 0, 0, 0, time.UTC)

	t.Run(
		"Should preserve last known account reading and isolate per-account rate-limit cooldowns",
		func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			current := now
			responses := map[string]ProxyUpstreamResponse{
				"a1": {StatusCode: http.StatusOK, Body: []byte(`{"five_hour":{"utilization":20}}`)},
				"a2": {StatusCode: http.StatusOK, Body: []byte(`{"five_hour":{"utilization":30}}`)},
			}
			hits := map[string]int{}
			src := &fakeProxySource{
				status: ProxyStatus{
					Enabled:          true,
					BaseURL:          "http://127.0.0.1:8317",
					State:            "connected",
					HasManagementKey: true,
				},
				pools:  map[string]ProxyPool{"claude": {State: PoolStateOpen, Total: 2, Available: 2}},
				routed: map[string]bool{"claude": true},
				accounts: map[string][]ProxyAccount{
					"claude": {
						{ID: "a1", Family: "claude", Label: "first@example.test", State: PoolAccountAvailable},
						{ID: "a2", Family: "claude", Label: "second@example.test", State: PoolAccountAvailable},
					},
				},
				readUsage: func(_ context.Context, a ProxyAccount) (ProxyUpstreamResponse, error) {
					mu.Lock()
					defer mu.Unlock()
					hits[a.ID]++
					return responses[a.ID], nil
				},
			}
			collector := NewProxyCollector(ProxyCollectorOptions{
				Source:          src,
				Now:             func() time.Time { mu.Lock(); defer mu.Unlock(); return current },
				RefreshInterval: 5 * time.Minute,
			})
			target := Target{ProviderID: "claude", CollectorID: ProviderProxyCollectorID, ProviderName: "Claude Code"}
			cred, err := collector.Identity(t.Context(), target, IntentExplicit)
			requireNoError(t, err)

			first, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
			requireNoError(t, err)
			t0 := *first.Accounts[0].MeasuredAt

			// Account 1 fails with 503 while account 2 updates.
			mu.Lock()
			current = current.Add(6 * time.Minute)
			responses["a1"] = ProxyUpstreamResponse{StatusCode: http.StatusServiceUnavailable}
			responses["a2"] = ProxyUpstreamResponse{
				StatusCode: http.StatusOK,
				Body:       []byte(`{"five_hour":{"utilization":55}}`),
			}
			mu.Unlock()

			second, err := collector.Collect(t.Context(), target, IntentBackground, cred)
			requireNoError(t, err)
			requireEqual(t, 20.0, *second.Accounts[0].Windows[0].UsedPercent)
			requireEqual(t, true, second.Accounts[0].MeasuredAt.Equal(t0))
			requireEqual(t, true, second.Accounts[0].Error != nil)
			requireEqual(t, 55.0, *second.Accounts[1].Windows[0].UsedPercent)
			requireEqual(t, true, second.Accounts[1].Error == nil)

			// Account 1 hits 429 and enters cooldown; background refresh skips account 1 while updating account 2.
			mu.Lock()
			current = current.Add(6 * time.Minute)
			responses["a1"] = ProxyUpstreamResponse{StatusCode: http.StatusTooManyRequests}
			responses["a2"] = ProxyUpstreamResponse{
				StatusCode: http.StatusOK,
				Body:       []byte(`{"five_hour":{"utilization":60}}`),
			}
			mu.Unlock()

			third, err := collector.Collect(t.Context(), target, IntentBackground, cred)
			requireNoError(t, err)
			requireEqual(t, ErrorCodeProviderRateLimited, third.Accounts[0].Error.Code)
			requireEqual(t, 20.0, *third.Accounts[0].Windows[0].UsedPercent)
			mu.Lock()
			hitsBeforeCooldown := hits["a1"]
			current = current.Add(time.Minute)
			mu.Unlock()

			_, err = collector.Collect(t.Context(), target, IntentBackground, cred)
			requireNoError(t, err)
			mu.Lock()
			requireEqual(t, hitsBeforeCooldown, hits["a1"])
			mu.Unlock()

			// One explicit refresh bypasses cooldown for account 1.
			mu.Lock()
			responses["a1"] = ProxyUpstreamResponse{
				StatusCode: http.StatusOK,
				Body:       []byte(`{"five_hour":{"utilization":15}}`),
			}
			mu.Unlock()
			fourth, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
			requireNoError(t, err)
			requireEqual(t, 15.0, *fourth.Accounts[0].Windows[0].UsedPercent)
			requireEqual(t, true, fourth.Accounts[0].Error == nil)
		},
	)

	t.Run(
		"Should bound concurrency to two across overlapping collections and deduplicate account reads",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				var (
					inFlight    atomic.Int32
					maxInFlight atomic.Int32
					callsMu     sync.Mutex
					calls       = map[string]int{}
				)
				overlappingSrc := &fakeProxySource{
					status: ProxyStatus{
						Enabled:          true,
						BaseURL:          "http://127.0.0.1:8317",
						State:            "connected",
						HasManagementKey: true,
					},
					pools: map[string]ProxyPool{
						"claude": {State: PoolStateOpen, Total: 3, Available: 3},
						"codex":  {State: PoolStateOpen, Total: 3, Available: 3},
					},
					routed: map[string]bool{"claude": true, "codex": true},
					accounts: map[string][]ProxyAccount{
						"claude": {
							{ID: "c1", Family: "claude", Label: "c1@example.test", State: PoolAccountAvailable},
							{ID: "c2", Family: "claude", Label: "c2@example.test", State: PoolAccountAvailable},
							{ID: "c3", Family: "claude", Label: "c3@example.test", State: PoolAccountAvailable},
						},
						"codex": {
							{ID: "x1", Family: "codex", Label: "x1@example.test", State: PoolAccountAvailable},
							{ID: "x2", Family: "codex", Label: "x2@example.test", State: PoolAccountAvailable},
							{ID: "x3", Family: "codex", Label: "x3@example.test", State: PoolAccountAvailable},
						},
					},
					readUsage: func(ctx context.Context, a ProxyAccount) (ProxyUpstreamResponse, error) {
						cur := inFlight.Add(1)
						for {
							prev := maxInFlight.Load()
							if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
								break
							}
						}
						defer inFlight.Add(-1)

						callsMu.Lock()
						calls[a.ID]++
						callsMu.Unlock()

						select {
						case <-release:
						case <-ctx.Done():
							return ProxyUpstreamResponse{}, ctx.Err()
						}
						if a.Family == "claude" {
							return ProxyUpstreamResponse{
								StatusCode: http.StatusOK,
								Body:       []byte(`{"five_hour":{"utilization":25}}`),
							}, nil
						}
						return ProxyUpstreamResponse{
							StatusCode: http.StatusOK,
							Body: []byte(
								`{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":40,"limit_window_seconds":18000}}}`,
							),
						}, nil
					},
				}

				sharedCollector := NewProxyCollector(ProxyCollectorOptions{
					Source:          overlappingSrc,
					Now:             func() time.Time { return now },
					RefreshInterval: 5 * time.Minute,
				})
				claudeTarget := Target{
					ProviderID:   "claude",
					CollectorID:  ProviderProxyCollectorID,
					ProviderName: "Claude Code",
				}
				codexTarget := Target{
					ProviderID:   "codex",
					CollectorID:  ProviderProxyCollectorID,
					ProviderName: "Codex",
				}
				claudeCred, err := sharedCollector.Identity(t.Context(), claudeTarget, IntentBackground)
				requireNoError(t, err)
				codexCred, err := sharedCollector.Identity(t.Context(), codexTarget, IntentBackground)
				requireNoError(t, err)

				type collectResult struct {
					snap Snapshot
					err  error
				}
				jobs := []struct {
					target Target
					cred   CredentialIdentity
				}{
					{claudeTarget, claudeCred},
					{claudeTarget, claudeCred},
					{codexTarget, codexCred},
					{codexTarget, codexCred},
				}
				results := make([]collectResult, len(jobs))
				var wg sync.WaitGroup
				for i, job := range jobs {
					wg.Go(func() {
						snap, collectErr := sharedCollector.Collect(t.Context(), job.target, IntentBackground, job.cred)
						results[i] = collectResult{snap: snap, err: collectErr}
					})
				}

				synctest.Wait()
				requireEqual(t, int32(proxyUsageConcurrency), inFlight.Load())
				requireEqual(t, int32(proxyUsageConcurrency), maxInFlight.Load())
				close(release)
				wg.Wait()

				for _, res := range results {
					requireNoError(t, res.err)
					requireEqual(t, 3, len(res.snap.Accounts))
					for _, acct := range res.snap.Accounts {
						requireEqual(t, 1, len(acct.Windows))
					}
				}
				requireEqual(t, int32(proxyUsageConcurrency), maxInFlight.Load())
				callsMu.Lock()
				defer callsMu.Unlock()
				for _, id := range []string{"c1", "c2", "c3", "x1", "x2", "x3"} {
					requireEqual(t, 1, calls[id])
				}
			})
		},
	)

	t.Run("Should coalesce overlapping explicit refreshes for the same account", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			release := make(chan struct{})
			var callCount atomic.Int32

			explicitSrc := &fakeProxySource{
				status: ProxyStatus{
					Enabled:          true,
					BaseURL:          "http://127.0.0.1:8317",
					State:            "connected",
					HasManagementKey: true,
				},
				pools:  map[string]ProxyPool{"claude": {State: PoolStateOpen, Total: 1, Available: 1}},
				routed: map[string]bool{"claude": true},
				accounts: map[string][]ProxyAccount{
					"claude": {{ID: "c1", Family: "claude", Label: "c1@example.test", State: PoolAccountAvailable}},
				},
				readUsage: func(ctx context.Context, _ ProxyAccount) (ProxyUpstreamResponse, error) {
					callCount.Add(1)
					select {
					case <-release:
					case <-ctx.Done():
						return ProxyUpstreamResponse{}, ctx.Err()
					}
					return ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body:       []byte(`{"five_hour":{"utilization":77}}`),
					}, nil
				},
			}
			explicitCollector := NewProxyCollector(ProxyCollectorOptions{
				Source:          explicitSrc,
				Now:             func() time.Time { return now },
				RefreshInterval: 5 * time.Minute,
			})
			claudeTarget := Target{
				ProviderID:   "claude",
				CollectorID:  ProviderProxyCollectorID,
				ProviderName: "Claude Code",
			}
			cred, err := explicitCollector.Identity(t.Context(), claudeTarget, IntentExplicit)
			requireNoError(t, err)

			var firstSnap, secondSnap Snapshot
			var firstErr, secondErr error
			var wg sync.WaitGroup
			wg.Go(func() {
				firstSnap, firstErr = explicitCollector.Collect(t.Context(), claudeTarget, IntentExplicit, cred)
			})
			synctest.Wait()
			requireEqual(t, int32(1), callCount.Load())

			wg.Go(func() {
				secondSnap, secondErr = explicitCollector.Collect(t.Context(), claudeTarget, IntentExplicit, cred)
			})
			synctest.Wait()
			requireEqual(t, int32(1), callCount.Load())

			close(release)
			wg.Wait()

			requireNoError(t, firstErr)
			requireNoError(t, secondErr)
			requireEqual(t, int32(1), callCount.Load())
			requireEqual(t, 77.0, *firstSnap.Accounts[0].Windows[0].UsedPercent)
			requireEqual(t, 77.0, *secondSnap.Accounts[0].Windows[0].UsedPercent)
		})
	})

	t.Run("Should discard invalidated in-flight reads and never satisfy later callers", func(t *testing.T) {
		t.Parallel()
		claudeTarget := Target{
			ProviderID:   "claude",
			CollectorID:  ProviderProxyCollectorID,
			ProviderName: "Claude Code",
		}
		newInvalidationFixture := func(t *testing.T) (*ProxyCollector, CredentialIdentity, chan struct{}, *atomic.Int32) {
			t.Helper()
			releaseFirst := make(chan struct{})
			var callCount atomic.Int32
			src := &fakeProxySource{
				status: ProxyStatus{
					Enabled:          true,
					BaseURL:          "http://127.0.0.1:8317",
					State:            "connected",
					HasManagementKey: true,
				},
				pools:  map[string]ProxyPool{"claude": {State: PoolStateOpen, Total: 1, Available: 1}},
				routed: map[string]bool{"claude": true},
				accounts: map[string][]ProxyAccount{
					"claude": {{ID: "c1", Family: "claude", Label: "c1@example.test", State: PoolAccountAvailable}},
				},
				readUsage: func(ctx context.Context, _ ProxyAccount) (ProxyUpstreamResponse, error) {
					if callCount.Add(1) == 1 {
						select {
						case <-releaseFirst:
						case <-ctx.Done():
							return ProxyUpstreamResponse{}, ctx.Err()
						}
						return ProxyUpstreamResponse{
							StatusCode: http.StatusOK,
							Body:       []byte(`{"five_hour":{"utilization":91}}`),
						}, nil
					}
					return ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body:       []byte(`{"five_hour":{"utilization":12}}`),
					}, nil
				},
			}
			c := NewProxyCollector(ProxyCollectorOptions{
				Source:          src,
				Now:             func() time.Time { return now },
				RefreshInterval: 5 * time.Minute,
			})
			cred, err := c.Identity(t.Context(), claudeTarget, IntentExplicit)
			requireNoError(t, err)
			return c, cred, releaseFirst, &callCount
		}

		for _, tc := range []struct {
			name       string
			invalidate func(*ProxyCollector, Target)
		}{
			{
				name:       "Should discard in-flight cache write on ForgetTarget",
				invalidate: func(c *ProxyCollector, target Target) { c.ForgetTarget(target) },
			},
			{
				name:       "Should discard in-flight cache write on ClearCredentials",
				invalidate: func(c *ProxyCollector, _ Target) { c.ClearCredentials("claude") },
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					c, cred, releaseFirst, callCount := newInvalidationFixture(t)
					var firstSnap Snapshot
					var firstErr error
					var wg sync.WaitGroup
					wg.Go(func() {
						firstSnap, firstErr = c.Collect(t.Context(), claudeTarget, IntentExplicit, cred)
					})
					synctest.Wait()
					requireEqual(t, int32(1), callCount.Load())

					tc.invalidate(c, claudeTarget)
					close(releaseFirst)
					wg.Wait()
					requireNoError(t, firstErr)
					requireEqual(t, 0, len(firstSnap.Accounts[0].Windows))

					c.mu.Lock()
					cacheLen := len(c.cache)
					c.mu.Unlock()
					requireEqual(t, 0, cacheLen)

					nextSnap, err := c.Collect(t.Context(), claudeTarget, IntentBackground, cred)
					requireNoError(t, err)
					requireEqual(t, int32(2), callCount.Load())
					requireEqual(t, 12.0, *nextSnap.Accounts[0].Windows[0].UsedPercent)
				})

				synctest.Test(t, func(t *testing.T) {
					c, cred, releaseFirst, callCount := newInvalidationFixture(t)
					var firstErr, secondErr error
					var secondSnap Snapshot
					var wg sync.WaitGroup
					wg.Go(func() {
						_, firstErr = c.Collect(t.Context(), claudeTarget, IntentExplicit, cred)
					})
					synctest.Wait()
					requireEqual(t, int32(1), callCount.Load())

					wg.Go(func() {
						secondSnap, secondErr = c.Collect(t.Context(), claudeTarget, IntentExplicit, cred)
					})
					synctest.Wait()
					requireEqual(t, int32(1), callCount.Load())

					tc.invalidate(c, claudeTarget)
					close(releaseFirst)
					wg.Wait()

					requireNoError(t, firstErr)
					requireNoError(t, secondErr)
					requireEqual(t, int32(2), callCount.Load())
					requireEqual(t, 12.0, *secondSnap.Accounts[0].Windows[0].UsedPercent)
				})
			})
		}
	})

	t.Run(
		"Should match exact model identities, retain expired quota blocks, and aggregate block reset times",
		func(t *testing.T) {
			t.Parallel()
			twoHours := now.Add(2 * time.Hour)
			tenMinutes := now.Add(10 * time.Minute)
			expired := now.Add(-5 * time.Minute)

			baseWindows := func() []Window {
				return []Window{
					{ID: "session", Label: "Session", Kind: WindowKindSession, UsedPercent: new(20.0)},
					{
						ID:          "model:gpt-5:session",
						Label:       "Session · gpt-5",
						Kind:        WindowKindModel,
						UsedPercent: new(15.0),
					},
					{
						ID:          "model:gpt-5-mini:session",
						Label:       "Session · gpt-5-mini",
						Kind:        WindowKindModel,
						UsedPercent: new(25.0),
					},
					{ID: "weekly_opus", Label: "Weekly · Opus", Kind: WindowKindModel, UsedPercent: new(30.0)},
					{
						ID:          "model:sonnet:weekly",
						Label:       "Weekly · Sonnet",
						Kind:        WindowKindModel,
						UsedPercent: new(35.0),
					},
				}
			}

			// Exact matching for non-Claude (gpt-5 must not touch gpt-5-mini); full model ID segment matching for Claude.
			matched := applyProxyBlocks(baseWindows(), []ProxyAccountBlock{
				{Model: "gpt-5", Quota: true, RetryAt: &twoHours},
				{Model: "gpt-5", Quota: true, RetryAt: &tenMinutes},
				{Model: "claude-opus-5-6", Quota: true, RetryAt: &tenMinutes},
				{Model: "claude-sonnet-5-6", Quota: true, RetryAt: &twoHours},
			}, now)
			requireEqual(t, 20.0, *matched[0].UsedPercent)
			requireEqual(t, 100.0, *matched[1].UsedPercent)
			requireEqual(t, true, matched[1].ResetsAt != nil && matched[1].ResetsAt.Equal(twoHours))
			requireEqual(t, 25.0, *matched[2].UsedPercent)
			requireEqual(t, (*time.Time)(nil), matched[2].ResetsAt)
			requireEqual(t, 100.0, *matched[3].UsedPercent)
			requireEqual(t, true, matched[3].ResetsAt != nil && matched[3].ResetsAt.Equal(tenMinutes))
			requireEqual(t, 100.0, *matched[4].UsedPercent)
			requireEqual(t, true, matched[4].ResetsAt != nil && matched[4].ResetsAt.Equal(twoHours))

			// Order independence and unknown-retry precedence on account-wide blocks.
			ordered := applyProxyBlocks(baseWindows(), []ProxyAccountBlock{
				{Quota: true, RetryAt: &tenMinutes},
				{Quota: true, RetryAt: &twoHours},
			}, now)
			requireEqual(t, 100.0, *ordered[0].UsedPercent)
			requireEqual(t, true, ordered[0].ResetsAt != nil && ordered[0].ResetsAt.Equal(twoHours))

			unknown := applyProxyBlocks(baseWindows(), []ProxyAccountBlock{
				{Quota: true, RetryAt: &twoHours},
				{Quota: true, RetryAt: nil},
			}, now)
			requireEqual(t, 100.0, *unknown[0].UsedPercent)
			requireEqual(t, (*time.Time)(nil), unknown[0].ResetsAt)

			// Expired quota block stays active with unknown reset until source removes it.
			retained := applyProxyBlocks(baseWindows(), []ProxyAccountBlock{
				{Model: "gpt-5", Quota: true, RetryAt: &expired},
			}, now)
			requireEqual(t, 100.0, *retained[1].UsedPercent)
			requireEqual(t, (*time.Time)(nil), retained[1].ResetsAt)
		},
	)

	t.Run(
		"Should compute waiting availability from account-wide latest reset and preserve alternative-model semantics",
		func(t *testing.T) {
			t.Parallel()
			oneHour := now.Add(time.Hour)
			threeHours := now.Add(3 * time.Hour)
			tomorrow := now.Add(24 * time.Hour)

			// Both exhausted account-wide windows must reset -> pick later reset (tomorrow).
			bothAccountWide := exhaustedAvailableAt([]Window{
				{ID: "session", Kind: WindowKindSession, UsedPercent: new(100.0), ResetsAt: &oneHour},
				{ID: "weekly", Kind: WindowKindWeekly, UsedPercent: new(100.0), ResetsAt: &tomorrow},
			}, now)
			requireEqual(t, true, bothAccountWide != nil && bothAccountWide.Equal(tomorrow))

			// Unknown reset on an exhausted account-wide limit yields unknown (nil).
			unknownAccountWide := exhaustedAvailableAt([]Window{
				{ID: "session", Kind: WindowKindSession, UsedPercent: new(100.0), ResetsAt: &oneHour},
				{ID: "weekly", Kind: WindowKindWeekly, UsedPercent: new(100.0), ResetsAt: nil},
			}, now)
			requireEqual(t, (*time.Time)(nil), unknownAccountWide)

			// Alternative model still open -> do not report exhausted delay from one model.
			alternativeOpen := exhaustedAvailableAt([]Window{
				{ID: "session", Kind: WindowKindSession, UsedPercent: new(20.0), ResetsAt: &oneHour},
				{ID: "weekly_opus", Kind: WindowKindModel, UsedPercent: new(100.0), ResetsAt: &threeHours},
				{ID: "model:sonnet:weekly", Kind: WindowKindModel, UsedPercent: new(40.0), ResetsAt: &tomorrow},
			}, now)
			requireEqual(t, (*time.Time)(nil), alternativeOpen)

			// All alternative models exhausted -> reopen when the earliest model resets.
			allModelsExhausted := exhaustedAvailableAt([]Window{
				{ID: "session", Kind: WindowKindSession, UsedPercent: new(20.0), ResetsAt: &oneHour},
				{ID: "weekly_opus", Kind: WindowKindModel, UsedPercent: new(100.0), ResetsAt: &threeHours},
				{ID: "model:sonnet:weekly", Kind: WindowKindModel, UsedPercent: new(100.0), ResetsAt: &oneHour},
			}, now)
			requireEqual(t, true, allModelsExhausted != nil && allModelsExhausted.Equal(oneHour))
		},
	)

	t.Run(
		"Should allow Antigravity model-only fallback after non-429 summary failures and keep 429 cooldown",
		func(t *testing.T) {
			t.Parallel()
			var summaryStatus atomic.Int32
			summaryStatus.Store(http.StatusServiceUnavailable)
			var modelCalls atomic.Int32
			src := &fakeProxySource{
				status: ProxyStatus{
					Enabled:          true,
					BaseURL:          "http://127.0.0.1:8317",
					State:            "connected",
					HasManagementKey: true,
				},
				pools:  map[string]ProxyPool{"agy": {State: PoolStateOpen, Total: 1, Available: 1}},
				routed: map[string]bool{"agy": true},
				accounts: map[string][]ProxyAccount{
					"agy": {{ID: "agy-1", Family: "agy", Label: "agy@example.test", State: PoolAccountAvailable}},
				},
				readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
					return ProxyUpstreamResponse{StatusCode: int(summaryStatus.Load())}, nil
				},
				readAgyModels: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
					modelCalls.Add(1)
					return ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body: []byte(
							`{"models":{"gemini-2.5-pro":{"displayName":"Gemini 2.5 Pro",` +
								`"modelProvider":"MODEL_PROVIDER_GOOGLE","quotaInfo":{"remainingFraction":0.3}}}}`,
						),
					}, nil
				},
			}
			collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
			target := Target{
				ProviderID:   "agy",
				CollectorID:  ProviderProxyCollectorID,
				ProviderName: "Google Antigravity",
			}
			cred, err := collector.Identity(t.Context(), target, IntentExplicit)
			requireNoError(t, err)

			snap, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
			requireNoError(t, err)
			requireEqual(t, int32(1), modelCalls.Load())
			requireEqual(t, 1, len(snap.Accounts))
			requireEqual(t, true, snap.Accounts[0].Error == nil)
			requireEqual(t, 1, len(snap.Accounts[0].Windows))
			requireEqual(t, 70.0, *snap.Accounts[0].Windows[0].UsedPercent)

			// 429 on summary must preserve rate-limit cooldown without falling back to models.
			summaryStatus.Store(http.StatusTooManyRequests)
			rateSnap, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
			requireNoError(t, err)
			requireEqual(t, int32(1), modelCalls.Load())
			requireEqual(t, true, rateSnap.Accounts[0].Error != nil)
			requireEqual(t, ErrorCodeProviderRateLimited, rateSnap.Accounts[0].Error.Code)
		},
	)

	t.Run(
		"Should enforce account cooldown when Antigravity model lookup returns 429",
		func(t *testing.T) {
			t.Parallel()
			validSummary := []byte(
				`{"buckets":[{"bucketId":"claude_5h","displayName":"Claude","window":"5h","remainingFraction":0.6}]}`,
			)
			for _, tc := range []struct {
				name               string
				summaryResp        ProxyUpstreamResponse
				wantInitialWindows int
				wantInitialErr     bool
			}{
				{
					name:               "Should enforce cooldown after summary 500 then models 429",
					summaryResp:        ProxyUpstreamResponse{StatusCode: http.StatusInternalServerError},
					wantInitialWindows: 0,
					wantInitialErr:     true,
				},
				{
					name: "Should enforce cooldown after malformed summary then models 429",
					summaryResp: ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body:       []byte(`{"buckets":invalid}`),
					},
					wantInitialWindows: 0,
					wantInitialErr:     true,
				},
				{
					name: "Should keep valid summary windows and enforce cooldown when models returns 429",
					summaryResp: ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body:       validSummary,
					},
					wantInitialWindows: 1,
					wantInitialErr:     false,
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					var (
						mu           sync.Mutex
						current      = now
						summaryCalls int
						modelCalls   int
					)
					src := &fakeProxySource{
						status: ProxyStatus{
							Enabled:          true,
							BaseURL:          "http://127.0.0.1:8317",
							State:            "connected",
							HasManagementKey: true,
						},
						pools:  map[string]ProxyPool{"agy": {State: PoolStateOpen, Total: 1, Available: 1}},
						routed: map[string]bool{"agy": true},
						accounts: map[string][]ProxyAccount{
							"agy": {
								{ID: "agy-1", Family: "agy", Label: "agy@example.test", State: PoolAccountAvailable},
							},
						},
						readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
							mu.Lock()
							summaryCalls++
							mu.Unlock()
							return tc.summaryResp, nil
						},
						readAgyModels: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
							mu.Lock()
							modelCalls++
							mu.Unlock()
							return ProxyUpstreamResponse{StatusCode: http.StatusTooManyRequests}, nil
						},
					}
					collector := NewProxyCollector(ProxyCollectorOptions{
						Source:          src,
						Now:             func() time.Time { mu.Lock(); defer mu.Unlock(); return current },
						RefreshInterval: time.Minute,
					})
					target := Target{
						ProviderID:   "agy",
						CollectorID:  ProviderProxyCollectorID,
						ProviderName: "Google Antigravity",
					}
					cred, err := collector.Identity(t.Context(), target, IntentExplicit)
					requireNoError(t, err)

					first, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
					requireNoError(t, err)
					requireEqual(t, 1, len(first.Accounts))
					requireEqual(t, tc.wantInitialWindows, len(first.Accounts[0].Windows))
					if tc.wantInitialWindows > 0 {
						requireEqual(t, 40.0, *first.Accounts[0].Windows[0].UsedPercent)
					}
					if tc.wantInitialErr {
						requireEqual(t, true, first.Accounts[0].Error != nil)
						requireEqual(t, ErrorCodeProviderRateLimited, first.Accounts[0].Error.Code)
					} else {
						requireEqual(t, true, first.Accounts[0].Error == nil)
					}

					// Advance past RefreshInterval (1m) while still inside rateLimitFloor (5m) cooldown.
					mu.Lock()
					current = current.Add(2 * time.Minute)
					mu.Unlock()
					second, err := collector.Collect(t.Context(), target, IntentBackground, cred)
					requireNoError(t, err)
					mu.Lock()
					gotSummaryCalls := summaryCalls
					gotModelCalls := modelCalls
					mu.Unlock()
					requireEqual(t, 1, gotSummaryCalls)
					requireEqual(t, 1, gotModelCalls)
					requireEqual(t, tc.wantInitialWindows, len(second.Accounts[0].Windows))
					if tc.wantInitialWindows > 0 {
						requireEqual(t, 40.0, *second.Accounts[0].Windows[0].UsedPercent)
					}
					requireEqual(t, true, second.Accounts[0].Error != nil)
					requireEqual(t, ErrorCodeProviderRateLimited, second.Accounts[0].Error.Code)

					// Once cooldown expires, background collection reads upstream again.
					mu.Lock()
					current = current.Add(rateLimitFloor)
					mu.Unlock()
					_, err = collector.Collect(t.Context(), target, IntentBackground, cred)
					requireNoError(t, err)
					mu.Lock()
					gotSummaryCalls = summaryCalls
					gotModelCalls = modelCalls
					mu.Unlock()
					requireEqual(t, 2, gotSummaryCalls)
					requireEqual(t, 2, gotModelCalls)
				})
			}
		},
	)

	t.Run("Should republish pool changes that arrive during an active collection", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			clock := fixtureClock(t)
			releaseRead := make(chan struct{})
			var reads atomic.Int32
			src := &fakeProxySource{
				status: ProxyStatus{
					Enabled:          true,
					BaseURL:          "http://127.0.0.1:8317",
					State:            "connected",
					HasManagementKey: true,
				},
				pools:  map[string]ProxyPool{"claude": {State: PoolStateOpen, Total: 2, Available: 2}},
				routed: map[string]bool{"claude": true},
				accounts: map[string][]ProxyAccount{
					"claude": {
						{ID: "a1", Family: "claude", Label: "one@example.test", State: PoolAccountAvailable},
						{ID: "a2", Family: "claude", Label: "two@example.test", State: PoolAccountAvailable},
					},
				},
				readUsage: func(ctx context.Context, _ ProxyAccount) (ProxyUpstreamResponse, error) {
					if reads.Add(1) == 1 {
						select {
						case <-releaseRead:
						case <-ctx.Done():
							return ProxyUpstreamResponse{}, ctx.Err()
						}
					}
					return ProxyUpstreamResponse{
						StatusCode: http.StatusOK,
						Body:       []byte(`{"five_hour":{"utilization":25}}`),
					}, nil
				},
			}
			collector := NewProxyCollector(ProxyCollectorOptions{
				Source:          src,
				Now:             clock.Now,
				RefreshInterval: time.Hour,
			})
			catalog := &TargetCatalog{}
			catalog.Replace("default", []Target{{
				ProfileID:        "default",
				ProviderID:       "claude",
				CollectorID:      ProviderProxyCollectorID,
				ProviderName:     "Claude Code",
				RouteFingerprint: "proxy-fp-live",
			}})
			manager := NewService(Options{
				Resolver:        catalog,
				Collectors:      Registry{ProviderProxyCollectorID: collector},
				Clock:           clock,
				RefreshInterval: time.Hour,
			})
			t.Cleanup(func() {
				if shutdownErr := manager.Shutdown(context.Background()); shutdownErr != nil {
					t.Errorf("manager.Shutdown() error = %v", shutdownErr)
				}
			})

			var (
				refreshEnv Envelope
				refreshErr error
				wg         sync.WaitGroup
			)
			wg.Go(func() {
				refreshEnv, refreshErr = manager.Refresh(t.Context(), RefreshRequest{
					ProfileID: "default",
					Intent:    IntentBackground,
					Wait:      5 * time.Second,
				})
			})
			synctest.Wait()

			// Pool changes while the initial collection is still blocked in ReadUsage.
			src.mu.Lock()
			src.pools["claude"] = ProxyPool{State: PoolStateOpen, Total: 2, Available: 1}
			src.accounts["claude"][1].State = PoolAccountWaiting
			src.mu.Unlock()
			manager.NotifyCollectorSourceChanged(t.Context(), ProviderProxyCollectorID, "claude")

			close(releaseRead)
			wg.Wait()
			requireNoError(t, refreshErr)
			requireEqual(t, 1, len(refreshEnv.Targets))
			requireEqual(t, StatusOK, refreshEnv.Targets[0].Status)
			requireEqual(t, 1, refreshEnv.Targets[0].Pool.AccountsAvailable)
			requireEqual(t, "1 of 2 available", refreshEnv.Targets[0].Windows[0].Label)
		})
	})

	t.Run("Should show a Codex refusal on the windows and keep the proxy-owned state", func(t *testing.T) {
		t.Parallel()
		reset := now.Add(2 * time.Hour).UTC()
		returnAt := now.Add(3 * time.Hour).UTC()
		session := func(percent float64) string {
			return fmt.Sprintf(`"primary_window":{"used_percent":%g,"reset_at":%d}`, percent, reset.Unix())
		}
		weekly := func(percent float64) string {
			return fmt.Sprintf(`"secondary_window":{"used_percent":%g,"reset_at":%d}`, percent, reset.Unix())
		}
		type wantWindow struct {
			id       string
			percent  float64
			hasReset bool
		}
		for _, tc := range []struct {
			name        string
			body        string
			state       PoolAccountState
			availableAt *time.Time
			want        []wantWindow
		}{
			{
				name:  "Should show no quota when Codex returns allowed false",
				body:  `{"rate_limit":{"allowed":false,` + session(50) + `,` + weekly(30) + `}}`,
				state: PoolAccountAvailable,
				want:  []wantWindow{{"session", 100, false}, {"weekly", 30, true}},
			},
			{
				name:  "Should show no quota when Codex returns limit_reached true",
				body:  `{"rate_limit":{"allowed":true,"limit_reached":true,` + session(50) + `}}`,
				state: PoolAccountAvailable,
				want:  []wantWindow{{"session", 100, false}},
			},
			{
				name:  "Should keep the numbers when a window at its limit explains the refusal",
				body:  `{"rate_limit":{"allowed":false,` + session(50) + `,` + weekly(100) + `}}`,
				state: PoolAccountAvailable,
				want:  []wantWindow{{"session", 50, true}, {"weekly", 100, true}},
			},
			{
				name: "Should show no quota for the one model that Codex refuses",
				body: `{"rate_limit":{"allowed":true,` + session(20) + `},"additional_rate_limits":[` +
					`{"limit_name":"GPT-5","rate_limit":{"allowed":false,` + session(10) + `}},` +
					`{"limit_name":"GPT-6","rate_limit":{"allowed":true,` + session(40) + `}}]}`,
				state: PoolAccountAvailable,
				want: []wantWindow{
					{"session", 20, true},
					{"model:gpt-5:session", 100, false},
					{"model:gpt-6:session", 40, true},
				},
			},
			{
				name:        "Should keep the return time that the proxy gives a waiting account",
				body:        `{"rate_limit":{"allowed":false,` + session(50) + `}}`,
				state:       PoolAccountWaiting,
				availableAt: &returnAt,
				want:        []wantWindow{{"session", 100, false}},
			},
			{
				name:  "Should keep the numbers without a refusal",
				body:  `{"rate_limit":{"allowed":true,"limit_reached":false,` + session(50) + `}}`,
				state: PoolAccountAvailable,
				want:  []wantWindow{{"session", 50, true}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				pool := ProxyPool{State: PoolStateOpen, Total: 1, Available: 1}
				if tc.state == PoolAccountWaiting {
					pool = ProxyPool{State: PoolStateWaiting, Total: 1}
				}
				src := &fakeProxySource{
					status: ProxyStatus{
						Enabled:          true,
						BaseURL:          "http://127.0.0.1:8317",
						State:            "connected",
						HasManagementKey: true,
					},
					pools:  map[string]ProxyPool{"codex": pool},
					routed: map[string]bool{"codex": true},
					accounts: map[string][]ProxyAccount{
						"codex": {{
							ID:          "c1",
							Family:      "codex",
							Label:       "codex@example.test",
							State:       tc.state,
							AvailableAt: tc.availableAt,
						}},
					},
					readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
						return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: []byte(tc.body)}, nil
					},
				}
				collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
				target := Target{ProviderID: "codex", CollectorID: ProviderProxyCollectorID, ProviderName: "Codex"}
				cred, err := collector.Identity(t.Context(), target, IntentExplicit)
				requireNoError(t, err)
				snap, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
				requireNoError(t, err)
				requireEqual(t, 1, len(snap.Accounts))
				account := snap.Accounts[0]
				requireEqual(t, tc.state, account.State)
				requireEqual(t, tc.availableAt == nil, account.AvailableAt == nil)
				if tc.availableAt != nil {
					requireEqual(t, true, account.AvailableAt.Equal(*tc.availableAt))
				}
				requireEqual(t, pool.Available, snap.Pool.AccountsAvailable)
				requireEqual(t, (*UsageError)(nil), account.Error)
				got := make([]wantWindow, 0, len(account.Windows))
				for _, window := range account.Windows {
					got = append(got, wantWindow{window.ID, *window.UsedPercent, window.ResetsAt != nil})
				}
				if !slices.Equal(tc.want, got) {
					t.Fatalf("windows = %+v, want %+v", got, tc.want)
				}
			})
		}
	})

	t.Run("Should preserve later or unknown reset when overlaying blocks on exhausted windows", func(t *testing.T) {
		t.Parallel()
		fiveMinutes := now.Add(5 * time.Minute)
		twentyFourHours := now.Add(24 * time.Hour)

		shorterBlock := applyProxyBlocks([]Window{{
			ID:          "session",
			Kind:        WindowKindSession,
			UsedPercent: new(100.0),
			ResetsAt:    &twentyFourHours,
		}}, []ProxyAccountBlock{{Quota: true, RetryAt: &fiveMinutes}}, now)
		requireEqual(t, true, shorterBlock[0].ResetsAt != nil && shorterBlock[0].ResetsAt.Equal(twentyFourHours))

		laterBlock := applyProxyBlocks([]Window{{
			ID:          "session",
			Kind:        WindowKindSession,
			UsedPercent: new(100.0),
			ResetsAt:    &fiveMinutes,
		}}, []ProxyAccountBlock{{Quota: true, RetryAt: &twentyFourHours}}, now)
		requireEqual(t, true, laterBlock[0].ResetsAt != nil && laterBlock[0].ResetsAt.Equal(twentyFourHours))

		unknownOrig := applyProxyBlocks([]Window{{
			ID:          "session",
			Kind:        WindowKindSession,
			UsedPercent: new(100.0),
			ResetsAt:    nil,
		}}, []ProxyAccountBlock{{Quota: true, RetryAt: &fiveMinutes}}, now)
		requireEqual(t, (*time.Time)(nil), unknownOrig[0].ResetsAt)

		unknownBlock := applyProxyBlocks([]Window{{
			ID:          "session",
			Kind:        WindowKindSession,
			UsedPercent: new(100.0),
			ResetsAt:    &twentyFourHours,
		}}, []ProxyAccountBlock{{Quota: true, RetryAt: nil}}, now)
		requireEqual(t, (*time.Time)(nil), unknownBlock[0].ResetsAt)
	})

	t.Run(
		"Should keep AvailableAt nil for model-only accounts under an unknown credential-wide block",
		func(t *testing.T) {
			t.Parallel()
			oneHour := now.Add(time.Hour)
			twoHours := now.Add(2 * time.Hour)
			modelsBody := []byte(`{"models":{` +
				`"gemini-2.5-pro":{"quotaInfo":{"remainingFraction":0,"resetTime":"` + oneHour.Format(time.RFC3339) + `"}},` +
				`"gemini-2.5-flash":{"quotaInfo":{"remainingFraction":0,"resetTime":"` + twoHours.Format(time.RFC3339) + `"}}` +
				`}}`)

			runCase := func(t *testing.T, blocks []ProxyAccountBlock) Snapshot {
				t.Helper()
				src := &fakeProxySource{
					status: ProxyStatus{
						Enabled:          true,
						BaseURL:          "http://127.0.0.1:8317",
						State:            "connected",
						HasManagementKey: true,
					},
					pools:  map[string]ProxyPool{"agy": {State: PoolStateWaiting, Total: 1, Available: 0}},
					routed: map[string]bool{"agy": true},
					accounts: map[string][]ProxyAccount{
						"agy": {{
							ID:     "agy-1",
							Family: "agy",
							Label:  "agy@example.test",
							State:  PoolAccountWaiting,
							Blocks: blocks,
						}},
					},
					readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
						return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: []byte(`{}`)}, nil
					},
					readAgyModels: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
						return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: modelsBody}, nil
					},
				}
				collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
				target := Target{
					ProviderID:   "agy",
					CollectorID:  ProviderProxyCollectorID,
					ProviderName: "Google Antigravity",
				}
				cred, err := collector.Identity(t.Context(), target, IntentExplicit)
				requireNoError(t, err)
				snap, err := collector.Collect(t.Context(), target, IntentExplicit, cred)
				requireNoError(t, err)
				return snap
			}

			t.Run("Should keep availability unknown with an unknown credential-wide block", func(t *testing.T) {
				t.Parallel()
				snap := runCase(t, []ProxyAccountBlock{{Quota: true, RetryAt: nil}})
				requireEqual(t, 1, len(snap.Accounts))
				requireEqual(t, (*time.Time)(nil), snap.Accounts[0].AvailableAt)
				requireEqual(t, (*time.Time)(nil), snap.Pool.ReopensAt)
			})

			t.Run(
				"Should report earliest model reset when no unknown credential-wide block exists",
				func(t *testing.T) {
					t.Parallel()
					snap := runCase(t, nil)
					requireEqual(t, 1, len(snap.Accounts))
					requireEqual(
						t,
						true,
						snap.Accounts[0].AvailableAt != nil && snap.Accounts[0].AvailableAt.Equal(oneHour),
					)
					requireEqual(t, true, snap.Pool.ReopensAt != nil && snap.Pool.ReopensAt.Equal(oneHour))
				},
			)
		},
	)

	t.Run("Should only reduce Antigravity models budget when summary contains usable windows", func(t *testing.T) {
		t.Parallel()
		modelsBody := []byte(`{"models":{"gemini-2.5-pro":{"quotaInfo":{"remainingFraction":0.5}}}}`)
		for _, tc := range []struct {
			name        string
			summaryBody string
			wantReduced bool
		}{
			{
				name:        "Should keep full remaining budget for empty JSON summary",
				summaryBody: `{}`,
				wantReduced: false,
			},
			{
				name:        "Should reduce remaining budget when summary has usable windows",
				summaryBody: `{"buckets":[{"bucketId":"b1","window":"5h","remainingFraction":0.5}]}`,
				wantReduced: true,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				callerDeadline := time.Now().Add(10 * time.Second)
				ctx, cancel := context.WithDeadline(t.Context(), callerDeadline)
				defer cancel()

				var seenDeadline time.Time
				var hasDeadline bool
				src := &fakeProxySource{
					status: ProxyStatus{
						Enabled:          true,
						BaseURL:          "http://127.0.0.1:8317",
						State:            "connected",
						HasManagementKey: true,
					},
					pools:  map[string]ProxyPool{"agy": {State: PoolStateOpen, Total: 1, Available: 1}},
					routed: map[string]bool{"agy": true},
					accounts: map[string][]ProxyAccount{
						"agy": {{
							ID:     "agy-1",
							Family: "agy",
							Label:  "agy@example.test",
							State:  PoolAccountAvailable,
						}},
					},
					readUsage: func(context.Context, ProxyAccount) (ProxyUpstreamResponse, error) {
						return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: []byte(tc.summaryBody)}, nil
					},
					readAgyModels: func(callCtx context.Context, _ ProxyAccount) (ProxyUpstreamResponse, error) {
						seenDeadline, hasDeadline = callCtx.Deadline()
						return ProxyUpstreamResponse{StatusCode: http.StatusOK, Body: modelsBody}, nil
					},
				}
				collector := NewProxyCollector(ProxyCollectorOptions{Source: src, Now: func() time.Time { return now }})
				target := Target{
					ProviderID:   "agy",
					CollectorID:  ProviderProxyCollectorID,
					ProviderName: "Google Antigravity",
				}
				cred, err := collector.Identity(ctx, target, IntentExplicit)
				requireNoError(t, err)
				snap, err := collector.Collect(ctx, target, IntentExplicit, cred)
				requireNoError(t, err)
				requireEqual(t, 1, len(snap.Accounts))
				requireEqual(t, true, hasDeadline)
				if tc.wantReduced {
					if !seenDeadline.Before(callerDeadline) {
						t.Fatalf(
							"models deadline %v was not reduced below caller deadline %v",
							seenDeadline,
							callerDeadline,
						)
					}
				} else if !seenDeadline.Equal(callerDeadline) {
					t.Fatalf("models deadline = %v, want full caller deadline %v", seenDeadline, callerDeadline)
				}
			})
		}
	})
}
