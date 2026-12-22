//go:build contentionload && !windows

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/execabs"

	"github.com/compozy/compozy/extensions/swarm"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/mcpfixture"
	"github.com/compozy/compozy/internal/transcript"
)

const contentionAgent = "contention-stream"
const contentionModel = "contention-model"
const contentionEnd = "contention stream completed"

// Suite: real runtime HTTP/SSE/UDS/CLI load (opt-in CI acceptance).
// Invariant: thirty active streams preserve interactive reads/writes and accepted
// transcript content across a clean daemon restart, without SQLite exhaustion.
// Boundary IN: public session creation/prompts through a real isolated daemon.
// Boundary OUT: HTTP reads, CLI status/Observe, reopened transcripts and daemon logs.
// The ACP peer is scripted transport load; this does not claim live-provider QA.
func TestSQLiteContentionDaemonLoad(t *testing.T) {
	t.Run("Should serve thirty streams and preserve accepted content after restart", func(t *testing.T) {
		data, err := os.ReadFile(os.Getenv("COMPOZY_QA_BOOTSTRAP_MANIFEST"))
		if err != nil {
			t.Fatal(err)
		}
		var manifest struct {
			Env map[string]string `json:"env"`
		}
		if err = json.Unmarshal(data, &manifest); err != nil {
			t.Fatal(err)
		}
		env := manifest.Env
		output := env["QA_OUTPUT_PATH"]
		paths, err := config.ResolveHomePathsFrom(env["COMPOZY_HOME"])
		if err != nil {
			t.Fatal(err)
		}
		port, err := strconv.Atoi(env["COMPOZY_HTTP_PORT"])
		if err != nil {
			t.Fatal(err)
		}
		fixture := filepath.Join(output, "stream-fixture.json")
		writeContentionFixture(t, fixture)
		opts := &RuntimeHarnessOptions{
			BinaryPath: os.Getenv(daemonBinaryEnvVar),
			HomePaths:  paths,
			ConfigSeed: ConfigSeedOptions{
				HTTPPort:     port,
				SocketPath:   env["COMPOZY_UDS_PATH"],
				DefaultAgent: contentionAgent,
				// Keep the bootstrap's no-account-polling policy in the seeded config.
				Mutate: func(cfg *config.Config) { cfg.ProviderUsage.Enabled = false },
			},
			Workspace: WorkspaceSeedOptions{Root: env["RUNTIME_WORKSPACE_PATH"]},
			MockAgents: []MockAgentSpec{
				{
					FixturePath:     fixture,
					FixtureAgent:    contentionAgent,
					AgentName:       contentionAgent,
					DiagnosticsPath: filepath.Join(output, "acp-diagnostics.jsonl"),
				},
			},
			Env: map[string]string{"CODEX_HOME": env["PROVIDER_CODEX_HOME"]},
		}
		if opts.BinaryPath == "" {
			t.Fatal("prebuilt daemon binary is required")
		}
		layout := prepareRuntimeLayout(t, opts)
		layout.Env = runtimeEnv(paths, env["PROVIDER_HOME"], opts.Env)
		layout.Env, err = withRuntimeCLIEnv(paths, layout.Env, opts.BinaryPath)
		if err != nil {
			t.Fatal(err)
		}
		h := startContentionDaemon(t, &layout, opts.BinaryPath, output, "initial")
		ids := createContentionSessions(t, h)
		stats := exerciseContentionStreams(t, h, ids, output)
		before := captureContentionSessions(t, h, ids, output, "before-restart")
		captureContentionCLI(t, h, output, "before-restart")
		stopContentionDaemon(t, h)
		assertContentionLogs(t, output, paths.LogsDir, "initial")
		resumed := startContentionDaemon(t, &layout, opts.BinaryPath, output, "reopened")
		after := captureContentionSessions(t, resumed, ids, output, "after-restart")
		for id, text := range before {
			if after[id] != text {
				t.Errorf("session %s transcript changed across restart", id)
			}
		}
		captureContentionCLI(t, resumed, output, "after-restart")
		stopContentionDaemon(t, resumed)
		assertContentionLogs(t, output, paths.LogsDir, "reopened")
		if t.Failed() {
			return
		}
		writeContentionJSON(t, filepath.Join(output, "daemon-result.json"), map[string]any{
			"sessions": ids, "completed_streams": len(ids), "transcripts_preserved": len(after), "latency_ms": stats,
			"provider": "scripted ACP transport; no live provider credentials", "verdict": "PASS",
		})
	})
}

