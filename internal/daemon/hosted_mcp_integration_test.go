//go:build integration && !windows

package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/udsapi"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/mcpbridge"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

// Invariant: separate clients of the same turn can reuse a wire ID without sharing an implicit delegation key.
func TestHostedMCPDelegationIntegration(t *testing.T) {
	for _, transport := range []string{"http", "stdio"} {
		t.Run("Should isolate matching request IDs over "+transport, func(t *testing.T) {
			t.Parallel()
			d, manager, workspace := newSubagentDaemonIntegration(t)
			parent, caller := startSubagentIntegrationParent(t, manager, workspace)
			run, err := manager.ActivePromptRun(t.Context(), parent.ID)
			if err != nil {
				t.Fatal(err)
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: manager, Subagents: d.SubagentService, Workspaces: nativeTestWorkspaceService(t),
			}, nativeApproveAllPolicyInputs())
			req := mcp.HostedLaunchRequest{
				SessionID:   parent.ID,
				Codex:       transport == "http",
				WorkspaceID: workspace,
				ProfileID:   parent.Info().ProfileID,
				AgentName:   parent.Info().AgentName,
				EagerTools:  true,
			}
			proxy, launch := newHostedTransport(t, registry, req, run.RunID, run.Generation)
			var first, second hostedExchange
			if transport == "http" {
				endpoint := hostedTransportHTTP(t, proxy, launch, req.SessionID)
				first, second = hostedHTTPExchange(t, endpoint), hostedHTTPExchange(t, endpoint)
			} else {
				first = hostedStdioExchange(t, proxy, launch, req.SessionID)
				// A separate proxy of this parent has its own bind and JSON-RPC counter.
				other, next := newHostedTransport(t, registry, req, run.RunID, run.Generation)
				second = hostedStdioExchange(t, other, next, req.SessionID)
			}
			delegate := func(client hostedExchange, id int, meta, key string) string {
				t.Helper()
				frame := fmt.Sprintf(
					`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"compozy__subagent_delegate","arguments":{"task":"child work"%s}%s}}`,
					id,
					key,
					meta,
				)
				reply := client(frame)
				if reply.ID != id || reply.Result.IsError || reply.Result.Structured["subagent_id"] == nil {
					t.Fatalf("delegate reply = %s", reply.Raw)
				}
				idValue, _ := reply.Result.Structured["subagent_id"].(string)
				if idValue == "" {
					t.Fatal("missing delegation ID")
				}
				return idValue
			}
			left, right := delegate(first, 1, "", ""), delegate(second, 1, "", "")
			if left == right {
				t.Fatal("two clients shared a delegation")
			}
			const provider = `,"_meta":{"toolCallId":"provider-id","compozyHostedRequestId":"forged"}`
			const explicit = `,"idempotency_key":"explicit-key"`
			byProvider, byKey := delegate(first, 2, provider, ""), delegate(first, 3, "", explicit)
			if delegate(second, 2, provider, "") != byProvider || delegate(second, 3, "", explicit) != byKey {
				t.Fatal("a provider ID or explicit idempotency key lost its priority")
			}
			db := d.registry.(store.SubagentStore)
			page, err := db.ListSubagents(
				t.Context(),
				store.SubagentListQuery{WorkspaceID: workspace, ParentSessionID: parent.ID, Limit: 10},
			)
			if err != nil || len(page.Items) != 4 {
				t.Fatalf("delegations = %d, want four: %v", len(page.Items), err)
			}
			for _, id := range []string{left, right, byProvider, byKey} {
				row, err := db.GetSubagent(t.Context(), workspace, id)
				if err != nil || row.ParentTurnID != caller.TurnID || row.ParentSessionID != parent.ID {
					t.Fatalf("missing delegation of the active turn: %v", err)
				}
			}
		})
	}
}

type hostedTransportRegistry struct{ tools.Registry }

