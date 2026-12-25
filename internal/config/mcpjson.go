package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	// MCPJSONName is the supported JSON sidecar filename for MCP server declarations.
	MCPJSONName = "mcp.json"
)

type mcpJSONDocument struct {
	MCPServersCamel map[string]mcpJSONServer `json:"mcpServers"`
	MCPServersSnake map[string]mcpJSONServer `json:"mcp_servers"`
}

type mcpJSONServer struct {
	Disabled       *bool              `json:"disabled,omitempty"`
	ReadOnlyTools  []string           `json:"read_only_tools,omitempty"`
	Reference      bool               `json:"reference,omitempty"`
	SecretHeaders  map[string]string  `json:"secret_headers,omitempty"`
	Transport      MCPServerTransport `json:"transport,omitempty"`
	Command        string             `json:"command,omitempty"`
	Args           []string           `json:"args,omitempty"`
	CWD            string             `json:"cwd,omitempty"`
	HomePolicy     MCPHomePolicy      `json:"home_policy,omitempty"`
	ToolTimeout    string             `json:"tool_timeout,omitempty"`
	Env            map[string]string  `json:"env,omitempty"`
	SecretEnv      map[string]string  `json:"secret_env,omitempty"`
	URL            string             `json:"url,omitempty"`
	Auth           MCPAuthConfig      `json:"auth"`
	CatalogEntry   string             `json:"catalog_entry,omitempty"`
	CatalogVersion string             `json:"catalog_version,omitempty"`
}

// ParseMCPServersJSON parses an MCP JSON document into canonical MCP server values.
// The document may use either `mcpServers` or `mcp_servers` as the top-level key.
func ParseMCPServersJSON(content []byte, source string) ([]MCPServer, error) {
	return parseMCPServersJSON(content, source, false)
}

// parseMCPServersJSON opens agent-only fields solely at the per-agent sidecar boundary.
func parseMCPServersJSON(content []byte, source string, agentSidecar bool) ([]MCPServer, error) {
	sourceName := cmp.Or(strings.TrimSpace(source), MCPJSONName)

	decoder := json.NewDecoder(bytes.NewReader(fileutil.TrimUTF8ByteOrderMark(content)))
	var root map[string]json.RawMessage
	if err := decoder.Decode(&root); err != nil {
		return nil, fmt.Errorf("config: decode MCP JSON %q: %w", sourceName, err)
	}
	if err := ensureJSONEOF(decoder, sourceName); err != nil {
		return nil, err
	}

	var document mcpJSONDocument
	if raw := root["mcpServers"]; len(raw) > 0 {
		if err := decodeStrictMCPJSONCollection(raw, &document.MCPServersCamel, agentSidecar); err != nil {
			return nil, fmt.Errorf("config: decode MCP JSON %q mcpServers: %w", sourceName, err)
		}
	}
	if raw := root["mcp_servers"]; len(raw) > 0 {
		if err := decodeStrictMCPJSONCollection(raw, &document.MCPServersSnake, agentSidecar); err != nil {
			return nil, fmt.Errorf("config: decode MCP JSON %q mcp_servers: %w", sourceName, err)
		}
	}

	servers := sortedMCPJSONServers(document.MCPServersCamel)
	servers = OverrideMCPServers(servers, sortedMCPJSONServers(document.MCPServersSnake))
	if err := validateUniqueMCPJSONServerNames(servers, sourceName); err != nil {
		return nil, err
	}
	for idx, server := range servers {
		servers[idx].DefinitionSource = source
		if err := server.Validate(fmt.Sprintf("mcp.json %q[%d]", sourceName, idx)); err != nil {
			return nil, fmt.Errorf("config: validate MCP JSON %q: %w", sourceName, err)
		}
	}

	return servers, nil
}

