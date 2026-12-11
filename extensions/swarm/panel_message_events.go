package swarm

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"slices"
	"strconv"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type panelFeedEvent struct {
	Block       string   `json:"block"`
	First       int64    `json:"first"`
	Last        int64    `json:"last"`
	Filters     []string `json:"filters"`
	Query       *string  `json:"query"`
	ReadThrough int64    `json:"read_through"`
	Newest      bool     `json:"newest"`
	Citation    bool     `json:"citation"`
	Member      *string  `json:"member"`
}

func (v *swarmPanelView) feedEvent(ctx context.Context, event sdk.PanelEvent) error {
	if len(event.Args) != 1 || v.tree.Header == nil {
		return nil
	}
	wire, err := jsonv2.Marshal(event.Args[0])
	if err != nil {
		return err
	}
	var payload panelFeedEvent
	if err := jsonv2.Unmarshal(wire, &payload); err != nil {
		return nil
	}
	if event.Name == panelEventFocus && isRosterBlock(payload.Block) {
		return v.focusMember(ctx, event, payload.Member)
	}
	if payload.Block != messagesFeed {
		return nil
	}
	input := v.input
	query := &input.messages
	switch event.Name {
	case panelEventRange:
		return v.messageRange(ctx, event.Updates, payload)
	case panelEventFilter:
		query.filters = v.validFeedFilters(payload.Filters)
	case panelEventFocus:
		return v.focusMessages(ctx, event.Updates, payload)
	}
	if payload.Query != nil && (event.Name == panelEventFilter || event.Name == "search") {
		if len(*payload.Query) > maxMessageBytes {
			return invalid("query", "use a shorter search")
		}
		query.search = strings.TrimSpace(*payload.Query)
	}
	query.first, query.last = 0, 0
	input.selection.clearMessageFocus()
	return v.updateInput(ctx, input, event.Updates)
}

func isRosterBlock(id string) bool {
	suffix, ok := strings.CutPrefix(id, membersList+"-")
	if !ok {
		return id == membersList
	}
	index, err := strconv.Atoi(suffix)
	return err == nil && index > 0 && strconv.Itoa(index) == suffix
}

func (v *swarmPanelView) focusMember(ctx context.Context, event sdk.PanelEvent, member *string) error {
	if event.Seq <= v.memberSeq || member == nil || (*member != "" && *member != roleLead && !validName(*member)) {
		return nil
	}
	// Keep the latest intent, including a clear, for refresh even if rendering or publishing fails.
	v.memberSeq = event.Seq
	v.input = v.panelSelectionInput()
	v.input.selection.member = *member
	return v.update(ctx, v.input, event.Updates)
}

func (v *swarmPanelView) updateInput(ctx context.Context, input panelReadInput, updates sdk.PanelSession) error {
	if err := v.update(ctx, input, updates); err != nil {
		return err
	}
	v.input = input
	return nil
}

func (v *swarmPanelView) validFeedFilters(requested []string) []string {
	feed := messagesBlock(v.tree)
	if feed == nil {
		return nil
	}
	var result []string
	for _, filter := range feed.Filters {
		if slices.Contains(requested, filter.ID) {
			result = append(result, filter.ID)
		}
	}
	return result
}

func (v *swarmPanelView) focusMessages(
	ctx context.Context, updates sdk.PanelSession, event panelFeedEvent,
) error {
	input := v.input
	block := messagesBlock(v.tree)
	if event.ReadThrough < 0 || block == nil || event.ReadThrough > block.Window.Last && !event.Newest {
		return nil
	}
	if err := markPanelRead(ctx, v.scope.db, v.tree.Header.ID, event.ReadThrough, event.Newest); err != nil {
		return err
	}
	if event.Newest {
		input.messages.first, input.messages.last = 0, 0
		input.selection.ref = 0
	}
	return v.updateInput(ctx, input, updates)
}

func (v *swarmPanelView) messageRange(
	ctx context.Context, updates sdk.PanelSession, event panelFeedEvent,
) error {
	if event.First < 1 || event.Last < event.First {
		return nil
	}
	query := v.input.messages
	selection := v.panelSelectionInput().selection
	query.first, query.last = event.First, event.Last
	if event.Citation {
		query = panelMessageQuery{first: event.First, last: event.Last}
		if selection.graphFocused() || selection.ref != 0 {
			input := v.input
			input.messages = query
			input.selection.clearMessageFocus()
			return v.updateInput(ctx, input, updates)
		}
	} else if selection.graphFocused() || event.First == 1 && (len(query.filters) > 0 || query.search != "") {
		// A filtered window can span sparse message numbers. Query backward from its edge.
		query.first = 0
	}
	if v.needsReset {
		input := v.input
		input.messages = query
		return v.updateInput(ctx, input, updates)
	}
	page, err := readPanelMessages(ctx, v.scope.db, v.tree.Header.ID, selection.messageQuery(query))
	if err != nil {
		return err
	}
	block := messagesBlock(v.tree)
	if block == nil || len(page.items) == 0 {
		return nil
	}
	collection, err := messageCollection(block, page, panelRangePrepends(event, query, block.Window, page.window))
	if err != nil {
		return err
	}
	if err := v.publishMessageRange(updates, block, page, collection); err != nil {
		return err
	}
	query.first, query.last = block.Window.First, block.Window.Last
	v.input.messages = query
	return nil
}

