package speccycle

import (
	"math"
	"strconv"
	"strings"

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
	case "delivery":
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
	visit = func(n *yaml.Node) {
		if n.Kind == yaml.MappingNode {
			values := make(map[string]*yaml.Node)
			for i := 0; i+1 < len(n.Content); i += 2 {
				key, value := n.Content[i], n.Content[i+1]
				values[key.Value] = value
				line := base + value.Line - 1
				switch key.Value {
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
					if key.Value == "after" && value.Tag != "!!int" {
						break
					}
					if key.Value == "at" || key.Value == "from" || key.Value == "to" || value.Tag == "!!int" {
						number, err := strconv.Atoi(value.Value)
						minimum := 1
						if key.Value == "to" {
							minimum = 0
						}
						if err != nil || number < minimum {
							problems.add(line, "Invalid position: "+key.Value)
						}
					}
				}
			}
			for _, field := range []string{"value", "min", "max"} {
				if label, exists := values[field+"_label"]; exists {
					number, present := values[field]
					if !present || number.Tag == "!!null" {
						problems.add(base+label.Line-1, "Set "+field+" when you use "+field+"_label")
					}
				}
			}
			minimum, hasMin := values["min"]
			maximum, hasMax := values["max"]
			if hasMin != hasMax {
				problems.add(base+n.Line-1, "Set min and max together")
			}
			if hasMin && hasMax {
				lo, e1 := strconv.ParseFloat(minimum.Value, 64)
				hi, e2 := strconv.ParseFloat(maximum.Value, 64)
				if e1 != nil || e2 != nil || lo > hi {
					problems.add(base+n.Line-1, "Use a valid min and max range")
				}
			}
		}
		for _, child := range n.Content {
			visit(child)
		}
	}
	visit(&root)
}

func validateOverviewReferences(
	page *overview.Page,
	sections map[string]bool,
	source string,
	problems *OverviewValidationError,
) {
	lineOf := func(key, value string) int {
		for i, line := range strings.Split(source, "\n") {
			if strings.Contains(line, key+":") && strings.Contains(line, value) {
				return i + 1
			}
		}
		return 1
	}
	slices := make(map[string]int)
	for i, slice := range page.Facts.Slices {
		slices[slice.ID] = i
	}
	check := func(block overview.Block) {
		for _, confirm := range block.Confirm {
			if !sections[confirm.Section] {
				problems.add(lineOf("section", confirm.Section), "Unknown confirm.section: "+confirm.Section)
			}
		}
		for _, label := range block.Delivery {
			index, ok := slices[label.Slice]
			if !ok {
				problems.add(lineOf("slice", label.Slice), "Unknown delivery.slice: "+label.Slice)
			} else {
				page.Facts.Slices[index].Label = label.Label
				page.Facts.Slices[index].Milestone = label.Milestone
			}
		}
		if strip := block.Strip; strip != nil {
			count := len(strip.Items)
			if strip.Marker != nil && (strip.Marker.After < 1 || strip.Marker.After > count) {
				problems.add(
					lineOf("after", strconv.Itoa(strip.Marker.After)),
					"Strip marker position exceeds its items",
				)
			}
			if arrow := strip.Arrow; arrow != nil &&
				(arrow.From < 1 || arrow.From > count || arrow.To < 0 || arrow.To > count || (arrow.To == 0 && strip.Marker == nil)) {
				problems.add(lineOf("from", strconv.Itoa(arrow.From)), "Strip arrow position does not resolve")
			}
		}
	}
	for _, block := range page.Lead {
		check(block)
	}
	for _, group := range page.Groups {
		for _, section := range group.Sections {
			for _, block := range section.Blocks {
				check(block)
			}
		}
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
		if item.Kind != yaml.MappingNode {
			continue
		}
		values := make(map[string]*yaml.Node)
		for i := 0; i+1 < len(item.Content); i += 2 {
			values[item.Content[i].Value] = item.Content[i+1]
		}
		value, exists := values["value"]
		if !exists || value.Tag == "!!null" {
			problems.add(base+item.Line-1, "Set value for each limit")
			continue
		}
		var number float64
		if err := value.Decode(&number); err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			problems.add(base+value.Line-1, "Use a finite number for value")
			continue
		}
		minimum, maximum := values["min"], values["max"]
		if minimum != nil && maximum != nil {
			lo, e1 := strconv.ParseFloat(minimum.Value, 64)
			hi, e2 := strconv.ParseFloat(maximum.Value, 64)
			if e1 == nil && e2 == nil && (number < lo || number > hi) {
				problems.add(base+value.Line-1, "Keep value between min and max")
			}
		}
	}
}
