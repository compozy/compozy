package swarm

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	activityTab     = "activity"
	activityEntries = "activity-entries"
	activityGraph   = "activity-pairs"
	activityTokens  = "activity-tokens"
	roleEntries     = "entries"
	rolePairs       = "pairs"
	roleTokens      = "tokens"
	laneLeft        = "left"
)

// Status words of a span in the team presentation. The status of a wait is not an error.
const (
	spanWork   = "work"
	spanWait   = "wait"
	spanFailed = "failed"
)

const (
	activityEntryLimit = 200
	// The older waits of the newest page use at least this part of its byte limit.
	activityWaitReserve = 8 << 10
)

type panelMention struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type swarmPanelSelection struct {
	swarmID        string
	member         string
	node           string
	edge           panelMention
	ref            int64
	progressWindow contracts.PanelRange
	// detail is the open member view. part is any other open part.
	detail, part panelPartSelection
}

// activityBudgets divides the byte limit of a tree. The open messages and the frame use the rest.
type activityBudgets struct{ entries, pairs, tokens int }

func activityBudgetsOf(tree int) activityBudgets {
	return activityBudgets{entries: min(96<<10, tree/2), pairs: min(40<<10, tree/5), tokens: min(16<<10, tree/10)}
}

func panelActivityTab(
	ctx context.Context, db *swarmStore, roster *panelRoster, selection swarmPanelSelection, budget activityBudgets,
) (contracts.PanelTab, error) {
	r := &roster.statusResult
	entries, err := newestActivity(ctx, db, r, budget.entries)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	through, err := lastMessage(ctx, db, r.SwarmID)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	pairs, err := pairsBlock(ctx, db, r, pairsCursor{through: through}, budget.pairs)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	if err := attachActivityMessages(ctx, db, r, &pairs, selection); err != nil {
		return contracts.PanelTab{}, err
	}
	blocks := []contracts.PanelBlock{entries, pairs}
	tokens, ok, err := roster.tokensBlock(ctx, db, budget.tokens)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	if ok {
		blocks = append(blocks, tokens)
	}
	return panel.Tab(activityTab, r.locale.text("swarm_activity"), blocks...), nil
}

// activityBuilder collects entries until the encoded block reaches its byte limit.
type activityBuilder struct {
	block contracts.PanelBlock
	// waits has the waits that the block does not show yet, by the number of their message.
	waits map[string]contracts.PanelSpan
	// lanes has the lanes that no entry uses yet.
	lanes map[string]contracts.PanelNode
	seen  map[activityKey]bool
	size  int
}

func newActivityBuilder(r *statusResult) *activityBuilder {
	b := &activityBuilder{
		block: contracts.PanelBlock{
			ID:   activityEntries,
			Role: roleEntries,
			Part: panelPartRef(partKindActivity, r.SwarmID),
		},
		waits: make(map[string]contracts.PanelSpan),
		lanes: make(map[string]contracts.PanelNode, len(r.Members)),
		seen:  make(map[activityKey]bool),
		size:  partEnvelope,
	}
	for i := range r.Members {
		if m := &r.Members[i]; rosterVisible(*m) {
			b.lanes[m.Name] = memberNode(r, m)
		}
	}
	for _, wait := range waitSpans(r) {
		b.waits[wait.Ref] = wait
	}
	return b
}

func encodedSize(value any) (int, error) {
	wire, err := json.Marshal(value)
	return len(wire) + 1, err
}

// addLane takes the lane on its first use. The operator has no lane.
func (b *activityBuilder) addLane(name string) {
	if lane, ok := b.lanes[name]; ok {
		b.block.Lanes = append(b.block.Lanes, lane)
		delete(b.lanes, name)
	}
}

