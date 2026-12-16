package session

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// surfaceReplayPageSize bounds one durable surface event page read. The
// replay loop stops on a short page, so the limit and the termination check
// read the same value. A non-positive configured value keeps this default.
const surfaceReplayPageSize = 500

// surfaceReplayPageLimit returns the configured durable surface event page size.
// The read limit and the termination check read the same value, so the two can
// never diverge.
func (m *Manager) surfaceReplayPageLimit() int {
	if m == nil || m.surfaceConfig.ReplayPageSize <= 0 {
		return surfaceReplayPageSize
	}
	return m.surfaceConfig.ReplayPageSize
}

func (m *Manager) surfaceCache(sessionID string) *surfaceSessionState {
	m.surfacesMu.Lock()
	defer m.surfacesMu.Unlock()
	if m.surfaces == nil {
		m.surfaces = make(map[string]*surfaceSessionState)
	}
	cached := m.surfaces[sessionID]
	if cached == nil {
		cached = &surfaceSessionState{surfaces: make(map[string]*a2ui.Surface)}
		m.surfaces[sessionID] = cached
	}
	return cached
}

func (m *Manager) storeSurfaceState(sessionID string, surfaces map[string]*a2ui.Surface, through int64) {
	m.surfacesMu.Lock()
	defer m.surfacesMu.Unlock()
	if m.surfaces == nil {
		m.surfaces = make(map[string]*surfaceSessionState)
	}
	m.surfaces[sessionID] = &surfaceSessionState{surfaces: surfaces, through: through}
	if through > m.surfacesHighWater {
		m.surfacesHighWater = through
	}
}

// loadSurfaceState replays durable surface events for a session, extending the
// cached state from the last observed sequence.
func (m *Manager) loadSurfaceState(ctx context.Context, sessionID string) (*surfaceSessionState, error) {
	cached := m.surfaceCache(sessionID)
	validator, err := a2ui.NewValidator()
	if err != nil {
		return nil, fmt.Errorf("session: prepare surface validator for %q: %w", sessionID, err)
	}
	state := &surfaceSessionState{
		surfaces: make(map[string]*a2ui.Surface, len(cached.surfaces)),
		through:  cached.through,
	}
	maps.Copy(state.surfaces, cached.surfaces)
	after := state.through
	highWater := after
	touched := make(map[string]struct{})
	pageLimit := m.surfaceReplayPageLimit()
	for {
		events, err := m.Events(ctx, sessionID, store.EventQuery{
			Type:          a2ui.SurfaceEventType,
			AfterSequence: after,
			Forward:       true,
			Limit:         pageLimit,
			Archive:       store.EventArchiveUnarchived,
		})
		if err != nil {
			return nil, fmt.Errorf("session: replay surface events for %q: %w", sessionID, err)
		}
		if len(events) == 0 {
			break
		}
		for _, event := range events {
			after = event.Sequence
			if event.Sequence > highWater {
				highWater = event.Sequence
			}
			var envelope a2ui.Envelope
			if err := json.Unmarshal([]byte(event.Content), &envelope); err != nil {
				continue
			}
			if envelope.SurfaceID == "" || envelope.Revision < 1 {
				continue
			}
			if current := state.surfaces[envelope.SurfaceID]; current != nil && envelope.Revision <= current.Revision {
				continue
			}
			applied, next, err := validator.ApplyStored(state.surfaces, envelope.Message)
			if err != nil || applied.Envelope.SurfaceID != envelope.SurfaceID ||
				applied.Envelope.Revision != envelope.Revision {
				continue
			}
			state.surfaces = next
			touched[envelope.SurfaceID] = struct{}{}
		}
		if len(events) < pageLimit {
			break
		}
	}
	// Replay folds each durable message the way admission did, then validates
	// the committed result once: an accepted batch may stage a create without a
	// root before its updateComponents message arrives. A touched surface that
	// still fails validation was never admitted as a whole; keep the last valid
	// snapshot instead of surfacing partial durable state.
	for surfaceID := range touched {
		surface := state.surfaces[surfaceID]
		if surface == nil {
			continue
		}
		if err := validator.ValidateSurfaceState(surface); err != nil {
			delete(state.surfaces, surfaceID)
		}
	}
	state.through = highWater
	// The replayed snapshot is the authoritative folded state, so it seeds the
	// next read instead of folding the same history again. A clear or a rewind
	// drops the cache entry, and the archived suffix never replays.
	m.storeSurfaceState(sessionID, state.surfaces, state.through)
	m.surfacesMu.Lock()
	m.surfacesHighWater = highWater
	m.surfacesMu.Unlock()
	return state, nil
}
