package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

// SessionMessageReceiptID converts a delivery key to its opaque public ID.
func SessionMessageReceiptID(key string) string {
	digest := sha256.Sum256([]byte(key))
	return "rcpt_" + hex.EncodeToString(digest[:16])
}

// CreatorLimits preserves the maximum authority at admission across a restart.
type CreatorLimits struct {
	Level           string           `json:"level"`
	WorkspaceAccess string           `json:"workspace_access"`
	Tools           *[]string        `json:"tools,omitzero"`
	PathsMode       PermissionIntent `json:"paths_mode,omitempty"`
	Paths           []string         `json:"paths,omitempty"`
}

// SessionStartedBy records attribution independently of lineage.
type SessionStartedBy struct {
	Kind         string `json:"kind,omitempty"`
	ComputerID   string `json:"computer_id,omitempty"`
	ComputerName string `json:"computer_name,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	WorkspaceID  string `json:"workspace_id,omitempty"`
	ProfileID    string `json:"profile_id,omitempty"`
	Title        string `json:"title,omitempty"`
}

const (
	RemoteReplyClosing = "closing"
	RemoteReplySending = "sending"
	RemoteReplyWaiting = "waiting"
)

type RemoteReplyCollector struct {
	// TargetAddress is session:<id> or agent:<profile>/<workspace>/<name> with the resolved profile.
	TargetAddress    string
	Hop              int
	SentAs           string
	ExpiresAt        time.Time
	ID               string
	SenderSessionID  string
	TargetComputerID string
	TargetSessionID  string
	MessageID        string
	RemoteWatchID    string
	State            string
	LastRevision     int64
	CreatedAt        time.Time
}

type RemoteReplyCollectorQuery struct {
	TargetComputerID string
	SenderSessionID  string
	AfterID          string
	Limit            int
}

type RemoteReplyOutbox struct {
	Hop             int
	FromSessionID   string
	FromWorkspaceID string
	FromProfileID   string
	FromAgentName   string
	FromTitle       string
	WatchID         string
	Revision        int64
	Final           bool
	Interim         bool
	Outcome         string
	ReplyText       string
	ReplyTruncated  bool
	CreatedAt       time.Time
}

type SessionMessageReceipt struct {
	Seq                 int64
	ItemID              string
	Kind                string
	CreatedAt           time.Time
	ReceiverSessionID   string
	ReceiverWorkspaceID string
	SenderKind          string
	SenderKey           string `json:"-"`
	SenderComputerID    string
	SenderComputerName  string
	SenderSessionID     string
	SenderWorkspaceID   string
	SenderProfileID     string `json:"-"`
	SenderTitle         string
	SenderAgentName     string
}

type SessionMessageReceiptQuery struct {
	Scope         ReadScope
	AllWorkspaces bool
	WorkspaceIDs  []string
	Since         time.Time
	AfterSeq      int64
	Limit         int
}

// RemoteReplyWatchID scopes a target watch to the computer that issued it.
func RemoteReplyWatchID(computer, watch string) string {
	digest := sha256.Sum256([]byte(computer + "\x00" + watch))
	return "remote-" + hex.EncodeToString(digest[:16])
}

func RemoteReplyWakeID(computer, watch string, revision int64) string {
	return RemoteReplyWatchID(computer, watch) + ":" + strconv.FormatInt(revision, 10)
}

// SessionAnswerReceiptID identifies one wake, including an interim answer.
func SessionAnswerReceiptID(watch string, revision int64) string {
	return SessionMessageReceiptID("ans:" + watch + ":" + strconv.FormatInt(revision, 10))
}

const SessionMessageRetention = 7 * 24 * time.Hour
