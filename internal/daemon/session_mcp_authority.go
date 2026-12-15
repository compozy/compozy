package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspace"
)

var _ session.MCPAuthorityResolver = (*nativeToolPolicyResolver)(nil)

const scopeToolsCacheCapacity = 64

type scopeToolsCacheKey struct {
	snapshotID uint64
	hash       [sha256.Size]byte
}

type scopeToolsCacheEntry struct {
	normalizedTools  []string
	validatedToolIDs []toolspkg.ToolID
	toolsValid       bool
}

var (
	scopeToolsCacheMu sync.RWMutex
	scopeToolsCache   = make(map[scopeToolsCacheKey]*scopeToolsCacheEntry, scopeToolsCacheCapacity)
)

func lookupScopeToolsCache(key scopeToolsCacheKey) *scopeToolsCacheEntry {
	scopeToolsCacheMu.RLock()
	entry := scopeToolsCache[key]
	scopeToolsCacheMu.RUnlock()
	return entry
}

func storeScopeToolsCache(key scopeToolsCacheKey, entry *scopeToolsCacheEntry) {
	scopeToolsCacheMu.Lock()
	defer scopeToolsCacheMu.Unlock()
	if len(scopeToolsCache) >= scopeToolsCacheCapacity {
		clear(scopeToolsCache)
	}
	scopeToolsCache[key] = entry
}

func cloneSessionPermissionPolicy(policy store.SessionPermissionPolicy) store.SessionPermissionPolicy {
	var ceiling *[]string
	if policy.AncestorMCPCeiling != nil {
		cloned := slices.Clone(*policy.AncestorMCPCeiling)
		ceiling = &cloned
	}
	return store.SessionPermissionPolicy{
		MCPServersMode:         policy.MCPServersMode,
		ToolsMode:              policy.ToolsMode,
		AncestorMCPCeiling:     ceiling,
		Tools:                  slices.Clone(policy.Tools),
		Skills:                 slices.Clone(policy.Skills),
		MCPServers:             slices.Clone(policy.MCPServers),
		WorkspacePaths:         slices.Clone(policy.WorkspacePaths),
		MaterializedTools:      policy.MaterializedTools,
		MaterializedMCPServers: policy.MaterializedMCPServers,
	}
}

func (r *nativeToolPolicyResolver) EffectiveMCPAuthority(
	ctx context.Context,
	id string,
) (store.SessionPermissionPolicy, error) {
	ctx = r.PolicyReadContext(ctx, false)
	read, ok := ctx.Value(toolPolicyReadKey{}).(*toolPolicyRead)
	if !ok {
		return r.resolveEffectiveMCPAuthority(ctx, id)
	}
	key := toolPolicyAuthorityKey{resolver: r, id: id, read: mcpAuthorityRead(ctx)}
	if info := session.MCPAuthoritySession(ctx, id); info != nil {
		// Synthetic spawn/start/adoption rows may share an ID but carry different ceilings.
		row, err := json.Marshal(struct {
			Profile, Workspace, Agent string
			Type                      session.Type
			Lineage                   *store.SessionLineage
		}{info.ProfileID, info.WorkspaceID, info.AgentName, info.Type, info.Lineage})
		if err != nil {
			return store.SessionPermissionPolicy{}, err
		}
		key.row = string(row)
	}
	read.authorityMu.Lock()
	defer read.authorityMu.Unlock()
	if cached, ok := read.authorities[key]; ok {
		return cloneSessionPermissionPolicy(cached.policy), cached.err
	}
	policy, err := r.resolveEffectiveMCPAuthority(ctx, id)
	if read.authorities == nil {
		read.authorities = make(map[toolPolicyAuthorityKey]toolPolicyAuthority)
	}
	read.authorities[key] = toolPolicyAuthority{policy, err}
	return cloneSessionPermissionPolicy(policy), err
}

func (r *nativeToolPolicyResolver) resolveEffectiveMCPAuthority(
	ctx context.Context, id string,
) (store.SessionPermissionPolicy, error) {
	plan, err := r.planMCPAuthority(ctx, id)
	if err != nil {
		return store.SessionPermissionPolicy{}, err
	}
	return r.materializeMCPAuthority(ctx, &plan)
}

type mcpAuthorityPlan struct {
	scope  toolspkg.Scope
	inputs toolspkg.PolicyInputs
	policy store.SessionPermissionPolicy
	root   bool
}

