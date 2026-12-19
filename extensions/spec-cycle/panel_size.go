package speccycle

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// Leave room for the frame, revision and JSON patch metadata.
const panelTreeBudget = cmdpalette.MaxViewWireBytes - 2048

const (
	findingsBlockType = "findings"
	activityBlockType = "activity_log"
)

func (locale panelLanguage) fitPanel(tree contracts.Panel, more, paged bool) (contracts.Panel, bool) {
	if panelFits(&tree, more) {
		return tree, more
	}
	blocks := tabBlocks(&tree)
	locale.compactFallbacks(blocks)
	for !panelFits(&tree, more) {
		windowed, activityTrimmed := locale.windowPanelBlocks(blocks)
		more = more || paged && activityTrimmed
		if !windowed {
			break
		}
	}
	if panelFits(&tree, more) {
		return tree, more
	}
	// Text-heavy plans can exceed the ceiling even after both windows have been reduced.
	for _, block := range blocks {
		if block.Fallback != nil && block.Type != activityBlockType {
			*block = panel.Empty(
				contracts.PanelBlock{Title: block.Title, Text: locale.text("This section exceeds the panel limit.")},
			)
			if panelFits(&tree, more) {
				return tree, more
			}
		}
	}
	locale.summarizeOversizePanel(&tree)
	return tree, more
}

func (locale panelLanguage) compactFallbacks(blocks []*contracts.PanelBlock) {
	for _, block := range blocks {
		if block.Fallback == nil {
			continue
		}
		switch block.Fallback.Type {
		case "list", "timeline", "graph":
			block.Fallback = new(panel.Empty(contracts.PanelBlock{
				Title: block.Title, Text: locale.text("Open this panel in a host that supports this visualization."),
			}))
		}
	}
}

func (locale panelLanguage) summarizeOversizePanel(tree *contracts.Panel) {
	for i := range tree.Tabs {
		var content []contracts.PanelBlock
		for j := range tree.Tabs[i].Blocks {
			block := &tree.Tabs[i].Blocks[j]
			if block.Type == activityBlockType {
				content = append(content, *block)
			}
		}
		content = append(content,
			panel.Empty(contracts.PanelBlock{Title: locale.text("Some details exceed the panel limit.")}))
		tree.Tabs[i].Blocks = content
	}
}

func tabBlocks(tree *contracts.Panel) []*contracts.PanelBlock {
	var blocks []*contracts.PanelBlock
	for i := range tree.Tabs {
		for j := range tree.Tabs[i].Blocks {
			blocks = append(blocks, &tree.Tabs[i].Blocks[j])
		}
	}
	return blocks
}

func (locale panelLanguage) windowPanelBlocks(blocks []*contracts.PanelBlock) (windowed, activityTrimmed bool) {
	for _, block := range blocks {
		switch block.Type {
		case findingsBlockType:
			if size := len(block.Findings); size > 1 {
				block.Findings = block.Findings[:size/2]
				block.Summary = locale.text("Showing part of the findings.")
				windowed = true
			}
		case activityBlockType:
			if size := len(block.Entries); size > 1 {
				block.Entries = block.Entries[size-size/2:]
				block.Summary = locale.text("Showing part of the activity.")
				windowed, activityTrimmed = true, true
			}
		}
	}
	return windowed, activityTrimmed
}

func panelFits(tree *contracts.Panel, more bool) bool {
	wire, err := json.Marshal(tree)
	if err != nil || len(wire) > panelTreeBudget {
		return false
	}
	size, err := sessionpanel.MeasureReadResponse("ext."+Name+"."+Name, wire, more)
	return err == nil && size <= cmdpalette.MaxViewWireBytes
}
