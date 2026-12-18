package acp

import (
	"cmp"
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
	// A Codex companion is folded into its parent, so it renders on its own only
	// when no rendered parent took it. The inverse index tells the release pass
	// which companions belong to a parent.
	companionParents := make(map[string]string, len(noteCompanions))
	for parentKey, companionKey := range noteCompanions {
		companionParents[companionKey] = parentKey
	}
	rendered, dropped, droppedKeys, folded := renderElicitationProperties(
		keys,
		schema.Properties,
		message,
		nativeAgy,
		required,
		noteCompanions,
		companionParents,
		codexForm,
	)
	// A companion whose parent dropped renders as its own free-text question,
	// so the form still asks what its parent would have asked. The release pass
	// runs after the render pass, so a companion key that sorts before its
	// parent is still released. A companion that cannot render is dropped.
	released, releasedDropped := releaseElicitationCompanions(
		keys,
		schema.Properties,
		companionParents,
		folded,
		droppedKeys,
		message,
	)
	dropped = append(dropped, releasedDropped...)
	questions := make([]elicitationQuestion, 0, len(keys))
	for _, key := range keys {
		if question, ok := rendered[key]; ok {
			questions = append(questions, question)
			continue
		}
		if question, ok := released[key]; ok {
			questions = append(questions, question)
		}
	}
	if len(questions) == 0 {
		return nil, dropped, fmt.Errorf("%w: form has no renderable properties", ErrElicitationUnsupported)
	}
	if nativeAgy {
		sortAgyElicitationQuestions(questions)
	}
	single := len(questions) == 1
	for index := range questions {
		item := &questions[index]
		item.question.Question, item.question.Description = elicitationQuestionText(*item, single)
	}
	return questions, dropped, nil
}

// renderElicitationProperties renders every renderable property of the form.
// It returns the rendered questions keyed by property, the properties this
// client could not render, the same dropped set for lookup, and the companions
// a rendered parent consumed.
func renderElicitationProperties(
	keys []string,
	properties map[string]any,
	message string,
	nativeAgy bool,
	required map[string]struct{},
	noteCompanions map[string]string,
	companionParents map[string]string,
	codexForm bool,
) (map[string]elicitationQuestion, []string, map[string]struct{}, map[string]struct{}) {
	rendered := make(map[string]elicitationQuestion, len(keys))
	dropped := make([]string, 0)
	// droppedKeys holds the properties this client could not render.
	droppedKeys := make(map[string]struct{}, len(keys))
	// folded holds the companions a rendered parent consumed.
	folded := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, isCompanion := companionParents[key]; isCompanion {
			continue
		}
		if _, skip := folded[key]; skip {
			continue
		}
		property, ok := properties[key].(map[string]any)
		if !ok {
			dropped = append(dropped, key)
			droppedKeys[key] = struct{}{}
			continue
		}
		question, renderable := renderElicitationProperty(
			key, property, message, nativeAgy, properties, required, noteCompanions, folded, codexForm,
		)
		if !renderable {
			dropped = append(dropped, key)
			droppedKeys[key] = struct{}{}
			continue
		}
		rendered[key] = question
	}
	return rendered, dropped, droppedKeys, folded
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
		// The count check above proves the index is in range; the analyzer
		// cannot carry that proof across the two slices.
		answer := answers[index] //nolint:gosec // G602: len(questions) == len(answers) is checked above
		if answer.Fallback || answer.Canceled || answer.Pending {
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

// elicitationQuestionText renders the title and the description a provider
// declared. A provider without a title falls back to its description, its
// message, or the property key.
func elicitationQuestionText(question elicitationQuestion, single bool) (string, string) {
	if question.title == "" {
		return cmp.Or(question.description, question.message, question.key), ""
	}
	description := question.description
	if single && description == "" && question.message != question.title {
		description = question.message
	}
	return question.title, description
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
