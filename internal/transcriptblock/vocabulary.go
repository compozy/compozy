package transcriptblock

import (
	"math"
	"strconv"
)

var (
	textValue   = length(4 << 10)
	stringValue = scalar[string]("string")
	numberValue = scalar[float64]("number")
	boolValue   = scalar[bool]("boolean")
	badgeTone   = oneOf("neutral", "info", "success", "warning", "danger")
	textTone    = oneOf("default", "muted", "success", "warning", "danger")
	goodWhen    = oneOf("up", "down")
	meterStyle  = oneOf("bar", "ring")
	badgeRule   = object("label tone", map[string]rule{"label": textValue, "tone": badgeTone})
	numberList  = array(numberValue, 0, 0)
)

var nodeRules = map[NodeType]rule{
	NodeCard: object("", map[string]rule{
		"title": textValue, "subtitle": textValue, "icon": textValue, "badge": badgeRule,
	}),
	NodeStack: object("direction gap", map[string]rule{
		"direction": oneOf("vertical", "horizontal"), "gap": oneOf("sm", "md", "lg"), "columns": oneOf(2.0, 3.0, 4.0),
	}),
	NodeText: object("content", map[string]rule{
		"content": textValue, "tone": textTone, "weight": oneOf("regular", "medium"), "variant": oneOf("callout"),
	}),
	NodeMarkdown: object("content", map[string]rule{"content": stringValue}),
	NodeBadge:    badgeRule,
	NodeMetadata: object("items", map[string]rule{
		"items": array(object("label value", map[string]rule{
			"label": textValue, "value": textValue, "image": https, "icon": textValue,
		}), 0, 0),
		"overflow": nonNegativeInt,
	}),
	NodeTable: validateTable,
	NodeStat: withChecks(object("label value", map[string]rule{
		"label": textValue, "value": textOrNumber, "format": format, "previous": numberValue,
		"goodWhen": goodWhen, "delta": textValue, "tone": badgeTone, "spark": numberList,
		"size": oneOf("md", "hero"), "icon": textValue, "caption": textValue, "overflow": nonNegativeInt,
	}), func(path string, props map[string]any) error {
		if _, numeric := props["value"].(float64); numeric && props["format"] == nil {
			return invalid(path+"/format", "is required for a numeric value")
		}
		return nil
	}),
	NodeProgress: withChecks(object("value", map[string]rule{
		"value": nullable(fraction), "label": textValue, "tone": badgeTone, "variant": meterStyle,
		"warnAt": fraction, "segments": array(object("label value", map[string]rule{
			"label": textValue, "value": fraction, "tone": badgeTone,
		}), 0, 0), "overflow": nonNegativeInt,
	}), validateSegmentSum),
	NodeImage: object("url alt", map[string]rule{
		"url": https, "alt": textValue, "aspect": oneOf("square", "wide"),
	}),
	NodeActions: object("items", map[string]rule{"items": array(validateAction, 0, 0)}),
	NodeChart:   validateChart,
	NodeBreakdown: object("items", map[string]rule{
		"items": array(object("label value", map[string]rule{
			"label": textValue, "value": numberValue, "tone": badgeTone,
		}), 0, 0),
		"total": numberValue, "format": format, "variant": meterStyle, "overflow": nonNegativeInt,
	}),
	NodeList: object("items", map[string]rule{
		"variant": oneOf("rows", "check"), "max": nonNegativeInt, "overflow": nonNegativeInt,
		"items": array(object("title", map[string]rule{
			"title": textValue, "subtitle": textValue, "href": https, "lead": validateListLead,
			"trailing": object("kind value", map[string]rule{
				"kind": oneOf("text", "value", "delta", "badge"), "value": textOrNumber,
				"format": format, "tone": badgeTone,
			}),
		}), 0, 0),
	}),
	NodeTimeline: object("variant entries", map[string]rule{
		"variant": oneOf("steps", "agenda"), "overflow": nonNegativeInt,
		"entries": array(object("title", map[string]rule{
			"time": textValue, "end": textValue, "title": textValue, "detail": textValue, "tag": textValue,
			"state":  oneOf("done", "current", "upcoming", "failed"),
			"people": array(object("name", map[string]rule{"name": textValue, "image": https}), 0, 0),
		}), 0, 0),
	}),
	NodeGallery: object("items", map[string]rule{
		"columns": oneOf(2.0, 3.0), "max": nonNegativeInt, "overflow": nonNegativeInt,
		"items": array(object("image title", map[string]rule{
			"image": https, "title": textValue, "subtitle": textValue, "badge": badgeRule,
			"href": https, "meta": array(textValue, 0, 0),
		}), 0, 0),
	}),
	NodeDraft: object("kind body", map[string]rule{
		"kind": oneOf("email", "post", "message"), "body": length(16 << 10),
		"fields": array(object("label value", map[string]rule{
			"label": textValue, "value": textValue,
		}), 0, 0),
		"variants": array(object("id label body", map[string]rule{
			"id": textValue, "label": textValue, "body": length(16 << 10),
		}), 0, 4),
	}),
	NodeSources: object("items", map[string]rule{
		"items": array(object("id title site url", map[string]rule{
			"id": textValue, "title": textValue, "site": textValue, "url": https, "date": textValue,
		}), 0, 0),
		"overflow": nonNegativeInt,
	}),
	NodeChoice: object("question options", map[string]rule{
		"question": textValue, "options": array(object("id title", map[string]rule{
			"id": textValue, "title": textValue, "summary": textValue, "recommended": boolValue,
		}), 2, 5),
	}),
}

