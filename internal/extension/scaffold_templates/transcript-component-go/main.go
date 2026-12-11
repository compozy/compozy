package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	compozy "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/transcript"
)

type issueProps struct {
	ID string `json:"id"`
}

var issueSchema = json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)

func run(ctx context.Context) error {
	ext := compozy.NewExtension(compozy.ExtensionDefinition{
		Name:        "__EXTENSION_NAME__",
		Version:     "0.1.0",
		Description: "Show issues in the transcript",
		Subprocess:  compozy.DescribeSubprocess{Command: "./bin"},
		Resources: compozy.DescribeResources{Transcript: &compozy.TranscriptConfig{
			Components: []compozy.TranscriptComponent{{
				ID: "issue_card", Name: "IssueCard", Title: "Issue", PropsSchema: issueSchema, Args: []string{"id"},
			}},
		}},
	})
	err := compozy.Tool(ext, "get_issue", compozy.ToolOptions{
		Description: "Read an issue by ID", ReadOnly: true, InputSchema: issueSchema, ResultComponent: "issue_card",
	}, func(_ context.Context, req compozy.ToolRequest[issueProps]) (compozy.ToolResult, error) {
		result := compozy.TextResult(req.Input.ID)
		structured, err := json.Marshal(req.Input)
		result.Structured = structured
		return result, err
	})
	if err != nil {
		return err
	}
	if err := ext.Component(
		"issue_card",
		func(_ context.Context, req compozy.ComponentRenderRequest) (transcript.Block, error) {
			var props issueProps
			if err := json.Unmarshal(req.Props, &props); err != nil {
				return transcript.Block{}, err
			}
			return transcript.NewBlock(transcript.Card(transcript.CardProps{Title: props.ID},
				transcript.Badge("Open", transcript.ToneInfo),
			)), nil
		},
	); err != nil {
		return err
	}
	return ext.Run(ctx)
}

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
