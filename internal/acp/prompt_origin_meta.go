package acp

import (
	"strings"
	"unicode"

	"github.com/compozy/compozy/internal/store"
)

const (
	PromptOriginKindSession   = "session"
	PromptOriginKindOperator  = "operator"
	PromptOriginKindComponent = store.SessionInputOriginKindComponent
)
const MaxSessionMessageHops = 8

// MaxPromptOriginInReplyToLength bounds the message id an explicit reply may reference.
const MaxPromptOriginInReplyToLength = 200

type PromptOriginMeta struct {
	Provenance       string `json:"provenance,omitempty"`
	Kind             string `json:"kind"`
	SessionID        string `json:"session_id"`
	WorkspaceID      string `json:"workspace_id"`
	AgentName        string `json:"agent_name,omitempty"`
	TitleAtSend      string `json:"title_at_send,omitempty"`
	Hop              int    `json:"hop"`
	AfterTurnOnly    bool   `json:"after_turn_only,omitempty"`
	NotifyOnComplete bool   `json:"notify_on_complete,omitempty"`
	ReplyWatchID     string `json:"reply_watch_id,omitempty"`
	// InReplyTo is the message id this send answers; it threads the reply for the receiver.
	InReplyTo string `json:"in_reply_to,omitempty"`
}

func (m PromptOriginMeta) Normalize() PromptOriginMeta {
	m.Kind = strings.TrimSpace(m.Kind)
	m.Provenance = strings.TrimSpace(m.Provenance)
	m.SessionID = strings.TrimSpace(m.SessionID)
	m.WorkspaceID = strings.TrimSpace(m.WorkspaceID)
	m.AgentName = strings.TrimSpace(m.AgentName)
	m.TitleAtSend = strings.Join(strings.Fields(m.TitleAtSend), " ")
	title := []rune(m.TitleAtSend)
	if len(title) > 200 {
		m.TitleAtSend = string(title[:200])
	}
	m.ReplyWatchID = strings.TrimSpace(m.ReplyWatchID)
	m.InReplyTo = strings.TrimSpace(m.InReplyTo)
	return m
}

func (m PromptOriginMeta) IsZero() bool { return m.Normalize() == (PromptOriginMeta{}) }

func (m *PromptOriginMeta) IsSessionMessage() bool {
	return m != nil && m.Kind == PromptOriginKindSession
}

func (m *PromptOriginMeta) IsComponent() bool {
	return m != nil && m.Kind == PromptOriginKindComponent
}

func (m PromptOriginMeta) Validate() error {
	m = m.Normalize()
	if m.Kind == PromptOriginKindOperator {
		if m != (PromptOriginMeta{Kind: PromptOriginKindOperator}) {
			return invalidPromptMetadata("acp: operator prompt origin cannot include session metadata")
		}
		return nil
	}
	if m.IsComponent() {
		id, prefixed := strings.CutPrefix(m.Provenance, "component:ext.")
		if !prefixed || id == "" || m.SessionID != "" || m.Hop != 0 ||
			m.AfterTurnOnly || m.NotifyOnComplete || m.ReplyWatchID != "" || m.InReplyTo != "" {
			return invalidPromptMetadata("acp: component prompt provenance is invalid")
		}
		return nil
	}
	// An empty origin workspace is a User-scope sender (USW BR-1).
	if m.Kind != PromptOriginKindSession || m.SessionID == "" {
		return invalidPromptMetadata("acp: session prompt origin identity is incomplete")
	}
	if m.Hop < 1 || m.Hop > MaxSessionMessageHops {
		return invalidPromptMetadata("acp: session prompt origin hop must be between 1 and 8")
	}
	return ValidatePromptOriginInReplyTo(m.InReplyTo)
}

// ValidatePromptOriginInReplyTo accepts an empty value or one bounded message id without whitespace.
func ValidatePromptOriginInReplyTo(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if len(value) > MaxPromptOriginInReplyToLength {
		return invalidPromptMetadata("acp: in_reply_to must be at most 200 bytes")
	}
	if strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return invalidPromptMetadata("acp: in_reply_to must not contain whitespace or control characters")
	}
	return nil
}

func ClonePromptOriginMeta(m *PromptOriginMeta) *PromptOriginMeta {
	if m == nil {
		return nil
	}
	cloned := m.Normalize()
	if cloned.IsZero() {
		return nil
	}
	return &cloned
}
