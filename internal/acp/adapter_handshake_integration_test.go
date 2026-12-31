//go:build integration && !windows

package acp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acpadapter"
	"github.com/compozy/compozy/internal/mcpbridge"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/toolmeta"
	shellquote "github.com/kballard/go-shellquote"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Invariant: locked adapters initialize without an account and keep the hosted bearer private during session/new.
// Owner: ACP client, opt-in external integration suite.
func TestACPIntegrationAdapterHandshakes(t *testing.T) {
	if os.Getenv("COMPOZY_TEST_ACP_BASELINES") != "1" {
		t.Skip("set COMPOZY_TEST_ACP_BASELINES=1 to install the locked adapters from npm")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := acpadapter.Adapters()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"claude-agent-acp", "codex-acp", "pi-acp"} {
		t.Run("Should initialize "+id, func(t *testing.T) {
			t.Parallel()
			index := slices.IndexFunc(adapters, func(a acpadapter.Adapter) bool { return a.ID == id })
			if index < 0 {
				t.Fatalf("no locked adapter for %s", id)
			}
			// Only npm needs the network. The adapter receives no account, repository, or runner settings.
			env := []string{
				"HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(),
				"PATH=" + filepath.Dir(node) + ":/usr/bin:/bin",
				"CI=true", "DO_NOT_TRACK=1",
			}
			if id == "codex-acp" {
				// The managed bridge omits the duplicate CLI. Keep the host CLI
				// outside the adapter store and expose it only to Codex.
				cli := os.Getenv("COMPOZY_TEST_CODEX_CLI")
				if !filepath.IsAbs(cli) {
					t.Fatal("COMPOZY_TEST_CODEX_CLI must identify the native Codex executable")
				}
				env = append(env, "CODEX_PATH="+cli)
			}
			manager, err := acpadapter.New(acpadapter.Options{
				Root: t.TempDir(), Handshake: VerifyAdapter,
				Environment: func() []string {
					return append(
						slices.Clone(env),
						"npm_config_ignore_scripts=true",
						"npm_config_update_notifier=false",
					)
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if err := manager.Shutdown(ctx); err != nil {
					t.Errorf("stop adapter installer: %v", err)
				}
			}()
			installCtx, cancelInstall := context.WithTimeout(t.Context(), 3*time.Minute)
			lease, err := manager.Acquire(installCtx, id, acpadapter.Request{})
			cancelInstall()
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
			if lease.Version != adapters[index].Baseline {
				t.Fatalf("installed %s, want locked version %s", lease.Version, adapters[index].Baseline)
			}
			// Keep npm files separate from files that the adapter writes.
			home, tmp := t.TempDir(), t.TempDir()
			runtimeEnv := slices.Clone(env)
			runtimeEnv[0], runtimeEnv[1] = "HOME="+home, "TMPDIR="+tmp
			runtimeEnv = adapterProbeEnvironment(t, id, runtimeEnv)
			opts, err := normalizeAuthStartOpts(SessionInspectionRequest{
				AgentName: id, Command: shellquote.Join(node, lease.Entry), Cwd: t.TempDir(), Env: runtimeEnv,
			})
			if err != nil {
				t.Fatal(err)
			}
			var logs, output, stderr adapterTrace
			logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			launcher := newLocalLauncher(logger, defaultStopTimeout, 0)
			launcher.stderrSink = &stderr
			opts.Launcher = adapterCaptureLauncher{localLauncher: launcher, output: &output}
			driver := New(WithLogger(logger))
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			started := time.Now()
			process, err := driver.startInitializedProcess(ctx, opts)
			if process != nil {
				defer stopProcess(t, driver, process)
			}
			if err != nil {
				// Preserve the size and timing of the exchange without exposing frames or credentials.
				t.Fatalf("initialize %s@%s after %s (stdout_bytes=%d stderr_bytes=%d): %v",
					id, lease.Version, time.Since(started), len(output.String()), len(stderr.String()), err)
			}
			t.Logf("%s@%s completed launch and initialize in %s", id, lease.Version, time.Since(started))
			caps := capturedAdapterMCP(t, output.String())
			t.Logf("%s@%s mcpCapabilities acp=%t http=%t sse=%t providers=%t",
				id, lease.Version, caps.Acp, caps.Http, caps.Sse, process.CapsSnapshot().SupportsProviders)
			var providerCanary string
			if id != "pi-acp" {
				if !process.CapsSnapshot().SupportsProviders {
					t.Errorf("%s@%s did not advertise providers capability", id, lease.Version)
				} else {
					ctx, stopProbe := context.WithTimeout(t.Context(), 15*time.Second)
					providerCanary = probeAdapterProvidersSet(
						ctx,
						t,
						driver,
						id,
						process,
						[]string{home, tmp, opts.Cwd},
						&logs,
						&output,
						&stderr,
					)
					stopProbe()
				}
			}
			if id != "pi-acp" && caps.Acp {
				probeAdapterMCPOverACP(t, id, shellquote.Join(node, lease.Entry), env)
			}
			if id != "pi-acp" && caps.Http {
				ctx, stopProbe := context.WithTimeout(t.Context(), 30*time.Second)
				defer stopProbe()
				probeAdapterBearer(
					ctx,
					t,
					process,
					[]string{home, tmp, opts.Cwd},
					providerCanary,
					&logs,
					&output,
					&stderr,
				)
			}
		})
	}
}

// The normal terminal buffer keeps only its tail. Search the complete handshake and session output.
type adapterTrace struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (b *adapterTrace) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.Write(data)
}

func (b *adapterTrace) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}

