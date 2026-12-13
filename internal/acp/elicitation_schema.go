package acp

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// elicitationFieldArray is the JSON Schema type of a multi-select property.
const elicitationFieldArray = "array"

// elicitationQuestions renders a provider form as operator questions. Primitive
// string fields and select fields are representable: oneOf selects answer with
// one choice, items.anyOf selects answer with a set. A field this client cannot
// render is dropped, and the form declines only when nothing is renderable.
func elicitationQuestions(
	message string,
	schema acpsdk.UnstableElicitationSchema,
	requestMeta map[string]any,
	nativeAgy bool,
) ([]elicitationQuestion, []string, error) {
	if len(schema.Properties) == 0 {
		return nil, nil, fmt.Errorf("%w: form has no properties", ErrElicitationUnsupported)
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
	dropped := make([]string, 0)
	for _, key := range keys {
		if _, skip := consumed[key]; skip {
			continue
		}
		property, ok := schema.Properties[key].(map[string]any)
		if !ok {
			dropped = append(dropped, key)
			continue
		}
		rendered, renderable := renderElicitationProperty(
			key, property, message, nativeAgy, schema.Properties, required, noteCompanions, consumed, codexForm,
		)
		if !renderable {
			dropped = append(dropped, key)
			continue
		}
		questions = append(questions, rendered)
	}
	if len(questions) == 0 {
		return nil, dropped, fmt.Errorf("%w: form has no renderable properties", ErrElicitationUnsupported)
	}
	if nativeAgy {
		sortAgyElicitationQuestions(questions)
	}
	single := len(questions) == 1
	for index := range questions {
		questions[index].question.Question = elicitationQuestionText(questions[index], single, nativeAgy)
	}
	return questions, dropped, nil
}

// renderElicitationProperty renders one schema property, or reports that this
// client cannot represent it so the caller records the drop.
func renderElicitationProperty(
	key string,
	property map[string]any,
	message string,
	nativeAgy bool,
	properties map[string]any,
	required map[string]struct{},
	noteCompanions map[string]string,
	consumed map[string]struct{},
	codexForm bool,
) (elicitationQuestion, bool) {
	kind := elicitationStringField(property, "type")
	if kind != "string" && kind != elicitationFieldArray {
		return elicitationQuestion{}, false
	}
	if kind == elicitationFieldArray && !elicitationHasAnyOf(property) {
		return elicitationQuestion{}, false
	}
	if _, constrained := property["enum"]; constrained && property["oneOf"] == nil {
		return elicitationQuestion{}, false
	}
	labels, values, multiple, truncated, err := elicitationOptions(property, kind)
	if err != nil {
		return elicitationQuestion{}, false
	}
	if !elicitationChoicesRenderable(labels, multiple) {
		return elicitationQuestion{}, false
	}
	rendered := elicitationQuestion{
		key:             key,
		noneOptionIndex: -1,
		values:          values,
		multiple:        multiple,
		description:     elicitationStringField(property, "description"),
		title:           elicitationStringField(property, "title"),
		message:         strings.TrimSpace(message),
		question: toolspkg.ClarifyQuestion{
			Choices:          labels,
			Multiple:         multiple,
			TruncatedChoices: truncated,
		},
	}
	if len(labels) == 0 {
		return rendered, true
	}
	if nativeAgy {
		pairAgyElicitationCompanion(&rendered, properties, required, consumed)
	}
	pairElicitationCompanion(&rendered, properties, required, noteCompanions, consumed, codexForm)
	_, parentRequired := required[key]
	rendered.question.ChoicesOnly = rendered.customKey == "" ||
		(rendered.notePrompt != "" && parentRequired && rendered.noneOptionIndex < 0)
	return rendered, true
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

func elicitationHasAnyOf(property map[string]any) bool {
	items, ok := property["items"].(map[string]any)
	if !ok {
		return false
	}
	_, ok = items["anyOf"]
	return ok
}

// elicitationChoicesRenderable reports whether the rendered choices survive the
// domain's own question validation. Duplicate labels and a multiple question
// without options are rejected there, so a provider offering them would abort
// the whole form at ask time; the field is unrenderable instead and the
// partial-form path drops it.
func elicitationChoicesRenderable(labels []string, multiple bool) bool {
	// The question text is validated separately; only the choice shape matters here.
	_, err := toolspkg.ClarifyQuestion{
		Question: "choices",
		Choices:  labels,
		Multiple: multiple,
	}.Normalize()
	return err == nil
}

// elicitationOptions reads the ACP form select shape (oneOf const/title for a
// single-select, items.anyOf const/title for a multi-select) and returns parallel
// labels and provider values. It bounds the list to MaxClarifyChoicesRendered and
// reports how many provider options were dropped.
func elicitationOptions(
	property map[string]any,
	kind string,
) (
	labels, values []string,
	multiple bool,
	dropped int,
	err error,
) {
	entries, multiple, err := elicitationOptionEntries(property, kind)
	if err != nil || len(entries) == 0 {
		return nil, nil, multiple, 0, err
	}
	if len(entries) > toolspkg.MaxClarifyChoicesRendered {
		dropped = len(entries) - toolspkg.MaxClarifyChoicesRendered
		entries = entries[:toolspkg.MaxClarifyChoicesRendered]
	}
	labels = make([]string, 0, len(entries))
	values = make([]string, 0, len(entries))
	for index, entry := range entries {
		option, ok := entry.(map[string]any)
		if !ok {
			return nil, nil, multiple, 0, fmt.Errorf("option[%d] is not an object", index)
		}
		rawConst, exists := option["const"]
		if !exists {
			return nil, nil, multiple, 0, fmt.Errorf("option[%d] has no const", index)
		}
		// Preserve the provider value byte for byte: the accepted content is
		// validated against the requested schema. Only the label is trimmed.
		value, ok := rawConst.(string)
		if !ok {
			return nil, nil, multiple, 0, fmt.Errorf("option[%d] const is not a string", index)
		}
		if value == "" {
			return nil, nil, multiple, 0, fmt.Errorf("option[%d] const is empty, unsupported", index)
		}
		label := elicitationStringField(option, "title")
		if label == "" {
			label = value
		}
		labels = append(labels, label)
		values = append(values, value)
	}
	return labels, values, multiple, dropped, nil
}

// elicitationOptionEntries selects the provider list: oneOf for a single-select,
// items.anyOf for a multi-select. The declared property type owns the dispatch, so
// a string property keeps the free-text path even when it carries an items.anyOf
// the provider should not have declared.
func elicitationOptionEntries(property map[string]any, kind string) ([]any, bool, error) {
	if kind != elicitationFieldArray {
		raw, exists := property["oneOf"]
		if !exists {
			return nil, false, nil
		}
		entries, err := elicitationOptionList(raw, "oneOf")
		return entries, false, err
	}
	items, ok := property["items"].(map[string]any)
	if !ok {
		return nil, false, nil
	}
	raw, exists := items["anyOf"]
	if !exists {
		return nil, false, nil
	}
	entries, err := elicitationOptionList(raw, "items.anyOf")
	return entries, true, err
}

func elicitationOptionList(raw any, field string) ([]any, error) {
	entries, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an array", field)
	}
	return entries, nil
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
		if err := addElicitationAnswer(content, question, answer); err != nil {
			return nil, err
		}
	}
	return content, nil
}

