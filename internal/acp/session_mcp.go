package acp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcpbridge"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
)

// HostedMCPServerIndex excludes a user server that only shares the hosted name.
func HostedMCPServerIndex(servers []compozyconfig.MCPServer) int {
	return slices.IndexFunc(servers, func(server compozyconfig.MCPServer) bool {
		return server.Name == toolmeta.HostedServerName && slices.Contains(server.Args, toolmeta.HostedBindNonceFlag)
	})
}

// Each launch owns its direct endpoint and all bridges for HTTP-only providers.
func (d *Driver) prepareSessionMCPServers(ctx context.Context, process *AgentProcess, opts StartOpts) error {
	process.setHostedToolIdentity(opts)
	hosted := HostedMCPServerIndex(opts.MCPServers)
	direct := opts.MCPStartup.Value().StartHTTP
	if hosted < 0 || !canStartHostedMCPHTTP(process, opts) ||
		slices.Contains(opts.MCPServers[hosted].Args, toolmeta.HostedToolListThresholdFlag) {
		direct = nil
	}
	bridgeStdio := opts.ProviderConfig != nil && opts.ProviderConfig.SessionMCPOverHTTP()
	sendHTTP := hosted >= 0 && process.CapsSnapshot().SupportsHTTPMCP
	servers := make([]acpsdk.McpServer, 0, len(opts.MCPServers))
	var bridges []*mcpbridge.Bridge
	for i, server := range opts.MCPServers {
		if i == hosted && direct != nil {
			bridge, err := direct(ctx, server)
			if err != nil {
				return WrapFailure(store.FailureStartup, "hosted MCP HTTP startup failed",
					errors.Join(err, closeMCPBridges(bridges)))
			}
			if bridge != nil {
				bridges = append(bridges, bridge)
				servers = append(servers, httpMCPServer(bridge))
				continue
			}
		}
		if server.EffectiveTransport() == compozyconfig.MCPServerTransportHTTP {
			if sendHTTP && strings.TrimSpace(server.URL) != "" {
				servers = append(servers, configuredHTTPMCPServer(server))
			}
			continue
		}
		if server.EffectiveTransport() != compozyconfig.MCPServerTransportStdio ||
			strings.TrimSpace(server.Command) == "" {
			continue
		}
		if !bridgeStdio {
			servers = append(servers, stdioMCPServer(server))
			continue
		}
		bridge, err := d.bridgeStdioMCPServer(ctx, &opts, server)
		if err != nil {
			return WrapFailure(
				store.FailureStartup,
				"session MCP bridge startup failed",
				errors.Join(err, closeMCPBridges(bridges)),
			)
		}
		bridges = append(bridges, bridge)
		servers = append(servers, httpMCPServer(bridge))
	}
	if err := process.setSessionMCPServers(servers, bridges); err != nil {
		return WrapFailure(store.FailureStartup, "session MCP bridge startup failed", err)
	}
	return nil
}

func (d *Driver) bridgeStdioMCPServer(
	ctx context.Context, opts *StartOpts, server compozyconfig.MCPServer,
) (*mcpbridge.Bridge, error) {
	dir, err := compozyconfig.ResolveMCPServerDir(server, opts.Cwd)
	if err != nil {
		return nil, fmt.Errorf("acp: start MCP server %q: %w", server.Name, err)
	}
	bridge, err := mcpbridge.Start(ctx, mcpbridge.Spec{
		Name: server.Name, Command: server.Command, Args: slices.Clone(server.Args),
		Env: bridgedServerEnv(opts.Env, server.Env), Dir: dir,
	}, d.logger)
	if err != nil {
		return nil, fmt.Errorf("acp: bridge MCP server %q over HTTP: %w", server.Name, err)
	}
	return bridge, nil
}

func configuredHTTPMCPServer(server compozyconfig.MCPServer) acpsdk.McpServer {
	headers := make([]acpsdk.HttpHeader, 0, len(server.Headers))
	for _, name := range slices.Sorted(maps.Keys(server.Headers)) {
		headers = append(headers, acpsdk.HttpHeader{Name: name, Value: server.Headers[name]})
	}
	return acpsdk.McpServer{Http: &acpsdk.McpServerHttpInline{
		Name: server.Name, Type: "http", Url: server.URL, Headers: headers,
	}}
}

func httpMCPServer(bridge *mcpbridge.Bridge) acpsdk.McpServer {
	return acpsdk.McpServer{Http: &acpsdk.McpServerHttpInline{
		Name: bridge.Name(), Type: "http", Url: bridge.URL(),
		Headers: []acpsdk.HttpHeader{{Name: "Authorization", Value: bridge.AuthorizationHeader()}},
	}}
}

