package session

import (
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/toolmeta"
)

// enrichToolIdentity runs after provider redaction. A completed miss is final for this event.
func (m *Manager) enrichToolIdentity(session *Session, event acp.AgentEvent) acp.AgentEvent {
	if event.ToolIdentityEnriched() || session == nil ||
		(event.Type != acp.EventTypeToolCall && event.Type != acp.EventTypeToolResult) {
		return event
	}
	session.mu.RLock()
	workspaceID, root := session.WorkspaceID, session.Workspace
	worktreeRoot := ""
	if session.WorktreeID != "" {
		worktreeRoot = session.CWD
	}
	known := root != "" && (session.WorktreeID == "" || worktreeRoot != "")
	session.mu.RUnlock()

	facts := toolmeta.IdentityInput{
		ToolName:           event.ToolName(),
		ProviderToolName:   event.ProviderToolName(),
		ToolKind:           event.ToolKind(),
		Title:              event.Title,
		RawInput:           event.ToolInput(),
		MCPServer:          redact.String(event.ProviderMCPServer()),
		ToolError:          event.ToolError() || event.Error != "",
		KnownWorkspaceRoot: known,
		WorkspaceRoot:      root,
		WorktreeRoot:       worktreeRoot,
		CompozyHome:        m.homePaths.HomeDir,
		IsResult:           event.Type == acp.EventTypeToolResult,
	}
	if facts.IsResult {
		facts.RawResult = event.Raw
	}
	id := toolmeta.InferCanonicalIdentity(facts)
	if facts.IsResult {
		if prior, ok := session.lookupRoutedIdentity(event); ok {
			prior.identity.Outcome = id.Outcome
			return event.WithToolIdentity(prior.identity, prior.presentation)
		}
	}
	if id.Category != toolmeta.CategoryMCP {
		if id.CanonicalToolID == "" {
			return event.WithToolIdentity(id, nil)
		}
		return event.WithToolIdentity(
			id,
			&toolmeta.ToolPresentationSnapshot{Source: toolmeta.PresentationSourceCurated, Preview: id.Target},
		)
	}
	return m.enrichMCPToolIdentity(session, event, workspaceID, id, facts.RawInput)
}

func (m *Manager) enrichMCPToolIdentity(
	session *Session,
	event acp.AgentEvent,
	workspaceID string,
	id toolmeta.ToolIdentity,
	input json.RawMessage,
) acp.AgentEvent {
	registryID, args := toolmeta.UnwrapToolArguments(id, input)
	routed := toolmeta.ResolveRegistryToolID(id) == toolmeta.RouterToolID && registryID != toolmeta.RouterToolID
	if routed {
		inner := toolmeta.InferCanonicalIdentity(toolmeta.IdentityInput{ToolName: registryID})
		inner.ToolKind, inner.Outcome = id.ToolKind, id.Outcome
		id = inner
	}
	if registryID == "" {
		return event.WithToolIdentity(id, nil)
	}
	descriptor, found := m.lookupToolMetadata(workspaceID, registryID)
	if !found {
		descriptor = toolmeta.DescriptorMetadata{}
	}
	// Reject malformed historical hints before Render can select its automatic fallback.
	if toolmeta.ValidateDescriptorMetadata(descriptor.FriendlyVerb, descriptor.Preview) != nil {
		descriptor = toolmeta.DescriptorMetadata{Preview: toolmeta.PreviewHintNone}
	}
	rendered := toolmeta.Render(registryID, args, toolmeta.RenderOptions{Descriptor: descriptor, PreviewLimit: 160})
	// An empty rendered preview is authoritative, including for nested arguments.
	id.Target = rendered.Preview
	snapshot := &toolmeta.ToolPresentationSnapshot{Preview: rendered.Preview}
	switch {
	case strings.HasPrefix(registryID, "compozy__"):
		snapshot.Source = toolmeta.PresentationSourceCurated
	case found:
		snapshot.Source = toolmeta.PresentationSourceDescriptor
		if descriptor.FriendlyVerb != "" {
			snapshot.Label = rendered.Label
		}
	default:
		snapshot = nil
	}
	event = event.WithToolIdentity(id, snapshot)
	if routed && event.Type == acp.EventTypeToolCall && event.ToolCallID != "" {
		session.recordRoutedIdentity(event)
	}
	return event
}

// Retain the redacted identity until the turn ends. ACP can send more output after a synthetic result.
type routedIdentity struct {
	identity     toolmeta.ToolIdentity
	presentation *toolmeta.ToolPresentationSnapshot
}
type routedCallIdentities struct {
	turn  string
	calls map[string]routedIdentity
}

func (s *Session) recordRoutedIdentity(event acp.AgentEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentTurnID != event.TurnID {
		return
	}
	if s.routedCalls.turn != event.TurnID || s.routedCalls.calls == nil {
		s.routedCalls = routedCallIdentities{event.TurnID, make(map[string]routedIdentity)}
	}
	s.routedCalls.calls[event.ToolCallID] = routedIdentity{event.ToolIdentity(), event.ToolPresentation()}
}

func (s *Session) lookupRoutedIdentity(event acp.AgentEvent) (routedIdentity, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.routedCalls.turn != event.TurnID {
		return routedIdentity{}, false
	}
	prior, ok := s.routedCalls.calls[event.ToolCallID]
	return prior, ok
}
