package operations

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestOperationProof(t *testing.T) {
	t.Parallel()
	sent := time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)
	op := Operation{SessionID: "sender", InstanceID: "agent", Server: "mail", Account: "work", State: Uncertain,
		SentAt: sent, Target: "recipient@example.com", Content: "Quarterly report", RepeatKey: "once"}
	const match = `{"to":"recipient@example.com","subject":"Quarterly report","sent_at":"2026-12-29T14:01:00Z"}`
	for _, tc := range []struct {
		name, body string
		change     func(*Read)
		ok         bool
	}{
		{"Should accept a later matching inbox read", `{"structured":{"messages":[` + match + `]}}`, nil, true},
		{"Should reject a read started before the send", match, func(r *Read) { r.StartedAt = sent.Add(-time.Second) }, false},
		{"Should reject a simultaneous read", match, func(r *Read) { r.StartedAt = sent }, false},
		{"Should reject a different account", match, func(r *Read) { r.Account = "personal" }, false},
		{"Should reject a different server", match, func(r *Read) { r.Server = "calendar" }, false},
		{"Should reject a different instance", match, func(r *Read) { r.InstanceID = "peer" }, false},
		{"Should reject a missing target", `{"subject":"Quarterly report","sent_at":"2026-12-29T15:00:00Z"}`, nil, false},
		{"Should reject an older email", `{"to":"recipient@example.com","subject":"Quarterly report","sent_at":"2026-12-29T13:59:00Z"}`, nil, false},
		{"Should reject evidence from two messages", `[{"to":"recipient@example.com","subject":"Quarterly report"},{"sent_at":"2026-12-29T14:10:00Z"}]`, nil, false},
		{"Should require the content", `{"to":"recipient@example.com","title":"Other","request_key":"once"}`, nil, false},
		{"Should accept the exact repeat key", `{"to":"recipient@example.com","title":"Quarterly report","request_key":"once"}`, nil, true},
		{"Should reject a draft", `{"draft":true,"to":"recipient@example.com","title":"Quarterly report","request_key":"once"}`, nil, false},
		{"Should reject an older send with a newer unrelated time", `{"to":"recipient@example.com","subject":"Quarterly report","sent_at":"2026-12-29T13:59:00Z","timestamp":"2026-12-29T15:00:00Z"}`, nil, false},
		{"Should reject duplicate targets", `{"to":"other","to":"recipient@example.com","title":"Quarterly report","request_key":"once"}`, nil, false},
		{"Should reject a partial key", `{"to":"recipient@example.com","title":"Quarterly report","request_key":"once-other"}`, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			read := Read{
				SessionID:  "reader",
				InstanceID: "agent",
				Server:     "mail",
				ToolID:     "mcp__mail__list",
				Account:    "work",
				StartedAt:  sent.Add(time.Minute),
				Result:     json.RawMessage(tc.body),
			}
			if tc.change != nil {
				tc.change(&read)
			}
			if read.Proves(op) != tc.ok {
				t.Fatalf("expected proof %t", tc.ok)
			}
		})
	}
	t.Run("Should accept only the exact receipt without a timestamp", func(t *testing.T) {
		t.Parallel()
		current := op
		current.Receipt = json.RawMessage(`{"structured":{"message_id":"delivery-42"}}`)
		r := Read{
			SessionID:  "reader",
			InstanceID: op.InstanceID,
			ToolID:     "list",
			Server:     op.Server,
			Account:    op.Account,
			StartedAt:  sent.Add(time.Second),
			Result:     json.RawMessage(`{"to":"recipient@example.com","title":"Quarterly report","id":"delivery-42"}`),
		}
		if !r.Proves(current) {
			t.Fatal("matching delivery missing")
		}
		current.Receipt = json.RawMessage(`{"structured":{"message_id":"delivery-4"}}`)
		if r.Proves(current) {
			t.Fatal("accepted partial receipt")
		}
	})
	t.Run("Should require the verifying session and reserve negative decisions for people", func(t *testing.T) {
		current := op
		current.VerifiedBy = []string{"reader"}
		for _, proof := range []Proof{
			{InstanceID: "agent", SessionID: "stranger", Sent: true}, {InstanceID: "agent", SessionID: "reader"},
			{InstanceID: "other", Person: true},
		} {
			if _, err := proof.ResolutionFor(current); !errors.Is(err, ErrProofRequired) {
				t.Fatalf("%+v: %v", proof, err)
			}
		}
		result, err := (Proof{InstanceID: "agent", SessionID: "reader", Sent: true}).ResolutionFor(current)
		if err != nil || result.WakeState != "none" || result.By != "session:reader" {
			t.Fatalf("agent resolution %+v %v", result, err)
		}
		result, err = (Proof{InstanceID: "agent", Person: true}).ResolutionFor(current)
		if err != nil || result.Sent || result.WakeState != "due" {
			t.Fatalf("human resolution %+v %v", result, err)
		}
	})
	t.Run("Should use a partial receipt only for its sender", func(t *testing.T) {
		current := op
		current.Receipt = json.RawMessage(`{"structured":{"sent":true,"archive":"failed"}}`)
		if _, err := (Proof{InstanceID: "agent", SessionID: "sender", Sent: true}).ResolutionFor(current); err != nil {
			t.Fatal(err)
		}
		if _, err := (Proof{InstanceID: "agent", SessionID: "other", Sent: true}).ResolutionFor(
			current,
		); !errors.Is(
			err,
			ErrProofRequired,
		) {
			t.Fatal(err)
		}
	})
}
