package config

import "strings"

// MCPServer describes an MCP server passed through to the agent runtime.
type MCPServer struct {
	Disabled         *bool                    `json:"disabled,omitzero"           yaml:"disabled,omitempty"        toml:"disabled,omitempty"`
	AgentPlugin      bool                     `json:"-"                           yaml:"-"                         toml:"-"`
	DefinitionSource string                   `json:"definition_source,omitempty" yaml:"-"                         toml:"-"`
	ReadOnlyTools    []string                 `json:"read_only_tools,omitempty"   yaml:"read_only_tools,omitempty" toml:"read_only_tools,omitempty"`
	InputValues      map[string]MCPInputValue `json:"input_values,omitempty"      yaml:"-"                         toml:"-"`
	Reference        bool                     `json:"reference,omitempty"         yaml:"reference,omitempty"       toml:"reference,omitempty"`
	Name             string                   `json:"name"                        yaml:"name"                      toml:"name"`
	Owner            string                   `json:"owner,omitempty"             yaml:"-"                         toml:"-"`
	RuntimeName      string                   `json:"runtime_name,omitempty"      yaml:"-"                         toml:"-"`
	Transport        MCPServerTransport       `json:"transport,omitempty"         yaml:"transport,omitempty"       toml:"transport,omitempty"`
	Command          string                   `json:"command,omitempty"           yaml:"command,omitempty"         toml:"command,omitempty"`
	CWD              string                   `json:"cwd,omitempty"               yaml:"cwd,omitempty"             toml:"cwd,omitempty"`
	HomePolicy       MCPHomePolicy            `json:"home_policy,omitempty"       yaml:"home_policy,omitempty"     toml:"home_policy,omitempty"`
	ToolTimeout      string                   `json:"tool_timeout,omitempty"      yaml:"tool_timeout,omitempty"    toml:"tool_timeout,omitempty"`
	Args             []string                 `json:"args,omitempty"              yaml:"args,omitempty"            toml:"args,omitempty"`
	Env              map[string]string        `json:"env,omitempty"               yaml:"env,omitempty"             toml:"env,omitempty"`
	SecretEnv        map[string]string        `json:"secret_env,omitempty"        yaml:"secret_env,omitempty"      toml:"secret_env,omitempty"`
	URL              string                   `json:"url,omitempty"               yaml:"url,omitempty"             toml:"url,omitempty"`
	Headers          map[string]string        `json:"headers,omitempty"           yaml:"headers,omitempty"         toml:"headers,omitempty"`
	SecretHeaders    map[string]string        `json:"secret_headers,omitempty"    yaml:"secret_headers,omitempty"  toml:"secret_headers,omitempty"`
	Auth             MCPAuthConfig            `json:"auth"                        yaml:"auth,omitempty"            toml:"auth,omitempty"`
	CatalogEntry     string                   `json:"catalog_entry,omitempty"     yaml:"catalog_entry,omitempty"   toml:"catalog_entry,omitempty"`
	CatalogVersion   string                   `json:"catalog_version,omitempty"   yaml:"catalog_version,omitempty" toml:"catalog_version,omitempty"`
}

func (s MCPServer) IsDisabled() bool {
	return s.Disabled != nil && *s.Disabled
}

// EffectiveRuntimeName is the published launch/tool name; credentials retain Name.
func (s MCPServer) EffectiveRuntimeName() string {
	if name := strings.TrimSpace(s.RuntimeName); name != "" {
		return name
	}
	return strings.TrimSpace(s.Name)
}
