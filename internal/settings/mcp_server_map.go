package settings

import (
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func mcpServerMap(server compozyconfig.MCPServer) map[string]any {
	values := map[string]any{}
	if server.Disabled != nil {
		values["disabled"] = *server.Disabled
	}
	if server.Transport != "" {
		values["transport"] = string(server.Transport)
	}
	if strings.TrimSpace(server.Command) != "" {
		values["command"] = strings.TrimSpace(server.Command)
	}
	if len(server.Args) > 0 {
		values["args"] = append([]string(nil), server.Args...)
	}
	if cwd := strings.TrimSpace(server.CWD); cwd != "" {
		values["cwd"] = cwd
	}
	if server.HomePolicy != "" {
		values["home_policy"] = string(server.HomePolicy)
	}
	if limit := strings.TrimSpace(server.ToolTimeout); limit != "" {
		values["tool_timeout"] = limit
	}
	if len(server.Env) > 0 {
		values[settingsCredentialSourceEnv] = cloneStringMap(server.Env)
	}
	if len(server.SecretEnv) > 0 {
		values["secret_env"] = cloneStringMap(server.SecretEnv)
	}
	if len(server.Headers) > 0 {
		values["headers"] = cloneStringMap(server.Headers)
	}
	if len(server.SecretHeaders) > 0 {
		values["secret_headers"] = cloneStringMap(server.SecretHeaders)
	}
	if strings.TrimSpace(server.URL) != "" {
		values["url"] = strings.TrimSpace(server.URL)
	}
	if !server.Auth.IsZero() {
		values["auth"] = mcpAuthMap(server.Auth)
	}
	if strings.TrimSpace(server.CatalogEntry) != "" {
		values["catalog_entry"] = strings.TrimSpace(server.CatalogEntry)
	}
	if strings.TrimSpace(server.CatalogVersion) != "" {
		values["catalog_version"] = strings.TrimSpace(server.CatalogVersion)
	}
	return values
}
