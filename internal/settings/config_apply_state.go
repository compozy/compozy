package settings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

type activeConfigState struct {
	mu          sync.Mutex
	initialized bool
	// hash and config describe the read view: the active global base plus the active profile.
	hash       string
	generation int64
	config     compozyconfig.Config
	// global and globalHash are the global layer actually reconciled into the daemon. A profile
	// switch never changes them, so pending global settings stay pending.
	global     compozyconfig.Config
	globalHash string
	// reconciled is the last full snapshot handed to runtime reconciliation.
	reconciled     compozyconfig.Config
	reconciledHash string
	// profileName and profileID are the profile layer the read view was derived with. A
	// different active profile identity only rebuilds the view and advances the generation.
	profileName     string
	profileID       string
	layerUnresolved bool
	layerDirectory  string
	profileFallback bool
	// Scoped overlays are outside the global config hash and become active on daemon boot.
	scopedRestartRequired bool
}

// desiredConfigState splits the on-disk desired config into the global layer and the full view
// that also carries the active profile. Apply and reload compare the global layers separately so
// a profile overlay can never mask a pending global change.
type desiredConfigState struct {
	global      compozyconfig.Config
	globalHash  string
	view        compozyconfig.Config
	viewHash    string
	profileName string
}

// activeProjection is one allowed active-state transition. global is the reconciled global
// layer, reconciled the last full snapshot, and view the current read view.
type activeProjection struct {
	global          compozyconfig.Config
	globalHash      string
	reconciled      compozyconfig.Config
	reconciledHash  string
	view            compozyconfig.Config
	viewHash        string
	profileName     string
	profileID       string
	layerUnresolved bool
	layerDirectory  string
}

type activeConfigProjector func(
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
) (compozyconfig.Config, error)

func (s *service) ensureActiveConfigState(ctx context.Context) (activeSnapshot, error) {
	// The active profile is read per request: `compozy profile use` must apply to the next
	// config read, and the cached generation is only reusable while it names the same profile.
	snapshot, _, err := s.ensureProfileConfigStateWithLayer(
		ctx, s.activeProfileLayer, s.desiredStateForProfile, s.profileView,
	)
	return snapshot, err
}

func (s *service) activeConfigSnapshotLocked() activeSnapshot {
	// Every snapshot clones its layers: a caller may hand one back to a projector without the
	// cached base, reconciled snapshot, or read view being mutated in place.
	return activeSnapshot{
		hash:                  s.activeConfig.hash,
		generation:            s.activeConfig.generation,
		config:                cloneActiveConfig(&s.activeConfig.config),
		global:                cloneActiveConfig(&s.activeConfig.global),
		globalHash:            s.activeConfig.globalHash,
		reconciled:            cloneActiveConfig(&s.activeConfig.reconciled),
		reconciledHash:        s.activeConfig.reconciledHash,
		profileName:           s.activeConfig.profileName,
		profileID:             s.activeConfig.profileID,
		layerUnresolved:       s.activeConfig.layerUnresolved,
		layerDirectory:        s.activeConfig.layerDirectory,
		scopedRestartRequired: s.activeConfig.scopedRestartRequired,
	}
}

