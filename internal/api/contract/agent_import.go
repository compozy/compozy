package contract

import "github.com/compozy/compozy/internal/agentimport"

type AgentImportSources agentimport.Sources
type PlanAgentImportRequest agentimport.PlanRequest
type AgentImportPlan agentimport.ImportPlan
type ApplyAgentImportRequest agentimport.ApplyRequest
type AgentImportResult agentimport.Result

type AgentImportConflict struct {
	Code  string           `json:"code"`
	Error string           `json:"error"`
	Plan  *AgentImportPlan `json:"plan,omitempty"`
}
