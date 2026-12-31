package modelcatalog

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

func (s *CatalogService) withRefreshFlight(
	ctx context.Context,
	providerID string,
	scopeKey string,
	fn func() ([]SourceStatus, error),
) ([]SourceStatus, error) {
	for {
		s.lockMu.Lock()
		flight := s.refreshFlights[providerID]
		if flight == nil {
			flight = &refreshFlight{
				scopeKey: scopeKey,
				done:     make(chan struct{}),
			}
			s.refreshFlights[providerID] = flight
			s.lockMu.Unlock()

			flight.statuses, flight.err = fn()
			s.lockMu.Lock()
			close(flight.done)
			delete(s.refreshFlights, providerID)
			s.lockMu.Unlock()
			return cloneSourceStatuses(flight.statuses), flight.err
		}
		s.lockMu.Unlock()
		if hook := s.onFlightWait; hook != nil {
			hook(providerID)
		}
		select {
		case <-flight.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if flight.scopeKey == scopeKey {
			return cloneSourceStatuses(flight.statuses), flight.err
		}
	}
}

func (s *CatalogService) joinExistingRefreshFlight(
	ctx context.Context,
	providerID string,
	scopeKey string,
) ([]SourceStatus, bool, error) {
	s.lockMu.Lock()
	flight := s.refreshFlights[providerID]
	if flight == nil || flight.scopeKey != scopeKey {
		s.lockMu.Unlock()
		return nil, false, nil
	}
	s.lockMu.Unlock()
	if hook := s.onFlightWait; hook != nil {
		hook(providerID)
	}
	select {
	case <-flight.done:
		return cloneSourceStatuses(flight.statuses), true, flight.err
	case <-ctx.Done():
		return nil, true, ctx.Err()
	}
}

// sharedSourceFlightKey names the flight that a global refresh opens for one provider of a source that
// serves several providers. It differs from the provider flight, which can wait for a slow live probe.
func sharedSourceFlightKey(sourceID string, providerID string) string {
	return strings.TrimSpace(sourceID) + "\x00" + providerID
}

func refreshFlightScopeKey(providerKey string, opts RefreshOptions) string {
	contextParts := make([]string, 0, len(opts.SourceContexts))
	for sourceID, executionContext := range opts.SourceContexts {
		contextParts = append(contextParts, sourceID+"="+executionContext.CommandFingerprint)
	}
	slices.Sort(contextParts)
	return fmt.Sprintf(
		"%s\x00%s\x00%s\x00%s\x00%t\x00%s\x00%s\x00%s\x00%s",
		providerKey,
		strings.TrimSpace(opts.SourceID),
		executionContextScopeKey(opts.ExecutionContext),
		strings.TrimSpace(opts.ExecutionContext.CommandFingerprint),
		opts.Force,
		opts.RetryFailedBefore.Format(time.RFC3339Nano),
		opts.DiscardBefore.Format(time.RFC3339Nano),
		strings.TrimSpace(opts.InMemoryRouteVersion),
		strings.Join(contextParts, "\x1e"),
	)
}
