package store

import "github.com/compozy/compozy/internal/diagnostics"

// InteractionResolver names the agent that decided an interaction, with the names of that moment.
// It never holds a device ID. It contains only Hidden when the viewer cannot read the agent.
type InteractionResolver struct {
	// Kind is session for an agent of this computer, computer or device for an agent elsewhere.
	Kind         string `json:"kind,omitempty"`
	Hidden       bool   `json:"hidden,omitempty"`
	AgentName    string `json:"agent_name,omitempty"`
	ComputerID   string `json:"computer_id,omitempty"`
	ComputerName string `json:"computer_name,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	SessionTitle string `json:"session_title,omitempty"`
}

// SanitizeInteractionResolver returns a redacted and bounded copy. An ID gets only the exact
// redaction, because the entropy heuristic would replace a random ID.
func SanitizeInteractionResolver(resolver *InteractionResolver) *InteractionResolver {
	if resolver == nil {
		return nil
	}
	return &InteractionResolver{
		Kind:         resolver.Kind,
		Hidden:       resolver.Hidden,
		AgentName:    diagnostics.RedactAndBound(resolver.AgentName, PendingInteractionTitleMaxBytes),
		ComputerID:   diagnostics.RedactExactAndBound(resolver.ComputerID, PendingInteractionTitleMaxBytes),
		ComputerName: diagnostics.RedactAndBound(resolver.ComputerName, PendingInteractionTitleMaxBytes),
		SessionID:    diagnostics.RedactExactAndBound(resolver.SessionID, PendingInteractionTitleMaxBytes),
		SessionTitle: diagnostics.RedactAndBound(resolver.SessionTitle, PendingInteractionTitleMaxBytes),
	}
}
