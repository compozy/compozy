// Package transcript builds static TranscriptBlock v1 responses.
package transcript

import (
	"encoding/json"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// Version identifies the transcript block schema.
const Version = "v1"

// Block contains a schema version and the root node.
type Block = contracts.TranscriptBlock

// Node holds one component, its properties and its children.
type Node = contracts.TranscriptNode

// NodeType identifies the renderer for a node.
type NodeType = contracts.TranscriptNodeType

// Action describes an interaction that the host can perform.
type Action = contracts.TranscriptAction

// Tone sets the semantic color of a badge.
type Tone string

const (
	// ToneNeutral marks a neutral label.
	ToneNeutral Tone = "neutral"
	// ToneInfo marks information.
	ToneInfo Tone = "info"
	// ToneSuccess marks success.
	ToneSuccess Tone = "success"
	// ToneWarning marks a warning.
	ToneWarning Tone = "warning"
	// ToneDanger marks danger or failure.
	ToneDanger Tone = "danger"
)

// BadgeProps sets the label and tone of a card badge.
type BadgeProps struct {
	Label string `json:"label"`
	Tone  Tone   `json:"tone"`
}

// CardProps sets the header and optional badge of a card.
type CardProps struct {
	Title    string      `json:"title,omitempty"`
	Subtitle string      `json:"subtitle,omitempty"`
	Icon     string      `json:"icon,omitempty"`
	Badge    *BadgeProps `json:"badge,omitempty"`
}

// MetadataItem pairs a label with a value and an optional image or icon.
type MetadataItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Image string `json:"image,omitempty"`
	Icon  string `json:"icon,omitempty"`
}

// NewBlock wraps a root node in a versioned transcript block.
func NewBlock(root Node) Block {
	return Block{Block: Version, Root: root}
}

// NewNode creates a node with encoded properties and optional children.
func NewNode(kind NodeType, props json.RawMessage, children ...Node) Node {
	return Node{Type: kind, Props: props, Children: children}
}

// Card groups nodes below a card header.
func Card(props CardProps, children ...Node) Node {
	return buildNode(contracts.TranscriptNodeTypeCard, props, children...)
}

// Text displays plain text.
func Text(content string) Node {
	return buildNode(contracts.TranscriptNodeTypeText, map[string]string{"content": content})
}

// Markdown displays Markdown content.
func Markdown(content string) Node {
	return buildNode(contracts.TranscriptNodeTypeMarkdown, map[string]string{"content": content})
}

// Badge displays a short label in the specified tone.
func Badge(label string, tone Tone) Node {
	return buildNode(contracts.TranscriptNodeTypeBadge, BadgeProps{Label: label, Tone: tone})
}

// Item creates one metadata entry.
func Item(label, value string) MetadataItem {
	return MetadataItem{Label: label, Value: value}
}

// Metadata displays a collection of labeled values.
func Metadata(items ...MetadataItem) Node {
	return buildNode(contracts.TranscriptNodeTypeMetadata, struct {
		Items []MetadataItem `json:"items"`
	}{Items: append([]MetadataItem{}, items...)})
}

// Actions groups actions in one node.
func Actions(items ...Action) Node {
	return buildNode(contracts.TranscriptNodeTypeActions, struct {
		Items []Action `json:"items"`
	}{Items: append([]Action{}, items...)})
}

// Link creates an action that opens a URL.
func Link(id, title, url string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindUrl, URL: url}
}

// Copy creates an action that copies text to the clipboard.
func Copy(id, title, content string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindCopy, Content: content}
}

// PromptSession creates an action that prompts the current session.
func PromptSession(id, title, content string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindPromptSession, Content: content}
}

// Navigate creates an action that opens an app.
func Navigate(id, title, app string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindNavigate, App: app}
}

// ToolAction creates an action that calls a tool with JSON input.
func ToolAction(id, title, tool string, input json.RawMessage) Action {
	if len(input) == 0 {
		input = json.RawMessage("{}")
	}
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindTool, Tool: tool, Input: input}
}

func buildNode(kind NodeType, props any, children ...Node) Node {
	data, err := json.Marshal(props)
	if err != nil {
		// Missing props make serialization failures fail closed at block validation.
		data = nil
	}
	return NewNode(kind, data, children...)
}
