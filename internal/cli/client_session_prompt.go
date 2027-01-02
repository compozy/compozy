package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
)

const (
	sessionPromptBodyLimit = 1 << 20
	promptResultEventName  = "prompt_result"
	promptDoneEventName    = "done"
	promptFinishEventName  = "finish"
)

var errSessionPromptBodyTooLarge = cliErrorf("session prompt response exceeds size limit")

var errSessionPromptStreamIncomplete = cliErrorf("session prompt stream ended before a terminal event")

type sessionPromptStreamState struct {
	terminal bool
	failure  error
}

type goalCommandAPIError struct {
	statusCode int
	status     string
	result     contract.GoalCommandResult
}

func (e *goalCommandAPIError) Error() string {
	if e == nil {
		return nilToolErrorString
	}
	if e.result.ReasonCode != nil {
		return string(*e.result.ReasonCode) + e.currentRunDetail()
	}
	if strings.TrimSpace(e.status) != "" {
		return fmt.Sprintf("daemon api %s: %s", e.status, e.result.Outcome)
	}
	return string(e.result.Outcome)
}

func (e *goalCommandAPIError) currentRunDetail() string {
	if e.result.ReasonCode != nil && *e.result.ReasonCode == contract.GoalReasonControlStale &&
		e.result.Snapshot != nil && e.result.Snapshot.RunID != "" {
		return " (run_id=" + e.result.Snapshot.RunID + ")"
	}
	return ""
}

func (c *daemonClient) doSessionPrompt(
	ctx context.Context,
	method string,
	path string,
	requestBody any,
) (SessionPromptRecord, error) {
	return c.doSessionPromptAs(ctx, method, path, nil, requestBody, agentidentity.Credentials{})
}

func (c *daemonClient) doSessionPromptAs(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	requestBody any,
	credentials agentidentity.Credentials,
) (record SessionPromptRecord, err error) {
	options := clientReaderRequest{
		Method: method, Path: path, Query: query, Credentials: credentials, Client: c.streamHTTPClient(),
	}
	if c.target.computerID != "" {
		options.Accept = clientJSONMediaType
	}
	response, err := c.doRequestWithJSON(ctx, options, requestBody)
	if err != nil {
		return SessionPromptRecord{}, err
	}
	defer mergeResponseBodyCloseError(&err, response, method, path)

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return SessionPromptRecord{}, readSessionPromptError(response)
	}
	if sessionPromptIsEventStream(response) {
		events := make([]AgentEventRecord, 0)
		state := sessionPromptStreamState{}
		decodeErr := decodeSSE(ctx, response.Body, func(event SSEEvent) error {
			var payload AgentEventRecord
			if len(event.Data) > 0 {
				if err := json.Unmarshal(event.Data, &payload); err != nil {
					return wrapCLIError("cli: decode prompt event", err)
				}
			}
			if payload.Type == "" {
				payload.Type = event.Event
			}
			events = append(events, payload)
			if err := state.observe(event); err != nil {
				return err
			}
			return observeSessionPromptEvent(ctx, &payload)
		})
		record := SessionPromptRecord{Events: events}
		if decodeErr != nil || state.failure != nil {
			return record, sessionPromptStreamError(state, decodeErr)
		}
		if !state.terminal {
			return record, errSessionPromptStreamIncomplete
		}
		return record, nil
	}

	body, err := readSessionPromptBody(response.Body)
	if err != nil {
		return SessionPromptRecord{}, err
	}
	var responseBody contract.SendPromptResultResponse
	if err := json.Unmarshal(body, &responseBody); err != nil {
		return SessionPromptRecord{}, wrapCLIError("cli: decode %s %s response", err, method, path)
	}
	return SessionPromptRecord{Prompt: responseBody.Prompt, Goal: responseBody.Prompt.Goal}, nil
}

func (c *daemonClient) StreamPromptSession(
	ctx context.Context,
	id string,
	request SessionPromptRequest,
	handler SSEHandler,
) error {
	return c.StreamPromptSessionAs(ctx, id, request, agentidentity.Credentials{}, handler)
}

// StreamPromptSessionAs streams a prompt sent on behalf of a validated agent session identity.
func (c *daemonClient) StreamPromptSessionAs(
	ctx context.Context,
	id string,
	request SessionPromptRequest,
	credentials agentidentity.Credentials,
	handler SSEHandler,
) (err error) {
	path, err := c.sessionScopedPath(ctx, id, "/prompt")
	if err != nil {
		return err
	}
	response, err := c.doRequestWithCredentialsAndClient(
		ctx,
		http.MethodPost,
		path,
		nil,
		request,
		"",
		credentials,
		c.streamHTTPClient(),
	)
	if err != nil {
		return err
	}
	defer mergeResponseBodyCloseError(&err, response, http.MethodPost, path)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return readSessionPromptError(response)
	}
	if sessionPromptIsEventStream(response) {
		if handler == nil {
			handler = func(SSEEvent) error { return nil }
		}
		state := sessionPromptStreamState{}
		decodeErr := decodeSSE(ctx, response.Body, func(event SSEEvent) error {
			if err := state.observe(event); err != nil {
				return err
			}
			return handler(event)
		})
		if decodeErr != nil || state.failure != nil {
			return sessionPromptStreamError(state, decodeErr)
		}
		if !state.terminal {
			return errSessionPromptStreamIncomplete
		}
		return nil
	}
	body, err := readSessionPromptBody(response.Body)
	if err != nil {
		return err
	}
	if !json.Valid(body) {
		return cliErrorf("cli: decode POST %s response: invalid JSON", path)
	}
	if handler == nil {
		return nil
	}
	return handler(SSEEvent{Event: promptResultEventName, Data: body})
}

