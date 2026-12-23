package source

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

func (i *Item) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	type itemFields Item
	var wire struct {
		itemFields
		CaseKey *string `json:"case_key,omitempty"`
	}
	if err := json.UnmarshalDecode(decoder, &wire); err != nil {
		return err
	}
	*i = Item(wire.itemFields)
	if wire.CaseKey != nil {
		i.CaseKey = *wire.CaseKey
		if i.CaseKey == "" {
			i.Warnings = append(i.Warnings, warningCaseKeyInvalid)
		}
	}
	return nil
}
