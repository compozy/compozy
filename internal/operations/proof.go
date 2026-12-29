package operations

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

var (
	ErrProofRequired = errors.New("operation_proof_required")
	ErrNotUncertain  = errors.New("operation is not uncertain")
)

// Read comes from a successful read-only invocation. Public callers cannot submit this evidence.
type Read struct {
	SessionID, InstanceID, ToolID, Server, Account string
	StartedAt                                      time.Time
	Result                                         json.RawMessage
}

type Proof struct {
	MobileProfileID       string // Recheck the mobile read scope inside the resolution transaction.
	InstanceID, SessionID string
	Sent, Person          bool
}

type Resolution struct {
	Sent          bool   `json:"sent"`
	By            string `json:"by"`
	WakeState     string `json:"wake_state"`
	WakeSessionID string `json:"wake_session_id,omitempty"`
}

func (p Proof) ResolutionFor(op Operation) (*Resolution, error) {
	if op.State != Uncertain {
		return nil, ErrNotUncertain
	}
	if op.InstanceID == "" || p.InstanceID != op.InstanceID {
		return nil, ErrProofRequired
	}
	if p.Person {
		return &Resolution{Sent: p.Sent, By: "human", WakeState: "due"}, nil
	}
	if !p.Sent || p.SessionID == "" || (!slices.Contains(op.VerifiedBy, p.SessionID) &&
		(p.SessionID != op.SessionID || !PartialEffect(op.Receipt))) {
		return nil, ErrProofRequired
	}
	return &Resolution{Sent: true, By: "session:" + p.SessionID, WakeState: "none"}, nil
}

// Verified reads identify one record. Evidence from different search results cannot be combined.
func (r Read) Proves(op Operation) bool {
	if op.State != Uncertain || op.SentAt.IsZero() || !r.StartedAt.After(op.SentAt) ||
		r.SessionID == "" || r.InstanceID == "" || r.InstanceID != op.InstanceID || r.ToolID == "" ||
		r.Server == "" || r.Server != op.Server || r.Account != op.Account ||
		strings.TrimSpace(op.Target) == "" || strings.TrimSpace(op.Content) == "" {
		return false
	}
	var result any
	if !r.Result.IsValid() || json.Unmarshal(r.Result, &result) != nil {
		return false
	}
	receipt := receiptID(op.Receipt)
	return anyRecord(result, func(row map[string]any) bool {
		return provesRecord(row, op, receipt)
	})
}

// Providers use both US and UK spellings for cancellation.
const (
	cancelStem = "cancel"
	canceledUS = cancelStem + "ed"
	canceledUK = cancelStem + "led"
)

func proofString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}

func provesRecord(row map[string]any, op Operation, receipt string) bool {
	target := hasField(
		row,
		op.Target,
		"to",
		"recipient",
		"recipients",
		"target",
		"destination",
		"channel",
		"email",
		"address",
		"path",
		"url",
		"channel_id",
		"repo",
		"repository",
		"id",
	)
	content := hasContent(
		row,
		op.Content,
		"subject",
		"title",
		"content",
		"body",
		"message",
		"text",
		"summary",
		"description",
		"name",
	)
	if !target || !content || row["sent"] == false || row["draft"] == true {
		return false
	}
	for _, key := range []string{"state", "status"} {
		value := proofString(row[key])
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "draft", "failed", "unsent", "pending", canceledUS, canceledUK:
			return false
		}
	}
	if receipt != "" && receipt == rowID(row) ||
		op.RepeatKey != "" && hasField(row, op.RepeatKey, "idempotency_key", "request_key", "key") {
		return true
	}
	for _, key := range []string{"sent_at", "timestamp", "created_at", "published_at", "time", "date"} {
		if raw, ok := row[key]; ok {
			value := proofString(raw)
			at, err := time.Parse(time.RFC3339Nano, value)
			return err == nil && at.After(op.SentAt)
		}
	}
	return false
}

func hasField(row map[string]any, want string, keys ...string) bool {
	for _, key := range keys {
		switch value := row[key].(type) {
		case string:
			if value == want {
				return true
			}
		case []any:
			for _, item := range value {
				if item == want {
					return true
				}
			}
		}
	}
	return false
}

func hasContent(row map[string]any, want string, keys ...string) bool {
	for _, key := range keys {
		value, ok := row[key].(string)
		if !ok {
			continue
		}
		if distinguishingContent(strings.TrimSpace(value)) == want {
			return true
		}
	}
	return false
}

func anyRecord(value any, match func(map[string]any) bool) bool {
	switch v := value.(type) {
	case map[string]any:
		if match(v) {
			return true
		}
		for _, child := range v {
			if anyRecord(child, match) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if anyRecord(child, match) {
				return true
			}
		}
	}
	return false
}

func rowID(row map[string]any) string {
	for _, key := range []string{
		"receipt_id", "message_id", "item_id", "id", "receipt", "messageid", "sent_id", "created_id", "transaction_id",
	} {
		if id, ok := row[key].(string); ok && id != "" {
			return id
		}
	}
	return ""
}

func receiptID(raw json.RawMessage) string {
	var result any
	if json.Unmarshal(raw, &result) != nil {
		return ""
	}
	var id string
	if anyRecord(result, func(row map[string]any) bool {
		candidate := rowID(row)
		if candidate == "" {
			return false
		}
		if id != "" && id != candidate {
			return true
		}
		id = candidate
		return false
	}) {
		return ""
	}
	return id
}
