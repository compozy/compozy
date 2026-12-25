package core

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcppolicy"
	"github.com/compozy/compozy/internal/vault"
	"github.com/gin-gonic/gin"
)

func agentMCPServersToPayload(servers []compozyconfig.MCPServer) []contract.AgentMCPServerJSON {
	mcpServers := make([]contract.AgentMCPServerJSON, 0, len(servers))
	for _, server := range servers {
		redacted := compozyconfig.RedactedMCPServer(server)
		mcpServers = append(mcpServers, contract.AgentMCPServerJSON{
			Name:          redacted.Name,
			ReadOnlyTools: append([]string(nil), redacted.ReadOnlyTools...),
			Reference:     redacted.Reference,
			SecretHeaders: redacted.SecretHeaders,
			Transport:     string(redacted.Transport),
			Command:       redacted.Command,
			Args:          append([]string(nil), redacted.Args...),
			Env:           redacted.Env,
			SecretEnv:     redacted.SecretEnv,
			CWD:           redacted.CWD,
			HomePolicy:    string(redacted.HomePolicy),
			ToolTimeout:   redacted.ToolTimeout,
			URL:           redacted.URL,
			Auth:          agentMCPAuthPayload(redacted.Auth),
		})
	}
	return mcpServers
}

// agentMCPServersFromPayload clones bindings while leaving raw values for the Vault write boundary.
func agentMCPServersFromPayload(payload []contract.AgentMCPServerInput) []compozyconfig.MCPServer {
	servers := make([]compozyconfig.MCPServer, 0, len(payload))
	for _, value := range payload {
		server := compozyconfig.MCPServer{
			Name:          value.Name,
			Reference:     value.Reference,
			Transport:     compozyconfig.MCPServerTransport(value.Transport),
			Command:       value.Command,
			Args:          slices.Clone(value.Args),
			ReadOnlyTools: slices.Clone(value.ReadOnlyTools),
			Env:           maps.Clone(value.Env),
			SecretEnv:     maps.Clone(value.SecretEnv),
			CWD:           strings.TrimSpace(value.CWD),
			HomePolicy:    compozyconfig.MCPHomePolicy(strings.TrimSpace(value.HomePolicy)),
			ToolTimeout:   strings.TrimSpace(value.ToolTimeout),
			URL:           value.URL,
			SecretHeaders: maps.Clone(value.SecretHeaders),
		}
		if value.Auth != nil {
			server.Auth = compozyconfig.MCPAuthConfig{
				Registration: compozyconfig.MCPAuthRegistration(
					value.Auth.Registration,
				),
				IssuerURL:       value.Auth.IssuerURL,
				ClientID:        value.Auth.ClientID,
				ClientSecretRef: value.Auth.ClientSecretRef,
				Scopes:          slices.Clone(value.Auth.Scopes),
			}
		}
		servers = append(servers, server)
	}
	return servers
}

// writeAgentDefinitionWithMCP persists attachment changes and rolls back only uncommitted credentials.
func writeAgentDefinitionWithMCP(
	ctx context.Context,
	secrets VaultService,
	path string,
	draft compozyconfig.AgentDefinitionDraft,
	overwrite bool,
	payload *contract.CreateAgentPayload,
	approval AgentMCPApprovalContext,
) (compozyconfig.AgentDef, error) {
	if !overwrite && len(payload.RemoveMCPServers) > 0 {
		return compozyconfig.AgentDef{}, compozyconfig.ErrAgentMCPRemoval
	}
	inputs := payload.MCPServers
	servers := agentMCPServersFromPayload(inputs)
	for index, input := range inputs {
		if err := validateAgentMCPSecretHeaderValues(input, servers[index].Auth.Enabled()); err != nil {
			return compozyconfig.AgentDef{}, err
		}
	}
	written := []string{}
	rollback := func() error { return rollbackAgentMCPRefs(ctx, secrets, written) }
	for i, input := range inputs {
		server := &servers[i]
		if server.Reference && len(input.SecretHeaderValues)+len(input.SecretEnvValues) > 0 {
			return compozyconfig.AgentDef{}, errors.Join(
				compozyconfig.ErrInvalidAgentDefinition,
				fmt.Errorf("a reference cannot contain credentials"),
				rollback(),
			)
		}
		if server.SecretHeaders == nil {
			server.SecretHeaders = map[string]string{}
		}
		if server.SecretEnv == nil {
			server.SecretEnv = map[string]string{}
		}
		for _, binding := range []struct{ values, refs map[string]string }{
			{input.SecretHeaderValues, server.SecretHeaders}, {input.SecretEnvValues, server.SecretEnv},
		} {
			for key, value := range binding.values {
				if secrets == nil {
					return compozyconfig.AgentDef{}, errors.Join(
						fmt.Errorf("agent MCP credentials require Vault"),
						rollback(),
					)
				}
				if strings.TrimSpace(value) == "" {
					return compozyconfig.AgentDef{}, errors.Join(
						compozyconfig.ErrInvalidAgentDefinition,
						fmt.Errorf("MCP credential must not be empty"),
						rollback(),
					)
				}
				ref := "vault:mcp/shared/agent-attachments/" + strings.ToLower(rand.Text())
				written = append(written, ref)
				if _, err := secrets.PutSecret(ctx, ref, "mcp", value); err != nil {
					return compozyconfig.AgentDef{}, errors.Join(err, rollback())
				}
				binding.refs[key] = ref
			}
		}
	}
	var agent compozyconfig.AgentDef
	err := commitAgentMCPDefinition(ctx, path, servers, func() error {
		var writeErr error
		agent, writeErr = compozyconfig.CreateAgentDefWithMCPServers(
			path,
			draft,
			overwrite,
			servers,
			payload.RemoveMCPServers,
		)
		return writeErr
	}, func() (compozyconfig.AgentDef, error) { return compozyconfig.LoadAgentDefFile(path) }, approval)
	if err != nil {
		// Failed recovery or close can leave committed refs; their credentials must remain usable.
		if agent.Name != "" {
			return agent, err
		}
		return compozyconfig.AgentDef{}, errors.Join(err, rollback())
	}
	persisted, err := compozyconfig.LoadAgentDefFile(path)
	if err != nil {
		return agent, err
	}
	return persisted, nil
}

