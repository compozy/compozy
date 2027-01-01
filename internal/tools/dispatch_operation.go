package tools

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"uuid"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/redact"
)

type operationCall struct {
	store              operations.Recorder
	op                 operations.Operation
	read, effect       bool
	registry           Registry
	computer           string
	scope              Scope
	started            time.Time
	proof, input       json.RawMessage
	answer             *ToolResult
	answered, semantic bool
	backendErr         error
}

func operationServer(d Descriptor, computer string) string {
	return fmt.Sprintf(
		"%s/%s/%s/%s/%s/%s",
		d.Source.Kind,
		d.Source.Scope,
		d.Source.ProfileID,
		d.Source.WorkspaceID,
		computer,
		cmp.Or(d.Source.RawServerName, d.Backend.MCPServer, d.Backend.ExtensionID, d.Source.Owner),
	)
}

// BindOperation takes the input after binding and policy hooks. The generated key is absent from its digest.
func (req *CallRequest) BindOperation(
	ctx context.Context,
	store operations.Recorder,
	op operations.Operation,
	d Descriptor,
	read, effect bool,
	registry Registry,
	scope Scope,
) error {
	op.Server = operationServer(d, req.ForwardComputer)
	if !isDesktopAppTool(req.ToolID) {
		op.Account, op.Target, op.Content = operations.Facts(req.Input)
	}
	metadata := d.ExecutionMetadata()
	op.KeyPath = metadata.IdempotencyKey
	op.RepeatUpdate = operations.RepeatableUpdate(
		cmp.Or(d.Source.RawToolName, op.ToolID),
		metadata.Idempotent,
	)
	if effect {
		digest, err := operations.EffectDigest(op.InstanceID, op.ToolID, op.Server, op.Account, req.Input)
		if err != nil {
			return err
		}
		op.EffectDigest = digest
		if op.KeyPath != "" {
			_, op.RepeatKey, err = operations.BindKey(req.Input, op.KeyPath, uuid.NewV4().String())
			if err != nil {
				return invalidInputError(req.ToolID, "The idempotency key is invalid.", err)
			}
		}
	}
	bound := &operationCall{store: store, op: op, read: read, effect: effect, registry: registry, scope: scope}
	bound.computer = req.ForwardComputer
	req.operation = bound
	if effect {
		active, err := store.Active(ctx, op.EffectDigest)
		if err != nil {
			return err
		}
		if active.ID != "" && !op.CanRepeat(active) {
			return bound.uncertain(ctx, active)
		}
	}
	return nil
}

func (c *operationCall) uncertain(ctx context.Context, op operations.Operation) *ToolError {
	message := fmt.Sprintf(
		"The result of operation %s is unknown. Check its result before you repeat this action.",
		op.ID,
	)
	if tool := c.readTool(ctx, op); tool != "" {
		message += " Read the current state with " + tool + "."
	}
	err := NewToolError(ErrorCodeOperationUncertain, ToolID(op.ToolID), message, operations.ErrUncertain)
	err.HTTPStatus = 409
	err.PublicMessage = message
	var partial ToolResult
	if len(op.Receipt) > 0 && json.Unmarshal(op.Receipt, &partial) == nil {
		return err.WithPartialResult(partial)
	}
	return err
}

func (c *operationCall) readTool(ctx context.Context, op operations.Operation) string {
	if c.registry == nil {
		return ""
	}
	views, err := c.registry.List(ctx, c.scope)
	if err != nil {
		return ""
	}
	for i := range views {
		view := &views[i]
		if view.Decision.Callable && AccessOf(view.Descriptor) == AccessRead &&
			operationServer(view.Descriptor, c.computer) == op.Server {
			if c.computer != "" && checkComputerForwardable(ctx, view.Descriptor, CallRequest{
				ToolID: view.Descriptor.ID, ForwardComputer: c.computer,
			}) != nil {
				continue
			}
			return string(view.Descriptor.ID)
		}
	}
	return ""
}

