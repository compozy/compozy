// Package panel builds the host-rendered session panel block catalog.
package panel

import "github.com/compozy/compozy/sdk/go/contracts"

// ProtocolVersion is the panel schema version built by New.
const ProtocolVersion = 1

// New creates a panel and promotes leading header and tabs blocks to the root.
// To keep a header or tabs block inline, nest it inside another block.
func New(blocks ...contracts.PanelBlock) contracts.Panel {
	tree := contracts.Panel{ProtocolVersion: ProtocolVersion}
	if len(blocks) > 0 && blocks[0].Type == "header" {
		header := blocks[0]
		tree.Header = &header
		blocks = blocks[1:]
	}
	if len(blocks) > 0 && blocks[0].Type == "tabs" && blocks[0].ID == "" && blocks[0].Fallback == nil {
		tree.Tabs = blocks[0].Tabs
		blocks = blocks[1:]
	}
	tree.Blocks = blocks
	return tree
}

// Tab groups blocks under a stable tab ID.
func Tab(id, title string, blocks ...contracts.PanelBlock) contracts.PanelTab {
	if blocks == nil {
		blocks = []contracts.PanelBlock{}
	}
	return contracts.PanelTab{ID: id, Title: title, Blocks: blocks}
}

// Tabs creates a tab group. Pass it to New to install it at the root.
func Tabs(tabs ...contracts.PanelTab) contracts.PanelBlock {
	return contracts.PanelBlock{Type: "tabs", Tabs: tabs}
}

// Feed creates a window of sequential items addressable by a stable block ID.
func Feed(id string, window contracts.PanelWindow, items ...contracts.PanelItem) contracts.PanelBlock {
	return contracts.PanelBlock{Type: "feed", ID: id, Window: &window, Items: items}
}

// Header sets the panel title, state and header actions.
func Header(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "header"
	return block
}

// Section groups a set of related blocks.
func Section(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "section"
	return block
}

// Banner renders a notice.
func Banner(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "banner"
	return block
}

// Split arranges primary and secondary content.
func Split(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "split"
	return block
}

// MetricGrid presents labeled metrics.
func MetricGrid(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "metric_grid"
	return block
}

// Progress presents segmented progress.
func Progress(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "progress"
	return block
}

// List presents grouped rows.
func List(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "list"
	return block
}

// Timeline presents spans and marks by lane.
func Timeline(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "timeline"
	return block
}

// Graph presents nodes and their relationships.
func Graph(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "graph"
	return block
}

// MediaStrip presents a series of registered assets.
func MediaStrip(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "media_strip"
	return block
}

// Compare presents two registered assets for comparison.
func Compare(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "compare"
	return block
}

// Text renders text or structured spans.
func Text(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "text"
	return block
}

// Form collects declared fields for a tool action.
func Form(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "form"
	return block
}

// Action invokes a bound extension tool.
func Action(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "action"
	return block
}

// Menu groups tool actions.
func Menu(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "menu"
	return block
}

// Composer submits a line of text to a bound tool.
func Composer(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "composer"
	return block
}

// Attention shows sessions and items that need attention.
func Attention(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "attention"
	return block
}

// Empty describes the absence of content.
func Empty(block contracts.PanelBlock) contracts.PanelBlock {
	block.Type = "empty"
	return block
}

// StageTrack presents ordered stages and return loops with an explicit legacy fallback.
func StageTrack(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("stage_track", block, fallback)
}

// CriticalPath presents dependency-linked spans across lanes with an explicit legacy fallback.
func CriticalPath(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("critical_path", block, fallback)
}

// BudgetMeter presents usage by segment against an optional limit with an explicit legacy fallback.
func BudgetMeter(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("budget_meter", block, fallback)
}

// DAG presents a directed acyclic graph with an explicit legacy fallback.
func DAG(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("dag", block, fallback)
}

// ActivityLog presents chronological activity and parallel threads with an explicit legacy fallback.
func ActivityLog(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("activity_log", block, fallback)
}

// Lanes presents timed spans, cross-lane arcs and milestones with an explicit legacy fallback.
func Lanes(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("lanes", block, fallback)
}

// BranchGraph presents branch and commit history with an explicit legacy fallback.
func BranchGraph(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("branch_graph", block, fallback)
}

// ConflictMatrix presents file edit ranges by column with an explicit legacy fallback.
func ConflictMatrix(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("conflict_matrix", block, fallback)
}

// Findings presents review findings and actor progress with an explicit legacy fallback.
func Findings(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("findings", block, fallback)
}

// Checks presents check results and their timings with an explicit legacy fallback.
func Checks(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("checks", block, fallback)
}

// RunTransit presents progress between two stops with an explicit legacy fallback.
func RunTransit(block, fallback contracts.PanelBlock) contracts.PanelBlock {
	return withFallback("run_transit", block, fallback)
}

func withFallback(kind string, block, fallback contracts.PanelBlock) contracts.PanelBlock {
	block.Type = kind
	block.Fallback = &fallback
	return block
}
