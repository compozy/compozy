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

func (s *service) ensureActiveConfigState(ctx context.Context) (activeSnapshot, error) {
	// The active profile is read per request: `compozy profile use` must apply to the next
	// config read, and the cached generation is only reusable while it names the same profile.
	profileName, err := s.activeProfileName(ctx)
	if err != nil {
		return activeSnapshot{}, err
	}
	s.activeConfig.mu.Lock()
	defer s.activeConfig.mu.Unlock()
	if s.activeConfig.initialized && s.activeConfig.profileName == profileName {
		return s.activeConfigSnapshotLocked(), nil
	}
	if !s.activeConfig.initialized {
		return s.initializeActiveConfigLocked(ctx, profileName)
	}
	return s.switchActiveProfileLocked(profileName)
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

// initializeActiveConfigLocked installs the boot snapshot: the global file plus the active
// profile layer is what the daemon starts with, so the base, the reconciled snapshot, and the
// read view are all derived from it.
func (s *service) initializeActiveConfigLocked(
	ctx context.Context,
	profileName string,
) (activeSnapshot, error) {
	desired, err := s.desiredStateForProfile(profileName)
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
	s.activeConfig.profileName = profileName
	return s.activeConfigSnapshotLocked(), nil
}

// switchActiveProfileLocked changes only the read view and its generation. The active global
// base and the last reconciled snapshot stay untouched, so a profile switch never promotes
// unrelated pending global settings.
func (s *service) switchActiveProfileLocked(profileName string) (activeSnapshot, error) {
	view, err := s.profileView(&s.activeConfig.global, profileName)
	if err != nil {
		return activeSnapshot{}, err
	}
	hash, err := hashConfigSnapshot(&view)
	if err != nil {
		return activeSnapshot{}, err
	}
	s.activeConfig.config = view
	s.activeConfig.hash = hash
	s.activeConfig.generation++
	s.activeConfig.profileName = profileName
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

// projectedActiveProjection reapplies one allowed mutation projection to the active global base
// and to the last reconciled snapshot, then derives the read view. The base projection takes the
// desired global layer while the reconciled projection takes the profile-aware view, so
// unrelated pending desired changes stay out of both snapshots.
func (s *service) projectedActiveProjection(
	state *activeSnapshot,
	desired *desiredConfigState,
	project activeConfigProjector,
) (activeProjection, error) {
	nextGlobal, err := project(&state.global, &desired.global)
	if err != nil {
		return activeProjection{}, err
	}
	nextReconciled, err := project(&state.reconciled, &desired.view)
	if err != nil {
		return activeProjection{}, err
	}
	view, err := s.profileView(&nextGlobal, state.profileName)
	if err != nil {
		return activeProjection{}, err
	}
	globalHash, err := hashConfigSnapshot(&nextGlobal)
	if err != nil {
		return activeProjection{}, err
	}
	reconciledHash, err := hashConfigSnapshot(&nextReconciled)
	if err != nil {
		return activeProjection{}, err
	}
	viewHash, err := hashConfigSnapshot(&view)
	if err != nil {
		return activeProjection{}, err
	}
	return activeProjection{
		global:         nextGlobal,
		globalHash:     globalHash,
		reconciled:     nextReconciled,
		reconciledHash: reconciledHash,
		view:           view,
		viewHash:       viewHash,
		profileName:    state.profileName,
	}, nil
}

// desiredProjection is the transition for a complete desired apply: the global file becomes the
// base and the profile-aware desired snapshot becomes both the reconciled snapshot and view.
func (s *service) desiredProjection(desired *desiredConfigState) activeProjection {
	return activeProjection{
		global:         desired.global,
		globalHash:     desired.globalHash,
		reconciled:     desired.view,
		reconciledHash: desired.viewHash,
		view:           desired.view,
		viewHash:       desired.viewHash,
		profileName:    desired.profileName,
	}
}

// profileView overlays one profile layer on the supplied base without re-reading the global
// file. An empty profile returns the base unchanged.
func (s *service) profileView(base *compozyconfig.Config, profileName string) (compozyconfig.Config, error) {
	// Deep-clone before the overlay: applying a profile layer writes nested maps, and the
	// cached global base must stay immutable.
	view := compozyconfig.CloneConfig(base)
	if strings.TrimSpace(profileName) == "" {
		return view, nil
	}
	if err := compozyconfig.ApplyProfileLayer(s.homePaths, profileName, &view); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("settings: apply active profile: %w", err)
	}
	if err := view.Validate(); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("settings: validate active profile config: %w", err)
	}
	return view, nil
}

// desiredStateForProfile loads the desired global and profile-aware snapshots. The global layer
// is always read on its own so callers can detect pending global divergence under an overlay.
func (s *service) desiredStateForProfile(profileName string) (desiredConfigState, error) {
	global, err := compozyconfig.LoadForHome(s.homePaths)
	if err != nil {
		return desiredConfigState{}, fmt.Errorf("settings: load desired config: %w", err)
	}
	globalHash, err := hashConfigSnapshot(&global)
	if err != nil {
		return desiredConfigState{}, err
	}
	view, err := s.profileView(&global, profileName)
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
		profileName: profileName,
	}, nil
}

// currentDesiredConfigHash loads the desired config with the active profile layer, so the hash
// and every consumer of the desired snapshot see the same effective config.
func (s *service) currentDesiredConfigHash(ctx context.Context) (string, compozyconfig.Config, error) {
	profileName, err := s.activeProfileName(ctx)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	desired, err := s.desiredStateForProfile(profileName)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	return desired.viewHash, desired.view, nil
}

// activeProfileName resolves the installation profile that contributes a config layer.
func (s *service) activeProfileName(ctx context.Context) (string, error) {
	if s.activeProfileResolver == nil {
		return "", nil
	}
	name, err := s.activeProfileResolver.ActiveProfileName(ctx)
	if err != nil {
		return "", fmt.Errorf("settings: resolve active profile: %w", err)
	}
	name = strings.TrimSpace(name)
	if name == "" || name == compozyconfig.DefaultProfileDirName {
		return "", nil
	}
	if err := compozyconfig.ValidateResourceProfileName(name); err != nil {
		return "", fmt.Errorf("settings: validate active profile: %w", err)
	}
	return name, nil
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
