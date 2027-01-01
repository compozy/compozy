package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/agentmemory"
	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeAgentMemoryInput struct {
	Text            string `json:"text"`
	Until           string `json:"until"`
	Match           string `json:"match"`
	Document        string `json:"document"`
	Query           string `json:"query"`
	IncludeSessions bool   `json:"include_sessions"`
}

const agentMemoryDigestKey = "digest"

func (n *daemonNativeTools) agentMemoryToolBindings() map[toolspkg.ToolID]nativeToolBinding {
	available := n.sessionAwareAvailability(
		func() bool { return n.deps.AgentMemory != nil && n.deps.AgentCatalog != nil && n.deps.Sessions != nil },
	)
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDAgentMemoryAdd:     {call: n.agentMemoryCall, availability: available},
		toolspkg.ToolIDAgentMemoryReplace: {call: n.agentMemoryCall, availability: available},
		toolspkg.ToolIDAgentMemoryRemove:  {call: n.agentMemoryCall, availability: available},
		toolspkg.ToolIDAgentMemoryChanges: {call: n.agentMemoryCall, availability: available},
		toolspkg.ToolIDAgentMemorySearch:  {call: n.agentMemoryCall, availability: available},
	}
}

func (n *daemonNativeTools) agentMemoryCaller(
	ctx context.Context,
	scope toolspkg.Scope,
	id toolspkg.ToolID,
) (agentmemory.Key, string, error) {
	sessionID, err := requiredCallerSession(id, scope)
	if err != nil {
		return agentmemory.Key{}, "", err
	}
	info, err := n.deps.Sessions.Status(ctx, sessionID)
	if err != nil {
		return agentmemory.Key{}, "", err
	}
	if info == nil || info.ProfileID == "" || info.ProfileID != scope.ProfileID || info.AgentName != scope.AgentName ||
		info.WorkspaceID != scope.WorkspaceID {
		return agentmemory.Key{}, "", nativeAgentMemoryDeniedError(id)
	}
	if n.deps.AgentInstances == nil {
		return agentmemory.Key{}, "", nativeAgentMemoryDeniedError(id)
	}
	instances := n.deps.AgentInstances()
	if instances == nil {
		return agentmemory.Key{}, "", nativeAgentMemoryDeniedError(id)
	}
	if err := instances.Authority.AuthorizeMemory(ctx, info.ID, info.AgentName, info.ProfileID); err != nil {
		return agentmemory.Key{}, "", nativeAgentMemoryDeniedError(id)
	}
	resolved, err := n.nativeSkillWorkspace(ctx, info.ProfileID, info.WorkspaceID)
	if err != nil {
		return agentmemory.Key{}, "", err
	}
	entries, err := n.deps.AgentCatalog.ListAgentsForWorkspace(ctx, resolved)
	if err != nil {
		return agentmemory.Key{}, "", err
	}
	for i := range entries {
		entry := &entries[i]
		if entry.Def.Name != info.AgentName {
			continue
		}
		if entry.Def.EffectiveKind() != compozyconfig.AgentKindAlwaysOn {
			return agentmemory.Key{}, "", nativeInputError(id,
				errors.New("agent_not_always_on: memory requires the owning always-on-agent main session"))
		}
		if entry.MemoryOrigin == "" {
			return agentmemory.Key{}, "", nativeUnavailableError(id, "agent memory identity unavailable")
		}
		source := resolved.Name
		if source == "" {
			source = daemonGlobalLabel
		}
		return agentmemory.Key{
			ProfileID: info.ProfileID,
			Origin:    entry.MemoryOrigin,
			Agent:     info.AgentName,
		}, source, nil
	}
	return agentmemory.Key{}, "", nativeUnavailableError(id, "agent definition unavailable")
}

func nativeAgentMemoryDeniedError(id toolspkg.ToolID) error {
	return toolspkg.NewWorkspaceAccessDeniedError(id, "agent memory requires the owning always-on-agent main session")
}

