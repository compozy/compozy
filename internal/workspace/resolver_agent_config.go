package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
)

type cachedAgentConfig struct {
	resolved       ResolvedAgentConfig
	snapshots      map[string]filesnap.Snapshot
	lastAccessUnix atomic.Int64
	validatedAt    time.Time
}

func (c *cachedAgentConfig) lastAccess() time.Time {
	return time.Unix(0, c.lastAccessUnix.Load()).UTC()
}

func (c *cachedAgentConfig) setLastAccess(t time.Time) {
	c.lastAccessUnix.Store(t.UnixNano())
}

type workspaceAgentState struct {
	agents      []compozyconfig.AgentDef
	diagnostics []AgentDiagnostic
}

// ResolveAgentConfig resolves current configuration and agents without discovering skills.
func (r *Resolver) ResolveAgentConfig(ctx context.Context, ref, profileName string) (ResolvedAgentConfig, error) {
	return r.resolveAgentConfigRef(ctx, ref, profileName, false)
}

// ResolveCurrentAgentConfig is ResolveAgentConfig with the configuration freshness of ResolveForProfile:
// each read compares the configuration files, and the snapshot TTL bounds only agent discovery.
func (r *Resolver) ResolveCurrentAgentConfig(
	ctx context.Context, ref, profileName string,
) (ResolvedAgentConfig, error) {
	return r.resolveAgentConfigRef(ctx, ref, profileName, true)
}

func (r *Resolver) resolveAgentConfigRef(
	ctx context.Context, ref, profileName string, compareConfig bool,
) (ResolvedAgentConfig, error) {
	profileName = strings.TrimSpace(profileName)
	profileID := ""
	if profileName != "" {
		var err error
		profileName, profileID, err = r.resolveProfileIdentity(ctx, profileName)
		if err != nil {
			return ResolvedAgentConfig{}, err
		}
	}
	if ParseRef(ref).Kind == RefUser {
		return r.resolveAgentConfig(ctx, Workspace{}, "", profileName, profileID, compareConfig)
	}
	ws, identity, err := r.resolveRegistration(ctx, ref)
	if err != nil {
		return ResolvedAgentConfig{}, err
	}
	return r.resolveAgentConfig(ctx, ws, identity.WorkspaceID, profileName, profileID, compareConfig)
}

func (r *Resolver) resolveAgentConfig(
	ctx context.Context,
	ws Workspace,
	workspaceID, profileName, profileID string,
	compareConfig bool,
) (ResolvedAgentConfig, error) {
	if err := checkContext(ctx); err != nil {
		return ResolvedAgentConfig{}, err
	}
	cacheKey := workspaceProfileCacheKey(ws.ID, profileName)
	var compared *cachedAgentConfig
	if compareConfig {
		compared = r.unchangedAgentConfig(cacheKey, ws, profileName)
	}
	now := r.now()
	r.mu.RLock()
	cached := r.agentConfigCache[cacheKey]
	generation := r.agentConfigGeneration
	if (!compareConfig || cached == compared) && r.agentConfigFreshLocked(cached, ws, now) &&
		cached.resolved.ProfileID == profileID {
		cached.setLastAccess(now)
		if observed := r.agentConfigObserved[cacheKey]; observed != nil {
			observed.setLastAccess(now)
		}
		resolved := cloneResolvedAgentConfig(&cached.resolved)
		r.mu.RUnlock()
		resolved.Workspace = cloneWorkspace(ws)
		resolved.WorkspaceID, resolved.ProfileID = workspaceID, profileID
		return resolved, nil
	}
	r.mu.RUnlock()
	scan, err := r.scanAgentConfig(ctx, ws, profileName)
	if err != nil {
		return ResolvedAgentConfig{}, err
	}
	r.mu.Lock()
	r.evictExpiredLocked(now)
	cached = r.agentConfigCache[cacheKey]
	if cached != nil && cached.resolved.ProfileID == profileID &&
		sameWorkspaceRuntimeInputs(cached.resolved.Workspace, ws) &&
		generation == r.agentConfigGeneration &&
		filesnap.Equal(cached.snapshots, scan.snapshots) {
		cached.setLastAccess(now)
		r.touchAgentConfigObservationLocked(cacheKey, nil, now)
		cached.validatedAt = now
		resolved := cloneResolvedAgentConfig(&cached.resolved)
		r.mu.Unlock()
		resolved.Workspace = cloneWorkspace(ws)
		resolved.WorkspaceID, resolved.ProfileID = workspaceID, profileID
		return resolved, nil
	}
	r.mu.Unlock()
	resolved, err := r.buildResolvedAgentConfig(ctx, ws, scan.agents, profileName)
	if err != nil {
		return ResolvedAgentConfig{}, err
	}
	resolved.WorkspaceID, resolved.ProfileID = workspaceID, profileID
	if err := r.applyAgentConfigConsent(ctx, &resolved); err != nil {
		return ResolvedAgentConfig{}, err
	}
	r.mu.Lock()
	r.evictExpiredLocked(now)
	if generation == r.agentConfigGeneration {
		entry := &cachedAgentConfig{
			resolved:    cloneResolvedAgentConfig(&resolved),
			snapshots:   cloneSnapshots(scan.snapshots),
			validatedAt: now,
		}
		entry.setLastAccess(now)
		r.agentConfigCache[cacheKey] = entry
		r.touchAgentConfigObservationLocked(cacheKey, scan.snapshots, now)
	}
	r.mu.Unlock()
	return resolved, nil
}