// initializeActiveConfigLocked keeps the boot runtime baseline separate from the profile read view.
func (s *service) initializeActiveConfigLocked(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
	resolve profileLayerResolver,
	loadDesired desiredConfigStateLoader,
) (activeSnapshot, bool, error) {
	desired, err := loadDesired(ctx, layer)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	changed, err := s.activeProfileLayerChanged(ctx, layer, resolve)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	if changed {
		return activeSnapshot{}, true, nil
	}
	reconciled := desired.view
	if s.bootProfile != nil {
		reconciled = compozyconfig.CloneConfig(&s.bootProfile.Config)
	}
	reconciledHash, err := hashConfigSnapshot(&reconciled)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	generation, err := s.latestApplyGeneration(ctx, reconciledHash)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	global := desired.global
	if s.bootProfile != nil {
		global = compozyconfig.CloneConfig(&s.bootProfile.Global)
	}
	globalHash, err := hashConfigSnapshot(&global)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	s.activeConfig.initialized = true
	s.activeConfig.global = cloneActiveConfig(&global)
	s.activeConfig.globalHash = globalHash
	s.activeConfig.reconciled = cloneActiveConfig(&reconciled)
	s.activeConfig.reconciledHash = reconciledHash
	s.activeConfig.config = cloneActiveConfig(&desired.view)
	s.activeConfig.hash = desired.viewHash
	s.activeConfig.generation = generation
	s.activeConfig.profileName = layer.ProfileName
	s.activeConfig.profileID = layer.ProfileID
	s.activeConfig.layerUnresolved = layer.Unresolved
	s.activeConfig.layerDirectory = layer.LayerDirectory
	s.activeConfig.profileFallback = s.bootProfile != nil &&
		s.bootProfile.Fallback && desired.viewHash == desired.globalHash
	return s.activeConfigSnapshotLocked(), false, nil
}

// switchActiveProfileLocked changes only the read view and its generation. The active global
// base and the last reconciled snapshot stay untouched, so a profile switch never promotes
// unrelated pending global settings.
//
// The caller's context owns the profile read: a canceled request must not advance the
// generation, so the state mutation waits for a context that is still live.
//
// The profile-free base is validated before the overlay. A switch rebuilds the view from that
// base, so an invalid base would publish an invalid view — a disabled default provider, for
// instance — without any error. The base carries no profile layer, so the check is the same one
// the split applies to the global layer.
//
// An unresolved layer never rebuilds the view: the profile's overrides would be dropped
// silently, so the read fails instead of publishing a global-only view.
func (s *service) switchActiveProfileLocked(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
	resolve profileLayerResolver,
	viewLayer profileViewBuilder,
) (activeSnapshot, bool, error) {
	if err := validateEnabledProjection(&s.activeConfig.global); err != nil {
		return activeSnapshot{}, false, fmt.Errorf("settings: validate active global config: %w", err)
	}
	view, err := viewLayer(ctx, &s.activeConfig.global, layer)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	hash, err := hashConfigSnapshot(&view)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	changed, err := s.activeProfileLayerChanged(ctx, layer, resolve)
	if err != nil {
		return activeSnapshot{}, false, err
	}
	if changed {
		return activeSnapshot{}, true, nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return activeSnapshot{}, false, fmt.Errorf("settings: switch active profile: %w", err)
		}
	}
	viewChanged := hash != s.activeConfig.hash
	s.activeConfig.config = view
	s.activeConfig.hash = hash
	s.activeConfig.profileFallback = s.bootProfile != nil &&
		s.bootProfile.Fallback && hash == s.activeConfig.globalHash
	if viewChanged {
		s.activeConfig.generation++
	}
	s.activeConfig.profileName = layer.ProfileName
	s.activeConfig.profileID = layer.ProfileID
	s.activeConfig.layerUnresolved = layer.Unresolved
	s.activeConfig.layerDirectory = layer.LayerDirectory
	return s.activeConfigSnapshotLocked(), false, nil
}

// latestApplyGeneration derives the boot generation from apply records. A daemon boot makes the
// current file active even when the last applied record predates restart.
func (s *service) latestApplyGeneration(ctx context.Context, hash string) (int64, error) {
	if s.applyRecords == nil {
		return 0, nil
	}
	latest, err := s.applyRecords.LatestAppliedRecord(ctx)
	if err != nil {
		return 0, err
	}
	if latest == nil {
		return 0, nil
	}
	if strings.TrimSpace(latest.ActiveHash) != "" && latest.ActiveHash != hash {
		return latest.Generation + 1, nil
	}
	return latest.Generation, nil
}

