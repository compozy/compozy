package transcriptblock

import "slices"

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
