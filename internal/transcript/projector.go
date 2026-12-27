package transcript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// Projector routes ordered events to deterministic, independently rebuildable entries.
type Projector struct {
	decisions       map[string][]ToolDecision
	settled         map[string]bool
	state           ProjectionState
	resolver        ProjectionResolver
	identities      map[string]EntryIdentity
	toolRoutes      map[string]string
	latest          map[string]string
	componentClaims map[string]string
	replySources    map[string]string
}

// NewProjector starts an incremental projection from durable routing state.
func NewProjector(state ProjectionState, resolver ProjectionResolver) (*Projector, error) {
	if state.Version != ProjectionVersion {
		return nil, fmt.Errorf(
			"%w: stored version %d, supported version %d",
			ErrProjectionIncompatible,
			state.Version,
			ProjectionVersion,
		)
	}
	if state.Generation < 0 {
		return nil, fmt.Errorf("%w: negative generation %d", ErrProjectionCorrupt, state.Generation)
	}
	return &Projector{
		decisions:       make(map[string][]ToolDecision),
		settled:         make(map[string]bool),
		state:           state,
		resolver:        resolver,
		identities:      make(map[string]EntryIdentity),
		toolRoutes:      make(map[string]string),
		latest:          make(map[string]string),
		componentClaims: make(map[string]string),
		replySources:    make(map[string]string),
	}, nil
}

// State returns the routing state after all assigned events.
func (p *Projector) State() ProjectionState {
	return p.state
}

// Identity returns the latest metadata for an entry touched by this projector.
func (p *Projector) Identity(key string) (EntryIdentity, bool) {
	identity, ok := p.identities[strings.TrimSpace(key)]
	return identity, ok
}

// ToolRoutes returns tool lifecycle routes learned by this projector.
func (p *Projector) ToolRoutes() map[string]string {
	routes := make(map[string]string, len(p.toolRoutes))
	maps.Copy(routes, p.toolRoutes)
	return routes
}

// Assign binds one ordered, sequenced event to a stable logical entry.
func (p *Projector) Assign(ctx context.Context, stored store.SessionEvent) (Assignment, error) {
	if p == nil {
		return Assignment{}, errors.New("transcript: projector is required")
	}
	if ctx == nil {
		return Assignment{}, errors.New("transcript: projection context is required")
	}
	if stored.Sequence <= 0 {
		return Assignment{}, fmt.Errorf("transcript: event sequence must be positive: %d", stored.Sequence)
	}

	decoded := decodeStoredEvent(stored)
	kind := classifyProjectionEvent(decoded)
	completed, err := p.completeActiveBoundary(ctx, kind, stored.Sequence)
	if err != nil {
		return Assignment{}, err
	}

	identity, routed, err := p.routeExisting(ctx, decoded, kind)
	if err != nil {
		return Assignment{}, err
	}
	if !routed {
		identity = p.newIdentity(decoded, kind)
	}
	if stored.Sequence > identity.UpdatedSequence {
		identity.UpdatedSequence = stored.Sequence
	}
	if decoded.parsed.Type == acp.EventTypeDone || decoded.parsed.Type == acp.EventTypeError {
		identity.Complete = true
	}
	p.remember(identity)
	p.rememberSourceRoutes(decoded, identity.Key)

	if kind == EntryKindAssistant && !routed && stored.Type != store.SessionReplySentEvent {
		p.state.ActiveEntryKey = identity.Key
	}
	toolKey := strings.TrimSpace(toolLifecycleKey(decoded.parsed))
	if decoded.parsed.Type == acp.EventTypeToolCall && toolKey != "" {
		p.toolRoutes[toolKey] = identity.Key
		if !followsToolRoute(decoded) {
			delete(p.settled, toolKey)
		}
	} else if decoded.parsed.Type == acp.EventTypeToolResult {
		p.settled[toolKey] = true
	}
	decisionKey, err := p.assignDecision(ctx, decoded, identity)
	if err != nil {
		return Assignment{}, err
	}
	return Assignment{
		DecisionEntryKey: decisionKey,
		Entry:            identity,
		CompletedKeys:    completed,
		ToolKey:          toolKey,
		Decoded:          &DecodedEvent{decoded: decoded},
	}, nil
}