type activeSnapshot struct {
	hash                  string
	generation            int64
	config                compozyconfig.Config
	global                compozyconfig.Config
	globalHash            string
	reconciled            compozyconfig.Config
	reconciledHash        string
	profileName           string
	profileID             string
	layerUnresolved       bool
	layerDirectory        string
	scopedRestartRequired bool
}

// unchangedActiveProjection keeps every active layer as it is, so a change that cannot
// validate live stays pending without advancing any snapshot.
func unchangedActiveProjection(state *activeSnapshot) activeProjection {
	return activeProjection{
		global:          state.global,
		globalHash:      state.globalHash,
		reconciled:      state.reconciled,
		reconciledHash:  state.reconciledHash,
		view:            state.config,
		viewHash:        state.hash,
		profileName:     state.profileName,
		profileID:       state.profileID,
		layerUnresolved: state.layerUnresolved,
		layerDirectory:  state.layerDirectory,
	}
}

// advanceActiveConfig installs one applied transition. A partial apply projects its allowed
// change onto both the global base and the reconciled snapshot and then derives the profile view.
func (s *service) advanceActiveConfig(projection *activeProjection, generation int64) {
	s.activeConfig.mu.Lock()
	defer s.activeConfig.mu.Unlock()
	s.activeConfig.initialized = true
	s.activeConfig.global = cloneActiveConfig(&projection.global)
	s.activeConfig.globalHash = projection.globalHash
	s.activeConfig.reconciled = cloneActiveConfig(&projection.reconciled)
	s.activeConfig.reconciledHash = projection.reconciledHash
	s.activeConfig.config = cloneActiveConfig(&projection.view)
	s.activeConfig.hash = projection.viewHash
	s.activeConfig.generation = generation
	s.activeConfig.profileName = projection.profileName
	s.activeConfig.profileID = projection.profileID
	s.activeConfig.layerUnresolved = projection.layerUnresolved
	s.activeConfig.layerDirectory = projection.layerDirectory
}

// projectionValidationError reports that a projected configuration failed validation.
//
// A projection is a partial configuration: one allowed mutation over the active state. Its
// validation failure is therefore a pending change rather than a broken file, and the caller
// decides whether to warn about it or to fail. The cause is preserved, so errors.Is and
// errors.As still match the underlying validation error.
type projectionValidationError struct {
	cause error
}

func (e *projectionValidationError) Error() string {
	return fmt.Sprintf("settings: projected config is invalid: %v", e.cause)
}

func (e *projectionValidationError) Unwrap() error { return e.cause }

func newProjectionValidationError(cause error) error {
	return &projectionValidationError{cause: cause}
}

