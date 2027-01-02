package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const computerArgument = "computer"
const localComputerTarget = "local"
const automaticComputerTarget = "auto"

// These handlers choose the destination. The source must see the same selector as the approval.
func sourceSelectsComputer(id ToolID) bool {
	return id == ToolIDSessionCreate || id == ToolIDSubagentDelegate
}

type computerInputProjection struct {
	schema json.RawMessage
	digest string
}

type ComputerForwarder interface {
	ResolveComputer(context.Context, Scope, Descriptor, CallRequest) (remoteproto.ComputerID, error)
	PrepareComputer(context.Context, Scope, Descriptor, CallRequest) (ComputerCall, error)
}

// ComputerCall owns one destination and one link for the lifetime of a dispatch.
type ComputerCall interface {
	Authorize(context.Context, CallRequest) error
	Recheck(context.Context) (context.Context, error)
	Send(context.Context, CallRequest) (ToolResult, error)
}

func WithComputerForwarder(forwarder ComputerForwarder) RegistryOption {
	return func(r *RuntimeRegistry) { r.computerForwarder = forwarder }
}

type noComputerForwardingKey struct{}

func WithoutComputerForwarding(ctx context.Context) context.Context {
	return context.WithValue(ctx, noComputerForwardingKey{}, true)
}

func computerForwardingDisabled(ctx context.Context) bool {
	return ctx.Value(noComputerForwardingKey{}) != nil
}

func prepareComputerInputSchema(descriptor *Descriptor) error {
	metadata := descriptor.ExecutionMetadata()
	if sourceSelectsComputer(descriptor.ID) || descriptor.Source.Kind != SourceBuiltin ||
		(metadata.RemoteScope == "" && metadata.ComputerMode != ComputerModeSource) {
		return nil
	}
	var schema map[string]jsontext.Value
	if err := jsonv2.Unmarshal(descriptor.InputSchema, &schema); err != nil {
		return err
	}
	var properties map[string]jsontext.Value
	if raw, ok := schema["properties"]; ok {
		if err := jsonv2.Unmarshal(raw, &properties); err != nil {
			return err
		}
	}
	if properties == nil {
		properties = make(map[string]jsontext.Value)
	}
	properties[computerArgument] = jsontext.Value(`{"type":"string","minLength":1,"description":"Computer name or ID"}`)
	encoded, err := jsonv2.Marshal(properties, jsonv2.Deterministic(true))
	if err != nil {
		return err
	}
	schema["properties"] = encoded
	projected, err := jsonv2.Marshal(schema, jsonv2.Deterministic(true))
	if err != nil {
		return err
	}
	digest, err := SchemaDigest(projected)
	if err != nil {
		return err
	}
	metadata.computerInput = &computerInputProjection{schema: projected, digest: digest}
	descriptor.ToolExecutionMetadata = &metadata
	return nil
}

func splitComputerInput(req CallRequest) (CallRequest, error) {
	req.ForwardComputer = ""
	if !strings.HasPrefix(req.ToolID.String(), "compozy__") {
		return req, nil
	}
	input := bytes.TrimSpace(req.Input)
	if len(input) == 0 || input[0] != '{' {
		return req, nil
	}
	var args map[string]jsontext.Value
	if err := jsonv2.Unmarshal(input, &args); err != nil {
		return req, invalidInputError(req.ToolID, "expected an unambiguous JSON object", err)
	}
	if args["remote_caller"] != nil || args["computer_proof"] != nil {
		return req, computerCallError(
			req.ToolID,
			"remote_caller_override_forbidden",
			"Tool input cannot set the remote caller.",
			http.StatusForbidden,
		)
	}
	if req.ToolID == ToolIDComputerSetupAnswer && hasSSHSecretAnswer(args) {
		return req, computerCallError(
			req.ToolID,
			ErrorCodeSecretAnswerOperatorOnly,
			"Answer SSH secrets in the app or CLI.",
			http.StatusForbidden,
		)
	}
	// For the local proposal tool, computer is a suggestion in the card input.
	if req.ToolID == ToolIDSessionComputerMovePropose {
		return req, nil
	}
	raw, ok := args[computerArgument]
	if !ok {
		return req, nil
	}
	if err := jsonv2.Unmarshal(raw, &req.ForwardComputer); err != nil || strings.TrimSpace(req.ForwardComputer) == "" {
		return req, invalidInputError(req.ToolID, "computer must be a name or ID", err)
	}
	req.ForwardComputer = strings.TrimSpace(req.ForwardComputer)
	if req.ForwardComputer != localComputerTarget {
		if err := remoteCredentialError(req.ToolID, args); err != nil {
			return req, err
		}
	}
	delete(args, computerArgument)
	stripped, err := jsonv2.Marshal(args, jsonv2.Deterministic(true))
	req.Input = stripped
	return req, err
}