// add takes an entry when it fits. A message brings the wait that it started, and each entry brings its lane.
func (b *activityBuilder) add(entry *activityEntry, limit int) (bool, error) {
	if b.seen[entry.key] {
		return true, nil
	}
	lane := entry.span.Lane
	size, err := encodedSize(entry.span)
	wait, waits := contracts.PanelSpan{}, false
	if entry.key.kind == activityMessage {
		lane = entry.mark.Lane
		size, err = encodedSize(entry.mark)
		if wait, waits = b.waits[entry.mark.Ref]; waits && err == nil {
			var more int
			more, err = encodedSize(wait)
			size += more
		}
	}
	if node, unused := b.lanes[lane]; unused && err == nil {
		var more int
		more, err = encodedSize(node)
		size += more
	}
	if err != nil || b.size+size > limit {
		return false, err
	}
	b.size += size
	b.addLane(lane)
	b.seen[entry.key] = true
	if entry.key.kind == activityTurn {
		b.block.Spans = append(b.block.Spans, entry.span)
		return true, nil
	}
	b.block.Marks = append(b.block.Marks, entry.mark)
	if waits {
		b.block.Spans = append(b.block.Spans, wait)
		delete(b.waits, entry.mark.Ref)
	}
	return true, nil
}

// addPage takes the entries from the newest one, and at least one. It returns the oldest entry of the page.
// An entry that the block already has counts one time.
func (b *activityBuilder) addPage(entries []activityEntry, limit int) (oldest activityKey, err error) {
	for i := range entries {
		if !b.seen[entries[i].key] && len(b.seen) >= activityEntryLimit {
			b.block.Next = oldest.cursor()
			break
		}
		allowed := limit
		if i == 0 {
			allowed = math.MaxInt
		}
		added, err := b.add(&entries[i], allowed)
		if err != nil {
			return oldest, err
		}
		if !added {
			b.block.Next = oldest.cursor()
			break
		}
		oldest = entries[i].key
	}
	return oldest, nil
}

// addOlderWaits takes the waits that reach into the page from a message before it.
func (b *activityBuilder) addOlderWaits(from int64, limit int) error {
	older := make([]contracts.PanelSpan, 0, len(b.waits))
	for _, wait := range b.waits {
		if wait.From < from && (wait.To == 0 || wait.To >= from) {
			older = append(older, wait)
		}
	}
	slices.SortFunc(older, func(a, c contracts.PanelSpan) int {
		return cmp.Or(cmp.Compare(c.From, a.From), cmp.Compare(a.ID, c.ID))
	})
	for _, wait := range older {
		size, err := encodedSize(wait)
		if err != nil || b.size+size > limit {
			return err
		}
		b.size += size
		b.block.Spans = append(b.block.Spans, wait)
	}
	return nil
}

// memberNode has a status only for a member that left: finished after a report, or left without one.
func memberNode(r *statusResult, m *memberSummary) contracts.PanelNode {
	node := contracts.PanelNode{ID: m.Name, Title: m.Name, SessionID: m.SessionID, Group: m.Group}
	// The end of the swarm retires each member, and that is not a member that left.
	if r.State != stateFinished && memberLeft(m.State) {
		node.Status = laneLeft
		if m.Assignment != nil && m.Assignment.State == taskFinished {
			node.Status = memberFinished
		}
	}
	return node
}

// finish puts the entries in time order. The range starts at the oldest entry of the page, or at the start
// of the run when no older entry exists. An entry outside the page can be older.
func (b *activityBuilder) finish(r *statusResult, oldest, to int64) contracts.PanelBlock {
	start := panelTime(r.createdAt).UnixMilli()
	if r.run.From != 0 {
		start = min(start, r.run.From)
	}
	from := oldest
	if from == 0 || b.block.Next == "" {
		from = start
		if oldest != 0 {
			from = min(start, oldest)
		}
	}
	b.block.Range = &contracts.PanelRange{From: from, To: max(to, from+1)}
	lanes := make([]contracts.PanelNode, 0, len(b.block.Lanes))
	for i := range r.Members {
		if index := slices.IndexFunc(b.block.Lanes, func(lane contracts.PanelNode) bool {
			return lane.ID == r.Members[i].Name
		}); index >= 0 {
			lanes = append(lanes, b.block.Lanes[index])
		}
	}
	b.block.Lanes = lanes
	slices.SortFunc(b.block.Spans, func(a, c contracts.PanelSpan) int {
		return cmp.Or(cmp.Compare(a.From, c.From), cmp.Compare(a.ID, c.ID))
	})
	slices.Reverse(b.block.Marks)
	return panel.Timeline(b.block)
}

