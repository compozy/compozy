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
	roleFeed         = "feed"
	roleComposer     = "composer"
	panelFeedLimit   = 200
	// memberFilterPrefix is before the name of a member in a filter. It finds the messages from or to that member.
	memberFilterPrefix = roleMember + ":"
)

func kindFilters(locale panelLanguage) []contracts.PanelFilter {
	return []contracts.PanelFilter{
		{ID: "kind:question", Label: locale.text("swarm_questions")},
		{ID: "kind:decision", Label: locale.text("swarm_decisions")},
		{ID: "kind:handoff", Label: locale.text("swarm_handoffs")},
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
	feed.Role = roleFeed
	feed.Text = r.locale.text("swarm_messages_empty")
	feed.Hint = r.locale.text("swarm_messages_hint")
	if page.more {
		feed.Label = r.locale.text("swarm_newest")
	}
	feed.Filters = messageFilters(r)
	feed.UnreadFrom = page.unreadFrom
	tab := panel.Tab(messagesTab, r.locale.text("swarm_messages"), feed)
	tab.Unread = page.unreadOther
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
	filters := make([]contracts.PanelFilter, 0, len(r.Members)+len(messageKindFilters)+3)
	filters = append(filters,
		contracts.PanelFilter{ID: filterHighlights, Label: r.locale.text("swarm_highlights")},
		contracts.PanelFilter{ID: filterAll, Label: r.locale.text("swarm_all_messages")})
	for _, member := range r.Members {
		if member.State != stateAdding && member.State != stateAddFailed {
			filters = append(filters, contracts.PanelFilter{ID: memberFilterPrefix + member.Name, Label: member.Name})
		}
	}
	filters = append(filters, contracts.PanelFilter{ID: memberFilterPrefix + roleOperator, Label: roleOperator})
	return append(filters, messageKindFilters...)
}

func messageComposer(r *statusResult, target string, mentions []string) contracts.PanelBlock {
	action := swarmAction(r, "post", r.locale.text("swarm_send"))
	action.Fields = []string{fieldText}
	action.Input[fieldVia] = panelJSON(viaPanel)
	block := contracts.PanelBlock{
		ID: action.ID, Role: roleComposer, Placeholder: r.locale.text("swarm_composer"), Mentions: mentions,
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

// panelMessageBytes limits the encoded item of one message in a list. The part has the full text and the images.
const panelMessageBytes = 8 << 10

func panelMessageItem(
	message *feedMessage, id string, locale panelLanguage, limit int,
) contracts.PanelItem {
	number := strconv.Itoa(message.Seq)
	item := contracts.PanelItem{
		Number: new(int64(message.Seq)), Key: number, Author: message.Author.Name,
		Kind: message.Kind, Time: message.Time, To: message.Mentions, Via: message.Via,
		Headline: messageHeadline(message.Headline, message.Kind, message.Text, locale),
		ReplyTo:  int64(message.parent()),
	}
	// The text alone can use the limit. fitMessageItem makes space for the other fields.
	text := encodedPrefix(message.Text, limit)
	if len(text) < len(message.Text) {
		item.Truncated, item.Part = true, panelPartRef(partKindText, id, partSourceMessage, number)
	}
	item.Spans = messageSpans(text, message.Cites)
	return item
}

// fitMessageItem keeps the complete encoded item in the limit and returns its size with a comma. The text
// gets shorter first. If that is not sufficient, the last images, receipts and readers leave the item.
func fitMessageItem(item *contracts.PanelItem, id string, limit int) (size int, err error) {
	size, err = encodedSize(item)
	if err != nil || size <= limit {
		return size, err
	}
	item.Truncated, item.Part = true, panelPartRef(partKindText, id, partSourceMessage, item.Key)
	if size, err = encodedSize(item); err != nil {
		return size, err
	}
	if item.Spans, err = shortenSpans(item.Spans, size-limit); err != nil {
		return size, err
	}
	for {
		size, err = encodedSize(item)
		if err != nil || size <= limit {
			return size, err
		}
		switch {
		case len(item.Media) > 0:
			item.Media = item.Media[:len(item.Media)-1]
		case len(item.Receipts) > 0:
			item.Receipts = item.Receipts[:len(item.Receipts)-1]
		case len(item.To) > 0:
			item.To = item.To[:len(item.To)-1]
		default:
			return size, nil
		}
	}
}

// shortenSpans removes at least excess encoded bytes from the end of a text. It does not cut a reference or a
// character.
func shortenSpans(spans []contracts.PanelSpan, excess int) ([]contracts.PanelSpan, error) {
	// A shorter text span costs more than its text.
	const shortestText = 16
	for last := len(spans) - 1; last >= 0 && excess > 0; last-- {
		if span := &spans[last]; span.Type == panelText {
			size, err := encodedSize(span.Text)
			if err != nil {
				return nil, err
			}
			if keep := size - 1 - excess; keep >= shortestText {
				span.Text = encodedPrefix(span.Text, keep)
				return spans, nil
			}
		}
		size, err := encodedSize(spans[last])
		if err != nil {
			return nil, err
		}
		excess -= size
		spans = spans[:last]
	}
	return spans, nil
}

// parent is the message that this one continues: its reply target, or the first earlier message that it cites.
func (m *feedMessage) parent() int {
	if m.ReplyTo != 0 {
		return m.ReplyTo
	}
	for _, cited := range m.Cites {
		if cited < m.Seq {
			return cited
		}
	}
	return 0
}

func messageSpans(text string, cites []int) []contracts.PanelSpan {
	// Bound span overhead while preserving the whole body of even a dense 32 KiB message.
	const maxReferences = 128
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
			if err != nil || !slices.Contains(cites, seq) {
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
