package contract

import "time"

const (
	HostLimitsPath       = "/api/host/limits"
	HostCapacityPath     = "/api/host/capacity"
	HostReservationsPath = "/api/host/reservations"
)

type HostAgentSlots struct {
	Occupied    int    `json:"occupied"`
	Limit       int    `json:"limit"`
	LimitSource string `json:"limit_source"`
}

type HostLimitsResponse struct {
	Configured          int    `json:"configured"`
	Calculated          int    `json:"calculated"`
	MaxConcurrentAgents int    `json:"max_concurrent_agents"`
	Effective           int    `json:"effective"`
	LimitSource         string `json:"limit_source"`
}

type PatchHostLimitsRequest struct {
	AutomaticLimit *int `json:"automatic_limit"`
}

type HostRequiredSkill struct {
	Name     string `json:"name"`
	InCommit bool   `json:"in_commit"`
}

type HostCapacityRequest struct {
	WorkspaceID        string              `json:"workspace_id,omitempty"`
	RepositoryKey      string              `json:"repository_key"`
	Profile            string              `json:"profile,omitempty"`
	AgentName          string              `json:"agent_name,omitempty"`
	Provider           string              `json:"provider,omitempty"`
	Model              string              `json:"model,omitempty"`
	Skills             []HostRequiredSkill `json:"skills,omitempty"`
	MCPServers         []string            `json:"mcp_servers,omitempty"`
	OptionalSkills     []string            `json:"optional_skills,omitempty"`
	OptionalMCPServers []string            `json:"optional_mcp_servers,omitempty"`
}

type HostMissingItem struct {
	State string `json:"state"`
	Name  string `json:"name,omitempty"`
}

type HostCapacityResponse struct {
	State            string                `json:"state"`
	Missing          []HostMissingItem     `json:"missing"`
	WorkspaceID      string                `json:"workspace_id,omitempty"`
	Resources        HostResourcesResponse `json:"resources"`
	SampleAgeMS      *int64                `json:"sample_age_ms"`
	HasSetupCommand  bool                  `json:"has_setup_command"`
	AccountLabel     string                `json:"account_label,omitempty"`
	AbsentSkills     []string              `json:"absent_skills"`
	AbsentMCPServers []string              `json:"absent_mcp_servers"`
}

type HostReservationRequest struct {
	RequestID string `json:"request_id"`
}

type HostReservationResponse struct {
	ReservationID string    `json:"reservation_id"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type HostReservationConflict struct {
	State string `json:"state"`
}

type SessionPlacementInput struct {
	Cause        string `json:"cause,omitempty"`
	Reason       string `json:"reason"`
	Occupied     int    `json:"occupied"`
	Limit        int    `json:"limit"`
	FromComputer string `json:"from_computer"`
}
