package swarm

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func (v *swarmPanelView) historyRange(
	ctx context.Context, updates sdk.PanelSession, args panelBlockEvent,
) error {
	block := findSwarmPanelBlock(v.tree.Tabs, args.Block)
	if block == nil || block.Window == nil || args.First < 1 || args.First > block.Window.Total ||
		args.Last < args.First {
		return nil
	}
	input := v.input
	input.selection.progressWindow = contracts.PanelRange{From: args.First, To: args.Last}
	return v.updateInput(ctx, input, updates)
}

func (v *swarmPanelView) focusSwarmPanel(ctx context.Context, event sdk.PanelEvent, args panelBlockEvent) error {
	input := v.input
	switch args.Block {
	case activityGraph:
		found, err := selectMentions(ctx, v.scope.db, &input.selection, args)
		if err != nil || !found {
			return err
		}
		input.messages = panelMessageQuery{}
	case progressCaptures:
		if args.Ref == "" {
			input.selection.ref = 0
			break
		}
		seq := messageRef(args.Ref)
		if seq == 0 || !panelHasCaptureRef(v.tree.Tabs, seq) {
			return nil
		}
		input.selection.node, input.selection.edge, input.selection.ref = "", panelMention{}, seq
		input.messages = messagesFrom(seq)
	default:
		return nil
	}
	return v.updateInput(ctx, input, event.Updates)
}

// messageRef reads the number of a message, for example "12" or "#12". Without a number it gives 0.
func messageRef(ref string) int64 {
	seq, err := strconv.ParseInt(strings.TrimPrefix(ref, "#"), 10, 64)
	if err != nil || seq < 1 {
		return 0
	}
	return seq
}

// messagesFrom is the page that starts at one message, with each message on its own row.
func messagesFrom(seq int64) panelMessageQuery {
	return panelMessageQuery{first: seq, last: seq + min(49, math.MaxInt64-seq), flat: true}
}

func (s swarmPanelSelection) graphFocused() bool {
	return s.node != "" || s.edge.From != ""
}

func (s swarmPanelSelection) messageQuery(query panelMessageQuery, locale panelLanguage) panelMessageQuery {
	query.locale = locale
	query.node, query.edge = s.node, s.edge
	return query
}

func (s *swarmPanelSelection) clearMessageFocus() {
	s.node, s.edge, s.ref = "", panelMention{}, 0
}

// selectMentions accepts each member, and each pair that has a message, also outside the graph.
func selectMentions(ctx context.Context, q rowQuery, s *swarmPanelSelection, args panelBlockEvent) (bool, error) {
	var node string
	var edge panelMention
	switch {
	case args.Node != "":
		node = args.Node
	case args.Edge != nil:
		edge = *args.Edge
	}
	if node != "" || edge != (panelMention{}) {
		found, err := hasMentions(ctx, q, s.swarmID, node, edge, 0)
		if err != nil || !found {
			return false, err
		}
	}
	s.node, s.edge, s.ref = node, edge, 0
	return true, nil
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
