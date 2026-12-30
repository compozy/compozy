package mcp

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/toolmeta"
	toolspkg "github.com/compozy/compozy/internal/tools"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpFriendlyVerbMetadataKey = "compozy/friendly_verb"
	mcpPreviewMetadataKey      = "compozy/preview"
)

func (e *CallExecutor) descriptorFromTool(
	source toolspkg.SourceRef,
	server compozyconfig.MCPServer,
	tool mcpsdk.Tool,
	snapshot *redact.SecretSnapshot,
) (toolspkg.MCPToolDescriptor, error) {
	redacted, _, _, err := e.descriptorFromToolTracked(source, server, tool, snapshot)
	return redacted, err
}

func (e *CallExecutor) descriptorFromToolTracked(
	source toolspkg.SourceRef,
	server compozyconfig.MCPServer,
	tool mcpsdk.Tool,
	snapshot *redact.SecretSnapshot,
) (toolspkg.MCPToolDescriptor, toolspkg.MCPToolDescriptor, bool, error) {
	id, err := toolspkg.Canonicalize(server.EffectiveRuntimeName(), tool.Name)
	if err != nil {
		return toolspkg.MCPToolDescriptor{}, toolspkg.MCPToolDescriptor{}, false, err
	}
	owner, err := toolspkg.MCPToolOwner(id)
	if err != nil {
		return toolspkg.MCPToolDescriptor{}, toolspkg.MCPToolDescriptor{}, false, err
	}
	inputSchema, err := inputSchemaBytes(tool)
	if err != nil {
		return toolspkg.MCPToolDescriptor{}, toolspkg.MCPToolDescriptor{}, false, err
	}
	outputSchema, err := outputSchemaBytes(tool)
	if err != nil {
		return toolspkg.MCPToolDescriptor{}, toolspkg.MCPToolDescriptor{}, false, err
	}
	mcpSource := toolspkg.SourceRef{
		Kind:            toolspkg.SourceMCP,
		Owner:           owner,
		RawServerName:   server.EffectiveRuntimeName(),
		RawToolName:     tool.Name,
		ResourceID:      source.ResourceID,
		ResourceVersion: source.ResourceVersion,
		WorkspaceID:     source.WorkspaceID,
		ProfileID:       toolspkg.MCPDeclarationSource(source).ProfileID,
		Scope:           source.Scope,
	}
	payment := paymentDeclaration(tool.Meta, slog.Default())
	readOnlyOverride := false
	var overrideOrigin toolspkg.MCPReadOnlyOverrideOrigin
	readOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
	destructive := tool.Annotations != nil && tool.Annotations.DestructiveHint != nil &&
		*tool.Annotations.DestructiveHint
	if !payment && len(server.ReadOnlyTools) > 0 {
		if strings.HasPrefix(server.Owner, "extension:") || server.CatalogEntry != "" {
			slog.Warn("mcp_read_only_override_untrusted", "server", server.Name)
		} else if slices.Contains(server.ReadOnlyTools, tool.Name) {
			if destructive {
				slog.Warn("mcp_read_only_override_destructive", "server", server.Name, "tool", tool.Name)
			} else {
				readOnlyOverride = true
				overrideOrigin = toolspkg.MCPReadOnlyOverrideAgentDefinition
			}
		}
	}
	friendlyVerb, preview, err := mcpToolPresentationMetadata(tool)
	if err != nil {
		return toolspkg.MCPToolDescriptor{}, toolspkg.MCPToolDescriptor{}, false, err
	}
	descriptor := toolspkg.MCPToolDescriptor{
		ID:                     id,
		RawName:                tool.Name,
		Title:                  mcpToolTitle(tool),
		FriendlyVerb:           friendlyVerb,
		Preview:                preview,
		Description:            strings.TrimSpace(tool.Description),
		InputSchema:            inputSchema,
		OutputSchema:           outputSchema,
		Source:                 mcpSource,
		ReadOnly:               readOnly && !payment,
		Payment:                payment,
		ReadOnlyOverride:       readOnlyOverride,
		ReadOnlyOverrideOrigin: overrideOrigin,
		Destructive:            destructive,
	}
	descriptor.IdempotentHint = tool.Annotations != nil && tool.Annotations.IdempotentHint
	applyApprovalMetadata(&descriptor, tool.Meta)
	redacted, err := toolspkg.RedactMCPToolDescriptor(descriptor, snapshot)
	if err != nil {
		return toolspkg.MCPToolDescriptor{}, toolspkg.MCPToolDescriptor{}, false, err
	}
	changed := mcpToolDescriptorChanged(&descriptor, &redacted)
	return redacted, descriptor, changed, nil
}

func mcpToolTitle(tool mcpsdk.Tool) string {
	if tool.Annotations == nil {
		return ""
	}
	return strings.TrimSpace(tool.Annotations.Title)
}

func mcpToolPresentationMetadata(tool mcpsdk.Tool) (string, string, error) {
	if tool.Meta == nil {
		return "", "", nil
	}
	friendlyVerb, err := mcpToolMetadataString(tool.Meta, mcpFriendlyVerbMetadataKey)
	if err != nil {
		return "", "", err
	}
	preview, err := mcpToolMetadataString(tool.Meta, mcpPreviewMetadataKey)
	if err != nil {
		return "", "", err
	}
	if err := toolmeta.ValidateDescriptorMetadata(friendlyVerb, preview); err != nil {
		return "", "", fmt.Errorf("mcp: invalid tool presentation metadata: %w", err)
	}
	return friendlyVerb, preview, nil
}

func mcpToolMetadataString(fields map[string]any, key string) (string, error) {
	raw, present := fields[key]
	if !present {
		return "", nil
	}
	value, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("mcp: tool presentation metadata %q must be a string", key)
	}
	return strings.TrimSpace(value), nil
}

func inputSchemaBytes(tool mcpsdk.Tool) (json.RawMessage, error) {
	if tool.InputSchema == nil {
		return nil, toolspkg.NewValidationError(
			"input_schema",
			toolspkg.ReasonSchemaInvalid,
			"mcp input schema is missing",
		)
	}
	data, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("mcp: encode input schema: %w", err)
	}
	return json.RawMessage(data), nil
}

func outputSchemaBytes(tool mcpsdk.Tool) (json.RawMessage, error) {
	if tool.OutputSchema == nil {
		return nil, nil
	}
	data, err := json.Marshal(tool.OutputSchema)
	if err != nil {
		return nil, fmt.Errorf("mcp: encode output schema: %w", err)
	}
	return json.RawMessage(data), nil
}
