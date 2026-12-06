package acp

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// elicitationQuestions renders a provider form as operator questions. Only
// primitive string fields are representable: a select field becomes a choice
// question and a plain string becomes a free-text question.
func elicitationQuestions(
	message string,
	schema acpsdk.UnstableElicitationSchema,
	requestMeta map[string]any,
) ([]elicitationQuestion, error) {
	if len(schema.Properties) == 0 {
		return nil, fmt.Errorf("%w: form has no properties", ErrElicitationUnsupported)
	}
	keys := make([]string, 0, len(schema.Properties))
	for key := range schema.Properties {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	required := make(map[string]struct{}, len(schema.Required))
	for _, key := range schema.Required {
		required[key] = struct{}{}
	}
	codexForm := elicitationIsCodexForm(requestMeta, schema.Properties)
	// Pre-index optional Codex user_note companions keyed by their parent questionId.
	noteCompanions := elicitationNoteCompanions(schema.Properties, required)
	consumed := make(map[string]struct{}, len(keys))
	for _, noteKey := range noteCompanions {
		consumed[noteKey] = struct{}{}
	}
	questions := make([]elicitationQuestion, 0, len(keys))
	for _, key := range keys {
		if _, skip := consumed[key]; skip {
			continue
		}
		property, ok := schema.Properties[key].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: property %q is not an object", ErrElicitationUnsupported, key)
		}
		if kind := elicitationStringField(property, "type"); kind != "string" {
			return nil, fmt.Errorf("%w: property %q has unsupported type %q",
				ErrElicitationUnsupported, key, kind)
		}
		if _, constrained := property["enum"]; constrained && property["oneOf"] == nil {
			return nil, fmt.Errorf("%w: property %q uses enum, only oneOf selects are rendered",
				ErrElicitationUnsupported, key)
		}
		labels, values, err := elicitationOptions(property)
		if err != nil {
			return nil, fmt.Errorf("%w: property %q: %w", ErrElicitationUnsupported, key, err)
		}
		rendered := elicitationQuestion{
			key:             key,
			noneOptionIndex: -1,
			values:          values,
			description:     elicitationStringField(property, "description"),
			title:           elicitationStringField(property, "title"),
			message:         strings.TrimSpace(message),
			question: toolspkg.ClarifyQuestion{
				Choices: labels,
			},
		}
		if len(labels) > 0 {
			pairElicitationCompanion(&rendered, schema.Properties, required, noteCompanions, consumed, codexForm)
			rendered.question.ChoicesOnly = rendered.customKey == ""
		}
		questions = append(questions, rendered)
	}
	if len(questions) == 0 {
		return nil, fmt.Errorf("%w: form has no renderable properties", ErrElicitationUnsupported)
	}
	single := len(questions) == 1
	for index := range questions {
		questions[index].question.Question = elicitationQuestionText(questions[index], single)
	}
	return questions, nil
}

func elicitationIsCodexForm(requestMeta map[string]any, properties map[string]any) bool {
	if _, ok := requestMeta["codex"].(map[string]any); ok {
		return true
	}
	for _, raw := range properties {
		property, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		meta, ok := property["_meta"].(map[string]any)
		if !ok {
			continue
		}
		if _, ok := meta["codex"].(map[string]any); ok {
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
		if _, parentRequired := required[parentKey]; parentRequired && !elicitationPropertyHasCatchAll(parent) {
			continue
		}
		companions[parentKey] = key
	}
	return companions
}

func elicitationPropertyHasCatchAll(property map[string]any) bool {
	_, values, err := elicitationOptions(property)
	if err != nil {
		return false
	}
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), elicitationCodexNoneOption) {
			return true
		}
	}
	return false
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
	// A required select without a catch-all option must stay choices-only so free-text
	// cannot drop the required select value; leave the optional note as its own field.
	if _, parentRequired := required[rendered.key]; parentRequired && noneIndex < 0 {
		return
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

// elicitationOptions reads the ACP form select shape (oneOf const/title) and
// returns parallel labels and provider values.
func elicitationOptions(property map[string]any) ([]string, []string, error) {
	raw, exists := property["oneOf"]
	if !exists {
		return nil, nil, nil
	}
	entries, ok := raw.([]any)
	if !ok {
		return nil, nil, errors.New("oneOf must be an array")
	}
	if len(entries) == 0 {
		return nil, nil, nil
	}
	if len(entries) > toolspkg.MaxClarifyChoices {
		return nil, nil, fmt.Errorf("oneOf has %d options, cap is %d",
			len(entries), toolspkg.MaxClarifyChoices)
	}
	labels := make([]string, 0, len(entries))
	values := make([]string, 0, len(entries))
	for index, entry := range entries {
		option, ok := entry.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("oneOf[%d] is not an object", index)
		}
		rawConst, exists := option["const"]
		if !exists {
			return nil, nil, fmt.Errorf("oneOf[%d] has no const", index)
		}
		// Preserve the provider value byte for byte: the accepted content is
		// validated against the requested schema. Only the label is trimmed.
		value, ok := rawConst.(string)
		if !ok {
			return nil, nil, fmt.Errorf("oneOf[%d] const is not a string", index)
		}
		if value == "" {
			return nil, nil, fmt.Errorf("oneOf[%d] const is empty, unsupported", index)
		}
		label := elicitationStringField(option, "title")
		if label == "" {
			label = value
		}
		labels = append(labels, label)
		values = append(values, value)
	}
	return labels, values, nil
}

// elicitationContent maps normalized answers back to the requested schema.
func elicitationContent(
	questions []elicitationQuestion,
	answers []toolspkg.ClarifyAnswer,
) (map[string]any, error) {
	if len(questions) != len(answers) {
		return nil, errors.New("answer count does not match question count")
	}
	content := make(map[string]any, len(answers))
	for index, question := range questions {
		answer := answers[index]
		if answer.Fallback {
			return nil, errors.New("fallback answer cannot be accepted")
		}
		if answer.Choice != nil {
			if len(question.values) == 0 || *answer.Choice < 0 || *answer.Choice >= len(question.values) {
				return nil, fmt.Errorf("choice %d is out of range", *answer.Choice)
			}
			content[question.key] = question.values[*answer.Choice]
			if note := strings.TrimSpace(answer.Text); note != "" && question.customKey != "" {
				content[question.customKey] = note
			}
			continue
		}
		text := strings.TrimSpace(answer.Text)
		if text == "" {
			return nil, fmt.Errorf("question %q has no answer", question.key)
		}
		if len(question.values) > 0 && question.customKey == "" {
			return nil, fmt.Errorf("question %q only accepts a listed choice", question.key)
		}
		key := question.key
		if question.customKey != "" {
			key = question.customKey
			if question.noneOptionIndex >= 0 && question.noneOptionIndex < len(question.values) {
				content[question.key] = question.values[question.noneOptionIndex]
			}
		}
		content[key] = text
	}
	return content, nil
}

// elicitationQuestionText picks the wording an operator sees. Per-field
// description wins; a lone question uses the form message (which is the
// question itself for single-field forms), while a multi-field form keeps each
// field's title so the operator can tell the questions apart.
func elicitationQuestionText(question elicitationQuestion, single bool) string {
	candidates := []string{question.description, question.title, question.message, question.key}
	if single {
		candidates = []string{question.description, question.message, question.title, question.key}
	}
	for _, candidate := range candidates {
		if candidate != "" {
			return candidate
		}
	}
	return question.key
}

// elicitationStringField reads a trimmed string property, tolerating absence
// and non-string values from the provider schema.
func elicitationStringField(property map[string]any, key string) string {
	value, ok := property[key]
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}
