package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
)

// RegisterOptions describes a workspace registration request.
type RegisterOptions struct {
	RootDir        string
	Name           string
	AdditionalDirs []string
	DefaultAgent   string
}

// UpdateOptions describes mutable workspace registration fields.
type UpdateOptions struct {
	Name           *string
	AdditionalDirs *[]string
	DefaultAgent   *string
}

// Resolver resolves persisted workspaces into runtime workspace snapshots.
type Resolver struct {
	store               Store
	homePaths           compozyconfig.HomePaths
	loadConfig          ConfigLoader
	loadProfileConfig   ProfileConfigLoader
	projectConsent      ProjectConsent
	profileAvailability ProfileAvailabilityChecker
	logger              *slog.Logger
	now                 func() time.Time
	cacheTTL            time.Duration
	unregisterTimeout   time.Duration
	snapshotTTL         time.Duration
	idGenerator         idGenerator
	changeHook          ChangeHook
	invalidationHook    func()
	operatorHomeDir     string

	registrationMu        sync.Mutex
	reconcileMu           sync.Mutex
	unregister            *unregisterCoordinator
	mu                    sync.RWMutex
	cache                 map[string]*cachedEntry
	snapshotsHeld         bool
	agentConfigCache      map[string]*cachedAgentConfig
	agentConfigObserved   map[string]*agentConfigObservation
	agentConfigWatched    map[string]struct{}
	agentConfigGeneration uint64
	skillsConfigCache     map[string]*cachedSkillsConfig
	skillSourceCache      map[string]*cachedSkillSources
	identityCache         map[string]cachedIdentityEntry
	rootCanonicalCache    map[string]cachedCanonicalRoot
	missingRoots          map[string]*missingRootEntry
	missingRootRefs       map[string]string
	missingRootWarned     map[string]struct{}
}

var _ RuntimeResolver = (*Resolver)(nil)
var _ ProfileRuntimeResolver = (*Resolver)(nil)

type cachedEntry struct {
	workspace   Workspace
	resolved    ResolvedWorkspace
	snapshots   map[string]filesnap.Snapshot
	lastAccess  time.Time
	validatedAt time.Time
}

const rollbackDeleteTimeout = 2 * time.Second

// NewResolver constructs a workspace resolver backed by the supplied store.
func NewResolver(store Store, opts ...Option) (*Resolver, error) {
	if store == nil {
		return nil, errors.New("workspace: store is required")
	}

	resolvedOpts, err := resolveOptions(opts)
	if err != nil {
		return nil, err
	}

	return &Resolver{
		store:               store,
		homePaths:           resolvedOpts.homePaths,
		loadConfig:          resolvedOpts.loadConfig,
		loadProfileConfig:   resolvedOpts.loadProfileConfig,
		projectConsent:      resolvedOpts.projectConsent,
		profileAvailability: resolvedOpts.profileAvailability,
		logger:              resolvedOpts.logger,
		now:                 resolvedOpts.now,
		cacheTTL:            resolvedOpts.cacheTTL,
		unregisterTimeout:   resolvedOpts.unregisterTimeout,
		snapshotTTL:         resolvedOpts.snapshotTTL,
		idGenerator:         resolvedOpts.idGenerator,
		changeHook:          resolvedOpts.changeHook,
		invalidationHook:    resolvedOpts.invalidationHook,
		operatorHomeDir:     resolvedOpts.operatorHomeDir,
		unregister:          newUnregisterCoordinator(),
		cache:               make(map[string]*cachedEntry),
		agentConfigCache:    make(map[string]*cachedAgentConfig),
		agentConfigObserved: make(map[string]*agentConfigObservation),
		skillsConfigCache:   make(map[string]*cachedSkillsConfig),
		skillSourceCache:    make(map[string]*cachedSkillSources),
		identityCache:       make(map[string]cachedIdentityEntry),
		rootCanonicalCache:  make(map[string]cachedCanonicalRoot),
		missingRoots:        make(map[string]*missingRootEntry),
		missingRootRefs:     make(map[string]string),
		missingRootWarned:   make(map[string]struct{}),
	}, nil
}

// Resolve loads and caches the effective runtime snapshot for a workspace.
func (r *Resolver) Resolve(ctx context.Context, idOrNameOrPath string) (resolved ResolvedWorkspace, err error) {
	return r.resolve(ctx, idOrNameOrPath, "", "")
}

