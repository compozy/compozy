package daemon

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/profiling"
)

const (
	modelCatalogDynamicRefreshSweepInterval = 30 * time.Second
	// modelCatalogBackgroundRefreshParallelism bounds concurrent target refreshes per sweep.
	modelCatalogBackgroundRefreshParallelism = 4
)

type modelCatalogRefreshTarget struct {
	sourceID   string
	providerID string
}

func (t modelCatalogRefreshTarget) requestID() string {
	id := strings.TrimSpace(t.sourceID)
	if providerID := strings.TrimSpace(t.providerID); providerID != "" {
		id += "-" + providerID
	}
	return "model-catalog-background-" + id
}

type modelCatalogRefreshTicker interface {
	C() <-chan time.Time
	Stop()
}

type realModelCatalogRefreshTicker struct {
	*time.Ticker
}

func newRealModelCatalogRefreshTicker(interval time.Duration) modelCatalogRefreshTicker {
	return &realModelCatalogRefreshTicker{Ticker: time.NewTicker(interval)}
}

func (t *realModelCatalogRefreshTicker) C() <-chan time.Time {
	return t.Ticker.C
}

// WithDisableModelCatalogBackgroundRefresh disables automatic sweeps in isolated fixtures.
// Explicit refresh requests still reach the configured sources.
func WithDisableModelCatalogBackgroundRefresh() Option {
	return func(d *Daemon) { d.disableModelCatalogBackgroundRefresh = true }
}

func (r *modelCatalogRuntime) startDynamicRefreshLoop() {
	if r == nil || r.disableBackgroundRefresh || len(r.dynamicRefreshTargets()) == 0 || r.workers == nil {
		return
	}
	r.refreshLoopOnce.Do(func() {
		complete, admitted := r.workers.Begin()
		if !admitted {
			return
		}
		newTicker := r.newRefreshTicker
		if newTicker == nil {
			newTicker = newRealModelCatalogRefreshTicker
		}
		go func() {
			defer complete()
			ticker := newTicker(modelCatalogDynamicRefreshSweepInterval)
			defer ticker.Stop()
			for {
				select {
				case <-r.ctx.Done():
					return
				case <-ticker.C():
					profiling.Do(
						r.ctx,
						func(context.Context) { r.refreshDynamicSourcesInBackground() },
						"operation",
						"models.refresh",
					)
				}
			}
		}()
	})
}

func (r *modelCatalogRuntime) dynamicRefreshTargets() []modelCatalogRefreshTarget {
	if r == nil {
		return nil
	}
	r.liveSourcesMu.RLock()
	defer r.liveSourcesMu.RUnlock()
	sources := make(map[string]modelcatalog.Source, len(r.dynamicSources)+len(r.liveSources))
	maps.Copy(sources, r.dynamicSources)
	for _, source := range r.liveSources {
		if source != nil {
			sources[source.ID()] = source
		}
	}
	targets := make([]modelCatalogRefreshTarget, 0, len(sources))
	for sourceID, source := range sources {
		providers := []string(nil)
		if providerSource, ok := source.(interface{ ProviderIDs() []string }); ok {
			providers = providerSource.ProviderIDs()
		}
		if len(providers) == 0 {
			targets = append(targets, modelCatalogRefreshTarget{sourceID: sourceID})
			continue
		}
		for _, providerID := range providers {
			targets = append(targets, modelCatalogRefreshTarget{
				sourceID:   sourceID,
				providerID: strings.TrimSpace(providerID),
			})
		}
	}
	slices.SortFunc(targets, func(left, right modelCatalogRefreshTarget) int {
		if sourceOrder := cmp.Compare(left.sourceID, right.sourceID); sourceOrder != 0 {
			return sourceOrder
		}
		return cmp.Compare(left.providerID, right.providerID)
	})
	return targets
}

func (r *modelCatalogRuntime) refreshDynamicSourcesInBackground() {
	if r.disableBackgroundRefresh {
		return
	}
	targets := r.dynamicRefreshTargets()
	if len(targets) == 0 {
		return
	}
	if !r.beginBackgroundRefresh() {
		return
	}
	complete, admitted := r.workers.Begin()
	if !admitted {
		r.finishBackgroundRefresh()
		return
	}
	go func() {
		defer complete()
		defer r.finishBackgroundRefresh()
		slots := make(chan struct{}, modelCatalogBackgroundRefreshParallelism)
		var refreshes sync.WaitGroup
		holds := r.newHoldSweep()
		for _, executionContext := range r.catalogExecutionContexts() {
			for _, target := range r.dueRefreshTargets(executionContext, targets, holds) {
				select {
				case slots <- struct{}{}:
				case <-r.ctx.Done():
					refreshes.Wait()
					return
				}
				refreshes.Go(func() {
					defer func() { <-slots }()
					if _, err := r.Refresh(r.ctx, modelcatalog.RefreshOptions{
						ProviderID:       target.providerID,
						SourceID:         target.sourceID,
						ExecutionContext: executionContext,
						RequestID:        target.requestID(),
					}); err != nil {
						// Refresh owns source-failure logging; the background cycle has no synchronous caller.
						return
					}
				})
			}
		}
		refreshes.Wait()
	}()
}

