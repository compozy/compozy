package session

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/session/contextusage"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type UsageEventEnvelope struct {
	replaceTokenCounts bool
	Sequence           int64
	At                 time.Time
	TurnID             string
	Usage              acp.TokenUsage
}

// ContextUsageEvent preserves the update mode when the context reader replays the ledger.
func (e UsageEventEnvelope) ContextUsageEvent() contextusage.UsageEvent {
	return contextusage.UsageEvent{
		Sequence: e.Sequence, At: e.At, TurnID: e.TurnID,
		Usage: projectTokenUsage(e.TurnID, &e.Usage, e.replaceTokenCounts),
	}
}

type DeliveryEventEnvelope struct {
	Sequence int64
	At       time.Time
	Manifest acp.DeliveryManifest
}

type CompactionFiredPayload struct {
	CompactionID string `json:"compaction_id"`
	Trigger      string `json:"trigger"`
	ContextUsed  *int64 `json:"context_used"`
	ContextSize  *int64 `json:"context_size"`
}

type CompactionEnvelope struct {
	ContextAfter *contextusage.ContextAfter
	Sequence     int64
	At           time.Time
	TurnID       string
	Payload      CompactionFiredPayload
	Status       string
}

type SettledTurn struct {
	TurnID   string
	Sequence int64
}

func (m *Manager) UsageEvents(ctx context.Context, id string) ([]UsageEventEnvelope, error) {
	result := make([]UsageEventEnvelope, 0)
	for _, kind := range []string{acp.EventTypeUsage, acp.EventTypeDone} {
		rows, err := m.Events(ctx, id, store.EventQuery{Type: kind})
		if err != nil {
			return nil, err
		}
		result, err = appendUsageEventsFromRows(result, rows)
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(result, func(a, b UsageEventEnvelope) int { return cmp.Compare(a.Sequence, b.Sequence) })
	return result, nil
}

func appendUsageEventsFromRows(result []UsageEventEnvelope, rows []store.SessionEvent) ([]UsageEventEnvelope, error) {
	for _, row := range rows {
		if row.Type != acp.EventTypeUsage && row.Type != acp.EventTypeDone {
			continue
		}
		event, err := transcript.UnmarshalAgentEvent(row.Content)
		if err != nil {
			return nil, fmt.Errorf("session: decode usage event %d: %w", row.Sequence, err)
		}
		if event.Usage == nil {
			continue
		}
		usage := *event.Usage
		usage.Sequence = row.Sequence
		result = append(
			result,
			UsageEventEnvelope{
				Sequence: row.Sequence, At: row.Timestamp, TurnID: row.TurnID, Usage: usage,
				replaceTokenCounts: event.IsTokenUsageSnapshot(),
			},
		)
	}
	return result, nil
}

func (m *Manager) Deliveries(ctx context.Context, id string) ([]DeliveryEventEnvelope, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{Type: acp.EventTypePromptDelivery})
	if err != nil {
		return nil, err
	}
	return appendDeliveryEventsFromRows(make([]DeliveryEventEnvelope, 0, len(rows)), rows)
}

func appendDeliveryEventsFromRows(
	result []DeliveryEventEnvelope,
	rows []store.SessionEvent,
) ([]DeliveryEventEnvelope, error) {
	for _, row := range rows {
		if row.Type != acp.EventTypePromptDelivery {
			continue
		}
		event, err := transcript.UnmarshalAgentEvent(row.Content)
		if err != nil {
			return nil, fmt.Errorf("session: decode delivery event %d: %w", row.Sequence, err)
		}
		if event.DeliveryManifest() == nil {
			return nil, fmt.Errorf("session: delivery event %d has no manifest", row.Sequence)
		}
		manifest := *event.DeliveryManifest()
		manifest.TurnID = row.TurnID
		result = append(result, DeliveryEventEnvelope{Sequence: row.Sequence, At: row.Timestamp, Manifest: manifest})
	}
	return result, nil
}

func (m *Manager) Compactions(ctx context.Context, id string) ([]CompactionEnvelope, error) {
	return compactionMarkers(ctx, func(ctx context.Context, kind string) ([]store.SessionEvent, error) {
		return m.Events(ctx, id, store.EventQuery{Type: kind})
	})
}

func compactionMarkers(ctx context.Context, read sessionEventsByType) ([]CompactionEnvelope, error) {
	rows, err := readCompactionEventRows(ctx, read)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	usage, err := appendUsageEventsFromRows(nil, rows)
	if err != nil {
		return nil, err
	}
	projection, err := (compactionProjection{}).extend(rows, usage)
	if err != nil {
		return nil, err
	}
	return projection.visible, nil
}

