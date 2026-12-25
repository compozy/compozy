package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
)

type CheckpointAccess struct {
	DenyFileRead   bool
	CanReadSession func(string) bool
}

type CheckpointConflict struct {
	SessionID string
	Title     string
	State     string
}

// ConversationRewindOptions identifies one durable user message and the
// transcript version the caller observed before requesting a rewind.
type ConversationRewindOptions struct {
	MessageID                 string
	IdempotencyKey            string
	ExpectedEpoch             int64
	ExpectedGeneration        int64
	ExpectedMaxSequence       int64
	RestoreFiles              bool
	StopIfRunning             bool
	ExpectedRestorePlanDigest string
	ExpectedTurnID            string
	Access                    CheckpointAccess
}

// ConversationRewindResult describes the committed transcript cut and the
// fresh runtime session that now owns the retained conversation prefix.
type ConversationRewindResult struct {
	Session           *Session
	TranscriptEpoch   int64
	TargetMessageID   string
	ArchivedFrom      int64
	ArchivedThrough   int64
	ArchivedEvents    int64
	Generation        int64
	MaxSequence       int64
	DraftText         string
	Replayed          bool
	DiscardedTurns    int64
	DiscardedMessages int64
	StoppedActiveTurn bool
	FilesRestored     bool
	RestorePlanDigest string
	RestoredFiles     []sessioncheckpoint.FileChange
}

type conversationRewindIdentity struct {
	SessionID                 string `json:"session_id"`
	MessageID                 string `json:"message_id"`
	ExpectedEpoch             int64  `json:"expected_epoch"`
	ExpectedGeneration        int64  `json:"expected_generation"`
	ExpectedMaxSequence       int64  `json:"expected_max_sequence"`
	RestoreFiles              bool   `json:"restore_files,omitempty"`
	StopIfRunning             bool   `json:"stop_if_running,omitempty"`
	ExpectedRestorePlanDigest string `json:"expected_restore_plan_digest,omitempty"`
	ExpectedTurnID            string `json:"expected_turn_id,omitempty"`
}

type conversationRewindRequest struct {
	sessionID      string
	messageID      string
	idempotencyKey string
	requestHash    string
	options        ConversationRewindOptions
}

func conversationRewindRequestHash(
	sessionID string,
	messageID string,
	opts ConversationRewindOptions,
) (string, error) {
	payload, err := json.Marshal(conversationRewindIdentity{
		SessionID: sessionID, MessageID: messageID, ExpectedEpoch: opts.ExpectedEpoch,
		ExpectedGeneration: opts.ExpectedGeneration, ExpectedMaxSequence: opts.ExpectedMaxSequence,
		RestoreFiles: opts.RestoreFiles, StopIfRunning: opts.StopIfRunning,
		ExpectedRestorePlanDigest: opts.ExpectedRestorePlanDigest, ExpectedTurnID: opts.ExpectedTurnID,
	})
	if err != nil {
		return "", fmt.Errorf("session: marshal conversation rewind identity: %w", err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}