// ResolveForProfile loads the workspace with personal and project profile roots.
func (r *Resolver) ResolveForProfile(
	ctx context.Context,
	idOrNameOrPath string,
	profileName string,
) (resolved ResolvedWorkspace, err error) {
	trimmedProfile, profileID, err := r.resolveProfileIdentity(ctx, profileName)
	if err != nil {
		return ResolvedWorkspace{}, err
	}
	return r.resolve(ctx, idOrNameOrPath, trimmedProfile, profileID)
}

// RevalidateForProfile checks all discovery inputs even during the snapshot TTL.
// Reviewers must see external edits to agents and skills on the next read.
func (r *Resolver) RevalidateForProfile(
	ctx context.Context,
	idOrNameOrPath, profileName string,
) (ResolvedWorkspace, error) {
	name, profileID, err := r.resolveProfileIdentity(ctx, profileName)
	if err != nil {
		return ResolvedWorkspace{}, err
	}
	return r.resolveSnapshot(ctx, idOrNameOrPath, name, profileID, true)
}

func (r *Resolver) resolve(
	ctx context.Context,
	idOrNameOrPath, profileName, profileID string,
) (ResolvedWorkspace, error) {
	return r.resolveSnapshot(ctx, idOrNameOrPath, profileName, profileID, false)
}

// resolveSnapshot revalidates identity and resource dependencies before returning an isolated workspace snapshot.
func (r *Resolver) resolveSnapshot(
	ctx context.Context,
	idOrNameOrPath string,
	profileName string,
	profileID string,
	revalidate bool,
) (resolved ResolvedWorkspace, err error) {
	start := r.now()
	cacheHit := false
	suppressedMissing := false
	workspaceID := ""
	defer func() {
		r.observeResolveWithSuppressed(start, &workspaceID, &cacheHit, suppressedMissing, &resolved, &err)
	}()

	ws, identity, suppressed, err := r.resolveRegistrationObserved(ctx, idOrNameOrPath)
	suppressedMissing = suppressed
	workspaceID = ws.ID
	if err != nil {
		return ResolvedWorkspace{}, err
	}
	workspaceID = identity.WorkspaceID

	cacheKey := workspaceProfileCacheKey(ws.ID, profileName)
	if !revalidate {
		if cached, ok := r.freshSnapshot(cacheKey, ws, identity.WorkspaceID, profileName, profileID); ok {
			cacheHit = true
			return cached, nil
		}
	}
	r.mu.RLock()
	generation := r.agentConfigGeneration
	r.mu.RUnlock()
	cfg, skillsCfg, hadCachedConfig, err := r.configForSkillScan(ws, profileName, cacheKey)
	if err != nil {
		return ResolvedWorkspace{}, err
	}
	scan, err := r.scanWorkspace(ctx, ws, profileName, &skillsCfg)
	if err != nil {
		return ResolvedWorkspace{}, err
	}

	now := r.now()
	if reused, ok := r.reuseValidatedCacheEntry(cacheKey, ws, identity.WorkspaceID, profileID, scan, now); ok {
		cacheHit = true
		return reused, nil
	}
	if hadCachedConfig {
		cfg, scan, err = r.refreshSkillScanConfig(ctx, ws, profileName, &skillsCfg, scan)
		if err != nil {
			return ResolvedWorkspace{}, err
		}
	}

	resolved, err = r.buildResolvedWorkspace(ctx, ws, scan, profileName, &cfg)
	if err != nil {
		return ResolvedWorkspace{}, err
	}
	resolved.WorkspaceID = identity.WorkspaceID
	resolved.ProfileID = strings.TrimSpace(profileID)
	if r.projectConsent != nil {
		if err := r.projectConsent(ctx, &resolved, true); err != nil {
			return ResolvedWorkspace{}, err
		}
	}
	r.storeResolvedCacheEntry(cacheKey, generation, ws, &resolved, scan, now)
	return resolved, nil
}

func (r *Resolver) observeResolve(
	start time.Time,
	workspaceID *string,
	cacheHit *bool,
	resolved *ResolvedWorkspace,
	err *error,
) {
	r.observeResolveWithSuppressed(start, workspaceID, cacheHit, false, resolved, err)
}