var truncationLimits = map[NodeType][]struct {
	field string
	limit int
}{
	NodeMetadata:  {{"items", 24}},
	NodeTable:     {{"rows", 100}},
	NodeStat:      {{"spark", 60}},
	NodeProgress:  {{"segments", 8}},
	NodeBreakdown: {{"items", 12}},
	NodeList:      {{"items", 50}},
	NodeTimeline:  {{"entries", 50}},
	NodeGallery:   {{"items", 24}},
	NodeSources:   {{"items", 20}},
}

func withChecks(base rule, check func(string, map[string]any) error) rule {
	return func(v *validation, path string, value any) error {
		if err := base(v, path, value); err != nil {
			return err
		}
		return check(path, valueAs[map[string]any](value))
	}
}

func textOrNumber(v *validation, path string, value any) error {
	if _, ok := value.(float64); ok {
		return nil
	}
	return textValue(v, path, value)
}

func validateSegmentSum(path string, props map[string]any) error {
	segments := valueAs[[]any](props["segments"])
	var sum float64
	for _, segment := range segments {
		sum += valueAs[float64](valueAs[map[string]any](segment)["value"])
	}
	// Ignore roundoff at the boundary when adding decimal fractions.
	if sum > 1+float64(len(segments))*(math.Nextafter(1, 2)-1) {
		return invalid(path+"/segments", "values must sum to at most 1")
	}
	return nil
}

var listLead = object("kind", map[string]rule{
	"kind":  oneOf("icon", "avatar", "image", "rank", "check", "dot"),
	"value": textOrNumber, "tone": badgeTone,
})

func validateListLead(v *validation, path string, value any) error {
	if err := listLead(v, path, value); err != nil {
		return err
	}
	lead := valueAs[map[string]any](value)
	if lead["value"] != nil && (lead["kind"] == "image" || lead["kind"] == "avatar") {
		return https(v, path+"/value", lead["value"])
	}
	return nil
}

var chartProps = object("kind labels series", map[string]rule{
	"kind":   oneOf("line", "area", "bar", "stacked", "sparkline", "heatmap"),
	"labels": array(textValue, 0, 60),
	"series": array(object("label values", map[string]rule{
		"label": textValue, "values": array(nullable(numberValue), 0, 0),
		"previous": array(nullable(numberValue), 0, 0), "tone": badgeTone,
	}), 0, 0),
	"format": format, "limit": object("value label", map[string]rule{"value": numberValue, "label": textValue}),
	"caption": textValue, "height": oneOf("sm", "md"),
})

func validateChart(v *validation, path string, value any) error {
	if err := chartProps(v, path, value); err != nil {
		return err
	}
	props := valueAs[map[string]any](value)
	series := valueAs[[]any](props["series"])
	maxSeries := 3
	if props["kind"] == "heatmap" {
		maxSeries = 7
	}
	if len(series) > maxSeries {
		return invalid(path+"/series", "exceeds "+strconv.Itoa(maxSeries)+" series")
	}
	labels := valueAs[[]any](props["labels"])
	for i, item := range series {
		line := valueAs[map[string]any](item)
		for _, key := range []string{"values", "previous"} {
			if values, ok := line[key].([]any); ok && len(values) != len(labels) {
				return invalid(path+"/series/"+strconv.Itoa(i)+"/"+key, "length must match labels")
			}
		}
	}
	return nil
}
