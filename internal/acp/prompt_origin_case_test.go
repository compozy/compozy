package acp

import (
	"encoding/json"
	"testing"
)

// Invariant: sender turns round-trip only on session origins.
// Owner: ACP prompt metadata; suite: TestPromptOriginMeta.
func TestPromptOriginCaseTurn(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve a normalized sender turn across JSON", func(t *testing.T) {
		t.Parallel()
		origin := PromptOriginMeta{Kind: "session", SessionID: "sender", SenderTurnID: " turn ", Hop: 1}
		origin = origin.Normalize()
		if err := origin.Validate(); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(origin)
		if err != nil {
			t.Fatal(err)
		}
		var decoded PromptOriginMeta
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.SenderTurnID != "turn" {
			t.Fatalf("origin=%+v", decoded)
		}
	})
	for _, kind := range []string{"operator", "component", "extension"} {
		t.Run("Should reject sender turn on "+kind, func(t *testing.T) {
			t.Parallel()
			origin := PromptOriginMeta{Kind: kind, SenderTurnID: "turn", Provenance: "extension:fixture"}
			if err := origin.Validate(); err == nil {
				t.Fatal("accepted session turn on non-session origin")
			}
		})
	}
}
