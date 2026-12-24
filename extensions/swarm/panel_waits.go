package swarm

import (
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	roleWaits = "waits"
	waitsMap  = "waits"
)

// waitsBlock draws who waits for whom. It has one edge for each pair, from the first active wait.
func waitsBlock(r *statusResult, id string) (contracts.PanelBlock, bool) {
	var edges []contracts.PanelEdge
	var lines []string
	for _, wait := range r.waits {
		if slices.ContainsFunc(edges, func(edge contracts.PanelEdge) bool {
			return edge.From == wait.Member && edge.To == wait.Target
		}) {
			continue
		}
		edges = append(edges, contracts.PanelEdge{
			From: wait.Member, To: wait.Target, Weight: 1, Since: wait.Since, Ref: strconv.Itoa(wait.Seq),
		})
		lines = append(lines, r.locale.format("swarm_waits_for",
			map[string]any{paramMember: wait.Member, "target": wait.Target}))
	}
	if len(edges) == 0 {
		return contracts.PanelBlock{}, false
	}
	block := contracts.PanelBlock{
		ID: id, Role: roleWaits, Edges: edges, Text: strings.Join(lines, "\n"),
		TableLabel: r.locale.text("swarm_waits_table"),
	}
	for _, member := range r.Members {
		if slices.ContainsFunc(edges, func(edge contracts.PanelEdge) bool {
			return edge.From == member.Name || edge.To == member.Name
		}) {
			block.Nodes = append(block.Nodes, contracts.PanelNode{
				ID: member.Name, Title: member.Name, SessionID: member.SessionID, Group: member.Group,
			})
		}
	}
	return panel.Graph(block), true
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
