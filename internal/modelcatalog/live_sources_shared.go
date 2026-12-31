package modelcatalog

import (
	"maps"
	"strings"
	"time"
)

// sharedDiscoverySource offers its last successful discovery to every execution context of the
// same profile and invocation, so one external probe can serve a profile and its workspaces.
type sharedDiscoverySource interface {
	SharedDiscovery(
		executionContext CatalogExecutionContext,
		now time.Time,
	) (rows []ModelRow, observedAt time.Time, ok bool)
}

// sharedDiscoveryKey names the contexts that may exchange a discovery. The source itself owns
// the environment, provider home, credential references and working directory of its probes.
// The profile stays in the key because each profile can use another provider account, and the
// in-memory runtime route identity prevents reusing a pre-rotation discovery across a client-key change.
type sharedDiscoveryKey struct {
	profileID      string
	fingerprint    string
	runtimeRouteID string
}

type sharedLiveDiscovery struct {
	observedAt time.Time
	rows       []ModelRow
}

func newSharedDiscoveryKey(
	executionContext CatalogExecutionContext,
	runtimeRouteID string,
) (sharedDiscoveryKey, bool) {
	key := sharedDiscoveryKey{
		profileID:      strings.TrimSpace(executionContext.ProfileID),
		fingerprint:    strings.TrimSpace(executionContext.CommandFingerprint),
		runtimeRouteID: strings.TrimSpace(runtimeRouteID),
	}
	return key, key.profileID != "" && key.fingerprint != ""
}

func (s *LiveProviderSource) currentRuntimeRouteID() string {
	if s == nil || s.providerRouteSource == nil {
		return ""
	}
	reader, ok := s.providerRouteSource.(activeProviderRouteIdentityReader)
	if !ok {
		return ""
	}
	return strings.TrimSpace(reader.ActiveRouteIdentity(s.providerID))
}

// SharedDiscovery returns the last successful discovery while it is inside the source TTL.
// The caller must record observedAt as the refresh time: the rows then expire one TTL after
// the probe, not one TTL after the reuse.
func (s *LiveProviderSource) SharedDiscovery(
	executionContext CatalogExecutionContext,
	now time.Time,
) ([]ModelRow, time.Time, bool) {
	key, valid := newSharedDiscoveryKey(executionContext, s.currentRuntimeRouteID())
	if s == nil || !valid {
		return nil, time.Time{}, false
	}
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	shared, ok := s.shared[key]
	if !ok || shared.observedAt.After(now) || !shared.observedAt.Add(s.TTL()).After(now) {
		return nil, time.Time{}, false
	}
	return cloneModelRows(shared.rows), shared.observedAt, true
}

// recordDiscovery keeps a successful result and drops the previous one after any failure.
// A retained result is therefore always newer than the last failure for its key. Expired
// results leave here, so the map holds at most one TTL of discoveries.
func (s *LiveProviderSource) recordDiscovery(
	executionContext CatalogExecutionContext,
	runtimeRouteID string,
	observedAt time.Time,
	rows []ModelRow,
	err error,
) {
	key, valid := newSharedDiscoveryKey(executionContext, runtimeRouteID)
	if !valid {
		return
	}
	s.providerMu.Lock()
	defer s.providerMu.Unlock()
	maps.DeleteFunc(s.shared, func(existing sharedDiscoveryKey, shared sharedLiveDiscovery) bool {
		if !shared.observedAt.Add(s.TTL()).After(observedAt) {
			return true
		}
		return existing.profileID == key.profileID &&
			existing.fingerprint == key.fingerprint &&
			existing.runtimeRouteID != key.runtimeRouteID
	})
	if err != nil || len(rows) == 0 {
		delete(s.shared, key)
		return
	}
	if s.shared == nil {
		s.shared = make(map[sharedDiscoveryKey]sharedLiveDiscovery)
	}
	s.shared[key] = sharedLiveDiscovery{observedAt: observedAt, rows: cloneModelRows(rows)}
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
	return sharing.SharedDiscovery(executionContext, now)
}
