package contract

import (
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/transcriptblock"
)

var sdkHostControlTypes = []NamedType{
	{Name: "HeartbeatSourceRequest", Value: source.Request{}},
	{Name: "HeartbeatSourceItem", Value: source.Item{}},
	{Name: "HeartbeatSourceResult", Value: source.Result{}},
	{Name: "HeartbeatSourceLimits", Value: source.Limits{}},
	{Name: "HeartbeatSourceWorkspaceRef", Value: source.WorkspaceRef{}},
	{Name: "SessionChangedNotification", Value: SessionChangedNotification{}},
	{Name: "LoopExecutionRecord", Value: execution.Record{}},
	{Name: "LoopExecutionKind", Value: execution.Kind("")},
	{Name: "LoopExecutionStatus", Value: execution.Status("")},
	{Name: "LoopExecutionPage", Value: execution.Page{}},
	{Name: "HostAPIMethod", Value: HostAPIMethod("")},
	{Name: "HookEvent", Value: hooks.HookEvent("")},
	{Name: "DescribePayload", Value: DescribePayload{}},
	{Name: "AutomationTemplateDeclaration", Value: AutomationTemplateDeclaration{}},
	{Name: "DescribeResources", Value: DescribeResources{}},
	{Name: "DescribeSubprocess", Value: DescribeSubprocess{}},
	{Name: "DescribeSDKInfo", Value: DescribeSDKInfo{}},
	{Name: "ExtensionCommandSpec", Value: ExtensionCommandSpec{}},
	{Name: "ExtensionCommandGroupSpec", Value: ExtensionCommandGroupSpec{}},
	{Name: "CommandFlagType", Value: CommandFlagType("")},
	{Name: "CommandFlag", Value: CommandFlag{}},
	{Name: "IssueSeverity", Value: IssueSeverity("")},
	{Name: "ValidationIssue", Value: ValidationIssue{}},
	{Name: "ConsentArea", Value: ConsentArea{}},
	{Name: "ExtensionManifestSummary", Value: ExtensionManifestSummary{}},
	{Name: "ExtensionValidatePayload", Value: ExtensionValidatePayload{}},
	{Name: "CmdPaletteConfig", Value: CmdPaletteConfig{}},
	{Name: "ComponentRenderRequest", Value: ComponentRenderRequest{}},
	{Name: "ComponentRenderResponse", Value: ComponentRenderResponse{}},
	{Name: "TranscriptBlock", Value: transcriptblock.Block{}},
	{Name: "TranscriptNode", Value: transcriptblock.Node{}},
	{Name: "TranscriptNodeType", Value: transcriptblock.NodeType("")},
	{Name: "TranscriptOrigin", Value: transcriptblock.Origin("")},
	{Name: "TranscriptAction", Value: transcriptblock.Action{}},
	{Name: "TranscriptActionKind", Value: transcriptblock.ActionKind("")},
}

// SDKRootTypes returns a defensive copy of every canonical generated SDK contract root.
func SDKRootTypes() []NamedType {
	types := make(
		[]NamedType,
		0,
		len(sdkRootTypes)+len(sdkHostControlTypes),
	)
	types = append(types, sdkRootTypes...)
	return append(types, sdkHostControlTypes...)
}
