package browser

import (
	"slices"
	"strings"
)

// snapshotDetail orders the lines that a tree over the budget loses. Higher values go first.
type snapshotDetail int

const (
	detailControl snapshotDetail = iota
	detailText
	detailWrapper
)

// Controls and cells take their name from their content. Their child text repeats it.
var controlRoles = map[string]bool{
	roleButton: true, roleLink: true, "checkbox": true, "radio": true, "switch": true, "option": true,
	"menuitem": true, "menuitemcheckbox": true, "menuitemradio": true, roleTab: true, "treeitem": true,
	"slider": true, "spinbutton": true, "combobox": true, roleTextbox: true, "searchbox": true,
	"listbox": true, "heading": true,
	// Chromium reports its own names for native controls without an ARIA role.
	"Date": true, "DateTime": true, "InputTime": true, "ColorWell": true,
	"DisclosureTriangle": true, "DisclosureTriangleGrouped": true,
}

var cellRoles = map[string]bool{
	"cell": true, "gridcell": true, "columnheader": true, "rowheader": true, "LayoutTableCell": true,
}

var regionRoles = map[string]bool{
	"main": true, "navigation": true, "form": true, "search": true,
	"dialog": true, "alertdialog": true, "alert": true, "Iframe": true,
}

// shortenTree removes wrappers and repeated text, then other text, and only then controls.
func shortenTree(lines []snapshotLine, budget int) []snapshotLine {
	classifyLines(lines)
	for _, detail := range []snapshotDetail{detailText, detailControl} {
		lines = compactLines(lines, detail)
		if treeSize(lines) <= budget {
			return lines
		}
	}
	return fitLines(lines, budget)
}

func treeSize(lines []snapshotLine) int {
	total := 0
	for i := range lines {
		total += lines[i].size()
	}
	return total
}

func classifyLines(lines []snapshotLine) {
	var named []*snapshotLine
	for i := range lines {
		line := &lines[i]
		for len(named) != 0 && named[len(named)-1].depth >= line.depth {
			named = named[:len(named)-1]
		}
		repeated := len(named) != 0 && strings.Contains(named[len(named)-1].node.Name, line.node.Name)
		role := line.node.Role
		if controlRoles[role] || cellRoles[role] {
			named = append(named, line)
		}
		switch {
		case line.depth == 0 || controlRoles[role] || regionRoles[role]:
			line.detail = detailControl
		case line.node.Value == "" && (line.node.Name == "" || repeated || role == "InlineTextBox"):
			line.detail = detailWrapper
		default:
			line.detail = detailText
		}
	}
}

// compactLines removes the lines above detail and indents their children under the nearest retained ancestor.
func compactLines(lines []snapshotLine, detail snapshotDetail) []snapshotLine {
	kept := make([]snapshotLine, 0, len(lines))
	var ancestors []int
	for _, line := range lines {
		for len(ancestors) != 0 && ancestors[len(ancestors)-1] >= line.depth {
			ancestors = ancestors[:len(ancestors)-1]
		}
		if line.detail > detail {
			continue
		}
		ancestors = append(ancestors, line.depth)
		line.depth = len(ancestors) - 1
		kept = append(kept, line)
	}
	return kept
}

// fitLines keeps shallow lines before deep lines and page order within a level.
// A line stays only with its parent.
func fitLines(lines []snapshotLine, budget int) []snapshotLine {
	parents := make([]int, len(lines))
	order := make([]int, len(lines))
	var ancestors []int
	for i := range lines {
		ancestors = ancestors[:min(len(ancestors), lines[i].depth)]
		parents[i], order[i] = -1, i
		if len(ancestors) != 0 {
			parents[i] = ancestors[len(ancestors)-1]
		}
		ancestors = append(ancestors, i)
	}
	slices.SortStableFunc(order, func(a, b int) int { return lines[a].depth - lines[b].depth })
	keep := make([]bool, len(lines))
	for _, i := range order {
		if size := lines[i].size(); size <= budget && (parents[i] < 0 || keep[parents[i]]) {
			keep[i] = true
			budget -= size
		}
	}
	kept := make([]snapshotLine, 0, len(lines))
	for i := range lines {
		if keep[i] {
			kept = append(kept, lines[i])
		}
	}
	return kept
}