func (p *Projector) rememberSourceRoutes(decoded *decodedStoredEvent, key string) {
	if component := decoded.component; component != nil && component.Status == store.ComponentPending {
		p.componentClaims[component.BlockID] = key
	}
	if stored := decoded.stored; stored.Type == acp.EventTypeAgentMessage || stored.Type == acp.EventTypeThought {
		p.replySources[stored.ID] = key
	}
}

func (p *Projector) completeActiveBoundary(
	ctx context.Context,
	kind EntryKind,
	boundarySequence int64,
) ([]string, error) {
	// Auxiliary entries can land beside a running turn without ending its assistant message.
	if kind == EntryKindAssistant || kind == EntryKindReport || kind == EntryKindComponent ||
		kind == EntryKindSurface || kind == EntryKindSurfaceRef ||
		strings.TrimSpace(p.state.ActiveEntryKey) == "" {
		return nil, nil
	}
	identity, ok, err := p.resolveIdentity(ctx, p.state.ActiveEntryKey)
	if err != nil {
		return nil, err
	}
	p.state.ActiveEntryKey = ""
	if !ok || identity.Kind != EntryKindAssistant || identity.Complete {
		return nil, nil
	}
	identity.Complete = true
	if boundarySequence > identity.UpdatedSequence {
		identity.UpdatedSequence = boundarySequence
	}
	p.remember(identity)
	return []string{identity.Key}, nil
}

func (p *Projector) routeExisting(
	ctx context.Context,
	decoded *decodedStoredEvent,
	kind EntryKind,
) (EntryIdentity, bool, error) {
	if decoded.stored.Type == store.SessionReplySentEvent {
		return p.routeSentReply(ctx, decoded)
	}
	if identity, ok, err := p.routeExistingKind(ctx, decoded, kind); ok || err != nil {
		return identity, ok, err
	}
	if kind != EntryKindAssistant {
		return EntryIdentity{}, false, nil
	}
	return p.routeExistingAssistant(ctx, decoded, kind)
}

// routeExistingKind routes the kinds with their own entry key derivation. Only a
// matched kind reports a hit; an unmatched kind falls through to the assistant path.
func (p *Projector) routeExistingKind(
	ctx context.Context,
	decoded *decodedStoredEvent,
	kind EntryKind,
) (EntryIdentity, bool, error) {
	switch kind {
	case EntryKindCompaction:
		return p.resolveIdentity(ctx, p.compactionEntryKey(decoded))
	case EntryKindSurface:
		return p.resolveIdentity(ctx, p.surfaceEntryKey(decoded))
	case EntryKindSurfaceRef:
		return p.resolveIdentity(ctx, p.surfaceRefEntryKey(decoded))
	case EntryKindComponent:
		return p.routeComponent(ctx, decoded)
	default:
		return EntryIdentity{}, false, nil
	}
}

// routeExistingAssistant keeps a live assistant entry together: its tool events
// follow the owning entry, an open active entry keeps absorbing its message, and
// a done or error event joins the latest entry of its turn.
func (p *Projector) routeExistingAssistant(
	ctx context.Context,
	decoded *decodedStoredEvent,
	_ EntryKind,
) (EntryIdentity, bool, error) {
	toolKey := strings.TrimSpace(toolLifecycleKey(decoded.parsed))
	if toolKey != "" && followsToolRoute(decoded) {
		identity, ok, err := p.resolveTool(ctx, toolKey)
		if err != nil || ok {
			return identity, ok, err
		}
	}

	logicalID := assistantMessageID(decoded)
	if p.state.ActiveEntryKey != "" {
		identity, ok, err := p.resolveIdentity(ctx, p.state.ActiveEntryKey)
		if err != nil {
			return EntryIdentity{}, false, err
		}
		if ok && identity.Kind == EntryKindAssistant && identity.LogicalID == logicalID {
			return identity, true, nil
		}
	}

	if decoded.parsed.Type == acp.EventTypeDone || decoded.parsed.Type == acp.EventTypeError {
		turnID := strings.TrimSpace(decoded.parsed.TurnID)
		if turnID != "" {
			identity, ok, err := p.resolveLatest(ctx, turnID)
			if err != nil || ok {
				return identity, ok, err
			}
		}
	}
	return EntryIdentity{}, false, nil
}

