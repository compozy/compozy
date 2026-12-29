package tools

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Match complete strings so numeric formatting only touches JSON numbers.
var sdkSchemaNumberToken = regexp.MustCompile(`"([^"\\]|\\.)*"|-?[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?`)

// CanonicalJSON returns the daemon's identity encoding, which escapes U+2028 and U+2029.
func CanonicalJSON(raw json.RawMessage) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, NewValidationError("json", ReasonSchemaInvalid, "json value is required")
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, NewValidationError("json", ReasonSchemaInvalid, err.Error())
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, NewValidationError("json", ReasonSchemaInvalid, err.Error())
		}
		return nil, NewValidationError("json", ReasonSchemaInvalid, "multiple JSON values are not allowed")
	}

	var builder strings.Builder
	if err := appendCanonicalValue(&builder, value); err != nil {
		return nil, err
	}
	return []byte(builder.String()), nil
}

// SchemaDigest returns the daemon's published SHA-256 identity for a JSON Schema subtree.
func SchemaDigest(raw json.RawMessage) (string, error) {
	if err := ValidateJSONObject("schema", raw, true); err != nil {
		return "", err
	}
	canonical, err := CanonicalJSON(raw)
	if err != nil {
		return "", err
	}
	return hashCanonicalSchema(canonical), nil
}

// TypeScriptSeparatorSchemaDigest returns an SDK digest when the schema has separators and each number round-trips.
func TypeScriptSeparatorSchemaDigest(raw json.RawMessage) (string, error) {
	if err := ValidateJSONObject("schema", raw, true); err != nil {
		return "", err
	}
	canonical := jsontext.Value(bytes.Clone(raw))
	if err := canonical.Format(jsontext.ReorderRawObjects(true)); err != nil {
		return "", fmt.Errorf("canonicalize TypeScript schema: %w", err)
	}
	if !bytes.ContainsAny(canonical, "\u2028\u2029") {
		return "", nil
	}
	lossless := true
	canonical = sdkSchemaNumberToken.ReplaceAllFunc(canonical, func(token []byte) []byte {
		if !lossless || token[0] == '"' {
			return token
		}
		formatted := typeScriptSchemaNumber(token)
		lossless = formatted != nil
		return formatted
	})
	if !lossless {
		return "", nil
	}
	return hashCanonicalSchema(canonical), nil
}

func typeScriptSchemaNumber(token []byte) []byte {
	original := string(token)
	value, err := strconv.ParseFloat(original, 64)
	if err != nil {
		return nil
	}
	if value == 0 {
		value = 0 // The SDK serializes both signs of zero as 0.
	}
	formatted := jsontext.Float(value).String()
	if original != formatted {
		exact, exactOK := new(big.Rat).SetString(original)
		roundTrip, roundTripOK := new(big.Rat).SetString(formatted)
		if !exactOK || !roundTripOK || exact.Cmp(roundTrip) != 0 {
			return nil
		}
	}
	return []byte(strings.Replace(formatted, "e+", "e", 1))
}

func hashCanonicalSchema(canonical []byte) string {
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// DescriptorWithSchemaDigests returns a descriptor with canonical schema digests populated.
func DescriptorWithSchemaDigests(descriptor Descriptor) (Descriptor, error) {
	descriptor.Editable = slices.Clone(descriptor.Editable)
	descriptor.ToolPresentation = CloneToolPresentation(descriptor.ToolPresentation)
	descriptor.ToolExecutionMetadata = CloneToolExecutionMetadata(descriptor.ToolExecutionMetadata)
	inputDigest, err := SchemaDigest(descriptor.InputSchema)
	if err != nil {
		return Descriptor{}, wrapField(err, "input_schema")
	}
	if existing := strings.TrimSpace(descriptor.InputSchemaDigest); existing != "" && existing != inputDigest {
		return Descriptor{}, NewValidationError(
			"input_schema_digest",
			ReasonRuntimeDescriptorMismatch,
			"input schema digest does not match input_schema",
		)
	}
	descriptor.InputSchemaDigest = inputDigest

	if len(bytes.TrimSpace(descriptor.OutputSchema)) == 0 {
		descriptor.OutputSchemaDigest = ""
		return descriptor, nil
	}
	outputDigest, err := SchemaDigest(descriptor.OutputSchema)
	if err != nil {
		return Descriptor{}, wrapField(err, "output_schema")
	}
	if existing := strings.TrimSpace(descriptor.OutputSchemaDigest); existing != "" && existing != outputDigest {
		return Descriptor{}, NewValidationError(
			"output_schema_digest",
			ReasonRuntimeDescriptorMismatch,
			"output schema digest does not match output_schema",
		)
	}
	descriptor.OutputSchemaDigest = outputDigest
	if err := populateResultViewDigests(&descriptor); err != nil {
		return Descriptor{}, err
	}
	return descriptor, nil
}

func appendCanonicalValue(builder *strings.Builder, value any) error {
	switch typed := value.(type) {
	case nil:
		builder.WriteString("null")
	case bool:
		if typed {
			builder.WriteString("true")
		} else {
			builder.WriteString("false")
		}
	case string:
		builder.WriteString(quoteJSONString(typed))
	case json.Number:
		number, err := canonicalNumber(typed)
		if err != nil {
			return err
		}
		builder.WriteString(number)
	case []any:
		builder.WriteByte('[')
		for i, item := range typed {
			if i > 0 {
				builder.WriteByte(',')
			}
			if err := appendCanonicalValue(builder, item); err != nil {
				return err
			}
		}
		builder.WriteByte(']')
	case map[string]any:
		keys := slices.Sorted(maps.Keys(typed))
		builder.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				builder.WriteByte(',')
			}
			builder.WriteString(quoteJSONString(key))
			builder.WriteByte(':')
			if err := appendCanonicalValue(builder, typed[key]); err != nil {
				return err
			}
		}
		builder.WriteByte('}')
	default:
		return NewValidationError("json", ReasonSchemaInvalid, fmt.Sprintf("unsupported JSON value %T", value))
	}
	return nil
}

func quoteJSONString(value string) string {
	for i := range len(value) {
		if value[i] < 0x20 || value[i] >= 0x80 || value[i] == '"' || value[i] == '\\' {
			return quoteEscapedJSONString(value)
		}
	}
	return `"` + value + `"`
}

func quoteEscapedJSONString(value string) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return strconv.Quote(value)
	}
	return strings.TrimSpace(buffer.String())
}

func canonicalNumber(number json.Number) (string, error) {
	raw := number.String()
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return "", NewValidationError("json.number", ReasonSchemaInvalid, err.Error())
	}
	if parsed == 0 {
		return "0", nil
	}
	if !strings.ContainsAny(raw, ".eE") {
		return raw, nil
	}
	canonical := strconv.FormatFloat(parsed, 'g', -1, 64)
	canonical = strings.ReplaceAll(canonical, "e+", "e")
	return canonical, nil
}
