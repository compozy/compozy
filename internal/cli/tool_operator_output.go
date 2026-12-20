package cli

import (
	"fmt"
	"strconv"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/spf13/cobra"
)

func toolListBundle(response ToolsResponseRecord) outputBundle {
	bundle := listBundle(
		response,
		response.Tools,
		toolOperatorToolsValue,
		[]string{
			toolOperatorToolIDHeader,
			"BACKEND",
			automationSourceHeader,
			cliStatusHeader,
			"CALLABLE",
			"REASONS",
		},
		cliToolsKey,
		[]string{
			toolOperatorToolIDKey,
			toolOperatorBackendKey,
			automationSourceKey,
			automationStatusKey,
			"callable",
			toolOperatorReasonsKey,
		},
		func(item ToolRecord) []string { return OutputHuman.toolListValues(&item) },
		func(item ToolRecord) []string { return OutputToon.toolListValues(&item) },
	)
	page := struct {
		Offset     int  `json:"offset"`
		Count      int  `json:"count"`
		Total      int  `json:"total"`
		NextOffset int  `json:"next_offset,omitempty"`
		HasMore    bool `json:"has_more"`
	}{response.Offset, response.Count, response.Total, response.NextOffset, response.HasMore}
	return withListPageOutput(
		bundle,
		page,
		[]keyValue{
			{Label: "Offset", Value: OutputHuman.count(page.Offset)},
			{Label: listReturnedLabel, Value: OutputHuman.count(page.Count)},
			{Label: listTotalLabel, Value: OutputHuman.count(page.Total)},
			{Label: listHasMoreLabel, Value: humanBool(page.HasMore)},
			{Label: "Next Offset", Value: OutputHuman.count(page.NextOffset)},
		},
		[]string{listOffsetField, listReturnedField, listTotalField, listHasMoreField, listNextOffsetField},
		[]string{
			strconv.Itoa(page.Offset),
			strconv.Itoa(page.Count),
			strconv.Itoa(page.Total),
			strconv.FormatBool(page.HasMore),
			strconv.Itoa(page.NextOffset),
		},
	)
}

func (format OutputFormat) toolListValues(item *ToolRecord) []string {
	return []string{
		item.Descriptor.ToolID.String(),
		string(item.Descriptor.Backend.Kind),
		toolSourceSummary(item.Descriptor.Source),
		format.toolAvailability(item),
		format.label(formatBool(item.Decision.Callable)),
		joinReasons(item.Availability.ReasonCodes, item.Decision.ReasonCodes),
	}
}

func (format OutputFormat) toolAvailability(tool *ToolRecord) string {
	status := toolAvailabilitySummary(tool.Availability)
	if format == OutputHuman {
		return humanState("tool_availability.", status)
	}
	return status
}

func humanToolTitle(tool *ToolRecord) string {
	title := tool.Descriptor.DisplayTitle
	if tool.Descriptor.Source.Kind == toolspkg.SourceBuiltin && usePortuguese() {
		if localized, found := portugueseOutput()["tool_title."+title]; found {
			return localized
		}
	}
	return title
}

func toolInfoBundle(response *ToolResponseRecord) outputBundle {
	tool := &response.Tool
	return outputBundle{
		jsonValue: response,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: toolOperatorToolIDValue, Value: tool.Descriptor.ToolID.String()},
				{Label: toolOperatorTitleValue, Value: stringOrDash(humanToolTitle(tool))},
				{Label: toolOperatorBackendValue, Value: string(tool.Descriptor.Backend.Kind)},
				{Label: toolOperatorSourceValue, Value: toolSourceSummary(tool.Descriptor.Source)},
				{Label: "Risk", Value: humanState("tool_risk.", string(tool.Descriptor.Risk))},
				{Label: "Visibility", Value: humanState("tool_visibility.", string(tool.Descriptor.Visibility))},
				{Label: toolOperatorStatusValue, Value: OutputHuman.toolAvailability(tool)},
				{Label: "Callable", Value: humanBool(tool.Decision.Callable)},
				{Label: "Approval Required", Value: humanBool(tool.Decision.ApprovalRequired)},
				{
					Label: "Reasons",
					Value: stringOrDash(joinReasons(tool.Availability.ReasonCodes, tool.Decision.ReasonCodes)),
				},
				{Label: "Input Schema", Value: stringOrDash(compactJSON(tool.Descriptor.InputSchema))},
			}
			if output := compactJSON(tool.Descriptor.OutputSchema); output != "" {
				rows = append(rows, keyValue{Label: "Output Schema", Value: output})
			}
			return renderHumanSection("Tool", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"tool",
				[]string{
					toolOperatorToolIDKey,
					toolOperatorBackendKey,
					automationSourceKey,
					automationStatusKey,
					"callable",
					toolOperatorReasonsKey,
				},
				OutputToon.toolListValues(tool),
			), nil
		},
	}
}

