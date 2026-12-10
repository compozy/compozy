package contract

import "time"

type ComputerMoveLocationPayload struct {
	ComputerID   string `json:"computer_id"`
	ComputerName string `json:"computer_name"`
	SessionID    string `json:"session_id"`
}

type ComputerMoveWorktreePayload struct {
	Disposition string `json:"disposition"`
	Reason      string `json:"reason,omitempty"`
}

type ComputerMoveWriterPayload struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command,omitempty"`
}

type ComputerMoveWritersPayload struct {
	Revision  int64                       `json:"revision"`
	Current   []ComputerMoveWriterPayload `json:"current"`
	Confirmed []ComputerMoveWriterPayload `json:"confirmed"`
}

type ComputerMoveErrorPayload struct {
	Code           string                      `json:"code"`
	Message        string                      `json:"message"`
	StoppedWriters []ComputerMoveWriterPayload `json:"stopped_writers,omitempty"`
}

type ComputerMovePayload struct {
	MoveID        string                       `json:"move_id"`
	Role          string                       `json:"role"`
	Phase         string                       `json:"phase"`
	PendingReason string                       `json:"pending_reason,omitempty"`
	Writers       *ComputerMoveWritersPayload  `json:"writers,omitempty"`
	PrepareStep   string                       `json:"prepare_step,omitempty"`
	DeadlineAt    *time.Time                   `json:"deadline_at,omitempty"`
	Generation    int64                        `json:"generation"`
	Source        ComputerMoveLocationPayload  `json:"source"`
	Target        ComputerMoveLocationPayload  `json:"target"`
	Worktree      *ComputerMoveWorktreePayload `json:"worktree,omitempty"`
	RetainedUntil *time.Time                   `json:"retained_until,omitempty"`
	Error         *ComputerMoveErrorPayload    `json:"error,omitempty"`
	UpdatedAt     time.Time                    `json:"updated_at"`
}

type ComputerMoveRequestComputerPayload struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type ComputerMoveRequestPayload struct {
	RequestID          string                              `json:"request_id"`
	Computer           *ComputerMoveRequestComputerPayload `json:"computer,omitempty"`
	Reason             string                              `json:"reason"`
	ContinuationPrompt string                              `json:"continuation_prompt"`
	Status             string                              `json:"status"`
	MoveID             string                              `json:"move_id,omitempty"`
	CreatedAt          time.Time                           `json:"created_at"`
}
