package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// SurfaceBatch is one validated tool call: ordered A2UI messages for a session.
type SurfaceBatch struct {
	Timestamp         time.Time
	SessionID         string
	TurnID            string
	AgentName         string
	ExpectedSurfaceID string
	ExpectedRevision  int
	Messages          []json.RawMessage
}

// SurfaceRefBatch is one parent-side reference to a hosted child session's
// surface. The child owns the surface state; the parent only points at it.
type SurfaceRefBatch struct {
	Timestamp      time.Time
	SessionID      string
	ChildSessionID string
	SurfaceID      string
	Revision       int
	CatalogID      string
	Deleted        bool
	TurnID         string
	AgentName      string
	// ChildEpoch scopes the reference identity to one child transcript
	// generation. A cleared or rewound child conversation restarts its surface
	// revisions, and the recreated surface must not reuse the removed
	// generation's reference id.
	ChildEpoch int64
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

// PublishSurface validates the complete batch before recording its messages in order.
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
	// A surface write follows the session: a moved or exported session must not keep
	// a surface the destination never received.
	ctx, releaseMove, err := m.guardMove(ctx, sessionID, moveWrite)
	if err != nil {
		return SurfacePublishResult{}, err
	}
	defer releaseMove()
	ctx, release, err := m.lockSurfaces(ctx, sessionID)
	if err != nil {
		return SurfacePublishResult{}, err
	}
	defer release()

	state, err := m.loadSurfaceState(ctx, sessionID)
	if err != nil {
		return SurfacePublishResult{}, err
	}
	if err := checkSurfaceRevision(state, batch); err != nil {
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
	through, err := m.appendAppliedSurfaceEvents(
		ctx,
		sessionID,
		batch.TurnID,
		applied,
		timestamp,
		agentName,
		info.TranscriptEpoch,
	)
	cleanupErr, isCleanupErr := errors.AsType[*DurableEventCleanupError](err)
	if err != nil && !isCleanupErr {
		return SurfacePublishResult{}, err
	}
	m.storeSurfaceState(sessionID, next, through)
	m.publishHostedSurfaceRefs(ctx, sessionID, info.WorkspaceID, next, applied, info.TranscriptEpoch)
	if cleanupErr != nil {
		// The batch is committed and published; the recorder cleanup failed afterwards.
		return SurfacePublishResult{}, cleanupErr
	}
	result := SurfacePublishResult{Surfaces: make([]SurfaceSummary, 0, len(applied))}
	for _, item := range applied {
		result.Surfaces = append(result.Surfaces, SurfaceSummary{
			SurfaceID: item.Envelope.SurfaceID,
			Revision:  item.Envelope.Revision,
		})
	}
	return result, nil
}

func checkSurfaceRevision(state *surfaceSessionState, batch SurfaceBatch) error {
	if batch.ExpectedRevision <= 0 {
		return nil
	}
	current := state.surfaces[batch.ExpectedSurfaceID]
	if current == nil || current.Deleted || current.Revision != batch.ExpectedRevision {
		return a2ui.Errorf(
			a2ui.ReasonStaleRevision,
			"/expected_revision",
			"surface revision changed",
		)
	}
	return nil
}

func (m *Manager) appendAppliedSurfaceEvents(
	ctx context.Context,
	sessionID, turnID string,
	applied []a2ui.Applied,
	timestamp time.Time,
	agentName string,
	epoch int64,
) (int64, error) {
	events := make([]store.SessionEvent, 0, len(applied))
	for _, item := range applied {
		content, err := json.Marshal(item.Envelope)
		if err != nil {
			return 0, fmt.Errorf("session: encode surface envelope: %w", err)
		}
		eventTurnID := strings.TrimSpace(turnID)
		if eventTurnID == "" {
			eventTurnID = "surface:" + item.Envelope.SurfaceID
		}
		events = append(events, store.SessionEvent{
			ID:        a2ui.EventID(epoch, item.Envelope.SurfaceID, item.Envelope.Revision),
			SessionID: sessionID,
			TurnID:    eventTurnID,
			Type:      a2ui.SurfaceEventType,
			AgentName: agentName,
			Content:   string(content),
			Timestamp: timestamp.UTC(),
		})
	}
	// The batch commits atomically: a failure leaves no durable prefix and
	// nothing is broadcast before the commit.
	persisted, inserted, err := m.appendDurableSessionEvents(ctx, sessionID, events)
	cleanupErr, isCleanupErr := errors.AsType[*DurableEventCleanupError](err)
	if err != nil && !isCleanupErr {
		if errors.Is(err, sessiondb.ErrEventIdentityCollision) {
			return 0, a2ui.Errorf(
				a2ui.ReasonIntegrityError,
				"/surfaceId",
				"surface batch events already exist with different content",
			)
		}
		return 0, fmt.Errorf("session: append surface events: %w", err)
	}
	var through int64
	for _, event := range persisted {
		if event.Sequence > through {
			through = event.Sequence
		}
	}
	if inserted {
		// The rows are committed, so the live notification goes out even when the
		// recorder cleanup failed afterwards.
		for _, event := range persisted {
			m.publishSessionEventByID(ctx, sessionID, event)
		}
	}
	if cleanupErr != nil {
		return through, cleanupErr
	}
	return through, nil
}

func validateSurfaceRef(ref SurfaceRefBatch) (string, string, string, error) {
	sessionID := strings.TrimSpace(ref.SessionID)
	childSessionID := strings.TrimSpace(ref.ChildSessionID)
	surfaceID := strings.TrimSpace(ref.SurfaceID)
	if sessionID == "" || childSessionID == "" || surfaceID == "" || ref.Revision < 1 {
		return "", "", "", a2ui.Errorf(
			a2ui.ReasonInvalidMessage,
			"/surface_ref",
			"surface reference requires a parent, a child, a surface id, and a revision",
		)
	}
	if sessionID == childSessionID {
		return "", "", "", a2ui.Errorf(
			a2ui.ReasonInvalidMessage,
			"/surface_ref",
			"a surface reference must point at a child session",
		)
	}
	return sessionID, childSessionID, surfaceID, nil
}

// PublishSurfaceRef records one parent-side reference to a hosted child
// surface revision. The reference is idempotent per revision and never copies
// the child's components or data model.
func (m *Manager) PublishSurfaceRef(ctx context.Context, ref SurfaceRefBatch) error {
	sessionID, childSessionID, surfaceID, err := validateSurfaceRef(ref)
	if err != nil {
		return err
	}
	content, err := json.Marshal(a2ui.SurfaceRef{
		ChildSessionID: childSessionID,
		SurfaceID:      surfaceID,
		Revision:       ref.Revision,
		CatalogID:      strings.TrimSpace(ref.CatalogID),
		Deleted:        ref.Deleted,
	})
	if err != nil {
		return fmt.Errorf("session: encode surface reference: %w", err)
	}
	timestamp := ref.Timestamp
	if timestamp.IsZero() {
		timestamp = m.now()
	}
	agentName, childEpoch, err := m.resolveSurfaceRefOwner(ctx, ref, sessionID, childSessionID)
	if err != nil {
		return err
	}
	turnID := strings.TrimSpace(ref.TurnID)
	if turnID == "" {
		turnID = "surface-ref:" + childSessionID
	}
	eventID := a2ui.SurfaceRefEventID(childEpoch, childSessionID, surfaceID, ref.Revision)
	// A retried publish must not depend on a fresh timestamp: the durable event
	// identity includes it, so read the deterministic id first and reuse the
	// stored revision instead of colliding.
	existing, err := m.Events(ctx, sessionID, store.EventQuery{ID: eventID})
	if err != nil {
		return fmt.Errorf("session: read surface reference %q: %w", eventID, err)
	}
	if len(existing) > 0 {
		if existing[0].Content != string(content) {
			return a2ui.Errorf(
				a2ui.ReasonIntegrityError,
				"/surface_id",
				"surface reference %q already exists with different content",
				eventID,
			)
		}
		return nil
	}
	persisted, inserted, err := m.appendDurableSessionEvent(ctx, sessionID, store.SessionEvent{
		ID:        eventID,
		SessionID: sessionID,
		TurnID:    turnID,
		Type:      a2ui.SurfaceRefEventType,
		AgentName: agentName,
		Content:   string(content),
		Timestamp: timestamp.UTC(),
	})
	if err != nil {
		return fmt.Errorf("session: append surface reference: %w", err)
	}
	if !inserted {
		if persisted.Content != string(content) {
			return a2ui.Errorf(
				a2ui.ReasonIntegrityError,
				"/surface_id",
				"surface reference %q already exists with different content",
				persisted.ID,
			)
		}
		return nil
	}
	m.publishSessionEventByID(ctx, sessionID, persisted)
	return nil
}

// resolveSurfaceRefOwner resolves the owning agent name and the child's
// transcript epoch for one surface reference. The caller supplies them when
// it already knows them; otherwise the manager reads them from the live
// sessions.
func (m *Manager) resolveSurfaceRefOwner(
	ctx context.Context,
	ref SurfaceRefBatch,
	sessionID string,
	childSessionID string,
) (string, int64, error) {
	agentName := strings.TrimSpace(ref.AgentName)
	if agentName == "" {
		info, err := m.Status(ctx, sessionID)
		if err != nil {
			return "", 0, fmt.Errorf("session: resolve surface reference owner for %q: %w", sessionID, err)
		}
		agentName = info.AgentName
	}
	childEpoch := ref.ChildEpoch
	if childEpoch <= 0 {
		childInfo, err := m.Status(ctx, childSessionID)
		if err != nil {
			return "", 0, fmt.Errorf("session: resolve surface reference child epoch for %q: %w", childSessionID, err)
		}
		childEpoch = childInfo.TranscriptEpoch
	}
	return agentName, childEpoch, nil
}

// publishHostedSurfaceRefs points a hosted subagent's parent at the child
// surface revisions just published. Every surface write path (agent tool and
// operator clear) goes through PublishSurface, so a delete publishes the
// tombstone reference here instead of only in the agent tool. A parent-side
// failure never invalidates the child surface that is already durable.
func (m *Manager) publishHostedSurfaceRefs(
	ctx context.Context,
	childSessionID, workspaceID string,
	next map[string]*a2ui.Surface,
	applied []a2ui.Applied,
	childEpoch int64,
) {
	if m == nil || m.subagents == nil || len(applied) == 0 {
		return
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		info, err := m.Status(ctx, childSessionID)
		if err != nil {
			return
		}
		workspaceID = strings.TrimSpace(info.WorkspaceID)
		if workspaceID == "" {
			return
		}
	}
	row, err := m.subagents.GetByChildSession(ctx, workspaceID, childSessionID)
	if err != nil || strings.TrimSpace(row.ParentSessionID) == "" {
		return
	}
	revisions := make(map[string]int, len(applied))
	for _, item := range applied {
		revisions[item.Envelope.SurfaceID] = item.Envelope.Revision
	}
	for surfaceID, revision := range revisions {
		surface := next[surfaceID]
		if surface == nil {
			continue
		}
		err := m.PublishSurfaceRef(ctx, SurfaceRefBatch{
			SessionID:      row.ParentSessionID,
			ChildSessionID: childSessionID,
			SurfaceID:      surfaceID,
			Revision:       revision,
			CatalogID:      surface.CatalogID,
			Deleted:        surface.Deleted,
			ChildEpoch:     childEpoch,
		})
		if err != nil {
			m.clearLogger().Warn(
				"session.surface_ref.publish_failed",
				"child_session_id", childSessionID,
				"surface_id", surfaceID,
				"error", err,
			)
		}
	}
}

// invalidateSurfaceCache drops a session's folded surface snapshot. The cache
// is keyed by the durable event store, so a conversation clear or rewind has to
// start from the new store instead of replaying surfaces from the previous one.
func (m *Manager) invalidateSurfaceCache(sessionID string) {
	if m == nil {
		return
	}
	m.surfacesMu.Lock()
	defer m.surfacesMu.Unlock()
	delete(m.surfaces, sessionID)
}

// Surface returns the live folded state of one surface.
func (m *Manager) Surface(ctx context.Context, sessionID, surfaceID string) (*a2ui.Surface, error) {
	sessionID = strings.TrimSpace(sessionID)
	surfaceID = strings.TrimSpace(surfaceID)
	if sessionID == "" || surfaceID == "" {
		return nil, errors.New("session: surface session id and surface id are required")
	}
	ctx, release, err := m.lockSurfaces(ctx, sessionID)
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

// lockSurfaces takes the conversation lock of one session and returns the context that
// records its ownership. The ownership context must travel with the lock: a rewind
// recovery that runs under this lock would otherwise wait for the lock it already holds.
func (m *Manager) lockSurfaces(ctx context.Context, sessionID string) (context.Context, func(), error) {
	locked, release, err := m.lockConversationOperation(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}
	return locked, release, nil
}

func (m *Manager) validateSurfaceAdmission(
	ctx context.Context,
	sessionID string,
	action *SurfaceActionAdmission,
) error {
	state, err := m.loadSurfaceState(ctx, sessionID)
	if err != nil {
		return err
	}
	surface := state.surfaces[action.SurfaceID]
	if surface == nil {
		return a2ui.Errorf(a2ui.ReasonInvalidMessage, "", "surface %q does not exist", action.SurfaceID)
	}
	validator, err := a2ui.NewValidator()
	if err != nil {
		return err
	}
	return validator.ValidateAction(surface, action.Action, action.ExpectedRevision)
}