// validateAgentMCPSecretHeaderValues checks raw values and refs together before any Vault writes.
func validateAgentMCPSecretHeaderValues(input contract.AgentMCPServerInput, authEnabled bool) error {
	headers := make(map[string]string, len(input.SecretHeaders)+len(input.SecretHeaderValues))
	maps.Copy(headers, input.SecretHeaders)
	for name, value := range input.SecretHeaderValues {
		if _, exists := headers[name]; exists {
			return errors.Join(
				compozyconfig.ErrInvalidAgentDefinition,
				&mcppolicy.Error{Code: mcppolicy.CodeDuplicateHeader, Header: strings.ToLower(name)},
			)
		}
		headers[name] = value
	}
	if err := mcppolicy.ValidateHeaders(nil, headers, mcppolicy.SourceOperatorSecret, authEnabled); err != nil {
		return errors.Join(compozyconfig.ErrInvalidAgentDefinition, err)
	}
	return nil
}

func (h *BaseHandlers) writeUpdatedAgentDefinition(
	c *gin.Context,
	path string,
	draft compozyconfig.AgentDefinitionDraft,
	payload *contract.CreateAgentPayload,
	approval AgentMCPApprovalContext,
) (compozyconfig.AgentDef, error) {
	return writeAgentDefinitionWithMCP(c.Request.Context(), h.Vault, path, draft, true, payload, approval)
}

// RollbackAgentMCPSecretValues removes only credentials minted by a failed create request.
func RollbackAgentMCPSecretValues(
	ctx context.Context,
	secrets VaultService,
	agent compozyconfig.AgentDef,
	inputs []contract.AgentMCPServerInput,
) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var result error
	for _, input := range inputs {
		for _, server := range agent.MCPServers {
			if server.Name != strings.TrimSpace(input.Name) {
				continue
			}
			for key := range input.SecretHeaderValues {
				result = errors.Join(result, secrets.DeleteSecret(cleanupCtx, server.SecretHeaders[key]))
			}
			for key := range input.SecretEnvValues {
				result = errors.Join(result, secrets.DeleteSecret(cleanupCtx, server.SecretEnv[key]))
			}
		}
	}
	return result
}

// rollbackCreatedAgentWithMCP removes minted credentials once their definition has been deleted.
func (h *BaseHandlers) rollbackCreatedAgentWithMCP(
	ctx context.Context,
	agent compozyconfig.AgentDef,
	inputs []contract.AgentMCPServerInput,
) error {
	deleted, rollbackErr := h.rollbackCreatedAgentDefinition(ctx, agent.SourcePath)
	if !deleted {
		return rollbackErr
	}
	return errors.Join(rollbackErr, RollbackAgentMCPSecretValues(ctx, h.Vault, agent, inputs))
}

func rollbackAgentMCPRefs(ctx context.Context, secrets VaultService, written []string) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var err error
	for _, ref := range written {
		if deleteErr := secrets.DeleteSecret(cleanupCtx, ref); !errors.Is(deleteErr, vault.ErrSecretNotFound) {
			err = errors.Join(err, deleteErr)
		}
	}
	return err
}