func (n *daemonNativeTools) agentMemoryCall(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeAgentMemoryInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	key, source, err := n.agentMemoryCaller(ctx, scope, req.ToolID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	var result any
	switch req.ToolID {
	case toolspkg.ToolIDAgentMemoryAdd:
		var doc agentmemory.Document
		doc, err = n.deps.AgentMemory.AsAgent().Add(key, time.Now(), source, input.Text, input.Until)
		result = map[string]any{agentMemoryDigestKey: doc.Digest, "budget": doc.Budget}
	case toolspkg.ToolIDAgentMemoryReplace:
		var doc agentmemory.Document
		doc, err = n.deps.AgentMemory.AsAgent().Replace(key, input.Match, input.Text)
		result = map[string]any{agentMemoryDigestKey: doc.Digest}
	case toolspkg.ToolIDAgentMemoryRemove:
		var doc agentmemory.Document
		var removed int
		doc, removed, err = n.deps.AgentMemory.AsAgent().Remove(key, input.Match)
		result = map[string]any{agentMemoryDigestKey: doc.Digest, "removed": removed}
	case toolspkg.ToolIDAgentMemoryChanges:
		var changes []agentmemory.Change
		changes, err = n.deps.AgentMemory.AsAgent().Changes(key)
		result = map[string]any{"changes": changes}
	case toolspkg.ToolIDAgentMemorySearch:
		if input.Document != "" {
			if input.Query != "" || input.IncludeSessions {
				return toolspkg.ToolResult{}, nativeInputError(
					req.ToolID,
					errors.New("use document without query or include_sessions"),
				)
			}
			result, err = n.nativeMemoryDocument(key, input.Document)
			break
		}
		if input.Query == "" {
			return toolspkg.ToolResult{}, nativeInputError(
				req.ToolID,
				errors.New("specify a query or a memory document"),
			)
		}
		result, err = n.searchAgentMemory(ctx, scope, key, input)
	default:
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, errors.New("unknown agent memory operation"))
	}
	if errors.Is(err, agentmemory.ErrRuleProtected) {
		// A generic invalid-input message would hide why the write failed and who can make it.
		message := agentmemory.ErrRuleProtected.Error() + ": operator rules are changed only by the " +
			"operator (compozy agent memory add|replace|remove, or the agent's Memory editor)"
		toolErr := toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied, req.ToolID, message,
			fmt.Errorf("%w: %w", toolspkg.ErrToolDenied, err), toolspkg.ReasonPolicyDenied,
		)
		toolErr.PublicMessage = message
		return toolspkg.ToolResult{}, toolErr
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	return structuredResult(result, "Agent memory operation completed.")
}

func (n *daemonNativeTools) searchAgentMemory(
	ctx context.Context, scope toolspkg.Scope, key agentmemory.Key, input nativeAgentMemoryInput,
) (any, error) {
	results, err := n.deps.AgentMemory.Search(key, input.Query)
	if err == nil && input.IncludeSessions {
		var matches []agentmemory.SearchResult
		matches, err = core.SearchAgentMemorySessions(
			ctx,
			n.deps.Sessions,
			n.deps.WorkspaceAccess,
			workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   scope.SessionID,
				WorkspaceID: scope.WorkspaceID,
				AgentName:   scope.AgentName,
			},
			key.ProfileID,
			input.Query,
		)
		results = append(results, matches...)
	}
	return map[string]any{"results": results}, err
}

func (n *daemonNativeTools) nativeMemoryDocument(key agentmemory.Key, document string) (any, error) {
	var doc agentmemory.Document
	var err error
	switch document {
	case "current":
		doc, err = n.deps.AgentMemory.Read(key)
	case "archive":
		doc, err = n.deps.AgentMemory.Archive(key)
	default:
		return nil, errors.New("document must be current or archive")
	}
	if err != nil {
		return nil, err
	}
	type note struct {
		Source string `json:"source"`
		agentmemory.Entry
	}
	results := make([]note, len(doc.Entries))
	for i, entry := range doc.Entries {
		results[i] = note{Source: document, Entry: entry}
	}
	return map[string]any{"results": results}, nil
}
