package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// activityPart answers a page of the activity entries, from the newest one. Ref: activity:<swarm>.
func activityPart(ctx context.Context, c call, req *panelPartRequest) (contracts.PanelPart, error) {
	if len(req.args) != 0 {
		return contracts.PanelPart{}, unknownPart()
	}
	var before *activityKey
	if req.cursor != "" {
		key, err := parseActivityCursor(req.cursor)
		if err != nil {
			return contracts.PanelPart{}, err
		}
		if err := requireActivityKey(ctx, c.db, req.status.SwarmID, key); err != nil {
			return contracts.PanelPart{}, err
		}
		before = &key
	}
	r := &req.status
	entries, err := loadActivity(ctx, c.db, r, before)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	// A page has a cursor only when an older entry exists.
	if before != nil && len(entries) == 0 {
		return contracts.PanelPart{}, wrongPartCursor()
	}
	b := newActivityBuilder(r)
	oldest, err := b.addPage(entries, req.budget-partEnvelope)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	var to int64
	if len(entries) > 0 {
		to = entries[0].key.at
	}
	block := b.finish(r, oldest.at, to)
	return contracts.PanelPart{Blocks: []contracts.PanelBlock{block}, Next: block.Next}, nil
}
