package config

import (
	"encoding/json/v2"

	"github.com/compozy/compozy/internal/definitiondigest"
)

// MCPDefinitionDigest fingerprints unresolved definitions independently of their on/off state.
func MCPDefinitionDigest(server MCPServer, key []byte) (string, error) {
	server = normalizeMCPServerResourceSpec(server)
	definition := struct {
		Transport                              MCPServerTransport
		Command                                string
		Args                                   []string
		CWD                                    string
		URL                                    string
		Env, Headers, SecretEnv, SecretHeaders map[string]string
		ReadOnlyTools                          []string
		Reference                              bool
		Auth                                   MCPAuthConfig
		InputValues                            map[string]MCPInputValue
		CatalogEntry, CatalogVersion           string
		// Home stays absent for the isolated default, so it does not revoke older approvals.
		// ToolTimeout is left out: a longer limit gives the server no new access.
		Home string `json:",omitzero"`
	}{
		Transport: server.EffectiveTransport(), Command: server.Command, Args: server.Args,
		CWD: server.CWD, URL: server.URL, Env: server.Env, Headers: server.Headers,
		SecretEnv: server.SecretEnv, SecretHeaders: server.SecretHeaders,
		ReadOnlyTools: server.ReadOnlyTools, Reference: server.Reference, Auth: server.Auth,
		InputValues: server.InputValues, CatalogEntry: server.CatalogEntry, CatalogVersion: server.CatalogVersion,
		Home: server.digestHome(),
	}
	data, err := json.Marshal(definition, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	return definitiondigest.Sum(data, key)
}