func (r *Resolver) observeResolveWithSuppressed(
	start time.Time,
	workspaceID *string,
	cacheHit *bool,
	suppressed bool,
	resolved *ResolvedWorkspace,
	err *error,
) {
	if *err == nil {
		r.logger.Debug("workspace.resolve",
			"workspace_id", *workspaceID,
			"cache_hit", *cacheHit,
			"agents_count", len(resolved.Agents),
			"skills_count", len(resolved.Skills),
			"duration_ms", durationMillis(r.now().Sub(start)),
		)
		return
	}

	level := slog.LevelWarn
	if errors.Is(*err, context.Canceled) || suppressed {
		level = slog.LevelDebug
	}
	r.logger.Log(context.Background(), level, "workspace.resolve.error",
		"workspace_id", *workspaceID,
		"error_type", errorType(*err),
		"duration_ms", durationMillis(r.now().Sub(start)),
		"error", *err,
	)
}

// ResolveOrRegister resolves an existing workspace by canonical path or auto-registers it.
func (r *Resolver) ResolveOrRegister(ctx context.Context, path string) (ResolvedWorkspace, error) {
	return r.resolveOrRegisterForProfile(ctx, path, "", "")
}

// ResolveOrRegisterForProfile resolves or registers a workspace path and loads
// its profile-bound resource layers without a second public resolution.
func (r *Resolver) ResolveOrRegisterForProfile(
	ctx context.Context,
	path string,
	profileName string,
) (ResolvedWorkspace, error) {
	trimmedProfile := strings.TrimSpace(profileName)
	if err := compozyconfig.ValidateResourceProfileName(trimmedProfile); err != nil {
		return ResolvedWorkspace{}, fmt.Errorf("workspace: resolve profile resources: %w", err)
	}
	profileID := ""
	if r.profileAvailability != nil {
		resolvedProfileID, err := r.profileAvailability.AvailableProfileID(ctx, trimmedProfile)
		if err != nil {
			return ResolvedWorkspace{}, fmt.Errorf("workspace: resolve profile resources: %w", err)
		}
		profileID = resolvedProfileID
	}
	return r.resolveOrRegisterForProfile(ctx, path, trimmedProfile, profileID)
}

func (r *Resolver) resolveOrRegisterForProfile(
	ctx context.Context,
	path string,
	profileName string,
	profileID string,
) (ResolvedWorkspace, error) {
	if err := checkContext(ctx); err != nil {
		return ResolvedWorkspace{}, err
	}

	canonicalRoot, err := canonicalRoot(path)
	if err != nil {
		return ResolvedWorkspace{}, err
	}
	if err := r.rejectOperatorHomeRegistration(canonicalRoot); err != nil {
		return ResolvedWorkspace{}, err
	}

	ws, created, err := r.resolveOrCreateRegistration(ctx, canonicalRoot)
	if err != nil {
		return ResolvedWorkspace{}, err
	}
	if !created {
		r.clearMissingRoot(ws.ID, true, ws.RootDir)
		return r.resolve(ctx, ws.ID, profileName, profileID)
	}

	resolved, err := r.resolve(ctx, ws.ID, profileName, profileID)
	if err != nil {
		deleteErr := r.rollbackDeleteWorkspace(ctx, ws.ID)
		if deleteErr != nil && !errors.Is(deleteErr, ErrWorkspaceNotFound) {
			return ResolvedWorkspace{}, errors.Join(
				err,
				fmt.Errorf("workspace: rollback auto-registered workspace %q: %w", ws.ID, deleteErr),
			)
		}
		return ResolvedWorkspace{}, err
	}
	if err := r.notifyChangeHook(ctx, "auto-register", ws.ID); err != nil {
		deleteErr := r.rollbackDeleteWorkspace(ctx, ws.ID)
		if deleteErr != nil && !errors.Is(deleteErr, ErrWorkspaceNotFound) {
			return ResolvedWorkspace{}, errors.Join(
				err,
				fmt.Errorf("workspace: rollback auto-registered workspace %q: %w", ws.ID, deleteErr),
			)
		}
		return ResolvedWorkspace{}, err
	}

	r.logger.Info("workspace.register",
		"workspace_id", resolved.ID,
		"root_dir", resolved.RootDir,
		"name", resolved.Name,
	)

	return resolved, nil
}

