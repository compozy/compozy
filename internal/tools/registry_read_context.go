package tools

import (
	"context"
	"strings"
	"sync"
)

func (r *RuntimeRegistry) evaluatorForIndex(
	ctx context.Context,
	scope Scope,
	index *registryIndex,
) (PolicyEvaluator, error) {
	if index == nil {
		return r.evaluatorFor(ctx, scope, nil)
	}
	return r.evaluatorForVersioned(ctx, scope, index.version, index.ids())
}

func (r *RuntimeRegistry) evaluatorFor(ctx context.Context, scope Scope, ids []ToolID) (PolicyEvaluator, error) {
	return r.evaluatorForVersioned(ctx, scope, 0, ids)
}

func (r *RuntimeRegistry) evaluatorForVersioned(
	ctx context.Context,
	scope Scope,
	indexVersion uint64,
	ids []ToolID,
) (PolicyEvaluator, error) {
	if r.usePolicyInput {
		inputs, err := r.policyInputsReadOnly(ctx, scope)
		if err != nil {
			return nil, err
		}
		canCache := indexVersion != 0 && inputs.CheckIn == nil
		var cacheKey evaluatorCacheKey
		if canCache {
			cacheKey = evaluatorCacheKey{indexVersion: indexVersion, policyKey: hashPolicyInputs(inputs)}
			if cached, ok := r.evaluatorCache.lookup(cacheKey); ok {
				if len(cached.dropped) > 0 {
					WarnRetiredToolReferences(retiredPolicyOwner(scope), cached.dropped)
				}
				return cached.evaluator, nil
			}
		}
		filtered, dropped := dropRetiredPolicyInputs(inputs, r.toolsets, ids)
		if len(dropped) > 0 {
			WarnRetiredToolReferences(retiredPolicyOwner(scope), dropped)
		}
		evaluator, err := newEffectivePolicyEvaluatorFiltered(filtered, r.toolsets, ids)
		if err != nil {
			return nil, err
		}
		if canCache {
			r.evaluatorCache.store(cacheKey, evaluatorCacheEntry{
				evaluator: evaluator,
				dropped:   dropped,
			})
		}
		return evaluator, nil
	}
	if r.evaluator != nil {
		return r.evaluator, nil
	}
	return newEffectivePolicyEvaluatorFiltered(DefaultPolicyInputs(), ToolsetCatalog{}, ids)
}

func retiredPolicyOwner(scope Scope) string {
	switch {
	case strings.TrimSpace(scope.SessionID) != "":
		return "session:" + strings.TrimSpace(scope.SessionID)
	case strings.TrimSpace(scope.AgentName) != "":
		return "agent:" + strings.TrimSpace(scope.AgentName)
	case strings.TrimSpace(scope.WorkspaceID) != "":
		return "workspace:" + strings.TrimSpace(scope.WorkspaceID)
	default:
		return "policy:global"
	}
}

func (r *RuntimeRegistry) policyInputsFor(ctx context.Context, scope Scope) (PolicyInputs, error) {
	inputs, err := r.policyInputsReadOnly(ctx, scope)
	return clonePolicyInputs(inputs), err
}

func (r *RuntimeRegistry) policyInputsReadOnly(ctx context.Context, scope Scope) (PolicyInputs, error) {
	if cache, ok := ctx.Value(policyResolutionKey{}).(*policyResolutionCache); ok {
		key := policyResolutionScope{registry: r, scope: scope}
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if value, ok := cache.values[key]; ok {
			return value.inputs, value.err
		}
		inputs, err := r.resolvePolicyInputs(ctx, scope)
		cache.values[key] = policyResolution{inputs, err}
		return inputs, err
	}
	return r.resolvePolicyInputs(ctx, scope)
}

func (r *RuntimeRegistry) resolvePolicyInputs(ctx context.Context, scope Scope) (PolicyInputs, error) {
	resolver := r.policyResolver
	if resolver == nil {
		return r.policyInputs, nil
	}
	if static, ok := resolver.(*staticPolicyInputResolver); ok {
		if static == nil {
			return DefaultPolicyInputs(), nil
		}
		return static.inputs, nil
	}
	return resolver.Resolve(ctx, scope)
}

type policyResolutionKey struct{}
type policyResolution struct {
	inputs PolicyInputs
	err    error
}
type policyResolutionCache struct {
	externalMu     sync.Mutex
	externalStamps map[projectionListingKey]string
	mu             sync.Mutex
	values         map[policyResolutionScope]policyResolution
	indexMu        sync.Mutex
	indexes        map[policyResolutionScope]*registryIndex
	availabilityMu sync.Mutex
	availabilities map[policyResolutionScope]map[ToolID]Availability
	visibilityMu   sync.Mutex
	visibilities   map[policyResolutionScope]string
}

// ReadContext shares policy and indexes only for one logical read; mutations require a new context.
func (r *RuntimeRegistry) ReadContext(ctx context.Context) context.Context {
	return r.readContext(ctx, false)
}

// FreshReadContext starts a new read without inheriting any policy, index, or listing memo.
func (r *RuntimeRegistry) FreshReadContext(ctx context.Context) context.Context {
	return r.readContext(WithProjectionListings(ctx, NewProjectionListings()), true)
}

func (r *RuntimeRegistry) readContext(ctx context.Context, fresh bool) context.Context {
	if fresh || ctx.Value(policyResolutionKey{}) == nil {
		ctx = context.WithValue(ctx, policyResolutionKey{}, &policyResolutionCache{
			values: make(map[policyResolutionScope]policyResolution),
		})
	}
	if resolver, ok := r.policyResolver.(interface {
		PolicyReadContext(context.Context, bool) context.Context
	}); ok {
		ctx = resolver.PolicyReadContext(ctx, fresh)
	}
	return ctx
}

type policyResolutionScope struct {
	registry *RuntimeRegistry
	scope    Scope
}
