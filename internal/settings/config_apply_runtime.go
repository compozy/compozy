package settings

import (
	"context"
	"fmt"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	skillspkg "github.com/compozy/compozy/internal/skills"
)

type runtimePreviousConfigContextKey struct{}

// WithRuntimePreviousConfig carries the reconciled snapshot into the runtime applier.
func WithRuntimePreviousConfig(
	ctx context.Context,
	previous *compozyconfig.Config,
) context.Context {
	if previous == nil {
		return ctx
	}
	cloned := cloneActiveConfig(previous)
	return context.WithValue(ctx, runtimePreviousConfigContextKey{}, &cloned)
}

func withRuntimePreviousConfig(ctx context.Context, previous *compozyconfig.Config) context.Context {
	if previous == nil {
		return ctx
	}
	return WithRuntimePreviousConfig(ctx, previous)
}

// RuntimePreviousConfig returns the reconciled snapshot captured before a runtime apply.
func RuntimePreviousConfig(ctx context.Context) (*compozyconfig.Config, bool) {
	if ctx == nil {
		return nil, false
	}
	previous, ok := ctx.Value(runtimePreviousConfigContextKey{}).(*compozyconfig.Config)
	if !ok {
		return nil, false
	}
	cloned := cloneActiveConfig(previous)
	return &cloned, true
}

func (s *service) persistRuntimeApply(
	ctx context.Context,
	state *activeSnapshot,
	desiredHash string,
	projection *activeProjection,
	configLifecycle lifecycle.Lifecycle,
	noChanges bool,
	writeTarget WriteTargetKind,
	writePath string,
) (ApplyRecord, runtimeApplyPlan, error) {
	unlock, err := s.lockProfileTransition(ctx)
	if err != nil {
		return ApplyRecord{}, runtimeApplyPlan{}, err
	}
	defer unlock()
	if err := s.validateRuntimeApplyState(state, noChanges, configLifecycle, writeTarget); err != nil {
		return ApplyRecord{}, runtimeApplyPlan{}, err
	}
	plan := newRuntimeApplyPlan(state, projection.viewHash, configLifecycle, noChanges)
	s.retainScopedRestartRequirement(plan, noChanges, writeTarget)
	pending, err := s.createPendingApplyRecord(ctx, applyRecordInput{
		desiredHash: desiredHash,
		activeHash:  state.hash,
		generation:  state.generation,
		writeTarget: writeTarget,
		writePath:   writePath,
		lifecycle:   configLifecycle,
	})
	if err != nil {
		return ApplyRecord{}, runtimeApplyPlan{}, err
	}
	if plan.applied && !noChanges {
		plan.partialFailures = s.reconcileRuntimeConfig(
			ctx, &projection.reconciled, &state.reconciled, &projection.global, configLifecycle, plan.generation,
		)
		if len(plan.partialFailures) > 0 {
			plan.status = lifecycle.StatusFailed
			plan.activeHash = state.hash
			plan.generation = state.generation
			plan.applied = false
			plan.diagnostics = diagnosticsFromApplyFailures(plan.partialFailures)
		}
	}
	if len(plan.diagnostics) == 0 {
		plan.diagnostics = restartRequiredDiagnostics(configLifecycle, plan.status)
	}
	record, err := s.finalizeApplyRecord(ctx, pending, applyRecordInput{
		desiredHash:  desiredHash,
		activeHash:   plan.activeHash,
		generation:   plan.generation,
		lifecycle:    configLifecycle,
		status:       plan.status,
		diagnostics:  plan.diagnostics,
		appliedAtNow: plan.applied && !noChanges,
	})
	if err != nil {
		return ApplyRecord{}, runtimeApplyPlan{}, err
	}
	if plan.applied && !noChanges {
		s.advanceActiveConfig(projection, plan.generation)
	}
	return record, plan, nil
}

