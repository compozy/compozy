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

const openUIStructuredArgs = `
Structured arguments
Use strings for labels and titles. A question mark marks an optional field.
- Card.badge and Gallery item badges use {label, tone}.
- Table accepts column labels and rows in column order. Example: Table(["Stage", "Done"], [["Review", true]]).
- Include one cell per column. Use a literal null for an empty cell.
- For keyed tables, use columns [{key, label, kind?, align?, format?}] and rows [{cells: {columnKey: value}}].
- Table.totals uses the same shape as a row. Table.highlight is a zero-based row index.
- Use strings, numbers, numeric arrays, or {text, tone?, image?, url?} for keyed cells.
- Metadata.items and Draft.fields use [{label, value}] with string values.
- Stat.spark uses an array of numbers.
- Progress.segments and Breakdown.items use [{label, value, tone?}] with numeric values.
- Use values from 0 to 1 for Progress.value and its segments. Use null for indeterminate progress.
- Chart.labels uses strings. Chart.series uses [{label, values, previous?, tone?}].
- Use one number or null per label in each chart data array.
- Chart.kind accepts line, area, bar, stacked, sparkline, or heatmap.
- Chart.limit uses {value, label} with a numeric value.
- List.items uses [{title, subtitle?, lead?, trailing?, href?}]. A lead or trailing object has kind and value fields.
- Timeline.entries uses [{title, time?, end?, detail?, state?, tag?, people?}]. People use [{name, image?}].
- Timeline.variant accepts steps or agenda. Stack uses vertical or horizontal and a gap of sm, md, or lg.
- Gallery.items uses [{image, title, subtitle?, badge?, meta?, href?}]. Use an array of strings for meta.
- Draft.variants uses [{id, label, body}]. Sources.items uses [{id, title, site, url, date?}].
- Draft.kind accepts email, post, or message.
- Choice.options uses [{id, title, summary?, recommended?}]. Use a boolean for recommended.
`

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
	{"Table", "columns:array rows:array totals:object|array highlight:number", "columns rows"},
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
