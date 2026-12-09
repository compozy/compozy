package sessionpanel

import extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"

func walkPanel(tree *extensionprotocol.Panel, visit func(*extensionprotocol.PanelBlock) bool) bool {
	if tree.Header != nil && !walkBlock(tree.Header, visit) {
		return false
	}
	return walkTabs(tree.Tabs, visit) && walkBlocks(tree.Blocks, visit)
}

func walkTabs(tabs []extensionprotocol.PanelTab, visit func(*extensionprotocol.PanelBlock) bool) bool {
	for _, tab := range tabs {
		if !walkBlocks(tab.Blocks, visit) {
			return false
		}
	}
	return true
}

func walkBlocks(blocks []extensionprotocol.PanelBlock, visit func(*extensionprotocol.PanelBlock) bool) bool {
	for i := range blocks {
		if !walkBlock(&blocks[i], visit) {
			return false
		}
	}
	return true
}

func walkBlock(block *extensionprotocol.PanelBlock, visit func(*extensionprotocol.PanelBlock) bool) bool {
	if !visit(block) || !walkTabs(block.Tabs, visit) || !walkBlocks(block.Blocks, visit) ||
		!walkBlocks(block.Primary, visit) || !walkBlocks(block.Secondary, visit) {
		return false
	}
	for _, group := range block.Groups {
		if !walkRowDetails(group.Rows, visit) {
			return false
		}
	}
	return block.Fallback == nil || walkBlock(block.Fallback, visit)
}

func walkRowDetails(rows []extensionprotocol.PanelRow, visit func(*extensionprotocol.PanelBlock) bool) bool {
	for _, row := range rows {
		if !walkBlocks(row.Detail, visit) || !walkRowDetails(row.Children, visit) {
			return false
		}
	}
	return true
}

func walkRows(rows []extensionprotocol.PanelRow, visit func(*extensionprotocol.PanelRow)) {
	for i := range rows {
		visit(&rows[i])
		walkRows(rows[i].Children, visit)
	}
}
