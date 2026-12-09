package situation

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	// DefaultExecutionContextSummaryMaxBytes preserves the legacy task_context summary default.
	DefaultExecutionContextSummaryMaxBytes = 4096
	// DefaultExecutionContextBodyMaxBytes preserves the legacy task_context body budget default.
	DefaultExecutionContextBodyMaxBytes = 8192
	// DefaultExecutionContextPriorAttempts preserves the legacy task_context prior-attempts limit.
	DefaultExecutionContextPriorAttempts = 5
	// DefaultExecutionContextRecentEvents preserves the legacy task_context recent-events limit.
	DefaultExecutionContextRecentEvents = 50
	// DefaultExecutionContextMaxRuntimeSeconds preserves the legacy default_max_runtime default (disabled).
	DefaultExecutionContextMaxRuntimeSeconds = 0

	maxExecutionContextTextBytes = 2048
)

func executionContextRuntimeLimits() *contract.ExecutionContextLimitsPayload {
	return &contract.ExecutionContextLimitsPayload{
		MaxRuntimeSeconds: DefaultExecutionContextMaxRuntimeSeconds,
		SummaryMaxBytes:   DefaultExecutionContextSummaryMaxBytes,
		ContextMaxBytes:   DefaultExecutionContextBodyMaxBytes,
	}
}

func enforceExecutionContextBudget(
	section *contract.AgentLoopExecutionContextPayload,
	maxBytes int,
) (contract.AgentLoopExecutionContextPayload, error) {
	if section == nil {
		return contract.AgentLoopExecutionContextPayload{}, nil
	}
	bounded := *section
	if maxBytes <= 0 {
		return bounded, nil
	}
	for {
		over, err := executionContextOverBudget(&bounded, maxBytes)
		if err != nil {
			return contract.AgentLoopExecutionContextPayload{}, err
		}
		if !over {
			return bounded, nil
		}
		switch {
		case len(bounded.PriorAttempts) > 0:
			bounded.PriorAttempts = bounded.PriorAttempts[:len(bounded.PriorAttempts)-1]
		case strings.TrimSpace(bounded.HandoffError) != "":
			bounded.HandoffError = truncateUTF8Bytes(bounded.HandoffError, len(bounded.HandoffError)/2)
		default:
			return contract.AgentLoopExecutionContextPayload{}, fmt.Errorf(
				"%w: loop execution context exceeds %d bytes after trimming",
				execution.ErrPayloadTooLarge,
				maxBytes,
			)
		}
	}
}

func executionContextOverBudget(section *contract.AgentLoopExecutionContextPayload, maxBytes int) (bool, error) {
	content, err := json.Marshal(section)
	if err != nil {
		return false, fmt.Errorf("situation: marshal loop execution context: %w", err)
	}
	return len(content) > maxBytes, nil
}
