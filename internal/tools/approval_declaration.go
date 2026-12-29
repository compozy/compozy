package tools

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/compozy/compozy/internal/redact"
)

const (
	approvalActorHuman     = "human"
	approvalFieldEmailList = "email_list"
	approvalFieldText      = "text"
)

// ValidateApprovalDeclaration only accepts explicit input properties. An open
// object or an external schema reference cannot authorize a field.
func ValidateApprovalDeclaration(schema json.RawMessage, fields []EditableField, key string) error {
	if len(fields) == 0 && key == "" {
		return nil
	}
	if key != "" && !approvalSchemaPath(schema, key, approvalFieldText) {
		return NewValidationError(
			"approval.idempotency_key",
			ReasonSchemaInvalid,
			"Specify a string field in the input schema.",
		)
	}
	paths := make(map[string]bool, len(fields))
	for i, field := range fields {
		name := fmt.Sprintf("approval.editable[%d]", i)
		if strings.TrimSpace(field.Label) == "" || strings.ContainsFunc(field.Label, unicode.IsControl) ||
			redact.String(field.Label) != field.Label {
			return NewValidationError(
				name+".label",
				ReasonSchemaInvalid,
				"Specify a label without credentials or control characters.",
			)
		}
		if field.Kind != approvalFieldText && field.Kind != "multiline" && field.Kind != approvalFieldEmailList {
			return NewValidationError(name+".kind", ReasonSchemaInvalid, "Use text, multiline, or email_list.")
		}
		if paths[field.Path] || overlapsApprovalKey(field.Path, key) ||
			!approvalSchemaPath(schema, field.Path, field.Kind) {
			return NewValidationError(
				name+".path",
				ReasonSchemaInvalid,
				"Specify a unique editable field in the input schema.",
			)
		}
		paths[field.Path] = true
	}
	return nil
}

func overlapsApprovalKey(path, key string) bool {
	return key != "" && (path == key || strings.HasPrefix(path, key+"/") || strings.HasPrefix(key, path+"/"))
}

func approvalProperty(root json.RawMessage, path string) map[string]json.RawMessage {
	ptr := jsontext.Pointer(path)
	if path == "" || !ptr.IsValid() || strings.ContainsFunc(path, unicode.IsControl) {
		return nil
	}
	node, err := decodeSchemaNode(root)
	if err != nil {
		return nil
	}
	for token := range ptr.Tokens() {
		if sensitiveMetadataKey(token) {
			return nil
		}
		node = approvalSchemaRef(root, node)
		types, err := schemaTypes(node["type"])
		if err != nil {
			return nil
		}
		if slices.Contains(types, schemaTypeArray) {
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || strconv.Itoa(index) != token {
				return nil
			}
			items, err := decodeSchemaArrayItems(node)
			if err != nil {
				return nil
			}
			node, _ = items.at(index)
		} else {
			props, err := schemaProperties(node["properties"])
			if err != nil {
				return nil
			}
			node = props[token]
		}
		if node == nil {
			return nil
		}
	}
	return approvalSchemaRef(root, node)
}

func approvalSchemaPath(root json.RawMessage, path, kind string) bool {
	node := approvalProperty(root, path)
	types, err := schemaTypes(node["type"])
	if err != nil {
		return false
	}
	if slices.Contains(types, schemaTypeString) {
		return true
	}
	if kind != approvalFieldEmailList || !slices.Contains(types, schemaTypeArray) {
		return false
	}
	items, err := decodeSchemaArrayItems(node)
	if err != nil || !items.hasRest || len(items.prefix) > 0 {
		return false
	}
	types, err = schemaTypes(approvalSchemaRef(root, items.rest)["type"])
	return err == nil && slices.Contains(types, schemaTypeString)
}

func approvalSchemaRef(root json.RawMessage, node map[string]json.RawMessage) map[string]json.RawMessage {
	for range 128 {
		raw, ok := node["$ref"]
		if !ok {
			return node
		}
		var ref string
		if json.Unmarshal(raw, &ref) != nil || !strings.HasPrefix(ref, "#") {
			return nil
		}
		path, err := url.PathUnescape(ref[1:])
		if err != nil || !jsontext.Pointer(path).IsValid() {
			return nil
		}
		node, err = resolveSchemaPointer(root, jsontext.Pointer(path))
		if err != nil {
			return nil
		}
	}
	return nil
}

// EditableInputFields omits optional fields that the bound call did not supply.
func EditableInputFields(d Descriptor, raw json.RawMessage) []EditableField {
	if d.ToolExecutionMetadata == nil || len(d.Editable) == 0 {
		return nil
	}
	var input any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&input) != nil {
		return nil
	}
	var fields []EditableField
	for _, field := range d.Editable {
		value := input
		for token := range jsontext.Pointer(field.Path).Tokens() {
			value, _ = approvalChild(value, token)
		}
		switch value.(type) {
		case string:
			fields = append(fields, field)
		case []any:
			if field.Kind == approvalFieldEmailList {
				fields = append(fields, field)
			}
		}
	}
	return fields
}

// ValidateEditedInput verifies the original declaration and the complete final input.
func ValidateEditedInput(d Descriptor, status *ApprovalStatus, raw json.RawMessage) error {
	metadata := d.ExecutionMetadata()
	if err := ValidateApprovalDeclaration(d.InputSchema, metadata.Editable, metadata.IdempotencyKey); err != nil {
		return err
	}
	fields := EditableInputFields(d, status.Args)
	for _, field := range status.EditableInput {
		if !slices.Contains(fields, field) {
			return &ApprovalEditError{Path: field.Path, Err: ErrApprovalInvalid}
		}
	}
	if err := checkResultViewSelector(d, raw); err != nil {
		return err
	}
	v := schemaValidator{enforceMaxLength: true}
	if err := v.validateJSONSchemaValue(d.ID, d.InputSchema, raw); err != nil {
		var input any
		if json.Unmarshal(raw, &input) == nil {
			for _, field := range fields {
				value := input
				for token := range jsontext.Pointer(field.Path).Tokens() {
					value, _ = approvalChild(value, token)
				}
				v.refs = &schemaReferences{root: d.InputSchema}
				if v.validateSchemaNode("$", approvalProperty(d.InputSchema, field.Path), value) != nil {
					return &ApprovalEditError{Path: field.Path, Err: err}
				}
			}
		}
		return err
	}
	return nil
}
