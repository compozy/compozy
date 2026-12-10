package components

import (
	jsonv2 "encoding/json/v2"
	"strings"
)

const (
	openUIProgress   = "Progress"
	schemaTypeKey    = "type"
	openUIArrayItems = "items:array"
	schemaItemsKey   = "items"
)

type openUIBuiltin struct {
	name      string
	signature string
	required  string
}

// Signatures are positional. The frontend maps the parsed props onto TranscriptBlock nodes.
var openUIBuiltins = []openUIBuiltin{
	{openUIRoot, "title:string children:array subtitle:string icon:string badge:object", ""},
	{"Stack", "direction:string gap:string children:array columns:number", "direction gap"},
	{"Text", "content:string tone:string weight:string variant:string", "content"},
	{"Markdown", "content:string", "content"},
	{"Badge", "label:string tone:string", "label tone"},
	{"Metadata", openUIArrayItems, schemaItemsKey},
	{"Table", "columns:array rows:array totals:object highlight:number", "columns rows"},
	{"Stat", "label:string value:string|number delta:string tone:string format:string previous:number " +
		"goodWhen:string spark:array size:string icon:string caption:string", "label value"},
	{openUIProgress, "value:number|null label:string tone:string segments:array variant:string warnAt:number", "value"},
	{"Image", "url:string alt:string aspect:string", "url alt"},
	{"Actions", openUIArrayItems, schemaItemsKey},
	{"Link", "title:string url:string", "title url"},
	{"Copy", "title:string text:string", "title text"},
	{
		"Chart",
		"kind:string labels:array series:array format:string limit:object caption:string height:string",
		"kind labels series",
	},
	{"Breakdown", openUIArrayItems + " total:number format:string variant:string", schemaItemsKey},
	{"List", openUIArrayItems + " variant:string max:number", schemaItemsKey},
	{"Timeline", "variant:string entries:array", "variant entries"},
	{"Gallery", openUIArrayItems + " columns:number max:number", schemaItemsKey},
	{"Draft", "kind:string body:string fields:array variants:array", "kind body"},
	{"Sources", openUIArrayItems, schemaItemsKey},
	{"Choice", "question:string options:array", "question options"},
}

func (b openUIBuiltin) args() []string {
	fields := strings.Fields(b.signature)
	for i, field := range fields {
		fields[i], _, _ = strings.Cut(field, ":")
	}
	return fields
}

func (b openUIBuiltin) schema() ([]byte, error) {
	properties := make(map[string]map[string]any)
	for field := range strings.FieldsSeq(b.signature) {
		arg, kind, _ := strings.Cut(field, ":")
		kinds := strings.Split(kind, "|")
		if len(kinds) == 1 {
			properties[arg] = map[string]any{schemaTypeKey: kind}
		} else {
			properties[arg] = map[string]any{schemaTypeKey: kinds}
		}
	}
	if b.name == openUIProgress {
		// The parser treats an explicit null as an omitted position. Restore
		// the indeterminate value through the schema default.
		properties["value"]["default"] = nil
	}
	// Deterministic keeps each property's keys in one order. orderedComponentSchema
	// copies the property values as raw bytes, so a random order here reaches clients.
	schema, err := jsonv2.Marshal(map[string]any{
		schemaTypeKey: "object", schemaPropertiesKey: properties, "required": strings.Fields(b.required),
	}, jsonv2.Deterministic(true))
	if err != nil {
		return nil, err
	}
	return orderedComponentSchema(schema, b.args())
}
