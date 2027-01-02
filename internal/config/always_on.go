package config

import (
	"errors"
	"time"
)

type AlwaysOnMoveConfig struct {
	MaxPayloadBytes int64         `toml:"max_payload_bytes"`
	PhaseTimeout    time.Duration `toml:"phase_timeout"`
}

func (c AlwaysOnMoveConfig) Validate() error {
	if c.MaxPayloadBytes < 1<<20 || c.MaxPayloadBytes > 256<<20 {
		return errors.New("agents.always_on.move.max_payload_bytes must be between 1048576 and 268435456")
	}
	if c.PhaseTimeout < time.Minute || c.PhaseTimeout > 15*time.Minute {
		return errors.New("agents.always_on.move.phase_timeout must be between 1m and 15m")
	}
	return nil
}

type AlwaysOnMoveOverlay struct {
	MaxPayloadBytes *int64         `toml:"max_payload_bytes"`
	PhaseTimeout    *time.Duration `toml:"phase_timeout"`
}

type AlwaysOnSwarmConfig struct {
	Enabled        bool `toml:"enabled"`
	MaxLiveMembers int  `toml:"max_live_members"`
}

type AlwaysOnSwarmOverlay struct {
	Enabled        *bool `toml:"enabled"`
	MaxLiveMembers *int  `toml:"max_live_members"`
}

type AlwaysOnConfig struct {
	Move                  AlwaysOnMoveConfig  `toml:"move"`
	Swarm                 AlwaysOnSwarmConfig `toml:"swarm"`
	MonthlyUSDLimit       float64             `toml:"monthly_usd_limit"`
	MonthlyTokenLimit     int64               `toml:"monthly_token_limit"`
	DeliveryCheck         bool                `toml:"delivery_check"`
	RoutineSuggestions    bool                `toml:"routine_suggestions"`
	MemoryTidy            bool                `toml:"memory_tidy"`
	NoticesPerDay         int                 `toml:"notices_per_day"`
	AutoAcceptPerDay      int                 `toml:"auto_accept_per_day"`
	CheckInTools          string              `toml:"check_in_tools"`
	CheckInMaxToolCalls   int                 `toml:"check_in_max_tool_calls"`
	CheckInMaxWriteCalls  int                 `toml:"check_in_max_write_calls"`
	CheckInAuditRetention time.Duration       `toml:"check_in_audit_retention"`

	UnattendedTurnLimit int64         `toml:"unattended_turn_limit"`
	RotationThreshold   float64       `toml:"rotation_threshold"`
	HoldTimeout         time.Duration `toml:"hold_timeout"`
	ApprovalTimeout     time.Duration `toml:"approval_timeout"`
	MaxProposals        int           `toml:"max_proposals"`
	TriageTimeout       time.Duration `toml:"triage_timeout"`
	MaxActiveInstances  int           `toml:"max_active_instances"`
	RepeatLimit         int           `toml:"repeat_limit"`
}

type AlwaysOnOverlay struct {
	Move                  AlwaysOnMoveOverlay  `toml:"move"`
	Swarm                 AlwaysOnSwarmOverlay `toml:"swarm"`
	MonthlyUSDLimit       *float64             `toml:"monthly_usd_limit"`
	MonthlyTokenLimit     *int64               `toml:"monthly_token_limit"`
	DeliveryCheck         *bool                `toml:"delivery_check"`
	RoutineSuggestions    *bool                `toml:"routine_suggestions"`
	MemoryTidy            *bool                `toml:"memory_tidy"`
	NoticesPerDay         *int                 `toml:"notices_per_day"`
	AutoAcceptPerDay      *int                 `toml:"auto_accept_per_day"`
	CheckInTools          *string              `toml:"check_in_tools"`
	CheckInMaxToolCalls   *int                 `toml:"check_in_max_tool_calls"`
	CheckInMaxWriteCalls  *int                 `toml:"check_in_max_write_calls"`
	CheckInAuditRetention *time.Duration       `toml:"check_in_audit_retention"`

	UnattendedTurnLimit *int64         `toml:"unattended_turn_limit"`
	RotationThreshold   *float64       `toml:"rotation_threshold"`
	HoldTimeout         *time.Duration `toml:"hold_timeout"`
	ApprovalTimeout     *time.Duration `toml:"approval_timeout"`
	MaxProposals        *int           `toml:"max_proposals"`
	TriageTimeout       *time.Duration `toml:"triage_timeout"`
	MaxActiveInstances  *int           `toml:"max_active_instances"`
	RepeatLimit         *int           `toml:"repeat_limit"`
}

