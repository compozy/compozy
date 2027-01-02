package store

import "time"

// NoticePush identifies one decision or a summary with a fixed count per phone.
type NoticePush struct {
	ID, CollapseID, InstanceID, ProfileID, WorkspaceID, SessionID string
	Kind, Title, Body, EventID                                    string
	Urgent, Muted                                                 bool
	Recipients                                                    map[string]int
	CreatedAt, ClaimedAt                                          time.Time
}
