package config

import "strings"

type mcpServerOverlay struct {
	definitionSource string
	Disabled         *bool               `toml:"disabled"`
	ReadOnlyTools    *[]string           `toml:"read_only_tools"`
	Name             *string             `toml:"name"`
	Transport        *MCPServerTransport `toml:"transport"`
	Command          *string             `toml:"command"`
	Args             *[]string           `toml:"args"`
	CWD              *string             `toml:"cwd"`
	HomePolicy       *MCPHomePolicy      `toml:"home_policy"`
	ToolTimeout      *string             `toml:"tool_timeout"`
	Env              *map[string]string  `toml:"env"`
	SecretEnv        *map[string]string  `toml:"secret_env"`
	Headers          *map[string]string  `toml:"headers"`
	SecretHeaders    *map[string]string  `toml:"secret_headers"`
	URL              *string             `toml:"url"`
	Auth             mcpAuthOverlay      `toml:"auth"`
	CatalogEntry     *string             `toml:"catalog_entry"`
	CatalogVersion   *string             `toml:"catalog_version"`
}

func (o mcpServerOverlay) Apply(dst *MCPServer) {
	dst.DefinitionSource = o.definitionSource
	if o.Disabled != nil {
		dst.Disabled = new(*o.Disabled)
	}
	if o.ReadOnlyTools != nil {
		dst.ReadOnlyTools = append([]string(nil), (*o.ReadOnlyTools)...)
	}
	if o.Name != nil {
		dst.Name = *o.Name
	}
	if o.Transport != nil {
		dst.Transport = *o.Transport
	}
	if o.Command != nil {
		dst.Command = *o.Command
	}
	if o.Args != nil {
		dst.Args = append([]string(nil), (*o.Args)...)
	}
	if o.CWD != nil {
		dst.CWD = strings.TrimSpace(*o.CWD)
	}
	if o.HomePolicy != nil {
		dst.HomePolicy = MCPHomePolicy(strings.TrimSpace(string(*o.HomePolicy)))
	}
	if o.ToolTimeout != nil {
		dst.ToolTimeout = strings.TrimSpace(*o.ToolTimeout)
	}
	if o.Env != nil {
		dst.Env = mergeStringMaps(dst.Env, *o.Env)
	}
	if o.SecretEnv != nil {
		dst.SecretEnv = mergeStringMaps(dst.SecretEnv, *o.SecretEnv)
	}
	if o.URL != nil && strings.TrimSpace(*o.URL) != strings.TrimSpace(dst.URL) {
		// Header credentials belong to the endpoint that configured them.
		dst.Headers = nil
		dst.SecretHeaders = nil
	}
	if o.Headers != nil {
		dst.Headers = mergeStringMaps(dst.Headers, *o.Headers)
	}
	if o.SecretHeaders != nil {
		dst.SecretHeaders = mergeStringMaps(dst.SecretHeaders, *o.SecretHeaders)
	}
	if o.URL != nil {
		dst.URL = *o.URL
	}
	if o.CatalogEntry != nil {
		dst.CatalogEntry = *o.CatalogEntry
	}
	if o.CatalogVersion != nil {
		dst.CatalogVersion = *o.CatalogVersion
	}
	o.Auth.Apply(&dst.Auth)
}
