package contract

import (
	"strings"

	redactpkg "github.com/compozy/compozy/internal/redact"
)

func normalizeAgentCapabilities(values []AgentCapabilityPayload) []AgentCapabilityPayload {
	if values == nil {
		return []AgentCapabilityPayload{}
	}
	return values
}

func normalizeExecutionLeases(values []ExecutionLeaseSummaryPayload) []ExecutionLeaseSummaryPayload {
	if values == nil {
		return []ExecutionLeaseSummaryPayload{}
	}
	normalized := make([]ExecutionLeaseSummaryPayload, 0, len(values))
	for i := range values {
		normalized = append(normalized, NormalizeExecutionLeaseSummaryPayload(values[i]))
	}
	return normalized
}

func normalizeStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func containsRawClaimTokenJSON(data []byte) bool {
	return containsUnsafeJSON(data, isRawClaimTokenKey, isRawClaimTokenString)
}

func isRawClaimTokenKey(key string) bool {
	return strings.EqualFold(strings.TrimSpace(key), "claim_token")
}

func isRawClaimTokenString(value string) bool {
	return redactpkg.ContainsRawClaimToken(value)
}
