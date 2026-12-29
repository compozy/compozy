package store

import (
	"encoding/json"
	"strings"
)

// Session input origin classes rank queued input for dispatch: human operator
// input first, then input sent by another session, then daemon-owned wakes.
const (
	SessionInputOriginClassHuman     = "human"
	SessionInputOriginClassAgent     = "agent"
	SessionInputOriginClassSynthetic = "synthetic"
)

const (
	sessionInputOriginKindSession   = "session"
	SessionInputOriginKindExtension = "extension"
)

// ExtensionPromptActor scopes receipts and steer replacement to the bound
// extension and its optional invoking session. It never identifies a reply target.
func ExtensionPromptActor(provenance, invocationSessionID string) string {
	provenance = strings.TrimSpace(provenance)
	if sender := strings.TrimSpace(invocationSessionID); sender != "" {
		return provenance + ":session:" + sender
	}
	return provenance
}

// SessionInputOriginClassFor derives dispatch priority and the sender key
// used to supersede steers. Extension notices have synthetic priority and
// their own key so they cannot replace operator or peer guidance.
func SessionInputOriginClassFor(ownerKind string, origin json.RawMessage) (class, senderKey string) {
	if strings.TrimSpace(ownerKind) != "" {
		return SessionInputOriginClassSynthetic, ""
	}
	if len(origin) == 0 {
		return SessionInputOriginClassHuman, ""
	}
	var decoded struct {
		Kind                string `json:"kind"`
		SessionID           string `json:"session_id"`
		Provenance          string `json:"provenance"`
		InvocationSessionID string `json:"invocation_session_id"`
	}
	if err := json.Unmarshal(origin, &decoded); err != nil {
		return SessionInputOriginClassHuman, ""
	}
	switch strings.TrimSpace(decoded.Kind) {
	case SessionInputOriginKindExtension:
		return SessionInputOriginClassSynthetic, ExtensionPromptActor(decoded.Provenance, decoded.InvocationSessionID)
	case sessionInputOriginKindSession:
		return SessionInputOriginClassAgent, strings.TrimSpace(decoded.SessionID)
	default:
		return SessionInputOriginClassHuman, ""
	}
}

// IsHumanSessionInputOriginClass reports whether a class belongs to the human cap and priority tier.
func IsHumanSessionInputOriginClass(class string) bool {
	return strings.TrimSpace(class) == "" || strings.TrimSpace(class) == SessionInputOriginClassHuman
}

func (r SessionInputQueueInsert) normalizeOriginClass() SessionInputQueueInsert {
	r.OriginClass = strings.TrimSpace(r.OriginClass)
	r.OriginSessionID = strings.TrimSpace(r.OriginSessionID)
	if r.OriginClass == "" {
		r.OriginClass, r.OriginSessionID = SessionInputOriginClassFor(r.OwnerKind, r.Origin)
	}
	if r.OriginClass == SessionInputOriginClassHuman {
		// Human-initiated input (including a promoted agent row) supersedes only human steers.
		r.OriginSessionID = ""
		if class, _ := SessionInputOriginClassFor(r.OwnerKind, r.Origin); class != SessionInputOriginClassAgent {
			r.OriginSenderKey = ""
		}
	} else if r.OriginSenderKey == "" || r.OriginClass == SessionInputOriginClassSynthetic {
		r.OriginSenderKey = r.OriginSessionID
	}
	return r
}

// SessionInputStaleDispatchSummary is the failure summary of a lease that a
// daemon restart left without a known dispatch outcome.
const SessionInputStaleDispatchSummary = "daemon restarted while this input was dispatching; delivery outcome unknown"

const SessionInputOriginKindComponent = "component"

func NormalizeSessionInputText(text string, origin json.RawMessage) string {
	if len(origin) > 0 {
		var provenance struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(origin, &provenance) == nil && provenance.Kind == SessionInputOriginKindComponent {
			return text
		}
	}
	return strings.TrimSpace(text)
}

// SteerSenderKey selects the dispatch slot independently of the author of a promoted message.
func (r *SessionInputQueueInsert) SteerSenderKey() string {
	if r.OriginClass == SessionInputOriginClassHuman {
		return ""
	}
	return r.OriginSenderKey
}
