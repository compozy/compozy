package transcriptblock

import (
	"math"
	"strconv"
)

const (
	listLeadKindIcon     = "icon"
	listLeadKindImage    = "image"
	listTrailingKindText = "text"
)

var (
	textValue   = length(4 << 10)
	stringValue = scalar[string]("string")
	numberValue = scalar[float64]("number")
	boolValue   = scalar[bool]("boolean")
	objectValue = scalar[map[string]any]("object")
	badgeTone   = oneOf("neutral", "info", "success", "warning", "danger")
	textTone    = oneOf("default", "muted", "success", "warning", "danger")
	goodWhen    = oneOf("up", "down")
	meterStyle  = oneOf("bar", "ring")
	badgeRule   = object("label tone", map[string]rule{propLabel: textValue, propTone: badgeTone})
	numberList  = array(numberValue, 0, 0)
)

var nodeRules = map[NodeType]rule{
	NodeCard: object("", map[string]rule{
		propTitle: textValue, propSubtitle: textValue, propIcon: textValue, "badge": badgeRule,
	}),
	NodeStack: object("direction gap", map[string]rule{
		"direction": oneOf("vertical", "horizontal"), "gap": oneOf("sm", "md", "lg"), propColumns: oneOf(2.0, 3.0, 4.0),
	}),
	NodeText: object(propContent, map[string]rule{
		propContent: textValue, propTone: textTone, "weight": oneOf("regular", "medium"), propVariant: oneOf("callout"),
	}),
	NodeMarkdown: object(propContent, map[string]rule{propContent: stringValue}),
	NodeBadge:    badgeRule,
	NodeMetadata: object(propItems, map[string]rule{
		propItems: array(object("label value", map[string]rule{
			propLabel: textValue, propValue: textValue, propImage: https, propIcon: textValue,
		}), 0, 0),
		propOverflow: nonNegativeInt,
	}),
	NodeTable: validateTable,
	NodeStat: withChecks(object("label value", map[string]rule{
		propLabel: textValue, propValue: textOrNumber, propFormat: format, propPrevious: numberValue,
		"goodWhen": goodWhen, "delta": textValue, propTone: badgeTone, "spark": numberList,
		"size": oneOf("md", "hero"), propIcon: textValue, "caption": textValue, propOverflow: nonNegativeInt,
	}), func(path string, props map[string]any) error {
		if _, numeric := props[propValue].(float64); numeric && props[propFormat] == nil {
			return invalid(fieldPath(path, propFormat), "is required for a numeric value")
		}
		return nil
	}),
	NodeProgress: withChecks(object(propValue, map[string]rule{
		propValue: nullable(fraction), propLabel: textValue, propTone: badgeTone, propVariant: meterStyle,
		"warnAt": fraction, propSegments: array(object("label value", map[string]rule{
			propLabel: textValue, propValue: fraction, propTone: badgeTone,
		}), 0, 0), propOverflow: nonNegativeInt,
	}), validateSegmentSum),
	NodeImage: object("url alt", map[string]rule{
		propURL: https, "alt": textValue, "aspect": oneOf("square", "wide"),
	}),
	NodeActions: object(propItems, map[string]rule{propItems: array(validateAction, 0, 0)}),
	NodeChart:   validateChart,
	NodeBreakdown: object(propItems, map[string]rule{
		propItems: array(object("label value", map[string]rule{
			propLabel: textValue, propValue: numberValue, propTone: badgeTone,
		}), 0, 0),
		"total": numberValue, propFormat: format, propVariant: meterStyle, propOverflow: nonNegativeInt,
	}),
	NodeList: object(propItems, map[string]rule{
		propVariant: oneOf("rows", "check"), "max": nonNegativeInt, propOverflow: nonNegativeInt,
		propItems: array(object(propTitle, map[string]rule{
			propTitle: textValue, propSubtitle: textValue, "href": https, "lead": validateListLead,
			"trailing": object("kind value", map[string]rule{
				propKind: oneOf(listTrailingKindText, propValue, "delta", "badge"), propValue: textOrNumber,
				propFormat: format, propTone: badgeTone,
			}),
		}), 0, 0),
	}),
	NodeTimeline: object("variant entries", map[string]rule{
		propVariant: oneOf("steps", "agenda"), propOverflow: nonNegativeInt,
		"entries": array(object(propTitle, map[string]rule{
			"time": textValue, "end": textValue, propTitle: textValue, "detail": textValue, "tag": textValue,
			"state":  oneOf("done", "current", "upcoming", "failed"),
			"people": array(object("name", map[string]rule{"name": textValue, propImage: https}), 0, 0),
		}), 0, 0),
	}),
	NodeGallery: object(propItems, map[string]rule{
		propColumns: oneOf(2.0, 3.0), "max": nonNegativeInt, propOverflow: nonNegativeInt,
		propItems: array(object("image title", map[string]rule{
			propImage: https, propTitle: textValue, propSubtitle: textValue, "badge": badgeRule,
			"href": https, "meta": array(textValue, 0, 0),
		}), 0, 0),
	}),
	NodeDraft: object("kind body", map[string]rule{
		propKind: oneOf("email", "post", "message"), "body": length(16 << 10),
		"fields": array(object("label value", map[string]rule{
			propLabel: textValue, propValue: textValue,
		}), 0, 0),
		"variants": array(object("id label body", map[string]rule{
			"id": textValue, propLabel: textValue, "body": length(16 << 10),
		}), 0, 4),
	}),
	NodeSources: object(propItems, map[string]rule{
		propItems: array(object("id title site url", map[string]rule{
			"id": textValue, propTitle: textValue, "site": textValue, propURL: https, "date": textValue,
		}), 0, 0),
		propOverflow: nonNegativeInt,
	}),
	NodeChoice: object("question options", map[string]rule{
		"question": textValue, "options": array(object("id title", map[string]rule{
			"id": textValue, propTitle: textValue, "summary": textValue, "recommended": boolValue,
		}), 2, 5),
	}),
}

