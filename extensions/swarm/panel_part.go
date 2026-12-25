package swarm

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// The kinds of a part. A part value starts with its kind, and PanelPart.Kind repeats it.
const (
	partKindMember   = "member"
	partKindText     = "text"
	partKindActivity = "activity"
	partKindPairs    = "pairs"
	partKindTalk     = "talk"
	partKindNotes    = "notes"
)

const (
	fieldPart = "part"
	// Both limits are for encoded JSON. A live frame has the header, one tab or detail, and one part.
	// A read sends a part two times, as fields and as text. A live tree also has its header and its tabs.
	panelPartBudget   = 64 * 1024
	panelDetailBudget = 96 * 1024
)

// panelPartFunc answers one kind of part. It returns the content and Next.
// The caller sets Ref, Cursor and Kind.
type panelPartFunc func(ctx context.Context, c call, req *panelPartRequest) (contracts.PanelPart, error)

// panelPartKind is the registry of the kinds. It returns nil for a kind that does not exist.
func panelPartKind(kind string) panelPartFunc {
	switch kind {
	case partKindMember:
		return memberPart
	case partKindText:
		return textPart
	case partKindActivity:
		return activityPart
	case partKindPairs:
		return pairsPart
	case partKindTalk:
		return talkPart
	case partKindNotes:
		return notesPart
	default:
		return nil
	}
}

// panelPartRequest is an authorized request for a part of one swarm.
type panelPartRequest struct {
	// The status has the locale of the reader.
	panelRefreshSource
	// args are the segments after the swarm ID.
	args   []string
	cursor string
	// budget limits the encoded JSON of the answer.
	budget int
}

// panelPartRef builds the value that a block, row or item gives in its field part.
func panelPartRef(kind, swarmID string, args ...string) string {
	return strings.Join(append([]string{kind, swarmID}, args...), ":")
}

func parsePanelPartRef(ref string) (kind, swarmID string, args []string, err error) {
	segments := strings.Split(ref, ":")
	if len(segments) < 2 || segments[1] == "" || panelPartKind(segments[0]) == nil {
		return "", "", nil, unknownPart()
	}
	return segments[0], segments[1], segments[2:], nil
}

func unknownPart() error {
	return invalid(fieldPart, "use a part value from an earlier read of this panel")
}

// panelPartSelection is a part that a reader opened.
type panelPartSelection struct {
	ref    string
	cursor string
}

func (s panelPartSelection) isDetail() bool {
	return strings.HasPrefix(s.ref, partKindMember+":")
}

// target gives the kind and the arguments of a part of the swarm id. It refuses a part of another swarm.
func (s panelPartSelection) target(id string) (kind string, args []string, err error) {
	kind, swarmID, args, err := parsePanelPartRef(s.ref)
	if err == nil && swarmID != id {
		err = swarmNotFound()
	}
	return kind, args, err
}

func (s panelPartSelection) read(
	ctx context.Context, c call, source *panelRefreshSource,
) (contracts.PanelPart, error) {
	kind, args, err := s.target(source.status.SwarmID)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	budget := panelPartBudget
	if s.isDetail() {
		budget = panelDetailBudget
	}
	part, err := panelPartKind(kind)(ctx, c, &panelPartRequest{
		panelRefreshSource: *source, args: args, cursor: s.cursor, budget: budget,
	})
	part.Ref, part.Cursor, part.Kind = s.ref, s.cursor, kind
	return part, err
}

// showParts puts the parts that are open in a live view into the tree. A failed part keeps its reason,
// so the other content of the view stays current.
func (s swarmPanelSelection) showParts(
	ctx context.Context, c call, tree *contracts.Panel, source *panelRefreshSource,
) error {
	for _, open := range []panelPartSelection{s.detail, s.part} {
		if open.ref == "" {
			continue
		}
		part, err := open.read(ctx, c, source)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			part = failedPart(ctx, open, source.status.locale, err)
		}
		setPanelPart(tree, open, &part)
	}
	return nil
}

func setPanelPart(tree *contracts.Panel, open panelPartSelection, part *contracts.PanelPart) {
	if open.isDetail() {
		tree.Detail = part
		return
	}
	tree.Part = part
}

func failedPart(ctx context.Context, open panelPartSelection, locale panelLanguage, err error) contracts.PanelPart {
	reason := contracts.PanelPartError{Code: domainError(err), Message: locale.text("swarm_part_failed")}
	if rpc, ok := errors.AsType[*sdk.RPCError](err); ok && reason.Code != "" {
		reason.Message = rpc.Message
	} else {
		reason.Code = "panel_failed"
		slog.WarnContext(ctx, "Could not read a Swarm panel part", "part", open.ref, "error", err)
	}
	return contracts.PanelPart{Ref: open.ref, Cursor: open.cursor, Error: &reason}
}

// selectPart takes the swarm from the part value, so a part of an earlier swarm needs no other input.
func (in *panelReadInput) selectPart() error {
	if in.Part == "" {
		if in.Cursor != "" {
			return invalid(fieldCursor, "use it only with part")
		}
		return nil
	}
	if in.Tab != "" || in.After != 0 || in.Limit != 0 {
		return invalid(fieldPart, "do not use it with tab, after or limit")
	}
	_, swarmID, _, err := parsePanelPartRef(in.Part)
	if err != nil {
		return err
	}
	if in.SwarmID != "" && in.SwarmID != swarmID {
		return invalid("swarm_id", "omit it, because the part value has its swarm")
	}
	in.SwarmID = swarmID
	return nil
}

func readPanelPart(ctx context.Context, c call, in panelReadInput) (contracts.PanelSourceResult, error) {
	source, _, err := newPanelRefresh().base(ctx, c, in.SessionID, in.SwarmID, 0, in.locale)
	if err != nil {
		return contracts.PanelSourceResult{}, err
	}
	source.status.locale = in.locale
	open := panelPartSelection{ref: in.Part, cursor: in.Cursor}
	part, err := open.read(ctx, c, &source)
	if err != nil {
		return contracts.PanelSourceResult{}, err
	}
	tree := panel.New(panelPartHeader(&source.status))
	setPanelPart(&tree, open, &part)
	return contracts.PanelSourceResult{Tree: &tree, More: part.Next != ""}, nil
}

// panelPartEvent opens, continues or closes a part of a live view.
func (p *provider) panelPartEvent(ctx context.Context, req sdk.PanelPartRequest) error {
	view, found, err := p.panelView(req.ViewSession)
	if !found || err != nil {
		return err
	}
	view.mu.Lock()
	defer view.mu.Unlock()
	open := panelPartSelection{ref: req.Ref, cursor: req.Cursor}
	input := view.input
	slot, seq := &input.selection.part, &view.partSeq
	if open.isDetail() {
		slot, seq = &input.selection.detail, &view.detailSeq
	}
	// The host can deliver callbacks out of order. The newest request of a slot wins.
	if req.Seq <= *seq {
		return nil
	}
	*seq = req.Seq
	if req.Close {
		if slot.ref != req.Ref {
			return nil
		}
		open = panelPartSelection{}
	} else if _, _, err := open.target(input.selection.swarmID); err != nil {
		// The refusal is only in this frame. A saved member of another swarm keeps all tabs closed.
		next, part := view.tree, failedPart(ctx, open, input.locale, err)
		setPanelPart(&next, open, &part)
		return view.answerPart(ctx, input, next, req.Updates)
	}
	*slot = open
	next, page, err := renderSwarmPanel(ctx, view.scope, input)
	if err != nil {
		return err
	}
	view.questions = page.questions
	return view.answerPart(ctx, input, next, req.Updates)
}
