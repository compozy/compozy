package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// SurfaceBatch is one validated tool call: ordered A2UI messages for a session.
type SurfaceBatch struct {
	Timestamp time.Time
	SessionID string
	AgentName string
	Messages  []json.RawMessage
}

// SurfaceSummary is the minimal acknowledgement for one accepted surface.
type SurfaceSummary struct {
	SurfaceID string `json:"surface_id"`
	Revision  int    `json:"revision"`
}

// SurfacePublishResult reports the surfaces a batch touched.
type SurfacePublishResult struct {
	Surfaces []SurfaceSummary
}

type surfaceSessionState struct {
	surfaces map[string]*a2ui.Surface
	through  int64
}

// PublishSurface validates, folds, and durably records A2UI messages. Nothing is
// persisted unless the whole batch is valid.
func (m *Manager) PublishSurface(ctx context.Context, batch SurfaceBatch) (SurfacePublishResult, error) {
	sessionID := strings.TrimSpace(batch.SessionID)
	if sessionID == "" {
		return SurfacePublishResult{}, errors.New("session: surface session id is required")
	}
	if len(batch.Messages) == 0 {
		return SurfacePublishResult{}, errors.New("session: surface batch is empty")
	}
	validator, err := a2ui.NewValidator()
	if err != nil {
		return SurfacePublishResult{}, err
	}
	release, err := m.lockSurfaces(ctx, sessionID)
	if err != nil {
		return SurfacePublishResult{}, err
	}
	defer release()

	state, err := m.loadSurfaceState(ctx, sessionID)
	if err != nil {
		return SurfacePublishResult{}, err
	}
	applied, next, err := validator.ApplyBatch(state.surfaces, batch.Messages)
	if err != nil {
		return SurfacePublishResult{}, err
	}
	info, err := m.Status(ctx, sessionID)
	if err != nil {
		return SurfacePublishResult{}, fmt.Errorf("session: resolve surface owner for %q: %w", sessionID, err)
	}
	timestamp := batch.Timestamp
	if timestamp.IsZero() {
		timestamp = m.now()
	}
	agentName := strings.TrimSpace(batch.AgentName)
	if agentName == "" {
		agentName = info.AgentName
	}
	var through int64
	for _, item := range applied {
		content, err := json.Marshal(item.Envelope)
		if err != nil {
			return SurfacePublishResult{}, fmt.Errorf("session: encode surface envelope: %w", err)
		}
		persisted, inserted, err := m.appendDurableSessionEvent(ctx, sessionID, store.SessionEvent{
			ID:        a2ui.EventID(item.Envelope.SurfaceID, item.Envelope.Revision),
			SessionID: sessionID,
			TurnID:    "surface:" + item.Envelope.SurfaceID,
			Type:      a2ui.SurfaceEventType,
			AgentName: agentName,
			Content:   string(content),
			Timestamp: timestamp.UTC(),
		})
		if err != nil {
			return SurfacePublishResult{}, fmt.Errorf("session: append surface event: %w", err)
		}
		if persisted.Sequence > through {
			through = persisted.Sequence
		}
		if !inserted {
			if persisted.Content != string(content) {
				return SurfacePublishResult{}, a2ui.Errorf(
					a2ui.ReasonIntegrityError,
					"/surfaceId",
					"event %q already exists with different content",
					persisted.ID,
				)
			}
			continue
		}
		m.publishSessionEventByID(ctx, sessionID, persisted)
	}
	m.storeSurfaceState(sessionID, next, through)
	result := SurfacePublishResult{Surfaces: make([]SurfaceSummary, 0, len(applied))}
	for _, item := range applied {
		result.Surfaces = append(result.Surfaces, SurfaceSummary{
			SurfaceID: item.Envelope.SurfaceID,
			Revision:  item.Envelope.Revision,
		})
	}
	return result, nil
}

// Surface returns the live folded state of one surface.
func (m *Manager) Surface(ctx context.Context, sessionID, surfaceID string) (*a2ui.Surface, error) {
	sessionID = strings.TrimSpace(sessionID)
	surfaceID = strings.TrimSpace(surfaceID)
	if sessionID == "" || surfaceID == "" {
		return nil, errors.New("session: surface session id and surface id are required")
	}
	release, err := m.lockSurfaces(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	defer release()
	state, err := m.loadSurfaceState(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	surface, ok := state.surfaces[surfaceID]
	if !ok || surface == nil {
		return nil, a2ui.Errorf(a2ui.ReasonInvalidMessage, "", "surface %q does not exist", surfaceID)
	}
	return surface.Clone(), nil
}

func (m *Manager) lockSurfaces(ctx context.Context, sessionID string) (func(), error) {
	_, release, err := m.lockConversationOperation(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return release, nil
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
		return nil, err
	}
	state := &surfaceSessionState{
		surfaces: make(map[string]*a2ui.Surface, len(cached.surfaces)),
		through:  cached.through,
	}
	for id, surface := range cached.surfaces {
		state.surfaces[id] = surface
	}
	after := state.through
	highWater := after
	for {
		events, err := m.Events(ctx, sessionID, store.EventQuery{
			Type:          a2ui.SurfaceEventType,
			AfterSequence: after,
			Forward:       true,
			Limit:         500,
		})
		if err != nil {
			return nil, err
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
			_, next, err := validator.ApplyBatch(state.surfaces, []json.RawMessage{envelope.Message})
			if err != nil {
				continue
			}
			state.surfaces = next
		}
		if len(events) < 500 {
			break
		}
	}
	state.through = highWater
	m.surfacesMu.Lock()
	m.surfacesHighWater = highWater
	m.surfacesMu.Unlock()
	return state, nil
}
