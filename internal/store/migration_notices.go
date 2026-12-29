package store

import "time"

const (
	AgentReachNoticeKey          = "agent_reach"
	GatewayRemovalNoticeKey      = "gateway_removed"
	RetiredPreClaimHookNoticeKey = "retired_task_pre_claim_hook"
)

type GatewayRemovalNotice struct {
	Devices                     int `json:"devices"`
	Providers                   int `json:"providers"`
	ConnectionProfiles          int `json:"connection_profiles"`
	BindingsNeedingConfirmation int `json:"bindings_needing_confirmation"`
}

// RetiredPreClaimHookNotice carries the upgrade-staged safety-hook retirement summary.
type RetiredPreClaimHookNotice struct {
	Event       string   `json:"event"`
	Replacement string   `json:"replacement"`
	Count       int      `json:"count"`
	Sources     []string `json:"sources,omitempty"`
}

type MigrationNotice struct {
	Key             string
	Payload         GatewayRemovalNotice
	RetiredPreClaim *RetiredPreClaimHookNotice
	CreatedAt       time.Time
}