// addElicitationAnswer maps one normalized answer into the provider content map.
func addElicitationAnswer(
	content map[string]any,
	question elicitationQuestion,
	answer toolspkg.ClarifyAnswer,
) error {
	if question.multiple {
		return addElicitationChoiceSet(content, question, answer)
	}
	if answer.Choice != nil {
		if len(question.values) == 0 || *answer.Choice < 0 || *answer.Choice >= len(question.values) {
			return fmt.Errorf("choice %d is out of range", *answer.Choice)
		}
		content[question.key] = question.values[*answer.Choice]
		if note := strings.TrimSpace(answer.Text); note != "" && question.customKey != "" {
			content[question.customKey] = note
		}
		return nil
	}
	if len(answer.ChoiceIndices) > 0 {
		return fmt.Errorf("question %q accepts a single choice", question.key)
	}
	text := strings.TrimSpace(answer.Text)
	if text == "" {
		return fmt.Errorf("question %q has no answer", question.key)
	}
	if len(question.values) > 0 && (question.customKey == "" || question.question.ChoicesOnly) {
		return fmt.Errorf("question %q only accepts a listed choice", question.key)
	}
	key := question.key
	if question.customKey != "" {
		key = question.customKey
		if question.noneOptionIndex >= 0 && question.noneOptionIndex < len(question.values) {
			content[question.key] = question.values[question.noneOptionIndex]
		}
	}
	content[key] = text
	return nil
}

// addElicitationChoiceSet writes a multiple answer as the marked provider consts,
// in the provider's declared order, plus the optional custom companion.
func addElicitationChoiceSet(
	content map[string]any,
	question elicitationQuestion,
	answer toolspkg.ClarifyAnswer,
) error {
	if answer.Choice != nil {
		return fmt.Errorf("question %q accepts a set of choices", question.key)
	}
	if text := strings.TrimSpace(answer.Text); text != "" {
		if question.customKey == "" || question.question.ChoicesOnly {
			return fmt.Errorf("question %q only accepts listed choices", question.key)
		}
		content[question.customKey] = text
	}
	indices := append([]int(nil), answer.ChoiceIndices...)
	slices.Sort(indices)
	selected := make([]string, 0, len(indices))
	for _, selectedIndex := range indices {
		if selectedIndex < 0 || selectedIndex >= len(question.values) {
			return fmt.Errorf("choice %d is out of range", selectedIndex)
		}
		selected = append(selected, question.values[selectedIndex])
	}
	content[question.key] = selected
	return nil
}

// Native agy titles contain the question, while other providers can use titles as short labels.
func elicitationQuestionText(question elicitationQuestion, single, nativeAgy bool) string {
	if nativeAgy && question.title != "" {
		return question.title
	}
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
