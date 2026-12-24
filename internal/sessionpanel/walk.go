package sessionpanel

import extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"

func walkPanel(tree *extensionprotocol.Panel, visit func(*extensionprotocol.PanelBlock) bool) {
	panelWalker{visit: visit}.walk(tree)
}

type panelWalker struct {
	visit                      func(*extensionprotocol.PanelBlock) bool
	skipVisualizationFallbacks bool
}

func (w panelWalker) walk(tree *extensionprotocol.Panel) {
	if tree.Header != nil && !w.block(tree.Header) {
		return
	}
	if !w.tabs(tree.Tabs) || !w.blocks(tree.Blocks) {
		return
	}
	for _, part := range []*extensionprotocol.PanelPart{tree.Detail, tree.Part} {
		if part != nil && !w.blocks(part.Blocks) {
			return
		}
	}
}

func (w panelWalker) tabs(tabs []extensionprotocol.PanelTab) bool {
	for _, tab := range tabs {
		if !w.blocks(tab.Blocks) {
			return false
		}
	}
	return true
}

func (w panelWalker) blocks(blocks []extensionprotocol.PanelBlock) bool {
	for i := range blocks {
		if !w.block(&blocks[i]) {
			return false
		}
	}
	return true
}

func (w panelWalker) block(block *extensionprotocol.PanelBlock) bool {
	if !w.visit(block) || !w.tabs(block.Tabs) || !w.blocks(block.Blocks) ||
		!w.blocks(block.Primary) || !w.blocks(block.Secondary) {
		return false
	}
	for _, group := range block.Groups {
		if !w.rowDetails(group.Rows) {
			return false
		}
	}
	if _, rich := panelVisualizations[block.Type]; w.skipVisualizationFallbacks && rich {
		return true
	}
	return block.Fallback == nil || w.block(block.Fallback)
}

func (w panelWalker) rowDetails(rows []extensionprotocol.PanelRow) bool {
	for _, row := range rows {
		if !w.blocks(row.Detail) || !w.rowDetails(row.Children) {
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
