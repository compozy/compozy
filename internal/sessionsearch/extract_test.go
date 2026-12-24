package sessionsearch

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/transcript"
)

func TestIndexEntryAuthor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		kind     transcript.EntryKind
		metadata string
		want     searchdb.Author
	}{
		{"Should use operator without metadata", transcript.EntryKindUser, "", searchdb.AuthorOperator},
		{"Should use operator without an origin", transcript.EntryKindUser, `{"origin":null}`, searchdb.AuthorOperator},
		{
			"Should use operator for an operator origin", transcript.EntryKindUser,
			`{"origin":{"kind":"operator"}}`, searchdb.AuthorOperator,
		},
		{
			"Should use operator for an action in a component", transcript.EntryKindUser,
			`{"origin":{"kind":"component","provenance":"component:ext.board"}}`, searchdb.AuthorOperator,
		},
		{
			"Should use session for a message of another session", transcript.EntryKindUser,
			`{"origin":{"kind":"session","session_id":"sess-sender","workspace_id":"ws","hop":1}}`,
			searchdb.AuthorSession,
		},
		{
			"Should use automation for an extension", transcript.EntryKindUser,
			`{"origin":{"kind":"extension","provenance":"extension:swarm"}}`, searchdb.AuthorAutomation,
		},
		{
			"Should use automation for synthetic input", transcript.EntryKindUser,
			`{"synthetic":{"reason":"goal"}}`, searchdb.AuthorAutomation,
		},
		{
			"Should use automation for an origin that is not valid", transcript.EntryKindUser,
			`{"origin":{"kind":"session"}}`, searchdb.AuthorAutomation,
		},
		{"Should use agent for a reply", transcript.EntryKindAssistant, "", searchdb.AuthorAgent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			message := textMessage("hello")
			if tc.metadata != "" {
				message.Metadata = json.RawMessage(tc.metadata)
			}
			entry := indexEntry(&transcript.FinishedEntry{Key: "entry", Kind: tc.kind, Message: message})
			if entry.Author != tc.want {
				t.Fatalf("author = %q, want %q", entry.Author, tc.want)
			}
		})
	}
}

func TestIndexEntryText(t *testing.T) {
	t.Parallel()

	t.Run("Should keep only visible text in one Unicode form", func(t *testing.T) {
		t.Parallel()
		message := textMessage("Cafe\u0301")
		message.Parts = append(message.Parts,
			transcript.UIMessagePart{Type: "reasoning", Text: "private thought"},
			transcript.UIMessagePart{Type: "tool-read", Output: json.RawMessage(`"tool output"`)},
		)
		at := time.UnixMilli(1700)
		entry := indexEntry(&transcript.FinishedEntry{
			Key: "entry", StartSequence: 7, Kind: transcript.EntryKindAssistant, At: at, Message: message,
		})
		if entry.Content != "Café" || entry.Sequence != 7 || entry.OccurredAt != 1700 {
			t.Fatalf("entry = %#v, want the composed text with its position", entry)
		}
	})

	t.Run("Should cut a large message between two characters", func(t *testing.T) {
		t.Parallel()
		entry := indexEntry(&transcript.FinishedEntry{
			Kind: transcript.EntryKindUser, Message: textMessage("a" + strings.Repeat("é", maxContentBytes)),
		})
		if len(entry.Content) != maxContentBytes-1 || !strings.HasSuffix(entry.Content, "é") {
			t.Fatalf(
				"content has %d bytes, want %d with a complete last character",
				len(entry.Content),
				maxContentBytes-1,
			)
		}
	})

	t.Run("Should give no text for a blank or removed message", func(t *testing.T) {
		t.Parallel()
		for _, message := range []*transcript.UIMessage{nil, textMessage(" \n ")} {
			if entry := indexEntry(&transcript.FinishedEntry{Key: "entry", Message: message}); entry.Content != "" {
				t.Fatalf("content = %q, want empty", entry.Content)
			}
		}
	})
}

func TestIndexEntryToolTargets(t *testing.T) {
	t.Parallel()
	file := func(action, target string, uses int64) searchdb.ToolUse {
		return searchdb.ToolUse{Kind: searchdb.TargetFile, Action: action, Target: target, Uses: uses}
	}
	for _, tc := range []struct {
		name  string
		parts []transcript.UIMessagePart
		want  []searchdb.ToolUse
	}{
		{
			name: "Should use the category as the action of a file",
			parts: []transcript.UIMessagePart{
				toolPart("read", "a.go"), toolPart("edit", "a.go"), toolPart("write", "b.go"), toolPart("delete", "c.go"),
			},
			want: []searchdb.ToolUse{
				file("read", "a.go", 1), file("edit", "a.go", 1), file("write", "b.go", 1), file("delete", "c.go", 1),
			},
		},
		{
			name:  "Should store a command",
			parts: []transcript.UIMessagePart{toolPart("execute", "make → test")},
			want: []searchdb.ToolUse{{
				Kind: searchdb.TargetCommand, Action: "execute", Target: "make → test", Uses: 1,
			}},
		},
		{
			name:  "Should store the two paths of a move",
			parts: []transcript.UIMessagePart{toolPart("move", "old.go → new.go")},
			want:  []searchdb.ToolUse{file("move", "old.go", 1), file("move", "new.go", 1)},
		},
		{
			name:  "Should count repeated use",
			parts: []transcript.UIMessagePart{toolPart("read", "a.go"), toolPart("read", " a.go ")},
			want:  []searchdb.ToolUse{file("read", "a.go", 2)},
		},
		{
			name: "Should give no row without a target or for another category",
			parts: []transcript.UIMessagePart{
				toolPart("read", " "), toolPart("search", "needle"), toolPart("mcp", "server"), toolPart("", "x"),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			entry := indexEntry(&transcript.FinishedEntry{
				Kind: transcript.EntryKindAssistant, Message: &transcript.UIMessage{Parts: tc.parts},
			})
			if !reflect.DeepEqual(entry.Uses, tc.want) {
				t.Fatalf("uses = %#v, want %#v", entry.Uses, tc.want)
			}
		})
	}
}

func textMessage(text string) *transcript.UIMessage {
	return &transcript.UIMessage{Parts: []transcript.UIMessagePart{{Type: "text", Text: text}}}
}

func toolPart(category, target string) transcript.UIMessagePart {
	return transcript.UIMessagePart{Type: "tool-call", ToolCategory: category, ToolTarget: target}
}
