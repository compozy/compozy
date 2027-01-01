package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

func (c *daemonClient) AgentMemory(
	ctx context.Context,
	name string,
	query AgentQuery,
	operation string,
	body any,
) (json.RawMessage, error) {
	method, path, err := agentMemoryRoute(operation)
	if err != nil {
		return nil, err
	}
	if operation == agentMemoryEditOperation || operation == agentMemoryForgetOperation {
		mutation, ok := body.(agentMemoryEntryMutation)
		if !ok || mutation.digest == "" || mutation.digest == "." || mutation.digest == ".." ||
			strings.Contains(mutation.digest, "/") {
			return nil, cliErrorf("invalid memory entry digest")
		}
		path += "/" + url.PathEscape(mutation.digest)
		body = nil
		if operation == agentMemoryEditOperation {
			body = mutation.edit
		}
	}
	if operation == agentMemoryUndoOperation {
		id, ok := body.(string)
		if !ok || !strings.HasPrefix(id, "chg_") || strings.ContainsAny(id, "/\\") {
			return nil, cliErrorf("Invalid memory change ID.")
		}
		path += "/" + url.PathEscape(id) + "/undo"
		body = nil
	}
	var response json.RawMessage
	path = "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/memory" + path
	if err := c.doJSON(ctx, method, path, agentValues(query), body, &response); err != nil {
		return nil, err
	}
	return response, nil
}

func agentMemoryRoute(operation string) (string, string, error) {
	switch operation {
	case agentMemoryArchiveOperation:
		return http.MethodGet, "/archive", nil
	case agentMemoryEditOperation:
		return http.MethodPatch, agentMemoryEntriesPath, nil
	case agentMemoryForgetOperation:
		return http.MethodDelete, agentMemoryEntriesPath, nil
	case loopInspectKey:
		return http.MethodGet, "", nil
	case terminalStreamModeWrite:
		return http.MethodPut, "", nil
	case agentMemoryAddOperation:
		return http.MethodPost, agentMemoryEntriesPath, nil
	case agentMemoryReplaceOperation:
		return http.MethodPatch, agentMemoryEntriesPath, nil
	case cliRemoveAction:
		return http.MethodDelete, agentMemoryEntriesPath, nil
	case agentMemorySearchOperation:
		return http.MethodPost, "/search", nil
	case cliValidateVerb:
		return http.MethodPost, "/validate", nil
	case agentMemoryChangesOperation:
		return http.MethodGet, agentMemoryChangesPath, nil
	case agentMemoryUndoOperation:
		return http.MethodPost, agentMemoryChangesPath, nil
	case agentMemoryHistoryOperation:
		return http.MethodGet, "/history", nil
	case agentMemoryRollbackOperation:
		return http.MethodPost, "/rollback", nil
	default:
		return "", "", cliErrorf("unknown agent memory operation")
	}
}
