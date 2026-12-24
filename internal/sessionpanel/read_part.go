package sessionpanel

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
)

type panelPartInput struct {
	SessionID string `json:"session_id"`
	Part      string `json:"part"`
	Cursor    string `json:"cursor,omitempty"`
}

func (q PanelReadQuery) normalize() (PanelReadQuery, error) {
	if q.Part != "" {
		if q.Tab != "" || q.After != 0 || q.Limit != 0 {
			return q, invalidInput("part cannot be used with tab, after or limit")
		}
		return q, nil
	}
	if q.Cursor != "" {
		return q, invalidInput("cursor requires part")
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.After < 0 || q.Limit < 1 || q.Limit > 200 {
		return q, invalidInput("after must be non-negative and limit must be between 1 and 200")
	}
	return q, nil
}

// sourceInput keeps the input of a tab read unchanged, because a source tool can refuse an unknown input.
func sourceInput(scope Scope, item Contribution, query PanelReadQuery) (json.RawMessage, error) {
	if query.Part == "" {
		return json.Marshal(panelSourceInput{SessionID: scope.Session, PanelReadQuery: query})
	}
	if !item.Parts {
		return nil, invalidInput("This panel has no parts.")
	}
	return json.Marshal(panelPartInput{SessionID: scope.Session, Part: query.Part, Cursor: query.Cursor})
}

func (f TextFormat) renderHeaderResult(block *extensionprotocol.PanelBlock, line func(string)) {
	line(block.Proof)
	for _, link := range block.Links {
		line(link.Label + ": " + link.URL)
	}
}

func (f TextFormat) renderRow(row *extensionprotocol.PanelRow, line func(string)) {
	line(row.Title)
	line(row.Subtitle)
	line(row.Headline)
	if row.Handled {
		line(f.label("Handled"))
	}
	if row.Session != nil {
		switch {
		case !row.Session.Available:
			line(f.label("Session unavailable"))
		case f.SessionState != nil:
			line(f.SessionState(row.Session.State))
		default:
			line(row.Session.State)
		}
	}
	f.renderMore(row.Part, "", line)
}

func (f TextFormat) renderItem(item *extensionprotocol.PanelItem, line func(string)) {
	line(item.Text)
	if item.Headline == "" {
		line(strings.TrimSpace(item.Author + " " + renderSpans(item.Spans)))
	} else {
		line(itemHeadline(item))
		if body := renderSpans(item.Spans); body != item.Headline {
			line(body)
		}
	}
	for _, media := range item.Media {
		line(media.Caption)
	}
	f.renderMore(item.Part, "", line)
}

// itemHeadline prints the closed line of a message: "#41 author → reader: headline".
func itemHeadline(item *extensionprotocol.PanelItem) string {
	var text strings.Builder
	if item.Number != nil {
		text.WriteString("#" + strconv.FormatInt(*item.Number, 10) + " ")
	}
	text.WriteString(item.Author)
	if len(item.To) != 0 {
		text.WriteString(" → " + strings.Join(item.To, ", "))
	}
	text.WriteString(": " + item.Headline)
	return text.String()
}

// renderEdgeParts prints the two ends and the command of each part. Both directions of a pair can have one part.
func (f TextFormat) renderEdgeParts(block *extensionprotocol.PanelBlock, line func(string)) {
	titles := make(map[string]string, len(block.Nodes))
	for _, node := range block.Nodes {
		titles[node.ID] = node.Title
	}
	printed := make(map[string]bool)
	for i := range block.Edges {
		edge := &block.Edges[i]
		if edge.Part == "" || printed[edge.Part] {
			continue
		}
		printed[edge.Part] = true
		line(cmp.Or(titles[edge.From], edge.From) + " – " + cmp.Or(titles[edge.To], edge.To))
		f.renderMore(edge.Part, "", line)
	}
}

func (f TextFormat) renderPart(part *extensionprotocol.PanelPart, line func(string)) {
	if part == nil {
		return
	}
	line(part.Text)
	for _, media := range part.Media {
		line(media.Caption)
	}
	if part.Error != nil {
		line(part.Error.Message)
	}
	if part.Next != "" && !blockContinues(part) {
		f.renderMore(part.Ref, part.Next, line)
	}
}

// blockContinues is true when a block of the part already prints the continuation of the part.
func blockContinues(part *extensionprotocol.PanelPart) bool {
	walker := panelWalker{skipVisualizationFallbacks: true, visit: func(block *extensionprotocol.PanelBlock) bool {
		return block.Part != part.Ref || block.Next != part.Next
	}}
	return !walker.blocks(part.Blocks)
}

// renderMore prints the arguments that read the rest of a cut text.
func (f TextFormat) renderMore(part, cursor string, line func(string)) {
	if part == "" {
		return
	}
	more := f.label("More: ") + "--part " + shellQuote(part)
	if cursor != "" {
		more += " --cursor " + shellQuote(cursor)
	}
	line(more)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