func (r hostedTransportRegistry) Call(
	ctx context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	var input struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(req.Input, &input); err != nil {
		return tools.ToolResult{}, err
	}
	switch input.Name {
	case "compozy":
		return r.Registry.Call(ctx, scope, req)
	case "missing":
		return tools.ToolResult{}, tools.NewToolError(
			tools.ErrorCodeNotFound,
			req.ToolID,
			"missing skill",
			tools.ErrToolNotFound,
			tools.ReasonToolUnknown,
		)
	case "approval":
		return tools.ToolResult{}, tools.NewToolError(
			tools.ErrorCodeApprovalRequired,
			req.ToolID,
			"approval required",
			tools.ErrToolApprovalRequired,
			tools.ReasonApprovalRequired,
		)
	case "image":
		return tools.ToolResult{
			Content: []tools.ToolContent{{Type: "image", Data: json.RawMessage(`"aW1n"`), MIMEType: "image/png"}},
		}, nil
	case "large":
		return tools.ToolResult{Content: []tools.ToolContent{{Type: "text", Text: strings.Repeat("a", 256<<10)}}}, nil
	}
	return tools.ToolResult{Content: []tools.ToolContent{{Type: "text", Text: "ok"}}}, nil
}

type hostedTransportApprovals chan terminalApprovalCaptureCall

func (approvals hostedTransportApprovals) RequestToolApproval(
	ctx context.Context, scope tools.Scope, request *tools.CallRequest, view *tools.ToolView,
) error {
	capture := &terminalApprovalCapture{}
	if err := capture.RequestToolApproval(ctx, scope, request, view); err != nil {
		return err
	}
	select {
	case approvals <- capture.calls[0]:
		return nil
	default:
		return errors.New("unexpected hosted approval")
	}
}

func hostedNativeTransportFixture(
	t *testing.T,
	approvals tools.ApprovalBridge,
) (tools.Registry, mcp.HostedLaunchRequest) {
	t.Helper()
	sessions := &nativeSessionAgentManager{
		StubSessionManager: *nativeTestSessionManager("ws"),
		agent:              testPromptAgent("Read fixture skills."),
	}
	workspace := nativeTestWorkspaceService(t)
	policy := nativeApproveAllPolicyInputs()
	if approvals != nil {
		policy.SystemPermissionMode = tools.PermissionModeDenyAll
	}
	registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
		Skills:            newLoadedNativeSkillRegistry(t),
		Sessions:          sessions,
		Workspaces:        workspace,
		WorkspaceResolver: workspace,
	}, tools.NewStaticPolicyInputResolver(policy), nil, tools.WithApprovalBridge(approvals))
	req := mcp.HostedLaunchRequest{
		SessionID:   "sess-1",
		ProfileID:   store.DefaultProfileID,
		WorkspaceID: "ws",
		AgentName:   sessions.agent.Name,
		EagerTools:  true,
	}
	return registry, req
}

