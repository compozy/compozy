package daemon

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/computers/sshsetup"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/worktree"
)

type nativeComputerForwarder struct {
	computers core.ComputersService
	sessions  core.SessionManager
	binder    *nativeWorkspaceInputBinder
	callers   agentinstance.CallerReader
	signer    interface {
		AgentCallKind(context.Context) (remotehost.CallerKind, error)
		SignAgentCall(context.Context, remoteproto.ComputerID, remotehost.CallerRequest) (string, error)
	}
}

var _ toolspkg.ComputerForwarder = (*nativeComputerForwarder)(nil)

func computerForwarderForBoot(state *bootState) toolspkg.ComputerForwarder {
	if state.deps.Computers == nil || state.runtimeWorkers.remote == nil {
		return nil
	}
	var callers agentinstance.CallerReader
	if provider, ok := state.registry.(instanceRepositoryProvider); ok {
		callers = provider.Instances()
	}
	return &nativeComputerForwarder{
		computers: state.deps.Computers,
		sessions:  state.sessions,
		binder:    nativeWorkspaceAccessBinderForBoot(state),
		callers:   callers,
		signer:    state.runtimeWorkers.remote,
	}
}

func (f *nativeComputerForwarder) ResolveComputer(
	ctx context.Context, scope toolspkg.Scope, _ toolspkg.Descriptor, req toolspkg.CallRequest,
) (remoteproto.ComputerID, error) {
	if req.ToolID == toolspkg.ToolIDSessionCheckpointsRecover && !releaseToolOperator(ctx, scope) {
		return "", checkpointRecoveryOperatorError(req.ToolID)
	}
	if req.ToolID == toolspkg.ToolIDSessionComputerMoveReleaseCheckout && !releaseToolOperator(ctx, scope) {
		return "", releaseToolOperatorError(req.ToolID)
	}
	if _, remote := remotehost.PrincipalFromContext(ctx); remote {
		return "", nativeComputerToolError(
			req.ToolID,
			toolspkg.ErrorCodeNotForwardable,
			"This call is already on a remote computer.",
			http.StatusBadRequest,
			nil,
		)
	}
	if scope.SessionID == "" && !scope.HumanOperator() {
		return "", forwardDenied(req.ToolID)
	}
	view, err := computers.ResolveReference(ctx, f.computers.List, req.ForwardComputer)
	if errors.Is(err, computers.ErrNotFound) && req.ForwardComputer == computers.AutoPlacement &&
		(req.ToolID == toolspkg.ToolIDSessionCreate || req.ToolID == toolspkg.ToolIDSubagentDelegate) {
		return computers.AutoPlacement, nil
	}
	if !errors.Is(err, computers.ErrNotFound) {
		return view.ID, asComputerToolError(req.ToolID, err)
	}
	available, err := f.computers.Available(ctx)
	if err != nil {
		return "", asComputerToolError(req.ToolID, err)
	}
	for _, item := range available {
		if item.Name == req.ForwardComputer || string(item.ID) == req.ForwardComputer {
			return "", nativeComputerToolError(
				req.ToolID,
				"computer_not_added",
				fmt.Sprintf(
					"%s is on your account, but this computer doesn't know it. Add it with compozy__computer_add.",
					item.Name,
				),
				http.StatusNotFound,
				nil,
			)
		}
	}
	views, err := f.computers.List(ctx)
	if err != nil {
		return "", asComputerToolError(req.ToolID, err)
	}
	names := make([]string, 0, len(views))
	for _, item := range views {
		names = append(names, item.Name)
	}
	return "", nativeComputerToolError(
		req.ToolID,
		"computer_not_found",
		fmt.Sprintf("No computer is named %s. Known computers: %s.", req.ForwardComputer, strings.Join(names, ", ")),
		http.StatusNotFound,
		nil,
	)
}

func (c *nativeComputerCall) Send(ctx context.Context, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
	if err := c.beginReply(ctx, &req); err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := c.send(ctx, req)
	if c.reply != nil {
		if finishErr := c.reply.finish(ctx, result, err); finishErr != nil {
			return result, errors.Join(err, finishErr)
		}
	}
	if err != nil || req.ToolID != toolspkg.ToolIDSessionPrompt {
		return result, err
	}
	return withPromptTargetComputer(result, c.link.ID(), c.name), nil
}

