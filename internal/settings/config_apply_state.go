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
	// profileName is the profile layer the read view was derived with. A different active profile
	// only rebuilds the view and advances the generation.
	profileName string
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
	global         compozyconfig.Config
	globalHash     string
	reconciled     compozyconfig.Config
	reconciledHash string
	view           compozyconfig.Config
	viewHash       string
	profileName    string
}

type activeConfigProjector func(
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
) (compozyconfig.Config, error)

// ensureBootActiveConfigState prepares the boot snapshot the way the boot does: an
// unresolved profile layer leaves the boot running with the global layer.
func (s *service) ensureBootActiveConfigState(ctx context.Context) (activeSnapshot, error) {
	layer, err := s.bootProfileLayer(ctx)
	if err != nil {
		return activeSnapshot{}, err
	}
	s.activeConfig.mu.Lock()
	defer s.activeConfig.mu.Unlock()
	if s.activeConfig.initialized && s.activeConfig.profileName == layer.ProfileName {
		return s.activeConfigSnapshotLocked(), nil
	}
	if !s.activeConfig.initialized {
		return s.initializeActiveConfigLocked(ctx, layer)
	}
	return s.switchActiveProfileLocked(ctx, layer)
}

func (s *service) ensureActiveConfigState(ctx context.Context) (activeSnapshot, error) {
	// The active profile is read per request: `compozy profile use` must apply to the next
	// config read, and the cached generation is only reusable while it names the same profile.
	layer, err := s.activeProfileLayer(ctx)
	if err != nil {
		return activeSnapshot{}, err
	}
	profileName := layer.ProfileName
	s.activeConfig.mu.Lock()
	defer s.activeConfig.mu.Unlock()
	if s.activeConfig.initialized && s.activeConfig.profileName == profileName {
		return s.activeConfigSnapshotLocked(), nil
	}
	if !s.activeConfig.initialized {
		return s.initializeActiveConfigLocked(ctx, layer)
	}
	return s.switchActiveProfileLocked(ctx, layer)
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
		scopedRestartRequired: s.activeConfig.scopedRestartRequired,
	}
}

// initializeActiveConfigLocked keeps the boot runtime baseline separate from the profile read view.
func (s *service) initializeActiveConfigLocked(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
) (activeSnapshot, error) {
	desired, err := s.desiredStateForProfile(ctx, layer)
	if err != nil {
		return activeSnapshot{}, err
	}
	generation, err := s.latestApplyGeneration(ctx, desired.viewHash)
	if err != nil {
		return activeSnapshot{}, err
	}
	s.activeConfig.initialized = true
	s.activeConfig.global = cloneActiveConfig(&desired.global)
	s.activeConfig.globalHash = desired.globalHash
	s.activeConfig.reconciled = cloneActiveConfig(&desired.view)
	s.activeConfig.reconciledHash = desired.viewHash
	s.activeConfig.config = cloneActiveConfig(&desired.view)
	s.activeConfig.hash = desired.viewHash
	s.activeConfig.generation = generation
	s.activeConfig.profileName = layer.ProfileName
	return s.activeConfigSnapshotLocked(), nil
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
) (activeSnapshot, error) {
	if err := validateEnabledProjection(&s.activeConfig.global); err != nil {
		return activeSnapshot{}, fmt.Errorf("settings: validate active global config: %w", err)
	}
	view, err := s.profileView(ctx, &s.activeConfig.global, layer)
	if err != nil {
		return activeSnapshot{}, err
	}
	hash, err := hashConfigSnapshot(&view)
	if err != nil {
		return activeSnapshot{}, err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return activeSnapshot{}, fmt.Errorf("settings: switch active profile: %w", err)
		}
	}
	s.activeConfig.config = view
	s.activeConfig.hash = hash
	s.activeConfig.generation++
	s.activeConfig.profileName = layer.ProfileName
	return s.activeConfigSnapshotLocked(), nil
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
	scopedRestartRequired bool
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
		global:         nextGlobal,
		globalHash:     globalHash,
		reconciled:     nextReconciled,
		reconciledHash: reconciledHash,
		view:           nextView,
		viewHash:       viewHash,
		profileName:    state.profileName,
	}, nil
}

// profileView overlays one profile layer on the supplied base without re-reading the global
// file. A profile with no layer returns the base unchanged.
//
// The caller's context owns the profile read, so a canceled request stops the read instead
// of completing it.
//
// An unresolved layer never loads: the profile's overrides would be dropped without a
// trace, so the read fails and names the operation that reserves the profile.
func (s *service) profileView(
	ctx context.Context,
	base *compozyconfig.Config,
	layer profilepkg.ActiveLayer,
) (compozyconfig.Config, error) {
	if err := layer.UnresolvedError(); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("settings: apply active profile: %w", err)
	}
	// Deep-clone before the overlay: applying a profile layer writes nested maps, and the
	// cached global base must stay immutable.
	view := compozyconfig.CloneConfig(base)
	if strings.TrimSpace(layer.ProfileName) == "" {
		return view, nil
	}
	if err := compozyconfig.ApplyProfileLayer(ctx, s.homePaths, layer.ProfileName, &view); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("settings: apply active profile: %w", err)
	}
	if err := view.Validate(); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("settings: validate active profile config: %w", err)
	}
	return view, nil
}

