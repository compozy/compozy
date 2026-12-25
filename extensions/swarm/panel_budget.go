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
	// roleNotice is the text that tells why a tab has less content or none. Each tab can have it.
	roleNotice = "notice"
	// summaryExcerpt is the text of the final summary in a tree without space for more.
	summaryExcerpt = 512
)

func limitSwarmPanel(tree contracts.Panel, limit int, selected string, locale panelLanguage) (contracts.Panel, error) {
	fits, err := panelFitsBudget(tree, limit)
	if fits || err != nil {
		return tree, err
	}
	notice := panel.Text(contracts.PanelBlock{
		ID:   panelSizeNoticeID,
		Role: roleNotice,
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
		tabNotice := notice
		tabNotice.ID += "-" + tab
		tree, fits, err = shortenTab(tree, index, limit, &tabNotice)
		if fits || err != nil {
			return tree, err
		}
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

// shortenTab removes the content that a reader can get in another place, before the notice replaces the tab.
func shortenTab(
	tree contracts.Panel, index, limit int, notice *contracts.PanelBlock,
) (short contracts.Panel, fits bool, err error) {
	switch tree.Tabs[index].ID {
	case membersTab:
		tree.Tabs[index].Blocks = withoutRowDetails(tree.Tabs[index].Blocks)
		fits, err = panelFitsBudget(tree, limit)
		return tree, fits, err
	case overviewTab:
		return shortenOverview(tree, index, limit, notice)
	default:
		return tree, false, nil
	}
}

// shortenOverview keeps the needs, the open items with their actions, and the tasks. Other tabs, the parts and
// the status tool have the content that it removes. The links go last, because a link cannot be cut.
func shortenOverview(
	tree contracts.Panel, index, limit int, notice *contracts.PanelBlock,
) (short contracts.Panel, fits bool, err error) {
	blocks := append(slices.Clone(tree.Tabs[index].Blocks), *notice)
	for _, role := range []string{
		roleTokens, roleImages, roleRun, roleTimeSplit, roleWaits, roleKept, roleTeam,
	} {
		blocks = slices.DeleteFunc(blocks, func(block contracts.PanelBlock) bool { return block.Role == role })
		tree.Tabs[index].Blocks = blocks
		fits, err = panelFitsBudget(tree, limit)
		if fits || err != nil {
			return tree, fits, err
		}
	}
	if tree.Header == nil {
		return tree, false, nil
	}
	for i := range blocks {
		if text := encodedPrefix(
			blocks[i].Text,
			summaryExcerpt,
		); blocks[i].Role == roleSummary &&
			text != blocks[i].Text {
			blocks[i].Text, blocks[i].Truncated = text, true
			blocks[i].Part = panelPartRef(partKindText, tree.Header.ID, partSourceSummary)
		}
	}
	return withFewerLinks(tree, limit)
}

// withFewerLinks removes only the links that do not fit. Overview shows them, so an open member view needs none.
func withFewerLinks(tree contracts.Panel, limit int) (short contracts.Panel, fits bool, err error) {
	if tree.Header == nil {
		return tree, false, nil
	}
	header := *tree.Header
	tree.Header = &header
	for {
		fits, err = panelFitsBudget(tree, limit)
		if fits || err != nil || len(header.Links) == 0 {
			return tree, fits, err
		}
		header.Links = header.Links[:len(header.Links)-1]
	}
}

// limitPanelHeader reduces a tree whose tabs have no more content to remove.
func limitPanelHeader(tree contracts.Panel, limit int, notice *contracts.PanelBlock) (contracts.Panel, error) {
	tree, fits, err := withFewerLinks(tree, limit)
	if fits || err != nil {
		return tree, err
	}
	if tree.Header != nil && len(tree.Header.Filters) > 0 {
		header := *tree.Header
		header.Filters = nil
		tree.Header = &header
		fits, err = panelFitsBudget(tree, limit)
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