func (o AlwaysOnOverlay) Apply(dst *AlwaysOnConfig) {
	applyOptional(o.Move.MaxPayloadBytes, &dst.Move.MaxPayloadBytes)
	applyOptional(o.Move.PhaseTimeout, &dst.Move.PhaseTimeout)
	if o.Swarm.Enabled != nil {
		dst.Swarm.Enabled = *o.Swarm.Enabled
	}
	if o.Swarm.MaxLiveMembers != nil {
		dst.Swarm.MaxLiveMembers = *o.Swarm.MaxLiveMembers
	}
	if o.DeliveryCheck != nil {
		dst.DeliveryCheck = *o.DeliveryCheck
	}
	if o.RoutineSuggestions != nil {
		dst.RoutineSuggestions = *o.RoutineSuggestions
	}
	if o.MemoryTidy != nil {
		dst.MemoryTidy = *o.MemoryTidy
	}
	if o.NoticesPerDay != nil {
		dst.NoticesPerDay = *o.NoticesPerDay
	}
	if o.AutoAcceptPerDay != nil {
		dst.AutoAcceptPerDay = *o.AutoAcceptPerDay
	}
	o.applyCheckIn(dst)

	if o.UnattendedTurnLimit != nil {
		dst.UnattendedTurnLimit = *o.UnattendedTurnLimit
	}
	if o.RotationThreshold != nil {
		dst.RotationThreshold = *o.RotationThreshold
	}
	if o.MonthlyTokenLimit != nil {
		dst.MonthlyTokenLimit = *o.MonthlyTokenLimit
	}
	if o.MonthlyUSDLimit != nil {
		dst.MonthlyUSDLimit = *o.MonthlyUSDLimit
	}
	if o.HoldTimeout != nil {
		dst.HoldTimeout = *o.HoldTimeout
	}
	if o.ApprovalTimeout != nil {
		dst.ApprovalTimeout = *o.ApprovalTimeout
	}
	if o.MaxProposals != nil {
		dst.MaxProposals = *o.MaxProposals
	}
	if o.TriageTimeout != nil {
		dst.TriageTimeout = *o.TriageTimeout
	}
	if o.MaxActiveInstances != nil {
		dst.MaxActiveInstances = *o.MaxActiveInstances
	}
	if o.RepeatLimit != nil {
		dst.RepeatLimit = *o.RepeatLimit
	}
}

func (o AlwaysOnOverlay) applyCheckIn(dst *AlwaysOnConfig) {
	if o.CheckInTools != nil {
		dst.CheckInTools = *o.CheckInTools
	}
	if o.CheckInMaxToolCalls != nil {
		dst.CheckInMaxToolCalls = *o.CheckInMaxToolCalls
	}
	if o.CheckInMaxWriteCalls != nil {
		dst.CheckInMaxWriteCalls = *o.CheckInMaxWriteCalls
	}
	if o.CheckInAuditRetention != nil {
		dst.CheckInAuditRetention = *o.CheckInAuditRetention
	}
}

func DefaultAlwaysOnConfig() AlwaysOnConfig {
	return AlwaysOnConfig{
		Move:                  AlwaysOnMoveConfig{MaxPayloadBytes: 16 << 20, PhaseTimeout: 10 * time.Minute},
		Swarm:                 AlwaysOnSwarmConfig{Enabled: true, MaxLiveMembers: 4},
		DeliveryCheck:         true,
		RoutineSuggestions:    true,
		MemoryTidy:            true,
		NoticesPerDay:         6,
		AutoAcceptPerDay:      20,
		CheckInTools:          checkInToolsEnabled,
		CheckInMaxToolCalls:   25,
		CheckInMaxWriteCalls:  5,
		CheckInAuditRetention: 720 * time.Hour,
		UnattendedTurnLimit:   300,
		RotationThreshold:     0.8,
		MaxActiveInstances:    10,
		RepeatLimit:           4,
		HoldTimeout:           72 * time.Hour,
		ApprovalTimeout:       12 * time.Hour,
		MaxProposals:          2,
		TriageTimeout:         10 * time.Minute,
	}
}

const checkInToolsEnabled = "enabled"
