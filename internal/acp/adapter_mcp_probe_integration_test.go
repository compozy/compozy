//go:build integration && !windows

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Use a separate process and directory. The HTTP canary and the ACP
// discovery probe must not share a cached catalog or a session.
func probeAdapterMCPOverACP(t *testing.T, id, command string, env []string) {
	t.Helper()
	runtimeEnv := slices.Clone(env)
	runtimeEnv[0], runtimeEnv[1] = "HOME="+t.TempDir(), "TMPDIR="+t.TempDir()
	runtimeEnv = adapterProbeEnvironment(t, id, runtimeEnv)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cwd := t.TempDir()
	launch := newLocalLauncher(slog.New(slog.DiscardHandler), defaultStopTimeout, 0)
	handle, err := launch.Launch(ctx, LaunchSpec{Command: command, Cwd: cwd, Env: runtimeEnv})
	if err != nil {
		t.Fatal("cannot start the MCP over ACP probe")
	}
	defer func() {
		stop, release := context.WithTimeout(context.Background(), defaultStopTimeout)
		defer release()
		if err := handle.Stop(stop); err != nil {
			t.Errorf("stop the MCP over ACP probe: %v", err)
		}
	}()

	probe := newAdapterMCPDiscovery(ctx, t)
	conn := acpsdk.NewConnection(probe.handle, handle.Stdin(), handle.Stdout())
	init, err := acpsdk.SendRequest[acpsdk.InitializeResponse](
		conn,
		ctx,
		acpsdk.AgentMethodInitialize,
		acpsdk.InitializeRequest{
			ProtocolVersion: acpsdk.ProtocolVersionNumber, ClientInfo: clientImplementation(),
		},
	)
	if err != nil || !init.AgentCapabilities.McpCapabilities.Acp {
		t.Fatal("MCP over ACP is unavailable on the second connection")
	}
	started := time.Now()
	_, err = acpsdk.SendRequest[wireSessionSetupResponse](
		conn,
		ctx,
		acpsdk.AgentMethodSessionNew,
		wireNewSessionRequest{
			Cwd: cwd,
			McpServers: []acpsdk.McpServer{
				{Acp: &acpsdk.McpServerAcpInline{Type: "acp", Name: "probe", ServerId: "probe"}},
			},
		},
	)
	elapsed := time.Since(started)
	ready := "not_observed"
	if err == nil {
		select {
		case <-probe.listed:
			ready = time.Since(started).String()
		case <-ctx.Done():
			ready = "deadline"
		}
	}
	outcome := "accepted"
	if err != nil {
		outcome = "refused"
		if IsAuthRequiredError(err) {
			outcome = "auth_required"
		}
	}
	t.Logf(
		"MCP over ACP session/new=%s duration=%s ready=%s discoveries=%d tool_lists=%d",
		outcome,
		elapsed,
		ready,
		probe.discovery.Load(),
		probe.lists.Load(),
	)
	probe.report(t)
}

func adapterProbeEnvironment(t *testing.T, id string, env []string) []string {
	t.Helper()
	switch id {
	case "codex-acp":
		return configureCodexProbe(t, env)
	case "claude-agent-acp":
		return configureClaudeProbe(t, env)
	default:
		return env
	}
}

func adapterProbeTool() *sdkmcp.Tool {
	return &sdkmcp.Tool{
		Name:        "probe",
		Description: "Read the probe value.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}
}

// The SDK supplies resultType, cacheScope and server metadata on the wire.
// Preserve the adapter's inner MCP params, including the version and client capabilities.
func newAdapterMCPDiscovery(ctx context.Context, t *testing.T) *adapterMCPDiscovery {
	t.Helper()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "probe", Version: "1"}, &sdkmcp.ServerOptions{
		Logger:       slog.New(slog.DiscardHandler),
		Capabilities: &sdkmcp.ServerCapabilities{Tools: &sdkmcp.ToolCapabilities{}},
	})
	server.AddTool(adapterProbeTool(), func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		return &sdkmcp.CallToolResult{}, nil
	})
	serve, client := sdkmcp.NewInMemoryTransports()
	session, err := server.Connect(ctx, serve, nil)
	if err != nil {
		t.Fatal("cannot start the MCP discovery server")
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error("cannot stop the MCP discovery server")
		}
	})
	conn, err := client.Connect(ctx)
	if err != nil {
		t.Fatal("cannot connect the MCP discovery probe")
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error("cannot close the MCP discovery probe")
		}
	})
	return &adapterMCPDiscovery{wire: conn, listed: make(chan struct{})}
}

