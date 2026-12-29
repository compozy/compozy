package speccycle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type provider struct{}

func newProvider(p *provider, options ...sdk.Option) (*sdk.Extension, error) {
	ext := sdk.NewExtension(sdk.ExtensionDefinition{
		Name: Name, Version: "0.8.0", MinCompozyVersion: "0.3.0-beta.1",
		Description: "Spec authoring and agent-led delivery in isolated worktrees.",
		Resources: sdk.DescribeResources{
			Skills: []sdk.DescribeResourcePath{{Path: "skills"}},
			Agents: []sdk.DescribeResourcePath{{Path: "agents"}},
		},
		Subprocess: sdk.DescribeSubprocess{
			Command: "{{compozy_executable}}", Args: []string{"__internal", "extension-provider", Name},
		},
	}, options...)
	if err := sdk.Tool(ext, "render_overview", sdk.ToolOptions{
		ID:          "ext__spec_cycle__render_overview",
		Description: "Validate the spec summary and write its approval page. Return the path, stale sources, and warnings.",
		Risk:        sdk.RiskMutating,
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"spec_dir":{"type":"string","minLength":1},"summary_reviewed":{"type":"boolean"}},"required":["spec_dir"],"additionalProperties":false}`,
		),
	}, p.renderOverviewTool); err != nil {
		return nil, fmt.Errorf("register overview tool: %w", err)
	}
	return ext, nil
}

func Describe() (contracts.DescribePayload, error) {
	ext, err := newProvider(&provider{})
	if err != nil {
		return contracts.DescribePayload{}, fmt.Errorf("describe Spec Cycle provider: %w", err)
	}
	result, err := ext.Describe()
	if err != nil {
		return contracts.DescribePayload{}, fmt.Errorf("describe extension: %w", err)
	}
	return result, nil
}

func RunProvider(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) error {
	p := &provider{}
	ext, err := newProvider(p, sdk.WithStdio(stdin, stdout), sdk.WithStderr(stderr))
	if err != nil {
		return fmt.Errorf("initialize Spec Cycle provider: %w", err)
	}
	if err := ext.Run(ctx); err != nil {
		return fmt.Errorf("run Spec Cycle provider: %w", err)
	}
	return nil
}