// projectedActiveProjection reapplies one allowed mutation projection to the active global base
// and to the last reconciled snapshot, then derives the read view. The base projection takes the
// desired global layer while the reconciled projection takes the profile-aware view, so
// unrelated pending desired changes stay out of both snapshots.
//
// The read view is projected from the previous view, never rebuilt from the profile file. A
// partial apply owns one allowed mutation, so a pending edit the profile layer happens to carry
// must not reach the view before its restart: the view would then expose a command the
// reconciled snapshot does not hold. A profile switch already rebuilt the view from the whole
// new profile layer, and that overlay stays.
//
// A view that fails validation is a partial configuration, not a broken profile layer, so the
// error says so and the caller decides whether the change stays pending or fails.
func (s *service) projectedActiveProjection(
	ctx context.Context,
	state *activeSnapshot,
	desired *desiredConfigState,
	project activeConfigProjector,
) (activeProjection, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return activeProjection{}, fmt.Errorf("settings: project active config: %w", err)
		}
	}
	nextGlobal, err := project(&state.global, &desired.global)
	if err != nil {
		return activeProjection{}, err
	}
	nextReconciled, err := project(&state.reconciled, &desired.view)
	if err != nil {
		return activeProjection{}, err
	}
	nextView, err := project(&state.config, &desired.view)
	if err != nil {
		return activeProjection{}, err
	}
	// Every layer must stay valid: the view is what a reader sees, the reconciled snapshot
	// is what the runtime holds, and the global base is what a later profile switch rebuilds
	// the view from. An invalid layer keeps the whole change pending.
	if err := validateEnabledProjection(&nextView); err != nil {
		return activeProjection{}, newProjectionValidationError(err)
	}
	if err := validateEnabledProjection(&nextReconciled); err != nil {
		return activeProjection{}, newProjectionValidationError(err)
	}
	if err := validateEnabledProjection(&nextGlobal); err != nil {
		return activeProjection{}, newProjectionValidationError(err)
	}
	globalHash, err := hashConfigSnapshot(&nextGlobal)
	if err != nil {
		return activeProjection{}, err
	}
	reconciledHash, err := hashConfigSnapshot(&nextReconciled)
	if err != nil {
		return activeProjection{}, err
	}
	viewHash, err := hashConfigSnapshot(&nextView)
	if err != nil {
		return activeProjection{}, err
	}
	return activeProjection{
		global:          nextGlobal,
		globalHash:      globalHash,
		reconciled:      nextReconciled,
		reconciledHash:  reconciledHash,
		view:            nextView,
		viewHash:        viewHash,
		profileName:     state.profileName,
		profileID:       state.profileID,
		layerUnresolved: state.layerUnresolved,
		layerDirectory:  state.layerDirectory,
	}, nil
}

// hashConfigSnapshot hashes the config with the effective provider choices normalized.
// An unwritten runtime MCP choice and the "load" default are the same behavior, so
// materializing the default must not read as a changed configuration.
func hashConfigSnapshot(cfg *compozyconfig.Config) (string, error) {
	normalized := compozyconfig.CloneConfig(cfg)
	for id, provider := range normalized.Providers {
		provider.RuntimeMCP = provider.EffectiveRuntimeMCP()
		normalized.Providers[id] = provider
	}
	bytes, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("settings: marshal config snapshot: %w", err)
	}
	sum := sha256.Sum256(bytes)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func mutationResultHasNoChanges(result MutationResult) bool {
	return slices.Contains(result.Warnings, sectionsNoChangesValue)
}

func mutationLifecycle(result MutationResult) lifecycle.Lifecycle {
	if result.Lifecycle != "" {
		return result.Lifecycle
	}
	if result.DiffClass != "" {
		return lifecycle.Lifecycle(result.DiffClass)
	}
	return lifecycle.RestartRequired
}

func skippedReason(skipped bool) string {
	if !skipped {
		return ""
	}
	return configApplyNoChangesReason
}

func skippedReloadResult(state *activeSnapshot, desiredHash string) ApplyResult {
	return ApplyResult{
		Record: ApplyRecord{
			DesiredHash: desiredHash,
			ActiveHash:  state.hash,
			Generation:  state.generation,
			Lifecycle:   lifecycle.Live,
			DiffClass:   lifecycle.DiffClassLive,
			Status:      lifecycle.StatusApplied,
			NextAction:  lifecycle.NextActionNone,
		},
		Applied:       true,
		NextAction:    lifecycle.NextActionNone,
		Skipped:       true,
		SkippedReason: configApplyNoChangesReason,
	}
}

func newRuntimeApplyPlan(
	state *activeSnapshot,
	desiredHash string,
	configLifecycle lifecycle.Lifecycle,
	noChanges bool,
) runtimeApplyPlan {
	plan := runtimeApplyPlan{
		status:     lifecycle.StatusApplied,
		activeHash: desiredHash,
		generation: state.generation,
		applied:    true,
	}
	if !noChanges {
		plan.generation = state.generation + 1
	}
	if configLifecycle == lifecycle.RestartRequired {
		plan.status = lifecycle.StatusBlocked
		plan.activeHash = state.hash
		plan.generation = state.generation
		plan.applied = false
	}
	return plan
}
