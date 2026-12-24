package swarm

import (
	"encoding/json"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	// A frame has the header with one tab or one member view, one part, and the view envelope.
	panelFrameBudget    = 240 * 1024
	panelLiveTreeBudget = 160 * 1024
	// Read responses also include rendered text and daemon-resolved session facts.
	panelReadTreeBudget = 112 * 1024
	panelSizeNoticeID   = "swarm-size-limit"
)

func limitSwarmPanel(tree contracts.Panel, limit int, selected string, locale panelLanguage) (contracts.Panel, error) {
	fits, err := panelFitsBudget(tree, limit)
	if fits || err != nil {
		return tree, err
	}
	notice := panel.Text(contracts.PanelBlock{
		ID:   panelSizeNoticeID,
		Text: locale.text("swarm_size_limit"),
	})
	tree.Tabs = slices.Clone(tree.Tabs)
	if len(tree.Blocks) > 0 {
		tree.Blocks = []contracts.PanelBlock{notice}
		fits, err = panelFitsBudget(tree, limit)
		if fits || err != nil {
			return tree, err
		}
	}
	tabs := []string{progressTab, activityTab, membersTab, messagesTab, overviewTab}
	tabs = slices.DeleteFunc(tabs, func(tab string) bool { return tab == selected })
	for _, tab := range append(tabs, selected) {
		index := slices.IndexFunc(tree.Tabs, func(item contracts.PanelTab) bool { return item.ID == tab })
		if index < 0 || tree.Tabs[index].Deferred {
			continue
		}
		if tab == membersTab {
			tree.Tabs[index].Blocks = withoutRowDetails(tree.Tabs[index].Blocks)
			fits, err = panelFitsBudget(tree, limit)
			if fits || err != nil {
				return tree, err
			}
		}
		tabNotice := notice
		tabNotice.ID += "-" + tab
		tree.Tabs[index].Blocks = []contracts.PanelBlock{tabNotice}
		if tree.Focus != nil && tree.Focus.Tab == tab {
			tree.Focus = nil
		}
		fits, err = panelFitsBudget(tree, limit)
		if fits || err != nil {
			return tree, err
		}
	}
	return limitPanelHeader(tree, limit, &notice)
}

// limitPanelHeader reduces a tree whose tabs have no more content to remove.
func limitPanelHeader(tree contracts.Panel, limit int, notice *contracts.PanelBlock) (contracts.Panel, error) {
	if tree.Header != nil && len(tree.Header.Filters) > 0 {
		header := *tree.Header
		header.Filters = nil
		tree.Header = &header
		fits, err := panelFitsBudget(tree, limit)
		if fits || err != nil {
			return tree, err
		}
	}
	id := ""
	if tree.Header != nil {
		id = tree.Header.ID
	}
	return panel.New(panel.Header(contracts.PanelBlock{ID: id, Title: swarmTitle}), *notice), nil
}

func panelFitsBudget(value any, limit int) (bool, error) {
	wire, err := json.Marshal(value)
	return len(wire) <= limit, err
}

// panelDetailBytes measures the open member view, so the other content uses only the rest. An open part
// has its own share of the frame.
func panelDetailBytes(detail *contracts.PanelPart) (int, error) {
	if detail == nil {
		return 0, nil
	}
	wire, err := json.Marshal(detail)
	return len(wire), err
}

// withoutRowDetails removes the fields and forms of the members. The member view has them.
func withoutRowDetails(blocks []contracts.PanelBlock) []contracts.PanelBlock {
	blocks = slices.Clone(blocks)
	for i := range blocks {
		blocks[i].Groups = slices.Clone(blocks[i].Groups)
		for g := range blocks[i].Groups {
			rows := slices.Clone(blocks[i].Groups[g].Rows)
			for r := range rows {
				rows[r].Detail, rows[r].Children = nil, slices.Clone(rows[r].Children)
				for c := range rows[r].Children {
					rows[r].Children[c].Detail = nil
				}
			}
			blocks[i].Groups[g].Rows = rows
		}
	}
	return blocks
}
