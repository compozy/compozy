package sessionpanel

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type PanelReadQuery struct {
	Tab   string `json:"tab"`
	After int64  `json:"after"`
	Limit int    `json:"limit"`
}

type PanelReadResponse struct {
	Panel    string                   `json:"panel"`
	Revision string                   `json:"revision"`
	Tree     *extensionprotocol.Panel `json:"tree"`
	Text     string                   `json:"text"`
	More     bool                     `json:"more"`
}

type panelSourceInput struct {
	SessionID string `json:"session_id"`
	PanelReadQuery
}

func (s *Service) Read(ctx context.Context, scope Scope, id string, query PanelReadQuery) (PanelReadResponse, error) {
	key := panelKey{scope, id}
	_, item, err := s.resolve(ctx, key)
	if err != nil {
		return PanelReadResponse{}, err
	}
	if query.Limit == 0 {
		query.Limit = 50
	}
	if query.After < 0 || query.Limit < 1 || query.Limit > 200 {
		return PanelReadResponse{}, invalidInput("after must be non-negative and limit must be between 1 and 200")
	}
	source, err := s.readSource(ctx, scope, item, query)
	if err != nil {
		return PanelReadResponse{}, err
	}
	bindings, err := item.validateTree(source.Tree)
	if err != nil {
		return PanelReadResponse{}, invalidTreeError(err)
	}
	wire, err := json.Marshal(source.Tree)
	if err != nil {
		return PanelReadResponse{}, err
	}
	revision := fmt.Sprintf("r_%x", sha256.Sum256(wire))
	s.fillRows(ctx, scope, source.Tree)
	s.fillAttention(ctx, scope, source.Tree)
	response := PanelReadResponse{Panel: id, Revision: revision, Tree: source.Tree, More: source.More}
	response.Text = renderText(source.Tree)
	wire, err = json.Marshal(response)
	if err != nil {
		return PanelReadResponse{}, err
	}
	if len(wire) > cmdpalette.MaxViewWireBytes {
		return PanelReadResponse{}, invalidInput("panel read exceeds 256 KiB")
	}
	return response, s.remember(key, revision, bindings)
}

// MeasureReadResponse measures the response envelope before optional host hydration.
func MeasureReadResponse(panel string, treeJSON json.RawMessage, more bool) (int, error) {
	var tree extensionprotocol.Panel
	if err := json.Unmarshal(treeJSON, &tree); err != nil {
		return 0, fmt.Errorf("decode panel tree: %w", err)
	}
	response := PanelReadResponse{
		Panel: panel, Revision: "r_" + strings.Repeat("0", sha256.Size*2), Tree: &tree,
		Text: renderText(&tree), More: more,
	}
	wire, err := json.Marshal(response)
	if err != nil {
		return 0, fmt.Errorf("encode panel read response: %w", err)
	}
	return len(wire), nil
}

func (s *Service) readSource(
	ctx context.Context, scope Scope, item Contribution, query PanelReadQuery,
) (extensionprotocol.PanelSourceResult, error) {
	if !item.Healthy {
		return extensionprotocol.PanelSourceResult{}, unavailable(item.Extension)
	}
	input, err := json.Marshal(panelSourceInput{SessionID: scope.Session, PanelReadQuery: query})
	if err != nil {
		return extensionprotocol.PanelSourceResult{}, err
	}
	result, err := s.call(ctx, scope, item.Manifest.Source.Tool, input, false)
	if err != nil {
		if errors.Is(err, toolspkg.ErrToolUnavailable) || errors.Is(err, toolspkg.ErrToolNotFound) {
			return extensionprotocol.PanelSourceResult{}, unavailable(item.Extension)
		}
		return extensionprotocol.PanelSourceResult{}, err
	}
	wire := result.Structured
	if len(wire) == 0 && len(result.Content) == 1 {
		wire = result.Content[0].Data
	}
	if result.Truncated || len(wire) > cmdpalette.MaxViewWireBytes {
		return extensionprotocol.PanelSourceResult{}, invalidInput("panel source result exceeds 256 KiB")
	}
	var source extensionprotocol.PanelSourceResult
	if err := json.Unmarshal(wire, &source); err != nil {
		return extensionprotocol.PanelSourceResult{}, invalidInput(fmt.Sprintf("panel source result: %v", err))
	}
	return source, nil
}

func (s *Service) call(
	ctx context.Context, scope Scope, tool string, input json.RawMessage, human bool,
) (toolspkg.ToolResult, error) {
	callID := "session-panel:" + uuid.NewV4().String()
	actor := "daemon"
	if human {
		actor = "human"
	}
	return s.tools.Call(ctx, toolspkg.Scope{
		ProfileID: string(scope.Profile.ID), WorkspaceID: scope.Workspace,
		SessionID: scope.Session, Operator: true, ActorKind: actor,
	}, toolspkg.CallRequest{
		ToolID: toolspkg.ToolID(tool), ToolCallID: callID, SessionID: scope.Session,
		WorkspaceID: scope.Workspace, CorrelationID: callID, Input: input,
	})
}