var truncationLimits = map[NodeType][]struct {
	field string
	limit int
}{
	NodeMetadata:  {{propItems, 24}},
	NodeTable:     {{propRows, 100}},
	NodeStat:      {{"spark", 60}},
	NodeProgress:  {{propSegments, 8}},
	NodeBreakdown: {{propItems, 12}},
	NodeList:      {{propItems, 50}},
	NodeTimeline:  {{"entries", 50}},
	NodeGallery:   {{propItems, 24}},
	NodeSources:   {{propItems, 20}},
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
	segments := valueAs[[]any](props[propSegments])
	var sum float64
	for _, segment := range segments {
		sum += valueAs[float64](valueAs[map[string]any](segment)[propValue])
	}
	// Ignore roundoff at the boundary when adding decimal fractions.
	if sum > 1+float64(len(segments))*(math.Nextafter(1, 2)-1) {
		return invalid(path+"/segments", "values must sum to at most 1")
	}
	return nil
}

var listLead = object(propKind, map[string]rule{
	propKind:  oneOf(listLeadKindIcon, "avatar", listLeadKindImage, "rank", "check", "dot"),
	propValue: textOrNumber, propTone: badgeTone,
})

func validateListLead(v *validation, path string, value any) error {
	if err := listLead(v, path, value); err != nil {
		return err
	}
	lead := valueAs[map[string]any](value)
	if lead[propValue] != nil && (lead[propKind] == listLeadKindImage || lead[propKind] == "avatar") {
		return https(v, fieldPath(path, propValue), lead[propValue])
	}
	return nil
}

var chartProps = object("kind labels series", map[string]rule{
	propKind: oneOf("line", "area", "bar", "stacked", "sparkline", "heatmap"),
	"labels": array(textValue, 0, 60),
	"series": array(object("label values", map[string]rule{
		propLabel: textValue, "values": array(nullable(numberValue), 0, 0),
		propPrevious: array(nullable(numberValue), 0, 0), propTone: badgeTone,
	}), 0, 0),
	propFormat: format, "limit": object("value label", map[string]rule{propValue: numberValue, propLabel: textValue}),
	"caption": textValue, "height": oneOf("sm", "md"),
})

func validateChart(v *validation, path string, value any) error {
	if err := chartProps(v, path, value); err != nil {
		return err
	}
	props := valueAs[map[string]any](value)
	series := valueAs[[]any](props["series"])
	maxSeries := 3
	if props[propKind] == "heatmap" {
		maxSeries = 7
	}
	if len(series) > maxSeries {
		return invalid(path+"/series", "exceeds "+strconv.Itoa(maxSeries)+" series")
	}
	labels := valueAs[[]any](props["labels"])
	for i, item := range series {
		line := valueAs[map[string]any](item)
		for _, key := range []string{"values", propPrevious} {
			if values, ok := line[key].([]any); ok && len(values) != len(labels) {
				return invalid(path+"/series/"+strconv.Itoa(i)+"/"+key, "length must match labels")
			}
		}
	}
	return nil
}
