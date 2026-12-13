package extensionpkg

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"uuid"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type hostAPIToolInvocations struct {
	mu          sync.Mutex
	invocations map[string]hostAPIToolInvocation
}

type hostAPIToolInvocation struct {
	instance         InstanceKey
	sessionID        string
	workspaceID      string
	subjectSessionID string
	callContext      context.Context
}

// BeginExtensionToolCall binds an opaque invocation ID to one active tool call.
func (h *HostAPIHandler) BeginExtensionToolCall(
	ctx context.Context,
	key InstanceKey,
	req toolspkg.ExtensionToolCallRequest,
) (string, func(), error) {
	if ctx == nil {
		return "", nil, errors.New("extension: tool call context is required")
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	key = key.Normalize()
	if err := key.Validate(); err != nil {
		return "", nil, err
	}

	sessionID := strings.TrimSpace(req.SessionID)
	subjectSessionID := strings.TrimSpace(req.SubjectSessionID)
	if req.Caller.Kind == string(workspaceaccess.ActorHuman) {
		subjectSessionID = cmp.Or(subjectSessionID, sessionID)
		sessionID = ""
	}
	id := uuid.NewV4().String()
	var workspaceID string
	if req.TrustedWorkspace != nil {
		workspaceID = req.TrustedWorkspace.ID
	}
	callContext, cancel := context.WithCancel(ctx)
	registry := &h.toolInvocations
	registry.mu.Lock()
	if registry.invocations == nil {
		registry.invocations = make(map[string]hostAPIToolInvocation)
	}
	registry.invocations[id] = hostAPIToolInvocation{
		instance: key, sessionID: sessionID, workspaceID: workspaceID,
		subjectSessionID: subjectSessionID, callContext: callContext,
	}
	registry.mu.Unlock()

	return id, sync.OnceFunc(func() {
		cancel()
		registry.mu.Lock()
		delete(registry.invocations, id)
		registry.mu.Unlock()
	}), nil
}

func (h *HostAPIHandler) activeToolInvocation(ctx context.Context, id string) (hostAPIToolInvocation, bool) {
	registry := &h.toolInvocations
	registry.mu.Lock()
	invocation, ok := registry.invocations[strings.TrimSpace(id)]
	registry.mu.Unlock()
	if !ok || invocation.instance.Name != hostAPIExtensionNameFromContext(ctx) {
		return hostAPIToolInvocation{}, false
	}
	if key, bound := hostAPIInstanceKeyFromContext(ctx); bound && key != invocation.instance {
		return hostAPIToolInvocation{}, false
	}
	if invocation.callContext != nil && invocation.callContext.Err() != nil {
		return hostAPIToolInvocation{}, false
	}
	return invocation, true
}
