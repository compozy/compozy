package instancemove

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// journalFields has the fields of a Journal without its JSON methods.
type journalFields Journal

// MarshalJSONTo writes the phase timeout in nanoseconds. json/v2 has no default form for a duration.
func (j *Journal) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return json.MarshalEncode(encoder, (*journalFields)(j), stdjson.FormatDurationAsNano(true))
}

func (j *Journal) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	return json.UnmarshalDecode(decoder, (*journalFields)(j), stdjson.FormatDurationAsNano(true))
}