// desiredStateForProfile loads the desired global and profile-aware snapshots. The global layer
// is always read on its own so callers can detect pending global divergence under an overlay.
//
// The caller's context owns the profile read of the view.
func (s *service) desiredStateForProfile(
	ctx context.Context,
	layer profilepkg.ActiveLayer,
) (desiredConfigState, error) {
	global, err := compozyconfig.LoadForHome(s.homePaths)
	if err != nil {
		return desiredConfigState{}, fmt.Errorf("settings: load desired config: %w", err)
	}
	globalHash, err := hashConfigSnapshot(&global)
	if err != nil {
		return desiredConfigState{}, err
	}
	view, err := s.profileView(ctx, &global, layer)
	if err != nil {
		return desiredConfigState{}, err
	}
	viewHash, err := hashConfigSnapshot(&view)
	if err != nil {
		return desiredConfigState{}, err
	}
	return desiredConfigState{
		global:      global,
		globalHash:  globalHash,
		view:        view,
		viewHash:    viewHash,
		profileName: layer.ProfileName,
	}, nil
}

// currentDesiredConfigHash loads the desired config with the active profile layer, so the hash
// and every consumer of the desired snapshot see the same effective config.
func (s *service) currentDesiredConfigHash(ctx context.Context) (string, compozyconfig.Config, error) {
	layer, err := s.activeProfileLayer(ctx)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	desired, err := s.desiredStateForProfile(ctx, layer)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	return desired.viewHash, desired.view, nil
}

// activeProfileLayer resolves the installation profile that contributes a config layer.
//
// An unresolved layer is an error: the profile's overrides cannot be read, so the read must
// fail loudly instead of degrading to a global-only view that looks final.
// bootProfileLayer resolves the active profile for the boot. An unresolved layer is not an
// error here: the boot already applied the readable layer onto the config it captured, and
// the operator's only recovery is a command that needs a running daemon.
func (s *service) bootProfileLayer(ctx context.Context) (profilepkg.ActiveLayer, error) {
	if s.activeProfileResolver == nil {
		return profilepkg.ActiveLayer{}, nil
	}
	layer, err := s.activeProfileResolver.ActiveProfileLayer(ctx)
	if err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: resolve active profile: %w", err)
	}
	if layer.Unresolved {
		return profilepkg.ActiveLayer{}, nil
	}
	layer.ProfileName = strings.TrimSpace(layer.ProfileName)
	if layer.ProfileName == "" || layer.ProfileName == compozyconfig.DefaultProfileDirName {
		return profilepkg.ActiveLayer{}, nil
	}
	if err := compozyconfig.ValidateResourceProfileName(layer.ProfileName); err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: validate active profile: %w", err)
	}
	return layer, nil
}

func (s *service) activeProfileLayer(ctx context.Context) (profilepkg.ActiveLayer, error) {
	if s.activeProfileResolver == nil {
		return profilepkg.ActiveLayer{}, nil
	}
	layer, err := s.activeProfileResolver.ActiveProfileLayer(ctx)
	if err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: resolve active profile: %w", err)
	}
	if err := layer.UnresolvedError(); err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: resolve active profile: %w", err)
	}
	layer.ProfileName = strings.TrimSpace(layer.ProfileName)
	if layer.ProfileName == "" || layer.ProfileName == compozyconfig.DefaultProfileDirName {
		return profilepkg.ActiveLayer{}, nil
	}
	if err := compozyconfig.ValidateResourceProfileName(layer.ProfileName); err != nil {
		return profilepkg.ActiveLayer{}, fmt.Errorf("settings: validate active profile: %w", err)
	}
	return layer, nil
}

// activeLayerFromState rebuilds the resolved layer of an active snapshot.
//
// The snapshot only carries the profile's name, and it only exists because the read that
// produced it resolved the layer successfully: an unresolved layer fails the read before
// any snapshot is published or reused. The mutation paths therefore read the layer of the
// profile the snapshot names.
func activeLayerFromState(state *activeSnapshot) profilepkg.ActiveLayer {
	if state == nil {
		return profilepkg.ActiveLayer{}
	}
	return profilepkg.ActiveLayer{ProfileName: state.profileName}
}

func hashConfigSnapshot(cfg *compozyconfig.Config) (string, error) {
	bytes, err := json.Marshal(cfg)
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