func sessionPromptStreamError(
	state sessionPromptStreamState,
	decodeErr error,
) error {
	streamErr := errors.Join(decodeErr, state.failure)
	if !state.terminal {
		streamErr = errors.Join(errSessionPromptStreamIncomplete, streamErr)
	}
	return streamErr
}

func (s *sessionPromptStreamState) observe(event SSEEvent) error {
	if strings.TrimSpace(string(event.Data)) == "[DONE]" {
		s.terminal = true
		return nil
	}
	var payload struct {
		Type      string                          `json:"type"`
		Error     string                          `json:"error"`
		ErrorText string                          `json:"errorText"`
		Failure   *contract.SessionFailurePayload `json:"failure"`
	}
	if len(event.Data) > 0 {
		if err := json.Unmarshal(event.Data, &payload); err != nil {
			return wrapCLIError("cli: decode prompt stream event", err)
		}
	}
	eventType := cmp.Or(strings.TrimSpace(payload.Type), strings.TrimSpace(event.Event))
	switch eventType {
	case automationErrorKey:
		s.terminal = true
		message := cmp.Or(strings.TrimSpace(payload.ErrorText), strings.TrimSpace(payload.Error))
		if message == "" && payload.Failure != nil {
			message = strings.TrimSpace(payload.Failure.Summary)
		}
		var failureErr error
		if message == "" {
			failureErr = cliErrorf("cli: session prompt stream failed: daemon reported a terminal prompt failure")
		} else {
			failureErr = cliErrorf("cli: session prompt stream failed: %s", message)
		}
		if payload.Failure != nil && payload.Failure.ReasonCode == store.FailureReasonPromptStreamIncomplete {
			failureErr = errors.Join(errSessionPromptStreamIncomplete, failureErr)
		}
		s.failure = failureErr
	case promptDoneEventName, promptFinishEventName, promptResultEventName:
		s.terminal = true
	}
	return nil
}

func sessionPromptIsEventStream(response *http.Response) bool {
	if response == nil {
		return false
	}
	return strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream")
}

func readSessionPromptError(response *http.Response) error {
	body, err := readSessionPromptBody(response.Body)
	if err != nil {
		return err
	}
	if goalResult, ok := decodeGoalCommandResult(body); ok {
		return &goalCommandAPIError{
			statusCode: response.StatusCode,
			status:     response.Status,
			result:     goalResult,
		}
	}
	return readAPIErrorBody(response.StatusCode, response.Status, body)
}

func readSessionPromptBody(body io.Reader) ([]byte, error) {
	payload, readErr := io.ReadAll(io.LimitReader(body, sessionPromptBodyLimit+1))
	drainErr := discardResponseBodyBounded(body)
	if drainErr != nil {
		drainErr = wrapCLIError("cli: drain session prompt response", drainErr)
	}
	if readErr != nil {
		return nil, errors.Join(wrapCLIError("cli: read session prompt response", readErr), drainErr)
	}
	if len(payload) > sessionPromptBodyLimit {
		return nil, errors.Join(
			wrapCLIError(
				"cli: session prompt response exceeds %d bytes",
				errSessionPromptBodyTooLarge,
				sessionPromptBodyLimit,
			),
			drainErr,
		)
	}
	if drainErr != nil {
		return nil, drainErr
	}
	return payload, nil
}

func decodeGoalCommandResult(body []byte) (contract.GoalCommandResult, bool) {
	var response contract.SendPromptResultResponse
	if len(body) == 0 || json.Unmarshal(body, &response) != nil || response.Prompt.Goal == nil ||
		response.Prompt.Goal.Outcome == "" {
		return contract.GoalCommandResult{}, false
	}
	return *response.Prompt.Goal, true
}

func parseGoalCommandAPIError(statusCode int, status string, body []byte) (bool, error) {
	var result contract.GoalCommandResult
	if len(body) == 0 || json.Unmarshal(body, &result) != nil || result.Outcome != contract.GoalOutcomeError ||
		result.ReasonCode == nil {
		return false, nil
	}
	return true, &goalCommandAPIError{statusCode: statusCode, status: status, result: result}
}

func marshalGoalCommandExecutionError(args []string, goalErr *goalCommandAPIError) ([]byte, bool) {
	if goalErr == nil {
		return nil, false
	}
	switch requestedOutputFormat(args) {
	case OutputJSON:
		payload, err := json.Marshal(goalErr.result)
		return payload, err == nil
	case OutputJSONL:
		payload, err := json.Marshal(goalErr.result)
		if err != nil {
			return nil, false
		}
		return append(payload, '\n'), true
	default:
		return nil, false
	}
}