func writeContentionFixture(t *testing.T, path string) {
	t.Helper()
	steps := make([]acpmock.Step, 0, 1201)
	for range 600 {
		steps = append(
			steps,
			acpmock.Step{Kind: acpmock.StepKindAssistant, Text: "contention chunk "},
			acpmock.Step{
				Kind:          acpmock.StepKindDriverControl,
				DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlDelay, DelayMS: 50},
			},
		)
	}
	steps = append(steps, acpmock.Step{Kind: acpmock.StepKindAssistant, Text: contentionEnd})
	writeContentionJSON(t, path, acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{{
		Name: contentionAgent, Provider: "mock", Model: contentionModel,
		ConfigOptions: []acpmock.SessionConfigOptionFixture{{
			ID: "model", Name: "Model", Category: "model", Current: contentionModel,
			Values: []acpmock.SessionConfigOptionValueFixture{{Value: contentionModel, Label: "Contention model"}},
		}},
		Turns: []acpmock.TurnFixture{{
			Match: acpmock.TurnMatch{UserTextContains: "stream"}, Steps: steps,
		}},
	}}})
}

func startContentionDaemon(t *testing.T, layout *runtimeLayout, binary, output, phase string) *RuntimeHarness {
	t.Helper()
	h := newRuntimeHarness(t, layout, binary)
	h.processLogPath = filepath.Join(output, "daemon-"+phase+".log")
	startDaemonProcess(t, h, layout.Env)
	t.Cleanup(func() { stopContentionDaemon(t, h) })
	register := filepath.Join(
		mustRepoRoot(t),
		".agents",
		"skills",
		"eng",
		"eng-qa-bootstrap",
		"scripts",
		"qa_process_identity.py",
	)
	cmd := execabs.CommandContext(t.Context(), "python3", register, "--pid", strconv.Itoa(h.process.Process.Pid),
		"--file", filepath.Join(output, "qa/pids/daemon-"+phase+".pid"))
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("register daemon PID: %v: %s", err, data)
	}
	readyCtx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	if err := h.waitForReady(readyCtx, 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ws, err := h.ResolveWorkspace(readyCtx, layout.WorkspaceRoot)
	if err != nil {
		t.Fatal(err)
	}
	h.WorkspaceID = ws.ID
	manifest, err := h.WriteRuntimeManifest()
	if err != nil {
		t.Fatal(err)
	}
	writeContentionJSON(t, filepath.Join(output, "runtime-"+phase+".json"), manifest)
	return h
}

func stopContentionDaemon(t *testing.T, h *RuntimeHarness) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := h.Stop(ctx); err != nil {
		t.Errorf("clean daemon stop: %v", err)
	}
	if _, err := h.pollExit(); err != nil {
		t.Errorf("daemon did not exit cleanly: %v", err)
	}
}

func createContentionSessions(t *testing.T, h *RuntimeHarness) []string {
	t.Helper()
	ids := make([]string, 0, 30)
	for index := range 30 {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		created, err := h.CreateSession(ctx, contract.CreateSessionRequest{AgentName: contentionAgent,
			Name: fmt.Sprintf("Contention %02d", index), WorkspacePath: h.WorkspaceRoot})
		if err == nil {
			_, err = h.WaitForSessionActive(ctx, created.ID)
		}
		cancel()
		if err != nil {
			t.Fatalf("create session %d: %v", index, err)
		}
		ids = append(ids, created.ID)
	}
	return ids
}

type contentionRouteSamples struct {
	mu       sync.Mutex
	values   map[string][]float64
	failures []string
}

func (s *contentionRouteSamples) request(name string, fn func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := time.Now()
	err := fn(ctx)
	elapsed := float64(time.Since(started)) / float64(time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[name] = append(s.values[name], elapsed)
	if err != nil {
		s.failures = append(s.failures, name+": "+err.Error())
	}
}

func exerciseContentionStreams(t *testing.T, h *RuntimeHarness, ids []string, output string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	first := make(chan string, len(ids))
	errorsCh := make(chan error, len(ids))
	var prompts sync.WaitGroup
	defer func() {
		cancel()
		prompts.Wait()
	}()
	for _, id := range ids {
		prompts.Go(func() {
			var once sync.Once
			events, err := h.PromptSessionHTTPWithEvents(ctx, id, "stream", func(event SSEEvent) error {
				if strings.Contains(string(event.Data), "contention chunk") {
					once.Do(func() { first <- id })
				}
				return nil
			})
			if err == nil && len(events) == 0 {
				err = fmt.Errorf("empty prompt stream for %s", id)
			}
			errorsCh <- err
		})
	}
	firstChunkAt := time.Time{}
	for range ids {
		select {
		case <-first:
			if firstChunkAt.IsZero() {
				firstChunkAt = time.Now()
			}
		case err := <-errorsCh:
			t.Fatalf("stream ended before all thirty sessions started: %v", err)
		case <-ctx.Done():
			t.Fatal("not all thirty sessions produced a chunk: ", ctx.Err())
		}
	}
	if time.Since(firstChunkAt) > 5*time.Second {
		t.Fatal("streams did not overlap for the required 20-second read window")
	}
	samples := &contentionRouteSamples{values: make(map[string][]float64)}
	var profile sync.WaitGroup
	var profileErr error
	if path := os.Getenv("COMPOZY_SQLITE_CONTENTION_MUTEX_PROFILE"); path != "" {
		profile.Go(func() {
			_, stderr, err := h.CLI.Run(ctx, "daemon", "profile", "mutex", "--seconds", "15", "--file", path)
			if err != nil {
				profileErr = fmt.Errorf("capture mutex profile during concurrent routes: %w: %s", err, stderr)
			}
		})
	}
	readContentionRoutes(h, ids, samples, 20*time.Second)
	profile.Wait()
	if profileErr != nil {
		t.Error(profileErr)
	}
	prompts.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Error("stream failed: ", err)
		}
	}
	writeContentionJSON(t, filepath.Join(output, "http-samples.json"), samples.values)
	if len(samples.failures) > 0 {
		t.Fatalf("interactive route failures: %v", samples.failures)
	}
	result := make(map[string]any)
	for route, values := range samples.values {
		slices.Sort(values)
		result[route] = map[string]any{
			"count": len(values),
			"p99":   values[int(float64(len(values)-1)*.99)],
			"max":   values[len(values)-1],
		}
	}
	return result
}

