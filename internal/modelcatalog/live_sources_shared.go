package modelcatalog

import (
	"strings"
	"time"
)

// sharedDiscoverySource offers its last successful discovery to every execution context
// that resolves to the same invocation, so one external probe can serve all of them.
type sharedDiscoverySource interface {
	SharedDiscovery(fingerprint string, now time.Time) (rows []ModelRow, observedAt time.Time, ok bool)
}

// sharedLiveDiscovery is the single discovery result that a live source retains.
type sharedLiveDiscovery struct {
	fingerprint string
	observedAt  time.Time
	rows        []ModelRow
}

// SharedDiscovery returns the last successful discovery while it is inside the source TTL.
// The caller must record observedAt as the refresh time: the rows then expire one TTL after
// the probe, not one TTL after the reuse.
func (s *LiveProviderSource) SharedDiscovery(fingerprint string, now time.Time) ([]ModelRow, time.Time, bool) {
	if s == nil {
		return nil, time.Time{}, false
	}
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	shared := s.shared
	if shared == nil || shared.fingerprint != strings.TrimSpace(fingerprint) ||
		shared.observedAt.After(now) || !shared.observedAt.Add(s.TTL()).After(now) {
		return nil, time.Time{}, false
	}
	return cloneModelRows(shared.rows), shared.observedAt, true
}

// recordDiscovery keeps a successful result and drops the previous one after any failure.
// A retained result is therefore always newer than the last failure of the source.
func (s *LiveProviderSource) recordDiscovery(fingerprint string, observedAt time.Time, rows []ModelRow, err error) {
	s.providerMu.Lock()
	defer s.providerMu.Unlock()
	if err != nil || fingerprint == "" || len(rows) == 0 {
		s.shared = nil
		return
	}
	s.shared = &sharedLiveDiscovery{
		fingerprint: fingerprint,
		observedAt:  observedAt,
		rows:        cloneModelRows(rows),
	}
}

// sharedSourceRows returns a reusable discovery for one execution context.
func sharedSourceRows(
	source Source,
	executionContext CatalogExecutionContext,
	now time.Time,
) ([]ModelRow, time.Time, bool) {
	sharing, ok := source.(sharedDiscoverySource)
	if !ok {
		return nil, time.Time{}, false
	}
	return sharing.SharedDiscovery(executionContext.CommandFingerprint, now)
}
