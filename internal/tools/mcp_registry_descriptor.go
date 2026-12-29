package tools

import (
	"cmp"
	"slices"
	"strings"
)

func mcpRegistryDescriptor(source SourceRef, desc MCPToolDescriptor) (Descriptor, error) {
	rawServer := firstNonEmpty(desc.Source.RawServerName, source.RawServerName, source.Owner)
	rawTool := cmp.Or(desc.Source.RawToolName, desc.RawName)
	id, err := Canonicalize(rawServer, rawTool)
	if err != nil {
		return Descriptor{}, err
	}
	if desc.ID != "" && desc.ID != id {
		return Descriptor{}, NewValidationError(
			"id",
			ReasonConflictedID,
			"mcp descriptor id does not match canonical raw server/tool names",
		)
	}
	owner, err := MCPToolOwner(id)
	if err != nil {
		return Descriptor{}, err
	}
	mcpSource := desc.Source
	mcpSource.Kind = SourceMCP
	mcpSource.Owner = owner
	mcpSource.RawServerName = rawServer
	mcpSource.RawToolName = rawTool
	if mcpSource.ResourceID == "" {
		mcpSource.ResourceID = source.ResourceID
	}
	if mcpSource.ResourceVersion == "" {
		mcpSource.ResourceVersion = source.ResourceVersion
	}
	if mcpSource.WorkspaceID == "" {
		mcpSource.WorkspaceID = source.WorkspaceID
	}
	if mcpSource.ProfileID == "" {
		mcpSource.ProfileID = source.ProfileID
	}
	if mcpSource.Scope == "" {
		mcpSource.Scope = source.Scope
	}

	// destructiveHint wins over readOnlyHint: the tool is a write and must index as one.
	readOnly := desc.ReadOnly && !desc.Destructive && !desc.Payment
	risk := RiskOpenWorld
	openWorld := true
	if readOnly {
		risk = RiskRead
		openWorld = false
	}
	displayTitle := strings.TrimSpace(desc.Title)
	if displayTitle == "" {
		displayTitle = rawTool
	}
	descriptor := Descriptor{
		ID:      id,
		Backend: BackendRef{Kind: BackendMCP, MCPServer: owner, MCPTool: rawTool},
		ToolPresentation: NewToolPresentation(
			displayTitle,
			strings.TrimSpace(desc.FriendlyVerb),
			strings.TrimSpace(desc.Preview),
		),
		Description:                 strings.TrimSpace(desc.Description),
		InputSchema:                 desc.InputSchema,
		OutputSchema:                desc.OutputSchema,
		Source:                      mcpSource,
		Visibility:                  VisibilityModel,
		Risk:                        risk,
		ReadOnly:                    readOnly,
		Destructive:                 desc.Destructive,
		Payment:                     desc.Payment,
		Editable:                    slices.Clone(desc.Editable),
		IdempotencyKey:              desc.IdempotencyKey,
		ToolExecutionMetadata:       NewToolExecutionMetadata(desc.IdempotentHint, "", 0),
		OpenWorld:                   openWorld,
		ConcurrencySafe:             readOnly,
		mcpReadOnlyOverride:         desc.ReadOnlyOverride,
		mcpReadOnlyOperatorOverride: desc.ReadOnlyOverrideOrigin == MCPReadOnlyOverrideOperatorConfig,
	}
	return DescriptorWithSchemaDigests(descriptor)
}
