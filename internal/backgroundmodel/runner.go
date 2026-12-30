package backgroundmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

var ErrInvalidResponse = errors.New("background model output does not match the schema")

type Role string

const (
	RoleActionReview Role = "action_review"
	RoleBackground   Role = "background"
)

type Request struct {
	Role         Role
	InstanceID   string
	SessionID    string
	Started      func(time.Duration)
	Selected     func(Choice)
	Prompt       string
	Schema       json.RawMessage
	Timeout      time.Duration
	OperatorTurn bool
}

type Response struct {
	JSON   json.RawMessage
	Choice Choice
}

type Runner interface {
	Run(context.Context, Request) (Response, error)
}

// Invocation binds the session and its receipt to the same account and instance.
type Invocation struct {
	Choice Choice
	// Execute can populate the negotiated ID for a provider-native default.
	ObservedModel *string
	// A prompt without a final event still returns its turn ID and timestamp.
	Execute func(context.Context, string) ([]byte, acp.AgentEvent, error)
	Charge  func(context.Context, acp.AgentEvent) error
}

type Prepare func(context.Context, Request) (Invocation, error)

type runner struct {
	prepare Prepare
	idle    chan struct{}
}

func New(prepare Prepare) Runner {
	return &runner{prepare: prepare, idle: make(chan struct{}, 2)}
}

func (req Request) valid() bool {
	hasTarget := strings.TrimSpace(req.InstanceID) != "" ||
		(req.Role == RoleActionReview && strings.TrimSpace(req.SessionID) != "")
	return (req.Role == RoleActionReview || req.Role == RoleBackground) &&
		hasTarget && strings.TrimSpace(req.Prompt) != "" && req.Timeout > 0
}

func (r *runner) Run(ctx context.Context, req Request) (Response, error) {
	if !req.valid() {
		return Response{}, errors.New("invalid background model request")
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()
	schema, err := compileSchema(req.Schema)
	if err != nil {
		return Response{}, err
	}
	if req.Role == RoleBackground && !req.OperatorTurn {
		select {
		case r.idle <- struct{}{}:
			defer func() { <-r.idle }()
		case <-ctx.Done():
			return Response{}, ctx.Err()
		}
	}
	call, err := r.prepare(ctx, req)
	if err != nil {
		return Response{}, err
	}
	if req.Selected != nil {
		req.Selected(call.Choice)
	}
	selected := Response{Choice: call.Choice}
	if call.Execute == nil || call.Charge == nil {
		return selected, errors.New("background model requires a session and usage accounting")
	}
	prompt := req.Prompt + "\n\nReturn only JSON that conforms to this schema.\n" + string(req.Schema)
	raw, terminal, runErr := call.Execute(ctx, prompt)
	if selected.Choice.Model == "" && call.ObservedModel != nil {
		selected.Choice.Model = strings.TrimSpace(*call.ObservedModel)
	}
	// The provider charges even for an invalid answer. Finish accounting after cancellation.
	interrupted := runErr != nil && terminal.Type == "" && terminal.TurnID != ""
	if interrupted {
		terminal = terminal.WithDailyBudgetUsageEvidence(false, true)
	}
	if terminal.Type == acp.EventTypeDone || interrupted {
		chargeCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		runErr = errors.Join(runErr, call.Charge(chargeCtx, terminal))
	} else if runErr == nil {
		return selected, errors.New("background model ended without a completion")
	}
	return finishResponse(ctx, selected, runErr, raw, schema)
}

func finishResponse(
	ctx context.Context,
	selected Response,
	runErr error,
	raw []byte,
	schema *jsonschema.Schema,
) (Response, error) {
	if runErr != nil {
		return selected, runErr
	}
	if err := ctx.Err(); err != nil {
		return selected, err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil || !jsontext.Value(raw).IsValid() || schema.Validate(value) != nil {
		return selected, ErrInvalidResponse
	}
	selected.JSON = raw
	return selected, nil
}

func compileSchema(raw []byte) (*jsonschema.Schema, error) {
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil || !jsontext.Value(raw).IsValid() {
		return nil, errors.New("invalid background model schema")
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	const resource = "urn:compozy:background-output"
	if err := compiler.AddResource(resource, value); err != nil {
		return nil, fmt.Errorf("register background model schema: %w", err)
	}
	schema, err := compiler.Compile(resource)
	if err != nil {
		return nil, fmt.Errorf("compile background model schema: %w", err)
	}
	return schema, nil
}