func remoteCredentialError(id ToolID, args map[string]jsontext.Value) error {
	if (id == ToolIDTerminalExec && args["credentials"] != nil) ||
		(id == ToolIDTerminalWrite && args["credential"] != nil) {
		return computerCallError(
			id,
			"credential_remote_unsupported",
			"Run the session on the computer that needs the credential.",
			http.StatusBadRequest,
		)
	}
	return nil
}

func hasSSHSecretAnswer(args map[string]jsontext.Value) bool {
	if _, found := args["value"]; found {
		return true
	}
	var kind string
	return jsonv2.Unmarshal(args["kind"], &kind) == nil && kind == "secret"
}

func computerCallError(id ToolID, code ErrorCode, message string, status int) *ToolError {
	err := NewToolError(code, id, message, nil)
	err.PublicMessage, err.HTTPStatus = message, status
	return err
}

func (r *RuntimeRegistry) prepareComputerDispatch(
	ctx context.Context,
	scope Scope,
	target *dispatchTarget,
	req *CallRequest,
	started time.Time,
) error {
	if req.ForwardComputer == "" {
		return nil
	}
	if err := checkComputerForwardable(ctx, target.descriptor, *req); err != nil {
		return r.failDispatch(ctx, target, *req, started, err, ToolCallDenied)
	}
	if err := r.ensureDispatchTargetCallable(ctx, target, *req, started); err != nil {
		return err
	}
	if scope.RemoteCaller != nil && req.ForwardComputer != localComputerTarget {
		return r.failDispatch(
			ctx,
			target,
			*req,
			started,
			computerCallError(
				req.ToolID,
				ErrorCodeNotForwardable,
				"A remote call cannot cross a second link.",
				http.StatusBadRequest,
			),
			ToolCallDenied,
		)
	}
	wasAuto := sourceSelectsComputer(req.ToolID) && req.ForwardComputer == automaticComputerTarget
	if err := r.resolveComputerCall(ctx, scope, target.descriptor, req); err != nil {
		return r.failDispatch(ctx, target, *req, started, err, ToolCallDenied)
	}
	target.legacyAuto = wasAuto && req.ForwardComputer != ""
	if req.ForwardComputer != "" && req.ToolID != ToolIDSubagentDelegate {
		call, err := r.computerForwarder.PrepareComputer(ctx, scope, target.descriptor, *req)
		if err != nil {
			return r.failDispatch(ctx, target, *req, started, err, ToolCallDenied)
		}
		target.computer = call
	}
	return nil
}

func checkComputerForwardable(ctx context.Context, desc Descriptor, req CallRequest) error {
	if req.ForwardComputer == localComputerTarget {
		return nil
	}
	if computerForwardingDisabled(ctx) || desc.Source.Kind != SourceBuiltin ||
		(!sourceSelectsComputer(req.ToolID) && desc.ExecutionMetadata().ComputerMode != ComputerModeSource &&
			desc.ExecutionMetadata().RemoteScope == "") {
		return computerCallError(
			req.ToolID,
			ErrorCodeNotForwardable,
			fmt.Sprintf("%s can't run on another computer.", req.ToolID),
			http.StatusBadRequest,
		)
	}
	return nil
}

