package tools

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func truncateToolResult(
	result ToolResult,
	maxBytes int64,
	artifacts []ArtifactRef,
) (ToolResult, error) {
	originalBytes := result.Bytes
	if maxBytes < 0 {
		return result, nil
	}
	result.Artifacts = append([]ArtifactRef(nil), artifacts...)
	result.Truncated = true
	result.Redactions = appendRedactions(result.Redactions, Redaction{
		Path:   "$",
		Reason: ReasonResultBudgetExceeded,
		Bytes:  max(0, originalBytes-maxBytes),
	})
	if result.Metadata == nil {
		result.Metadata = make(map[string]json.RawMessage, 1)
	}
	result.Metadata["truncated_from_bytes"] = json.RawMessage(strconv.FormatInt(originalBytes, 10))
	if limited, ok, err := omitArtifactMedia(result, maxBytes); ok || err != nil {
		return limited, err
	}
	preview := result.Preview
	if strings.TrimSpace(preview) == "" {
		preview = fallbackPreview(result)
	}
	if int64(len(preview)) > maxBytes {
		preview = truncateUTF8ByBytes(preview, int(maxBytes))
	}
	result.Content = nil
	if preview != "" {
		result.Content = []ToolContent{{Type: resultLimitTextKey, Text: preview}}
	}
	result.Structured = nil
	result.Preview = preview
	if err := refreshResultEnvelopeBytes(&result); err != nil {
		return ToolResult{}, err
	}
	if result.Bytes > maxBytes && preview != "" {
		// The encoded length includes both copies of the text and their JSON escapes.
		low, high := 0, len(preview)
		for low < high {
			mid := low + (high-low+1)/2
			result.Preview = truncateUTF8ByBytes(preview, mid)
			result.Content[0].Text = result.Preview
			if err := refreshResultEnvelopeBytes(&result); err != nil {
				return ToolResult{}, err
			}
			if result.Bytes <= maxBytes {
				low = mid
			} else {
				high = mid - 1
			}
		}
		result.Preview = truncateUTF8ByBytes(preview, low)
		result.Content[0].Text = result.Preview
		if err := refreshResultEnvelopeBytes(&result); err != nil {
			return ToolResult{}, err
		}
	}
	if result.Bytes > maxBytes {
		result.Content = nil
		result.Preview = ""
		result.Metadata = map[string]json.RawMessage{
			"truncated_from_bytes": json.RawMessage(strconv.FormatInt(originalBytes, 10)),
		}
		if err := refreshResultEnvelopeBytes(&result); err != nil {
			return ToolResult{}, err
		}
	}
	return result, nil
}

func fallbackPreview(result ToolResult) string {
	var builder strings.Builder
	for _, content := range result.Content {
		if content.Text != "" {
			if builder.Len() > 0 {
				builder.WriteByte('\n')
			}
			builder.WriteString(content.Text)
		}
	}
	if builder.Len() > 0 {
		return builder.String()
	}
	if len(result.Structured) > 0 {
		return string(result.Structured)
	}
	return ""
}

func truncateUTF8ByBytes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit]
}

func omitArtifactMedia(result ToolResult, maxBytes int64) (ToolResult, bool, error) {
	if len(result.Artifacts) > 0 && len(result.Structured) > 0 {
		limited := result
		limited.Content = slices.DeleteFunc(slices.Clone(result.Content), func(block ToolContent) bool {
			kind := strings.TrimSpace(block.Type)
			return kind == "image" || kind == "audio"
		})
		if len(limited.Content) < len(result.Content) {
			limited.Preview = strings.TrimSpace(result.Preview + "\nUse " +
				ToolIDToolArtifactRead.String() + " with the artifact URI to read the omitted media.")
			if err := refreshResultEnvelopeBytes(&limited); err != nil {
				return ToolResult{}, false, err
			}
			if limited.Bytes <= maxBytes {
				return limited, true, nil
			}
		}
	}
	return ToolResult{}, false, nil
}
