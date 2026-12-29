package remoteproto

type ReplyIdentity string

const (
	ReplyIdentityComputer ReplyIdentity = "computer"
	ReplyIdentityDevice   ReplyIdentity = "device"
)

// ReplyRoute selects the identity that sent the first message.
type ReplyRoute struct {
	Computer ComputerID
	SentAs   ReplyIdentity
}

type FoundWatch struct {
	Found     bool   `json:"found"`
	WatchID   string `json:"watch_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

type ReplyPage struct {
	Replies []RemoteReply `json:"replies"`
	Closed  []ClosedWatch `json:"closed"`
}

type ClosedWatch struct {
	WatchID string `json:"watch_id"`
	Reason  string `json:"reason"`
}

type ReplyCursor struct {
	WatchID      string `json:"watch_id"`
	LastRevision int64  `json:"last_revision"`
}

type ReplySource struct {
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id"`
	ProfileID   string `json:"profile_id"`
	AgentName   string `json:"agent_name"`
	Title       string `json:"title"`
}

type RemoteReply struct {
	Hop       int         `json:"hop"`
	From      ReplySource `json:"from"`
	WatchID   string      `json:"watch_id"`
	Revision  int64       `json:"revision"`
	Final     bool        `json:"final"`
	Outcome   string      `json:"outcome"`
	Text      string      `json:"text"`
	Truncated bool        `json:"truncated"`
	Interim   bool        `json:"interim"`
}
