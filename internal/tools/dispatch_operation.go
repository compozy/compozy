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
	store        operations.Recorder
	op           operations.Operation
	read, effect bool
	registry     Registry
	scope        Scope
	started      time.Time
	proof        json.RawMessage
	errorAnswer  *ToolResult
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
	op.Account, op.Target, op.Content = operations.Facts(req.Input)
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
			operationServer(view.Descriptor, "") == op.Server {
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
	if partial, ok := partialResultFromError(callErr); ok {
		result = partial
	}
	if c.errorAnswer != nil {
		semanticError = true
		result = *c.errorAnswer
	}
	data, encodeErr := json.Marshal(result)
	state := operations.Confirmed
	switch {
	case encodeErr != nil:
		state = operations.Uncertain
	case semanticError, errors.Is(callErr, ErrToolInvalidInput), errors.Is(callErr, ErrToolUnavailable):
		state = operations.Failed
		if operations.PartialEffect(data) {
			state = operations.Uncertain
		}
	case callErr != nil:
		state = operations.Uncertain
	}
	if encodeErr == nil {
		data = redact.ProcessEngine().RedactJSONEverywhere(data)
	}
	if c.op.ApprovalID == "" {
		if err := c.store.Finish(finishCtx, c.op.ID, operations.Receipt{State: state, Result: data}); err != nil {
			return ToolResult{}, errors.Join(c.uncertain(finishCtx, c.op), err)
		}
	}
	if state == operations.Uncertain {
		c.op.Receipt = data
		return result, c.uncertain(finishCtx, c.op)
	}
	if state == operations.Failed && c.op.ApprovalID != "" {
		return result, ErrToolBackendFailed
	}
	return result, callErr
}