func (r *Resolver) applyAgentConfigConsent(ctx context.Context, resolved *ResolvedAgentConfig) error {
	if r.projectConsent == nil || resolved.ID == "" {
		return nil
	}
	snapshot := ResolvedWorkspace{
		Workspace:   resolved.Workspace,
		WorkspaceID: resolved.WorkspaceID,
		ProfileName: resolved.ProfileName,
		ProfileID:   resolved.ProfileID,
		Config:      resolved.Config,
		Agents:      resolved.Agents,
	}
	if err := r.projectConsent(ctx, &snapshot, false); err != nil {
		return err
	}
	resolved.Config = snapshot.Config
	resolved.Agents = snapshot.Agents
	return nil
}

// agentConfigFreshLocked applies the snapshot and idle bounds while the resolver mutex is held.
func (r *Resolver) agentConfigFreshLocked(cached *cachedAgentConfig, ws Workspace, now time.Time) bool {
	return cached != nil && sameWorkspaceRuntimeInputs(cached.resolved.Workspace, ws) &&
		r.snapshotTTL > 0 && !now.Before(cached.validatedAt) && now.Sub(cached.validatedAt) < r.snapshotTTL &&
		now.Sub(cached.lastAccess()) < r.cacheTTL
}

// unchangedAgentConfig returns the cached entry whose configuration files still match.
// It reads files outside the resolver mutex, so the caller must check that the entry is still cached.
func (r *Resolver) unchangedAgentConfig(cacheKey string, ws Workspace, profileName string) *cachedAgentConfig {
	r.mu.RLock()
	cached := r.agentConfigCache[cacheKey]
	r.mu.RUnlock()
	// Snapshot maps are replaced and never changed in place.
	if cached == nil || !r.snapshotConfigUnchanged(ws, profileName, cached.snapshots) {
		return nil
	}
	return cached
}

// buildResolvedAgentConfig applies the full resolver's configuration and agent validation without skills.
func (r *Resolver) buildResolvedAgentConfig(
	ctx context.Context,
	ws Workspace,
	agents []agentCandidate,
	profileName string,
) (ResolvedAgentConfig, error) {
	cfg, err := r.loadWorkspaceConfig(ws.RootDir, profileName)
	if err != nil {
		return ResolvedAgentConfig{}, fmt.Errorf("workspace: load config for %q: %w", ws.RootDir, err)
	}
	state, err := buildWorkspaceAgentState(ctx, ws, &cfg, agents)
	if err != nil {
		return ResolvedAgentConfig{}, err
	}
	return ResolvedAgentConfig{
		Workspace: cloneWorkspace(ws), ProfileName: profileName,
		Config: compozyconfig.CloneConfig(&cfg), Agents: cloneAgentDefs(state.agents),
	}, nil
}

