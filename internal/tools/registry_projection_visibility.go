package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// ProjectionScopeProvider declares every scope field used by provider listing and availability.
type ProjectionScopeProvider interface {
	ProjectionScope(Scope) Scope
}

// ProjectionVisibility identifies equivalent session views within one registry and refresh epoch.
func (r *RuntimeRegistry) ProjectionVisibility(ctx context.Context, scope Scope) (string, bool) {
	ctx = r.ReadContext(ctx)
	cache, ok := ctx.Value(policyResolutionKey{}).(*policyResolutionCache)
	if !ok {
		return "", false
	}
	key := policyResolutionScope{r, scope}
	cache.visibilityMu.Lock()
	class, found := cache.visibilities[key]
	cache.visibilityMu.Unlock()
	if found {
		return class, true
	}
	if scope.Operator || (!r.usePolicyInput && r.evaluator != nil) {
		return "", false
	}
	inputs, err := r.policyInputsReadOnly(ctx, scope)
	if err != nil {
		return "", false
	}
	if inputs.CheckIn != nil {
		return "", false
	}
	h := newStreamHasher()
	h.writeString(scope.ProfileID)
	h.writeString(scope.WorkspaceID)
	writePolicyInputsHash(&h, inputs)
	for _, provider := range r.providers {
		if native, ok := provider.(*NativeProvider); ok {
			for _, id := range native.ids {
				if resolve := native.tools[id].Availability; resolve != nil {
					avail := r.availabilityFor(ctx, scope, &registryEntry{
						descriptor: native.tools[id].Descriptor, provider: native,
					})
					h.writeByte(1)
					h.writeAvailability(avail)
				}
			}
			continue
		}
		providerScope, ok := provider.(ProjectionScopeProvider)
		if !ok {
			return "", false
		}
		h.writeByte(2)
		h.writeScope(providerScope.ProjectionScope(scope))
	}
	if ctx.Err() != nil {
		return "", false
	}
	digest := h.sum()
	class = hex.EncodeToString(digest[:])
	cache.visibilityMu.Lock()
	if cache.visibilities == nil {
		cache.visibilities = make(map[policyResolutionScope]string)
	}
	cache.visibilities[key] = class
	cache.visibilityMu.Unlock()
	return class, true
}

// PolicyProjectionFingerprint returns the structural inputs to policy, including private patterns.
func PolicyProjectionFingerprint(inputs PolicyInputs) ([sha256.Size]byte, error) {
	return hashPolicyInputs(inputs), nil
}

// ProjectionScope excludes execution identity because MCP catalogs are profile/workspace scoped.
func (p *MCPProvider) ProjectionScope(scope Scope) Scope {
	return Scope{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
}

var _ ProjectionScopeProvider = (*MCPProvider)(nil)
