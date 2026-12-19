package swarm

import (
	"slices"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const assignmentFoldThreshold = 80

func panelOverview(r *statusResult, attention swarmAttention) []contracts.PanelBlock {
	blocks := make([]contracts.PanelBlock, 0, 3)
	switch {
	case attention.count > 0:
		blocks = append(blocks, panel.Attention(contracts.PanelBlock{
			ID:       "operator-attention",
			Title:    r.locale.text("swarm_needs_you"),
			Sessions: attention.sessions,
			Items:    attention.items,
		}))
	case r.State != stateFinished:
		blocks = append(
			blocks,
			panel.Text(
				contracts.PanelBlock{
					Text: r.locale.text("swarm_no_attention"),
				},
			),
		)
	}
	if waiting := waitingChain(r); len(waiting) > 0 {
		blocks = append(blocks, panel.List(contracts.PanelBlock{
			ID: waitingChainID, Groups: []contracts.PanelRowGroup{
				{
					Title: r.locale.text("swarm_waiting_member"),
					Count: len(waiting),
					Rows:  waiting,
				},
			},
		}))
	}
	return append(blocks, assignmentGroups(r))
}

func waitingChain(r *statusResult) []contracts.PanelRow {
	if r.State == stateFinished {
		return nil
	}
	cycles := waitCycles(r.Members)
	var rows []contracts.PanelRow
	for _, member := range r.Members {
		if len(member.BlockedOn) == 0 {
			continue
		}
		rows = append(rows, contracts.PanelRow{
			ID:    "waiting-" + member.Name,
			Title: member.Name,
			Subtitle: r.locale.format(
				"swarm_waits_on",
				map[string]any{"members": strings.Join(member.BlockedOn, ", ")},
			),
			SessionID: member.SessionID,
			Detail:    waitEvidence(member, cycles[member.Name], r.locale),
		})
	}
	return rows
}

func assignmentGroups(r *statusResult) contracts.PanelBlock {
	block := contracts.PanelBlock{ID: "assignments", Title: r.locale.text("swarm_assignments")}
	if r.Assignments.Total == 0 {
		message := r.locale.text("swarm_preparing_assignments")
		if r.State == stateFinished {
			message = r.locale.text("swarm_no_assignments")
		}
		block.Blocks = []contracts.PanelBlock{panel.Text(contracts.PanelBlock{Text: message})}
		return panel.Section(block)
	}
	byGroup := make(map[string][]memberSummary)
	for _, member := range r.Members {
		if member.Assignment != nil && member.State != stateAdding && member.State != stateAddFailed {
			byGroup[member.Group] = append(byGroup[member.Group], member)
		}
	}
	fold := r.Assignments.Total >= assignmentFoldThreshold
	for _, group := range r.Groups {
		block.Blocks = append(block.Blocks, assignmentGroup(group, byGroup[group.Name], fold, r.locale))
		delete(byGroup, group.Name)
	}
	var ungrouped []memberSummary
	for _, member := range r.Members {
		if _, exists := byGroup[member.Group]; exists &&
			member.Assignment != nil && member.State != stateAdding && member.State != stateAddFailed {
			ungrouped = append(ungrouped, member)
		}
	}
	if len(ungrouped) > 0 {
		block.Blocks = append(
			block.Blocks,
			assignmentGroup(group{Title: r.locale.text("swarm_ungrouped")}, ungrouped, fold, r.locale),
		)
	}
	return panel.Section(block)
}

func assignmentGroup(g group, members []memberSummary, fold bool, locale panelLanguage) contracts.PanelBlock {
	var active, finished []contracts.PanelRow
	var failed int
	for _, member := range members {
		row := contracts.PanelRow{
			ID: member.Name, Title: member.Name, Subtitle: member.Assignment.Title, SessionID: member.SessionID,
		}
		if member.Assignment.State == stateFinished {
			row.SecondaryState = locale.text("swarm_finished")
			finished = append(finished, row)
			continue
		}
		if member.Activity == activityFailed {
			failed++
		}
		active = append(active, row)
	}
	label := locale.format("swarm_finished_count", map[string]any{"finished": len(finished), "total": len(members)})
	block := contracts.PanelBlock{
		ID: "group-" + g.Name, Title: g.Title, Collapsed: fold, Subtitle: label,
	}
	if len(members) > 0 {
		block.Blocks = []contracts.PanelBlock{panel.Progress(contracts.PanelBlock{
			Label: label, Total: float64(len(members)),
			Segments: []contracts.PanelSegment{
				{
					Value: float64(len(finished)),
					Tone:  panelToneNeutral,
					Label: locale.text("swarm_finished"),
				},
				{Value: float64(failed), Tone: panelToneDestructive, Label: locale.text("swarm_failed")},
			},
		})}
	}
	if fold {
		block.Blocks = appendAssignmentRows(block.Blocks, locale.text("swarm_in_progress"), active, false)
		block.Blocks = appendAssignmentRows(block.Blocks, locale.text("swarm_finished"), finished, true)
	} else {
		block.Blocks = appendAssignmentRows(block.Blocks, "", append(active, finished...), false)
	}
	return panel.Section(block)
}

func appendAssignmentRows(
	blocks []contracts.PanelBlock, title string, rows []contracts.PanelRow, collapsed bool,
) []contracts.PanelBlock {
	for window := range slices.Chunk(rows, 200) {
		blocks = append(blocks, panel.List(contracts.PanelBlock{Groups: []contracts.PanelRowGroup{{
			Title: title, Count: len(rows), Rows: window, Collapsed: collapsed,
		}}}))
	}
	return blocks
}
