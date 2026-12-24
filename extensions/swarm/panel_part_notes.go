package swarm

import (
	"context"
	"strconv"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// notesPart answers the messages of a fold row. Ref: notes:<swarm>:<first>:<last>, and then the names of the
// authors when the feed has a member filter. The cursor is the number of the next message.
func notesPart(ctx context.Context, c call, req *panelPartRequest) (contracts.PanelPart, error) {
	if len(req.args) < 2 {
		return contracts.PanelPart{}, unknownPart()
	}
	first, last := messageNumber(req.args[0]), messageNumber(req.args[1])
	if first == 0 || last < first {
		return contracts.PanelPart{}, unknownPart()
	}
	query := panelMessageQuery{
		locale: req.status.locale, first: first, last: last, notesOnly: true, budget: req.budget - partEnvelope,
	}
	for _, author := range req.args[2:] {
		query.filters = append(query.filters, memberFilterPrefix+author)
	}
	if req.cursor != "" {
		query.first = messageNumber(req.cursor)
		if query.first <= first || query.first > last {
			return contracts.PanelPart{}, wrongPartCursor()
		}
	}
	page, err := readPanelMessages(ctx, c.db, req.status.SwarmID, query)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	if len(page.items) == 0 {
		return contracts.PanelPart{}, unknownPart()
	}
	part := contracts.PanelPart{}
	if page.cut && page.window.Last < last {
		part.Next = strconv.FormatInt(page.window.Last+1, 10)
	}
	page.window.HasEarlier = false
	feed := panel.Feed("notes-"+req.args[0], page.window, page.items...)
	feed.Role = roleFeed
	part.Blocks = []contracts.PanelBlock{feed}
	return part, nil
}

// messageNumber returns 0 for a text that is not a message number.
func messageNumber(text string) int64 {
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number < 1 || strconv.FormatInt(number, 10) != text {
		return 0
	}
	return number
}