// Capture only the isolated adapter stream. Never print frames or arguments.
type adapterCaptureLauncher struct {
	*localLauncher
	output io.Writer
}

func (l adapterCaptureLauncher) Launch(ctx context.Context, spec LaunchSpec) (Handle, error) {
	handle, err := l.localLauncher.Launch(ctx, spec)
	if err != nil {
		return nil, err
	}
	return adapterCaptureHandle{Handle: handle, output: l.output}, nil
}

type adapterCaptureHandle struct {
	Handle
	output io.Writer
}

func (h adapterCaptureHandle) Stdout() io.ReadCloser {
	stream := h.Handle.Stdout()
	return struct {
		io.Reader
		io.Closer
	}{io.TeeReader(stream, h.output), stream}
}

func capturedAdapterMCP(t *testing.T, output string) acpsdk.McpCapabilities {
	t.Helper()
	for line := range strings.SplitSeq(output, "\n") {
		var frame struct {
			Result *acpsdk.InitializeResponse `json:"result"`
		}
		if err := json.Unmarshal(
			[]byte(line),
			&frame,
		); err == nil && frame.Result != nil &&
			frame.Result.ProtocolVersion != 0 {
			return frame.Result.AgentCapabilities.McpCapabilities
		}
	}
	t.Fatal("missing initialize result in the adapter stream")
	return acpsdk.McpCapabilities{}
}

type adapterCanaryEndpoint struct {
	http.Handler
	posts atomic.Int64
}

func (s *adapterCanaryEndpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.posts.Add(1)
	}
	s.Handler.ServeHTTP(w, r)
}

func (*adapterCanaryEndpoint) Close() error { return nil }

type adapterProviderProxyFixture struct {
	server        *httptest.Server
	route         ProviderRoute
	canary        string
	modelHits     atomic.Int32
	authFailures  atomic.Int32
	otherRequests atomic.Int32
}

func startAdapterProviderProxyFixture(t *testing.T, adapterID string) *adapterProviderProxyFixture {
	t.Helper()
	canary := "compozy-provider-proxy-" + rand.Text()
	fixture := &adapterProviderProxyFixture{canary: canary}
	isClaude := adapterID == "claude-agent-acp"

	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorized := r.Header.Get("Authorization") == "Bearer "+canary
		if isClaude {
			authorized = r.Header.Get("X-Api-Key") == canary
		}
		if !authorized {
			fixture.authFailures.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body string
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			fixture.modelHits.Add(1)
			if isClaude {
				body = `{"data":[{"id":"claude-sonnet-4-6","type":"model","display_name":"Claude Sonnet 4.6",` +
					`"created_at":"2026-02-17T00:00:00Z"}],"first_id":"claude-sonnet-4-6",` +
					`"last_id":"claude-sonnet-4-6","has_more":false}`
			} else {
				body = `{"object":"list","data":[{"id":"gpt-5.5","object":"model","created":0,"owned_by":"fixture"}]}`
			}
		case isClaude && r.Method == http.MethodPost && r.URL.Path == "/v1/messages/count_tokens":
			body = `{"input_tokens":1}`
		default:
			fixture.otherRequests.Add(1)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, body); err != nil && r.Context().Err() == nil {
			t.Errorf("write %s provider proxy fixture response", adapterID)
		}
	}))
	t.Cleanup(fixture.server.Close)

	if isClaude {
		fixture.route = NewProviderRoute(
			"probe-claude-route",
			"main",
			"anthropic",
			fixture.server.URL,
			map[string]string{"X-Api-Key": canary},
		)
	} else {
		fixture.route = NewProviderRoute(
			"probe-codex-route",
			"openai",
			"openai",
			fixture.server.URL+"/v1",
			map[string]string{"Authorization": "Bearer " + canary},
		)
	}
	return fixture
}

