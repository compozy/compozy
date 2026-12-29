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

// wireElicitationSchema preserves provider-specific field definitions.
// Render each field separately so an unsupported optional field cannot
// invalidate the other questions in a form.
type wireElicitationSchema struct {
	Description *string                      `json:"description,omitempty"`
	Properties  map[string]any               `json:"properties"`
	Required    []string                     `json:"required,omitempty"`
	Title       *string                      `json:"title,omitempty"`
	Type        acpsdk.ElicitationSchemaType `json:"type,omitempty"`
}

func (schema wireElicitationSchema) requiredKeys() (map[string]struct{}, error) {
	if schema.Type != "" && schema.Type != acpsdk.ElicitationSchemaTypeObject {
		return nil, fmt.Errorf("%w: the form schema must describe an object", ErrElicitationUnsupported)
	}
	required := make(map[string]struct{}, len(schema.Required))
	for _, key := range schema.Required {
		if _, exists := schema.Properties[key]; !exists {
			return nil, fmt.Errorf(
				"%w: the form has no definition for required field %q",
				ErrElicitationUnsupported,
				key,
			)
		}
		required[key] = struct{}{}
	}
	return required, nil
}

// elicitationQuestions renders a provider form as operator questions. String,
// boolean and select fields are representable: oneOf and enum selects answer
// with one choice, items.anyOf selects answer with a set. A form without fields
// asks for an approval. An optional field this client cannot render is dropped.
// The form is unsupported when nothing is renderable, or when a required field
// is not, because the provider refuses an answer without that field.
func elicitationQuestions(
	message string,
	schema wireElicitationSchema,
	requestMeta map[string]any,
	nativeAgy bool,
) ([]elicitationQuestion, []string, error) {
	required, err := schema.requiredKeys()
	if err != nil {
		return nil, nil, err
	}
	if len(schema.Properties) == 0 {
		question, err := elicitationApprovalQuestion(message)
		if err != nil {
			return nil, nil, err
		}
		return []elicitationQuestion{question}, nil, nil
	}
	keys := make([]string, 0, len(schema.Properties))
	for key := range schema.Properties {
		keys = append(keys, key)
	}
	slices.Sort(keys)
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
	for _, key := range schema.Required {
		if _, missing := droppedKeys[key]; !missing {
			continue
		}
		// The released note of a Codex question asks in the place of its parent.
		if _, asked := released[noteCompanions[key]]; !asked {
			return nil, dropped, fmt.Errorf("%w: required field %q is not renderable", ErrElicitationUnsupported, key)
		}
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
	choices, err := elicitationOptions(property)
	if err != nil || !elicitationChoicesRenderable(choices) {
		return elicitationQuestion{}, false
	}
	rendered := elicitationQuestion{
		key:             key,
		noneOptionIndex: -1,
		values:          choices.values,
		boolean:         choices.boolean,
		multiple:        choices.multiple,
		description:     elicitationStringField(property, "description"),
		title:           elicitationStringField(property, "title"),
		message:         strings.TrimSpace(message),
		question: toolspkg.ClarifyQuestion{
			Choices:            choices.labels,
			ChoiceDescriptions: choices.descriptions,
			Multiple:           choices.multiple,
			TruncatedChoices:   choices.truncated,
		},
	}
	if len(choices.labels) == 0 {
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

// elicitationContent maps normalized answers back to the requested schema.
func elicitationContent(
	questions []elicitationQuestion,
	answers []toolspkg.ClarifyAnswer,
) (map[string]acpsdk.ElicitationContentValue, error) {
	if len(questions) != len(answers) {
		return nil, errors.New("answer count does not match question count")
	}
	content := make(map[string]acpsdk.ElicitationContentValue, len(answers))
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
	content map[string]acpsdk.ElicitationContentValue,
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
		if question.approval {
			return nil
		}
		content[question.key] = question.choiceValue(*answer.Choice)
		if note := strings.TrimSpace(answer.Text); note != "" && question.customKey != "" {
			content[question.customKey] = acpsdk.NewElicitationContentValueString(note)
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
			content[question.key] = acpsdk.NewElicitationContentValueString(question.values[question.noneOptionIndex])
		}
	}
	content[key] = acpsdk.NewElicitationContentValueString(text)
	return nil
}

// addElicitationChoiceSet writes a multiple answer as the marked provider consts,
// in the provider's declared order, plus the optional custom companion.
func addElicitationChoiceSet(
	content map[string]acpsdk.ElicitationContentValue,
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
		content[question.customKey] = acpsdk.NewElicitationContentValueString(text)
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
	content[question.key] = acpsdk.NewElicitationContentValueStringArray(selected...)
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

// showElicitationMessage puts the form message before the description of the
// first question. The form of an MCP server explains the request only there.
func showElicitationMessage(questions []elicitationQuestion) {
	first := &questions[0]
	question := &first.question
	switch first.message {
	case "", question.Question, question.Description:
		return
	}
	if question.Description == "" {
		question.Description = first.message
		return
	}
	question.Description = first.message + "\n\n" + question.Description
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