func canStartHostedMCPHTTP(process *AgentProcess, opts StartOpts) bool {
	if !process.CapsSnapshot().SupportsHTTPMCP ||
		(opts.ProviderConfig != nil && opts.ProviderConfig.SessionMCPTransport == compozyconfig.MCPServerTransportStdio) {
		return false
	}
	if _, local := opts.Launcher.(*localLauncher); !local || !providerexec.IsDirectAgentBridge(opts.Command) {
		return false
	}
	// A provider proxy could receive the session bearer. Preserve stdio when the route is uncertain.
	for _, entry := range opts.Env {
		name, value, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY":
			if value != "" {
				return false
			}
		}
	}
	return true
}

// bridgedServerEnv gives a bridged child the environment the agent would have
// handed it: the agent's launch environment plus the server's own variables.
func bridgedServerEnv(agentEnv []string, serverEnv map[string]string) []string {
	base := slices.Clone(agentEnv)
	if base == nil {
		base = procutil.FilteredDaemonEnv(os.Environ())
	}
	for _, key := range slices.Sorted(maps.Keys(serverEnv)) {
		base = append(base, key+"="+serverEnv[key])
	}
	return base
}

// errAgentExitedBeforeMCPBridge reports bridges that finished starting after
// their agent process exited; they are closed instead of being registered.
var errAgentExitedBeforeMCPBridge = errors.New("acp: agent process exited before its MCP bridges were ready")

// setSessionMCPServers registers the session MCP payload and the bridges the
// process owns. After the process has exited and closed its bridges, late
// bridges are closed here instead of leaking their child and listener.
func (p *AgentProcess) setSessionMCPServers(servers []acpsdk.McpServer, bridges []*mcpbridge.Bridge) error {
	p.sessionMCPMu.Lock()
	// Only bridges need refusing; an exited process without bridges keeps its own failure.
	if p.mcpBridgesClosed && len(bridges) > 0 {
		p.sessionMCPMu.Unlock()
		return errors.Join(errAgentExitedBeforeMCPBridge, closeMCPBridges(bridges))
	}
	defer p.sessionMCPMu.Unlock()
	p.sessionMCP = servers
	p.mcpBridges = append(p.mcpBridges, bridges...)
	return nil
}

func (p *AgentProcess) sessionMCPServers() []acpsdk.McpServer {
	p.sessionMCPMu.Lock()
	defer p.sessionMCPMu.Unlock()
	if p.sessionMCP == nil {
		return []acpsdk.McpServer{}
	}
	return slices.Clone(p.sessionMCP)
}

// An adapter can echo a bare credential after the bridge closes. Keep redaction local to its process.
func (p *AgentProcess) redactSessionMCPSecrets(output string) string {
	if output == "" {
		return output
	}
	for _, server := range p.sessionMCPServers() {
		if server.Http != nil {
			for _, header := range server.Http.Headers {
				if header.Value == "" || !redact.IsSensitiveKey(header.Name) {
					continue
				}
				secret := header.Value
				if strings.EqualFold(header.Name, "Authorization") {
					secret = strings.TrimPrefix(secret, "Bearer ")
				}
				if secret != "" {
					output = strings.ReplaceAll(output, secret, redact.Marker)
				}
			}
		}
		if server.Stdio != nil && server.Stdio.Name == toolmeta.HostedServerName {
			args := server.Stdio.Args
			index := slices.Index(args, toolmeta.HostedBindNonceFlag)
			if index >= 0 && index+1 < len(args) && args[index+1] != "" {
				output = strings.ReplaceAll(output, args[index+1], redact.Marker)
			}
		}
	}
	return output
}

// A provider can echo its MCP configuration in either the RPC message or the error data.
// Keep the original cause for errors.Is and expose a safe request to diagnostic readers.
type sessionMCPError struct {
	message string
	cause   error
	request *acpsdk.RequestError
}

func (e *sessionMCPError) Error() string { return e.message }

func (e *sessionMCPError) Unwrap() error { return e.cause }

func (e *sessionMCPError) As(target any) bool {
	request, ok := target.(**acpsdk.RequestError)
	if !ok || e.request == nil {
		return false
	}
	*request = e.request
	return true
}

func (p *AgentProcess) redactSessionMCPError(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	safe := p.redactSessionMCPSecrets(message)
	if message == safe {
		return err
	}
	result := &sessionMCPError{message: safe, cause: err}
	if request, ok := errors.AsType[*acpsdk.RequestError](err); ok && request != nil {
		clean := *request
		clean.Message = p.redactSessionMCPSecrets(request.Message)
		if len(request.Data) > 0 {
			clean.Data = []byte(p.redactSessionMCPSecrets(string(request.Data)))
		}
		result.request = &clean
	}
	return result
}

// closeMCPBridges tears down the bridges this process owns when it exits.
func (p *AgentProcess) closeMCPBridges() error {
	p.sessionMCPMu.Lock()
	bridges := p.mcpBridges
	p.mcpBridges = nil
	p.mcpBridgesClosed = true
	p.sessionMCPMu.Unlock()
	return closeMCPBridges(bridges)
}

func closeMCPBridges(bridges []*mcpbridge.Bridge) error {
	errs := make([]error, 0, len(bridges))
	for _, bridge := range bridges {
		errs = append(errs, bridge.Close())
	}
	return errors.Join(errs...)
}
