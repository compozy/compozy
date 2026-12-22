package speccycle

import (
	"math"
	"strconv"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"gopkg.in/yaml.v3"
)

func overviewComponent(b *overview.Block, kind string) any {
	switch kind {
	case "facts":
		return &b.Facts
	case "strip":
		b.Strip = &overview.Strip{}
		return b.Strip
	case "compare":
		b.Compare = &overview.Compare{}
		return b.Compare
	case "change":
		b.Change = &overview.Change{}
		return b.Change
	case "steps":
		return &b.Steps
	case "options":
		return &b.Options
	case "decide":
		b.Decide = &overview.Decide{}
		return b.Decide
	case "timeline":
		return &b.Timeline
	case "limits":
		return &b.Limits
	case "phases":
		return &b.Phases
	case "decisions":
		return &b.Decisions
	case "tabs":
		return &b.Tabs
	case "callout":
		b.Callout = &overview.Callout{}
		return b.Callout
	case "excluded":
		return &b.Excluded
	case "confirm":
		return &b.Confirm
	case deliveryTab:
		b.Delivery = []overview.SliceLabel{}
		return &b.Delivery
	}
	return nil
}

func validateOverviewValues(content string, base int, problems *OverviewValidationError) {
	var root yaml.Node
	if yaml.Unmarshal([]byte(content), &root) != nil {
		return
	}
	var visit func(*yaml.Node)
	visit = func(node *yaml.Node) {
		if node.Kind == yaml.MappingNode {
			validateOverviewMapping(node, base, problems)
		}
		for _, child := range node.Content {
			visit(child)
		}
	}
	visit(&root)
}
func overviewYAMLMapping(node *yaml.Node) map[string]*yaml.Node {
	values := make(map[string]*yaml.Node)
	for i := 0; i+1 < len(node.Content); i += 2 {
		values[node.Content[i].Value] = node.Content[i+1]
	}
	return values
}
func validateOverviewMapping(node *yaml.Node, base int, problems *OverviewValidationError) {
	values := overviewYAMLMapping(node)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		validateOverviewScalar(key.Value, value, base, problems)
	}
	for _, field := range []string{"value", "min", "max"} {
		if label, exists := values[field+"_label"]; exists {
			number, present := values[field]
			if !present || number.Tag == "!!null" {
				problems.add(base+label.Line-1, "Set "+field+" when you use "+field+"_label")
			}
		}
	}
	validateOverviewRange(values, base+node.Line-1, problems)
}
func validateOverviewScalar(key string, value *yaml.Node, base int, problems *OverviewValidationError) {
	line := base + value.Line - 1
	switch key {
	case "turn":
		if value.Tag != "!!bool" {
			problems.add(line, "Use turn true or false")
		}
	case "tone":
		if value.Value != "good" && value.Value != "bad" && value.Value != "warn" {
			problems.add(line, "Use tone good, bad, or warn")
		}
	case "stop_on":
		if value.Value != "yes" && value.Value != "no" {
			problems.add(line, "Use stop_on yes or no")
		}
	case "icon":
		if !overview.KnownIcon(value.Value) {
			problems.add(line, "Unknown icon: "+value.Value)
		}
	case "at", "after", "from", "to":
		validateOverviewPosition(key, value, line, problems)
	}
}
func validateOverviewPosition(key string, value *yaml.Node, line int, problems *OverviewValidationError) {
	if key == "after" && value.Tag != "!!int" {
		return
	}
	number, err := strconv.Atoi(value.Value)
	minimum := 1
	if key == "to" {
		minimum = 0
	}
	if err != nil || number < minimum {
		problems.add(line, "Invalid position: "+key)
	}
}
func validateOverviewRange(values map[string]*yaml.Node, line int, problems *OverviewValidationError) {
	minimum, hasMin := values["min"]
	maximum, hasMax := values["max"]
	if hasMin != hasMax {
		problems.add(line, "Set min and max together")
	}
	if !hasMin || !hasMax {
		return
	}
	lo, e1 := strconv.ParseFloat(minimum.Value, 64)
	hi, e2 := strconv.ParseFloat(maximum.Value, 64)
	if e1 != nil || e2 != nil || lo > hi {
		problems.add(line, "Use a valid min and max range")
	}
}
func validateOverviewComponent(kind, content string, base int, problems *OverviewValidationError) {
	var document yaml.Node
	if yaml.Unmarshal([]byte(content), &document) != nil || len(document.Content) != 1 {
		return
	}
	root := document.Content[0]
	if root.Kind != yaml.SequenceNode {
		return
	}
	if kind == "tabs" && len(root.Content) > 8 {
		problems.add(base+root.Line-1, "Use at most 8 tabs")
	}
	if kind != "limits" {
		return
	}
	for _, item := range root.Content {
		if item.Kind == yaml.MappingNode {
			validateOverviewLimit(item, base, problems)
		}
	}
}
func validateOverviewLimit(item *yaml.Node, base int, problems *OverviewValidationError) {
	values := overviewYAMLMapping(item)
	value, exists := values["value"]
	if !exists || value.Tag == "!!null" {
		problems.add(base+item.Line-1, "Set value for each limit")
		return
	}
	var number float64
	if err := value.Decode(&number); err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		problems.add(base+value.Line-1, "Use a finite number for value")
		return
	}
	minimum, maximum := values["min"], values["max"]
	if minimum == nil || maximum == nil {
		return
	}
	lo, e1 := strconv.ParseFloat(minimum.Value, 64)
	hi, e2 := strconv.ParseFloat(maximum.Value, 64)
	if e1 == nil && e2 == nil && (number < lo || number > hi) {
		problems.add(base+value.Line-1, "Keep value between min and max")
	}
}