func readContentionRoutes(h *RuntimeHarness, ids []string, samples *contentionRouteSamples, duration time.Duration) {
	until := time.Now().Add(duration)
	var readers sync.WaitGroup
	for _, id := range ids {
		readers.Go(func() {
			ticker := time.NewTicker(200 * time.Millisecond)
			defer ticker.Stop()
			for time.Now().Before(until) {
				samples.request("transcript", func(ctx context.Context) error {
					var response contract.SessionTranscriptResponse
					return h.HTTPJSON(
						ctx,
						http.MethodGet,
						"/api/workspaces/"+h.WorkspaceID+"/sessions/"+id+"/transcript?limit=60",
						nil,
						&response,
					)
				})
				<-ticker.C
			}
		})
	}
	readers.Go(func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for n := 0; time.Now().Before(until); n++ {
			samples.request("catalog", func(ctx context.Context) error {
				var response contract.SessionsResponse
				err := h.HTTPJSON(
					ctx,
					http.MethodGet,
					"/api/workspaces/"+h.WorkspaceID+"/sessions?limit=30",
					nil,
					&response,
				)
				if err == nil && len(response.Sessions) != len(ids) {
					return fmt.Errorf("catalog has %d sessions, want %d", len(response.Sessions), len(ids))
				}
				return err
			})
			if n%5 == 0 {
				samples.request("rename", func(ctx context.Context) error {
					var response contract.SessionResponse
					return h.HTTPJSON(
						ctx,
						http.MethodPatch,
						"/api/workspaces/"+h.WorkspaceID+"/sessions/"+ids[0],
						contract.RenameSessionRequest{Name: fmt.Sprintf("Contention renamed %d", n)},
						&response,
					)
				})
			}
			<-ticker.C
		}
	})
	readers.Wait()
}

func captureContentionSessions(t *testing.T, h *RuntimeHarness, ids []string, output, phase string) map[string]string {
	t.Helper()
	texts := make(map[string]string, len(ids))
	for _, id := range ids {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		page, err := h.SessionTranscript(ctx, id)
		var health contract.SessionHealthResponse
		if err == nil {
			err = h.HTTPJSON(
				ctx,
				http.MethodGet,
				"/api/workspaces/"+h.WorkspaceID+"/sessions/"+id+"/health",
				nil,
				&health,
			)
		}
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
		for _, message := range transcript.MessagesFromEntries(page.Entries) {
			text.WriteString(transcript.UIMessageText(message))
		}
		if !strings.Contains(text.String(), contentionEnd) {
			t.Fatalf("session %s lacks completed stream", id)
		}
		if health.Health.SessionID != id || health.Health.UpdatedAt.IsZero() {
			t.Fatalf("missing durable health for %s: %#v", id, health)
		}
		texts[id] = text.String()
		writeContentionJSON(
			t,
			filepath.Join(output, phase+"-"+id+".json"),
			map[string]any{"transcript": page, "health": health},
		)
	}
	return texts
}

