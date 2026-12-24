package swarm

import (
	"context"
	"strconv"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// talkPart answers the messages between two members, the newest page first. Ref: talk:<swarm>:<member>:<member>.
// The cursor is the number of the last message of the page.
func talkPart(ctx context.Context, c call, req *panelPartRequest) (contracts.PanelPart, error) {
	if len(req.args) != 2 || req.args[0] == "" || req.args[1] == "" {
		return contracts.PanelPart{}, unknownPart()
	}
	pair := panelMention{From: req.args[0], To: req.args[1]}
	found, err := hasMentions(ctx, c.db, req.status.SwarmID, "", pair, 0)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	if !found {
		return contracts.PanelPart{}, unknownPart()
	}
	query := panelMessageQuery{locale: req.status.locale, edge: pair, flat: true, budget: req.budget - partEnvelope}
	query.questions = req.status.questions
	if req.cursor != "" {
		if query.last = messageNumber(req.cursor); query.last == 0 {
			return contracts.PanelPart{}, wrongPartCursor()
		}
		// The page before this one starts at the next number, so that message is in the pair.
		if found, err = hasMentions(ctx, c.db, req.status.SwarmID, "", pair, query.last+1); err != nil {
			return contracts.PanelPart{}, err
		} else if !found {
			return contracts.PanelPart{}, wrongPartCursor()
		}
	}
	page, err := readPanelMessages(ctx, c.db, req.status.SwarmID, query)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	if len(page.items) == 0 {
		return contracts.PanelPart{}, wrongPartCursor()
	}
	part := contracts.PanelPart{}
	if page.window.HasEarlier {
		part.Next = strconv.FormatInt(page.window.First-1, 10)
	}
	page.window.HasEarlier = false
	feed := panel.Feed(activityMessagesFeed, page.window, page.items...)
	feed.Role = roleFeed
	part.Blocks = []contracts.PanelBlock{feed}
	return part, nil
}
