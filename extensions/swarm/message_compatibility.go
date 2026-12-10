package swarm

import "encoding/json"

func (in *postInput) UnmarshalJSON(data []byte) error {
	type postFields postInput
	if err := json.Unmarshal(data, (*postFields)(in)); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for name := range fields {
		switch name {
		case "text", "kind", "captures", "request_id", "swarm_id":
		default:
			in.ignoredFields = true
			return nil
		}
	}
	return nil
}

func captureCompatibilityWarnings(warnings []string, count int) []string {
	if count > maxCaptures {
		warnings = append(warnings, "More than eight captures will be rejected from v0.9.0.")
	}
	return warnings
}