func (r *RuntimeRegistry) resolveComputerCall(
	ctx context.Context,
	scope Scope,
	desc Descriptor,
	req *CallRequest,
) error {
	if sourceSelectsComputer(req.ToolID) {
		return r.bindSourceComputer(ctx, scope, desc, req)
	}
	if req.ForwardComputer == localComputerTarget {
		req.ForwardComputer = ""
		return nil
	}
	if r.computerForwarder == nil {
		return computerCallError(
			req.ToolID,
			ErrorCodeUnavailable,
			"Computer forwarding is unavailable.",
			http.StatusServiceUnavailable,
		)
	}
	target, err := r.computerForwarder.ResolveComputer(ctx, scope, desc, *req)
	if err == nil {
		req.ForwardComputer = string(target)
	}
	return err
}

func (r *RuntimeRegistry) bindSourceComputer(
	ctx context.Context,
	scope Scope,
	desc Descriptor,
	req *CallRequest,
) error {
	selector := req.ForwardComputer
	if selector != localComputerTarget {
		if r.computerForwarder != nil {
			id, err := r.computerForwarder.ResolveComputer(ctx, scope, desc, *req)
			if err != nil {
				return err
			}
			selector = string(id)
		} else if selector != automaticComputerTarget {
			return computerCallError(
				req.ToolID,
				ErrorCodeUnavailable,
				"Computer forwarding is unavailable.",
				http.StatusServiceUnavailable,
			)
		}
	}
	req.ForwardComputer = ""
	if selector != automaticComputerTarget && selector != localComputerTarget {
		req.ForwardComputer = selector
	}
	var err error
	req.Input, err = InputWithComputer(req.Input, selector)
	return err
}

// BindComputerApprovalInput binds approval to the same destination used by dispatch.
func (r *RuntimeRegistry) BindComputerApprovalInput(
	ctx context.Context, scope Scope, desc Descriptor, input json.RawMessage,
) (json.RawMessage, bool, error) {
	req, err := splitComputerInput(CallRequest{ToolID: desc.ID, Input: input})
	if err != nil || req.ForwardComputer == "" {
		return input, false, err
	}
	if err := checkComputerForwardable(ctx, desc, req); err != nil {
		return nil, false, err
	}
	if err := r.resolveComputerCall(ctx, scope, desc, &req); err != nil {
		return nil, false, err
	}
	if req.ForwardComputer == "" {
		return req.Input, false, nil
	}
	bound, err := InputWithComputer(req.Input, req.ForwardComputer)
	return bound, true, err
}

func (r *RuntimeRegistry) authorizeDispatchInput(
	ctx context.Context,
	scope Scope,
	desc Descriptor,
	req CallRequest,
) error {
	if req.ForwardComputer == "" {
		return r.authorizeBoundCallInput(ctx, scope, desc, req)
	}
	if req.ToolID == ToolIDTerminalExec || req.ToolID == ToolIDTerminalWrite {
		var args map[string]jsontext.Value
		if err := jsonv2.Unmarshal(req.Input, &args); err != nil {
			return invalidInputError(req.ToolID, "expected an unambiguous JSON object", err)
		}
		if err := remoteCredentialError(req.ToolID, args); err != nil {
			return err
		}
	}
	inner, err := splitComputerInput(req)
	if err != nil {
		return err
	}
	if inner.ForwardComputer != "" &&
		(!sourceSelectsComputer(req.ToolID) || inner.ForwardComputer != req.ForwardComputer) {
		return changedComputerError(req.ToolID)
	}
	return nil
}