func (c *operationCall) begin(ctx context.Context, req *CallRequest, d Descriptor) (*ToolResult, error) {
	if !c.effect {
		c.started = time.Now().UTC()
		return nil, nil
	}
	original := c.op
	original.ReadTool = c.readTool(ctx, original)
	prior, err := c.store.Prepare(ctx, original)
	if errors.Is(err, operations.ErrUncertain) {
		return nil, c.uncertain(ctx, prior)
	}
	if err != nil {
		return nil, err
	}
	if prior.State == operations.Confirmed {
		return operationResult(prior)
	}
	c.op = prior
	if prior.KeyPath != "" {
		req.Input, _, err = operations.BindKey(req.Input, prior.KeyPath, prior.RepeatKey)
		if err == nil {
			err = validateCallInput(d, req.Input)
		}
		if err != nil {
			if prior.State == operations.Prepared {
				err = c.failPrepared(ctx, err)
			}
			return nil, err
		}
	}
	c.input = bytes.Clone(req.Input)
	mark := func() error {
		if prior.State == operations.Uncertain {
			original.ID = prior.ID
			original.SentAt = prior.SentAt
			return c.store.Reclaim(ctx, original)
		}
		return c.store.MarkSent(ctx, prior.ID)
	}
	if req.replay != nil {
		err = req.replay.claim(ctx, mark)
	} else {
		err = mark()
	}
	if errors.Is(err, operations.ErrConfirmed) {
		completed, loadErr := c.store.Get(ctx, prior.ID)
		if loadErr != nil {
			return nil, loadErr
		}
		return operationResult(completed)
	}
	if errors.Is(err, operations.ErrUncertain) {
		if active, lookupErr := c.store.Active(ctx, prior.EffectDigest); lookupErr == nil && active.ID != "" {
			prior = active
		}
		return nil, c.uncertain(ctx, prior)
	}
	if err != nil {
		if prior.State == operations.Prepared {
			err = c.failPrepared(ctx, err)
		}
		return nil, err
	}
	c.op.SessionID = original.SessionID
	c.op.ApprovalID = original.ApprovalID
	c.started = time.Now().UTC()
	return nil, nil
}

func (c *operationCall) failPrepared(ctx context.Context, cause error) error {
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return errors.Join(
		cause,
		c.store.Finish(finish, c.op.ID, operations.Receipt{State: operations.Failed, BeforeSend: true}),
	)
}

func operationResult(op operations.Operation) (*ToolResult, error) {
	var result ToolResult
	if err := json.Unmarshal(op.Receipt, &result); err != nil {
		return nil, err
	}
	result.CachedOperation = true
	return &result, nil
}

func (c *operationCall) finish(ctx context.Context, result ToolResult, callErr error) (ToolResult, error) {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	semanticError := bytes.Equal(result.Metadata["is_error"], []byte("true"))
	if c.read && callErr == nil && !semanticError && len(c.proof) > 0 {
		if err := c.store.RecordRead(finishCtx, operations.Read{
			InstanceID: c.op.InstanceID,
			SessionID:  c.op.SessionID,
			ToolID:     c.op.ToolID,
			Server:     c.op.Server,
			Account:    c.op.Account,
			StartedAt:  c.started,
			Result:     c.proof,
		}); err != nil && !c.effect {
			return ToolResult{}, err
		}
	}
	if !c.effect {
		return result, callErr
	}
	return c.finishEffect(finishCtx, result, callErr, semanticError)
}

// DefiniteToolFailure identifies an RPC error reply or a failure before the request left the adapter.
// The underlying error retains its code and any partial receipt.
func DefiniteToolFailure(err error) error {
	if err == nil {
		return nil
	}
	return &definiteToolFailure{err}
}

type definiteToolFailure struct{ error }

func (e *definiteToolFailure) Unwrap() error { return e.error }

func (c *operationCall) observeBackend(result ToolResult, err error) {
	if c == nil || !c.effect {
		return
	}
	c.backendErr = err
	c.answered = err == nil
	c.semantic = bytes.Equal(result.Metadata["is_error"], []byte("true"))
}

// Preserve a backend answer until the dispatcher records a sanitized receipt.
func (c *operationCall) hasAnswer() bool { return c != nil && c.answered }

func definiteOperationFailure(err error) bool {
	if _, ok := errors.AsType[*definiteToolFailure](err); ok {
		return true
	}
	if errors.Is(err, ErrToolInvalidInput) || errors.Is(err, ErrToolUnavailable) {
		return true
	}
	if toolErr, ok := errors.AsType[*ToolError](err); ok {
		if toolErr.Code == ErrorCodeTimedOut || toolErr.Code == ErrorCodeCanceled {
			return false
		}
		if toolErr.PartialResult != nil {
			return true
		}
		switch toolErr.Code {
		case ErrorCodeInvalidInput, ErrorCodeUnavailable, ErrorCodeNotFound, ErrorCodeConflict, ErrorCodeDenied:
			return true
		}
	}
	return false
}

