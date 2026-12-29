package acp

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
)

func parseCommandString(command string) (string, []string, error) {
	parts, err := compozyconfig.SplitCommand(command)
	if err != nil {
		return "", nil, fmt.Errorf("acp: parse command %s: %w", compozyconfig.CommandFingerprint(command), err)
	}
	if len(parts) == 0 {
		return "", nil, errors.New("acp: command is empty")
	}
	return parts[0], parts[1:], nil
}

func toSDKMCPServers(servers []compozyconfig.MCPServer) []acpsdk.McpServer {
	if len(servers) == 0 {
		return []acpsdk.McpServer{}
	}

	converted := make([]acpsdk.McpServer, 0, len(servers))
	for _, server := range servers {
		if server.EffectiveTransport() != compozyconfig.MCPServerTransportStdio {
			continue
		}
		if strings.TrimSpace(server.Command) == "" {
			continue
		}
		converted = append(converted, stdioMCPServer(server))
	}
	return converted
}

func stdioMCPServer(server compozyconfig.MCPServer) acpsdk.McpServer {
	env := make([]acpsdk.EnvVariable, 0, len(server.Env))
	for _, key := range slices.Sorted(maps.Keys(server.Env)) {
		env = append(env, acpsdk.EnvVariable{Name: key, Value: server.Env[key]})
	}
	return acpsdk.McpServer{Stdio: &acpsdk.McpServerStdio{
		Name: server.Name, Command: server.Command, Args: append([]string(nil), server.Args...), Env: env,
	}}
}

func captureCaps(
	base Caps,
	modes *acpsdk.SessionModeState,
	configOptions []acpsdk.SessionConfigOption,
) Caps {
	caps := CloneCaps(base)
	caps.SupportedModes = nil
	if modes != nil {
		caps.SupportedModes = make([]string, 0, len(modes.AvailableModes))
		for _, mode := range modes.AvailableModes {
			caps.SupportedModes = append(caps.SupportedModes, string(mode.Id))
		}
	}
	caps.ConfigOptions = sessionConfigOptionsFromSDK(configOptions)
	return caps
}

func attachStderr(err error, stderr string) error {
	bounded := diagnostics.RedactAndBound(stderr, maxFailureSummaryBytes)
	if bounded == "" {
		return err
	}
	return fmt.Errorf("%w: stderr=%s", err, bounded)
}

func (d *Driver) waitForPromptQuiescence(active *activePromptState) {
	if active == nil || d.promptDrainWait <= 0 {
		return
	}
	timer := time.NewTimer(d.promptDrainWait)
	maxTimer := time.NewTimer(2 * d.promptDrainWait)
	defer timer.Stop()
	defer maxTimer.Stop()

	for {
		select {
		case <-active.activity:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(d.promptDrainWait)
		case <-timer.C:
			return
		case <-maxTimer.C:
			return
		}
	}
}

func (d *Driver) logMCPServerShape(method string, servers []acpsdk.McpServer) {
	logger := d.logger
	if logger == nil {
		logger = slog.Default()
	}
	for _, server := range servers {
		if server.Http != nil {
			// Header values carry the bridge bearer token; log only their count.
			logger.Debug("acp.session.mcp_server", "method", method,
				"transport", "http", "header_count", len(server.Http.Headers))
			continue
		}
		if server.Stdio == nil {
			continue
		}
		stdio := server.Stdio
		logger.Debug("acp.session.mcp_server", "method", method,
			"transport", "stdio", "type_field_present", false,
			"command_fingerprint", compozyconfig.CommandFingerprint(stdio.Command),
			"arg_count", len(stdio.Args), "env_count", len(stdio.Env))
	}
}
