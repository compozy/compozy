package settings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"fmt"

	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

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
		return activeSnapshot{
			hash:                  s.activeConfig.hash,
			generation:            s.activeConfig.generation,
			config:                cloneActiveConfig(&s.activeConfig.config),
			scopedRestartRequired: s.activeConfig.scopedRestartRequired,
		}, nil
	}

	generation, hash, cfg, err := s.desiredActiveConfig(ctx, profileName)
	if err != nil {
		return activeSnapshot{}, err
	}
	s.activeConfig.initialized = true
	s.activeConfig.hash = hash
	s.activeConfig.generation = generation
	s.activeConfig.config = cfg
	s.activeConfig.profileName = profileName
	return activeSnapshot{hash: hash, generation: generation, config: cloneActiveConfig(&cfg)}, nil
}

// desiredActiveConfig loads the config for one profile layer and derives its generation. An
// initialized state whose profile changed keeps a strictly newer generation, because its
// active content changed even when no apply record names the new snapshot yet.
func (s *service) desiredActiveConfig(
	ctx context.Context,
	profileName string,
) (int64, string, compozyconfig.Config, error) {
	hash, cfg, err := s.desiredConfigHashForProfile(profileName)
	if err != nil {
		return 0, "", compozyconfig.Config{}, err
	}
	generation := int64(0)
	if s.applyRecords != nil {
		latest, latestErr := s.applyRecords.LatestAppliedRecord(ctx)
		if latestErr != nil {
			return 0, "", compozyconfig.Config{}, latestErr
		}
		if latest != nil {
			generation = latest.Generation
			// A daemon boot makes the current file active even when the last applied record predates restart.
			if strings.TrimSpace(latest.ActiveHash) != "" && latest.ActiveHash != hash {
				generation++
			}
		}
	}
	// A profile switch changes the active content without an apply record, so its generation
	// must still advance past the cached one.
	if s.activeConfig.initialized && generation <= s.activeConfig.generation {
		generation = s.activeConfig.generation + 1
	}
	return generation, hash, cfg, nil
}

type activeSnapshot struct {
	hash                  string
	generation            int64
	config                compozyconfig.Config
	scopedRestartRequired bool
}

func (s *service) advanceActiveConfig(cfg *compozyconfig.Config, hash string, generation int64) {
	s.activeConfig.mu.Lock()
	defer s.activeConfig.mu.Unlock()
	s.activeConfig.initialized = true
	s.activeConfig.config = cloneActiveConfig(cfg)
	s.activeConfig.hash = hash
	s.activeConfig.generation = generation
}

// currentDesiredConfigHash loads the desired config with the active profile layer, so the
// hash and every consumer of the desired snapshot see the same effective config.
func (s *service) currentDesiredConfigHash(ctx context.Context) (string, compozyconfig.Config, error) {
	name, err := s.activeProfileName(ctx)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	return s.desiredConfigHashForProfile(name)
}

func (s *service) desiredConfigHashForProfile(
	profileName string,
) (string, compozyconfig.Config, error) {
	options := make([]compozyconfig.LoadOption, 0, 1)
	if profileName != "" {
		options = append(options, compozyconfig.WithProfile(profileName))
	}
	cfg, err := compozyconfig.LoadForHome(s.homePaths, options...)
	if err != nil {
		return "", compozyconfig.Config{}, fmt.Errorf("settings: load desired config: %w", err)
	}
	hash, err := hashConfigSnapshot(&cfg)
	if err != nil {
		return "", compozyconfig.Config{}, err
	}
	return hash, cfg, nil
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
