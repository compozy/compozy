package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

// ListAgents returns all readable agent definitions in home paths.
func (h *BaseHandlers) ListAgents(c *gin.Context) {
	if workspaceRef := agentWorkspaceRef(c); workspaceRef != "" {
		profileName, err := h.agentResourceProfileName(c)
		if err != nil {
			h.respondProfileReadScopeError(c, err)
			return
		}
		resolved, err := h.workspaceAgentEntriesWithDiagnostics(
			c.Request.Context(),
			workspaceRef,
			profileName,
		)
		if err != nil {
			h.respondError(c, statusForAgentWorkspaceError(err), err)
			return
		}
		h.respondAgentEntries(
			c,
			resolved.Entries,
			&resolved.Config,
			resolved.WorkspaceID,
			resolved.Diagnostics,
		)
		return
	}
	profileScope, profileName, err := h.agentResourceProfile(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	resolved, err := h.globalAgentEntries(c.Request.Context(), profileScope.ProfileID, profileName)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	h.respondAgentEntries(c, resolved.Entries, &resolved.Config, "")
}

// CreateAgent writes a new global or workspace-local AGENT.md definition.
func (h *BaseHandlers) CreateAgent(c *gin.Context) {
	startedAt := time.Now()
	var req contract.CreateAgentRequest
	if err := decodeStrictCreateAgentRequest(c, &req); err != nil {
		h.respondError(
			c,
			http.StatusBadRequest,
			fmt.Errorf("%s: decode create agent request: %w", h.transportName(), err),
		)
		return
	}

	if !h.allowAgentPermissionPolicyWrite(c, req.Agent.SessionApproval, req.Agent.PermissionRules != nil) {
		return
	}
	if !h.allowAgentMCPSecretValues(c, req.Agent.MCPServers) {
		return
	}
	if !h.allowWorkspaceAccessWrite(c, req.Agent.WorkspaceAccess) {
		return
	}
	profileName := ""
	var err error
	if req.Scope == contract.AgentCreateScopeWorkspace ||
		(req.Scope == contract.AgentCreateScopeGlobal && req.Agent.Appearance == nil) {
		profileName, err = h.agentResourceProfileName(c)
		if err != nil {
			h.respondProfileReadScopeError(c, err)
			return
		}
	}
	draft, path, workspaceID, runtimeConfig, err := h.createAgentDraftAndPath(c.Request.Context(), req, profileName)
	if err != nil {
		h.respondError(c, statusForCreateAgentError(err), err)
		return
	}
	if h.AgentDefinitionSync == nil {
		h.respondError(c, http.StatusServiceUnavailable, errAgentDefinitionSyncUnavailable)
		return
	}

	var warnings []string
	agent, err := writeAgentDefinitionWithMCP(
		c.Request.Context(),
		h.Vault,
		path,
		draft,
		nil,
		&req.Agent,
		agentMCPApprovalContext(h.Settings, workspaceID, profileName, &warnings),
	)
	if err != nil {
		h.respondError(c, statusForCreateAgentError(err), err)
		return
	}
	syncStartedAt := time.Now()
	if err := h.AgentDefinitionSync.Sync(c.Request.Context()); err != nil {
		syncErr := errors.Join(
			fmt.Errorf("api: sync created agent definition: %w", err),
			h.rollbackCreatedAgentWithMCP(c.Request.Context(), agent, req.Agent.MCPServers),
		)
		h.logAgentMutationFailure("create", agent.SourcePath, startedAt, time.Since(syncStartedAt), syncErr)
		h.respondError(c, http.StatusInternalServerError, syncErr)
		return
	}
	entry := h.agentCatalogEntryFromDef(agent, workspaceID)
	h.logAgentMutation("create", &entry, startedAt, time.Since(syncStartedAt))
	response := contract.AgentResponse{
		Agent:    AgentPayloadFromEntryWithConfig(&entry, &runtimeConfig),
		Warnings: warnings,
	}
	h.recordProjectAgentWrite(c, workspaceID, profileName, nil, agent, &response)
	c.JSON(http.StatusCreated, response)
}

// rollbackCreatedAgentDefinition reports deletion separately from catalog reconciliation failures.
func (h *BaseHandlers) rollbackCreatedAgentDefinition(ctx context.Context, sourcePath string) (bool, error) {
	agentsRoot := filepath.Dir(filepath.Dir(sourcePath))
	if err := compozyconfig.DeleteAgentDefinition(agentsRoot, sourcePath); err != nil {
		return false, fmt.Errorf("api: roll back created agent definition: %w", err)
	}
	if err := h.AgentDefinitionSync.Sync(ctx); err != nil {
		return true, fmt.Errorf("api: reconcile catalog after create rollback: %w", err)
	}
	return true, nil
}

// GetAgent returns one agent definition by name.
func (h *BaseHandlers) GetAgent(c *gin.Context) {
	if workspaceRef := agentWorkspaceRef(c); workspaceRef != "" {
		profileName, err := h.agentResourceProfileName(c)
		if err != nil {
			h.respondProfileReadScopeError(c, err)
			return
		}
		entry, cfg, err := h.workspaceAgentDef(
			c.Request.Context(),
			workspaceRef,
			c.Param("name"),
			profileName,
		)
		if err != nil {
			h.respondError(c, statusForAgentWorkspaceError(err), err)
			return
		}
		h.respondAgentWithEnvironment(c, &entry, &cfg)
		return
	}
	cfg, err := h.activeConfig(c.Request.Context())
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	profileScope, profileName, err := h.agentResourceProfile(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	if h.AgentCatalog != nil {
		entries, listErr := h.AgentCatalog.ListAgentsForWorkspace(
			c.Request.Context(),
			&workspacepkg.ResolvedWorkspace{ProfileID: profileScope.ProfileID, ProfileName: profileName},
		)
		if listErr != nil {
			h.respondError(c, http.StatusInternalServerError, listErr)
			return
		}
		target := strings.TrimSpace(c.Param("name"))
		for i := range entries {
			entry := &entries[i]
			if strings.TrimSpace(entry.Def.Name) == target {
				h.respondAgentWithEnvironment(c, entry, &cfg)
				return
			}
		}
		h.respondError(c, http.StatusNotFound, newAgentNotFoundError(target))
		return
	}
	agentDefs, err := compozyconfig.LoadWorkspaceAgentDefs("", nil, h.HomePaths, profileName)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	for _, agent := range agentDefs {
		if strings.TrimSpace(agent.Name) != strings.TrimSpace(c.Param("name")) {
			continue
		}
		h.respondAgentWithEnvironment(c, new(h.agentCatalogEntryFromDef(agent, "")), &cfg)
		return
	}
	h.respondError(c, http.StatusNotFound, newAgentNotFoundError(strings.TrimSpace(c.Param("name"))))
}

// agentWorkspaceRef returns the project selector of an agent read. The User reference selects the
// user-layer definitions, which is the route's omission population (USW ADR-004, AP route matrix).
func agentWorkspaceRef(c *gin.Context) string {
	ref := strings.TrimSpace(c.Query("workspace"))
	if workspacepkg.ParseRef(ref).Kind == workspacepkg.RefUser {
		return ""
	}
	return ref
}