// Invariant: the hosted service preserves native results and counts only ready launches in the doctor.
func TestHostedMCPTransportIntegration(t *testing.T) {
	t.Parallel()
	approvals := make(hostedTransportApprovals, 2)
	registry, req := hostedNativeTransportFixture(t, approvals)
	proxy, launch := newHostedTransport(t, hostedTransportRegistry{registry}, req, "run", 1)
	httpEndpoint := hostedTransportHTTP(t, proxy, launch, req.SessionID)
	direct := hostedHTTPExchange(t, httpEndpoint)
	monitor := newRuntimeMemoryMonitor(time.Minute, time.Now(), nil)
	monitor.bindSessionMemory(nil, proxy.service)
	counts := func(wantHTTP, wantStdio int64) {
		t.Helper()
		monitor.capture(runtimeMemoryPhasePeriodic, true)
		snapshot := monitor.RuntimeMemorySnapshot()
		if snapshot.HostedSessionsHTTP != wantHTTP || snapshot.HostedSessionsStdio != wantStdio {
			t.Fatalf(
				"doctor counted %d HTTP and %d stdio sessions, want %d and %d",
				snapshot.HostedSessionsHTTP,
				snapshot.HostedSessionsStdio,
				wantHTTP,
				wantStdio,
			)
		}
	}
	counts(0, 0)
	req.SessionID = "sess-2"
	stdioLaunch, err := proxy.service.Launch(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err := proxy.service.ArmLaunch(t.Context(), req.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := proxy.service.BindRun(t.Context(), req.SessionID, "run", 1); err != nil {
		t.Fatal(err)
	}
	stdio := hostedStdioExchange(t, proxy, stdioLaunch, req.SessionID)
	for i, name := range []string{"ok", "missing", "approval", "compozy", "image", "large"} {
		request := fmt.Sprintf(
			`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"compozy__skill_view","arguments":{"name":%q}}}`,
			i+1,
			name,
		)
		left, right := direct(request), stdio(request)
		if !reflect.DeepEqual(left.Result, right.Result) ||
			left.Result.IsError != (name == "missing" || name == "approval") ||
			len(left.Result.Content) == 0 ||
			left.ID != i+1 ||
			right.ID != i+1 {
			t.Fatalf("different or incomplete %s result over stdio and HTTP", name)
		}
		content := left.Result.Content[0]
		switch name {
		case "missing", "approval":
			want := tools.ErrorCodeNotFound
			if name == "approval" {
				want = tools.ErrorCodeApprovalRequired
			}
			payload, _ := left.Result.Structured["error"].(map[string]any)
			if payload["code"] != string(want) {
				t.Fatalf("hosted error = %v, want %s", payload, want)
			}
		case "compozy":
			skill, _ := left.Result.Structured["skill"].(map[string]any)
			body, _ := left.Result.Structured["content"].(string)
			if skill["name"] != "compozy" || body == "" {
				t.Fatal("the approved call did not read the bundled skill")
			}
			for _, sessionID := range []string{"sess-1", "sess-2"} {
				select {
				case approval := <-approvals:
					if approval.scope.SessionID != sessionID || approval.scope.RunID != "run" ||
						approval.request.ToolID != tools.ToolIDSkillView || approval.request.ApprovalToken != "" ||
						!approval.view.Decision.ApprovalRequired {
						t.Fatal("approval did not match the hosted call")
					}
				default:
					t.Fatal("the hosted call ran without an approval")
				}
			}
		case "image":
			if content.Type != "image" || content.Data != "aW1n" || content.MIMEType != "image/png" {
				t.Error("image data changed")
			}
		case "large":
			if len(content.Text) != 256<<10 {
				t.Error("large result was truncated")
			}
		case "ok":
			if content.Text != "ok" {
				t.Error("unexpected success result")
			}
		}
	}
	for _, id := range []string{"sess-1", "sess-2"} {
		if err := proxy.service.WaitForBind(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	counts(1, 1)
	if err := httpEndpoint.Close(); err != nil {
		t.Fatal(err)
	}
	counts(0, 1)
	proxy.service.ReleaseSession(t.Context(), "sess-2")
	counts(0, 0)
}

type hostedShutdownRegistry struct {
	tools.Registry
	calls          atomic.Int32
	started, ended chan struct{}
}

func (r *hostedShutdownRegistry) Call(
	ctx context.Context,
	_ tools.Scope,
	_ tools.CallRequest,
) (tools.ToolResult, error) {
	if r.calls.Add(1) != 1 {
		return tools.ToolResult{}, errors.New("unexpected call after shutdown")
	}
	close(r.started)
	<-ctx.Done()
	close(r.ended)
	return tools.ToolResult{}, ctx.Err()
}

// The session manager must revoke the launch even while its HTTP listener remains open.
func TestHostedMCPShutdownIntegration(t *testing.T) {
	t.Parallel()
	native, _ := hostedNativeTransportFixture(t, nil)
	registry := &hostedShutdownRegistry{Registry: native, started: make(chan struct{}), ended: make(chan struct{})}
	proxy := newHostedTransportProxy(t, registry)
	d, manager, workspace := newSubagentDaemonWithSetup(t, nil, "", func(d *Daemon) {
		factory := d.newSessionManager
		d.newSessionManager = func(ctx context.Context, deps SessionManagerDeps) (SessionManager, error) {
			deps.HostedMCP = hostedMCPLauncher(proxy.service)
			return factory(ctx, deps)
		}
	})
	parent, _ := startSubagentIntegrationParent(t, manager, workspace)
	run, err := manager.ActivePromptRun(t.Context(), parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	launch := launchHostedTransport(t, proxy.service, mcp.HostedLaunchRequest{
		SessionID: parent.ID, WorkspaceID: workspace, ProfileID: parent.Info().ProfileID,
		AgentName: parent.Info().AgentName, EagerTools: true,
	}, run.RunID, run.Generation)
	endpoint := hostedTransportHTTP(t, proxy, launch, parent.ID)
	const payload = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"compozy__skill_view","arguments":{"name":"compozy"}}}`
	client := &http.Client{Timeout: 2 * d.gracefulShutdownTimeout()}
	defer client.CloseIdleConnections()
	post := func() (int, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint.URL(), strings.NewReader(payload))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Authorization", endpoint.AuthorizationHeader())
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
		res, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		_, err = io.Copy(io.Discard, res.Body)
		return res.StatusCode, errors.Join(err, res.Body.Close())
	}
	done := make(chan error, 1)
	go func() {
		_, err := post()
		done <- err
	}()
	select {
	case <-registry.started:
	case err := <-done:
		t.Fatalf("the hosted call ended before shutdown: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon did not start the hosted call")
	}
	budget := d.gracefulShutdownTimeout()
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	if err := d.Shutdown(ctx); err != nil || ctx.Err() != nil {
		t.Fatalf("daemon shutdown exceeded its %s budget or failed: %v", budget, err)
	}
	select {
	case <-registry.ended:
	default:
		t.Fatal("the daemon returned before it canceled the hosted tool")
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("the client did not observe the end of the hosted call")
	}
	if code, err := post(); err != nil || code != http.StatusGone || registry.calls.Load() != 1 {
		t.Fatalf("old token after shutdown = HTTP %d, calls = %d: %v", code, registry.calls.Load(), err)
	}
}

func newHostedTransport(
	t *testing.T,
	registry tools.Registry,
	req mcp.HostedLaunchRequest,
	runID string,
	generation int64,
) (*hostedSkillTestClient, compozyconfig.MCPServer) {
	t.Helper()
	proxy := newHostedTransportProxy(t, registry)
	return proxy, launchHostedTransport(t, proxy.service, req, runID, generation)
}

func newHostedTransportProxy(t *testing.T, registry tools.Registry) *hostedSkillTestClient {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	owner, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	proxy := &hostedSkillTestClient{
		peer: mcp.PeerInfo{
			PID:            os.Getpid(),
			UID:            os.Getuid(),
			GID:            os.Getgid(),
			UserSID:        owner.Uid,
			ExecutablePath: executable,
			Supported:      true,
		},
	}
	service, err := mcp.NewHostedService(&mcp.HostedConfig{
		Enabled: true, ExpectedBinary: executable, BindNonceTTL: 15 * time.Second,
		Registry: func() tools.Registry { return registry }, ProxyClient: proxy,
	})
	if err != nil {
		t.Fatal(err)
	}
	proxy.service = service
	router := gin.New()
	udsapi.RegisterRoutes(router, &udsapi.Handlers{BaseHandlers: core.NewBaseHandlers(nil), HostedMCP: service})
	proxy.router = router
	return proxy
}

func launchHostedTransport(
	t *testing.T, service *mcp.HostedService, req mcp.HostedLaunchRequest, runID string, generation int64,
) compozyconfig.MCPServer {
	t.Helper()
	launch, err := service.Launch(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.ReleaseSession(t.Context(), req.SessionID) })
	if err := service.ArmLaunch(t.Context(), req.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := service.BindRun(t.Context(), req.SessionID, runID, generation); err != nil {
		t.Fatal(err)
	}
	return launch
}

func hostedTransportHTTP(
	t *testing.T,
	proxy *hostedSkillTestClient,
	launch compozyconfig.MCPServer,
	id string,
) *mcpbridge.Bridge {
	t.Helper()
	endpoint, err := proxy.service.StartHostedHTTP(t.Context(), id, launch)
	if err != nil || endpoint == nil {
		t.Fatalf("expected a direct hosted endpoint: %v", err)
	}
	t.Cleanup(func() {
		if err := endpoint.Close(); err != nil {
			t.Error(err)
		}
	})
	return endpoint
}

type hostedExchange func(string) hostedReply

type hostedReply struct {
	ID     int    `json:"id"`
	Raw    []byte `json:"-"`
	Result struct {
		IsError bool `json:"isError"`
		Tools   []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MIMEType string `json:"mimeType"`
		} `json:"content"`
		Structured map[string]any `json:"structuredContent"`
	} `json:"result"`
}

func decodeHostedReply(t *testing.T, raw []byte) hostedReply {
	t.Helper()
	var response hostedReply
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("invalid hosted response: %v", err)
	}
	response.Raw = raw
	return response
}

func hostedHTTPExchange(t *testing.T, endpoint *mcpbridge.Bridge) hostedExchange {
	t.Helper()
	client := &http.Client{Timeout: 20 * time.Second}
	return func(payload string) hostedReply {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint.URL(), strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", endpoint.AuthorizationHeader())
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(response.Body)
		if err := errors.Join(readErr, response.Body.Close()); err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("hosted HTTP call = %d: %s, %v", response.StatusCode, body, err)
		}
		for line := range bytes.SplitSeq(body, []byte("\n")) {
			if data, ok := bytes.CutPrefix(line, []byte("data:")); ok && len(bytes.TrimSpace(data)) != 0 {
				return decodeHostedReply(t, data)
			}
		}
		return decodeHostedReply(t, body)
	}
}

func hostedStdioExchange(
	t *testing.T,
	proxy *hostedSkillTestClient,
	launch compozyconfig.MCPServer,
	id string,
) hostedExchange {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	client, server := net.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- mcp.RunHostedProxy(ctx, proxy, mcp.HostedProxyOptions{
			SessionID: id, Nonce: launch.Args[slices.Index(launch.Args, toolmeta.HostedBindNonceFlag)+1],
			Stdin: server, Stdout: server,
		})
	}()
	t.Cleanup(func() {
		cancel()
		if err := errors.Join(server.Close(), client.Close()); err != nil {
			t.Error(err)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("stdio proxy did not stop")
		}
	})
	reader := bufio.NewReader(client)
	send := func(payload string) {
		t.Helper()
		if err := client.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(client, payload+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	exchange := func(payload string) hostedReply {
		t.Helper()
		send(payload)
		raw, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		return decodeHostedReply(t, raw)
	}
	initial := exchange(
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"hosted-test","version":"1"}}}`,
	)
	if initial.ID != 0 || !bytes.Contains(initial.Raw, []byte("protocolVersion")) {
		t.Fatal("stdio initialization failed")
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return exchange
}

// Run the heap sample alone so other daemon tests cannot change the result.
func TestHostedMCPHeapIntegration(t *testing.T) {
	t.Parallel()
	const isolated = "COMPOZY_TEST_HOSTED_MCP_HEAP"
	if os.Getenv(isolated) != "1" {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestHostedMCPHeapIntegration$", "-test.v")
		cmd.Env = append(os.Environ(), isolated+"=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated hosted heap sample failed: %v\n%s", err, output)
		}
		t.Log(string(output))
		return
	}
	registry, req := hostedNativeTransportFixture(t, nil)
	proxy, launch := newHostedTransport(t, registry, req, "run", 1)
	connect := func(server compozyconfig.MCPServer) {
		t.Helper()
		endpoint := hostedTransportHTTP(t, proxy, server, req.SessionID)
		list := hostedHTTPExchange(t, endpoint)(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if list.ID != 1 || len(list.Result.Tools) == 0 || list.Result.Tools[0].Name == "" {
			t.Fatal("the hosted endpoint did not serve the native catalog")
		}
		if err := proxy.service.WaitForBind(t.Context(), req.SessionID); err != nil {
			t.Fatal(err)
		}
	}
	heap := func() uint64 {
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	connect(launch)
	before := heap()
	const additional = 16
	for i := range additional {
		id := fmt.Sprintf("more-%d", i)
		req.SessionID = id
		server, err := proxy.service.Launch(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { proxy.service.ReleaseSession(t.Context(), id) })
		if err := proxy.service.ArmLaunch(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		connect(server)
	}
	after := heap()
	if direct, stdio := proxy.service.HostedSessionCounts(); direct != 1+additional || stdio != 0 {
		t.Fatalf("got %d direct sessions and %d helpers", direct, stdio)
	}
	growth := after - min(before, after)
	t.Logf("additional_sessions=%d heap_growth_bytes=%d bytes_per_session=%d", additional, growth, growth/additional)
	if growth > additional*1_000_000 {
		t.Fatalf("hosted heap growth exceeds 1 MB per additional session")
	}
	snapshot, err := procutil.ScanProcessDescendants(t.Context(), []int{os.Getpid()}, nil)
	if err != nil || !snapshot.Supported || !snapshot.Complete {
		t.Fatalf("cannot inspect hosted child processes: %v", err)
	}
	for _, row := range snapshot.Processes {
		if row.PPID == os.Getpid() {
			t.Fatal("a direct endpoint started a child process")
		}
	}
}
