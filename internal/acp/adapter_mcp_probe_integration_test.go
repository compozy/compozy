//go:build integration && !windows

package acp

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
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

	probe := adapterMCPDiscovery{listed: make(chan struct{})}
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
	if err == nil {
		select {
		case <-probe.listed:
		case <-ctx.Done():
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
		time.Since(started),
		probe.discovery.Load(),
		probe.lists.Load(),
	)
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

type adapterMCPDiscovery struct {
	listed    chan struct{}
	discovery atomic.Int32
	lists     atomic.Int32
}

func (p *adapterMCPDiscovery) handle(
	_ context.Context,
	method string,
	params json.RawMessage,
) (any, *acpsdk.RequestError) {
	if method != acpsdk.ClientMethodMcpMessage {
		return nil, acpsdk.NewMethodNotFound(method)
	}
	var req acpsdk.UnstableMessageMcpRequest
	if err := json.Unmarshal(params, &req); err != nil || req.ServerId != "probe" {
		return nil, acpsdk.NewInvalidParams("unknown MCP probe")
	}
	info := &sdkmcp.Implementation{Name: "probe", Version: "1"}
	caps := &sdkmcp.ServerCapabilities{Tools: &sdkmcp.ToolCapabilities{}}
	var result any
	switch req.Method {
	case "server/discover":
		p.discovery.Add(1)
		result = &sdkmcp.DiscoverResult{
			Meta:              sdkmcp.Meta{sdkmcp.MetaKeyServerInfo: info},
			Capabilities:      caps,
			SupportedVersions: []string{"2026-07-28"},
		}
	case "initialize":
		p.discovery.Add(1)
		result = &sdkmcp.InitializeResult{ProtocolVersion: "2025-11-25", ServerInfo: info, Capabilities: caps}
	case "tools/list":
		if p.lists.Add(1) == 1 {
			close(p.listed)
		}
		result = &sdkmcp.ListToolsResult{Tools: []*sdkmcp.Tool{adapterProbeTool()}}
	case "ping", "notifications/initialized":
		result = struct{}{}
	default:
		return map[string]any{"error": map[string]any{"code": -32601, "message": "unsupported probe method"}}, nil
	}
	return map[string]any{"result": result}, nil
}
