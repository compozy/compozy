package contract

import "github.com/compozy/compozy/internal/agentinstance"

// RoutineModel describes the effective check-in route for this instance's account.
type RoutineModel struct {
	Model          string `json:"model"`
	AgentModel     string `json:"agent_model"`
	UsesAgentModel bool   `json:"uses_agent_model"`
	SavingPercent  *int   `json:"saving_percent,omitempty"`
}

type AgentInstanceProposalKindsResponse struct {
	RoutineModel *RoutineModel                `json:"routine_model,omitempty"`
	Kinds        []agentinstance.ProposalKind `json:"kinds"`
}

type AgentInstanceSeenRequest struct {
	Items []agentinstance.ProposalRef `json:"items,omitempty"`
}
