package loop

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
)

// ValidateActionRunResult revalidates the exact durable result against the
// output schema pinned into the task-run metadata before lease settlement.
func ValidateActionRunResult(run *execution.Execution, result execution.ActionResult) error {
	if run == nil || !run.IsLoopWorker() {
		return nil
	}
	meta, err := parseCoordinatorActionRunMetadata(run.Metadata)
	if err != nil {
		return err
	}
	if len(meta.OutputSchema) == 0 && !meta.AwaitSubagents {
		return nil
	}
	if result.CoordinatorControl != nil {
		return actionInvalidOutputError(fmt.Errorf("run-agent result cannot contain coordinator control"))
	}
	payload := bytes.TrimSpace(result.Value)
	if len(payload) == 0 {
		return actionInvalidOutputError(fmt.Errorf("run-agent result is empty"))
	}
	return validateRunAgentOutput(payload, meta.OutputSchema, meta.AwaitSubagents)
}

func validateRunAgentOutput(payload json.RawMessage, outputSchema dsl.Schema, awaitSubagents bool) error {
	if awaitSubagents && len(outputSchema) > 0 {
		authored, err := withoutAwaitSubagentAggregateFields(payload)
		if err != nil {
			return err
		}
		if _, err := ValidateActionStructured(outputSchema, ActionPromptResult{Structured: authored}); err != nil {
			return err
		}
	}
	if awaitSubagents {
		outputSchema = awaitSubagentAggregateSchema()
	}
	if len(outputSchema) == 0 {
		return nil
	}
	_, err := ValidateActionStructured(outputSchema, ActionPromptResult{Structured: payload})
	return err
}

func withoutAwaitSubagentAggregateFields(payload json.RawMessage) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(payload, &fields); err != nil {
		return nil, actionInvalidOutputError(fmt.Errorf(
			"await_subagents result must be a JSON object: %w", err,
		))
	}
	for _, field := range awaitSubagentAggregateFields {
		delete(fields, field)
	}
	result, err := json.Marshal(fields)
	if err != nil {
		return nil, actionInvalidOutputError(fmt.Errorf("marshal run-agent output without await fields: %w", err))
	}
	return result, nil
}
