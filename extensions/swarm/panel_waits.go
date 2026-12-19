package swarm

import (
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const waitingChainID = "waiting-chain"

func waitEvidence(m memberSummary, cycle []string, locale panelLanguage) []contracts.PanelBlock {
	if m.blockedSeq == 0 || m.blockedAt == "" {
		return nil
	}
	details := []contracts.PanelBlock{
		waitMentions("wait-targets-"+m.Name, locale.Text("Waiting on ", "Aguardando "), m.BlockedOn),
		panel.Text(contracts.PanelBlock{
			ID: "wait-report-" + m.Name,
			Spans: []contracts.PanelSpan{
				messageLink(m.blockedSeq),
				{Type: panelText, Text: " " + feedExcerpt(messageLine(m.blockedText), 160)},
			},
		}),
		panel.Text(contracts.PanelBlock{ID: "wait-time-" + m.Name, Text: m.blockedAt}),
	}
	if len(cycle) > 0 {
		details = append(
			details,
			waitMentions(
				"wait-cycle-"+m.Name,
				locale.Text("Circular reports involving ", "Dependência circular entre "),
				cycle,
			),
		)
	}
	return details
}

func waitMentions(id, label string, names []string) contracts.PanelBlock {
	spans := []contracts.PanelSpan{{Type: panelText, Text: label}}
	for i, name := range names {
		if i > 0 {
			spans = append(spans, contracts.PanelSpan{Type: panelText, Text: ", "})
		}
		spans = append(spans, contracts.PanelSpan{Type: panelSpanMention, Name: name})
	}
	return panel.Text(contracts.PanelBlock{ID: id, Spans: spans})
}

// Kosaraju's two passes exclude reporters who point into a cycle but cannot be reached from it.
func waitCycles(members []memberSummary) map[string][]string {
	targets := make(map[string][]string)
	reporters := make(map[string][]string)
	for _, m := range members {
		if len(m.BlockedOn) == 0 {
			continue
		}
		targets[m.Name] = m.BlockedOn
		for _, target := range m.BlockedOn {
			reporters[target] = append(reporters[target], m.Name)
		}
	}
	seen := make(map[string]bool)
	var order []string
	for name := range targets {
		visitWaits(targets, seen, name, &order)
	}
	clear(seen)
	cycles := make(map[string][]string)
	for _, name := range slices.Backward(order) {
		var component []string
		visitWaits(reporters, seen, name, &component)
		if len(component) > 1 {
			slices.Sort(component)
			for _, participant := range component {
				cycles[participant] = component
			}
		}
	}
	return cycles
}

func visitWaits(edges map[string][]string, seen map[string]bool, name string, order *[]string) {
	if seen[name] {
		return
	}
	seen[name] = true
	for _, next := range edges[name] {
		visitWaits(edges, seen, next, order)
	}
	*order = append(*order, name)
}

// Remove the optional evidence together so a partial cycle never replaces the original list.
func stripWaitEvidence(tabs []contracts.PanelTab) bool {
	i := slices.IndexFunc(tabs, func(tab contracts.PanelTab) bool { return tab.ID == overviewTab })
	if i < 0 {
		return false
	}
	blocks := tabs[i].Blocks
	j := slices.IndexFunc(blocks, func(block contracts.PanelBlock) bool { return block.ID == waitingChainID })
	if j < 0 {
		return false
	}
	groups := slices.Clone(blocks[j].Groups)
	for k, group := range groups {
		rows := slices.Clone(group.Rows)
		for n := range rows {
			rows[n].Detail = nil
		}
		groups[k].Rows = rows
	}
	tabs[i].Blocks = slices.Clone(blocks)
	tabs[i].Blocks[j].Groups = groups
	return true
}
