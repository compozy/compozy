package swarm

import (
	"encoding/json"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	// Reserve room for the view envelope and for the feed to prepend another page.
	panelFrameBudget    = 240 * 1024
	panelLiveTreeBudget = panelFrameBudget - panelFeedBytes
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
	if stripWaitEvidence(tree.Tabs) {
		fits, err = panelFitsBudget(tree, limit)
		if fits || err != nil {
			return tree, err
		}
	}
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
		if index < 0 {
			continue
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
	return panel.New(panel.Header(contracts.PanelBlock{ID: id, Title: swarmTitle}), notice), nil
}

func panelTabWasReduced(tree contracts.Panel, tab string) bool {
	for _, item := range tree.Tabs {
		if item.ID == tab {
			return len(item.Blocks) == 1 && item.Blocks[0].ID == panelSizeNoticeID+"-"+tab
		}
	}
	return false
}

func panelFitsBudget(value any, limit int) (bool, error) {
	wire, err := json.Marshal(value)
	return len(wire) <= limit, err
}

// panelPartBytes measures the open parts, so the tabs use only the rest of the frame.
func panelPartBytes(open *contracts.Panel) (int, error) {
	if open.Detail == nil && open.Part == nil {
		return 0, nil
	}
	wire, err := json.Marshal(open)
	return len(wire), err
}
