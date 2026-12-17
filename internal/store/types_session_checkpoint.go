package store

import "time"

type SessionCheckpoint struct {
	MessageID         string
	TurnID            string
	Sequence          int64
	DraftText         string
	AttachmentCount   int64
	CheckpointIndex   int64
	FileState         string
	UnavailableReason string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}