func (s *service) validateRuntimeApplyState(
	state *activeSnapshot,
	noChanges bool,
	configLifecycle lifecycle.Lifecycle,
	writeTarget WriteTargetKind,
) error {
	s.activeConfig.mu.Lock()
	stale := s.activeConfig.initialized &&
		(s.activeConfig.generation != state.generation ||
			s.activeConfig.profileName != state.profileName ||
			s.activeConfig.profileID != state.profileID)
	if stale && !noChanges && configLifecycle == lifecycle.RestartRequired && isScopedWriteTarget(writeTarget) {
		s.activeConfig.scopedRestartRequired = true
	}
	s.activeConfig.mu.Unlock()
	if !stale {
		return nil
	}
	return fmt.Errorf("settings: active profile changed during config apply; retry the operation")
}

func (s *service) retainScopedRestartRequirement(
	plan runtimeApplyPlan,
	noChanges bool,
	writeTarget WriteTargetKind,
) {
	if noChanges || plan.status != lifecycle.StatusBlocked || !isScopedWriteTarget(writeTarget) {
		return
	}
	// The scoped file is already written. Retain its restart requirement if apply recording fails.
	s.activeConfig.mu.Lock()
	s.activeConfig.scopedRestartRequired = true
	s.activeConfig.mu.Unlock()
}

func isScopedWriteTarget(writeTarget WriteTargetKind) bool {
	return writeTarget != "" && writeTarget != WriteTargetGlobalConfig
}

func restartScopeForLifecycle(configLifecycle lifecycle.Lifecycle) string {
	if configLifecycle == lifecycle.RestartRequired {
		return restartScopeDaemon
	}
	return ""
}

func restartRequiredDiagnostics(
	configLifecycle lifecycle.Lifecycle,
	status lifecycle.Status,
) []diagnosticcontract.DiagnosticItem {
	if configLifecycle != lifecycle.RestartRequired || status != lifecycle.StatusBlocked {
		return nil
	}
	return []diagnosticcontract.DiagnosticItem{
		diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "config.apply.restart_required",
			Code:          diagnosticcontract.CodeConfigRestartRequired,
			Category:      diagnosticcontract.CategoryConfig,
			Title:         "Daemon restart required",
			Message:       "Desired config was written, but the active generation cannot advance until the daemon restarts.",
			Severity:      diagnosticcontract.SeverityWarn,
			DataFreshness: diagnosticcontract.FreshnessLive,
		},
			diagnostics.WithSuggestedCommand("compozy daemon restart"),
		),
	}
}

func diagnosticsFromApplyFailures(
	failures []ApplyFailure,
) []diagnosticcontract.DiagnosticItem {
	if len(failures) == 0 {
		return nil
	}
	items := make([]diagnosticcontract.DiagnosticItem, 0, len(failures))
	for _, failure := range failures {
		items = append(items, failure.Diagnostic)
	}
	return items
}

func (s *service) reconcileRuntimeConfig(
	ctx context.Context,
	desired *compozyconfig.Config,
	previous *compozyconfig.Config,
	base *compozyconfig.Config,
	configLifecycle lifecycle.Lifecycle,
	generation int64,
) []ApplyFailure {
	if desired == nil || s.runtimeApplier == nil || !requiresRuntimeReconcile(configLifecycle) {
		return nil
	}
	snapshot := cloneActiveConfig(desired)
	var baseSnapshot *compozyconfig.Config
	if base != nil {
		cloned := cloneActiveConfig(base)
		baseSnapshot = &cloned
	}
	return s.runtimeApplier.ApplyActiveConfig(
		skillspkg.WithConfigGeneration(withRuntimePreviousConfig(ctx, previous), generation),
		&snapshot,
		baseSnapshot,
	)
}

func requiresRuntimeReconcile(configLifecycle lifecycle.Lifecycle) bool {
	switch configLifecycle {
	case lifecycle.Live, lifecycle.LiveAdd, lifecycle.LiveRemoveIfUnused, lifecycle.SessionRebind:
		return true
	default:
		return false
	}
}
