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

// SessionStartedBy records attribution independently of lineage.
type SessionStartedBy struct {
	Kind         string
	ComputerID   string
	ComputerName string
	SessionID    string
	WorkspaceID  string
	ProfileID    string
	Title        string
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

// SessionAnswerReceiptID identifies one wake, including an interim answer.
func SessionAnswerReceiptID(watch string, revision int64) string {
	return SessionMessageReceiptID("ans:" + watch + ":" + strconv.FormatInt(revision, 10))
}

const SessionMessageRetention = 7 * 24 * time.Hour
