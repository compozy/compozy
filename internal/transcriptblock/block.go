package transcriptblock

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	Version      = "v1"
	MaxPropsSize = 64 << 10
	MaxBlockSize = 256 << 10
	maxNodes     = 500
	maxDepth     = 8
	InvalidCode  = "component_block_invalid"
)

type Block struct {
	Block  string `json:"block"`
	Root   Node   `json:"root"`
	Footer string `json:"footer,omitempty"`
}

type NodeType string

const (
	NodeCard      NodeType = "card"
	NodeStack     NodeType = "stack"
	NodeText      NodeType = "text"
	NodeMarkdown  NodeType = "markdown"
	NodeBadge     NodeType = "badge"
	NodeMetadata  NodeType = "metadata"
	NodeTable     NodeType = "table"
	NodeStat      NodeType = "stat"
	NodeProgress  NodeType = "progress"
	NodeImage     NodeType = "image"
	NodeActions   NodeType = "actions"
	NodeChart     NodeType = "chart"
	NodeBreakdown NodeType = "breakdown"
	NodeList      NodeType = "list"
	NodeTimeline  NodeType = "timeline"
	NodeGallery   NodeType = "gallery"
	NodeDraft     NodeType = "draft"
	NodeSources   NodeType = "sources"
	NodeChoice    NodeType = "choice"
)

type Node struct {
	Type     NodeType        `json:"type"`
	ID       string          `json:"id,omitempty"`
	Props    json.RawMessage `json:"props"`
	Children []Node          `json:"children,omitempty"`
}

type ActionKind string

const (
	ActionTool          ActionKind = "tool"
	ActionURL           ActionKind = "url"
	ActionCopy          ActionKind = "copy"
	ActionNavigate      ActionKind = "navigate"
	ActionPromptSession ActionKind = "prompt_session"
	ActionHandler       ActionKind = "handler"
)

type Action struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Icon        string          `json:"icon,omitempty"`
	Primary     bool            `json:"primary,omitzero"`
	Destructive bool            `json:"destructive,omitzero"`
	Kind        ActionKind      `json:"kind"`
	Tool        string          `json:"tool,omitempty"`
	Input       json.RawMessage `json:"input,omitempty"`
	URL         string          `json:"url,omitempty"`
	Content     string          `json:"content,omitempty"`
	App         string          `json:"app,omitempty"`
	Handler     string          `json:"handler,omitempty"`
}

type Origin string

const (
	OriginTool    Origin = "tool"
	OriginAgent   Origin = "agent"
	OriginPreview Origin = "preview"
)

type Options struct {
	AllowHandlers bool
}

type ValidationError struct {
	Code    string
	Pointer string
	Message string
}

var _ error = (*ValidationError)(nil)

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s: %s", e.Code, e.Pointer, e.Message)
}

func invalid(pointer, message string) error {
	return &ValidationError{Code: InvalidCode, Pointer: pointer, Message: message}
}

func NodeCount(root Node) int {
	count := 1
	for _, child := range root.Children {
		count += NodeCount(child)
	}
	return count
}

func NodeTypeValues() []string {
	return []string{
		string(NodeCard), string(NodeStack), string(NodeText), string(NodeMarkdown),
		string(NodeBadge), string(NodeMetadata), string(NodeTable), string(NodeStat),
		string(NodeProgress), string(NodeImage), string(NodeActions), string(NodeChart),
		string(NodeBreakdown), string(NodeList), string(NodeTimeline), string(NodeGallery),
		string(NodeDraft), string(NodeSources), string(NodeChoice),
	}
}

// Actions indexes the actions in a validated block by ID.
func Actions(block Block) map[string]Action {
	actions := make(map[string]Action)
	var visit func(Node)
	visit = func(node Node) {
		if node.Type == NodeActions {
			var props struct {
				Items []Action `json:"items"`
			}
			if err := json.Unmarshal(node.Props, &props); err == nil {
				for _, action := range props.Items {
					actions[action.ID] = action
				}
			}
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(block.Root)
	return actions
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

func fieldPath(path, field string) string {
	return path + "/" + pointerEscaper.Replace(field)
}

func ActionKindValues() []string {
	return []string{
		string(ActionTool),
		string(ActionURL),
		string(ActionCopy),
		string(ActionNavigate),
		string(ActionPromptSession),
		string(ActionHandler),
	}
}
func OriginValues() []string {
	return []string{string(OriginTool), string(OriginAgent), string(OriginPreview)}
}