func toolApprovalBundle(response ToolApprovalRecord) outputBundle {
	return outputBundle{
		jsonValue: struct {
			Approval ToolApprovalRecord `json:"approval"`
		}{Approval: response},
		human: func() (string, error) {
			return renderHumanSection("Tool Approval", []keyValue{
				{Label: toolOperatorToolIDValue, Value: response.ToolID.String()},
				{Label: "Approval Token", Value: stringOrDash(response.ApprovalToken)},
				{Label: "Input Digest", Value: stringOrDash(response.InputDigest)},
				{Label: toolOperatorExpiresValue, Value: stringOrDash(humanTime(response.ExpiresAt))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"tool_approval",
				[]string{toolOperatorToolIDKey, "approval_token", "input_digest", toolOperatorExpiresAtKey},
				[]string{
					response.ToolID.String(),
					response.ApprovalToken,
					response.InputDigest,
					formatTime(response.ExpiresAt),
				},
			), nil
		},
	}
}

func toolInvokeBundle(response ToolInvokeResponseRecord) outputBundle {
	return outputBundle{
		jsonValue: response,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, response)
		},
		human: func() (string, error) {
			rows := []keyValue{
				{Label: toolOperatorToolIDValue, Value: response.ToolID.String()},
				{Label: toolOperatorStatusValue, Value: stringOrDash(humanLabel(response.Status))},
				{Label: "Truncated", Value: humanBool(response.Truncated)},
				{Label: cliDurationValue, Value: fmt.Sprintf(humanLabel("%sms"), humanNumber(response.DurationMS))},
				{Label: "Bytes", Value: humanNumber(response.Result.Bytes)},
			}
			if preview := strings.TrimSpace(response.Result.Preview); preview != "" {
				rows = append(rows, keyValue{Label: cliOutputToolOperatorPreviewValue, Value: preview})
			}
			if len(response.Result.Redactions) > 0 {
				rows = append(
					rows,
					keyValue{Label: "Redactions", Value: OutputHuman.count(len(response.Result.Redactions))},
				)
			}
			return renderHumanSection("Tool Invocation", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"tool_invocation",
				[]string{toolOperatorToolIDKey, automationStatusKey, "truncated", cliDurationMSKey, cliBytesKey},
				[]string{
					response.ToolID.String(),
					response.Status,
					formatBool(response.Truncated),
					fmt.Sprintf("%d", response.DurationMS),
					fmt.Sprintf("%d", response.Result.Bytes),
				},
			), nil
		},
	}
}

func toolsetListBundle(response ToolsetsResponseRecord) outputBundle {
	return listBundle(
		response,
		response.Toolsets,
		"Toolsets",
		[]string{"TOOLSET ID", cliStatusHeader, "EXPANDED TOOLS", "REASONS"},
		"toolsets",
		[]string{"id", automationStatusKey, "expanded_tools", toolOperatorReasonsKey},
		func(item ToolsetRecord) []string {
			return []string{
				item.ID.String(),
				stringOrDash(humanState("toolset.", item.Status)),
				strings.Join(toolIDsToStrings(item.ExpandedTools), ","),
				joinReasons(item.ReasonCodes),
			}
		},
		func(item ToolsetRecord) []string {
			return []string{
				item.ID.String(),
				stringOrDash(item.Status),
				strings.Join(toolIDsToStrings(item.ExpandedTools), ","),
				joinReasons(item.ReasonCodes),
			}
		},
	)
}

func toolsetInfoBundle(response ToolsetResponseRecord) outputBundle {
	toolset := response.Toolset
	return outputBundle{
		jsonValue: response,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: "Toolset ID", Value: toolset.ID.String()},
				{Label: toolOperatorStatusValue, Value: stringOrDash(humanState("toolset.", toolset.Status))},
				{Label: toolOperatorToolsValue, Value: stringOrDash(strings.Join(toolset.Tools, ","))},
				{
					Label: "Nested Toolsets",
					Value: stringOrDash(strings.Join(toolsetIDsToStrings(toolset.Toolsets), ",")),
				},
				{
					Label: "Expanded Tools",
					Value: stringOrDash(strings.Join(toolIDsToStrings(toolset.ExpandedTools), ",")),
				},
				{Label: "Reasons", Value: stringOrDash(joinReasons(toolset.ReasonCodes))},
			}
			return renderHumanSection("Toolset", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"toolset",
				[]string{"id", automationStatusKey, "expanded_tools", toolOperatorReasonsKey},
				[]string{
					toolset.ID.String(),
					toolset.Status,
					strings.Join(toolIDsToStrings(toolset.ExpandedTools), ","),
					joinReasons(toolset.ReasonCodes),
				},
			), nil
		},
	}
}
