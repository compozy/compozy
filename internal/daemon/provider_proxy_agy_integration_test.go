//go:build integration

package daemon

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/testutil"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
)

const agyBridgeFakeTraceEnv = "COMPOZY_TEST_AGY_BRIDGE_TRACE"

// TestAgyBridgeFakeBinaryHelper runs as a fake native `agy` ACP binary when invoked through a
// small PATH wrapper with COMPOZY_TEST_AGY_BRIDGE_HELPER=1.
func TestAgyBridgeFakeBinaryHelper(t *testing.T) {
	if os.Getenv(agyBridgeFakeHelperEnv) != "1" {
		return
	}
	runFakeAgyACPBinary()
	os.Exit(0)
}

func installFakeAgyOnPath(t *testing.T, tracePath string) string {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}
	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	wrapperPath := filepath.Join(binDir, "agy")
	script := fmt.Sprintf(
		"#!/bin/sh\nexec env %s=1 %s=%q %q -test.run=^TestAgyBridgeFakeBinaryHelper$ -- \"$@\"\n",
		agyBridgeFakeHelperEnv,
		agyBridgeFakeTraceEnv,
		tracePath,
		bin,
	)
	if err := os.WriteFile(wrapperPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return wrapperPath
}

// Invariant: native Antigravity routed through the local loopback bridge streams turns through the
// proxy without touching the user's own ~/.gemini folder, preserves 429 Retry-After return time,
// resumes across daemon restarts from CompozyOS's managed --gemini-dir, falls back to a fresh
// thread with replayed history on unknown-thread errors, enforces approve-all and tool-free role
// limits, and never starts the bridge when providers.agy.command is customized.
// Owner: daemon provider proxy + agybridge + ACP + session runtime (IT-012).
func TestProviderProxyAgyBridgeEndToEnd(t *testing.T) {
	t.Run(
		"Should route agy through loopback bridge resume across restart replay missing thread and enforce limits [IT-012]",
		func(t *testing.T) {
			ctx := testutil.Context(t)
			home := testHomePaths(t)
			tracePath := filepath.Join(t.TempDir(), "agy-trace.log")
			installFakeAgyOnPath(t, tracePath)

			// Ambient credentials must be scrubbed from the routed agy launch.
			t.Setenv("GEMINI_API_KEY", "ambient-gemini-secret-it012")
			t.Setenv("GOOGLE_API_KEY", "ambient-google-secret-it012")

			userGeminiSentinel := filepath.Join(home.HomeDir, ".gemini")
			workspaceRoot := filepath.Join(t.TempDir(), "workspace")

			_ = e2etest.SeedConfig(t, home, e2etest.ConfigSeedOptions{
				SocketPath:     home.DaemonSocket,
				PermissionMode: compozyconfig.PermissionModeApproveReads,
				AgentDefs: []e2etest.AgentSeed{
					{
						Name:        "agy-routed",
						Provider:    "agy",
						Permissions: "approve-all",
						Prompt:      "You are a routed Antigravity test agent.",
					},
					{
						Name:        "agy-restricted",
						Provider:    "agy",
						Permissions: "approve-reads",
						Prompt:      "You are a restricted Antigravity test agent.",
					},
				},
				Mutate: func(cfg *compozyconfig.Config) {
					// Omit providers.agy from config.toml so builtin `agy acp` (CommandIsBuiltin=true) applies.
					delete(cfg.Providers, "agy")
					cfg.Daemon.Load.AdmissionThreshold = 0
					cfg.Automation.Enabled = false
					cfg.Roles.AutoTitle.Enabled = false
					cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
					cfg.ProviderUsage.Enabled = false
				},
			})

			upstream := proxytest.New(t)
			upstream.Set("/v1/models", proxytest.Response{
				Status: 200,
				Body: `{"data":[
				{"id":"gemini-3.1-pro-high","owned_by":"antigravity"},
				{"id":"gemini-3-flash","owned_by":"antigravity"}
			]}`,
			})
			upstream.Set("/v8/management/credentials", proxytest.Response{
				Status: 200,
				Body:   `{"files":[{"provider":"antigravity","name":"agy-acct","auth_index":"fixture-agy-index"}]}`,
			})
			upstream.Set("/v1beta/models/gemini-3-flash:streamGenerateContent", proxytest.Response{
				Status:  200,
				Headers: map[string]string{"Content-Type": "text/event-stream"},
				Body:    "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hello from agy bridge\"}]}}]}\n\n",
			})

			var logBuf lockedLogBuffer
			bootDaemon := func() *Daemon {
				d := newTestDaemon(t, home, nil)
				d.logger = slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
				if err := d.boot(ctx); err != nil {
					t.Fatalf("daemon boot() error = %v", err)
				}
				return d
			}

			d := bootDaemon()
			shutdownDaemon := func(target *Daemon) {
				if target != nil {
					if err := target.Shutdown(testutil.Context(t)); err != nil {
						t.Errorf("daemon Shutdown() error = %v", err)
					}
				}
			}
			activeDaemon := d
			t.Cleanup(func() { shutdownDaemon(activeDaemon) })

			status, err := d.providerUsage.proxy.Connect(ctx, providerproxy.ConnectRequest{
				BaseURL:       upstream.URL,
				ClientKey:     upstream.ClientKey,
				ManagementKey: upstream.ManagementKey,
				Providers:     map[string]string{"agy": "automatic"},
			})
			if err != nil {
				t.Fatalf("proxy.Connect() error = %v", err)
			}
			if status.State != "connected" || status.Providers[2].ActiveRoute != providerproxy.ActiveRouteProxy {
				t.Fatalf("proxy status = %+v, want agy active_route=proxy", status)
			}
			if d.agyBridge.Running() {
				t.Fatal("agyBridge started before first routed agy session launch")
			}

			workspace := resolveDaemonWorkspace(t, d.workspaceResolver, workspaceRoot)
			manager := d.sessions.(*session.Manager)

			// 1. Non-approve-all agent must still be refused without starting the bridge.
			if _, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: "agy-restricted",
				Workspace: workspace.ID,
				Type:      session.SessionTypeUser,
			}); !errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) {
				t.Fatalf("Create(agy-restricted) error = %v, want ErrNativeAgyToolPolicyUnsupported", err)
			}
			if d.agyBridge.Running() {
				t.Fatal("agyBridge started despite non-approve-all refusal")
			}

			// 2. Tool-free background role must still refuse native agy.
			loadedCfg, err := compozyconfig.LoadForHome(home)
			if err != nil {
				t.Fatalf("LoadForHome() error = %v", err)
			}
			if _, err := selectBackgroundModel(
				ctx,
				&bootState{deps: RuntimeDeps{ModelCatalog: d.modelCatalog.service}},
				&loadedCfg,
				compozyconfig.RoleConfig{Enabled: true, Provider: "agy"},
				&compozyconfig.AgentDef{
					Name:        "agy-routed",
					Provider:    "agy",
					Permissions: "approve-all",
					Prompt:      "You are a routed Antigravity test agent.",
				},
				compozyconfig.ResolvedAgent{},
				"",
				workspace.ID,
			); !errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) {
				t.Fatalf("selectBackgroundModel(agy) error = %v, want ErrNativeAgyToolPolicyUnsupported", err)
			}

			// 3. Create routed agy session + streaming turn through loopback bridge -> proxy.
			created, err := manager.Create(ctx, &session.CreateOpts{
				AgentName: "agy-routed",
				Workspace: workspace.ID,
				Type:      session.SessionTypeUser,
			})
			if err != nil {
				t.Fatalf("Create(agy-routed) error = %v", err)
			}
			if got := created.Info().ProviderRoute; got != session.ProviderRouteProxy {
				t.Fatalf("created ProviderRoute = %q, want %q", got, session.ProviderRouteProxy)
			}
			if !d.agyBridge.Running() {
				t.Fatal("agyBridge did not start on first routed agy launch")
			}

			events, err := manager.Prompt(ctx, created.ID, "first bridged turn")
			if err != nil {
				t.Fatalf("Prompt(1) error = %v", err)
			}
			var reply strings.Builder
			for ev := range events {
				if ev.Type == acp.EventTypeError {
					t.Fatalf("Prompt(1) emitted error event: %v", ev.Error)
				}
				reply.WriteString(ev.Text)
			}
			if !strings.Contains(reply.String(), "hello from agy bridge") {
				t.Fatalf("Prompt(1) reply = %q, want streamed bridge response", reply.String())
			}
			if hits := upstream.Hits("/v1beta/models/gemini-3-flash:streamGenerateContent"); hits != 1 {
				t.Fatalf("upstream GenAI hits = %d, want 1", hits)
			}

			// 4. Upstream 429 + Retry-After surfaces rate limit with return time.
			upstream.Set("/v1beta/models/gemini-3-flash:streamGenerateContent", proxytest.Response{
				Status: http.StatusTooManyRequests,
				Headers: map[string]string{
					"Content-Type": "application/json",
					"Retry-After":  "120",
				},
				Body: `{"error":{"code":429,"message":"quota exhausted"}}`,
			})
			rlEvents, err := manager.Prompt(ctx, created.ID, "rate limited turn")
			var gotRateLimit bool
			var gotRetryAt bool
			if err == nil {
				for ev := range rlEvents {
					if ev.ProviderError != nil && ev.ProviderError.Code == acp.ProviderErrorRateLimited {
						gotRateLimit = true
						gotRetryAt = ev.ProviderError.RetryAt != nil
					}
				}
			}
			if !gotRateLimit || !gotRetryAt {
				t.Fatalf("expected rate-limited event with RetryAt (err=%v, rateLimit=%v, retryAt=%v)",
					err, gotRateLimit, gotRetryAt)
			}

			// Restore 200 streaming response for resume + replay tests.
			upstream.Set("/v1beta/models/gemini-3-flash:streamGenerateContent", proxytest.Response{
				Status:  200,
				Headers: map[string]string{"Content-Type": "text/event-stream"},
				Body:    "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"resumed ok\"}]}}]}\n\n",
			})

			// 5. Daemon restart: resume loads the saved thread from CompozyOS's --gemini-dir.
			shutdownDaemon(d)
			activeDaemon = nil
			d2 := bootDaemon()
			activeDaemon = d2
			manager2 := d2.sessions.(*session.Manager)

			resumed, err := manager2.Resume(ctx, created.ID)
			if err != nil {
				t.Fatalf("Resume(after daemon restart) error = %v", err)
			}
			if got := resumed.Info().ProviderRoute; got != session.ProviderRouteProxy {
				t.Fatalf("resumed ProviderRoute = %q, want %q", got, session.ProviderRouteProxy)
			}
			resumedEvents, err := manager2.Prompt(ctx, resumed.ID, "turn after restart")
			if err != nil {
				t.Fatalf("Prompt(after restart) error = %v", err)
			}
			var resumedReply strings.Builder
			for ev := range resumedEvents {
				if ev.Type == acp.EventTypeError {
					t.Fatalf("Prompt(after restart) emitted error: %v", ev.Error)
				}
				resumedReply.WriteString(ev.Text)
			}
			if !strings.Contains(resumedReply.String(), "resumed ok") {
				t.Fatalf("Prompt(after restart) reply = %q, want %q", resumedReply.String(), "resumed ok")
			}

			// 6. Unknown thread from another folder: remove saved conversation file so session/load returns
			// -32002 "Session not found: <id>", triggering fresh-thread fallback with replayed history.
			if err := manager2.Stop(ctx, created.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			convDir := filepath.Join(home.HomeDir, "provider-proxy", "agy", "antigravity-cli", "conversations")
			if err := os.RemoveAll(convDir); err != nil {
				t.Fatalf("RemoveAll(%q) error = %v", convDir, err)
			}
			freshResumed, err := manager2.Resume(ctx, created.ID)
			if err != nil {
				t.Fatalf("Resume(after unknown thread) error = %v", err)
			}
			freshEvents, err := manager2.Prompt(ctx, freshResumed.ID, "turn on fresh thread")
			if err != nil {
				t.Fatalf("Prompt(fresh thread) error = %v", err)
			}
			var freshReply strings.Builder
			for ev := range freshEvents {
				if ev.Type == acp.EventTypeError {
					t.Fatalf("Prompt(fresh thread) emitted error: %v", ev.Error)
				}
				freshReply.WriteString(ev.Text)
			}
			if !strings.Contains(freshReply.String(), "resumed ok") {
				t.Fatalf("Prompt(fresh thread) reply = %q, want %q", freshReply.String(), "resumed ok")
			}

			// Verify route formatting, logging, and JSON marshaling never expose the proxy client key.
			resolvedRoute, err := daemonProviderRouteSource(d2.providerUsage.proxy, d2.agyBridge).Route(ctx, "agy")
			if err != nil || resolvedRoute == nil {
				t.Fatalf("daemonProviderRouteSource.Route(agy) = %v, %v", resolvedRoute, err)
			}
			routeJSON, err := json.Marshal(resolvedRoute)
			if err != nil {
				t.Fatalf("json.Marshal(resolvedRoute) error = %v", err)
			}
			d2.logger.Info("route-projection-check", "route", resolvedRoute)
			routeRendered := fmt.Sprintf("%v %+v %#v %s", resolvedRoute, resolvedRoute, resolvedRoute, routeJSON)
			if strings.Contains(routeRendered, upstream.ClientKey) {
				t.Fatal("agyLaunchProviderRoute leaked proxy client key in format or JSON")
			}

			// 7. Verify user's ~/.gemini was never created/modified, trace recorded load + fresh fallback,
			// and no proxy secrets leaked into logs, trace, or config.
			if _, err := os.Stat(userGeminiSentinel); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("user ~/.gemini folder was touched: err = %v", err)
			}
			traceBytes, err := os.ReadFile(tracePath)
			if err != nil {
				t.Fatalf("ReadFile(tracePath) error = %v", err)
			}
			traceText := string(traceBytes)
			if !strings.Contains(traceText, "session/load:ok") ||
				!strings.Contains(traceText, "session/load:missing") ||
				!strings.Contains(traceText, "session/prompt:replayed") {
				t.Fatalf(
					"expected resumed load, missing-thread fallback, and replayed history in trace:\n%s",
					traceText,
				)
			}
			configBytes, err := os.ReadFile(home.ConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			combined := string(logBuf.Bytes()) + "\n" + traceText + "\n" + string(configBytes)
			for _, tc := range []struct {
				label  string
				secret string
			}{
				{"client_key", upstream.ClientKey},
				{"management_key", upstream.ManagementKey},
				{"ambient_gemini", "ambient-gemini-secret-it012"},
				{"ambient_google", "ambient-google-secret-it012"},
			} {
				if strings.Contains(combined, tc.secret) {
					t.Fatalf("secret (%s) leaked into logs, trace, or config", tc.label)
				}
			}
		},
	)

	t.Run("Should keep custom providers.agy.command unrouted without starting the bridge [IT-012]", func(t *testing.T) {
		ctx := testutil.Context(t)
		home := testHomePaths(t)
		tracePath := filepath.Join(t.TempDir(), "agy-custom-trace.log")
		customBin := installFakeAgyOnPath(t, tracePath)

		_ = e2etest.SeedConfig(t, home, e2etest.ConfigSeedOptions{
			SocketPath:     home.DaemonSocket,
			PermissionMode: compozyconfig.PermissionModeApproveAll,
			Providers: map[string]compozyconfig.ProviderConfig{
				"agy": {
					Command:       customBin + " acp",
					DisplayName:   "Google Antigravity",
					Harness:       compozyconfig.ProviderHarnessACP,
					AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
					AuthStatusCmd: "true",
				},
			},
			Mutate: func(cfg *compozyconfig.Config) {
				cfg.Daemon.Load.AdmissionThreshold = 0
				cfg.Automation.Enabled = false
				cfg.Roles.AutoTitle.Enabled = false
				cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
				cfg.ProviderUsage.Enabled = false
			},
		})

		d := newTestDaemon(t, home, nil)
		if err := d.boot(ctx); err != nil {
			t.Fatalf("boot() error = %v", err)
		}
		t.Cleanup(func() {
			if err := d.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})

		upstream := proxytest.New(t)
		upstream.Set("/v1/models", proxytest.Response{
			Status: 200,
			Body:   `{"data":[{"id":"gemini-3-flash","owned_by":"antigravity"}]}`,
		})
		status, err := d.providerUsage.proxy.Connect(ctx, providerproxy.ConnectRequest{
			BaseURL:       upstream.URL,
			ClientKey:     upstream.ClientKey,
			ManagementKey: upstream.ManagementKey,
			Providers:     map[string]string{"agy": "automatic"},
		})
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		if status.Providers[2].ActiveRoute != providerproxy.ActiveRouteCustomCommand ||
			!status.Providers[2].CommandOverride {
			t.Fatalf("agy status = %+v, want custom_command with CommandOverride", status.Providers[2])
		}
		if d.agyBridge.Running() {
			t.Fatal("agyBridge started when providers.agy.command is customized")
		}
	})

	t.Run("Should report stream read and close errors instead of accepting partial text", func(t *testing.T) {
		readFail := &failingReadCloser{
			data:    []byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"partial\"}]}}]}\n\n"),
			readErr: errors.New("unexpected EOF"),
		}
		if _, err := readFakeAgyStreamBody(readFail); !errors.Is(err, readFail.readErr) {
			t.Fatalf("readFakeAgyStreamBody(read error) error = %v, want %v", err, readFail.readErr)
		}

		closeFail := &failingReadCloser{
			data:     []byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]}}]}\n\n"),
			closeErr: errors.New("stream reset on close"),
		}
		if _, err := readFakeAgyStreamBody(closeFail); !errors.Is(err, closeFail.closeErr) {
			t.Fatalf("readFakeAgyStreamBody(close error) error = %v, want %v", err, closeFail.closeErr)
		}
	})
}

