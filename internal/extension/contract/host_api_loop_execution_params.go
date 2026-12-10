package contract

import (
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
)

// LoopExecutionsParams filters executions within the extension instance's profile.
type LoopExecutionsParams struct {
	WorkspaceID string           `json:"workspace_id,omitempty"`
	RunID       string           `json:"run_id,omitempty"`
	NodeID      string           `json:"node_id,omitempty"`
	Kind        []execution.Kind `json:"kind,omitempty"`
	Status      execution.Status `json:"status,omitempty"`
	EndedSince  *time.Time       `json:"ended_since,omitempty"`
	Cursor      string           `json:"cursor,omitempty"`
	Limit       int              `json:"limit,omitempty"`
}

// LoopExecutionParams identifies an execution and its owning Loop run.
type LoopExecutionParams struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	RunID       string `json:"run_id"`
	ExecutionID string `json:"execution_id"`
}

// LoopExecutionResultParams reads an exact byte page from an execution result.
type LoopExecutionResultParams struct {
	LoopExecutionParams
	Offset int64 `json:"offset,omitempty"`
	Limit  int64 `json:"limit,omitempty"`
}