// followsToolRoute reports whether an event belongs to the entry that owns its
// tool lifecycle. Results always do. A tool_call update that carries no tool
// identity (no name, title, or input) is a status update for a call announced
// earlier, possibly in a previous turn, so it must not open an orphan part.
func followsToolRoute(decoded *decodedStoredEvent) bool {
	switch decoded.parsed.Type {
	case acp.EventTypeToolResult:
		return true
	case acp.EventTypeToolCall:
		if strings.TrimSpace(decoded.parsed.ToolName) != "" || strings.TrimSpace(decoded.agent.Title) != "" {
			return false
		}
		_, hasInput := toolInputFromDecoded(decoded)
		return !hasInput
	default:
		return false
	}
}

func (p *Projector) newIdentity(decoded *decodedStoredEvent, kind EntryKind) EntryIdentity {
	sequence := decoded.stored.Sequence
	logicalID := ""
	baseID := ""
	switch kind {
	case EntryKindCompaction:
		logicalID = "compaction:" + decoded.agent.Compaction.CompactionID
		baseID = logicalID
	case EntryKindUser:
		logicalID = inputMessageID(decoded, UIRoleUser)
		baseID = logicalID
	case EntryKindSystem:
		logicalID = inputMessageID(decoded, UIRoleSystem)
		baseID = logicalID
	case EntryKindReport, EntryKindComponent:
		logicalID = strings.TrimSpace(decoded.stored.ID)
		baseID = logicalID
	case EntryKindSurface:
		logicalID = "surface:" + surfaceIDFromStored(decoded.stored)
		baseID = logicalID
	case EntryKindSurfaceRef:
		logicalID = "surface-ref:" + surfaceRefKeyFromStored(decoded.stored)
		baseID = logicalID
	case EntryKindMarker:
		message := runtimeMarkerUIMessage(decoded)
		logicalID = message.ID
		baseID = message.ID
	default:
		logicalID = assistantMessageID(decoded)
		baseID = logicalID
	}
	key := fmt.Sprintf("g%d:s%d", p.state.Generation, sequence)
	if kind == EntryKindCompaction {
		key = p.compactionEntryKey(decoded)
	}
	if kind == EntryKindSurface {
		key = p.surfaceEntryKey(decoded)
	}
	if kind == EntryKindSurfaceRef {
		key = p.surfaceRefEntryKey(decoded)
	}
	return EntryIdentity{
		Key:             key,
		Kind:            kind,
		LogicalID:       logicalID,
		TurnID:          strings.TrimSpace(decoded.parsed.TurnID),
		BaseMessageID:   baseID,
		StartSequence:   sequence,
		UpdatedSequence: sequence,
		Complete:        kind != EntryKindAssistant,
	}
}

func (p *Projector) remember(identity EntryIdentity) {
	p.identities[identity.Key] = identity
	if identity.Kind == EntryKindAssistant && identity.TurnID != "" {
		currentKey := p.latest[identity.TurnID]
		current, ok := p.identities[currentKey]
		if !ok || identity.StartSequence >= current.StartSequence {
			p.latest[identity.TurnID] = identity.Key
		}
	}
}

func (p *Projector) resolveIdentity(
	ctx context.Context,
	key string,
) (EntryIdentity, bool, error) {
	if identity, ok := p.identities[key]; ok {
		return identity, true, nil
	}
	if p.resolver == nil {
		return EntryIdentity{}, false, nil
	}
	identity, ok, err := p.resolver.EntryIdentity(ctx, key)
	if err != nil || !ok {
		return EntryIdentity{}, ok, err
	}
	p.remember(identity)
	return identity, true, nil
}

func (p *Projector) resolveTool(
	ctx context.Context,
	toolKey string,
) (EntryIdentity, bool, error) {
	if entryKey, ok := p.toolRoutes[toolKey]; ok {
		return p.resolveIdentity(ctx, entryKey)
	}
	if p.resolver == nil {
		return EntryIdentity{}, false, nil
	}
	identity, ok, err := p.resolver.ToolEntryIdentity(ctx, toolKey)
	if err != nil || !ok {
		return EntryIdentity{}, ok, err
	}
	p.toolRoutes[toolKey] = identity.Key
	if current, ok := p.identities[identity.Key]; ok {
		return current, true, nil
	}
	p.remember(identity)
	return identity, true, nil
}