func probeAdapterProvidersSet(
	ctx context.Context,
	t *testing.T,
	driver *Driver,
	adapterID string,
	process *AgentProcess,
	roots []string,
	logs ...*adapterTrace,
) string {
	t.Helper()
	fixture := startAdapterProviderProxyFixture(t, adapterID)
	done := make(chan struct{})
	var observed adapterArgvObservations
	var monitor sync.WaitGroup
	monitor.Go(func() {
		observed = observeAdapterArgv(ctx, process.PID, done, fixture.canary)
	})
	err := driver.applyProviderRoute(ctx, process, StartOpts{
		AgentName:       adapterID,
		ProviderName:    adapterID,
		ProviderRouting: &StartProviderRouting{Route: fixture.route},
	})
	close(done)
	monitor.Wait()
	if err != nil {
		t.Errorf(
			"%s rejected providers/set (model_hits=%d auth_failures=%d)",
			adapterID,
			fixture.modelHits.Load(),
			fixture.authFailures.Load(),
		)
	}
	if err == nil && process.ProviderRouteIdentity() != fixture.route.Identity() {
		t.Errorf("%s did not record provider route identity after providers/set", adapterID)
	}
	if fixture.authFailures.Load() > 0 {
		t.Errorf("%s sent %d unauthorized provider proxy requests", adapterID, fixture.authFailures.Load())
	}
	if fixture.modelHits.Load() == 0 {
		t.Errorf("%s did not discover models from GET /v1/models during providers/set", adapterID)
	}
	if observed.leaked[0] {
		t.Errorf("%s exposed providers/set header in process arguments", adapterID)
	}
	if observed.samples == 0 {
		t.Errorf("%s produced no process argument sample during providers/set", adapterID)
	}
	t.Cleanup(func() {
		files, persisted := countAdapterFiles(t, roots, fixture.canary, adapterID+" providers/set credential")
		for _, log := range logs {
			if strings.Contains(log.String(), fixture.canary) {
				t.Errorf("%s exposed providers/set header in output", adapterID)
			}
		}
		t.Logf(
			"%s providers/set model_hits=%d auth_failures=%d other_requests=%d "+
				"argv_samples=%d files=%d persisted_matches=%d",
			adapterID,
			fixture.modelHits.Load(),
			fixture.authFailures.Load(),
			fixture.otherRequests.Load(),
			observed.samples,
			files,
			persisted,
		)
	})
	return fixture.canary
}

