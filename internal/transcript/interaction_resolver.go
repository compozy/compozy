package transcript

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const resolverField = `"resolver"`

// ProjectEntryResolvers returns the entries with project applied to the agent that each decision
// names. The input stays unchanged, because a caller can share it with other readers.
func ProjectEntryResolvers(
	entries []Entry,
	project func(*store.InteractionResolver) *store.InteractionResolver,
) []Entry {
	return mapEntryParts(entries, func(part UIMessagePart) (UIMessagePart, bool) {
		if part.Type != uiPartDataEvent && part.Type != uiPartDataPermission {
			return part, false
		}
		data, changed := projectResolver(part.Data, project)
		if changed {
			part.Data = data
		}
		return part, changed
	})
}

// ProjectEventResolver applies the rule of ProjectEntryResolvers to the content of one stored event.
func ProjectEventResolver(
	content string,
	project func(*store.InteractionResolver) *store.InteractionResolver,
) string {
	if !strings.Contains(content, resolverField) {
		return content
	}
	projected, changed := projectResolver(json.RawMessage(content), project)
	if !changed {
		return content
	}
	return string(projected)
}

func projectResolver(
	raw json.RawMessage,
	project func(*store.InteractionResolver) *store.InteractionResolver,
) (json.RawMessage, bool) {
	if !bytes.Contains(raw, []byte(resolverField)) {
		return raw, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return raw, false
	}
	// A document of another shape can hold the same words deeper inside it.
	var resolver *store.InteractionResolver
	if json.Unmarshal(fields["resolver"], &resolver) != nil || resolver == nil {
		return raw, false
	}
	projected, err := json.Marshal(project(resolver))
	if err != nil {
		return raw, false
	}
	fields["resolver"] = projected
	encoded, err := json.Marshal(fields)
	if err != nil {
		return raw, false
	}
	return encoded, true
}