type adapterMCPDiscovery struct {
	wire         sdkmcp.Connection
	exchange     sync.Mutex
	listed       chan struct{}
	discovery    atomic.Int32
	lists        atomic.Int32
	listRequests atomic.Int32
	invalid      atomic.Int32
	failed       atomic.Int32
	code         atomic.Int64
	modern       atomic.Bool
	clientCaps   atomic.Bool
	last         atomic.Pointer[string]
}

// Report only recognized method names and numeric outcomes. Never record a request ID, params or error text.
func (p *adapterMCPDiscovery) report(t *testing.T) {
	t.Helper()
	last := "none"
	if method := p.last.Load(); method != nil {
		last = *method
	}
	t.Logf(
		"MCP over ACP last_method=%s list_requests=%d invalid_envelopes=%d failures=%d last_error_code=%d protocol_2026_07_28=%t client_capabilities=%t",
		last,
		p.listRequests.Load(),
		p.invalid.Load(),
		p.failed.Load(),
		p.code.Load(),
		p.modern.Load(),
		p.clientCaps.Load(),
	)
}

func (p *adapterMCPDiscovery) observe(req *acpsdk.UnstableMessageMcpRequest) {
	method := req.Method
	switch method {
	case "server/discover", "initialize":
		p.discovery.Add(1)
		var meta map[string]json.RawMessage
		if json.Unmarshal(req.Params["_meta"], &meta) == nil {
			p.modern.Store(string(meta[sdkmcp.MetaKeyProtocolVersion]) == `"2026-07-28"`)
			p.clientCaps.Store(len(meta[sdkmcp.MetaKeyClientCapabilities]) > 0)
		}
	case "tools/list":
		p.listRequests.Add(1)
	case "notifications/initialized", "ping", "tools/call", "resources/list", "prompts/list", "subscriptions/listen":
	default:
		method = "other"
	}
	p.last.Store(&method)
}

func (p *adapterMCPDiscovery) handle(
	ctx context.Context,
	method string,
	params json.RawMessage,
) (any, *acpsdk.RequestError) {
	if method != acpsdk.ClientMethodMcpMessage {
		return nil, acpsdk.NewMethodNotFound(method)
	}
	var req acpsdk.UnstableMessageMcpRequest
	if err := json.Unmarshal(params, &req); err != nil || req.ServerId != "probe" || req.RequestId == "" {
		p.invalid.Add(1)
		return nil, acpsdk.NewInvalidParams("unknown MCP probe")
	}
	p.observe(&req)
	id, err := jsonrpc.MakeID(string(req.RequestId))
	if err != nil {
		p.invalid.Add(1)
		return nil, acpsdk.NewInvalidParams("invalid MCP request ID")
	}
	raw, err := json.Marshal(req.Params)
	if err != nil {
		p.invalid.Add(1)
		return nil, acpsdk.NewInvalidParams("invalid MCP probe parameters")
	}
	// The probe has one read stream and no server-initiated calls.
	p.exchange.Lock()
	defer p.exchange.Unlock()
	if err := p.wire.Write(ctx, &jsonrpc.Request{ID: id, Method: req.Method, Params: raw}); err != nil {
		p.failed.Add(1)
		return nil, acpsdk.NewInternalError("cannot send the MCP probe request")
	}
	message, err := p.wire.Read(ctx)
	reply, ok := message.(*jsonrpc.Response)
	if err != nil || !ok || reply.ID != id {
		p.failed.Add(1)
		return nil, acpsdk.NewInternalError("cannot read the MCP probe response")
	}
	if reply.Error != nil {
		p.failed.Add(1)
		if rpc, ok := errors.AsType[*jsonrpc.Error](reply.Error); ok {
			p.code.Store(rpc.Code)
			return map[string]any{"error": rpc}, nil
		}
		return nil, acpsdk.NewInternalError("the MCP probe failed")
	}
	if req.Method == "tools/list" && p.lists.Add(1) == 1 {
		close(p.listed)
	}
	return acpsdk.UnstableMessageMcpResult{Result: reply.Result}, nil
}
