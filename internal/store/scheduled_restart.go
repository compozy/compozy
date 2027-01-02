package store

import "time"

type ScheduledRestart struct {
	ID                          string
	Revision                    int64
	Action                      string
	Targets                     []string
	RequestedBy                 string
	RequestedAt, AskAt          time.Time
	Immediate                   bool
	OperationID, Failure, State string
}

type RestartWork struct {
	SessionID, ProfileID, WorkspaceID, TurnID, Label string
	Claimed                                          bool
}
