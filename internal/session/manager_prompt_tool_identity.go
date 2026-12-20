package session

import (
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
	if id.Category != toolmeta.CategoryMCP {
		if id.CanonicalToolID == "" {
			return event.WithToolIdentity(id, nil)
		}
		return event.WithToolIdentity(
			id,
			&toolmeta.ToolPresentationSnapshot{Source: toolmeta.PresentationSourceCurated, Preview: id.Target},
		)
	}
	registryID, args := toolmeta.UnwrapToolArguments(id, facts.RawInput)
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
	return event.WithToolIdentity(id, snapshot)
}
