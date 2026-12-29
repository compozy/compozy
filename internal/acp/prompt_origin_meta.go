package acp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

const (
	PromptOriginKindSession          = "session"
	PromptOriginKindOperator         = "operator"
	PromptOriginKindComponent        = store.SessionInputOriginKindComponent
	PromptOriginKindExtension        = store.SessionInputOriginKindExtension
	ExtensionPromptProvenancePattern = `^extension:([A-Za-z0-9][A-Za-z0-9._-]{0,127}|sha256:[a-f0-9]{64})$`
)

// MaxSessionMessageHops bounds stored metadata even when a new daemon uses a lower forwarding limit.
const MaxSessionMessageHops = config.MaxSessionMessageHops

// MaxPromptOriginInReplyToLength bounds the message id an explicit reply may reference.
const MaxPromptOriginInReplyToLength = 200

type PromptOriginMeta struct {
	// DeliveryMessageID comes from the admission or queue row for the provider header only.
	DeliveryMessageID string `json:"-"`
	ComputerID        string `json:"computer_id,omitempty"`
	ComputerName      string `json:"computer_name,omitempty"`
	ProfileID         string `json:"profile_id,omitempty"`
	// InvocationSessionID charges an extension notice to its triggering session without making it a reply target.
	InvocationSessionID string `json:"invocation_session_id,omitempty"`
	Provenance          string `json:"provenance,omitempty"`
	Kind                string `json:"kind"`
	SessionID           string `json:"session_id"`
	SenderTurnID        string `json:"sender_turn_id,omitempty"`
	WorkspaceID         string `json:"workspace_id"`
	AgentName           string `json:"agent_name,omitempty"`
	TitleAtSend         string `json:"title_at_send,omitempty"`
	Hop                 int    `json:"hop"`
	AfterTurnOnly       bool   `json:"after_turn_only,omitempty"`
	NotifyOnComplete    bool   `json:"notify_on_complete,omitempty"`
	ReplyWatchID        string `json:"reply_watch_id,omitempty"`
	// InReplyTo is the message id this send answers; it threads the reply for the receiver.
	InReplyTo string `json:"in_reply_to,omitempty"`
}

var extensionPromptProvenance = regexp.MustCompile(ExtensionPromptProvenancePattern)

// ExtensionPromptOrigin keeps non-identifier manifest names out of public events and provider headers.
func ExtensionPromptOrigin(name string) *PromptOriginMeta {
	name = strings.TrimSpace(name)
	provenance := "extension:" + name
	if strings.Contains(name, ":") || !extensionPromptProvenance.MatchString(provenance) {
		provenance = fmt.Sprintf("extension:sha256:%x", sha256.Sum256([]byte(name)))
	}
	return &PromptOriginMeta{Kind: PromptOriginKindExtension, Provenance: provenance}
}

func (m *PromptOriginMeta) IsExtension() bool {
	return m != nil && m.Kind == PromptOriginKindExtension
}

// DeliverySessionID identifies the session whose sending limits apply. Only a session message is replyable.
func (m *PromptOriginMeta) DeliverySessionID() string {
	switch {
	case m.IsSessionMessage():
		return m.SessionID
	case m.IsExtension():
		return m.InvocationSessionID
	default:
		return ""
	}
}

// DisplayOrigin omits the internal delivery policy of an extension notice.
func (m *PromptOriginMeta) DisplayOrigin() *PromptOriginMeta {
	if m.IsExtension() {
		return &PromptOriginMeta{Kind: m.Kind, Provenance: m.Provenance}
	}
	return m
}

// MarshalJSON keeps extension delivery policy separate from the session sender fields.
func (m PromptOriginMeta) MarshalJSON() ([]byte, error) {
	if m.IsExtension() {
		return json.Marshal(struct {
			Kind                string `json:"kind"`
			Provenance          string `json:"provenance"`
			InvocationSessionID string `json:"invocation_session_id,omitempty"`
			Hop                 int    `json:"hop,omitempty"`
			AfterTurnOnly       bool   `json:"after_turn_only,omitempty"`
		}{m.Kind, m.Provenance, m.InvocationSessionID, m.Hop, m.AfterTurnOnly})
	}
	type origin PromptOriginMeta
	return json.Marshal(origin(m))
}

func (m PromptOriginMeta) Normalize() PromptOriginMeta {
	m.Kind = strings.TrimSpace(m.Kind)
	m.InvocationSessionID = strings.TrimSpace(m.InvocationSessionID)
	m.Provenance = strings.TrimSpace(m.Provenance)
	m.SessionID = strings.TrimSpace(m.SessionID)
	m.SenderTurnID = strings.TrimSpace(m.SenderTurnID)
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
	if m.IsExtension() {
		return m.validateExtension()
	}
	if m.InvocationSessionID != "" {
		return invalidPromptMetadata("acp: only extension notices have an invocation session")
	}
	if m.IsComponent() {
		id, prefixed := strings.CutPrefix(m.Provenance, "component:ext.")
		if !prefixed || id == "" || m.SessionID != "" || m.SenderTurnID != "" || m.Hop != 0 ||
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
		return invalidPromptMetadata(
			fmt.Sprintf("acp: session prompt origin hop must be between 1 and %d", MaxSessionMessageHops),
		)
	}
	return ValidatePromptOriginInReplyTo(m.InReplyTo)
}

func (m PromptOriginMeta) validateExtension() error {
	allowed := PromptOriginMeta{
		Kind: PromptOriginKindExtension, Provenance: m.Provenance,
		InvocationSessionID: m.InvocationSessionID, Hop: m.Hop, AfterTurnOnly: m.AfterTurnOnly,
	}
	if !extensionPromptProvenance.MatchString(m.Provenance) || m.Hop < 0 || m.Hop > MaxSessionMessageHops ||
		(m.InvocationSessionID != "" && m.Hop == 0) || (m.AfterTurnOnly && m.InvocationSessionID == "") ||
		m != allowed {
		return invalidPromptMetadata("acp: extension prompt provenance is invalid")
	}
	return nil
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