func (r *nativeToolPolicyResolver) planMCPAuthority(ctx context.Context, id string) (mcpAuthorityPlan, error) {
	info := session.MCPAuthoritySession(ctx, id)
	if info == nil {
		var err error
		info, err = r.sessionInfo(ctx, id)
		if err != nil {
			return mcpAuthorityPlan{}, err
		}
	}
	if info == nil {
		return mcpAuthorityPlan{}, fmt.Errorf("%w: %s", session.ErrSessionNotFound, id)
	}
	scope := toolspkg.Scope{
		SessionID:   id,
		ProfileID:   info.ProfileID,
		WorkspaceID: info.WorkspaceID,
		AgentName:   info.AgentName,
	}
	base, err := r.resolveMCPAuthorityScope(ctx, scope)
	if err != nil {
		return mcpAuthorityPlan{}, err
	}
	inputs := base.inputs
	if scope.AgentName != "" && !mcpAuthorityRead(ctx) {
		if err := r.applyAgentToolPolicy(ctx, &inputs, scope.AgentName, base.workspace, base.cfg); err != nil {
			// Existing delegated sessions retain their stored ceiling if the agent was removed.
			if info.Lineage == nil || !errors.Is(err, workspace.ErrAgentNotAvailable) {
				return mcpAuthorityPlan{}, err
			}
		}
	}
	lineage := store.NormalizeSessionLineage(id, info.Lineage)
	policy := store.DecodeIntent(lineage.PermissionPolicy, lineage.Kind, string(info.Type))
	policy.MCPServers = store.BoundMCPServers(policy, base.names)
	root := lineage.Kind != store.LineageKindSpawn &&
		info.Type != session.SessionTypeSpawned && info.Type != session.SessionTypeCoordinator
	return mcpAuthorityPlan{scope: scope, inputs: inputs, policy: policy, root: root}, nil
}

func (r *nativeToolPolicyResolver) materializeMCPAuthority(
	ctx context.Context, plan *mcpAuthorityPlan,
) (store.SessionPermissionPolicy, error) {
	policy, _, err := r.materializeMCPAuthorityWithTools(ctx, plan)
	return policy, err
}

func (r *nativeToolPolicyResolver) materializeMCPAuthorityWithTools(
	ctx context.Context, plan *mcpAuthorityPlan,
) (store.SessionPermissionPolicy, *scopeToolsCacheEntry, error) {
	policy := plan.policy
	if r.scopeTools == nil || mcpAuthorityRead(ctx) {
		return store.NormalizeSessionPermissionPolicy(policy), nil, nil
	}
	tools, cached, err := r.effectiveScopeToolsCached(ctx, plan.scope, plan.inputs, policy, plan.root)
	if err != nil {
		return store.SessionPermissionPolicy{}, nil, err
	}
	if cached != nil {
		// Tools are already normalized (trimmed, sorted, deduplicated) in cached.normalizedTools;
		// normalize only the small remaining policy fields without re-sorting 1,500+ tools.
		policy.Tools = nil
		normalized := store.NormalizeSessionPermissionPolicy(policy)
		normalized.Tools = slices.Clone(cached.normalizedTools)
		return normalized, cached, nil
	}
	policy.Tools = tools
	return store.NormalizeSessionPermissionPolicy(policy), nil, nil
}