func (r *Resolver) resolveOrCreateRegistration(
	ctx context.Context,
	canonicalRoot string,
) (Workspace, bool, error) {
	r.registrationMu.Lock()
	defer r.registrationMu.Unlock()

	if err := checkContext(ctx); err != nil {
		return Workspace{}, false, err
	}
	ws, err := r.lookupWorkspaceByCanonicalPath(ctx, canonicalRoot)
	if err == nil {
		return ws, false, nil
	}
	if !errors.Is(err, ErrWorkspaceNotFound) {
		return Workspace{}, false, err
	}
	ws, err = r.createWorkspaceRegistration(ctx, RegisterOptions{RootDir: canonicalRoot})
	if err == nil {
		return ws, true, nil
	}
	if !errors.Is(err, ErrWorkspacePathTaken) {
		return Workspace{}, false, err
	}
	existing, lookupErr := r.store.GetWorkspaceByPath(ctx, canonicalRoot)
	if lookupErr != nil {
		return Workspace{}, false, fmt.Errorf(
			"workspace: reload concurrent workspace registration for %q: %w",
			canonicalRoot,
			lookupErr,
		)
	}
	return existing, false, nil
}

func (r *Resolver) rollbackDeleteWorkspace(ctx context.Context, workspaceID string) error {
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackDeleteTimeout)
	defer cancel()

	return r.store.DeleteWorkspace(rollbackCtx, workspaceID)
}

// Invalidate deletes one workspace snapshot from the in-memory cache.
func (r *Resolver) Invalidate(workspaceID string) {
	if r == nil {
		return
	}
	trimmedID := strings.TrimSpace(workspaceID)
	if trimmedID == "" {
		return
	}

	r.mu.Lock()
	r.agentConfigGeneration++
	for key := range r.cache {
		if key == trimmedID || strings.HasPrefix(key, trimmedID+"\x00") {
			delete(r.cache, key)
		}
	}
	for key := range r.agentConfigCache {
		if key == trimmedID || strings.HasPrefix(key, trimmedID+"\x00") {
			delete(r.agentConfigCache, key)
		}
	}
	r.deleteSkillsConfigLocked(trimmedID)
	r.deleteSkillSourcesLocked(trimmedID)
	r.evictMissingRootEntryLocked(trimmedID)
	r.mu.Unlock()
	if r.invalidationHook != nil {
		r.invalidationHook()
	}
}

// InvalidateAll clears every cached runtime snapshot after a global dependency changes.
// Skill discovery evidence stays, because each scan checks it against the filesystem before reuse.
func (r *Resolver) InvalidateAll() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.agentConfigGeneration++
	clear(r.cache)
	clear(r.agentConfigCache)
	clear(r.skillsConfigCache)
	clear(r.identityCache)
	clear(r.rootCanonicalCache)
	r.mu.Unlock()
	if r.invalidationHook != nil {
		r.invalidationHook()
	}
}

func (r *Resolver) notifyChangeHook(ctx context.Context, operation string, workspaceID string) error {
	if r == nil || r.changeHook == nil {
		return nil
	}
	if err := r.changeHook(ctx); err != nil {
		return fmt.Errorf("workspace: %s workspace %q change hook: %w", operation, workspaceID, err)
	}
	return nil
}

// buildResolvedWorkspace validates agent state and isolates the merged runtime resources.
func (r *Resolver) buildResolvedWorkspace(
	ctx context.Context,
	ws Workspace,
	scan workspaceScan,
	profileName string,
	cfg *compozyconfig.Config,
) (ResolvedWorkspace, error) {
	if err := checkContext(ctx); err != nil {
		return ResolvedWorkspace{}, err
	}
	if cfg == nil {
		return ResolvedWorkspace{}, errors.New("workspace: config is required")
	}

	state, err := buildWorkspaceAgentState(ctx, ws, cfg, scan.agents)
	if err != nil {
		return ResolvedWorkspace{}, err
	}

	skills := mergeSkillPaths(scan.skills)

	return ResolvedWorkspace{
		Scope:               ScopeWorkspace,
		Workspace:           cloneWorkspace(ws),
		ProfileName:         profileName,
		ProfileRoot:         resolvedProfileRoot(r.homePaths.ProfilesDir, profileName),
		ProfileDeclarations: append([]ProfileDeclaration(nil), scan.profileDeclarations...),
		Config:              compozyconfig.CloneConfig(cfg),
		Agents:              cloneAgentDefs(state.agents),
		AgentDiagnostics:    append([]AgentDiagnostic(nil), state.diagnostics...),
		Skills:              cloneSkillPaths(skills),
		ResolvedAt:          r.now(),
	}, nil
}