func (p *Projector) resolveLatest(
	ctx context.Context,
	turnID string,
) (EntryIdentity, bool, error) {
	if entryKey, ok := p.latest[turnID]; ok {
		return p.resolveIdentity(ctx, entryKey)
	}
	if p.resolver == nil {
		return EntryIdentity{}, false, nil
	}
	identity, ok, err := p.resolver.LatestAssistantIdentity(ctx, turnID)
	if err != nil || !ok {
		return EntryIdentity{}, ok, err
	}
	p.remember(identity)
	return identity, true, nil
}

func classifyProjectionEvent(decoded *decodedStoredEvent) EntryKind {
	if decoded.stored.Type == a2ui.SurfaceRefEventType {
		return EntryKindSurfaceRef
	}
	if decoded.stored.Type == a2ui.SurfaceEventType {
		return EntryKindSurface
	}
	if decoded.stored.Type == store.ComponentBlockEvent {
		return EntryKindComponent
	}
	if decoded.stored.Type == ReportEventType {
		return EntryKindReport
	}
	if transcriptMarkerText(decoded.parsed) != "" {
		return EntryKindMarker
	}
	switch decoded.parsed.Type {
	case acp.EventTypeCompaction:
		if decoded.agent.Compaction != nil && decoded.agent.Compaction.CompactionID != "" {
			return EntryKindCompaction
		}
		return EntryKindAssistant
	case acp.EventTypeUserMessage:
		return EntryKindUser
	case acp.EventTypeSyntheticReentry:
		return EntryKindSystem
	default:
		return EntryKindAssistant
	}
}

func (p *Projector) compactionEntryKey(decoded *decodedStoredEvent) string {
	return fmt.Sprintf("g%d:compaction:%s", p.state.Generation, decoded.agent.Compaction.CompactionID)
}

func (p *Projector) surfaceEntryKey(decoded *decodedStoredEvent) string {
	return fmt.Sprintf("g%d:surface:%s", p.state.Generation, surfaceIDFromStored(decoded.stored))
}

func surfaceIDFromStored(stored store.SessionEvent) string {
	var envelope a2ui.Envelope
	if err := json.Unmarshal([]byte(stored.Content), &envelope); err != nil {
		return strings.TrimSpace(stored.ID)
	}
	if strings.TrimSpace(envelope.SurfaceID) == "" {
		return strings.TrimSpace(stored.ID)
	}
	return envelope.SurfaceID
}

func (p *Projector) surfaceRefEntryKey(decoded *decodedStoredEvent) string {
	return fmt.Sprintf("g%d:surface-ref:%s", p.state.Generation, surfaceRefKeyFromStored(decoded.stored))
}

func surfaceRefKeyFromStored(stored store.SessionEvent) string {
	var ref a2ui.SurfaceRef
	if err := json.Unmarshal([]byte(stored.Content), &ref); err != nil {
		return strings.TrimSpace(stored.ID)
	}
	child := strings.TrimSpace(ref.ChildSessionID)
	surfaceID := strings.TrimSpace(ref.SurfaceID)
	if child == "" || surfaceID == "" {
		return strings.TrimSpace(stored.ID)
	}
	return child + ":" + surfaceID
}

// Decisions returns only cross-entry hints. The receipt stays in its assigned entry.
func (p *Projector) Decisions(key string) []ToolDecision { return p.decisions[key] }

func (p *Projector) assignDecision(
	ctx context.Context,
	decoded *decodedStoredEvent,
	receipt EntryIdentity,
) (string, error) {
	if decoded.parsed.Type != acp.EventTypePermission {
		return "", nil
	}
	decision := PermissionDecision(decoded.agent)
	if decision.CallID == "" || decision.Outcome == "" || p.settled[decision.CallID] {
		return "", nil
	}
	owner, found, err := p.resolveTool(ctx, decision.CallID)
	if err != nil || !found {
		return "", err
	}
	if resolver, ok := p.resolver.(interface {
		ToolSettled(context.Context, string, string) (bool, error)
	}); ok {
		settled, err := resolver.ToolSettled(ctx, owner.Key, decision.CallID)
		if err != nil || settled {
			return "", err
		}
	}
	p.settled[decision.CallID] = true
	if owner.Key == receipt.Key {
		return "", nil
	}
	owner.UpdatedSequence = max(owner.UpdatedSequence, decoded.stored.Sequence)
	p.remember(owner)
	p.decisions[owner.Key] = append(p.decisions[owner.Key], decision)
	return owner.Key, nil
}
