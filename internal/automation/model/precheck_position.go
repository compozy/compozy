package model

import (
	"errors"
	"time"
)

var ErrPositionChanged = errors.New("automation: the source position changed")
var ErrDiscardedEventNotFound = errors.New("automation: discarded event not found")

type Position struct {
	OwnerKind, OwnerID, ChangeKey, RefDigest                        string
	Generation                                                      int64
	State, PendingState, PendingItems, PendingRunID, PendingReceipt string
	LastCheckedAt, LastChangedAt, NextCheckAt                       string
	FailureStreak                                                   int64
	LastErrorCode                                                   string
}

type DiscardedEvent struct {
	ID, JobID, TriggerID, Title, Summary, ReplayRunID string
	RuleIndex                                         int
	At                                                time.Time
	FailedRule                                        string
	DeliveryID, ContentDigest, Routing                string `json:"-"`
	Payload                                           []byte `json:"-"`
}

type PositionUpdate struct {
	Before, After                    Position
	Discards                         []DiscardedEvent
	NoticeID, ProfileID, WorkspaceID string
}