// newestActivity has the newest page, all lanes, the last two turns of each lane, and the waits that reach
// into the page. So an open turn that is older than the page gets its end. These turns use at most half of the
// limits. Their own page has them again, and the reader merges the entries by ID.
func newestActivity(
	ctx context.Context, q feedQuery, r *statusResult, limit int,
) (contracts.PanelBlock, error) {
	b := newActivityBuilder(r)
	for i := range r.Members {
		if lane, ok := b.lanes[r.Members[i].Name]; ok {
			size, err := encodedSize(lane)
			if err != nil {
				return contracts.PanelBlock{}, err
			}
			b.size += size
			b.addLane(lane.ID)
		}
	}
	last, err := loadLastTurns(ctx, q, r)
	if err != nil {
		return contracts.PanelBlock{}, err
	}
	// The limit can cut this list, so the turns with the newest change come first. An open turn has no end.
	slices.SortStableFunc(last, func(a, c activityEntry) int {
		if (a.span.To == 0) != (c.span.To == 0) {
			return cmp.Compare(a.span.To, c.span.To)
		}
		return cmp.Compare(c.span.To, a.span.To)
	})
	for i := range last[:min(len(last), activityEntryLimit/2)] {
		if added, err := b.add(&last[i], limit/2); err != nil {
			return contracts.PanelBlock{}, err
		} else if !added {
			break
		}
	}
	entries, err := loadActivity(ctx, q, r, nil)
	if err != nil {
		return contracts.PanelBlock{}, err
	}
	oldest, err := b.addPage(entries, limit-activityWaitReserve)
	if err != nil {
		return contracts.PanelBlock{}, err
	}
	if err := b.addOlderWaits(oldest.at, limit); err != nil {
		return contracts.PanelBlock{}, err
	}
	to := r.run.To
	if len(entries) > 0 {
		to = max(to, entries[0].key.at)
	}
	return b.finish(r, oldest.at, to), nil
}

// waitSpans joins the edges of one message, because the member waits until the last one ends.
func waitSpans(r *statusResult) []contracts.PanelSpan {
	var spans []contracts.PanelSpan
	edges := r.run.Waits
	for first := 0; first < len(edges); {
		last := first + 1
		for last < len(edges) && edges[last].Seq == edges[first].Seq {
			last++
		}
		spans = append(spans, waitSpan(r, edges[first:last]))
		first = last
	}
	return spans
}

func waitSpan(r *statusResult, edges []waitEdge) contracts.PanelSpan {
	number := strconv.Itoa(edges[0].Seq)
	span := contracts.PanelSpan{
		ID: "wait:" + number, Ref: number, Lane: edges[0].Member, Status: spanWait, Tone: panelToneIdle,
		From: panelTime(edges[0].Since).UnixMilli(),
	}
	targets := make([]string, 0, len(edges))
	open := false
	for _, edge := range edges {
		targets = append(targets, edge.Target)
		open = open || edge.Until == ""
		span.To = max(span.To, panelTime(edge.Until).UnixMilli())
	}
	span.Label = r.locale.format("swarm_waiting_for", map[string]any{"members": strings.Join(targets, ", ")})
	switch {
	case !open:
		span.To = max(span.To, span.From)
	case r.State == stateFinished:
		span.To = max(r.run.To, span.From)
	default:
		span.To = 0
	}
	return span
}
