package swarm

import (
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const assignmentFoldThreshold = 80

func panelOverview(r *statusResult, attention swarmAttention) []contracts.PanelBlock {
	var blocks []contracts.PanelBlock
	if len(attention.sessions) > 0 {
		blocks = append(blocks, panel.Attention(contracts.PanelBlock{
			ID:       "operator-attention",
			Title:    r.locale.text("swarm_needs_you"),
			Sessions: attention.sessions,
		}))
	}
	if len(attention.rows) > 0 {
		blocks = append(blocks, needsBlock(attention.rows, r.locale))
	}
	if waits, ok := waitsBlock(r, waitsMap); ok {
		blocks = append(blocks, waits)
	}
	if run, ok := runBlock(r, runTimeline); ok {
		blocks = append(blocks, run)
	}
	if split, ok := timeSplitBlock(r); ok {
		blocks = append(blocks, split)
	}
	return blocks
}
