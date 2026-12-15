package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/retired"
	"github.com/compozy/compozy/internal/subprocess"
)

// Handle dispatches one Host API request for the named extension.
func (h *HostAPIHandler) Handle(
	ctx context.Context,
	extName string,
	method string,
	params json.RawMessage,
) (any, error) {
	if h == nil {
		return nil, errors.New("extension: host api handler is required")
	}
	if ctx == nil {
		return nil, errors.New("extension: host api context is required")
	}

	method = strings.TrimSpace(method)
	if replacement, isRetired := retired.Lookup(retired.HostMethod, method); isRetired {
		return nil, hostAPIRetiredRPCError(&ErrHostAPIRetiredError{
			Method:      method,
			Replacement: replacement,
		})
	}
	handler, ok := h.methods[method]
	if !ok {
		return nil, methodNotFoundRPCError(method)
	}

	capabilityGrantID := hostAPICapabilityGrantIDFromContext(ctx)
	if capabilityGrantID == "" {
		capabilityGrantID = extName
	}
	grant, err := h.capChecker.authorizeHostAPI(capabilityGrantID, method)
	if err != nil {
		return nil, rpcCapabilityDenied(err)
	}
	limiter := h.limiter
	hostCtx := withHostAPIExtensionName(ctx, extName)
	rateKey := extName
	if method == string(extensioncontract.HostAPIMethodViewPatch) {
		limiter = h.viewLimiter
		rateKey = h.viewHostAPIRateKey(hostCtx, extName, params)
	} else if _, scoped := h.workspaceRateScopes[extName]; scoped {
		if binding, defined := HostAPIWorkspaceBindingFor(
			extensioncontract.HostAPIMethod(method),
		); defined &&
			binding != HostAPIWorkspaceBindingNone {
			rateKey = h.workspaceHostAPIRateKey(hostCtx, extName, params)
		}
	}
	if err := limiter.Allow(rateKey, method); err != nil {
		return nil, normalizeHostAPIRPCError(method, err)
	}

	if method == hostAPISessionsListPath {
		hostCtx = withExecutionRootAccess(hostCtx, grant.source, params)
	}
	params, err = h.bindWorkspaceScopedParams(hostCtx, method, params)
	if err != nil {
		return nil, normalizeHostAPIRPCError(method, err)
	}
	result, err := handler(hostCtx, params)
	if err != nil {
		return nil, normalizeHostAPIRPCError(method, err)
	}
	return result, nil
}

// HandleMethod returns a subprocess-compatible handler for one Host API method.
func (h *HostAPIHandler) HandleMethod(method string) subprocess.HandlerFunc {
	method = strings.TrimSpace(method)
	return func(ctx context.Context, params json.RawMessage) (any, error) {
		return h.Handle(ctx, hostAPIExtensionNameFromContext(ctx), method, params)
	}
}

// MethodHandlers returns the subprocess-compatible handler set for every Host API method,
// including retired Task Host API methods so they return host_api_retired over real transport.
func (h *HostAPIHandler) MethodHandlers() map[string]subprocess.HandlerFunc {
	retiredMethods := retired.Names(retired.HostMethod)
	out := make(map[string]subprocess.HandlerFunc, len(h.methods)+len(retiredMethods))
	for method := range h.methods {
		out[method] = h.HandleMethod(method)
	}
	for _, method := range retiredMethods {
		if _, exists := out[method]; !exists {
			out[method] = h.HandleMethod(method)
		}
	}
	return out
}

type hostAPIResourceSession struct {
	Actor resources.MutationActor
}

func withHostAPIResourceSession(ctx context.Context, session *hostAPIResourceSession) context.Context {
	if ctx == nil || session == nil {
		return ctx
	}
	cloned := &hostAPIResourceSession{Actor: cloneResourceMutationActor(session.Actor)}
	return context.WithValue(ctx, hostAPIResourceSessionContextKey, cloned)
}

func hostAPIResourceSessionFromContext(ctx context.Context) (*hostAPIResourceSession, bool) {
	if ctx == nil {
		return nil, false
	}
	value, ok := ctx.Value(hostAPIResourceSessionContextKey).(*hostAPIResourceSession)
	if !ok || value == nil {
		return nil, false
	}
	return &hostAPIResourceSession{Actor: cloneResourceMutationActor(value.Actor)}, true
}

func cloneResourceMutationActor(actor resources.MutationActor) resources.MutationActor {
	return resources.MutationActor{
		Kind:          actor.Kind,
		ID:            actor.ID,
		SessionNonce:  actor.SessionNonce,
		Source:        actor.Source,
		MaxScope:      actor.MaxScope,
		GrantedKinds:  append([]resources.ResourceKind(nil), actor.GrantedKinds...),
		GrantedScopes: append([]resources.ResourceScopeKind(nil), actor.GrantedScopes...),
	}
}

func withHostAPIInstanceKey(ctx context.Context, key InstanceKey) context.Context {
	if ctx == nil {
		return nil
	}
	return context.WithValue(ctx, hostAPIInstanceKeyContextKey, key.Normalize())
}

func hostAPIInstanceKeyFromContext(ctx context.Context) (InstanceKey, bool) {
	if ctx == nil {
		return InstanceKey{}, false
	}
	key, ok := ctx.Value(hostAPIInstanceKeyContextKey).(InstanceKey)
	if !ok {
		return InstanceKey{}, false
	}
	return key.Normalize(), true
}
