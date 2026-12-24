package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	activityMessagesFeed  = "activity-messages"
	activityMessagesBytes = 24 << 10
)

func attachActivityMessages(
	ctx context.Context,
	db *swarmStore,
	r *statusResult,
	graph *contracts.PanelBlock,
	selection swarmPanelSelection,
) error {
	if !selection.graphFocused() {
		return nil
	}
	subject := selection.edge
	if selection.node != "" {
		subject = panelMention{From: selection.node}
	}
	query := selection.messageQuery(panelMessageQuery{limit: 50, budget: activityMessagesBytes}, r.locale)
	query.questions = r.questions
	page, err := readPanelMessages(ctx, db, r.SwarmID, query)
	if err != nil {
		return err
	}
	feed := panel.Feed(activityMessagesFeed, page.window, page.items...)
	feed.Spans = []contracts.PanelSpan{{Type: panelSpanMention, Name: subject.From}}
	feed.Title = r.locale.format("swarm_messages_involving", map[string]any{paramMember: subject.From})
	if subject.To != "" {
		feed.Spans = append(feed.Spans, contracts.PanelSpan{Type: panelSpanMention, Name: subject.To})
		feed.Title = r.locale.format("swarm_messages_from", map[string]any{"from": subject.From, "to": subject.To})
	}
	feed.Spans = append(
		feed.Spans,
		contracts.PanelSpan{Type: panelSpanTab, ID: messagesTab, Text: r.locale.text("swarm_messages")},
	)
	graph.Blocks = []contracts.PanelBlock{feed}
	return nil
}