// scanAgentConfig captures configuration and agent dependencies without traversing skill roots.
func (r *Resolver) scanAgentConfig(ctx context.Context, ws Workspace, profileName string) (workspaceScan, error) {
	if err := checkContext(ctx); err != nil {
		return workspaceScan{}, err
	}
	scan := workspaceScan{snapshots: make(map[string]filesnap.Snapshot)}
	declarations, err := r.scanWorkspaceDependencies(ws, profileName, scan.snapshots)
	if err != nil {
		return workspaceScan{}, err
	}
	scan.profileDeclarations = declarations
	for _, root := range compozyconfig.WorkspaceDiscoveryRoots(ws.RootDir, ws.AdditionalDirs, r.homePaths, profileName) {
		if err := checkContext(ctx); err != nil {
			return workspaceScan{}, err
		}
		if err := scanAgentSource(root, scan.snapshots, &scan.agents); err != nil {
			return workspaceScan{}, err
		}
		// Remember missing roots too, so creation is observable without re-discovery.
		if err := addDependencySnapshot(root.AgentsDir(), scan.snapshots); err != nil {
			return workspaceScan{}, err
		}
	}
	for _, agent := range scan.agents {
		if err := addDependencySnapshot(
			filepath.Join(filepath.Dir(agent.path), compozyconfig.MCPJSONName),
			scan.snapshots,
		); err != nil {
			return workspaceScan{}, err
		}
	}
	return scan, nil
}

// buildWorkspaceAgentState applies the workspace default and validates discovered agent definitions.
func buildWorkspaceAgentState(
	ctx context.Context,
	ws Workspace,
	cfg *compozyconfig.Config,
	candidates []agentCandidate,
) (workspaceAgentState, error) {
	applyDefaultAgentOverride(cfg, ws.DefaultAgent)
	agents, diagnostics, err := loadAgents(ctx, candidates)
	if err != nil {
		return workspaceAgentState{}, err
	}
	for i := range agents {
		cfg.RestrictProjectAgent(&agents[i])
	}
	return workspaceAgentState{agents: agents, diagnostics: diagnostics}, nil
}

// resolveProfileIdentity validates the profile name and rechecks its current availability and durable identity.
func (r *Resolver) resolveProfileIdentity(ctx context.Context, name string) (string, string, error) {
	profileName := strings.TrimSpace(name)
	if err := compozyconfig.ValidateResourceProfileName(profileName); err != nil {
		return "", "", fmt.Errorf("workspace: resolve profile resources: %w", err)
	}
	if r.profileAvailability == nil {
		return profileName, "", nil
	}
	profileID, err := r.profileAvailability.AvailableProfileID(ctx, profileName)
	if err != nil {
		return "", "", fmt.Errorf("workspace: resolve profile resources: %w", err)
	}
	return profileName, profileID, nil
}

// cloneResolvedAgentConfig isolates mutable workspace, configuration, and agent data from cached snapshots.
func cloneResolvedAgentConfig(src *ResolvedAgentConfig) ResolvedAgentConfig {
	return ResolvedAgentConfig{
		Workspace: cloneWorkspace(src.Workspace), WorkspaceID: src.WorkspaceID,
		ProfileID: src.ProfileID, ProfileName: src.ProfileName,
		Config: compozyconfig.CloneConfig(&src.Config), Agents: cloneAgentDefs(src.Agents),
	}
}

// sameWorkspaceRuntimeInputs compares only workspace fields that affect resolved runtime behavior.
func sameWorkspaceRuntimeInputs(left, right Workspace) bool {
	return strings.TrimSpace(left.DefaultAgent) == strings.TrimSpace(right.DefaultAgent) &&
		strings.TrimSpace(left.RootDir) == strings.TrimSpace(right.RootDir) &&
		slices.Equal(left.AdditionalDirs, right.AdditionalDirs)
}

// evictAgentConfigCacheLocked removes inactive narrow snapshots while the resolver mutex is held.
func (r *Resolver) evictAgentConfigCacheLocked(cutoff time.Time) {
	for key, cached := range r.agentConfigCache {
		if cached.lastAccess().Before(cutoff) {
			delete(r.agentConfigCache, key)
		}
	}
	for key, observed := range r.agentConfigObserved {
		_, watched := r.agentConfigWatched[key]
		if !watched && observed.lastAccess().Before(cutoff) {
			delete(r.agentConfigObserved, key)
		}
	}
}
