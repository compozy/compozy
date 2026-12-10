package acp

import "strings"

func (a *activePromptState) flushDeferredToolResultsForToolLocked(toolCallID string, nativeAgy bool) {
	if a == nil {
		return
	}
	trimmed := strings.TrimSpace(toolCallID)
	if trimmed == "" || len(a.pendingToolResults) == 0 {
		return
	}

	remaining := a.pendingToolResults[:0]
	remainingIDs := make(map[string]struct{}, len(a.pendingToolResultIDs))
	for _, event := range a.pendingToolResults {
		eventToolCallID := strings.TrimSpace(event.ToolCallID)
		if eventToolCallID == trimmed {
			if nativeAgy {
				normalized, err := normalizeAgyToolCall(event, a.seenToolCalls[trimmed])
				if err != nil {
					a.failIngest(err)
					continue
				}
				event = normalized
			}
			a.sendEventLocked(event)
			continue
		}
		remaining = append(remaining, event)
		if eventToolCallID != "" {
			remainingIDs[eventToolCallID] = struct{}{}
		}
	}
	a.pendingToolResults = remaining
	a.pendingToolResultIDs = remainingIDs
}

func (a *activePromptState) flushDeferredToolResultsLocked() {
	if a == nil || len(a.pendingToolResults) == 0 {
		return
	}
	pending := a.pendingToolResults
	a.pendingToolResults = nil
	a.pendingToolResultIDs = make(map[string]struct{})
	for _, event := range pending {
		a.sendEventLocked(event)
	}
}
