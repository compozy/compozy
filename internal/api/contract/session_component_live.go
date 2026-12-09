package contract

import "github.com/compozy/compozy/internal/cmdpalette"

const SessionComponentLiveTokenHeader = "X-Compozy-Live-Token" // #nosec G101 -- public header name.

type OpenSessionComponentLiveResponse struct {
	ViewSession string               `json:"view_session"`
	StreamToken string               `json:"stream_token"`
	LiveToken   string               `json:"live_token"`
	FirstFrame  cmdpalette.ViewFrame `json:"first_frame"`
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
