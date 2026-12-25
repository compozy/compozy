package contract

// SessionAgentChoicesResponse lists what a session screen needs to offer another agent. A device that
// can operate sessions reads it without the permission to read or change the agent definitions, so it
// never carries instructions, environment, MCP servers, account commands or permission data.
type SessionAgentChoicesResponse struct {
	Agents    []SessionAgentChoice         `json:"agents"`
	Instances []SessionAgentInstanceChoice `json:"instances"`
}

// SessionAgentChoice is one agent that a session can continue with, and the runtime it starts on.
type SessionAgentChoice struct {
	Name            string          `json:"name"`
	Label           string          `json:"label"`
	Kind            string          `json:"kind,omitempty"`
	Appearance      map[string]any  `json:"appearance"`
	Provider        string          `json:"provider"`
	Model           string          `json:"model,omitempty"`
	ReasoningEffort ReasoningEffort `json:"reasoning_effort,omitempty"`
	Speed           Speed           `json:"speed,omitempty"`
	// FallbackChain is the chain that the route number of a Continue request selects from.
	FallbackChain []SessionAgentRoute `json:"fallback_chain,omitempty"`
}

// SessionAgentRoute is one fallback route without its account command, options or environment.
type SessionAgentRoute struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	Speed           Speed  `json:"speed,omitempty"`
}

// SessionAgentInstanceChoice names the main session of one always-on agent. MainSessionID is empty
// while the agent has no main session.
type SessionAgentInstanceChoice struct {
	ID            string `json:"id"`
	AgentName     string `json:"agent_name"`
	MainSessionID string `json:"main_session_id"`
}
