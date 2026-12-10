package transcriptblock

import (
	"encoding/json"
	"testing"
)

func TestPromptContent(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve a draft variant from the same snapshot without trimming it", func(t *testing.T) {
		t.Parallel()
		block := Block{Root: Node{Type: NodeStack, Children: []Node{
			{Type: NodeDraft, Props: json.RawMessage(`{
				"body": "original",
				"variants": [{"id":"one","body":"first"},{"id":"two","body":"  second\n"}]
			}`)},
		}}}
		if got, ok := PromptContent(block, ActiveDraftContent, "two"); !ok || got != "  second\n" {
			t.Fatalf("selected draft = %q, %t", got, ok)
		}
		if got, ok := PromptContent(block, ActiveDraftContent, ""); !ok || got != "first" {
			t.Fatalf("initial draft = %q, %t", got, ok)
		}
		if _, ok := PromptContent(block, ActiveDraftContent, "forged"); ok {
			t.Fatal("accepted unknown variant")
		}
		if _, ok := PromptContent(block, "fixed content", "two"); ok {
			t.Fatal("accepted a variant selector on an ordinary prompt")
		}
	})
}
