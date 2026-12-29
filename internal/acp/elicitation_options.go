package acp

import (
	"errors"
	"fmt"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	// elicitationField* name the JSON Schema types this client renders.
	elicitationFieldString  = "string"
	elicitationFieldBoolean = "boolean"
	elicitationFieldArray   = "array"
	// elicitationTrue and elicitationFalse are the values of a boolean field.
	elicitationTrue  = "true"
	elicitationFalse = "false"
	// elicitationRefuseChoice is the index of "Decline" in an approval question.
	elicitationRefuseChoice = 1
)

// elicitationChoices holds the parallel labels, descriptions and provider values
// of one field. A field without choices takes free text. A boolean field keeps
// its values as text and sends them as JSON booleans.
type elicitationChoices struct {
	labels       []string
	descriptions []string
	values       []string
	boolean      bool
	multiple     bool
	truncated    int
}

// elicitationApprovalQuestion renders a form without fields. An MCP server uses
// that form to ask for an approval, and its message is the question.
func elicitationApprovalQuestion(message string) (elicitationQuestion, error) {
	text := strings.TrimSpace(message)
	if text == "" {
		return elicitationQuestion{}, fmt.Errorf("%w: form has no properties and no message", ErrElicitationUnsupported)
	}
	return elicitationQuestion{
		approval:        true,
		noneOptionIndex: -1,
		message:         text,
		values:          []string{elicitationOutcomeAccept, elicitationOutcomeDecline},
		question: toolspkg.ClarifyQuestion{
			Question:    text,
			Choices:     []string{"Accept", "Decline"},
			ChoicesOnly: true,
		},
	}, nil
}

// elicitationRefused reports that the operator refused an approval question.
func elicitationRefused(questions []elicitationQuestion, answers []toolspkg.ClarifyAnswer) bool {
	if len(questions) != 1 || len(answers) != 1 || !questions[0].approval {
		return false
	}
	choice := answers[0].Choice
	return choice != nil && *choice == elicitationRefuseChoice
}

// choiceValue returns the provider value of one choice in its schema type.
func (q elicitationQuestion) choiceValue(index int) acpsdk.ElicitationContentValue {
	if q.boolean {
		return acpsdk.NewElicitationContentValueBoolean(q.values[index] == elicitationTrue)
	}
	return acpsdk.NewElicitationContentValueString(q.values[index])
}

// elicitationChoicesRenderable reports whether the rendered choices survive the
// domain's own question validation. Duplicate labels and a multiple question
// without options are rejected there, so a provider offering them would abort
// the whole form at ask time; the field is unrenderable instead and the
// partial-form path drops it.
func elicitationChoicesRenderable(choices elicitationChoices) bool {
	// The question text is validated separately; only the choice shape matters here.
	_, err := toolspkg.ClarifyQuestion{
		Question: "choices",
		Choices:  choices.labels,
		Multiple: choices.multiple,
	}.Normalize()
	return err == nil
}

// elicitationOptions reads the choices of one form field: const, title and
// description from oneOf or items.anyOf, the plain values of an enum, or the two
// values of a boolean. It bounds the list to MaxClarifyChoicesRendered and
// reports how many provider options were dropped.
func elicitationOptions(property map[string]any) (elicitationChoices, error) {
	kind := elicitationStringField(property, "type")
	if kind == elicitationFieldBoolean {
		return elicitationChoices{
			labels:  []string{"Yes", "No"},
			values:  []string{elicitationTrue, elicitationFalse},
			boolean: true,
		}, nil
	}
	entries, err := elicitationOptionEntries(property, kind)
	choices := elicitationChoices{multiple: kind == elicitationFieldArray}
	if err != nil || len(entries) == 0 {
		return choices, err
	}
	if len(entries) > toolspkg.MaxClarifyChoicesRendered {
		choices.truncated = len(entries) - toolspkg.MaxClarifyChoicesRendered
		entries = entries[:toolspkg.MaxClarifyChoicesRendered]
	}
	described := false
	for index, entry := range entries {
		option, ok := entry.(map[string]any)
		if !ok {
			return elicitationChoices{}, fmt.Errorf("option[%d] is not an object", index)
		}
		rawConst, exists := option["const"]
		if !exists {
			return elicitationChoices{}, fmt.Errorf("option[%d] has no const", index)
		}
		// Preserve the provider value byte for byte: the accepted content is
		// validated against the requested schema. Only the label is trimmed.
		value, ok := rawConst.(string)
		if !ok {
			return elicitationChoices{}, fmt.Errorf("option[%d] const is not a string", index)
		}
		if value == "" {
			return elicitationChoices{}, fmt.Errorf("option[%d] const is empty, unsupported", index)
		}
		label := elicitationStringField(option, "title")
		if label == "" {
			label = value
		}
		description := elicitationStringField(option, "description")
		described = described || description != ""
		choices.labels = append(choices.labels, label)
		choices.descriptions = append(choices.descriptions, description)
		choices.values = append(choices.values, value)
	}
	// The question contract takes a description for each choice or none.
	if !described {
		choices.descriptions = nil
	}
	return choices, nil
}

// elicitationOptionEntries selects the provider list: oneOf or enum for a
// single-select, items.anyOf for a multi-select. The declared property type owns
// the dispatch, so a string property keeps the free-text path even when it
// carries an items.anyOf the provider should not have declared.
func elicitationOptionEntries(property map[string]any, kind string) ([]any, error) {
	switch kind {
	case elicitationFieldString:
		if raw, exists := property["oneOf"]; exists {
			return elicitationOptionList(raw, "oneOf")
		}
		if raw, exists := property["enum"]; exists {
			return elicitationEnumEntries(raw, property["enumNames"])
		}
		return nil, nil
	case elicitationFieldArray:
		items, ok := property["items"].(map[string]any)
		if !ok {
			return nil, errors.New("array has no items")
		}
		raw, exists := items["anyOf"]
		if !exists {
			return nil, errors.New("array has no items.anyOf")
		}
		return elicitationOptionList(raw, "items.anyOf")
	default:
		return nil, fmt.Errorf("type %q is not supported", kind)
	}
}

// elicitationEnumEntries gives a plain enum the shape of a oneOf list. The
// labels come from enumNames when the server sent one name for each value.
func elicitationEnumEntries(rawValues, rawNames any) ([]any, error) {
	values, err := elicitationOptionList(rawValues, "enum")
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, errors.New("enum has no values")
	}
	names, ok := rawNames.([]any)
	named := ok && len(names) == len(values)
	entries := make([]any, 0, len(values))
	for index, value := range values {
		entry := map[string]any{"const": value}
		if named {
			entry["title"] = names[index]
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func elicitationOptionList(raw any, field string) ([]any, error) {
	entries, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an array", field)
	}
	return entries, nil
}