// Each terminal ends the observation window of the preceding compaction, even without attribution.
type compactionProjection struct {
	attributed map[string]CompactionFiredPayload
	latest     map[string]CompactionEnvelope
	boundaries map[string]int64
	visible    []CompactionEnvelope
	clearedBy  *contextusage.ClearedBy
	awaiting   *CompactionEnvelope
}

func (p compactionProjection) extend(
	rows []store.SessionEvent, usage []UsageEventEnvelope,
) (compactionProjection, error) {
	// Publish the new maps only after the whole batch decodes.
	if p.latest == nil {
		p.boundaries = make(map[string]int64)
		p.attributed = make(map[string]CompactionFiredPayload)
		p.latest = make(map[string]CompactionEnvelope)
	} else {
		p.boundaries = maps.Clone(p.boundaries)
		p.attributed = maps.Clone(p.attributed)
		p.latest = maps.Clone(p.latest)
	}
	for _, row := range rows {
		if row.Type != events.SessionCompactionFired && row.Type != acp.EventTypeCompaction {
			continue
		}
		event, err := transcript.UnmarshalAgentEvent(row.Content)
		if err != nil {
			return compactionProjection{}, fmt.Errorf("session: decode compaction event %d: %w", row.Sequence, err)
		}
		if row.Type == events.SessionCompactionFired {
			var payload CompactionFiredPayload
			if err := json.Unmarshal(event.Raw, &payload); err != nil {
				return compactionProjection{}, fmt.Errorf(
					"session: decode compaction payload %d: %w",
					row.Sequence,
					err,
				)
			}
			if payload.CompactionID != "" {
				p.attributed[payload.CompactionID] = payload
			}
		} else if event.Compaction != nil && event.Compaction.CompactionID != "" {
			if event.Compaction.Terminal {
				recordFirstTerminal(p.boundaries, event.Compaction.CompactionID, row.Sequence)
			}
			p.latest[event.Compaction.CompactionID] = CompactionEnvelope{
				Sequence: row.Sequence,
				At:       row.Timestamp,
				TurnID:   row.TurnID,
				Status:   event.Compaction.Status,
			}
		}
	}
	p.rebuild(usage)
	return p, nil
}

// Only a new compaction event can change marker order, attribution or a terminal boundary.
func (p *compactionProjection) rebuild(usage []UsageEventEnvelope) {
	order := make([]int64, 0, len(p.boundaries))
	for _, seq := range p.boundaries {
		order = append(order, seq)
	}
	slices.Sort(order)
	p.clearedBy = latestClearBoundary(p.boundaries)
	p.visible = make([]CompactionEnvelope, 0, len(p.latest))
	for id, marker := range p.latest {
		payload, ok := p.attributed[id]
		if !ok {
			continue
		}
		marker.Payload = payload
		if boundary, terminal := p.boundaries[id]; terminal {
			marker.ContextAfter = firstContextAfter(boundary, order, usage)
		}
		p.visible = append(p.visible, marker)
	}
	slices.SortFunc(p.visible, func(a, b CompactionEnvelope) int { return cmp.Compare(a.Sequence, b.Sequence) })
	p.awaiting = nil
	for i := range p.visible {
		marker := &p.visible[i]
		if p.clearedBy != nil && marker.Payload.CompactionID == p.clearedBy.CompactionID && marker.ContextAfter == nil {
			p.awaiting = marker
		}
	}
}

// Later usage can fill only the most recent terminal window. Previous windows are closed.
func (p *compactionProjection) observe(added []UsageEventEnvelope) {
	if p.awaiting == nil || len(added) == 0 {
		return
	}
	if after := firstContextAfter(p.clearedBy.Sequence, nil, added); after != nil {
		p.awaiting.ContextAfter = after
		p.awaiting = nil
	}
}

// Callers can change their markers without changing the recorder's projection.
func (p *compactionProjection) snapshot() ([]CompactionEnvelope, *contextusage.ClearedBy) {
	result := slices.Clone(p.visible)
	for i := range result {
		marker := &result[i]
		if used := marker.Payload.ContextUsed; used != nil {
			marker.Payload.ContextUsed = new(*used)
		}
		if size := marker.Payload.ContextSize; size != nil {
			marker.Payload.ContextSize = new(*size)
		}
		if after := marker.ContextAfter; after != nil {
			marker.ContextAfter = new(*after)
			if after.Size != nil {
				marker.ContextAfter.Size = new(*after.Size)
			}
		}
	}
	if p.clearedBy == nil {
		return result, nil
	}
	return result, new(*p.clearedBy)
}

type sessionEventsByType func(context.Context, string) ([]store.SessionEvent, error)

