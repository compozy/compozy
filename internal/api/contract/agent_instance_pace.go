package contract

import "github.com/compozy/compozy/internal/agentinstance"

type AgentInstanceProposalKindsResponse struct {
	Kinds []agentinstance.ProposalKind `json:"kinds"`
}

type AgentInstanceSeenRequest struct {
	Items []agentinstance.ProposalRef `json:"items,omitempty"`
}
