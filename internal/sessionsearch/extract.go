package sessionsearch

import (
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/transcript"
	"golang.org/x/text/unicode/norm"
)

const (
	// indexFormat identifies the rules in this file. A new value reads each session again. A change of
	// compozy_search_key needs a new database instead, because the stored index has the older keys.
	indexFormat = 2
	// maxContentBytes keeps one pasted file from filling the index.
	maxContentBytes = 1 << 20
	// moveSeparator joins the two paths of a move in the stored target.
	moveSeparator = " → "
)

// indexEntry selects the searchable text of one finished entry. Tool output, tool input and
// reasoning never leave this function.
func indexEntry(source *transcript.FinishedEntry) searchdb.Entry {
	entry := searchdb.Entry{Key: source.Key, Sequence: source.StartSequence, Author: searchdb.AuthorAgent}
	if !source.At.IsZero() {
		entry.OccurredAt = source.At.UnixMilli()
	}
	if source.Message == nil {
		return entry
	}
	entry.Content = indexText(transcript.UIMessageText(*source.Message))
	if source.Kind == transcript.EntryKindUser {
		entry.Author = messageAuthor(*source.Message)
		if entry.Author == searchdb.AuthorSession {
			entry.SenderTitle = source.Message.OutlineOrigin().TitleAtSend
		}
		return entry
	}
	entry.Uses = toolUses(source.Message.Parts)
	return entry
}

func messageAuthor(message transcript.UIMessage) searchdb.Author {
	if transcript.IsOperatorOutlineMessage(message) {
		return searchdb.AuthorOperator
	}
	if origin := message.OutlineOrigin(); origin != nil && origin.Kind == acp.PromptOriginKindSession {
		return searchdb.AuthorSession
	}
	return searchdb.AuthorAutomation
}

// indexText gives one Unicode form and a bounded size. It returns an empty value for blank text.
func indexText(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	text = norm.NFC.String(strings.ToValidUTF8(text, "\uFFFD"))
	if len(text) <= maxContentBytes {
		return text
	}
	end := maxContentBytes
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

func toolUses(parts []transcript.UIMessagePart) []searchdb.ToolUse {
	var uses []searchdb.ToolUse
	for index := range parts {
		kind, ok := targetKind(parts[index].ToolCategory)
		if !ok {
			continue
		}
		action := parts[index].ToolCategory
		for _, target := range toolTargets(action, parts[index].ToolTarget) {
			uses = addToolUse(uses, searchdb.ToolUse{Kind: kind, Action: action, Target: target, Uses: 1})
		}
	}
	return uses
}

func targetKind(category string) (searchdb.TargetKind, bool) {
	switch toolmeta.ToolCategory(category) {
	case toolmeta.CategoryExecute:
		return searchdb.TargetCommand, true
	case toolmeta.CategoryRead, toolmeta.CategoryEdit, toolmeta.CategoryWrite,
		toolmeta.CategoryDelete, toolmeta.CategoryMove:
		return searchdb.TargetFile, true
	default:
		return "", false
	}
}

func toolTargets(action, stored string) []string {
	paths := []string{stored}
	if action == string(toolmeta.CategoryMove) {
		if source, destination, ok := strings.Cut(stored, moveSeparator); ok {
			paths = []string{source, destination}
		}
	}
	targets := make([]string, 0, len(paths))
	for _, path := range paths {
		if target := indexText(strings.TrimSpace(path)); target != "" {
			targets = append(targets, target)
		}
	}
	return targets
}

func addToolUse(uses []searchdb.ToolUse, use searchdb.ToolUse) []searchdb.ToolUse {
	for index := range uses {
		if uses[index].Action == use.Action && uses[index].Target == use.Target {
			uses[index].Uses += use.Uses
			return uses
		}
	}
	return append(uses, use)
}
