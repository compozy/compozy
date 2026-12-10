package cmdpalette

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/transcriptblock"
)

type ViewSurface string

const (
	ViewSurfacePalette    ViewSurface = "cmd_palette"
	ViewSurfaceTranscript ViewSurface = "transcript"
)

type ViewOwnerKind string

const (
	ViewOwnerPaletteClient   ViewOwnerKind = "palette_client"
	ViewOwnerTranscriptBlock ViewOwnerKind = "transcript_block"
)

type ViewSessionOwner struct {
	Kind      ViewOwnerKind
	SessionID string
	BlockID   string
}

// ViewOpenRequest is the extension-facing view/open request.
type ViewOpenRequest struct {
	ViewSession string          `json:"view_session"`
	View        string          `json:"view"`
	ProfileLens ProfileLens     `json:"profile_lens"`
	Workspace   WorkspaceID     `json:"workspace"`
	Client      ClientID        `json:"client"`
	Args        map[string]any  `json:"args,omitempty"`
	Surface     ViewSurface     `json:"surface,omitempty"`
	Component   string          `json:"component,omitempty"`
	Props       json.RawMessage `json:"props,omitempty"`
	BlockID     string          `json:"block_id,omitempty"`
	SessionID   string          `json:"session_id,omitempty"`
}

// ViewEvent is the extension-facing view/event request.
type ViewEvent struct {
	ViewSession  string        `json:"view_session"`
	Handler      string        `json:"handler"`
	Args         []any         `json:"args,omitempty"`
	Revision     string        `json:"revision"`
	Seq          int64         `json:"seq"`
	Generation   uint64        `json:"generation"`
	AckEffects   []string      `json:"ack_effects,omitempty"`
	EffectResult *EffectResult `json:"effect_result,omitempty"`
}

// EffectResult correlates a host effect result with the originating effect.
type EffectResult struct {
	EffectID string          `json:"effect_id"`
	Payload  json.RawMessage `json:"payload,omitempty"`
}

// ViewFrame is one full or incremental programmable-view render.
type ViewFrame struct {
	ViewSession string                 `json:"view_session"`
	Revision    string                 `json:"revision"`
	InReplyTo   int64                  `json:"in_reply_to,omitempty"`
	Generation  uint64                 `json:"generation"`
	Payload     *ViewPayload           `json:"payload,omitempty"`
	Block       *transcriptblock.Block `json:"block,omitempty"`
	Patch       *ViewPatch             `json:"patch,omitempty"`
	Effects     []Effect               `json:"effects,omitempty"`
	Handlers    []string               `json:"handlers"`

	transcriptExtension string
	patchedBlock        *transcriptblock.Block
}

// ViewCloseRequest is the extension-facing view/close request.
type ViewCloseRequest struct {
	ViewSession string      `json:"view_session"`
	ProfileLens ProfileLens `json:"profile_lens"`
	Reason      string      `json:"reason,omitempty"`
}

// SessionToken carries the proof and expected owner for a view session operation.
type SessionToken struct {
	ViewSession     string           `json:"view_session"`
	StreamToken     string           `json:"stream_token,omitempty"`
	AttachmentToken string           `json:"-"`
	LiveToken       string           `json:"-"`
	Owner           ViewSessionOwner `json:"-"`
	Extension       string           `json:"-"`
}

// ViewSessionOpenRequest is the authenticated host request to create a session.
type ViewSessionOpenRequest struct {
	ProfileLens     ProfileLens
	Workspace       WorkspaceID
	Client          ClientID
	AttachmentToken string
	View            string
	Args            map[string]any
	Surface         ViewSurface
	Owner           ViewSessionOwner
	Extension       string
	Props           json.RawMessage
	Footer          string
}

// ViewSessionOpenResult is returned to the attached client after view/open.
type ViewSessionOpenResult struct {
	ProfileLens ProfileLens  `json:"profile_lens"`
	Token       SessionToken `json:"-"`
	FirstFrame  ViewFrame    `json:"first_frame"`
}

// ViewProgramProvider calls the negotiated view.provider service.
type ViewProgramProvider interface {
	OpenProgram(context.Context, string, ViewOpenRequest) (ViewFrame, uint64, error)
	HandleProgramEvent(context.Context, ProfileLens, WorkspaceID, string, ViewEvent) (*ViewFrame, error)
	CloseProgram(context.Context, ProfileLens, WorkspaceID, string, ViewCloseRequest) error
}
