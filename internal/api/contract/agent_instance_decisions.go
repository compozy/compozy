package contract

import "github.com/compozy/compozy/internal/agentinstance"

type AgentInstanceDecisionsResponse struct {
	Decisions  []agentinstance.ActionDecision `json:"decisions"`
	NextCursor string                         `json:"next_cursor"`
}

type AgentInstanceAlwaysAskRequest struct {
	Subject string `json:"subject"`
}

type AgentInstanceAlwaysAskResponse struct {
	Subjects []string `json:"subjects"`
}
