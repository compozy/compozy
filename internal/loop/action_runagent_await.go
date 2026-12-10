package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/loop/dsl"
)

const defaultAwaitSubagentsTimeout = 30 * time.Minute

var awaitSubagentAggregateFields = []string{subagentSummaryKey, awaitSubagentsCompleteKey, awaitTimedOutKey}

type runAgentAwaitOutput struct {
	Text              string                  `json:"text"`
	SessionID         string                  `json:"session_id,omitempty"`
	TokensUsed        int64                   `json:"tokens_used"`
	Subagents         []ActionSubagentSummary `json:"subagents"`
	SubagentsComplete bool                    `json:"subagents_complete"`
	AwaitTimedOut     bool                    `json:"await_timed_out"`
}

func awaitContextWithTimeout(
	runCtx context.Context,
	awaitTimeoutMS int,
) (context.Context, context.CancelFunc) {
	if awaitTimeoutMS > 0 {
		return context.WithTimeout(runCtx, time.Duration(awaitTimeoutMS)*time.Millisecond)
	}
	if _, hasDeadline := runCtx.Deadline(); hasDeadline {
		return runCtx, func() {}
	}
	return context.WithTimeout(runCtx, defaultAwaitSubagentsTimeout)
}

func (e *RunAgentActionExecutor) awaitSubagents(
	awaitCtx context.Context,
	outerCtx context.Context,
	workspaceID WorkspaceID,
	sessionID string,
	awaiter ActionSubagentAwaiter,
) ([]ActionSubagentSummary, bool, bool, error) {
	updates, unsubscribe, err := awaiter.SubscribeHostSubagents(awaitCtx, sessionID)
	if err != nil {
		return nil, false, false, fmt.Errorf("subscribe host subagents: %w", err)
	}
	defer unsubscribe()

	subagents, err := awaiter.ListHostSubagents(awaitCtx, workspaceID, sessionID)
	if err != nil {
		if awaitCtx.Err() != nil {
			return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, awaiter, nil, false)
		}
		return nil, false, false, fmt.Errorf("list host subagents: %w", err)
	}
	allTerminal, allCompleted := evaluateSubagents(subagents)
	if allTerminal {
		return subagents, allCompleted, false, nil
	}
	if stopped, stopErr := awaiter.IsSessionStopped(awaitCtx, sessionID); stopErr == nil && stopped {
		return e.relistStoppedSessionSubagents(awaitCtx, workspaceID, sessionID, awaiter, subagents)
	}

	for {
		select {
		case _, ok := <-updates:
			if !ok {
				return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, awaiter, subagents, true)
			}
			drainSubagentUpdates(updates)
			current, listErr := awaiter.ListHostSubagents(awaitCtx, workspaceID, sessionID)
			if listErr != nil {
				if awaitCtx.Err() != nil {
					return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, awaiter, subagents, true)
				}
				return nil, false, false, fmt.Errorf("list host subagents: %w", listErr)
			}
			subagents = current
			allTerminal, allCompleted = evaluateSubagents(subagents)
			if allTerminal {
				return subagents, allCompleted, false, nil
			}
			if stopped, stopErr := awaiter.IsSessionStopped(awaitCtx, sessionID); stopErr == nil && stopped {
				return e.relistStoppedSessionSubagents(awaitCtx, workspaceID, sessionID, awaiter, subagents)
			}
		case <-awaitCtx.Done():
			return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, awaiter, subagents, true)
		}
	}
}

func (e *RunAgentActionExecutor) relistStoppedSessionSubagents(
	ctx context.Context,
	workspaceID WorkspaceID,
	sessionID string,
	awaiter ActionSubagentAwaiter,
	fallback []ActionSubagentSummary,
) ([]ActionSubagentSummary, bool, bool, error) {
	if latest, err := awaiter.ListHostSubagents(ctx, workspaceID, sessionID); err == nil {
		fallback = latest
	}
	_, allCompleted := evaluateSubagents(fallback)
	return fallback, allCompleted, false, nil
}

func (e *RunAgentActionExecutor) finalizeAwaitOnExit(
	outerCtx context.Context,
	awaitCtx context.Context,
	workspaceID WorkspaceID,
	sessionID string,
	awaiter ActionSubagentAwaiter,
	fallback []ActionSubagentSummary,
	observed bool,
) ([]ActionSubagentSummary, bool, bool, error) {
	if outerCtx.Err() != nil && !errors.Is(outerCtx.Err(), context.DeadlineExceeded) {
		return nil, false, false, outerCtx.Err()
	}
	readCtx, cancelRead := context.WithTimeout(context.WithoutCancel(outerCtx), actionCancelMaxWait)
	defer cancelRead()
	if latest, err := awaiter.ListHostSubagents(readCtx, workspaceID, sessionID); err == nil {
		fallback = latest
		observed = true
	}
	if !observed {
		timedOut := errors.Is(awaitCtx.Err(), context.DeadlineExceeded)
		return fallback, false, timedOut, nil
	}
	_, allCompleted := evaluateSubagents(fallback)
	timedOut := errors.Is(awaitCtx.Err(), context.DeadlineExceeded)
	return fallback, allCompleted, timedOut, nil
}