func panelRangePrepends(
	event panelFeedEvent, query panelMessageQuery, current *contracts.PanelWindow, page contracts.PanelWindow,
) bool {
	return !event.Citation && event.Last == current.First-1 &&
		(query.first == 0 || page.Last == event.Last || len(query.filters) > 0 || query.search != "")
}

func (v *swarmPanelView) publishMessageRange(
	updates sdk.PanelSession, block *contracts.PanelBlock, page panelMessagePage, collection contracts.ViewCollection,
) error {
	window := page.window
	window.First, window.Last = *collection.FirstSeq, *collection.LastSeq
	var label string
	items := page.items
	switch {
	case collection.Op == panelCollectionPrepend:
		label = block.Label
		items = append(items, block.Items...)
	case page.more:
		label = "Go to newest"
	}
	if window.HasEarlier != block.Window.HasEarlier || window.Total != block.Window.Total || label != block.Label {
		if err := v.patchMessageRange(updates, collection, window, label); err != nil {
			v.needsReset = true
			return err
		}
	} else if err := updates.Collection(collection); err != nil {
		v.needsReset = true
		return err
	}
	block.Items, block.Window, block.Label = items, &window, label
	return nil
}

// panelPatchAdd is the JSON Patch add operation.
const panelPatchAdd = "add"

func (v *swarmPanelView) patchMessageRange(
	updates sdk.PanelSession, collection contracts.ViewCollection, window contracts.PanelWindow, label string,
) error {
	tab := slices.IndexFunc(v.tree.Tabs, func(tab contracts.PanelTab) bool { return tab.ID == messagesTab })
	path := "/tabs/" + strconv.Itoa(tab) + "/blocks/0"
	ops := []contracts.PatchOp{
		{Op: "replace", Path: path + "/window", Value: panelJSON(window)},
		{Op: panelPatchAdd, Path: path + "/label", Value: panelJSON(label)},
	}
	if collection.Op == panelCollectionPrepend {
		for _, item := range slices.Backward(collection.Items) {
			ops = append(ops, contracts.PatchOp{Op: panelPatchAdd, Path: path + "/items/0", Value: item})
		}
	} else {
		ops = append(
			ops,
			contracts.PatchOp{Op: panelPatchAdd, Path: path + "/items", Value: panelJSON(collection.Items)},
		)
	}
	return updates.Patch(ops...)
}

func messageCollection(
	block *contracts.PanelBlock, p panelMessagePage, prepend bool,
) (contracts.ViewCollection, error) {
	update := contracts.ViewCollection{
		Block: messagesFeed, Op: "reset", FirstSeq: &p.window.First, LastSeq: &p.window.Last,
		Items: make([]json.RawMessage, 0, len(p.items)),
	}
	for _, item := range p.items {
		raw, err := json.Marshal(item)
		if err != nil {
			return update, err
		}
		update.Items = append(update.Items, raw)
	}
	if prepend {
		fits, err := canPrependMessages(block, p)
		if err != nil {
			return update, err
		}
		if fits {
			update.Op, update.LastSeq = panelCollectionPrepend, &block.Window.Last
		}
	}
	return update, nil
}

func canPrependMessages(block *contracts.PanelBlock, p panelMessagePage) (bool, error) {
	if len(p.items) == 0 || p.window.Last >= block.Window.First ||
		len(p.items)+len(block.Items) > panelFeedLimit {
		return false, nil
	}
	prefix, err := json.Marshal(p.items)
	if err != nil {
		return false, err
	}
	suffix, err := json.Marshal(block.Items)
	if err != nil {
		return false, err
	}
	return len(prefix)+len(suffix) <= panelFeedBytes, nil
}

func messagesBlock(tree contracts.Panel) *contracts.PanelBlock {
	for _, tab := range tree.Tabs {
		if tab.ID == messagesTab && len(tab.Blocks) > 0 && tab.Blocks[0].ID == messagesFeed {
			return &tab.Blocks[0]
		}
	}
	return nil
}
