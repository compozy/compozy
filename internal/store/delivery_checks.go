package store

import "time"

// DeliveryCheck identifies one request across rotations and interrupted turns.
type DeliveryCheck struct {
	OriginSessionID, RequestID               string
	Gap, NextAction, EvidenceJSON            string
	State, CheckedTurnID                     string
	CorrectionSessionID, CorrectionMessageID string
	UpdatedAt, PublishedAt                   int64
}

func (c DeliveryCheck) CorrectionID() string { return "check:" + c.OriginSessionID + ":" + c.RequestID }

func (c DeliveryCheck) ReportSourceKey() string {
	return "turn:delivery:" + c.OriginSessionID + ":" + c.CheckedTurnID
}

type DeliveryMain struct {
	InstanceID, SessionID, ProfileID, WorkspaceID string
	Active                                        bool
	ActChild, ChildArchived                       bool
}

type DeliveryTransition struct {
	Before, After DeliveryCheck
	Since         time.Time
	Previous      *SessionInputQueueEntry
	Input         *SessionInputQueueInsert
}
