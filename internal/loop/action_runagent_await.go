package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const defaultAwaitSubagentsTimeout = 30 * time.Minute

type runAgentAwaitOutput struct {
	Text              string                  `json:"text"`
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
) ([]ActionSubagentSummary, bool, bool, error) {
	updates, unsubscribe, err := e.subagentAwaiter.SubscribeHostSubagents(awaitCtx, sessionID)
	if err != nil {
		return nil, false, false, fmt.Errorf("subscribe host subagents: %w", err)
	}
	defer unsubscribe()

	subagents, err := e.subagentAwaiter.ListHostSubagents(awaitCtx, workspaceID, sessionID)
	if err != nil {
		if awaitCtx.Err() != nil {
			return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, nil)
		}
		return nil, false, false, fmt.Errorf("list host subagents: %w", err)
	}
	allTerminal, allCompleted := evaluateSubagents(subagents)
	if allTerminal {
		return subagents, allCompleted, false, nil
	}
	if stopped, stopErr := e.subagentAwaiter.IsSessionStopped(awaitCtx, sessionID); stopErr == nil && stopped {
		return e.relistStoppedSessionSubagents(awaitCtx, workspaceID, sessionID, subagents)
	}

	for {
		select {
		case _, ok := <-updates:
			if !ok {
				return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, subagents)
			}
			drainSubagentUpdates(updates)
			current, listErr := e.subagentAwaiter.ListHostSubagents(awaitCtx, workspaceID, sessionID)
			if listErr != nil {
				if awaitCtx.Err() != nil {
					return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, subagents)
				}
				return nil, false, false, fmt.Errorf("list host subagents: %w", listErr)
			}
			subagents = current
			allTerminal, allCompleted = evaluateSubagents(subagents)
			if allTerminal {
				return subagents, allCompleted, false, nil
			}
			if stopped, stopErr := e.subagentAwaiter.IsSessionStopped(awaitCtx, sessionID); stopErr == nil && stopped {
				return e.relistStoppedSessionSubagents(awaitCtx, workspaceID, sessionID, subagents)
			}
		case <-awaitCtx.Done():
			return e.finalizeAwaitOnExit(outerCtx, awaitCtx, workspaceID, sessionID, subagents)
		}
	}
}

func (e *RunAgentActionExecutor) relistStoppedSessionSubagents(
	ctx context.Context,
	workspaceID WorkspaceID,
	sessionID string,
	fallback []ActionSubagentSummary,
) ([]ActionSubagentSummary, bool, bool, error) {
	if latest, err := e.subagentAwaiter.ListHostSubagents(ctx, workspaceID, sessionID); err == nil {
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
	fallback []ActionSubagentSummary,
) ([]ActionSubagentSummary, bool, bool, error) {
	if outerCtx.Err() != nil && !errors.Is(outerCtx.Err(), context.DeadlineExceeded) {
		return nil, false, false, outerCtx.Err()
	}
	readCtx, cancelRead := context.WithTimeout(context.WithoutCancel(outerCtx), actionCancelMaxWait)
	defer cancelRead()
	if latest, err := e.subagentAwaiter.ListHostSubagents(readCtx, workspaceID, sessionID); err == nil {
		fallback = latest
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
	merged, err := mergeSubagentAwaitOutput(result, structured, subagents, complete, timedOut)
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
) (json.RawMessage, error) {
	if len(bytes.TrimSpace(structured)) == 0 {
		data, err := json.Marshal(runAgentAwaitOutput{
			Text:              result.Text,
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
	payload := map[string]any{}
	if err := json.Unmarshal(structured, &payload); err != nil {
		return nil, fmt.Errorf("decode run-agent structured output for subagent merge: %w", err)
	}
	if _, exists := payload["text"]; !exists && result.Text != "" {
		payload["text"] = result.Text
	}
	if _, exists := payload["tokens_used"]; !exists {
		payload["tokens_used"] = result.TokensUsed
	}
	payload["subagents"] = subagents
	payload["subagents_complete"] = complete
	payload["await_timed_out"] = timedOut
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal run-agent await output: %w", err)
	}
	return data, nil
}
