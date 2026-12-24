package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// pairsPart answers a page of the pair table, from the heaviest pair. Ref: pairs:<swarm>.
func pairsPart(ctx context.Context, c call, req *panelPartRequest) (contracts.PanelPart, error) {
	if len(req.args) != 0 {
		return contracts.PanelPart{}, unknownPart()
	}
	r := &req.status
	last, err := lastMessage(ctx, c.db, r.SwarmID)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	cursor := pairsCursor{through: last}
	if req.cursor != "" {
		if cursor, err = parsePairsCursor(req.cursor); err != nil {
			return contracts.PanelPart{}, err
		}
	}
	block, err := pairsBlock(ctx, c.db, r, cursor, req.budget-partEnvelope)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	// A page gives a next cursor only when that cursor has a pair.
	if cursor.through > last || cursor.offset > 0 && len(block.Edges) == 0 {
		return contracts.PanelPart{}, wrongPartCursor()
	}
	return contracts.PanelPart{Blocks: []contracts.PanelBlock{block}, Next: block.Next}, nil
}