type failingReadCloser struct {
	data     []byte
	offset   int
	readErr  error
	closeErr error
}

func (f *failingReadCloser) Read(p []byte) (int, error) {
	if f.offset < len(f.data) {
		n := copy(p, f.data[f.offset:])
		f.offset += n
		if f.offset >= len(f.data) && f.readErr != nil {
			return n, f.readErr
		}
		return n, nil
	}
	if f.readErr != nil {
		return 0, f.readErr
	}
	return 0, io.EOF
}

func (f *failingReadCloser) Close() error {
	return f.closeErr
}

func readFakeAgyStreamBody(body io.ReadCloser) ([]byte, error) {
	data, readErr := io.ReadAll(body)
	closeErr := body.Close()
	if readErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return data, nil
}

func fakeAgyConfigOptions(currentModel string) []map[string]any {
	return []map[string]any{
		{
			"type":         "select",
			"id":           "model",
			"name":         "Model",
			"category":     "model",
			"currentValue": currentModel,
			"options": []map[string]string{
				{"value": "gemini-3-flash", "name": "Gemini 3 Flash"},
			},
		},
	}
}

func runFakeAgyACPBinary() {
	var rawArgs []string
	for i, arg := range os.Args {
		if arg == "--" {
			rawArgs = os.Args[i+1:]
			break
		}
	}
	// The Antigravity CLI has no global --gemini-dir flag. Only its acp subcommand accepts one.
	if len(rawArgs) == 0 || rawArgs[0] != "acp" {
		// Best-effort diagnostic: the process exits with status 2 also when the write fails.
		_, _ = fmt.Fprintf(os.Stderr, "flags provided but not defined: %v\n", rawArgs)
		os.Exit(2)
	}
	geminiDir := ""
	for i := 0; i < len(rawArgs); i++ {
		if rawArgs[i] == "--gemini-dir" && i+1 < len(rawArgs) {
			geminiDir = rawArgs[i+1]
			break
		}
	}
	tracePath := os.Getenv(agyBridgeFakeTraceEnv)
	appendTrace := func(line string) {
		if tracePath == "" {
			return
		}
		f, err := os.OpenFile(tracePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintln(f, line)
		_ = f.Close()
	}

	gatewayURL := os.Getenv("AGY_LLM_GATEWAY_URL")
	gatewayToken := os.Getenv("AGY_LLM_GATEWAY_API_KEY")
	wireProto := os.Getenv("AGY_LLM_GATEWAY_WIRE_PROTOCOL")
	if geminiDir == "" || gatewayURL == "" || gatewayToken == "" || wireProto != "genai" {
		_, _ = fmt.Fprintf(os.Stderr, "fake-agy: missing required gateway launch settings\n")
		os.Exit(2)
	}
	if os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GOOGLE_API_KEY") != "" {
		_, _ = fmt.Fprintf(os.Stderr, "fake-agy: ambient Google/Gemini keys leaked into env\n")
		os.Exit(3)
	}
	settingsRaw, err := os.ReadFile(filepath.Join(geminiDir, "antigravity-cli", "settings.json"))
	if err != nil || !strings.Contains(string(settingsRaw), `"gateway"`) {
		_, _ = fmt.Fprintf(os.Stderr, "fake-agy: missing managed gateway settings.json\n")
		os.Exit(4)
	}

	convDir := filepath.Join(geminiDir, "antigravity-cli", "conversations")
	if err := os.MkdirAll(convDir, 0o700); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "fake-agy: mkdir conversations: %v\n", err)
		os.Exit(5)
	}
	appendTrace("launch:ok:" + geminiDir)

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)
	writeMsg := func(msg any) {
		if err := enc.Encode(msg); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "fake-agy: write frame: %v\n", err)
			os.Exit(6)
		}
	}
	httpClient := &http.Client{}
	seq := 0
	currentModel := "gemini-3-flash"

	for scanner.Scan() {
		var req struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      any             `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"protocolVersion": 1,
					"agentInfo":       map[string]any{"name": "antigravity-cli", "version": "1.6.5"},
					"agentCapabilities": map[string]any{
						"loadSession": true,
					},
				},
			})
		case "session/new":
			// Call GET /v1beta/models on the local bridge just like real agy.
			modelsReq, reqErr := http.NewRequest(http.MethodGet, gatewayURL+"/v1beta/models?pageSize=1000", nil)
			if reqErr != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32603, "message": reqErr.Error()},
				})
				continue
			}
			modelsReq.Header.Set("Authorization", "Bearer "+gatewayToken)
			modelsResp, mErr := httpClient.Do(modelsReq)
			if mErr != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32603, "message": "failed to query bridge models"},
				})
				continue
			}
			_, modelsErr := readFakeAgyStreamBody(modelsResp.Body)
			if modelsErr != nil || modelsResp.StatusCode != http.StatusOK {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32603, "message": "failed to query bridge models"},
				})
				continue
			}
			seq++
			sid := fmt.Sprintf("00000000-0000-4000-8000-%012d", seq)
			if err := os.WriteFile(filepath.Join(convDir, sid+".json"), []byte(`{"id":"`+sid+`"}`), 0o600); err != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32603, "message": "persist conversation: " + err.Error()},
				})
				continue
			}
			appendTrace("session/new:" + sid)
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"sessionId":     sid,
					"configOptions": fakeAgyConfigOptions(currentModel),
				},
			})
		case "session/load":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32602, "message": "invalid session/load params: " + err.Error()},
				})
				continue
			}
			if _, statErr := os.Stat(filepath.Join(convDir, p.SessionID+".json")); statErr != nil {
				appendTrace("session/load:missing:" + p.SessionID)
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error": map[string]any{
						"code":    -32002,
						"message": "Session not found: " + p.SessionID,
					},
				})
				continue
			}
			appendTrace("session/load:ok:" + p.SessionID)
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"configOptions": fakeAgyConfigOptions(currentModel),
				},
			})
		case "session/set_config_option":
			var p struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error": map[string]any{
						"code":    -32602,
						"message": "invalid config option params: " + err.Error(),
					},
				})
				continue
			}
			if p.ConfigID != "model" || p.Value != "gemini-3-flash" {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32602, "message": "unsupported config option"},
				})
				continue
			}
			currentModel = p.Value
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"configOptions": fakeAgyConfigOptions(currentModel),
				},
			})
		case "session/prompt":
			var p struct {
				SessionID string `json:"sessionId"`
				Prompt    []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error": map[string]any{
						"code":    -32602,
						"message": "invalid session/prompt params: " + err.Error(),
					},
				})
				continue
			}
			var promptText strings.Builder
			for _, block := range p.Prompt {
				promptText.WriteString(block.Text)
			}
			if strings.Contains(promptText.String(), "first bridged turn") &&
				strings.Contains(promptText.String(), "turn on fresh thread") {
				appendTrace("session/prompt:replayed")
			}
			genReq, reqErr := http.NewRequest(
				http.MethodPost,
				gatewayURL+"/v1beta/models/gemini-3-flash:streamGenerateContent?alt=sse",
				strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
			)
			if reqErr != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32603, "message": reqErr.Error()},
				})
				continue
			}
			genReq.Header.Set("Authorization", "Bearer "+gatewayToken)
			genReq.Header.Set("Content-Type", "application/json")
			genResp, gErr := httpClient.Do(genReq)
			if gErr != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32603, "message": gErr.Error()},
				})
				continue
			}
			bodyBytes, readErr := readFakeAgyStreamBody(genResp.Body)
			if readErr != nil {
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32603, "message": "read bridge stream: " + readErr.Error()},
				})
				continue
			}
			if genResp.StatusCode == http.StatusTooManyRequests {
				retrySec := 0
				if parsed, parseErr := strconv.Atoi(
					strings.TrimSpace(genResp.Header.Get("Retry-After")),
				); parseErr == nil {
					retrySec = parsed
				}
				writeMsg(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error": map[string]any{
						"code":    -32003,
						"message": fmt.Sprintf("HTTP 429 rate limit; retry after %ds", retrySec),
						"data":    map[string]any{"retry_after": retrySec},
					},
				})
				continue
			}
			text := extractFakeSSEText(string(bodyBytes))
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": p.SessionID,
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content":       map[string]any{"type": "text", "text": text},
					},
				},
			})
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"stopReason": "end_turn"},
			})
		}
	}
}

func extractFakeSSEText(raw string) string {
	var out strings.Builder
	for line := range strings.SplitSeq(raw, "\n") {
		payload, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if !ok {
			continue
		}
		var chunk struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(payload)), &chunk) == nil {
			for _, c := range chunk.Candidates {
				for _, part := range c.Content.Parts {
					out.WriteString(part.Text)
				}
			}
		}
	}
	return out.String()
}
