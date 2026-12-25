package browser

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	SnapshotBudget  = 20 << 10
	SnapshotTimeout = 10 * time.Second
)

type AXNode struct {
	NodeRef
	Role, Name, Value string
	Depth, Level      int
	Password          bool
	// Unread names the frame of this node if the snapshot has no content for it.
	Unread string
}

type SnapshotPage struct {
	TabID, URL, Title, VisibleText string
	Viewport                       Viewport
	Nodes                          []AXNode
}

type snapshotLine struct {
	index, depth int
	text         string
	node         *AXNode
	detail       snapshotDetail
}

// size includes the indent and the line break.
func (l *snapshotLine) size() int { return len(l.text) + 1 + 2*l.depth }

func formatLine(n *AXNode, index int, generation uint64, values *RedactedValues) snapshotLine {
	depth := min(max(0, n.Depth), SnapshotBudget/2)
	text := "- " + values.Scrub(n.Role)
	if n.Name != "" {
		text += " " + strconv.Quote(values.Scrub(n.Name))
	}
	if n.Password {
		text += " [value=" + strconv.Quote(redacted) + "]"
	} else if n.Value != "" {
		text += " [value=" + strconv.Quote(values.Scrub(n.Value)) + "]"
	}
	if n.Level > 0 {
		text += fmt.Sprintf(" [level=%d]", n.Level)
	}
	if n.BackendNodeID > 0 {
		text += fmt.Sprintf(" [ref=%d:%d]", generation, index)
	}
	return snapshotLine{index: index, depth: depth, text: text, node: n}
}

// FormatSnapshot removes visible text first. A tree over the budget then loses
// wrappers and text before controls. Page order and ref numbers do not change.
func FormatSnapshot(
	page SnapshotPage,
	generation uint64,
	maxBytes int,
	values *RedactedValues,
) (SnapshotResult, map[int]NodeRef) {
	if maxBytes <= 0 || maxBytes > SnapshotBudget {
		maxBytes = SnapshotBudget
	}
	values = snapshotRedactions(page, values)
	out := SnapshotResult{
		TabID:      page.TabID,
		Generation: generation,
		Viewport:   page.Viewport,
		URL: values.Scrub(
			page.URL,
		),
		Title:       values.Scrub(page.Title),
		VisibleText: values.Scrub(page.VisibleText),
		Omitted:     []string{},
	}
	lines := make([]snapshotLine, 0, len(page.Nodes))
	for i := range page.Nodes {
		if n := &page.Nodes[i]; n.Role != "" {
			lines = append(lines, formatLine(n, i+1, generation, values))
		}
	}
	total := treeSize(lines)
	if len(out.VisibleText)+max(0, total-1) > maxBytes && out.VisibleText != "" {
		out.VisibleText = ""
		out.Omitted = append(out.Omitted, "visible_text")
	}
	// The last line has no line break.
	if budget := maxBytes + 1; total > budget {
		out.Omitted = append(out.Omitted, "tree")
		lines = shortenTree(lines, budget)
	}
	for i := range page.Nodes {
		if name := values.Scrub(page.Nodes[i].Unread); name != "" && !slices.Contains(out.Omitted, name) {
			out.Omitted = append(out.Omitted, name)
		}
	}
	refs := make(map[int]NodeRef)
	var tree strings.Builder
	for i := range lines {
		line := &lines[i]
		if i > 0 {
			tree.WriteByte('\n')
		}
		tree.WriteString(strings.Repeat("  ", line.depth))
		tree.WriteString(line.text)
		if line.node.BackendNodeID > 0 {
			refs[line.index] = line.node.NodeRef
		}
	}
	out.Tree = tree.String()
	return out, refs
}

type SnapshotSource interface {
	PageState(context.Context) (SnapshotPage, error)
	AXTree(context.Context) ([]AXNode, error)
	Screenshot(context.Context, int) ([]byte, error)
}

// Snapshot reads from the driver without acquiring the writer queue. A source
// must honor context cancellation and must mask image data before returning it.
func (r *RefRegistry) Snapshot(
	ctx context.Context,
	actor Actor,
	source SnapshotSource,
	req SnapshotRequest,
	values *RedactedValues,
) (SnapshotResult, error) {
	ctx, cancel := context.WithTimeout(ctx, SnapshotTimeout)
	defer cancel()
	stamp := r.Begin(actor)
	pending := []string{"page_state", "ax_tree"}
	if req.IncludeImage {
		pending = append(pending, "screenshot")
	}
	fail := func(err error) error {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &Error{
				Code:          ErrorCodeTimeout,
				Message:       "The browser snapshot exceeded its deadline.",
				PendingStages: pending,
				Err:           context.DeadlineExceeded,
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	page, err := source.PageState(ctx)
	if err != nil || ctx.Err() != nil {
		return SnapshotResult{}, fail(err)
	}
	pending = pending[1:]
	page.Nodes, err = source.AXTree(ctx)
	if err != nil || ctx.Err() != nil {
		return SnapshotResult{}, fail(err)
	}
	pending = pending[1:]
	var image []byte
	if req.IncludeImage {
		image, err = source.Screenshot(ctx, 1280)
		if err != nil || ctx.Err() != nil {
			return SnapshotResult{}, fail(err)
		}
		pending = pending[1:]
	}
	out, refs := FormatSnapshot(page, stamp.Generation, req.MaxBytes, values)
	if ctx.Err() != nil {
		return SnapshotResult{}, fail(ctx.Err())
	}
	if err := r.Publish(stamp, refs); err != nil {
		return SnapshotResult{}, err
	}
	out.Image = image
	return out, nil
}

func snapshotRedactions(page SnapshotPage, values *RedactedValues) *RedactedValues {
	// A page can echo a password in a sibling node or its visible text.
	var local *RedactedValues
	for _, n := range page.Nodes {
		if !n.Password || n.Value == "" {
			continue
		}
		if local == nil {
			local = &RedactedValues{}
			if values != nil {
				values.mu.RLock()
				local.values = slices.Clone(values.values)
				values.mu.RUnlock()
			}
			values = local
		}
		local.Register(n.Value)
	}
	return values
}
