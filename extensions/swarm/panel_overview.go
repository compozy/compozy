package swarm

import (
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const assignmentFoldThreshold = 80

func panelOverview(r *statusResult, attention swarmAttention) []contracts.PanelBlock {
	blocks := make([]contracts.PanelBlock, 0, 2)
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
	return blocks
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
