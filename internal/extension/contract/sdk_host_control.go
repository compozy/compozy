package contract

import (
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
)

var sdkHostControlTypes = []NamedType{
	{Name: "SessionChangedNotification", Value: SessionChangedNotification{}},
	{Name: "LoopExecutionRecord", Value: execution.Record{}},
	{Name: "LoopExecutionKind", Value: execution.Kind("")},
	{Name: "LoopExecutionStatus", Value: execution.Status("")},
	{Name: "LoopExecutionPage", Value: execution.Page{}},
	{Name: "HostAPIMethod", Value: HostAPIMethod("")},
	{Name: "HookEvent", Value: hooks.HookEvent("")},
	{Name: "DescribePayload", Value: DescribePayload{}},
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
