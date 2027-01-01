package core

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) RegisterAgentMemoryRoutes(agents gin.IRouter) {
	for _, route := range []struct{ method, path, operation string }{
		{http.MethodGet, "/:name/memory", memoryOpRead}, {http.MethodPut, "/:name/memory", "write"},
		{http.MethodPost, agentMemoryEntriesRoute, "add"}, {http.MethodPatch, agentMemoryEntriesRoute, "replace"},
		{http.MethodDelete, agentMemoryEntriesRoute, "remove"}, {http.MethodPost, "/:name/memory/search", "search"},
		{http.MethodPost, "/:name/memory/validate", "validate"}, {http.MethodGet, "/:name/memory/history", "history"},
		{http.MethodGet, "/:name/memory/changes", memoryOpChanges},
		{http.MethodPost, "/:name/memory/changes/:id/undo", memoryOpUndo},
		{http.MethodPost, "/:name/memory/rollback", "rollback"},
		{http.MethodGet, "/:name/memory/archive", "archive"},
		{http.MethodPatch, agentMemoryEntriesRoute + "/:entry_digest", memoryOpEdit},
		{http.MethodDelete, agentMemoryEntriesRoute + "/:entry_digest", memoryOpForget},
	} {
		agents.Handle(route.method, route.path, func(c *gin.Context) { h.agentMemoryOperation(c, route.operation) })
	}
}

func (h *BaseHandlers) agentMemoryTarget(c *gin.Context) (agentmemory.Key, string, error) {
	if h.AgentMemory == nil {
		return agentmemory.Key{}, "", errors.New("agent_memory_unavailable")
	}
	scope, profileName, err := h.agentResourceProfile(c)
	if err != nil {
		return agentmemory.Key{}, "", err
	}
	ref := strings.TrimSpace(c.Query("workspace"))
	name := pathAgentName(c)
	callerOrigin, ref, err := h.agentMemoryCallerOrigin(c, ref, name, scope.ProfileID, profileName)
	if err != nil {
		return agentmemory.Key{}, "", err
	}
	if ref == userScopeWorkspaceRef {
		ref = ""
	}
	var entries workspaceAgentEntries
	if ref == "" {
		entries, err = h.globalAgentEntries(c.Request.Context(), scope.ProfileID, profileName)
	} else {
		entries, err = h.workspaceAgentEntriesWithDiagnostics(c.Request.Context(), ref, profileName)
	}
	if err != nil {
		return agentmemory.Key{}, "", err
	}
	for i := range entries.Entries {
		entry := &entries.Entries[i]
		if entry.Def.Name != name {
			continue
		}
		if entry.Def.EffectiveKind() != compozyconfig.AgentKindAlwaysOn {
			return agentmemory.Key{}, "", errors.New("agent_not_always_on")
		}
		if callerOrigin != "" && callerOrigin != entry.MemoryOrigin {
			return agentmemory.Key{}, "", errors.New("agent_instance_forbidden")
		}
		if entry.MemoryOrigin == "" {
			return agentmemory.Key{}, "", errors.New("agent_memory_identity_unavailable")
		}
		source := entries.WorkspaceName
		if source == "" {
			source = "Global"
		}
		return agentmemory.Key{ProfileID: scope.ProfileID, Origin: entry.MemoryOrigin, Agent: name}, source, nil
	}
	return agentmemory.Key{}, "", os.ErrNotExist
}

func (h *BaseHandlers) agentMemoryOperation(c *gin.Context, operation string) {
	if (operation == memoryOpEdit || operation == memoryOpForget || operation == memoryOpUndo) && !projectOperator(c) {
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Code: personOnlyErrorCode, Error: "Only the operator can edit, forget or undo a memory entry.",
		})
		return
	}
	key, source, err := h.agentMemoryTarget(c)
	if err != nil {
		h.respondAgentMemoryError(c, err)
		return
	}
	result, err := h.performAgentMemoryOperation(c, operation, key, source)
	if err != nil {
		h.respondAgentMemoryError(c, err)
		return
	}
	if doc, ok := result.(agentmemory.Document); ok {
		payload := agentMemoryDocumentPayload(doc)
		if operation == memoryOpRead {
			payload.SearchReady = new(h.AgentMemory.SearchReady(c.Request.Context(), key))
		}
		result = payload
	}
	c.JSON(http.StatusOK, result)
}

