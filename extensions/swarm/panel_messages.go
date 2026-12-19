package swarm

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	messagesTab      = "messages"
	messagesFeed     = "swarm-messages"
	mentionsOperator = "mentions_me"
	panelFeedLimit   = 200
)

func kindFilters(locale panelLanguage) []contracts.PanelFilter {
	return []contracts.PanelFilter{
		{ID: "kind:brief", Label: locale.text("swarm_briefs")},
		{ID: "kind:note", Label: locale.text("swarm_notes")},
		{ID: "kind:blocked", Label: locale.text("swarm_blocked")},
		{ID: "kind:done", Label: locale.text("swarm_done")},
		{ID: "kind:error", Label: locale.text("swarm_errors")},
		{ID: "kind:system", Label: locale.text("swarm_system")},
		{ID: mentionsOperator, Label: locale.text("swarm_mentions_me")},
	}
}

func panelMessages(r *statusResult, page panelMessagePage) contracts.PanelTab {
	feed := panel.Feed(messagesFeed, page.window, page.items...)
	feed.Search = true
	feed.Rail = true
	feed.Text = r.locale.text("swarm_messages_empty")
	feed.Hint = r.locale.text("swarm_messages_hint")
	if page.more {
		feed.Label = r.locale.text("swarm_newest")
	}
	feed.Filters = messageFilters(r)
	feed.UnreadFrom = page.unreadFrom
	tab := panel.Tab(messagesTab, r.locale.text("swarm_messages"), feed)
	if page.unread > 0 {
		tab.Badge = new(page.unread)
	}
	if r.State != stateFinished {
		mentions := []string{mentionAll}
		for _, member := range r.Members {
			if member.State == stateLive {
				mentions = append(mentions, member.Name)
			}
		}
		for _, group := range r.Groups {
			mentions = append(mentions, group.Name)
		}
		tab.Blocks = append(tab.Blocks, messageComposer(r, "", slices.Compact(mentions)))
	}
	return tab
}

func messageFilters(r *statusResult) []contracts.PanelFilter {
	messageKindFilters := kindFilters(r.locale)
	filters := make([]contracts.PanelFilter, 0, len(r.Members)+len(messageKindFilters)+1)
	for _, member := range r.Members {
		if member.State != stateAdding && member.State != stateAddFailed {
			filters = append(filters, contracts.PanelFilter{ID: "member:" + member.Name, Label: member.Name})
		}
	}
	filters = append(filters, contracts.PanelFilter{ID: "member:operator", Label: "operator"})
	return append(filters, messageKindFilters...)
}

func messageComposer(r *statusResult, target string, mentions []string) contracts.PanelBlock {
	action := swarmAction(r, "post", r.locale.text("swarm_send"))
	action.Fields = []string{fieldText}
	block := contracts.PanelBlock{
		ID: action.ID, Placeholder: r.locale.text("swarm_composer"), Mentions: mentions,
		Submit: &contracts.PanelSubmit{Action: action, Field: fieldText},
	}
	if target != "" {
		block.ID += "-" + target
		block.Submit.Action.ID = block.ID
		block.Text = "@" + target + " "
		block.Title = r.locale.format("swarm_message_target", map[string]any{paramMember: target})
	}
	if r.State == statePaused {
		block.Hint = r.locale.text("swarm_paused_wakes")
	}
	return panel.Composer(block)
}

func panelMessageItem(message feedMessage) contracts.PanelItem {
	seq := int64(message.Seq)
	item := contracts.PanelItem{
		Number: new(seq), Key: strconv.Itoa(message.Seq), Author: message.Author.Name,
		Kind: message.Kind, Time: message.Time, Spans: messageSpans(message),
	}
	return item
}

func messageSpans(message feedMessage) []contracts.PanelSpan {
	// Bound span overhead while preserving the whole body of even a dense 32 KiB message.
	const maxReferences = 128
	text := message.Text
	var spans []contracts.PanelSpan
	start := 0
	for _, match := range references.FindAllStringIndex(text, maxReferences) {
		if !referenceBoundary(text, match[0], match[1]) {
			continue
		}
		token := text[match[0]:match[1]]
		span := contracts.PanelSpan{Type: panelSpanMention, Name: token[1:]}
		if token[0] == '#' {
			seq, err := strconv.Atoi(token[1:])
			if err != nil || !slices.Contains(message.Cites, seq) {
				continue
			}
			span = contracts.PanelSpan{Type: "cite", Ref: strconv.Itoa(seq), Text: token}
		}
		if match[0] > start {
			spans = append(spans, contracts.PanelSpan{Type: panelText, Text: text[start:match[0]]})
		}
		spans = append(spans, span)
		start = match[1]
	}
	if start < len(text) {
		spans = append(spans, contracts.PanelSpan{Type: panelText, Text: text[start:]})
	}
	return spans
}

func messageTabLink(number int64, label string) contracts.PanelSpan {
	return contracts.PanelSpan{Type: panelSpanTab, ID: messagesTab, Ref: strconv.FormatInt(number, 10), Text: label}
}

func messageLink(number int64) contracts.PanelSpan {
	return messageTabLink(number, fmt.Sprintf("#%d", number))
}
