package speccycle

import (
	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"gopkg.in/yaml.v3"
)

type overviewAuthoredBlock struct {
	kind, content string
	line          int
	block         overview.Block
}

func overviewYAMLField(node *yaml.Node, key string) *yaml.Node {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.AliasNode {
		return overviewYAMLField(node.Alias, key)
	}
	for i := 0; node.Kind == yaml.MappingNode && i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
func overviewYAMLRow(root *yaml.Node, index int) *yaml.Node {
	if root.Kind == yaml.SequenceNode && index < len(root.Content) {
		return root.Content[index]
	}
	return root
}

func validateOverviewReferences(
	page *overview.Page,
	sections map[string]bool,
	authored []overviewAuthoredBlock,
	problems *OverviewValidationError,
) {
	slices := make(map[string]int)
	for i, slice := range page.Facts.Slices {
		slices[slice.ID] = i
	}
	adrs := make(map[string]bool)
	for _, adr := range page.Facts.ADRs {
		adrs[adr.ID] = true
	}
	for _, entry := range authored {
		var document yaml.Node
		if yaml.Unmarshal([]byte(entry.content), &document) != nil || len(document.Content) == 0 {
			continue
		}
		root := document.Content[0]
		report := func(node *yaml.Node, message string) {
			line := entry.line
			if node != nil {
				line += node.Line - 1
			}
			problems.add(line, message)
		}
		validateOverviewBlockReferences(page, sections, slices, adrs, entry.block, root, report)
		validateOverviewStripReferences(entry.block, root, report)
	}
}

func validateOverviewBlockReferences(
	page *overview.Page, sections map[string]bool, slices map[string]int, adrs map[string]bool,
	block overview.Block, root *yaml.Node, report func(*yaml.Node, string),
) {
	for i, confirm := range block.Confirm {
		if !sections[confirm.Section] {
			report(
				overviewYAMLField(overviewYAMLRow(root, i), "section"),
				"Unknown confirm.section: "+confirm.Section,
			)
		}
	}
	for i, label := range block.Delivery {
		index, ok := slices[label.Slice]
		if !ok {
			report(overviewYAMLField(overviewYAMLRow(root, i), "slice"), "Unknown delivery.slice: "+label.Slice)
		} else {
			page.Facts.Slices[index].Label = label.Label
			page.Facts.Slices[index].Milestone = label.Milestone
		}
	}
	for i, decision := range block.Decisions {
		if !adrs[decision.ADR] {
			report(
				overviewYAMLField(overviewYAMLRow(root, i), "adr"),
				"Unknown decisions.adr: "+decision.ADR+". Add the ADR file",
			)
		}
	}
}

func validateOverviewStripReferences(block overview.Block, root *yaml.Node, report func(*yaml.Node, string)) {

	if strip := block.Strip; strip != nil {
		count := len(strip.Items)
		if strip.Marker != nil && (strip.Marker.After < 1 || strip.Marker.After > count) {
			report(
				overviewYAMLField(overviewYAMLField(root, "marker"), "after"),
				"Strip marker position exceeds its items",
			)
		}
		if arrow := strip.Arrow; arrow != nil &&
			(arrow.From < 1 || arrow.From > count || arrow.To < 0 || arrow.To > count ||
				(arrow.To == 0 && strip.Marker == nil)) {
			report(
				overviewYAMLField(overviewYAMLField(root, "arrow"), "from"),
				"Strip arrow position does not resolve",
			)
		}
	}
}
