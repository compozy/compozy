package transcriptblock

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/redact"
)

var (
	blockTextFields = redact.NewJSONFieldSet([]string{"content", "message", "props", "url"})

	// ErrRedaction reports a block that cannot be redacted and must not be sent.
	ErrRedaction = errors.New("transcript block: block could not be redacted")
)

// RedactBlock removes registered secrets from a block.
// It keeps keys, protocol strings, and ordinary numbers so that the block stays valid.
// The flag is true when the returned block differs from the input block.
func RedactBlock(block Block, secrets *redact.SecretSnapshot) (Block, bool, error) {
	wire, err := json.Marshal(block)
	if err != nil {
		return Block{}, false, ErrRedaction
	}
	safe, ok := redact.ProcessEngine().RedactJSONText(
		string(wire), blockTextFields, secrets, ProtectProtocolString, ClearSensitiveArray,
	)
	if !ok {
		return Block{}, false, ErrRedaction
	}
	if safe == string(wire) {
		return block, false, nil
	}
	var redacted Block
	if err := jsonv2.Unmarshal(
		[]byte(safe), &redacted, json.DefaultOptionsV1(), jsonv2.RejectUnknownMembers(true),
	); err != nil {
		return Block{}, false, ErrRedaction
	}
	return redacted, true, nil
}

// ProtectProtocolString identifies string values required to interpret a block.
func ProtectProtocolString(path []string, _ string) bool {
	if len(path) == 0 {
		return false
	}
	propsIndex := slices.Index(path, "props")
	if propsIndex == -1 {
		switch path[len(path)-1] {
		case "block", "type", "id":
			return true
		}
		return false
	}

	props := path[propsIndex+1:]
	if len(props) >= 2 && props[0] == propItems && props[1] == "input" {
		return false
	}
	if isTableCellPropPath(props) {
		return false
	}
	switch path[len(path)-1] {
	case "id", "key", "handler", "tool", "app",
		propKind, propTone, propFormat, propVariant, "direction", "gap", "weight", "size",
		"goodWhen", "aspect", "align", "state":
		return true
	default:
		return false
	}
}

// ClearSensitiveArray keeps redacted sparklines valid because their cells require numeric arrays.
func ClearSensitiveArray(path []string) bool {
	propsIndex := slices.Index(path, "props")
	return propsIndex >= 0 && isTableCellPropPath(path[propsIndex+1:])
}

func isTableCellPropPath(props []string) bool {
	return len(props) == 3 && (props[0] == propRows || props[0] == "totals") && props[1] == propCells
}