func (c *operationCall) finishEffect(
	ctx context.Context, result ToolResult, callErr error, semantic bool,
) (ToolResult, error) {
	receipt := c.effectReceipt(result, callErr)
	desktop := isDesktopAppTool(ToolID(c.op.ToolID))
	if desktop && c.answered {
		// Preserve the effect without keeping a window title, image or accessibility tree.
		receipt = ToolResult{Preview: receipt.Preview}
	}
	if c.answered {
		semantic = c.semantic
	}
	data, encodeErr := json.Marshal(receipt)
	state := c.effectState(semantic, callErr, data)
	var interruption struct {
		Committed bool `json:"effect_may_have_committed"`
	}
	if desktop && !c.answered && json.Unmarshal(receipt.Structured, &interruption) == nil && interruption.Committed {
		state = operations.Uncertain
	}
	// A rejected retry must not replace the original proof with an echoed ID.
	if state == operations.Uncertain && operations.PartialEffect(data) && !operations.PartialEffectFor(data, c.input) {
		data = c.op.Receipt
	}
	if encodeErr != nil {
		data = nil
		callErr = errors.Join(callErr, encodeErr)
	} else {
		data = redact.ProcessEngine().RedactJSONEverywhere(data)
	}
	if state == operations.Uncertain {
		c.op.Receipt = data
		if !interruption.Committed {
			callErr = c.uncertain(ctx, c.op)
		}
	}
	if c.op.ApprovalID != "" {
		return c.approvedReceipt(data, state, callErr)
	}
	if err := c.store.Finish(ctx, c.op.ID, operations.Receipt{State: state, Result: data}); err != nil {
		return ToolResult{}, errors.Join(c.uncertain(ctx, c.op), err)
	}
	return result, callErr
}

// The coordinator commits this redacted receipt and the approval in one transaction.
func (c *operationCall) approvedReceipt(
	data json.RawMessage, state operations.State, callErr error,
) (ToolResult, error) {
	var result ToolResult
	if len(data) != 0 {
		if err := json.Unmarshal(data, &result); err != nil {
			callErr = errors.Join(callErr, err)
		}
	}
	switch {
	case state == operations.Uncertain:
		return result, &approvalOutcomeError{callErr, ApprovalUncertain}
	case state == operations.Confirmed && callErr != nil:
		return result, &approvalOutcomeError{callErr, ApprovalCompleted}
	case state == operations.Failed && callErr == nil:
		message := result.Preview
		if message == "" && len(result.Content) > 0 {
			message = result.Content[0].Text
		}
		return result, NewToolError(ErrorCodeBackendFailed, ToolID(c.op.ToolID), message, ErrToolBackendFailed)
	default:
		return result, callErr
	}
}

// Only a claimed operation can change its own approval to uncertain. A refused twin failed admission.
type approvalOutcomeError struct {
	error
	status ApprovalExecutionStatus
}

func (e *approvalOutcomeError) Unwrap() error { return e.error }

func (c *operationCall) effectState(semantic bool, err error, data json.RawMessage) operations.State {
	switch {
	case c.answered && semantic && c.answer == nil:
		return operations.Uncertain
	case semantic, !c.answered && definiteOperationFailure(cmp.Or(c.backendErr, err)):
		// A definite retry failure says nothing about the first send. Keep its
		// operation and repeat key until a receipt or the person settles it.
		if c.op.State == operations.Uncertain || operations.PartialEffectFor(data, c.input) {
			return operations.Uncertain
		}
		return operations.Failed
	case !c.answered && err != nil:
		return operations.Uncertain
	default:
		return operations.Confirmed
	}
}

func (c *operationCall) effectReceipt(result ToolResult, callErr error) ToolResult {
	if c.answered && (callErr != nil || c.semantic) {
		// A failed sanitizer cannot supply a receipt. Never keep the raw backend answer.
		if c.answer == nil {
			return ToolResult{}
		}
		return *c.answer
	}
	if !c.answered {
		if partial, ok := partialResultFromError(cmp.Or(c.backendErr, callErr)); ok {
			return partial
		}
	}
	return result
}
