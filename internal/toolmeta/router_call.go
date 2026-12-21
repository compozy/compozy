package toolmeta

import (
	"encoding/json"
	"errors"
)

const RouterToolID = "compozy__tool_call"

type RouterCall struct {
	InnerToolID string
	Arguments   json.RawMessage
}

// ParseRouterCall accepts only the canonical router envelope. It never parses provider prose.
func ParseRouterCall(toolID string, rawInput json.RawMessage) (RouterCall, bool, error) {
	if toolID != RouterToolID {
		return RouterCall{}, false, nil
	}
	var fields map[string]json.RawMessage
	var call RouterCall
	if json.Unmarshal(rawInput, &fields) != nil || json.Unmarshal(fields["tool_id"], &call.InnerToolID) != nil ||
		!validRegistryID(call.InnerToolID) {
		return RouterCall{}, true, errors.New("tool_id must be a canonical tool ID")
	}
	if call.InnerToolID == RouterToolID {
		return RouterCall{}, true, errors.New("compozy__tool_call cannot call itself")
	}
	for key := range fields {
		if key != "tool_id" && key != "arguments" {
			return RouterCall{}, true, errors.New("compozy__tool_call accepts only tool_id and arguments")
		}
	}
	call.Arguments = fields["arguments"]
	if len(call.Arguments) == 0 {
		call.Arguments = json.RawMessage(`{}`)
	} else if call.Arguments[0] != '{' {
		return RouterCall{}, true, errors.New("arguments must be a JSON object")
	}
	return call, true, nil
}
