package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

func (s *CatalogService) storedSourceIDsForProvider(
	ctx context.Context,
	providerID string,
	opts RefreshOptions,
	now time.Time,
) (map[string]struct{}, error) {
	owned := make(map[string]struct{})
	statuses, err := s.store.ListSourceStatus(ctx, StatusOptions{
		ProviderID:       providerID,
		ExecutionContext: opts.ExecutionContext,
		SourceContexts:   cloneSourceExecutionContexts(opts.SourceContexts),
	})
	if err != nil {
		return nil, fmt.Errorf("model catalog: list stored source ownership for %q: %w", providerID, err)
	}
	for _, status := range statuses {
		if sourceID := strings.TrimSpace(status.SourceID); sourceID != "" {
			owned[sourceID] = struct{}{}
		}
	}
	owners, err := s.store.ListRowOwners(ctx, ListOptions{
		ProviderID:       providerID,
		ExecutionContext: opts.ExecutionContext,
		SourceContexts:   cloneSourceExecutionContexts(opts.SourceContexts),
		IncludeAll:       true,
		IncludeStale:     true,
		Now:              now,
	})
	if err != nil {
		return nil, fmt.Errorf("model catalog: list stored row owners for provider %q: %w", providerID, err)
	}
	for _, owner := range owners {
		if sourceID := strings.TrimSpace(owner.SourceID); sourceID != "" {
			owned[sourceID] = struct{}{}
		}
	}
	return owned, nil
}

type sourceRefresher func(
	ctx context.Context,
	source Source,
	opts RefreshOptions,
	now time.Time,
) ([]SourceStatus, refreshOutcome, error)

func (s *CatalogService) refreshSources(
	ctx context.Context,
	sources []Source,
	opts RefreshOptions,
	now time.Time,
	refresh sourceRefresher,
) ([]SourceStatus, error) {
	statuses := make([]SourceStatus, 0, len(sources))
	var degradedErrs []error
	var failedErrs []error
	successes := 0
	failures := 0
	staleFallbacks := 0
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return statuses, err
		}
		sourceStatuses, outcome, err := refresh(ctx, source, opts, now)
		statuses = append(statuses, sourceStatuses...)
		if err != nil {
			if outcome == refreshOutcomeStale {
				degradedErrs = append(degradedErrs, err)
			} else if !errors.Is(err, ErrSourceDisabled) {
				failures++
				failedErrs = append(failedErrs, &sourceRefreshError{sourceID: source.ID(), err: err})
			}
		}
		switch outcome {
		case refreshOutcomeSuccess:
			successes++
		case refreshOutcomeStale:
			staleFallbacks++
		}
	}
	if len(degradedErrs) > 0 {
		return statuses, errors.Join(degradedErrs...)
	}
	if successes == 0 && staleFallbacks == 0 && failures > 0 {
		return statuses, errors.Join(
			fmt.Errorf("%w (%d failed)", ErrAllSourcesFailed, failures),
			errors.Join(failedErrs...),
		)
	}
	return statuses, nil
}

// sourceServesOneProvider reports whether the flight of one provider covers every row of the source.
func sourceServesOneProvider(source Source) bool {
	return len(sourceProviders(source)) == 1
}

// refreshProviderSource refreshes one source for one provider. A source that serves several
// providers waits for a global refresh of that source, so an older snapshot cannot replace newer rows.
func (s *CatalogService) refreshProviderSource(
	ctx context.Context,
	source Source,
	opts RefreshOptions,
	now time.Time,
) ([]SourceStatus, refreshOutcome, error) {
	if !sourceServesOneProvider(source) {
		release, err := s.lockSharedSources(ctx, true)
		if err != nil {
			return nil, refreshOutcomeEmpty, err
		}
		defer release()
	}
	return s.refreshSource(ctx, source, opts, now)
}

func (s *CatalogService) lockSharedSources(ctx context.Context, shared bool) (func(), error) {
	release, err := s.refreshGate.lock(ctx, shared)
	if err != nil {
		return nil, fmt.Errorf("model catalog: wait for refresh generation: %w", err)
	}
	return release, nil
}