// LoadMCPServersJSONFile parses an optional `mcp.json` file from disk.
// Missing files are treated as absent rather than as errors.
func LoadMCPServersJSONFile(path string) ([]MCPServer, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, nil
	}
	if cached, ok := defaultMCPJSONCache.get(trimmed); ok {
		return cached, nil
	}
	state, cacheable := captureRegularFileState(trimmed)
	if cacheable && !state.exists {
		defaultMCPJSONCache.put(trimmed, state, nil)
		return nil, nil
	}

	content, exists, err := readOptionalRegularFile(trimmed, "MCP JSON")
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}

	servers, err := ParseMCPServersJSON(content, trimmed)
	if err != nil {
		return nil, err
	}
	if cacheable && state.matches() {
		defaultMCPJSONCache.put(trimmed, state, servers)
	}
	return servers, nil
}

func loadMCPServersJSONFromDirectory(directory *fileutil.Directory, path string) ([]MCPServer, error) {
	content, exists, err := readOptionalRegularFileFromDirectory(directory, MCPJSONName, path, "MCP JSON")
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}

	return parseMCPServersJSON(content, path, true)
}

func ensureJSONEOF(decoder *json.Decoder, source string) error {
	return ensureJSONDocumentEOF(decoder, source, "MCP JSON")
}

// decodeStrictMCPJSONCollection rejects agent-only fields before strict general-config decoding.
func decodeStrictMCPJSONCollection(raw json.RawMessage, dest any, agentSidecar bool) error {
	if !agentSidecar {
		var entries map[string]map[string]json.RawMessage
		if err := json.Unmarshal(raw, &entries); err != nil {
			return err
		}
		for _, fields := range entries {
			for field := range fields {
				if strings.EqualFold(field, "secret_headers") || strings.EqualFold(field, "reference") {
					return fmt.Errorf("json: unknown field %q", field)
				}
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return err
	}
	return ensureJSONEOF(decoder, "<nested>")
}

func sortedMCPJSONServers(values map[string]mcpJSONServer) []MCPServer {
	if len(values) == 0 {
		return nil
	}

	names := slices.Sorted(maps.Keys(values))

	servers := make([]MCPServer, 0, len(names))
	for _, name := range names {
		entry := values[name]
		servers = append(servers, MCPServer{
			Disabled:       entry.Disabled,
			Name:           normalizeMCPServerName(name),
			ReadOnlyTools:  append([]string(nil), entry.ReadOnlyTools...),
			Reference:      entry.Reference,
			SecretHeaders:  mergeStringMaps(nil, entry.SecretHeaders),
			Transport:      MCPServerTransport(strings.TrimSpace(string(entry.Transport))),
			Command:        strings.TrimSpace(entry.Command),
			Args:           append([]string(nil), entry.Args...),
			CWD:            strings.TrimSpace(entry.CWD),
			HomePolicy:     MCPHomePolicy(strings.TrimSpace(string(entry.HomePolicy))),
			ToolTimeout:    strings.TrimSpace(entry.ToolTimeout),
			Env:            mergeStringMaps(nil, entry.Env),
			SecretEnv:      mergeStringMaps(nil, entry.SecretEnv),
			URL:            strings.TrimSpace(entry.URL),
			Auth:           normalizeMCPAuthConfig(entry.Auth),
			CatalogEntry:   strings.TrimSpace(entry.CatalogEntry),
			CatalogVersion: strings.TrimSpace(entry.CatalogVersion),
		})
	}

	return servers
}

func validateUniqueMCPJSONServerNames(servers []MCPServer, sourceName string) error {
	seen := make(map[string]int, len(servers))
	for idx, server := range servers {
		name := normalizeMCPServerName(server.Name)
		if name == "" {
			continue
		}
		if priorIdx, ok := seen[name]; ok {
			return fmt.Errorf(
				"config: validate MCP JSON %q: duplicate MCP server name %q after normalization at indexes %d and %d",
				sourceName,
				name,
				priorIdx,
				idx,
			)
		}
		seen[name] = idx
	}

	return nil
}