func probeAdapterBearer(
	ctx context.Context,
	t *testing.T,
	process *AgentProcess,
	roots []string,
	providerCanary string,
	logs ...*adapterTrace,
) {
	t.Helper()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: toolmeta.HostedServerName, Version: "1"}, nil)
	probe := &adapterCanaryEndpoint{Handler: sdkmcp.NewStreamableHTTPHandler(
		func(*http.Request) *sdkmcp.Server { return server },
		&sdkmcp.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true},
	)}
	server.AddTool(adapterProbeTool(), func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		return &sdkmcp.CallToolResult{}, nil
	})
	listed := make(chan struct{})
	var lists atomic.Int32
	server.AddReceivingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			result, err := next(ctx, method, req)
			if method == "tools/list" && err == nil && lists.Add(1) == 1 {
				close(listed)
			}
			return result, err
		}
	})
	endpoint, err := mcpbridge.StartDirect(ctx, toolmeta.HostedServerName, probe, process.logger)
	if err != nil {
		t.Fatal("cannot start the isolated HTTP probe")
	}
	if err := process.setSessionMCPServers(
		[]acpsdk.McpServer{httpMCPServer(endpoint)},
		[]*mcpbridge.Bridge{endpoint},
	); err != nil {
		t.Fatal("cannot attach the isolated HTTP probe")
	}
	token := strings.TrimPrefix(endpoint.AuthorizationHeader(), "Bearer ")
	done := make(chan struct{})
	var observed adapterArgvObservations
	var monitor sync.WaitGroup
	monitor.Go(func() {
		observed = observeAdapterArgv(ctx, process.PID, done, token, providerCanary)
	})
	started := time.Now()
	_, err = process.sendControlRequest[wireSessionSetupResponse](
		ctx, acpsdk.AgentMethodSessionNew,
		wireNewSessionRequest{Cwd: process.Cwd, McpServers: process.sessionMCPServers()},
	)
	elapsed := time.Since(started)
	if err == nil {
		select {
		case <-listed:
		case <-ctx.Done():
		}
	}
	ready := time.Since(started)
	close(done)
	monitor.Wait()
	outcome := "accepted"
	if err != nil {
		outcome = "refused"
		if IsAuthRequiredError(err) {
			outcome = "auth_required"
		}
	}
	if observed.leaked[0] {
		t.Error("adapter exposed the hosted bearer in a process argument")
	}
	if observed.leaked[1] {
		t.Error("adapter exposed the providers/set credential in a session/new process argument")
	}
	if observed.samples == 0 {
		t.Error("no process argument sample was available")
	}
	// Shutdown can flush logs and persisted session state.
	t.Cleanup(func() {
		files, persisted := countAdapterFiles(t, roots, token, "hosted MCP bearer")
		for _, log := range logs {
			if strings.Contains(log.String(), token) {
				t.Error("adapter exposed the hosted bearer in its output")
			}
		}
		t.Logf(
			"HTTP session/new=%s duration=%s ready=%s tool_lists=%d authenticated_posts=%d "+
				"argv_samples=%d processes=%d files=%d persisted_matches=%d",
			outcome,
			elapsed,
			ready,
			lists.Load(),
			probe.posts.Load(),
			observed.samples,
			len(observed.pids),
			files,
			persisted,
		)
		if probe.posts.Load() == 0 || lists.Load() == 0 {
			t.Error("the adapter did not discover the hosted canary tool")
		}
	})
}

type adapterArgvObservations struct {
	samples int
	pids    map[int]bool
	leaked  []bool
}

func observeAdapterArgv(ctx context.Context, root int, done <-chan struct{}, tokens ...string) adapterArgvObservations {
	observed := adapterArgvObservations{
		pids:   map[int]bool{},
		leaked: make([]bool, len(tokens)),
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		snapshot, err := procutil.ScanProcessDescendants(ctx, []int{root}, nil)
		if err == nil && snapshot.Supported {
			rows := adapterProcesses(root, snapshot.Processes)
			procutil.EnrichProcesses(ctx, rows)
			for _, p := range rows {
				if p.Command != "" {
					observed.samples++
					observed.pids[p.PID] = true
					for i, token := range tokens {
						if token != "" && strings.Contains(p.Command, token) {
							observed.leaked[i] = true
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return observed
		case <-done:
			return observed
		case <-ticker.C:
		}
	}
}

// Linux can return a host-wide snapshot if a child exits during the scan.
func adapterProcesses(root int, rows []procutil.ScannedProcess) []procutil.ScannedProcess {
	parents := make(map[int]int, len(rows))
	for _, row := range rows {
		parents[row.PID] = row.PPID
	}
	return slices.DeleteFunc(rows, func(row procutil.ScannedProcess) bool {
		for pid, steps := row.PID, 0; pid > 1 && steps <= len(rows); pid, steps = parents[pid], steps+1 {
			if pid == root {
				return false
			}
		}
		return true
	})
}

func countAdapterFiles(t *testing.T, roots []string, token, label string) (int, int) {
	t.Helper()
	files := 0
	matches := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files++
			if bytes.Contains(data, []byte(token)) || strings.Contains(path, token) {
				matches++
			}
			return nil
		})
		if err != nil {
			t.Error("cannot inspect isolated adapter files")
		}
	}
	if matches > 0 {
		t.Errorf("adapter persisted the %s in %d isolated file(s)", label, matches)
	}
	return files, matches
}
