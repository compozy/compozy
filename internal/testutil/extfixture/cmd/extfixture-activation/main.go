package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		// Best-effort stderr diagnostic before exiting with failure status.
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)

	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)

	for scanner.Scan() {
		var req rpcRequest
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			return fmt.Errorf("extfixture-activation: decode request: %w", err)
		}
		result, err := handleRequest(req)
		if err != nil {
			return err
		}
		if err := encoder.Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		}); err != nil {
			return fmt.Errorf("extfixture-activation: encode response for %q: %w", req.Method, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("extfixture-activation: read stdin: %w", err)
	}
	return nil
}

func handleRequest(req rpcRequest) (any, error) {
	switch req.Method {
	case "initialize":
		var init subprocess.InitializeRequest
		if err := json.Unmarshal(req.Params, &init); err != nil {
			return nil, fmt.Errorf("extfixture-activation: decode initialize params: %w", err)
		}
		return initializeResponse(init), nil
	case "provide_tools":
		digest, err := toolspkg.SchemaDigest(json.RawMessage(`{"type":"object"}`))
		if err != nil {
			return nil, fmt.Errorf("extfixture-activation: compute schema digest: %w", err)
		}
		return toolspkg.ExtensionProvideToolsResponse{
			Tools: []toolspkg.ExtensionToolRuntimeDescriptor{
				{
					ID:                "ext__activation__ping",
					Handler:           "ping",
					InputSchemaDigest: digest,
					ReadOnly:          true,
					Risk:              toolspkg.RiskRead,
				},
			},
		}, nil
	case "tools/call":
		return toolspkg.ExtensionToolCallResponse{
			Result: toolspkg.ToolResult{
				Content: []toolspkg.ToolContent{{Type: "text", Text: "pong"}},
			},
		}, nil
	case "health_check":
		return subprocess.HealthCheckResponse{Healthy: true}, nil
	case "shutdown":
		return subprocess.ShutdownResponse{Acknowledged: true}, nil
	default:
		return map[string]any{}, nil
	}
}

func initializeResponse(req subprocess.InitializeRequest) subprocess.InitializeResponse {
	implementedMethods := []string{"health_check", "shutdown"}
	implementedMethods = append(
		implementedMethods,
		extensionprotocol.CapabilityServiceMethods(req.Capabilities.Provides)...,
	)
	return subprocess.InitializeResponse{
		ProtocolVersion: req.ProtocolVersion,
		ExtensionInfo: subprocess.InitializeExtensionInfo{
			Name:    req.Extension.Name,
			Version: req.Extension.Version,
		},
		AcceptedCapabilities: subprocess.AcceptedCapabilities{
			Provides:    append([]string(nil), req.Capabilities.Provides...),
			Permissions: append([]extensionprotocol.HostAPIMethod(nil), req.Capabilities.GrantedPermissions...),
		},
		ImplementedMethods: implementedMethods,
		Supports: subprocess.InitializeSupports{
			HealthCheck: true,
		},
	}
}