// readCompactionEventRows skips the usage history for sessions without an ACP compaction marker.
// Markers are re-read after the usage rows: a compaction appended between the reads then only adds
// a boundary without observations, and can never lend its usage to an earlier compaction.
func readCompactionEventRows(ctx context.Context, read sessionEventsByType) ([]store.SessionEvent, error) {
	probe, err := read(ctx, acp.EventTypeCompaction)
	if err != nil || len(probe) == 0 {
		return nil, err
	}
	rows := make([]store.SessionEvent, 0)
	for _, kind := range []string{
		events.SessionCompactionFired, acp.EventTypeUsage, acp.EventTypeDone, acp.EventTypeCompaction,
	} {
		kindRows, err := read(ctx, kind)
		if err != nil {
			return nil, err
		}
		rows = append(rows, kindRows...)
	}
	slices.SortFunc(rows, func(a, b store.SessionEvent) int { return cmp.Compare(a.Sequence, b.Sequence) })
	return rows, nil
}

// Both the ledger and the merged read above supply usage in sequence order.
func firstContextAfter(boundary int64, order []int64, usage []UsageEventEnvelope) *contextusage.ContextAfter {
	index, _ := slices.BinarySearch(order, boundary)
	start, _ := slices.BinarySearchFunc(usage, boundary, func(row UsageEventEnvelope, seq int64) int {
		return cmp.Compare(row.Sequence, seq)
	})
	for _, row := range usage[start:] {
		if index+1 < len(order) && row.Sequence >= order[index+1] {
			break
		}
		if row.Sequence > boundary && row.Usage.ContextUsed != nil {
			return &contextusage.ContextAfter{
				Used: *row.Usage.ContextUsed, Size: row.Usage.ContextSize, Sequence: row.Sequence,
			}
		}
	}
	return nil
}

func recordFirstTerminal(boundaries map[string]int64, id string, sequence int64) {
	if previous, found := boundaries[id]; !found || sequence < previous {
		boundaries[id] = sequence
	}
}

func firstCompactionBoundaries(rows []store.SessionEvent) (map[string]int64, error) {
	boundaries := make(map[string]int64)
	for _, row := range rows {
		if row.Type != acp.EventTypeCompaction {
			continue
		}
		event, err := transcript.UnmarshalAgentEvent(row.Content)
		if err != nil {
			return nil, fmt.Errorf("session: decode compaction event %d: %w", row.Sequence, err)
		}
		if event.Compaction == nil || !event.Compaction.Terminal || event.Compaction.CompactionID == "" {
			continue
		}
		recordFirstTerminal(boundaries, event.Compaction.CompactionID, row.Sequence)
	}
	return boundaries, nil
}

func (m *Manager) CompactionClearBoundary(ctx context.Context, id string) (*contextusage.ClearedBy, error) {
	rows, err := m.Events(ctx, id, store.EventQuery{Type: acp.EventTypeCompaction})
	if err != nil {
		return nil, err
	}
	boundaries, err := firstCompactionBoundaries(rows)
	if err != nil {
		return nil, err
	}
	return latestClearBoundary(boundaries), nil
}

func latestClearBoundary(boundaries map[string]int64) *contextusage.ClearedBy {
	var boundary *contextusage.ClearedBy
	for compactionID, sequence := range boundaries {
		if boundary == nil || sequence > boundary.Sequence {
			boundary = &contextusage.ClearedBy{CompactionID: compactionID, Sequence: sequence}
		}
	}
	return boundary
}

func (m *Manager) CompactionBoundary(ctx context.Context, id string) (*int64, error) {
	boundary, err := m.CompactionClearBoundary(ctx, id)
	if err != nil || boundary == nil {
		return nil, err
	}
	return new(boundary.Sequence), nil
}

func (m *Manager) LatestSettledTurn(ctx context.Context, id string) (SettledTurn, error) {
	row, err := m.LatestSessionEventByType(ctx, id, acp.EventTypeDone)
	if err != nil {
		return SettledTurn{}, err
	}
	if row == nil {
		return SettledTurn{}, nil
	}
	return SettledTurn{TurnID: row.TurnID, Sequence: row.Sequence}, nil
}

// CompletedCompactionBoundary identifies the latest successful provider compaction.
func (m *Manager) CompletedCompactionBoundary(ctx context.Context, id string) (*int64, error) {
	var boundary *int64
	err := VisitRecentEvents(ctx, m, id, []string{acp.EventTypeCompaction},
		func(row store.SessionEvent) (bool, error) {
			event, err := transcript.UnmarshalAgentEvent(row.Content)
			if err != nil {
				return false, fmt.Errorf("session: decode compaction event %d: %w", row.Sequence, err)
			}
			if event.Compaction == nil || !event.Compaction.Terminal ||
				event.Compaction.Status != compactionStatusCompleted {
				return false, nil
			}
			boundary = new(row.Sequence)
			return true, nil
		})
	if err != nil {
		return nil, err
	}
	return boundary, nil
}
