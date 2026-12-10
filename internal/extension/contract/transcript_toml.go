package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
)

func (c *TranscriptComponent) UnmarshalTOML(value any) error {
	table, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("extension: transcript component must be a TOML table")
	}
	table = maps.Clone(table)
	if schema, ok := table["props_schema"].(string); ok {
		table["props_schema"] = json.RawMessage(schema)
	}
	data, err := json.Marshal(table)
	if err != nil {
		return fmt.Errorf("extension: encode transcript component: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	type component TranscriptComponent
	return decoder.Decode((*component)(c))
}
