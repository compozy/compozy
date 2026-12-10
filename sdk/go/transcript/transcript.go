// Package transcript builds static TranscriptBlock v1 responses.
package transcript

import (
	"encoding/json"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const Version = "v1"

type Block = contracts.TranscriptBlock
type Node = contracts.TranscriptNode
type NodeType = contracts.TranscriptNodeType
type Action = contracts.TranscriptAction

type Tone string

const (
	ToneNeutral Tone = "neutral"
	ToneInfo    Tone = "info"
	ToneSuccess Tone = "success"
	ToneWarning Tone = "warning"
	ToneDanger  Tone = "danger"
)

type BadgeProps struct {
	Label string `json:"label"`
	Tone  Tone   `json:"tone"`
}

type CardProps struct {
	Title    string      `json:"title,omitempty"`
	Subtitle string      `json:"subtitle,omitempty"`
	Icon     string      `json:"icon,omitempty"`
	Badge    *BadgeProps `json:"badge,omitempty"`
}

type MetadataItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Image string `json:"image,omitempty"`
	Icon  string `json:"icon,omitempty"`
}

func NewBlock(root Node) Block {
	return Block{Block: Version, Root: root}
}

func NewNode(kind NodeType, props json.RawMessage, children ...Node) Node {
	return Node{Type: kind, Props: props, Children: children}
}

func Card(props CardProps, children ...Node) Node {
	return buildNode(contracts.TranscriptNodeTypeCard, props, children...)
}

func Text(content string) Node {
	return buildNode(contracts.TranscriptNodeTypeText, map[string]string{"content": content})
}

func Markdown(content string) Node {
	return buildNode(contracts.TranscriptNodeTypeMarkdown, map[string]string{"content": content})
}

func Badge(label string, tone Tone) Node {
	return buildNode(contracts.TranscriptNodeTypeBadge, BadgeProps{Label: label, Tone: tone})
}

func Item(label, value string) MetadataItem {
	return MetadataItem{Label: label, Value: value}
}

func Metadata(items ...MetadataItem) Node {
	return buildNode(contracts.TranscriptNodeTypeMetadata, struct {
		Items []MetadataItem `json:"items"`
	}{Items: append([]MetadataItem{}, items...)})
}

func Actions(items ...Action) Node {
	return buildNode(contracts.TranscriptNodeTypeActions, struct {
		Items []Action `json:"items"`
	}{Items: append([]Action{}, items...)})
}

func Link(id, title, url string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindUrl, URL: url}
}

func Copy(id, title, content string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindCopy, Content: content}
}

func PromptSession(id, title, content string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindPromptSession, Content: content}
}

func Navigate(id, title, app string) Action {
	return Action{ID: id, Title: title, Kind: contracts.TranscriptActionKindNavigate, App: app}
}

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