func admittedMCPNames(
	inputs toolspkg.PolicyInputs,
	servers []compozyconfig.MCPServer,
) []string {
	names := make([]string, 0, len(servers)+len(inputs.AllowSources))
	if inputs.ExternalDefault == toolspkg.ExternalDefaultEnabled {
		for _, server := range servers {
			names = append(names, server.Name)
		}
	}
	for _, grant := range inputs.AllowSources {
		if grant.Kind != toolspkg.SourceMCP {
			continue
		}
		name := inputs.MCPResourceNames[grant.ResourceID]
		if grant.ResourceID == "" {
			name = grant.Owner
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

func (r *nativeToolPolicyResolver) effectiveScopeToolsCached(
	ctx context.Context,
	scope toolspkg.Scope,
	inputs toolspkg.PolicyInputs,
	policy store.SessionPermissionPolicy,
	root bool,
) ([]string, *scopeToolsCacheEntry, error) {
	scope.SessionID, scope.AgentName = "", ""
	// Supply the already resolved scope policy to avoid reentering the registry policy cache.
	views, err := r.scopeTools(ctx, scope, inputs)
	if err != nil {
		return nil, nil, err
	}
	snapshotID, cacheable := toolspkg.PolicyProjectionSnapshotID(views)
	var cacheKey scopeToolsCacheKey
	if cacheable {
		cacheKey = scopeToolsCacheKey{
			snapshotID: snapshotID,
			hash:       hashScopeToolsKey(root, policy, inputs.MCPResourceNames),
		}
		if cached := lookupScopeToolsCache(cacheKey); cached != nil {
			return nil, cached, nil
		}
	}
	ids := computeEffectiveScopeTools(views, inputs.MCPResourceNames, policy, root)
	if !cacheable {
		return ids, nil, nil
	}
	normalized := store.NormalizeSessionPermissionPolicy(store.SessionPermissionPolicy{Tools: ids}).Tools
	entry := buildScopeToolsCacheEntry(normalized)
	storeScopeToolsCache(cacheKey, entry)
	return nil, entry, nil
}

func buildScopeToolsCacheEntry(normalizedTools []string) *scopeToolsCacheEntry {
	ids := make([]toolspkg.ToolID, 0, len(normalizedTools))
	valid := true
	for _, raw := range normalizedTools {
		id := toolspkg.ToolID(raw)
		if err := id.Validate(); err != nil {
			valid = false
			break
		}
		ids = append(ids, id)
	}
	if !valid {
		ids = nil
	}
	return &scopeToolsCacheEntry{
		normalizedTools:  normalizedTools,
		validatedToolIDs: ids,
		toolsValid:       valid,
	}
}

func computeEffectiveScopeTools(
	views []toolspkg.ToolView,
	names map[string]string,
	policy store.SessionPermissionPolicy,
	root bool,
) []string {
	var allowedServers map[string]struct{}
	if len(policy.MCPServers) > 0 {
		allowedServers = make(map[string]struct{}, len(policy.MCPServers))
		for _, server := range policy.MCPServers {
			allowedServers[server] = struct{}{}
		}
	}
	if policy.ToolsMode == store.PermissionList {
		return listedMCPAuthorityTools(policy, views, names, allowedServers)
	}
	var ids []string
	if root {
		ids = make([]string, 0, len(views))
	} else {
		var denied map[string]struct{}
		for i := range views {
			view := &views[i]
			if view.Decision.AgentPolicyResult == hookPermissionDecisionDenied ||
				view.Decision.RegistryPolicyResult == hookPermissionDecisionDenied {
				if denied == nil {
					denied = make(map[string]struct{})
				}
				denied[view.Descriptor.ID.String()] = struct{}{}
			}
		}
		ids = make([]string, 0, len(policy.Tools)+len(views))
		for _, id := range policy.Tools {
			if !strings.HasPrefix(id, "compozy__") {
				continue
			}
			if _, isDenied := denied[id]; isDenied {
				continue
			}
			ids = append(ids, id)
		}
	}
	for i := range views {
		view := &views[i]
		if view.Decision.AgentPolicyResult == hookPermissionDecisionDenied ||
			view.Decision.RegistryPolicyResult == hookPermissionDecisionDenied {
			continue
		}
		source := view.Descriptor.Source
		switch source.Kind {
		case toolspkg.SourceBuiltin:
			if root && strings.HasPrefix(view.Descriptor.ID.String(), "compozy__") {
				ids = append(ids, view.Descriptor.ID.String())
			}
		case toolspkg.SourceExtension:
			if sourcePolicyAdmitted(view.Decision.SourcePolicyResult) {
				ids = append(ids, view.Descriptor.ID.String())
			}
		case toolspkg.SourceMCP:
			if allowedServers != nil {
				if _, ok := allowedServers[mcpAuthoritySourceName(source, names)]; ok {
					ids = append(ids, view.Descriptor.ID.String())
				}
			}
		}
	}
	return ids
}

func hashScopeToolsKey(
	root bool,
	policy store.SessionPermissionPolicy,
	names map[string]string,
) [sha256.Size]byte {
	hasher := sha256.New()
	var buf [256]byte
	writeInt := func(n int) {
		binary.LittleEndian.PutUint64(buf[:8], uint64(n))
		_, _ = hasher.Write(buf[:8])
	}
	writeStr := func(s string) {
		writeInt(len(s))
		for len(s) > 0 {
			n := copy(buf[:], s)
			_, _ = hasher.Write(buf[:n])
			s = s[n:]
		}
	}
	if root {
		buf[0] = 1
	} else {
		buf[0] = 0
	}
	_, _ = hasher.Write(buf[:1])
	writeStr(string(policy.ToolsMode))
	writeInt(len(policy.MCPServers))
	for _, s := range policy.MCPServers {
		writeStr(s)
	}
	if policy.ToolsMode == store.PermissionList || !root {
		writeInt(len(policy.Tools))
		for _, t := range policy.Tools {
			writeStr(t)
		}
	} else {
		writeInt(0)
	}
	if len(names) == 0 {
		writeInt(0)
	} else {
		keys := make([]string, 0, len(names))
		for k := range names {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		writeInt(len(keys))
		for _, k := range keys {
			writeStr(k)
			writeStr(names[k])
		}
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum
}

func mcpAuthoritySourceName(source toolspkg.SourceRef, names map[string]string) string {
	if source.ResourceID != "" {
		return names[source.ResourceID]
	}
	if source.RawServerName != "" {
		return source.RawServerName
	}
	return source.Owner
}

func sourcePolicyAdmitted(result string) bool {
	return result == "allowed" || result == "trusted" || result == "approval_required"
}

func bindSessionMCPAuthority(state *bootState, resolver *nativeToolPolicyResolver, registry *toolspkg.RuntimeRegistry) {
	resolver.scopeTools = registry.PolicyProjection
	if provider, ok := state.mcpToolProvider.(*toolspkg.MCPProvider); ok {
		provider.SetHostedCatalogAuthority(resolver.hostedCatalogSources)
		provider.SetHostedCatalogContext(func(ctx context.Context) context.Context {
			return resolver.MCPAuthorityReadContext(resolver.PolicyReadContext(ctx, false))
		})
	}
	bindSessionMCPReader(state, resolver, registry)
	if manager, ok := state.sessions.(interface {
		SetMCPAuthorityResolver(session.MCPAuthorityResolver)
	}); ok {
		manager.SetMCPAuthorityResolver(resolver)
	}
}

func (r *nativeToolPolicyResolver) hostedCatalogSources(
	ctx context.Context, scope toolspkg.Scope, sources []toolspkg.SourceRef,
) ([]toolspkg.SourceRef, error) {
	plan, err := r.planMCPAuthority(r.MCPAuthorityReadContext(ctx), scope.SessionID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(sources, func(source toolspkg.SourceRef) bool {
		return !slices.Contains(plan.policy.MCPServers, mcpAuthoritySourceName(source, plan.inputs.MCPResourceNames))
	}), nil
}

func listedMCPAuthorityTools(
	policy store.SessionPermissionPolicy,
	views []toolspkg.ToolView,
	names map[string]string,
	allowedServers map[string]struct{},
) []string {
	if len(policy.Tools) == 0 {
		return nil
	}
	hasMCP := false
	for _, id := range policy.Tools {
		if strings.HasPrefix(id, "mcp__") {
			hasMCP = true
			break
		}
	}
	var denied map[string]struct{}
	var allowedMCP map[string]struct{}
	for i := range views {
		view := &views[i]
		if view.Decision.AgentPolicyResult == hookPermissionDecisionDenied ||
			view.Decision.RegistryPolicyResult == hookPermissionDecisionDenied {
			if denied == nil {
				denied = make(map[string]struct{})
			}
			denied[view.Descriptor.ID.String()] = struct{}{}
			continue
		}
		if hasMCP && allowedServers != nil && view.Descriptor.Source.Kind == toolspkg.SourceMCP {
			if _, ok := allowedServers[mcpAuthoritySourceName(view.Descriptor.Source, names)]; ok {
				if allowedMCP == nil {
					allowedMCP = make(map[string]struct{})
				}
				allowedMCP[view.Descriptor.ID.String()] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(policy.Tools))
	for _, id := range policy.Tools {
		if _, isDenied := denied[id]; isDenied {
			continue
		}
		if strings.HasPrefix(id, "mcp__") {
			if _, ok := allowedMCP[id]; !ok {
				continue
			}
		}
		result = append(result, id)
	}
	return result
}