// refreshAllProviders holds the gate only while it refreshes a source that serves several providers.
// A live probe of one provider can take its full discovery timeout, and it must not block other providers.
func (s *CatalogService) refreshAllProviders(
	ctx context.Context,
	sources []Source,
	opts RefreshOptions,
	now time.Time,
) ([]SourceStatus, error) {
	result := globalRefreshResult{statuses: make([]SourceStatus, 0)}
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return result.statuses, err
		}
		providers := sourceProviders(source)
		if len(providers) > 0 {
			executionContext, contextErr := sourceExecutionContext(opts.SourceContexts, source.ID())
			if contextErr != nil {
				return result.statuses, contextErr
			}
			if !opts.Force {
				if fresh, ok := freshSourceStatuses(ctx, s.store, source, "", executionContext, now); ok {
					result.record(fresh, nil)
					continue
				}
			}
			storedProviders, err := s.storedProvidersForSource(ctx, source, executionContext, now)
			if err != nil {
				return result.statuses, err
			}
			providers = normalizedProviderIDs(append(providers, storedProviders...))
		}
		if err := s.refreshSourceForProviders(ctx, source, providers, opts, now, &result); err != nil {
			return result.statuses, err
		}
	}
	return result.statuses, result.err()
}

// refreshSourceForProviders publishes one discovery of the source to each of its providers.
func (s *CatalogService) refreshSourceForProviders(
	ctx context.Context,
	source Source,
	providers []string,
	opts RefreshOptions,
	now time.Time,
	result *globalRefreshResult,
) error {
	oneProvider := sourceServesOneProvider(source)
	if !oneProvider {
		release, err := s.lockSharedSources(ctx, false)
		if err != nil {
			return err
		}
		defer release()
	}
	if len(providers) == 0 {
		result.record(s.refreshSources(ctx, []Source{source}, opts, now, s.refreshSource))
		return nil
	}
	snapshot := &sourceRefreshSnapshot{Source: source}
	for _, providerID := range providers {
		if err := ctx.Err(); err != nil {
			return err
		}
		providerOpts := opts
		providerOpts.ProviderID = providerID
		providerOpts.SourceID = source.ID()
		flightKey := providerID
		if !oneProvider {
			flightKey = sharedSourceFlightKey(source.ID(), providerID)
		}
		scopeKey := refreshFlightScopeKey(providerID, providerOpts)
		result.record(s.withRefreshFlight(ctx, flightKey, scopeKey, func() ([]SourceStatus, error) {
			return s.refreshSources(ctx, []Source{snapshot}, providerOpts, now, s.refreshSource)
		}))
	}
	return nil
}

// globalRefreshResult accumulates the outcome of each source in one global refresh.
type globalRefreshResult struct {
	statuses     []SourceStatus
	degradedErrs []error
	firstErr     error
	successes    int
}

func (r *globalRefreshResult) record(statuses []SourceStatus, err error) {
	r.statuses = append(r.statuses, statuses...)
	switch {
	case err == nil:
		r.successes++
	case hasStaleFailureStatus(statuses):
		r.degradedErrs = append(r.degradedErrs, err)
	case r.firstErr == nil:
		r.firstErr = err
	}
}

func (r *globalRefreshResult) err() error {
	if len(r.degradedErrs) > 0 {
		return errors.Join(r.degradedErrs...)
	}
	if r.successes == 0 {
		return r.firstErr
	}
	return nil
}

type sourceRefreshSnapshot struct {
	Source
	once sync.Once
	rows []ModelRow
	err  error
}

var (
	_ Source                = (*sourceRefreshSnapshot)(nil)
	_ sharedDiscoverySource = (*sourceRefreshSnapshot)(nil)
)

func (s *sourceRefreshSnapshot) ProviderIDs() []string {
	return sourceProviders(s.Source)
}

func (s *sourceRefreshSnapshot) TTL() time.Duration {
	provider, ok := s.Source.(sourceTTLProvider)
	if !ok {
		return 0
	}
	return provider.TTL()
}

func (s *sourceRefreshSnapshot) RetainContextPartitions() bool {
	return sourceRetainsContextPartitions(s.Source)
}

// SharedDiscovery forwards the discovery of the source. A source that does not share has none.
func (s *sourceRefreshSnapshot) SharedDiscovery(
	executionContext CatalogExecutionContext,
	now time.Time,
) ([]ModelRow, time.Time, bool) {
	return sharedSourceRows(s.Source, executionContext, now)
}