func captureContentionCLI(t *testing.T, h *RuntimeHarness, output, phase string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for _, args := range [][]string{{"status", "-o", "json"}, {"observe", "overview", "-o", "json"}} {
		stdout, stderr, err := h.CLI.Run(ctx, args...)
		if err != nil {
			t.Fatalf("CLI %v: %v: %s", args, err, stderr)
		}
		if !json.Valid([]byte(stdout)) {
			t.Fatalf("invalid CLI JSON: %s", stdout)
		}
		if err = os.WriteFile(filepath.Join(output, phase+"-"+args[0]+".json"), []byte(stdout), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func assertContentionLogs(t *testing.T, output, logsDir, phase string) {
	t.Helper()
	assertContentionLogFile(t, filepath.Join(output, "daemon-"+phase+".log"))
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		source := filepath.Join(logsDir, entry.Name())
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(output, phase+"-"+entry.Name())
		if err = os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
		assertContentionLogFile(t, target)
	}
}

func assertContentionLogFile(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		// Maintenance errors must not hide behind otherwise successful requests.
		if strings.Contains(line, "contention exhausted bounded retry") ||
			strings.Contains(line, "held for at least one second") ||
			strings.Contains(line, "sqlite passive checkpoint failed") ||
			strings.Contains(line, "passive session wal checkpoint failed") ||
			strings.Contains(line, "truncate session wal failed") ||
			strings.Contains(line, "SQLITE_BUSY") {
			t.Errorf("SQLite contention in daemon log: %s", line)
		}
	}
}

func writeContentionJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

const (
	workspaceProfileLive     = 20
	workspaceProfileHistory  = 2000
	workspaceProfileTotal    = workspaceProfileLive + workspaceProfileHistory
	workspaceProfilePageSize = 50
)

// The real-daemon load suite measures workspace lookups with retained history and live hosted streams.
// The paired CI job runs this workload against both binaries and counts the streams in each goroutine profile.
func TestWorkspaceDaemonCPUProfile(t *testing.T) {
	t.Run("Should resolve a workspace with 20 live streams and 2000 historical sessions", func(t *testing.T) {
		output := t.TempDir()
		if directory := os.Getenv("COMPOZY_WORKSPACE_PROFILE_DIR"); directory != "" {
			output = directory
		}
		const agent = "hosted-native"
		upstream := mcpfixture.MustNew(mcpfixture.ProfileModern2026).StartHTTP(t)
		h := StartRuntimeHarness(t, &RuntimeHarnessOptions{
			MockAgents: []MockAgentSpec{
				{
					FixturePath:  writeWorkspaceProfileFixture(t, agent),
					FixtureAgent: agent,
					AgentName:    agent,
				},
			},
			ConfigSeed: ConfigSeedOptions{Mutate: func(cfg *config.Config) {
				cfg.ProviderUsage.Enabled = false
				cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
				cfg.Tools.Policy.ExternalDefault = config.ToolsExternalDefaultEnabled
			}},
		})
		ctx := t.Context()
		server := contract.SettingsMCPServerPayload{Name: "catalog", Transport: "http", URL: upstream.URL}
		if err := h.HTTPJSON(ctx, http.MethodPut, "/api/settings/mcp-servers/catalog?scope=user",
			contract.PutSettingsMCPServerRequest{Server: server}, nil); err != nil {
			t.Fatal(err)
		}
		seedWorkspaceProfileHistory(t, h, agent)
		var callers []string
		for i := range workspaceProfileLive {
			created, err := h.CreateSession(ctx, contract.CreateSessionRequest{
				AgentName: agent, Name: fmt.Sprintf("Live %02d", i), WorkspacePath: h.WorkspaceRoot,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.WaitForSessionActive(ctx, created.ID); err != nil {
				t.Fatal(err)
			}
			// Each first prompt opens the ACP process and its hosted MCP stream.
			if _, err := h.PromptSession(ctx, created.ID, "noop"); err != nil {
				t.Fatalf("bind session %d: %v", i, err)
			}
			callers = append(callers, created.ID)
			requireWorkspaceProfileCatalog(t, h, created.ID, server.Name)
		}
		var detail contract.WorkspaceDetailPayload
		if err := h.HTTPJSON(ctx, http.MethodGet, "/api/workspaces/"+h.WorkspaceID, nil, &detail); err != nil {
			t.Fatal(err)
		}
		if got := len(detail.Sessions); got != workspaceProfileTotal {
			t.Fatalf("full workspace detail contains %d sessions, want %d", got, workspaceProfileTotal)
		}
		capture := func(ctx context.Context, kind, name string, args ...string) error {
			command := append(
				[]string{"daemon", "profile", kind, "--file", filepath.Join(output, name+".pprof")},
				args...)
			_, stderr, err := h.CLI.Run(ctx, command...)
			if err != nil {
				return fmt.Errorf("capture %s: %w: %s", name, err, stderr)
			}
			return nil
		}
		if err := capture(ctx, "goroutine", "binds-before"); err != nil {
			t.Fatal(err)
		}
		if err := capture(ctx, "cpu", "idle", "--seconds", "10"); err != nil {
			t.Fatal(err)
		}
		recordWorkspaceProfileMemory(t, h, output, "idle")
		for _, mode := range []string{"lookups", "agent-lookups"} {
			latency := measureWorkspaceCLI(t, h, agent, callers, mode, capture)
			name := "lookup-ms.json"
			if mode == "agent-lookups" {
				name = "agent-lookup-ms.json"
			}
			writeContentionJSON(t, filepath.Join(output, name), latency)
		}
		recordWorkspaceProfileMemory(t, h, output, "loaded")
		if err := capture(ctx, "allocs", "allocs"); err != nil {
			t.Fatal(err)
		}
		if err := capture(ctx, "goroutine", "binds-after"); err != nil {
			t.Fatal(err)
		}
		measureWorkspaceProfileDetail(t, h, output)
		measureWorkspaceProfileActivity(t, h, agent, callers, output, capture)
	})
}

const (
	workspaceProfileLead    = "Measure the workspace activity"
	workspaceProfileStream  = "Stream the workspace activity"
	workspaceProfileEnd     = "workspace activity completed"
	workspaceProfileMembers = 4
	// The daemon keeps an idle read handle for 30 seconds. Five reads each second leave about 150 open.
	workspaceProfileTranscripts = 200
	workspaceProfileReadPace    = 200 * time.Millisecond
)

// The hosted fixture keeps its turns. The new turns run only in the activity phase.
func writeWorkspaceProfileFixture(t *testing.T, agent string) string {
	t.Helper()
	fixture, err := acpmock.LoadFixture(filepath.Join(
		mustRepoRoot(t), "internal/testutil/acpmock/testdata/hosted_native_tools_fixture.json",
	))
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(fixture.Agents, func(item acpmock.AgentFixture) bool { return item.Name == agent })
	if index < 0 {
		t.Fatalf("hosted fixture has no agent %q", agent)
	}
	call := func(tool, id string, input map[string]any) acpmock.Step {
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return acpmock.Step{Kind: acpmock.StepKindNativeToolCall, ToolID: tool, ToolCallID: id, RawInput: raw}
	}
	lead := []acpmock.Step{call("ext__swarm__start", "start", map[string]any{
		"objective": workspaceProfileLead, "request_id": "start",
	})}
	for i := range workspaceProfileMembers {
		name := fmt.Sprintf("member-%d", i)
		// Without a runtime, a member inherits the model that the mock reports. The catalog does not have that model.
		lead = append(lead, call("ext__swarm__add", name, map[string]any{
			"name": name, "assignment": "Workspace activity", "brief": workspaceProfileStream,
			"workspace": "shared", "agent": agent, "request_id": name,
			"runtime": map[string]any{"provider": acpmock.ProviderName},
		}))
	}
	lead = append(lead, acpmock.Step{Kind: acpmock.StepKindAssistant, Text: workspaceProfileEnd})
	var stream []acpmock.Step
	for i := range 60 {
		stream = append(stream,
			acpmock.Step{
				Kind: acpmock.StepKindToolCall, ToolCallID: fmt.Sprintf("activity-%d", i), Title: "Read a file",
				ToolKind: "read", Status: "completed", ContentText: strings.Repeat("workspace activity line\n", 80),
			},
			acpmock.Step{Kind: acpmock.StepKindAssistant, Text: "workspace activity chunk "},
			acpmock.Step{
				Kind:          acpmock.StepKindDriverControl,
				DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlDelay, DelayMS: 500},
			},
		)
	}
	stream = append(stream, acpmock.Step{Kind: acpmock.StepKindAssistant, Text: workspaceProfileEnd})
	noted := []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Noted."}}
	// The first match wins. A swarm notice can quote the prompts below, so its turns come first.
	fixture.Agents[index].Turns = append(fixture.Agents[index].Turns,
		acpmock.TurnFixture{Match: acpmock.TurnMatch{RawUserTextContains: "] Updates for the lead:"}, Steps: noted},
		acpmock.TurnFixture{Match: acpmock.TurnMatch{RawUserTextContains: "] New messages from #"}, Steps: noted},
		acpmock.TurnFixture{Match: acpmock.TurnMatch{RawUserTextContains: workspaceProfileLead}, Steps: lead},
		acpmock.TurnFixture{Match: acpmock.TurnMatch{RawUserTextContains: workspaceProfileStream}, Steps: stream},
	)
	path := filepath.Join(t.TempDir(), "workspace-profile-fixture.json")
	writeContentionJSON(t, path, fixture)
	return path
}

// The earlier phases read the catalog while the sessions are quiet. This phase makes the live sessions stream
// tool events, lets the bundled swarm extension follow its members, and reads old transcripts at the same time.
func measureWorkspaceProfileActivity(t *testing.T, h *RuntimeHarness, agent string, callers []string, output string,
	capture func(context.Context, string, string, ...string) error,
) {
	t.Helper()
	ctx := t.Context()
	testutil.Eventually(t, "active swarm extension", 60*time.Second, func() bool {
		extension, err := h.GetExtension(ctx, swarm.Name)
		return err == nil && extension.State == "active"
	})
	history := seedWorkspaceProfileTranscripts(t, h, agent)
	promptWorkspaceProfileActivity(t, h, callers[0], "/swarm "+workspaceProfileLead)
	requireWorkspaceProfileMembers(t, h, callers[0])
	var work sync.WaitGroup
	defer work.Wait()
	work.Go(func() {
		if err := capture(ctx, "cpu", "activity", "--seconds", "45"); err != nil {
			t.Error(err)
		}
	})
	for _, id := range callers[1:] {
		work.Go(func() { promptWorkspaceProfileActivity(t, h, id, workspaceProfileStream) })
	}
	ticker := time.NewTicker(workspaceProfileReadPace)
	defer ticker.Stop()
	latency := make([]float64, 0, len(history))
	for _, id := range history {
		<-ticker.C
		start := time.Now()
		page, err := h.SessionTranscript(ctx, id)
		if err != nil {
			t.Errorf("read old transcript %s: %v", id, err)
			return
		}
		latency = append(latency, float64(time.Since(start))/float64(time.Millisecond))
		if len(page.Entries) == 0 {
			t.Errorf("old transcript %s is empty", id)
			return
		}
	}
	recordWorkspaceProfileMemory(t, h, output, "activity")
	writeContentionJSON(t, filepath.Join(output, "activity-transcript-ms.json"), latency)
	work.Wait()
	if err := capture(ctx, "allocs", "activity-allocs"); err != nil {
		t.Fatal(err)
	}
}

func promptWorkspaceProfileActivity(t *testing.T, h *RuntimeHarness, id, text string) {
	t.Helper()
	events, err := h.PromptSession(t.Context(), id, text)
	if err != nil {
		t.Errorf("prompt session %s: %v", id, err)
		return
	}
	if !slices.ContainsFunc(events, func(event SSEEvent) bool {
		return strings.Contains(string(event.Data), workspaceProfileEnd)
	}) {
		t.Errorf("session %s did not complete the prompt %q", id, text)
	}
}

func requireWorkspaceProfileMembers(t *testing.T, h *RuntimeHarness, lead string) {
	t.Helper()
	var page contract.SessionsResponse
	route := "/api/workspaces/" + h.WorkspaceID + "/sessions?limit=" + strconv.Itoa(workspaceProfilePageSize) +
		"&parent=" + lead
	if err := h.HTTPJSON(t.Context(), http.MethodGet, route, nil, &page); err != nil {
		t.Fatal(err)
	}
	members := 0
	for i := range page.Sessions {
		if annotation := page.Sessions[i].Annotation; annotation != nil && annotation.Namespace == swarm.Name &&
			annotation.Kind == "member" {
			members++
		}
	}
	if members != workspaceProfileMembers {
		// A refused tool call does not fail the mock turn, so report the reason here.
		result, err := h.SessionEvents(t.Context(), lead)
		if err != nil {
			t.Error(err)
		}
		for i := range result.Events {
			event, err := transcript.UnmarshalAgentEvent(string(result.Events[i].Content))
			if err == nil && event.ToolStatus() == "failed" {
				t.Logf("lead tool call %s failed: %s", event.ToolCallID, result.Events[i].Content)
			}
		}
		t.Fatalf("swarm has %d member sessions, want %d", members, workspaceProfileMembers)
	}
}

// Old sessions get their event stores here, so the earlier phases keep their input.
func seedWorkspaceProfileTranscripts(t *testing.T, h *RuntimeHarness, agent string) []string {
	t.Helper()
	ctx := t.Context()
	at := time.Now().UTC().Add(-24 * time.Hour)
	events := make([]store.SessionEvent, 40)
	for i := range events {
		event := acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, TurnID: "turn-history", Timestamp: at.Add(time.Duration(i) * time.Second),
			Text: strings.Repeat("old transcript line ", 50),
		}
		content, err := transcript.MarshalAgentEvent(event)
		if err != nil {
			t.Fatal(err)
		}
		events[i] = store.SessionEvent{
			TurnID: event.TurnID, Type: event.Type, AgentName: agent, Content: content, Timestamp: event.Timestamp,
		}
	}
	ids := make([]string, 0, workspaceProfileTranscripts)
	for i := range workspaceProfileTranscripts {
		// Sessions 4 to 7 of each eight are not archived.
		id := fmt.Sprintf("sess-history-%04d", i/4*8+4+i%4)
		db, err := sessiondb.OpenSessionDB(ctx, store.SessionDBOwner{SessionID: id, WorkspaceID: h.WorkspaceID},
			store.SessionDBFile(filepath.Join(h.HomePaths.SessionsDir, id)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.RecordPersistedBatch(ctx, events)
		if err = errors.Join(err, db.Close(ctx)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

type workspaceProfileMemory struct {
	RSSAnonKB       int `json:"rss_anon_kb"`
	RSSFileKB       int `json:"rss_file_kb"`
	PeakRSSKB       int `json:"peak_rss_kb"`
	Handles         int `json:"handles"`
	DatabaseHandles int `json:"database_handles"`
}

// A heap profile does not show memory outside the Go heap or open files, so this reads both from the kernel.
// Only Linux has /proc. The paired CI job runs there.
func recordWorkspaceProfileMemory(t *testing.T, h *RuntimeHarness, output, name string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return
	}
	root := filepath.Join("/proc", strconv.Itoa(h.process.Process.Pid))
	status, err := os.ReadFile(filepath.Join(root, "status"))
	if err != nil {
		t.Fatal(err)
	}
	var memory workspaceProfileMemory
	fields := map[string]*int{
		"RssAnon": &memory.RSSAnonKB, "RssFile": &memory.RSSFileKB, "VmHWM": &memory.PeakRSSKB,
	}
	for line := range strings.Lines(string(status)) {
		key, value, _ := strings.Cut(line, ":")
		target, wanted := fields[key]
		if !wanted {
			continue
		}
		if *target, err = strconv.Atoi(
			strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "kB")),
		); err != nil {
			t.Fatalf("read %s: %v", key, err)
		}
		delete(fields, key)
	}
	if len(fields) != 0 {
		t.Fatalf("daemon status has no value for %d memory fields", len(fields))
	}
	handles, err := os.ReadDir(filepath.Join(root, "fd"))
	if err != nil {
		t.Fatal(err)
	}
	memory.Handles = len(handles)
	for _, handle := range handles {
		target, err := os.Readlink(filepath.Join(root, "fd", handle.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue // The daemon closed this handle after the directory read.
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(filepath.Base(target), ".db") {
			memory.DatabaseHandles++
		}
	}
	t.Logf("daemon memory %s: %+v", name, memory)
	writeContentionJSON(t, filepath.Join(output, "memory-"+name+".json"), memory)
}

// The second profile shares the workspace but owns none of its 2,020 sessions.
func measureWorkspaceProfileDetail(t *testing.T, h *RuntimeHarness, output string) {
	t.Helper()
	ctx := t.Context()
	const name = "empty-profile"
	if err := h.HTTPJSON(
		ctx,
		http.MethodPost,
		"/api/profiles",
		contract.CreateProfileRequest{Name: name},
		nil,
	); err != nil {
		t.Fatal(err)
	}
	route := "/api/workspaces/" + h.WorkspaceID + "?profile=" + name
	var latency []float64
	for range 5 {
		var detail contract.WorkspaceDetailPayload
		start := time.Now()
		if err := h.HTTPJSON(ctx, http.MethodGet, route, nil, &detail); err != nil {
			t.Fatal(err)
		}
		latency = append(latency, float64(time.Since(start))/float64(time.Millisecond))
		if detail.Workspace.ID != h.WorkspaceID || len(detail.Sessions) != 0 {
			t.Fatalf("scoped detail returned workspace %q with %d sessions", detail.Workspace.ID, len(detail.Sessions))
		}
	}
	writeContentionJSON(t, filepath.Join(output, "scoped-detail-ms.json"), latency)
}

func measureWorkspaceCLI(t *testing.T, h *RuntimeHarness, agent string, callers []string, mode string,
	capture func(context.Context, string, string, ...string) error,
) []float64 {
	t.Helper()
	ctx := t.Context()
	captureCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	var profileErr error
	go func() {
		defer close(done)
		profileErr = capture(captureCtx, "cpu", mode, "--seconds", "30")
	}()
	defer func() {
		cancel()
		<-done
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	latency := make([]float64, 0, len(callers))
	for _, id := range callers {
		select {
		case <-done:
			t.Fatalf("CPU capture ended before the workload completed: %v", profileErr)
		case <-ticker.C:
		}
		var env map[string]string
		if mode == "agent-lookups" {
			env = map[string]string{agentidentity.EnvSessionID: id, agentidentity.EnvAgent: agent}
		}
		start := time.Now()
		data, stderr, err := h.CLI.RunInDirWithEnv(
			ctx,
			"",
			env,
			"session",
			"list",
			"--workspace",
			h.WorkspaceID,
			"--all",
			"--include-archived",
			"--limit",
			strconv.Itoa(workspaceProfilePageSize),
			"-o",
			"json",
		)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("workspace session list failed: %v: %s", err, stderr)
		}
		requireWorkspaceProfilePage(t, data, h.WorkspaceID)
		latency = append(latency, float64(elapsed)/float64(time.Millisecond))
	}
	select {
	case <-done:
		t.Fatalf("CPU capture ended before the final lookup completed: %v", profileErr)
	default:
	}
	<-done
	if profileErr != nil {
		t.Fatal(profileErr)
	}
	return latency
}

func requireWorkspaceProfilePage(t *testing.T, data, workspaceID string) {
	t.Helper()
	var page contract.SessionCatalogResponse
	if err := json.Unmarshal([]byte(data), &page); err != nil {
		t.Fatalf("decode workspace session list: %v", err)
	}
	if page.Page.Total == nil {
		t.Fatal("workspace session list omitted the total")
	}
	if *page.Page.Total != workspaceProfileTotal || len(page.Sessions) != workspaceProfilePageSize ||
		!page.Page.HasMore || page.Page.NextCursor == "" {
		t.Fatalf("expected %d of %d sessions and a continuation, got %d of %d, has_more=%t, cursor=%q",
			workspaceProfilePageSize, workspaceProfileTotal, len(page.Sessions),
			*page.Page.Total, page.Page.HasMore, page.Page.NextCursor)
	}
	for i := range page.Sessions {
		row := &page.Sessions[i]
		if row.WorkspaceID != workspaceID {
			t.Fatalf("session %q belongs to workspace %q, want %q", row.ID, row.WorkspaceID, workspaceID)
		}
	}
}

func requireWorkspaceProfileCatalog(t *testing.T, h *RuntimeHarness, id, server string) {
	t.Helper()
	ctx := t.Context()
	route := "/api/workspaces/" + h.WorkspaceID + "/sessions/" + id + "/mcp"
	readState := func() string {
		var inventory contract.SessionMCPResponse
		if err := h.HTTPJSON(ctx, http.MethodGet, route, nil, &inventory); err != nil {
			t.Fatal(err)
		}
		for _, row := range inventory.CompozyServers {
			// The modern MCP fixture publishes echo and status.
			if row.Name == server && row.ToolCount == 2 && row.CallableCount == 2 {
				return row.State
			}
		}
		return ""
	}
	var state string
	testutil.Eventually(t, "callable external tools for "+id, 15*time.Second, func() bool {
		state = readState()
		return state == "ready" || state == "applies_next_message"
	})
	if state == "applies_next_message" {
		if _, err := h.PromptSession(ctx, id, "noop"); err != nil {
			t.Fatalf("apply discovered tools: %v", err)
		}
		testutil.Eventually(
			t,
			"bound external tools for "+id,
			15*time.Second,
			func() bool { return readState() == "ready" },
		)
	}
}

func seedWorkspaceProfileHistory(t *testing.T, h *RuntimeHarness, agent string) {
	t.Helper()
	ctx := t.Context()
	db, err := globaldb.OpenGlobalDB(ctx, h.HomePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	created := time.Now().UTC().Add(-24 * time.Hour)
	for i := range workspaceProfileHistory {
		id := fmt.Sprintf("sess-history-%04d", i)
		var lineage *store.SessionLineage
		if depth := i % 4; depth != 0 {
			lineage = &store.SessionLineage{
				ParentSessionID: fmt.Sprintf(
					"sess-history-%04d",
					i-1,
				),
				RootSessionID: fmt.Sprintf("sess-history-%04d", i-depth),
				Kind:          store.LineageKindProvenance,
				SpawnDepth:    depth,
			}
		}
		meta := store.SessionMeta{
			ID:            id,
			AgentName:     agent,
			Provider:      "acpmock",
			ProfileID:     store.DefaultProfileID,
			WorkspaceID:   h.WorkspaceID,
			State:         "stopped",
			RuntimeStatus: store.SessionRuntimeUnbound,
			StopReason:    new(store.StopCompleted),
			Lineage:       lineage,
			CreatedAt:     created,
			UpdatedAt:     created,
		}
		if err := store.WriteSessionMeta(
			store.SessionMetaFile(filepath.Join(h.HomePaths.SessionsDir, id)),
			&meta,
		); err != nil {
			t.Fatal(err)
		}
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID: id, AgentName: agent, Provider: meta.Provider, ProfileID: meta.ProfileID, WorkspaceID: h.WorkspaceID,
			State: meta.State, RuntimeStatus: meta.RuntimeStatus, StopReason: store.StopCompleted,
			Lineage: lineage, CreatedAt: created, UpdatedAt: created,
		}); err != nil {
			t.Fatal(err)
		}
		// Archive each member by itself. In versions before #2433, the tree archive can read the complete
		// workspace several times and use the time limit of the test before the first measurement.
		if i%8 == 3 {
			for member := i - 3; member <= i; member++ {
				if _, err := db.SetSessionArchived(
					ctx, h.WorkspaceID, fmt.Sprintf("sess-history-%04d", member), true,
				); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	rows, err := db.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.WorkspaceID, Archive: store.SessionArchiveOnly,
	})
	if err != nil || len(rows) != 1000 {
		t.Fatalf("archived history contains %d sessions, want 1000: %v", len(rows), err)
	}
}
