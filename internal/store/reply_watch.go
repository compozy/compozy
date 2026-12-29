package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	ReplyWatchRoleLocal   = "local"
	ReplyWatchRoleRemote  = "remote"
	ReplyWatchArmed       = "armed"
	ReplyWatchFired       = "fired"
	ReplyWatchDelivered   = "delivered"
	ReplyWatchAbandoned   = "abandoned"
	ReplyOutcomeCompleted = "completed"
	ReplyOutcomeFailed    = "failed"
	ReplyOutcomeCanceled  = "canceled"
	ReplyOutcomeDropped   = "dropped"
	ReplyOutcomeUnknown   = "unknown"
	// ReplyOutcomeExpired reports an armed watch released by its TTL before the target answered.
	ReplyOutcomeExpired = "expired"
)

// DBTX allows registration to join the admission owner's transaction.
type DBTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	PrepareContext(context.Context, string) (*sql.Stmt, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const SessionReplySentEvent = "session_reply_sent"

// ErrReplyAnswerGone retires a pending marker after a clear or rewind removed the answer.
var ErrReplyAnswerGone = errors.New("store: the reply answer is no longer active")

// SessionReplySent identifies the watched input and the assistant message selected for its reply.
type SessionReplySent struct {
	SenderComputerID   string `json:"sender_computer_id,omitempty"`
	SenderComputerName string `json:"sender_computer_name,omitempty"`
	SenderAgentName    string `json:"sender_agent_name,omitempty"`
	WatchID            string `json:"watch_id"`
	MessageID          string `json:"message_id"`
	SenderSessionID    string `json:"sender_session_id"`
	SenderWorkspaceID  string `json:"sender_workspace_id"`
	SenderTitle        string `json:"sender_title"`
	TurnID             string `json:"turn_id"`
	AnswerID           string `json:"answer_id"`
	Outcome            string `json:"outcome"`
	Interim            bool   `json:"interim"`
}

// PendingReplyMarker survives delivery, rearming and sender removal until the ledger commits.
type PendingReplyMarker struct {
	WatchID         string
	TurnID          string
	TargetSessionID string
	Content         string
	FiredAt         time.Time
}

type ReplyWatch struct {
	RequestID         string
	FromWorkspaceID   string
	FromProfileID     string
	FromAgentName     string
	FromTitle         string
	LastRevision      int64
	Role              string
	SenderKey         string `json:"-"`
	ID                string
	WorkspaceID       string
	SenderSessionID   string
	TargetWorkspaceID string
	TargetSessionID   string
	MessageID         string
	AdmissionID       string
	TurnID            string
	QueueEntryID      string
	DeliveredInputID  string
	AbandonReason     string
	Hop               int
	State             string
	Outcome           string
	ReplyText         string
	ReplyTruncated    bool
	CreatedAt         time.Time
	FiredAt           *time.Time
	DeliveredAt       *time.Time
	FollowUpAfter     int64
	InterimWait       string
}

type ReplyWatchRegistration struct {
	RequestID         string
	FromWorkspaceID   string
	FromProfileID     string
	FromAgentName     string
	FromTitle         string
	Role              string
	SenderKey         string `json:"-"`
	WorkspaceID       string
	SenderSessionID   string
	TargetWorkspaceID string
	TargetSessionID   string
	MessageID         string
	AdmissionID       string
	TurnID            string
	QueueEntryID      string
	Hop               int
	CreatedAt         time.Time
}

type ReplyWatchFire struct {
	Marker        *SessionReplySent
	Outcome       string
	Text          string
	Truncated     bool
	TurnID        string
	ExpectedAfter int64
	FollowUpAfter int64
	InterimWait   string
}

// SameRoute limits shared delivery to a single sender and target in their original workspaces.
func (w ReplyWatch) SameRoute(other ReplyWatch) bool {
	return w.Role == other.Role && w.SenderKey == other.SenderKey &&
		w.WorkspaceID == other.WorkspaceID && w.SenderSessionID == other.SenderSessionID &&
		w.TargetWorkspaceID == other.TargetWorkspaceID && w.TargetSessionID == other.TargetSessionID
}

// WakeMessageID is the queue identity for the watch's currently fired delivery.
func (w ReplyWatch) WakeMessageID() string {
	id := "prompt-reply:" + w.ID
	if w.FollowUpAfter > 0 && w.InterimWait == "" {
		id += ":follow-up"
	}
	return id
}

type ReplyWatchFilter struct {
	State           string
	WorkspaceID     string
	SenderSessionID string
	TargetSessionID string
}

type ReplyWatchStore interface {
	InsertReplyWatchTx(context.Context, DBTX, ReplyWatchRegistration) (ReplyWatch, error)
	GetReplyWatch(context.Context, string) (ReplyWatch, error)
	ListReplyWatches(context.Context, ReplyWatchFilter) ([]ReplyWatch, error)
	// ListPendingReplyWatchesBySender reads one sender's armed and fired watches through its index.
	ListPendingReplyWatchesBySender(context.Context, string) ([]ReplyWatch, error)
	ListPendingReplyWatchesByTarget(context.Context, string) ([]ReplyWatch, error)
	BindReplyWatch(context.Context, string, string, string) error
	FireReplyWatch(context.Context, string, ReplyWatchFire) (bool, error)
	ListPendingReplyMarkers(context.Context, string) ([]PendingReplyMarker, error)
	ClearReplyMarker(context.Context, string, string) error
	// SupersedeReplyWatchFollowUps applies the newer watch's completed admission. An empty ID
	// reapplies all completed admissions during recovery.
	SupersedeReplyWatchFollowUps(context.Context, string) error
	DeliverReplyWatch(context.Context, string, SessionInputQueueInsert, bool, ...string) (bool, error)
	AbandonReplyWatch(context.Context, string, string) (bool, error)
	ReplyWatchEvidence(context.Context, ReplyWatch) (SessionPromptAdmission, []SessionInputQueueEntry, error)
	// ReplyWatchByMessage reads the watch armed for one message admitted into a target session.
	ReplyWatchByMessage(context.Context, string, string) (ReplyWatch, bool, error)
}

// ReplyWatchID is stable across admission retries and process restarts.
func ReplyWatchID(target, message string) string {
	digest := sha256.Sum256([]byte(target + "\x00" + message))
	return fmt.Sprintf("rw-%x", digest[:8])
}