func (h *BaseHandlers) performAgentMemoryOperation(
	c *gin.Context, operation string, key agentmemory.Key, source string,
) (any, error) {
	var err error
	var result any
	switch operation {
	case memoryOpRead:
		result, err = h.AgentMemory.Read(key)
	case "archive":
		result, err = h.AgentMemory.Archive(key)
	case memoryOpEdit:
		var req contract.AgentMemoryEditRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			result, err = h.AgentMemory.EditEntry(key, c.Param("entry_digest"), req.Text)
		}
	case memoryOpForget:
		result, err = h.AgentMemory.ForgetEntry(key, c.Param("entry_digest"))
	case memoryOpChanges:
		list := h.AgentMemory.Changes
		if !projectOperator(c) {
			list = h.AgentMemory.AsAgent().Changes
		}
		changes, err := list(key)
		return agentMemoryChangesPayload(changes), err
	case memoryOpUndo:
		return h.AgentMemory.Undo(key, c.Param("id"))
	case "history":
		var revisions []agentmemory.Revision
		revisions, err = h.AgentMemory.History(key)
		result = agentMemoryHistoryPayload(revisions)
	case "search":
		var req contract.AgentMemorySearchRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			var results []agentmemory.SearchResult
			results, err = h.searchAgentMemory(c, key, req)
			result = agentMemorySearchPayload(results)
		}
	case "validate":
		var req contract.AgentMemoryValidateRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			result = agentMemoryValidationPayload(req.Content)
		}
	default:
		return h.writeAgentMemory(c, operation, key, source)
	}
	return result, err
}

func (h *BaseHandlers) writeAgentMemory(
	c *gin.Context, operation string, key agentmemory.Key, source string,
) (any, error) {
	// A caller acting as the agent itself keeps the operator rules exactly as they are.
	writer, agentCaller := h.agentMemoryWriterFor(c)
	var result any
	var err error
	switch operation {
	case "write":
		var req contract.AgentMemoryWriteRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			result, err = writer.Write(key, req.Content, req.ExpectedDigest)
		}
	case "add":
		var req contract.AgentMemoryAddRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			result, err = h.addAgentMemory(key, source, req, agentCaller)
		}
	case "replace":
		var req contract.AgentMemoryReplaceRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			result, err = writer.Replace(key, req.Match, req.Text)
		}
	case "remove":
		var req contract.AgentMemoryRemoveRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			var doc agentmemory.Document
			var removed int
			doc, removed, err = writer.Remove(key, req.Match)
			result = contract.AgentMemoryRemoveResponse{Digest: doc.Digest, Removed: removed}
		}
	case "rollback":
		var req contract.AgentMemoryRollbackRequest
		if err = decodeAuthoredJSONBody(c, &req, false); err == nil {
			result, err = writer.Rollback(key, req.Revision)
		}
	}
	return result, err
}

// agentMemoryWriter is the write surface shared by the operator store and its agent view.
type agentMemoryWriter interface {
	Write(key agentmemory.Key, content, expectedDigest string) (agentmemory.Document, error)
	Replace(key agentmemory.Key, match, text string) (agentmemory.Document, error)
	Remove(key agentmemory.Key, match string) (agentmemory.Document, int, error)
	Rollback(key agentmemory.Key, revision string) (agentmemory.Document, error)
}

// Only the operator may write binding memory rules.
func (h *BaseHandlers) agentMemoryWriterFor(c *gin.Context) (agentMemoryWriter, bool) {
	if !projectOperator(c) {
		return h.AgentMemory.AsAgent(), true
	}
	return h.AgentMemory, false
}

func (h *BaseHandlers) addAgentMemory(
	key agentmemory.Key, source string, req contract.AgentMemoryAddRequest, agentCaller bool,
) (agentmemory.Document, error) {
	switch req.Kind {
	case "", agentmemory.KindNote:
		if agentCaller {
			return h.AgentMemory.AsAgent().Add(key, time.Now(), source, req.Text, req.Until)
		}
		return h.AgentMemory.Add(key, time.Now(), source, req.Text, req.Until)
	case agentmemory.KindRule:
		if agentCaller {
			return agentmemory.Document{}, agentmemory.ErrRuleProtected
		}
		if req.Until != "" {
			return agentmemory.Document{}, errors.New("a rule takes no expiry")
		}
		return h.AgentMemory.AddRule(key, req.Text)
	default:
		return agentmemory.Document{}, errors.New("memory kind must be note or rule")
	}
}

