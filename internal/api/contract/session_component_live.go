package contract

import (
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/transcriptblock"
)

const SessionComponentLiveTokenHeader = "X-Compozy-Live-Token" // #nosec G101 -- public header name.

type OpenSessionComponentLiveResponse struct {
	ViewSession string                    `json:"view_session"`
	StreamToken string                    `json:"stream_token"`
	LiveToken   string                    `json:"live_token"`
	FirstFrame  SessionComponentLiveFrame `json:"first_frame"`
}

type SessionComponentLiveFrame struct {
	ViewSession        string                 `json:"view_session"`
	Revision           string                 `json:"revision"`
	InReplyTo          int64                  `json:"in_reply_to,omitempty"`
	Generation         uint64                 `json:"generation"`
	Block              *transcriptblock.Block `json:"block,omitempty"`
	Patch              *cmdpalette.ViewPatch  `json:"patch,omitempty"`
	Effects            []cmdpalette.Effect    `json:"effects,omitempty"`
	Handlers           []string               `json:"handlers"`
	AvailableActionIDs []string               `json:"available_action_ids"`
}

type SessionComponentLiveEventRequest struct {
	Handler      string                   `json:"handler"`
	Args         []any                    `json:"args,omitempty"`
	Revision     string                   `json:"revision"`
	Seq          int64                    `json:"seq"`
	AckEffects   []string                 `json:"ack_effects,omitempty"`
	EffectResult *cmdpalette.EffectResult `json:"effect_result,omitempty"`
}

type SessionComponentLiveEventResponse struct {
	Accepted bool `json:"accepted"`
}

type CloseSessionComponentLiveResponse struct {
	Closed bool `json:"closed"`
}

type SessionComponentLiveClosedEvent struct {
	Reason string `json:"reason"`
}
