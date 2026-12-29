package contract

import (
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	RemoteAgentReachPath = RemotePath + "/agent-reach"
	RemoteRepliesPath    = RemotePath + "/replies"
	RemoteReplyPollPath  = RemoteRepliesPath + "/poll"
	RemoteReplyAckPath   = RemoteRepliesPath + "/ack"
	RemoteReplyFindPath  = RemoteRepliesPath + "/find"
	SessionMessagesPath  = "/api/sessions/messages"
	SessionMessageEvent  = "session.message"
)

type AgentReachResponse remoteproto.AgentReach

type RemoteReplyPollRequest struct {
	Request       RemoteReplyPollInput `json:"request"`
	ComputerProof string               `json:"computer_proof,omitempty"`
}

type RemoteReplyPollInput struct {
	Nonce   string                    `json:"nonce"`
	Cursors []remoteproto.ReplyCursor `json:"cursors"`
}

type RemoteReplyPollResponse remoteproto.ReplyPage

type RemoteReplyFindRequest struct {
	Request       RemoteReplyFindInput `json:"request"`
	ComputerProof string               `json:"computer_proof,omitempty"`
}

type RemoteReplyFindInput struct {
	Nonce     string `json:"nonce"`
	RequestID string `json:"request_id"`
}

type RemoteReplyFindResponse remoteproto.FoundWatch

type RemoteReplyAckRequest struct {
	Request       RemoteReplyAckInput `json:"request"`
	ComputerProof string              `json:"computer_proof,omitempty"`
}

type RemoteReplyAckInput struct {
	Nonce    string `json:"nonce"`
	WatchID  string `json:"watch_id"`
	Revision int64  `json:"revision"`
}

// SessionStartedBy contains only Hidden when the viewer cannot read the creator.
type SessionStartedBy struct {
	Kind         string `json:"kind,omitempty"`
	Hidden       bool   `json:"hidden,omitempty"`
	ComputerID   string `json:"computer_id,omitempty"`
	ComputerName string `json:"computer_name,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	WorkspaceID  string `json:"workspace_id,omitempty"`
	ProfileID    string `json:"profile_id,omitempty"`
	Title        string `json:"title,omitempty"`
}

type SessionMessageSender struct {
	Hidden       bool   `json:"hidden,omitempty"`
	Kind         string `json:"kind,omitempty"`
	ComputerID   string `json:"computer_id,omitempty"`
	ComputerName string `json:"computer_name,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	WorkspaceID  string `json:"workspace_id,omitempty"`
	Title        string `json:"title,omitempty"`
	AgentName    string `json:"agent_name,omitempty"`
}

type SessionMessageReceiver struct {
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id"`
}

// SessionMessagePayload is also the data for a session.message event.
type SessionMessagePayload struct {
	ID        string                 `json:"id"`
	Kind      string                 `json:"kind"`
	CreatedAt time.Time              `json:"created_at"`
	From      SessionMessageSender   `json:"from"`
	To        SessionMessageReceiver `json:"to"`
}

type SessionMessagesResponse struct {
	Messages   []SessionMessagePayload `json:"messages"`
	NextCursor string                  `json:"next_cursor"`
}
