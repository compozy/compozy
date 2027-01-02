package contract

import "github.com/compozy/compozy/internal/instancemove"

type AgentInstanceMoveRequest struct {
	TargetComputerID  string `json:"target_computer_id"`
	TargetProfileID   string `json:"target_profile_id,omitempty"`
	TargetWorkspaceID string `json:"target_workspace_id,omitempty"`
}

// AgentInstanceMoveResponse contains the public plan and progress of one move.
// Missing identifies connections to establish again. Stays and Missing never contain secret values.
// A definition blocker identifies the file and describes the difference without file contents.
type AgentInstanceMoveResponse struct {
	MoveID            string                `json:"move_id"`
	InstanceID        string                `json:"instance_id"`
	AgentName         string                `json:"agent_name"`
	Source            instancemove.Endpoint `json:"source"`
	Target            instancemove.Endpoint `json:"target"`
	Generation        int64                 `json:"generation"`
	CopyAt            string                `json:"copy_at,omitempty"`
	Role              string                `json:"role"`
	Phase             string                `json:"phase"`
	Eligible          bool                  `json:"eligible"`
	CanCancel         bool                  `json:"can_cancel"`
	CanRetry          bool                  `json:"can_retry"`
	CanRestore        bool                  `json:"can_restore"`
	OwnerComputerID   string                `json:"owner_computer_id,omitempty"`
	OwnerComputerName string                `json:"owner_computer_name,omitempty"`
	ErrorCode         string                `json:"error_code,omitempty"`
	Usage             *instancemove.Usage   `json:"usage,omitempty"`
	Moves             []instancemove.Item   `json:"moves"`
	Missing           []instancemove.Item   `json:"missing"`
	Stays             []instancemove.Item   `json:"stays"`
	Blockers          []instancemove.Item   `json:"blockers"`
}
