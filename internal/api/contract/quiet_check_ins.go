package contract

import (
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
)

type QuietCheckAgent struct {
	AgentInstanceID string                 `json:"agent_instance_id"`
	AgentName       string                 `json:"agent_name"`
	WorkspaceID     string                 `json:"workspace_id"`
	ProfileName     string                 `json:"profile_name"`
	State           string                 `json:"state"`
	ChecksEnabled   bool                   `json:"checks_enabled"`
	ActiveHours     []heartbeat.TimeWindow `json:"active_hours,omitempty"`
}

type QuietCheckInsResponse struct {
	agentinstance.QuietCheckSummary
	Agents []QuietCheckAgent `json:"agents"`
}
