package sessiondb

import (
	"slices"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

var persistedEventContentFields = []string{
	"authored_text", "body", "command", "content", "description", "detail", sessionEventPayloadErrorKey,
	"message", "output", "payload", "raw", "raw_input", "raw_output", "reason",
	"result", "stderr", "stdout", "summary", sessionEventPayloadTextKey, sessionEventPayloadTitleKey, "tool_input",
	sessionEventPayloadToolResultKey,
}

var persistedEventContentFieldSet = redact.NewJSONFieldSet(persistedEventContentFields)

var componentEventContentFields = redact.NewJSONFieldSet(
	append(slices.Clone(persistedEventContentFields), "props", "input", "url"),
)

const sessionEventPayloadTitleKey = "title"

// persistedDirectiveTokenParents are the input-event lists whose entries carry a `token`: the raw
// `/skill` or `@mention` text of the authored message at its offsets. The transcript renders a chip
// only where that token still matches the text, so it is display text, not a credential.
var persistedDirectiveTokenParents = map[string]struct{}{
	"mentions":          {},
	"skill_invocations": {},
}

func redactSessionEventContent(content string) string {
	if redacted, ok := redact.ProcessEngine().RedactJSONStringWithFieldSet(
		content,
		persistedEventContentFieldSet,
		protectPersistedEventString,
		protectPersistedEventObject,
	); ok {
		return redacted
	}
	return redact.String(content)
}

// protectPersistedEventString keeps the structural strings of the persisted
// event protocols. The surface action registry carries the JSON Schema keyword
// values the host compiles, so they stay verbatim.
func protectPersistedEventString(path []string, value string) bool {
	return a2ui.ProtectRegistryString(path, value)
}

// protectPersistedEventObject keeps the structural objects of the persisted
// event protocols out of the key rule. A directive list's `token` is display
// text, and a surface action registry entry declares the action names the
// renderer sends back.
func protectPersistedEventObject(path []string, value any) bool {
	return persistedDirectiveToken(path, value) || a2ui.ProtectRegistryObject(path, value)
}

// persistedDirectiveToken exempts a top-level directive list's `token` string from the key rule that
// blanks every field named like a token. The value still gets exact secret redaction, as the authored
// text it was cut from does.
func persistedDirectiveToken(path []string, value any) bool {
	if _, ok := value.(string); !ok || len(path) != 2 || path[1] != "token" {
		return false
	}
	_, ok := persistedDirectiveTokenParents[path[0]]
	return ok
}
