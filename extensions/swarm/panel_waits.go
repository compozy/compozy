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
		waitMentions("wait-targets-"+m.Name, locale.text("swarm_waiting_on"), m.BlockedOn),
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
				locale.text("swarm_circular_reports"),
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

// waitCycles maps each member of a deadlock to all its members: they wait only for each other and none works.
// Kosaraju's two passes exclude reporters who point into a cycle but cannot be reached from it.
func waitCycles(members []memberSummary) map[string][]string {
	working := make(map[string]bool)
	targets := make(map[string][]string)
	reporters := make(map[string][]string)
	for _, m := range members {
		working[m.Name] = m.Activity == activityWorking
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
		if len(component) > 1 && !slices.ContainsFunc(component, func(name string) bool {
			return working[name] || slices.ContainsFunc(targets[name], func(target string) bool {
				return !slices.Contains(component, target)
			})
		}) {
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