func (h *BaseHandlers) respondAgentMemoryError(c *gin.Context, err error) {
	status := StatusForAgentIdentityError(err)
	if status == http.StatusInternalServerError {
		status = http.StatusUnprocessableEntity
	}
	switch {
	case errors.Is(err, agentmemory.ErrConflict),
		errors.Is(err, agentmemory.ErrChangedAgain),
		errors.Is(err, agentmemory.ErrAlreadyBack):
		status = http.StatusConflict
	case errors.Is(err, agentmemory.ErrRuleProtected):
		status = http.StatusForbidden
	case errors.Is(err, os.ErrNotExist):
		status = http.StatusNotFound
	case strings.Contains(err.Error(), "forbidden"):
		status = http.StatusForbidden
	case strings.Contains(err.Error(), "unavailable"):
		status = http.StatusServiceUnavailable
	}
	code := ""
	switch {
	case errors.Is(err, agentmemory.ErrConflict):
		code = "agent_memory_conflict"
	case errors.Is(err, agentmemory.ErrChangedAgain):
		code = "memory_changed_again"
	case errors.Is(err, agentmemory.ErrAlreadyBack):
		code = "memory_already_back"
	case errors.Is(err, agentmemory.ErrBudgetExceeded):
		code = "agent_memory_budget_exceeded"
	case errors.Is(err, agentmemory.ErrEntryTooLarge):
		code = "agent_memory_entry_too_large"
	case errors.Is(err, agentmemory.ErrRuleProtected):
		code = "agent_memory_rule_protected"
	case err.Error() == "agent_not_always_on":
		code = "agent_not_always_on"
	case err.Error() == "agent_instance_forbidden":
		code = "agent_instance_forbidden"
	}
	if code != "" {
		err = agentMemoryRouteError{cause: err, code: code}
	}
	h.respondError(c, status, err)
}

type agentMemoryRouteError struct {
	cause error
	code  string
}

var _ diagnosticCodeCarrier = agentMemoryRouteError{}

func (e agentMemoryRouteError) Error() string          { return e.cause.Error() }
func (e agentMemoryRouteError) Unwrap() error          { return e.cause }
func (e agentMemoryRouteError) DiagnosticCode() string { return e.code }

const (
	agentMemoryEntriesRoute = "/:name/memory/entries"
	memoryOpRead            = "read"
	memoryOpUndo            = "undo"
	memoryOpChanges         = "changes"
	memoryOpEdit            = "edit"
	memoryOpForget          = "forget"
)

func (h *BaseHandlers) agentMemoryCallerOrigin(
	c *gin.Context,
	ref, name, profileID, profileName string,
) (string, string, error) {
	callerOrigin := ""
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return callerOrigin, ref, nil
	}
	caller, err := h.resolveAgentCallerForWorkspace(c.Request.Context(), credentials, "agent.memory", ref)
	if err != nil {
		return "", ref, err
	}
	if caller.Session.AgentName != name || caller.Session.ProfileID != profileID {
		return "", ref, errors.New("agent_instance_forbidden")
	}
	if h.AgentInstances == nil {
		return "", ref, errors.New("agent_instance_forbidden")
	}
	if err := h.AgentInstances.Authority.AuthorizeMemory(
		c.Request.Context(),
		caller.Session.ID,
		name,
		profileID,
	); err != nil {
		return "", ref, errors.New("agent_instance_forbidden")
	}
	var own workspaceAgentEntries
	if caller.Session.WorkspaceID == "" {
		own, err = h.globalAgentEntries(c.Request.Context(), profileID, profileName)
	} else {
		own, err = h.workspaceAgentEntriesWithDiagnostics(
			c.Request.Context(),
			caller.Session.WorkspaceID,
			profileName,
		)
	}
	if err != nil {
		return "", ref, err
	}
	for i := range own.Entries {
		entry := &own.Entries[i]
		if entry.Def.Name == name {
			callerOrigin = entry.MemoryOrigin
		}
	}
	if callerOrigin == "" {
		return "", ref, errors.New("agent_instance_forbidden")
	}
	if ref == "" {
		ref = caller.Session.WorkspaceID
	}
	return callerOrigin, ref, nil
}
