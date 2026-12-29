package tools

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/contentscan"
)

type contentObserver interface {
	ObserveToolContent(context.Context, string, contentscan.Result)
}

func (r *RuntimeRegistry) observeToolContent(ctx context.Context, scope Scope, d Descriptor, result *ToolResult) error {
	observer, ok := r.approvalBridge.(contentObserver)
	if !ok || scope.Operator || scope.SessionID == "" {
		return nil
	}
	id := d.ID.String()
	if d.Source.Kind != SourceMCP && d.Source.Kind != SourceExtension && result.Trust != ResultTrustUntrustedModel &&
		!strings.HasPrefix(
			id,
			"compozy__browser_",
		) && !strings.HasPrefix(id, "compozy__terminal_") && !strings.HasPrefix(id, "compozy__web_") {
		return nil
	}
	var scan contentscan.Result
	result.Preview = scan.Text(result.Preview)
	result.Structured = scan.JSON(result.Structured)
	for i := range result.Content {
		block := &result.Content[i]
		block.Text = scan.Text(block.Text)
		block.Data = scan.JSON(block.Data)
	}
	observer.ObserveToolContent(ctx, scope.SessionID, scan)
	if scan.FillerRemoved {
		return refreshResultEnvelopeBytes(result)
	}
	return nil
}