func (s *sourceRefreshSnapshot) ListModels(ctx context.Context, opts ListOptions) ([]ModelRow, error) {
	s.once.Do(func() {
		globalOpts := opts
		globalOpts.ProviderID = ""
		s.rows, s.err = s.Source.ListModels(ctx, globalOpts)
	})
	return filterRowsByProvider(cloneModelRows(s.rows), opts.ProviderID), s.err
}

type refreshOutcome int

const (
	refreshOutcomeEmpty refreshOutcome = iota
	refreshOutcomeSuccess
	refreshOutcomeStale
)

func (s *CatalogService) refreshSource(
	ctx context.Context,
	source Source,
	opts RefreshOptions,
	now time.Time,
) ([]SourceStatus, refreshOutcome, error) {
	executionContext, err := sourceExecutionContext(opts.SourceContexts, source.ID())
	if err != nil {
		return nil, refreshOutcomeEmpty, err
	}
	if !opts.RetryFailedBefore.IsZero() {
		// Recheck inside the refresh flight, after any pre-login refresh publishes its result.
		due, err := s.failedSourceRetryDue(ctx, source.ID(), opts.ProviderID, executionContext, opts.RetryFailedBefore)
		if err != nil || !due {
			return nil, refreshOutcomeEmpty, err
		}
	} else if !opts.Force {
		if statuses, fresh := acceptedSourceStatuses(ctx, s.store, source, opts, executionContext, now); fresh {
			return statuses, refreshOutcomeSuccess, nil
		}
		// Another context of this profile may have already run the same discovery.
		if shared, observedAt, ok := sharedSourceRows(source, executionContext, now); ok &&
			!observedAt.Before(opts.DiscardBefore) {
			// The discovery holds every row of the source. A stored provider can be a different one.
			shared = filterRowsByProvider(shared, opts.ProviderID)
			statuses, err := s.persistSourceRows(
				ctx, source, opts.ProviderID, shared, executionContext, observedAt, false, "",
			)
			if err != nil {
				return nil, refreshOutcomeEmpty, err
			}
			if len(shared) == 0 {
				return statuses, refreshOutcomeEmpty, nil
			}
			return statuses, refreshOutcomeSuccess, nil
		}
	}

	rows, err := source.ListModels(ctx, ListOptions{
		ProviderID:       opts.ProviderID,
		SourceID:         source.ID(),
		ExecutionContext: executionContext,
		SourceContexts: map[string]CatalogExecutionContext{
			source.ID(): executionContext,
		},
		Refresh:      true,
		IncludeAll:   true,
		IncludeStale: true,
		Now:          now,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, refreshOutcomeEmpty, ctxErr
		}
		return s.recordSourceFailure(
			ctx,
			source,
			opts.ProviderID,
			executionContext,
			opts.PreviousExecutionContext,
			rows,
			now,
			err,
		)
	}
	statuses, err := s.persistSourceRows(ctx, source, opts.ProviderID, rows, executionContext, now, false, "")
	if err != nil {
		return nil, refreshOutcomeEmpty, err
	}
	if len(rows) > 0 {
		return statuses, refreshOutcomeSuccess, nil
	}
	return statuses, refreshOutcomeEmpty, nil
}

func (s *CatalogService) recordSourceFailure(
	ctx context.Context,
	source Source,
	providerID string,
	executionContext CatalogExecutionContext,
	previousExecutionContext CatalogExecutionContext,
	rows []ModelRow,
	now time.Time,
	sourceErr error,
) ([]SourceStatus, refreshOutcome, error) {
	if errors.Is(sourceErr, ErrSourceDisabled) {
		statuses, err := s.persistDisabledSource(ctx, source, providerID, executionContext, now)
		return statuses, refreshOutcomeEmpty, err
	}
	redacted := sourceErrorText(sourceErr)
	if len(rows) > 0 {
		staleRows := markRowsStale(rows, redacted)
		statuses, err := s.persistSourceRows(
			ctx,
			source,
			providerID,
			staleRows,
			executionContext,
			now,
			true,
			redacted,
		)
		if err != nil {
			return nil, refreshOutcomeEmpty, errors.Join(sourceErr, err)
		}
		return statuses, refreshOutcomeStale, sourceErr
	}

	return s.recordEmptySourceFailure(
		ctx,
		source,
		providerID,
		executionContext,
		previousExecutionContext,
		now,
		redacted,
		sourceErr,
	)
}
