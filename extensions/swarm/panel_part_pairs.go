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
	var cursor pairsCursor
	var err error
	if req.cursor == "" {
		cursor.through, err = lastMessage(ctx, c.db, r.SwarmID)
	} else {
		cursor, err = parsePairsCursor(req.cursor)
	}
	if err != nil {
		return contracts.PanelPart{}, err
	}
	block, err := pairsBlock(ctx, c.db, r, cursor, req.budget-partEnvelope)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	return contracts.PanelPart{Blocks: []contracts.PanelBlock{block}, Next: block.Next}, nil
}
