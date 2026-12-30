package store

import "time"

// ReminderMember identifies a request without copying user text into the scheduler.
type ReminderMember struct {
	Kind, RequestID, SessionID, ProfileID, WorkspaceID string
}

type RequestReminder struct {
	Silent bool
	ReminderMember
	Step                            int
	DueAt                           time.Time
	EventID                         string
	SessionName, AgentName          string
	RequestTitle, DeliveryRequestID string
}

// ReminderWindow uses the persisted default offsets as the index keys. A live
// settings change only moves the read limits. A committed event ID never changes.
type ReminderWindow struct {
	Now                     time.Time
	FirstLimit, SecondLimit int64
}
