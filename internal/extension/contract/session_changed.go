package contract

import (
	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
)

// SessionChangedNotification is the latest committed snapshot for an annotated session.
type SessionChangedNotification struct {
	Restart           *session.RestartStatus               `json:"restart,omitempty"`
	SessionID         string                               `json:"session_id"`
	WorkspaceID       string                               `json:"workspace_id,omitempty"`
	Revision          int64                                `json:"revision"`
	Annotation        apicontract.SessionAnnotationPayload `json:"annotation"`
	Runtime           apicontract.SessionRuntimePayload    `json:"runtime"`
	Activity          string                               `json:"activity"`
	Turn              *session.ExtensionSessionTurn        `json:"turn,omitempty"`
	StoppedBy         string                               `json:"stopped_by,omitempty"`
	StopSeq           int64                                `json:"stop_seq"`
	Released          bool                                 `json:"released"`
	Archived          bool                                 `json:"archived"`
	Deleted           bool                                 `json:"deleted"`
	Pending           SessionChangePending                 `json:"pending"`
	LastProviderError string                               `json:"last_provider_error,omitempty"`
}

type SessionChangePending struct {
	Questions int `json:"questions"`
	Approvals int `json:"approvals"`
}
