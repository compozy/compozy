package observe

import (
	"errors"
	"fmt"

	"strings"

	"github.com/compozy/compozy/internal/acp"
)

const maxSummaryRunes = 240

func summarizeEvent(event acp.AgentEvent) string {
	if strings.TrimSpace(event.Type) == acp.EventTypePermission {
		if summary := firstNonEmptySummary(
			event.Title,
			event.Resource,
			event.Decision,
			event.Text,
			event.Error,
			event.StopReason,
			event.ToolCallID,
		); summary != "" {
			return truncateSummary(summary)
		}
	}
	if summary := firstNonEmptySummary(
		event.Text,
		event.Title,
		event.Error,
		event.Resource,
		event.StopReason,
		event.ToolCallID,
	); summary != "" {
		return truncateSummary(summary)
	}

	if len(event.Raw) > 0 {
		return truncateSummary(string(event.Raw))
	}
	return ""
}

func firstNonEmptySummary(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncateSummary(summary string) string {
	clean := strings.TrimSpace(summary)
	if clean == "" {
		return ""
	}
	if len(clean) <= maxSummaryRunes {
		return clean
	}

	runes := []rune(clean)
	if len(runes) <= maxSummaryRunes {
		return clean
	}

	return string(runes[:maxSummaryRunes-3]) + "..."
}

func sanitizeHookSessionID(sessionID string) (string, error) {
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return "", errors.New("observe: session id is required")
	}
	if target == "." || target == ".." || strings.ContainsAny(target, `/\`) {
		return "", fmt.Errorf("observe: invalid session id %q", sessionID)
	}
	return target, nil
}

func shouldAggregateUsage(event acp.AgentEvent) bool {
	return strings.TrimSpace(event.Type) == acp.EventTypeDone && event.Usage != nil && !event.Usage.IsZero()
}

func hasBudgetUsageEvidence(event acp.AgentEvent) bool {
	return shouldAggregateUsage(event) ||
		(strings.TrimSpace(event.Type) == acp.EventTypeDone && event.HasProviderUsageMissing())
}

func stringPointer(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	return new(value)
}
