package agentinstance

import (
	"errors"
	"time"
)

const instanceStatePaused = "paused"

var (
	ErrWorkspaceAccessDenied       = errors.New("workspace_access_denied")
	ErrSessionNotRoot              = errors.New("session_not_root")
	ErrInstanceMoving              = errors.New("instance_moving")
	ErrInstanceMoved               = errors.New("instance_moved")
	ErrPaused                      = errors.New("agent_instance_paused")
	ErrLimit                       = errors.New("agent_instance_limit")
	ErrConflict                    = errors.New("agent_instance_conflict")
	ErrExists                      = errors.New("agent_instance_exists")
	ErrStarting                    = errors.New("agent_instance_starting")
	ErrForbidden                   = errors.New("agent_instance_forbidden")
	ErrDepth                       = errors.New("agent_instance_depth")
	ErrNotAlwaysOn                 = errors.New("agent_not_always_on")
	ErrDefinitionMissing           = errors.New("agent_definition_missing")
	ErrNotFound                    = errors.New("agent_instance_not_found")
	ErrScopeMismatch               = errors.New("session_scope_mismatch")
	ErrBudgetHistoryUncertain      = errors.New("agent_instance_budget_history_uncertain")
	ErrDailyBudgetUsageUnavailable = errors.New("cannot establish an accurate daily budget total")
	// ErrSkillAutoApproveOperatorOnly refuses turning skill auto-approve on for anyone but an operator.
	ErrSkillAutoApproveOperatorOnly = errors.New("skill_auto_approve_operator_only")
)

type Instance struct {
	OwnerGeneration     int64
	MovedToComputerID   string
	MovedToComputerName string
	MoveID              string
	FollowUpsEnabled    bool
	AutoMemoryEnabled   bool
	ID                  string
	ProfileID           string
	AgentName           string
	WorkspaceID         string
	State               string
	PauseReason         string
	MainSessionID       string
	GrantCeiling        string
	PermissionCeiling   string
	CreatorLimits       string `json:"-"`
	ChecksEnabled       bool
	// SkillAutoApprove is the operator-only per-instance skill auto-approve toggle (off by default).
	SkillAutoApprove bool
	Depth            int
	CreatedByKind    string
	CreatedByID      string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	ArchivedAt       *time.Time
}

type Occurrence struct {
	ReadAudit
	Preview                         bool
	PreviewProposals                []PreviewProposal
	PreviewSummary                  *CheckSummary
	ToolCalls                       []CheckInToolCall
	State, Result, Reason, ReportID string
}

// MoveError protects the current owner, including an archived source that still has a pause reason.
func MoveError(pauseReason, movedToComputerID string) error {
	if movedToComputerID != "" {
		return ErrInstanceMoved
	}
	if pauseReason == "moving" || pauseReason == "arriving" {
		return ErrInstanceMoving
	}
	return nil
}
