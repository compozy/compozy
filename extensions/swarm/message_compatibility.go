package swarm

import (
	"encoding/json"
	"fmt"
)

func (in *postInput) UnmarshalJSON(data []byte) error {
	type postFields postInput
	if err := json.Unmarshal(data, (*postFields)(in)); err != nil {
		return fmt.Errorf("decode Swarm post fields: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("inspect Swarm post compatibility fields: %w", err)
	}
	for name := range fields {
		switch name {
		case "text", "kind", "captures", "request_id", "swarm_id", "headline", "reply_to", "via", "as_member":
		default:
			in.ignoredFields = true
			return nil
		}
	}
	return nil
}

func captureCompatibilityWarnings(warnings []string, captures []captureInput) []string {
	if len(captures) > maxCaptures {
		warnings = append(warnings, "More than eight captures will be rejected from v0.9.0.")
	}
	var longCaption, longSeries bool
	for _, capture := range captures {
		longCaption = longCaption || len(capture.Caption) > maxCaptionBytes
		longSeries = longSeries || len(capture.Series) > maxSeriesBytes
	}
	if longCaption {
		warnings = append(warnings, "Captions longer than 500 bytes will be rejected from v0.9.0.")
	}
	if longSeries {
		warnings = append(warnings, "Series names longer than 64 bytes will be rejected from v0.9.0.")
	}
	return warnings
}