// RetryProviderLiveFailures rechecks prior catalog failures in the authenticated profile's active scopes.
func (r *modelCatalogRuntime) RetryProviderLiveFailures(profileID, providerID string, before time.Time) {
	if r == nil {
		return
	}
	target := modelCatalogRefreshTarget{
		sourceID:   modelcatalog.SourceKindProviderLiveID(providerID),
		providerID: providerID,
	}
	if r.targetPreflighter(target) == nil {
		return
	}
	r.refreshProfileLiveSource(profileID, modelcatalog.RefreshOptions{
		ProviderID:        providerID,
		SourceID:          target.sourceID,
		RetryFailedBefore: before,
	})
}

// refreshProfileLiveSource runs one refresh in the background for each active scope of the profile.
func (r *modelCatalogRuntime) refreshProfileLiveSource(profileID string, opts modelcatalog.RefreshOptions) {
	if r.workers == nil {
		return
	}
	complete, admitted := r.workers.Begin()
	if !admitted {
		return
	}
	go func() {
		defer complete()
		// Include the profile catalog even if nobody has read it in this daemon process.
		r.rememberCatalogExecutionContext(modelcatalog.CatalogExecutionContext{
			Scope:     modelcatalog.ExecutionScopeProfile,
			ProfileID: profileID,
		})
		for _, executionContext := range r.catalogExecutionContexts() {
			if r.ctx.Err() != nil {
				return
			}
			if executionContext.ProfileID != profileID {
				continue
			}
			scoped := opts
			scoped.ExecutionContext = executionContext
			if _, err := r.Refresh(r.ctx, scoped); err != nil {
				// Refresh logs source failures and maintains the resulting retry schedule.
				continue
			}
		}
	}()
}

// dueRefreshTargets skips fresh or parked sources unless a process-free preflight detects a change.
func (r *modelCatalogRuntime) dueRefreshTargets(
	executionContext modelcatalog.CatalogExecutionContext,
	targets []modelCatalogRefreshTarget,
	holds *modelCatalogHoldSweep,
) []modelCatalogRefreshTarget {
	statuses, err := r.ListSourceStatus(r.ctx, modelcatalog.StatusOptions{ExecutionContext: executionContext})
	if err != nil {
		return targets
	}
	now := r.now().UTC()
	due := make([]modelCatalogRefreshTarget, 0, len(targets))
	for _, target := range targets {
		scheduled, held := modelCatalogTargetSchedule(target, statuses, now)
		switch {
		case scheduled:
			due = append(due, target)
		case len(held) > 0 && holds != nil && holds.causeChanged(target, executionContext.ProfileID, held):
			due = append(due, target)
		}
	}
	return due
}

// modelCatalogTargetSchedule separates scheduled refreshes from permanent holds.
func modelCatalogTargetSchedule(
	target modelCatalogRefreshTarget,
	statuses []modelcatalog.SourceStatus,
	now time.Time,
) (due bool, held []modelcatalog.SourceStatus) {
	matched := false
	for _, status := range statuses {
		if status.SourceID != target.sourceID ||
			(target.providerID != "" && status.ProviderID != target.providerID) {
			continue
		}
		matched = true
		if status.PermanentFailureHeld() {
			held = append(held, status)
			continue
		}
		if !status.FreshAt(now) {
			return true, nil
		}
	}
	if !matched {
		return true, nil
	}
	return false, held
}

func (r *modelCatalogRuntime) beginBackgroundRefresh() bool {
	r.backgroundRefreshMu.Lock()
	defer r.backgroundRefreshMu.Unlock()
	if r.backgroundRefreshRunning {
		return false
	}
	r.backgroundRefreshRunning = true
	return true
}

func (r *modelCatalogRuntime) finishBackgroundRefresh() {
	r.backgroundRefreshMu.Lock()
	r.backgroundRefreshRunning = false
	r.backgroundRefreshMu.Unlock()
}