// withPromptTargetComputer records the computer that got the message. The call holds only the
// selector, and its name can later belong to another computer. The message was already sent, so a
// result with another shape stays as it is.
func withPromptTargetComputer(
	result toolspkg.ToolResult, id remoteproto.ComputerID, name string,
) toolspkg.ToolResult {
	var envelope, prompt map[string]stdjson.RawMessage
	if json.Unmarshal(result.Structured, &envelope) != nil ||
		json.Unmarshal(envelope["prompt"], &prompt) != nil || prompt == nil {
		return result
	}
	for key, value := range map[string]string{"target_computer_id": string(id), "target_computer_name": name} {
		encoded, err := json.Marshal(value)
		if err != nil {
			return result
		}
		prompt[key] = encoded
	}
	encoded, err := json.Marshal(prompt, json.Deterministic(true))
	if err != nil {
		return result
	}
	envelope["prompt"] = encoded
	structured, err := json.Marshal(envelope, json.Deterministic(true))
	if err != nil {
		return result
	}
	if result.Bytes > 0 {
		result.Bytes += int64(len(structured) - len(result.Structured))
	}
	result.Structured = structured
	return result
}

func (c *nativeComputerCall) send(ctx context.Context, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
	wait, timeout := computers.WaitPatient, 2*time.Minute
	if req.ToolID == toolspkg.ToolIDSessionCreate {
		var fields struct {
			NewWorktree *sessionCreateWorktreeInput `json:"new_worktree"`
		}
		if json.Unmarshal(req.Input, &fields) == nil && fields.NewWorktree != nil {
			wait, timeout = computers.WaitLong, worktree.MoveProjectTimeout
		}
	}
	if req.ToolID == toolspkg.ToolIDSessionWait {
		wait, timeout = computers.WaitLong, 30*time.Minute+15*time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := c.invoke(ctx, req, wait)
	failure, ok := errors.AsType[*remotehost.Failure](err)
	if !ok || failure.Status != http.StatusConflict || failure.Code != remotehost.ErrCallerStale.Code ||
		c.caller == nil ||
		c.reach.Nonce == "" {
		return result, err
	}
	c.reach, err = c.link.RefreshReach(ctx)
	if err != nil {
		return toolspkg.ToolResult{}, asComputerToolError(req.ToolID, err)
	}
	if c.reach.Nonce == "" {
		return toolspkg.ToolResult{}, c.updateRequired()
	}
	if _, err = c.Recheck(ctx); err != nil {
		return toolspkg.ToolResult{}, err
	}
	return c.invoke(ctx, req, wait)
}

func (c *nativeComputerCall) envelope(ctx context.Context, req toolspkg.CallRequest) ([]byte, error) {
	envelope := contract.ToolInvokeRequest{Input: req.Input, SensitiveInputFields: req.SensitiveInputFields}
	if c.caller == nil || c.reach.Nonce == "" {
		if req.ToolID == toolspkg.ToolIDSessionCreate {
			envelope.ToolCallID = req.ToolCallID
		}
		return json.Marshal(envelope)
	}
	caller := *c.caller
	caller.Nonce = c.reach.Nonce
	caller.ToolCallID = req.ToolCallID
	envelope.RemoteCaller = &caller
	// Sign the exact values after JSON encoding. Append the proof without encoding them again.
	body, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	var fields map[string]stdjson.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	proof, err := c.source.signer.SignAgentCall(
		ctx,
		c.link.ID(),
		remotehost.CallerRequest{
			ToolID:       req.ToolID.String(),
			RemoteCaller: fields["remote_caller"],
			Input:        fields["input"],
		},
	)
	if err != nil {
		return nil, asComputerToolError(req.ToolID, err)
	}
	if c.reply != nil && (proof == "") != (c.reply.sentAs == remoteproto.ReplyIdentityDevice) {
		return nil, forwardDenied(req.ToolID)
	}
	if proof == "" {
		return body, nil
	}
	value, err := json.Marshal(proof)
	if err != nil {
		return nil, err
	}
	body = append(body[:len(body)-1], `,"computer_proof":`...)
	return append(append(body, value...), '}'), nil
}

func (c *nativeComputerCall) invoke(
	ctx context.Context,
	req toolspkg.CallRequest,
	wait computers.WaitClass,
) (toolspkg.ToolResult, error) {
	body, err := c.envelope(ctx, req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	path := "/api/tools/" + url.PathEscape(req.ToolID.String()) + "/invoke"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	if c.reply != nil {
		c.reply.uncertain = true
	}
	response, err := c.link.RoundTrip(request, wait)
	if err != nil {
		return toolspkg.ToolResult{}, asComputerToolError(req.ToolID, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		err := decodeForwardedToolError(req.ToolID, response.StatusCode, response.Body)
		if c.reply != nil && remoteReplyRefused(response.StatusCode, err) {
			c.reply.uncertain = false
		}
		return toolspkg.ToolResult{}, err
	}
	var result contract.ToolInvokeResponse
	// The envelope can expand a tool result through base64 encoding.
	bodyLimit := http.MaxBytesReader(nil, response.Body, 2*config.MaxToolsMaxResultBytes)
	if err := json.UnmarshalRead(bodyLimit, &result); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if result.ToolID != req.ToolID {
		return toolspkg.ToolResult{}, errors.New("remote tool response identifies a different tool")
	}
	return result.Result, nil
}

func decodeForwardedToolError(id toolspkg.ToolID, status int, body io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return err
	}
	var invokeError contract.ToolErrorResponse
	if err := json.Unmarshal(data, &invokeError); err == nil && invokeError.Error.Code != "" {
		payload := invokeError.Error
		failure := nativeComputerToolError(id, payload.Code, payload.Message, status, nil)
		failure.ReasonCodes, failure.Retryable = payload.ReasonCodes, payload.Retryable
		failure.PartialResult = payload.PartialResult
		failure.ClientMessageID, failure.ProviderError = payload.ClientMessageID, payload.ProviderError
		failure.RemoteDetails = payload.Details
		return failure
	}
	var remoteError contract.ErrorPayload
	if err := json.Unmarshal(data, &remoteError); err == nil && remoteError.Code != "" {
		failure := nativeComputerToolError(
			id,
			toolspkg.ErrorCode(remoteError.Code),
			remoteError.Error,
			status,
			&remotehost.Failure{
				Status: status, Code: remoteError.Code, Message: remoteError.Error, Details: remoteError.Details,
			},
		)
		failure.Retryable = remoteError.Retryable
		return forwardComputerDetails(failure, remoteError.Details)
	}
	return nativeComputerToolError(id, toolspkg.ErrorCodeBackendFailed, http.StatusText(status), status, nil)
}

func asComputerToolError(id toolspkg.ToolID, err error) error {
	if fault, ok := errors.AsType[*computers.Failure](err); ok {
		return nativeComputerToolError(id, toolspkg.ErrorCode(fault.Code), fault.Message, fault.Status, err)
	}
	if fault, ok := errors.AsType[*sshsetup.Failure](err); ok {
		return nativeComputerToolError(id, toolspkg.ErrorCode(fault.Code), fault.Message, fault.HTTPStatus, err)
	}
	if fault, ok := errors.AsType[*remotehost.Failure](err); ok {
		failure := nativeComputerToolError(id, toolspkg.ErrorCode(fault.Code), fault.Message, fault.Status, err)
		failure.Retryable = fault.Details["retryable"] == "true"
		return failure
	}
	if fault, ok := errors.AsType[*cloudclient.Failure](err); ok {
		return nativeComputerToolError(id, toolspkg.ErrorCode(fault.Code), fault.Message, fault.Status, err)
	}
	return err
}

func nativeComputerToolError(
	id toolspkg.ToolID,
	code toolspkg.ErrorCode,
	message string,
	status int,
	cause error,
) *toolspkg.ToolError {
	message = strings.TrimSpace(message)
	err := toolspkg.NewToolError(code, id, message, cause)
	err.PublicMessage, err.HTTPStatus = message, status
	return err
}

func forwardComputerDetails(failure *toolspkg.ToolError, details map[string]string) error {
	if len(details) > 0 {
		failure.RemoteDetails = make(map[string]stdjson.RawMessage, len(details))
		for key, value := range details {
			encoded, err := stdjson.Marshal(value)
			if err != nil {
				return err
			}
			failure.RemoteDetails[key] = encoded
		}
	}
	return failure
}
