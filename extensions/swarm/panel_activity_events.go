package swarm

import (
	"context"
	jsonv2 "encoding/json/v2"
	"math"
	"slices"
	"strconv"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type panelReplayEvent struct {
	Block string `json:"block"`
	At    *int64 `json:"at"`
	Live  bool   `json:"live"`
}

type panelFocusEvent struct {
	Block string        `json:"block"`
	Node  string        `json:"node"`
	Edge  *panelMention `json:"edge"`
	Ref   string        `json:"ref"`
}

func (v *swarmPanelView) activityProgressEvent(ctx context.Context, event sdk.PanelEvent) (bool, error) {
	switch event.Name {
	case panelEventRange:
		var args panelFeedEvent
		if decodeSwarmPanelEvent(event.Args, &args) {
			switch args.Block {
			case activityLanes, activityGraph, progressCaptures:
				return true, v.historyRange(ctx, event.Updates, args)
			}
		}
	case "replay":
		return true, v.replayActivity(ctx, event)
	case panelEventFocus:
		var args panelFocusEvent
		if decodeSwarmPanelEvent(event.Args, &args) && (args.Block == activityGraph || args.Block == progressCaptures) {
			return true, v.focusSwarmPanel(ctx, event, args)
		}
	case panelEventTabSelect:
		if len(event.Args) == 1 && v.input.selection.ref != 0 {
			if tab, ok := event.Args[0].(string); ok && tab != messagesTab {
				input := v.panelSelectionInput()
				input.Tab, input.selection.ref = tab, 0
				return true, v.applyPanelSelection(ctx, input, event.Updates)
			}
		}
	}
	return false, nil
}

func (v *swarmPanelView) historyRange(
	ctx context.Context, updates sdk.PanelSession, args panelFeedEvent,
) error {
	block := findSwarmPanelBlock(v.tree.Tabs, args.Block)
	if block == nil || block.Window == nil || args.First < 1 || args.First > block.Window.Total ||
		args.Last < args.First {
		return nil
	}
	input := v.panelSelectionInput()
	requested := contracts.PanelRange{From: args.First, To: args.Last}
	switch args.Block {
	case activityLanes:
		input.selection.activityWindow = requested
		input.selection.replay = nil
		input.selection.graphWindow = contracts.PanelRange{}
	case activityGraph:
		input.selection.graphWindow = requested
	case progressCaptures:
		input.selection.progressWindow = requested
	}
	return v.updateInput(ctx, input, updates)
}

func decodeSwarmPanelEvent(args []any, target any) bool {
	if len(args) != 1 {
		return false
	}
	data, err := jsonv2.Marshal(args[0])
	return err == nil && jsonv2.Unmarshal(data, target) == nil
}

func (v *swarmPanelView) replayActivity(ctx context.Context, event sdk.PanelEvent) error {
	var args panelReplayEvent
	if !decodeSwarmPanelEvent(event.Args, &args) || args.Block != activityLanes || args.At == nil {
		return nil
	}
	index := slices.IndexFunc(v.tree.Tabs, func(tab contracts.PanelTab) bool { return tab.ID == activityTab })
	if index < 0 {
		return nil
	}
	block := findSwarmPanelBlock(v.tree.Tabs[index:index+1], activityLanes)
	if block == nil || block.Range == nil {
		return nil
	}
	input := v.panelSelectionInput()
	input.selection.replay = nil
	input.selection.graphWindow = contracts.PanelRange{}
	if !args.Live || (block.Window != nil && block.Window.Last < block.Window.Total) {
		bounds := *block.Range
		input.selection.replay = &panelPlayback{PanelRange: bounds, at: min(bounds.To, max(bounds.From, *args.At))}
		if block.Window != nil {
			input.selection.replay.window = contracts.PanelRange{From: block.Window.First, To: block.Window.Last}
		}
	}
	r, err := readStatus(ctx, v.scope.db, input.selection.swarmID)
	if err != nil {
		return err
	}
	tab, err := panelActivityTab(ctx, v.scope.db, &r, input.selection)
	if err != nil {
		return err
	}
	next := v.tree
	next.Tabs = slices.Clone(v.tree.Tabs)
	next.Tabs[index] = tab
	if err := v.patchTree(ctx, next, event.Updates); err != nil {
		return err
	}
	v.input = input
	return nil
}

func (v *swarmPanelView) focusSwarmPanel(ctx context.Context, event sdk.PanelEvent, args panelFocusEvent) error {
	input := v.panelSelectionInput()
	switch args.Block {
	case activityGraph:
		graph := findSwarmPanelBlock(v.tree.Tabs, activityGraph)
		if graph == nil || !selectMentionGraph(&input.selection, graph, args) {
			return nil
		}
		input.messages = panelMessageQuery{}
	case progressCaptures:
		if args.Ref == "" {
			input.selection.ref = 0
			break
		}
		seq, err := strconv.ParseInt(strings.TrimPrefix(args.Ref, "#"), 10, 64)
		if err != nil || seq < 1 || !panelHasCaptureRef(v.tree.Tabs, seq) {
			return nil
		}
		input.selection.node, input.selection.edge, input.selection.ref = "", panelMention{}, seq
		input.Tab = messagesTab
		input.messages = panelMessageQuery{first: seq, last: seq + min(49, math.MaxInt64-seq)}
	default:
		return nil
	}
	return v.applyPanelSelection(ctx, input, event.Updates)
}

func (s swarmPanelSelection) graphFocused() bool {
	return s.node != "" || s.edge.From != ""
}

func (s swarmPanelSelection) messageQuery(query panelMessageQuery) panelMessageQuery {
	query.node, query.edge = s.node, s.edge
	return query
}

func (s *swarmPanelSelection) clearMessageFocus() {
	s.node, s.edge, s.ref = "", panelMention{}, 0
}

func (v *swarmPanelView) panelSelectionInput() panelReadInput {
	input := v.input
	if header := v.tree.Header; header != nil && input.selection.swarmID != header.ID {
		input.selection = swarmPanelSelection{swarmID: header.ID}
	}
	return input
}

func (v *swarmPanelView) applyPanelSelection(
	ctx context.Context,
	input panelReadInput,
	updates sdk.PanelSession,
) error {
	if err := v.update(ctx, input, updates); err != nil {
		return err
	}
	v.input = input
	return nil
}

func selectMentionGraph(s *swarmPanelSelection, block *contracts.PanelBlock, args panelFocusEvent) bool {
	switch {
	case args.Node != "":
		if !slices.ContainsFunc(block.Nodes, func(node contracts.PanelNode) bool { return node.ID == args.Node }) {
			return false
		}
		s.node, s.edge = args.Node, panelMention{}
	case args.Edge != nil:
		if !slices.ContainsFunc(block.Edges, func(edge contracts.PanelEdge) bool {
			return edge.From == args.Edge.From && edge.To == args.Edge.To
		}) {
			return false
		}
		s.node, s.edge = "", *args.Edge
	default:
		s.node, s.edge = "", panelMention{}
	}
	s.ref = 0
	return true
}

func panelHasCaptureRef(tabs []contracts.PanelTab, seq int64) bool {
	block := findSwarmPanelBlock(tabs, progressCaptures)
	if block == nil {
		return false
	}
	ref := strconv.FormatInt(seq, 10)
	for _, series := range block.Series {
		if slices.ContainsFunc(series.Items, func(media contracts.PanelMedia) bool { return media.Ref == ref }) {
			return true
		}
	}
	return false
}

func findSwarmPanelBlock(tabs []contracts.PanelTab, id string) *contracts.PanelBlock {
	for _, tab := range tabs {
		for i := range tab.Blocks {
			block := &tab.Blocks[i]
			if block.ID == id {
				return block
			}
			if nested := findSwarmPanelBlock(block.Tabs, id); nested != nil {
				return nested
			}
		}
	}
	return nil
}
