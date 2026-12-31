//go:build integration

package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
)

type lockedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedLogBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.buf.Bytes())
}

// Invariant: routed provider sessions deliver providers/set before session creation across create,
// resume, fork, and subagent lifecycles, fail closed when the proxy breaks, and never leak keys.
// Owner: daemon provider proxy wiring, ACP driver, and session manager (IT-001).
func TestProviderProxyRoutingEndToEnd(t *testing.T) {
	t.Run(
		"Should route create resume fork and subagent turns through the proxy without leaking secrets [IT-001]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			home := testHomePaths(t)

			const testClaudeModel = "claude-sonnet-5"

			fixture := acpmock.Fixture{
				Version: acpmock.FixtureVersion,
				Agents: []acpmock.AgentFixture{{
					Name:                "claude-proxy",
					Provider:            "claude",
					Model:               testClaudeModel,
					Permissions:         "approve-all",
					Prompt:              "You are a routed Claude test agent.",
					ProvidersCapability: true,
					ForkSession:         true,
					ProxyVerifyPath:     "/v1/messages",
					ConfigOptions: []acpmock.SessionConfigOptionFixture{
						{
							ID:       "model",
							Name:     "Model",
							Category: "model",
							Current:  testClaudeModel,
							Values: []acpmock.SessionConfigOptionValueFixture{
								{Value: testClaudeModel, Label: "Claude Sonnet 5"},
							},
						},
						{
							ID:       "effort",
							Name:     "Effort",
							Category: "thought_level",
							Current:  "high",
							Values: []acpmock.SessionConfigOptionValueFixture{
								{Value: "high", Label: "High"},
							},
						},
					},
					Turns: []acpmock.TurnFixture{{
						Name:  "routed-turn",
						Match: acpmock.TurnMatch{UserTextContains: "turn"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "ok"}},
					}},
				}},
			}
			fixtureBytes, err := json.Marshal(fixture)
			if err != nil {
				t.Fatal(err)
			}
			fixturePath := filepath.Join(t.TempDir(), "provider_proxy_fixture.json")
			if err := os.WriteFile(fixturePath, fixtureBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			registration, err := acpmock.Register(home, acpmock.RegisterOptions{
				FixturePath:  fixturePath,
				FixtureAgent: "claude-proxy",
				AgentName:    "claude-proxy",
				ProviderName: "claude",
			})
			if err != nil {
				t.Fatal(err)
			}

			cfg := e2etest.SeedConfig(t, home, e2etest.ConfigSeedOptions{
				SocketPath: home.DaemonSocket,
				Providers: map[string]compozyconfig.ProviderConfig{
					"claude": {
						Command:       registration.Command,
						DisplayName:   "Claude",
						Harness:       compozyconfig.ProviderHarnessACP,
						AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
						AuthStatusCmd: "false",
						AuthLoginCmd:  "claude auth login",
						Models: compozyconfig.ProviderModelsConfig{
							Default: testClaudeModel,
							Reasoning: compozyconfig.ProviderReasoningConfig{
								Apply: compozyconfig.ReasoningApplyACPOption,
							},
						},
					},
				},
				Mutate: func(cfg *compozyconfig.Config) {
					cfg.Automation.Enabled = false
					cfg.Roles.AutoTitle.Enabled = false
					cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
					cfg.ProviderUsage.Enabled = false
				},
			})

			var logBuf lockedLogBuffer
			d := newTestDaemon(t, home, &cfg)
			d.logger = slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			if err := d.boot(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := d.Shutdown(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})

			upstream := proxytest.New(t)
			upstream.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body:   `{"data":[{"id":"claude-sonnet-5","owned_by":"anthropic"}]}`,
			})
			upstream.Set("/v1/messages", proxytest.Response{Status: 200, Body: `{"ok":true}`})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"claude","name":"claude-acct","auth_index":"fixture-index","id_token":{"chatgpt_account_id":"fixture-private"}}]}`,
			})

			status, err := d.providerUsage.proxy.Connect(ctx, providerproxy.ConnectRequest{
				BaseURL:       upstream.URL,
				ClientKey:     upstream.ClientKey,
				ManagementKey: upstream.ManagementKey,
				Providers:     map[string]string{"claude": "automatic"},
			})
			if err != nil {
				t.Fatalf("proxy.Connect() error = %v", err)
			}
			if status.State != "connected" {
				t.Fatalf("proxy state = %q, want connected", status.State)
			}

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, filepath.Join(t.TempDir(), "workspace"))
			manager := d.sessions.(*session.Manager)

			runPrompt := func(sessionID, text string) {
				t.Helper()
				events, promptErr := manager.Prompt(ctx, sessionID, text)
				if promptErr != nil {
					t.Fatalf("Prompt(%q, %q) error = %v", sessionID, text, promptErr)
				}
				for ev := range events {
					if ev.Type == acp.EventTypeError {
						t.Fatalf("Prompt(%q, %q) emitted error event: %v", sessionID, text, ev.Error)
					}
				}
			}

			// 1. Create + Prompt
			created, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: registration.AgentName,
				Workspace: workspace.ID,
				Type:      session.SessionTypeUser,
			})
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if got := created.Info().ProviderRoute; got != session.ProviderRouteProxy {
				t.Fatalf("created ProviderRoute = %q, want %q", got, session.ProviderRouteProxy)
			}
			runPrompt(created.ID, "create turn")
			if hits := upstream.Hits("/v1/messages"); hits != 1 {
				t.Fatalf("proxy /v1/messages hits after create = %d, want 1", hits)
			}

			// 2. Resume + Prompt
			if err := manager.Stop(ctx, created.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			resumed, err := manager.Resume(ctx, created.ID)
			if err != nil {
				t.Fatalf("Resume() error = %v", err)
			}
			if got := resumed.Info().ProviderRoute; got != session.ProviderRouteProxy {
				t.Fatalf("resumed ProviderRoute = %q, want %q", got, session.ProviderRouteProxy)
			}
			runPrompt(resumed.ID, "resume turn")
			if hits := upstream.Hits("/v1/messages"); hits != 2 {
				t.Fatalf("proxy /v1/messages hits after resume = %d, want 2", hits)
			}

			// 3. Fork + Prompt
			forked, err := manager.ForkSession(ctx, session.ForkSessionOpts{
				SourceSessionID: created.ID,
				WorkspaceID:     workspace.ID,
				IdempotencyKey:  "fork-proxy-it001",
			})
			if err != nil {
				t.Fatalf("ForkSession() error = %v", err)
			}
			if forked.Child == nil {
				t.Fatal("ForkSession() returned nil child")
			}
			runPrompt(forked.Child.ID, "fork turn")
			forkedLive, ok := manager.Get(forked.Child.ID)
			if !ok {
				t.Fatalf("manager.Get(%q) = false, want active forked session", forked.Child.ID)
			}
			if got := forkedLive.Info().ProviderRoute; got != session.ProviderRouteProxy {
				t.Fatalf("forked ProviderRoute = %q, want %q", got, session.ProviderRouteProxy)
			}
			if hits := upstream.Hits("/v1/messages"); hits != 3 {
				t.Fatalf("proxy /v1/messages hits after fork = %d, want 3", hits)
			}

			// 4. Subagent / child session + Prompt
			// Send the child prompt with the parent session as its origin so the child's
			// single reply counts as answering its creator and does not trigger an early-stop
			// supervision wake back onto created.ID (which would add a fifth /v1/messages hit).
			child, err := manager.Spawn(ctx, &session.SpawnOpts{
				ParentSessionID:  created.ID,
				AgentName:        registration.AgentName,
				Workspace:        workspace.ID,
				TTL:              5 * time.Minute,
				NotifyCreatorSet: true,
				NotifyCreator:    false,
			})
			if err != nil {
				t.Fatalf("Spawn() error = %v", err)
			}
			if got := child.Info().ProviderRoute; got != session.ProviderRouteProxy {
				t.Fatalf("child ProviderRoute = %q, want %q", got, session.ProviderRouteProxy)
			}
			childEvents, err := manager.PromptWithOpts(ctx, child.ID, session.PromptOpts{
				Message:    "child turn",
				TurnSource: session.TurnSourceUser,
				PromptMeta: acp.PromptMeta{
					Origin: &acp.PromptOriginMeta{
						Kind:        acp.PromptOriginKindSession,
						SessionID:   created.ID,
						WorkspaceID: workspace.ID,
						Hop:         1,
					},
				},
			})
			if err != nil {
				t.Fatalf("PromptWithOpts(%q) error = %v", child.ID, err)
			}
			for ev := range childEvents {
				if ev.Type == acp.EventTypeError {
					t.Fatalf("PromptWithOpts(%q) emitted error event: %v", child.ID, ev.Error)
				}
			}
			if hits := upstream.Hits("/v1/messages"); hits != 4 {
				t.Fatalf("proxy /v1/messages hits after child = %d, want 4", hits)
			}

			// Verify providers/set diagnostics metadata and zero secret leaks across diagnostics, logs, and config.
			if !d.agyBridge.Running() {
				t.Fatal("expected local provider bridge to be running for routed Claude sessions")
			}
			bridgeURL := d.agyBridge.URL()
			if bridgeURL == "" || bridgeURL == upstream.URL {
				t.Fatalf("bridge URL = %q, want loopback bridge distinct from upstream %q", bridgeURL, upstream.URL)
			}
			records, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
			if err != nil {
				t.Fatalf("ReadDiagnostics() error = %v", err)
			}
			providersSetCount := 0
			for _, rec := range records {
				if rec.ProtocolMethod == "providers/set" {
					providersSetCount++
					if rec.ProviderRouteID != "main" || rec.ProviderRouteType != "anthropic" ||
						rec.ProviderRouteURL != bridgeURL {
						t.Fatalf("unexpected providers/set record: %+v (want bridge URL %q)", rec, bridgeURL)
					}
					if !slices.Equal(rec.ProviderHeaders, []string{"X-Api-Key"}) {
						t.Fatalf("providers/set headers = %v, want [X-Api-Key]", rec.ProviderHeaders)
					}
				}
			}
			if providersSetCount < 4 {
				t.Fatalf("providers/set diagnostic records = %d, want at least 4", providersSetCount)
			}

			diagBytes, err := os.ReadFile(registration.DiagnosticsPath)
			if err != nil {
				t.Fatal(err)
			}
			configBytes, err := os.ReadFile(home.ConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			secrets := []string{upstream.ClientKey, upstream.ManagementKey, "fixture-private", "fixture-index"}
			for name, blob := range map[string][]byte{
				"diagnostics": diagBytes,
				"daemon_logs": logBuf.Bytes(),
				"config":      configBytes,
			} {
				for _, secret := range secrets {
					if bytes.Contains(blob, []byte(secret)) {
						t.Fatalf("leaked proxy secret in %s", name)
					}
				}
			}

			// 5. Proxy failure must fail closed without falling back to direct sign-in.
			upstream.Set("/v1/models", proxytest.Response{Status: 401})
			_, checkErr := d.providerUsage.proxy.Check(ctx)
			checkProblem, ok := errors.AsType[*providerproxy.Problem](checkErr)
			if !ok || checkProblem.Code != providerproxy.ProblemCodeClientKeyRefused {
				t.Fatalf("Check() error = %v, want %s", checkErr, providerproxy.ProblemCodeClientKeyRefused)
			}

			_, createErr := manager.Create(ctx, &session.CreateOpts{
				AgentName: registration.AgentName,
				Workspace: workspace.ID,
				Type:      session.SessionTypeUser,
			})
			createProblem, ok := errors.AsType[*providerproxy.Problem](createErr)
			if !ok || createProblem.Code != providerproxy.ProblemCodeClientKeyRefused {
				t.Fatalf("Create() error = %v, want %s", createErr, providerproxy.ProblemCodeClientKeyRefused)
			}
			if strings.Contains(strings.ToLower(createErr.Error()), "auth login") {
				t.Fatalf("expected proxy error without direct login redirect, got %v", createErr)
			}
		},
	)
}
