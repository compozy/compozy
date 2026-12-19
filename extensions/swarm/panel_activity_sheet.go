package swarm

import (
	"context"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const activityMessagesFeed = "activity-messages"

func attachActivityMessages(
	ctx context.Context,
	db *swarmStore,
	id string,
	graph *contracts.PanelBlock,
	selection swarmPanelSelection,
	locale panelLanguage,
) error {
	if !selection.graphFocused() {
		return nil
	}
	subject, ok := activityMessageSubject(graph, selection)
	if !ok {
		return nil
	}
	query := selection.messageQuery(panelMessageQuery{limit: 50})
	if selection.replay != nil {
		query.throughMS = &selection.replay.at
	}
	page, err := readPanelMessages(ctx, db, id, query)
	if err != nil {
		return err
	}
	feed := panel.Feed(activityMessagesFeed, page.window, page.items...)
	feed.Spans = []contracts.PanelSpan{{Type: panelSpanMention, Name: subject.From}}
	feed.Title = locale.Text("Messages involving ", "Mensagens com ") + subject.From
	if subject.To != "" {
		feed.Spans = append(feed.Spans, contracts.PanelSpan{Type: panelSpanMention, Name: subject.To})
		feed.Title = locale.Text(
			"Messages where ",
			"Mensagens em que ",
		) + subject.From + locale.Text(
			" mentioned ",
			" mencionou ",
		) + subject.To
	}
	feed.Spans = append(
		feed.Spans,
		contracts.PanelSpan{Type: panelSpanTab, ID: messagesTab, Text: locale.Text("Messages", "Mensagens")},
	)
	feed.Text = locale.Text(
		"No messages recorded in the current replay window.",
		"Nenhuma mensagem neste intervalo da reprodução.",
	)
	graph.Blocks = []contracts.PanelBlock{feed}
	return nil
}

func activityMessageSubject(graph *contracts.PanelBlock, selection swarmPanelSelection) (panelMention, bool) {
	if selection.node != "" {
		found := slices.ContainsFunc(
			graph.Nodes,
			func(node contracts.PanelNode) bool { return node.ID == selection.node },
		)
		return panelMention{From: selection.node}, found
	}
	pair := selection.edge
	found := slices.ContainsFunc(graph.Edges, func(edge contracts.PanelEdge) bool {
		return edge.From == pair.From && edge.To == pair.To
	})
	return pair, found
}