func (s *Service) fillRows(ctx context.Context, scope Scope, tree *extensionprotocol.Panel) {
	sessions := make(map[string]extensionprotocol.PanelRowSession)
	walkPanel(tree, func(block *extensionprotocol.PanelBlock) bool {
		for _, group := range block.Groups {
			walkRows(group.Rows, func(row *extensionprotocol.PanelRow) {
				if row.SessionID == "" {
					return
				}
				value, cached := sessions[row.SessionID]
				if !cached {
					info, err := s.status(ctx, row.SessionID)
					if err == nil && inScope(scope, info) {
						value = extensionprotocol.PanelRowSession{
							Available: true, State: string(info.State), Model: info.Model, Provider: info.Provider,
							WorktreeID: info.WorktreeID, LastActivity: info.UpdatedAt.Format(time.RFC3339Nano),
						}
					}
					sessions[row.SessionID] = value
				}
				row.Session = new(value)
			})
		}
		return true
	})
}

// TextFormat localizes host labels and numbers without rewriting extension content.
// Its zero value produces the English text used by the read protocol.
type TextFormat struct {
	Label        func(string) string
	Number       func(string) string
	SessionState func(string) string
	Quantity     func(int64, string, string) string
}

func (f TextFormat) label(source string) string {
	if f.Label != nil {
		return f.Label(source)
	}
	return source
}

func (f TextFormat) number(value any) string {
	text := fmt.Sprint(value)
	if f.Number != nil {
		return f.Number(text)
	}
	return text
}

func renderText(tree *extensionprotocol.Panel) string {
	return TextFormat{}.Render(tree)
}

// Render walks the same blocks as the daemon, without touching the wire tree.
func (f TextFormat) Render(tree *extensionprotocol.Panel) string {
	var text strings.Builder
	line := func(value string) {
		if value != "" {
			text.WriteString(value + "\n")
		}
	}
	walker := panelWalker{skipVisualizationFallbacks: true, visit: func(block *extensionprotocol.PanelBlock) bool {
		line(block.Title)
		line(block.Subtitle)
		if block.State != nil {
			line(block.State.Word)
		}
		line(block.Text)
		f.renderBlockLabels(block, line)
		f.renderAttention(block.Attention, line)

		for _, group := range block.Groups {
			line(group.Title)
			walkRows(group.Rows, func(row *extensionprotocol.PanelRow) {
				line(row.Title)
				line(row.Subtitle)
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
			})
		}
		if block.Type != checksBlockType {
			for _, item := range block.Items {
				line(item.Text)
				line(strings.TrimSpace(item.Author + " " + renderSpans(item.Spans)))
				for _, media := range item.Media {
					line(media.Caption)
				}
			}
		}
		f.renderUnavailableAttention(block.Attention, line)
		return true
	}}
	walker.walk(tree)
	return strings.TrimSpace(text.String())
}

func (f TextFormat) renderBlockLabels(block *extensionprotocol.PanelBlock, line func(string)) {
	line(block.Hint)
	line(block.Label)
	if f.renderVisualization(block, line) {
		return
	}
	line(renderSpans(block.Spans))
	for _, metric := range block.Metrics {
		var value string
		if err := json.Unmarshal(metric.Value, &value); err != nil {
			value = string(metric.Value)
			if len(value) > 0 && (value[0] == '-' || value[0] >= '0' && value[0] <= '9') {
				value = f.number(value)
			}
		}
		line(metric.Label + ": " + value)
	}
	for _, segment := range block.Segments {
		line(segment.Label + ": " + f.number(segment.Value))
	}
	for _, field := range block.Fields {
		line(field.Label)
	}
	for _, node := range block.Nodes {
		line(node.Title)
	}
	for _, lane := range block.Lanes {
		line(lane.Title)
	}
	for _, series := range block.Series {
		line(series.Title)
		for _, media := range series.Items {
			line(media.Caption)
		}
	}
	for _, media := range []*extensionprotocol.PanelMedia{block.Before, block.After} {
		if media != nil {
			line(media.Caption)
		}
	}
}

func renderSpans(spans []extensionprotocol.PanelSpan) string {
	var text strings.Builder
	for _, span := range spans {
		if span.Type == "cite" {
			text.WriteString(cmp.Or(span.Text, "#"+span.Ref))
			continue
		}
		text.WriteString(span.Text)
		switch span.Type {
		case "mention":
			text.WriteString("@" + span.Name)
		case "session":
			text.WriteString(span.ID)
		}
	}
	return text.String()
}

func invalidTreeError(err error) error {
	if failure, ok := errors.AsType[*PanelError](err); ok {
		return failure
	}
	return panelError(http.StatusBadRequest, "invalid_input", err.Error())
}
