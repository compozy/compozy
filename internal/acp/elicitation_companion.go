package acp

import (
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// elicitationIsQuestionTool reports a form that the provider's own question tool
// sent. The adapters name the tool call, mark the form as a Codex form, or pair
// a select field with a custom-answer field. An MCP server's form has none.
func elicitationIsQuestionTool(request wireElicitationCreateParams) bool {
	var properties map[string]any
	if request.RequestedSchema != nil {
		properties = request.RequestedSchema.Properties
	}
	if strings.TrimSpace(request.ToolCallID) != "" || elicitationIsCodexForm(request.Meta, properties) {
		return true
	}
	for key := range properties {
		if companion, ok := properties[key+elicitationCustomSuffix].(map[string]any); ok &&
			isPlainStringProperty(companion) {
			return true
		}
	}
	return false
}

// elicitationNoteCompanions maps a parent select property key to its optional
// Codex user_note property key (`_meta.codex.{questionId, role: "user_note"}`).
func elicitationNoteCompanions(
	properties map[string]any,
	required map[string]struct{},
) map[string]string {
	companions := make(map[string]string)
	for key, raw := range properties {
		if _, isRequired := required[key]; isRequired {
			continue
		}
		property, ok := raw.(map[string]any)
		if !ok || !isPlainStringProperty(property) {
			continue
		}
		meta, ok := property["_meta"].(map[string]any)
		if !ok {
			continue
		}
		codexMeta, ok := meta["codex"].(map[string]any)
		if !ok || !strings.EqualFold(elicitationStringField(codexMeta, "role"), "user_note") {
			continue
		}
		parentKey := elicitationStringField(codexMeta, "questionId")
		if parentKey == "" || parentKey == key {
			continue
		}
		parent, ok := properties[parentKey].(map[string]any)
		if !ok || parent["oneOf"] == nil {
			continue
		}
		companions[parentKey] = key
	}
	return companions
}

func isPlainStringProperty(property map[string]any) bool {
	if elicitationStringField(property, "type") != "string" {
		return false
	}
	_, hasOneOf := property["oneOf"]
	_, hasEnum := property["enum"]
	return !hasOneOf && !hasEnum
}

func pairElicitationCompanion(
	rendered *elicitationQuestion,
	properties map[string]any,
	required map[string]struct{},
	noteCompanions map[string]string,
	consumed map[string]struct{},
	codexForm bool,
) {
	if rendered.customKey != "" {
		return
	}
	custom := rendered.key + elicitationCustomSuffix
	if companion, ok := properties[custom].(map[string]any); ok && isPlainStringProperty(companion) {
		rendered.customKey = custom
		consumed[custom] = struct{}{}
		return
	}
	noteKey := noteCompanions[rendered.key]
	if noteKey == "" && codexForm {
		candidate := rendered.key + elicitationNoteSuffix
		if _, isRequired := required[candidate]; !isRequired {
			if companion, ok := properties[candidate].(map[string]any); ok && isPlainStringProperty(companion) {
				noteKey = candidate
			}
		}
	}
	if noteKey == "" {
		return
	}
	noneIndex := -1
	for index, value := range rendered.values {
		if strings.EqualFold(strings.TrimSpace(value), elicitationCodexNoneOption) {
			noneIndex = index
			break
		}
	}
	rendered.customKey = noteKey
	rendered.noneOptionIndex = noneIndex
	consumed[noteKey] = struct{}{}
	if companion, ok := properties[noteKey].(map[string]any); ok {
		rendered.notePrompt = firstNonEmpty(
			elicitationStringField(companion, "description"),
			elicitationStringField(companion, "title"),
			"Additional answer or note",
		)
	}
}

func firstNonEmpty(candidates ...string) string {
	for _, candidate := range candidates {
		if candidate != "" {
			return candidate
		}
	}
	return ""
}

// releaseElicitationCompanions renders the companions whose parent this client
// could not render. A companion folded into a rendered parent stays folded; a
// companion whose parent dropped renders as a free-text question of its own, so
// the form still asks what the parent would have asked. A companion that cannot
// render either way is reported as dropped. The pass runs after the render
// pass, so a companion key that sorts before its parent is still released.
func releaseElicitationCompanions(
	keys []string,
	properties map[string]any,
	companionParents map[string]string,
	folded map[string]struct{},
	droppedKeys map[string]struct{},
	message string,
) (map[string]elicitationQuestion, []string) {
	released := make(map[string]elicitationQuestion, len(keys))
	dropped := make([]string, 0)
	for _, key := range keys {
		parentKey, isCompanion := companionParents[key]
		if !isCompanion {
			continue
		}
		if _, foldedIntoParent := folded[key]; foldedIntoParent {
			continue
		}
		if _, parentDropped := droppedKeys[parentKey]; !parentDropped {
			continue
		}
		property, ok := properties[key].(map[string]any)
		if !ok || !isPlainStringProperty(property) {
			dropped = append(dropped, key)
			continue
		}
		released[key] = renderElicitationCompanionQuestion(key, property, message)
	}
	return released, dropped
}

// renderElicitationCompanionQuestion renders a companion whose parent dropped
// as a free-text question of its own. A plain string property with no options
// is free text, so the form can still ask what the parent would have asked.
func renderElicitationCompanionQuestion(
	key string,
	property map[string]any,
	message string,
) elicitationQuestion {
	return elicitationQuestion{
		key:             key,
		noneOptionIndex: -1,
		description:     elicitationStringField(property, "description"),
		title:           elicitationStringField(property, "title"),
		message:         strings.TrimSpace(message),
		question:        toolspkg.ClarifyQuestion{},
	}
}