func evaluateSubagents(subagents []ActionSubagentSummary) (allTerminal, allCompleted bool) {
	allTerminal = true
	allCompleted = true
	for _, sub := range subagents {
		if !sub.Terminal {
			allTerminal = false
			allCompleted = false
			return allTerminal, allCompleted
		}
		if !sub.Completed {
			allCompleted = false
		}
	}
	return allTerminal, allCompleted
}

func drainSubagentUpdates(updates <-chan ActionSubagentUpdate) {
	for {
		select {
		case _, ok := <-updates:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func rawFromPromptWithSubagents(
	binding ActionSessionBinding,
	result ActionPromptResult,
	structured json.RawMessage,
	resolvedRuntime ResolvedRuntime,
	subagents []ActionSubagentSummary,
	complete bool,
	timedOut bool,
) (ActionRawResult, error) {
	if subagents == nil {
		subagents = []ActionSubagentSummary{}
	}
	merged, err := mergeSubagentAwaitOutput(result, structured, subagents, complete, timedOut, binding.SessionID)
	if err != nil {
		return ActionRawResult{}, err
	}
	return rawFromPromptResult(binding, result, merged, resolvedRuntime), nil
}

func mergeSubagentAwaitOutput(
	result ActionPromptResult,
	structured json.RawMessage,
	subagents []ActionSubagentSummary,
	complete bool,
	timedOut bool,
	sessionID string,
) (json.RawMessage, error) {
	if len(bytes.TrimSpace(structured)) == 0 {
		data, err := json.Marshal(runAgentAwaitOutput{
			Text:              result.Text,
			SessionID:         sessionID,
			TokensUsed:        result.TokensUsed,
			Subagents:         subagents,
			SubagentsComplete: complete,
			AwaitTimedOut:     timedOut,
		})
		if err != nil {
			return nil, fmt.Errorf("marshal run-agent await output: %w", err)
		}
		return data, nil
	}
	payload := map[string]json.RawMessage{}
	if err := json.Unmarshal(structured, &payload); err != nil {
		return nil, actionInvalidOutputError(fmt.Errorf(
			"await_subagents requires structured output to be a JSON object: %w", err,
		))
	}
	if payload == nil {
		payload = map[string]json.RawMessage{}
	}
	for _, key := range awaitSubagentAggregateFields {
		if _, exists := payload[key]; exists {
			return nil, fmt.Errorf("run-agent structured output declares reserved await-subagents field %q", key)
		}
	}
	for key, value := range map[string]any{
		subagentSummaryKey:        subagents,
		awaitSubagentsCompleteKey: complete,
		awaitTimedOutKey:          timedOut,
	} {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("marshal run-agent await field %q: %w", key, err)
		}
		payload[key] = encoded
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal run-agent await output: %w", err)
	}
	return data, nil
}

func awaitSubagentAggregateSchema() dsl.Schema {
	return dsl.Schema{
		jsonSchemaTypeKey: jsonSchemaObjectType,
		jsonSchemaPropertiesKey: dsl.Schema{
			subagentSummaryKey: dsl.Schema{
				jsonSchemaTypeKey: jsonSchemaArrayType,
				jsonSchemaItemsKey: dsl.Schema{
					jsonSchemaTypeKey: jsonSchemaObjectType,
					jsonSchemaPropertiesKey: dsl.Schema{
						"id":                  dsl.Schema{jsonSchemaTypeKey: jsonSchemaStringType},
						namespaceStatusKey:    dsl.Schema{jsonSchemaTypeKey: jsonSchemaStringType},
						subagentTokensUsedKey: dsl.Schema{jsonSchemaTypeKey: jsonSchemaIntegerType},
					},
					jsonSchemaRequiredKey: []string{"id", namespaceStatusKey, subagentTokensUsedKey},
				},
			},
			awaitSubagentsCompleteKey: dsl.Schema{jsonSchemaTypeKey: jsonSchemaBooleanType},
			awaitTimedOutKey:          dsl.Schema{jsonSchemaTypeKey: jsonSchemaBooleanType},
		},
		jsonSchemaRequiredKey: awaitSubagentAggregateFields,
	}
}