func (r *RuntimeRegistry) invokeComputerCall(
	ctx context.Context, scope Scope, target *dispatchTarget, req CallRequest, started time.Time,
) (ToolResult, error) {
	id := remoteproto.ComputerID(req.ForwardComputer)
	result, err := target.computer.Send(ctx, req)
	req.operation.observeBackend(result, err)
	if contextError := contextErr(ctx, req.ToolID); contextError != nil && !req.operation.hasAnswer() {
		err = contextError
	}
	if target.audit != nil {
		target.audit.semanticError = bytes.Equal(result.Metadata["is_error"], []byte("true"))
	}
	if err != nil {
		return ToolResult{}, r.failDispatch(
			ctx,
			target,
			req,
			started,
			r.runPostErrorHook(ctx, scope, target, req, err),
			ToolCallFailed,
		)
	}
	result.ComputerID = id
	if callScopeAccessFrom(ctx).outsideCallerScope() {
		// The destination sees operator authority, so only the source can redact for its agent.
		result = redactOutsideScopeResult(result)
		if err := refreshResultEnvelopeBytes(&result); err != nil {
			return ToolResult{}, r.failDispatch(ctx, target, req, started, err, ToolCallFailed)
		}
	}
	if err := req.operation.recordResult(result, bytes.Equal(result.Metadata["is_error"], []byte("true"))); err != nil {
		return ToolResult{}, err
	}
	if err := contextErr(ctx, req.ToolID); err != nil {
		return ToolResult{}, r.failDispatch(
			ctx,
			target,
			req,
			started,
			r.runPostErrorHook(ctx, scope, target, req, err),
			ToolCallFailed,
		)
	}
	if err := r.emit(
		ctx,
		target,
		req,
		ToolCallCompleted,
		ToolEventData{StartedAt: started, Result: result},
	); err != nil {
		return ToolResult{}, err
	}
	return result, nil
}

func InputWithComputer(input json.RawMessage, computer string) (json.RawMessage, error) {
	var args map[string]jsontext.Value
	if err := jsonv2.Unmarshal(input, &args); err != nil {
		return nil, fmt.Errorf("computer tool input must be an object: %w", err)
	}
	if args == nil {
		return nil, fmt.Errorf("computer tool input must be an object")
	}
	encoded, err := jsonv2.Marshal(computer)
	if err != nil {
		return nil, err
	}
	args[computerArgument] = encoded
	return jsonv2.Marshal(args, jsonv2.Deterministic(true))
}

// RequireRemoteTerminalWorkspace prevents an implicit local workspace from reaching another computer.
func RequireRemoteTerminalWorkspace(id ToolID, raw json.RawMessage) error {
	switch id {
	case ToolIDTerminalExec, ToolIDTerminalOpen, ToolIDTerminalList:
		var input struct {
			Workspace string `json:"workspace"`
		}
		if err := jsonv2.Unmarshal(raw, &input); err != nil || strings.TrimSpace(input.Workspace) == "" {
			return computerCallError(
				id,
				ErrorCodeInvalidInput,
				"workspace is required on another computer. List them with compozy__workspace_list and the same computer.",
				http.StatusBadRequest,
			)
		}
	}
	return nil
}

func (t *dispatchTarget) observeResult(result *ToolResult, computer string, err error) {
	if t.legacyAuto && err == nil {
		warnLegacyAuto(result, computer)
	}
	if t.audit != nil {
		t.audit.semanticError = bytes.Equal(result.Metadata["is_error"], []byte("true"))
	}
}

// Remove this compatibility warning and the name lookup for auto in v0.10.0.
func warnLegacyAuto(result *ToolResult, id string) {
	warning := fmt.Sprintf("auto names a computer here. Use its ID %s. From v0.10.0, auto selects a computer.", id)
	result.Preview = strings.TrimSpace(result.Preview + " " + warning)
	var warnings []string
	if result.Metadata == nil {
		result.Metadata = make(map[string]json.RawMessage)
	}
	if raw := result.Metadata["warnings"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &warnings); err != nil {
			return
		}
	}
	if data, err := json.Marshal(append(warnings, warning)); err == nil {
		result.Metadata["warnings"] = data
	}
}
