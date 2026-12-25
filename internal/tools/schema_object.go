package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	maxSchemaViolations     = 5
	maxPermittedSchemaNames = 20
)

// validateSchemaObjectNode reports up to maxSchemaViolations in a stable order, so one answer
// lets the caller correct more than one argument.
func (v schemaValidator) validateSchemaObjectNode(path string, schema map[string]json.RawMessage, value any) error {
	objectValue, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	required, err := schemaStringArray(schema["required"])
	if err != nil {
		return fmt.Errorf("%s.required: %w", path, err)
	}
	properties, err := schemaProperties(schema["properties"])
	if err != nil {
		return fmt.Errorf("%s.properties: %w", path, err)
	}
	found := &schemaValidationError{}
	for _, field := range required {
		if _, ok := objectValue[field]; !ok {
			if err := found.collect(schemaViolation(path+"."+field, "required field missing")); err != nil {
				return err
			}
		}
	}
	names := slices.Sorted(maps.Keys(properties))
	for _, key := range names {
		childValue, ok := objectValue[key]
		if !ok {
			continue
		}
		if err := found.collect(v.validateSchemaNode(path+"."+key, properties[key], childValue)); err != nil {
			return err
		}
	}
	if additionalPropertiesFalse(schema["additionalProperties"]) {
		for key := range objectValue {
			if _, ok := properties[key]; !ok {
				// The submitted name stays private. The permitted names come from the published schema.
				if err := found.collect(schemaViolation(path, "%s", unknownArgumentText(names))); err != nil {
					return err
				}
				break
			}
		}
	}
	if len(found.messages) == 0 {
		return nil
	}
	return found
}

// collect adds the violations of err. It returns err when the schema itself is invalid.
func (e *schemaValidationError) collect(err error) error {
	if err == nil {
		return nil
	}
	violation, ok := errors.AsType[*schemaValidationError](err)
	if !ok {
		return err
	}
	remaining := maxSchemaViolations - len(e.messages)
	e.messages = append(e.messages, violation.messages[:min(remaining, len(violation.messages))]...)
	return nil
}

func unknownArgumentText(permitted []string) string {
	if len(permitted) == 0 {
		return "unknown argument; no arguments are permitted"
	}
	listed := permitted[:min(maxPermittedSchemaNames, len(permitted))]
	text := "unknown argument; permitted: " + strings.Join(listed, ", ")
	if omitted := len(permitted) - len(listed); omitted > 0 {
		text += fmt.Sprintf(" and %d more", omitted)
	}
	return text
}
