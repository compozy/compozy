package sessionpanel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	minRevisionAge  = time.Minute
	idleRetention   = 5 * time.Minute
	recentRevisions = 8
	actionTimeout   = 2 * time.Minute
)

type PanelActionRequest struct {
	LocalOperator  bool                       `json:"-"`
	Revision       string                     `json:"revision"`
	ActionID       string                     `json:"action_id"`
	Fields         map[string]json.RawMessage `json:"fields,omitempty"`
	Confirmed      bool                       `json:"confirmed,omitzero"`
	IdempotencyKey string                     `json:"idempotency_key"`
}

type PanelActionResponse struct {
	Result toolspkg.ToolResult `json:"result"`
}

type revision struct {
	id       string
	bindings map[string]binding
	served   time.Time
	retained bool
}

type actionCallKey struct {
	operatorOnly bool
	panelKey
	id string
}

type actionCall struct {
	key      actionCallKey
	done     chan struct{}
	result   PanelActionResponse
	err      error
	finished time.Time
}

func (s *Service) remember(key panelKey, id string, bindings map[string]binding) error {
	key = key.storageKey()
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	history := s.history[key]
	next := revision{id: id, bindings: bindings, served: now}
	for i, old := range history {
		if old.id != id {
			continue
		}
		if !reflect.DeepEqual(old.bindings, bindings) {
			return invalidInput("revision already serves different action bindings")
		}
		next.retained = old.retained
		history = slices.Delete(history, i, i+1)
		break
	}
	s.history[key] = append(history, next)
	return nil
}

func (s *Service) retainRevision(key panelKey, id string) func() {
	key = key.storageKey()
	s.setRevisionRetained(key, id, true)
	return func() { s.setRevisionRetained(key, id, false) }
}

func (s *Service) setRevisionRetained(key panelKey, id string, retained bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	history := s.history[key]
	for i := range history {
		if history[i].id == id {
			history[i].retained = retained
			return
		}
	}
}

func (s *Service) pruneLocked(now time.Time) {
	for key, history := range s.history {
		remaining := history[:0]
		for i, entry := range history {
			age := now.Sub(entry.served)
			if entry.retained || (age < idleRetention && (len(history)-i <= recentRevisions || age < minRevisionAge)) {
				remaining = append(remaining, entry)
			}
		}
		clear(history[len(remaining):])
		if len(remaining) == 0 {
			delete(s.history, key)
			continue
		}
		s.history[key] = remaining
	}
	for key, call := range s.calls {
		if !call.finished.IsZero() && now.Sub(call.finished) >= idleRetention {
			delete(s.calls, key)
		}
	}
}

func (s *Service) Action(
	ctx context.Context, scope Scope, panel string, request PanelActionRequest,
) (PanelActionResponse, error) {
	if strings.TrimSpace(request.IdempotencyKey) == "" || len(request.IdempotencyKey) > 128 {
		return PanelActionResponse{}, invalidInput("idempotency_key is required and must be at most 128 bytes")
	}
	key := panelKey{scope, panel}
	_, item, err := s.resolve(ctx, key)
	if err != nil {
		return PanelActionResponse{}, err
	}
	callKey := actionCallKey{panelKey: key.storageKey(), id: request.IdempotencyKey}
	call, tool, input, err := s.beginAction(callKey, item, request)
	if err != nil {
		return PanelActionResponse{}, err
	}
	if tool != "" {
		go s.runAction(context.WithoutCancel(ctx), scope, call, tool, input)
	}
	select {
	case <-call.done:
		return call.result, call.err
	case <-ctx.Done():
		return PanelActionResponse{}, ctx.Err()
	}
}

func (s *Service) runAction(
	ctx context.Context, scope Scope, call *actionCall, tool string, input json.RawMessage,
) {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	result, err := s.call(ctx, scope, tool, input, toolspkg.Scope{
		ActorKind: "human", LocalOperator: call.key.operatorOnly,
	})
	s.mu.Lock()
	call.result, call.err, call.finished = PanelActionResponse{Result: result}, err, s.now()
	if errors.Is(err, context.Canceled) {
		delete(s.calls, call.key)
	}
	close(call.done)
	s.mu.Unlock()
}

func (s *Service) beginAction(
	callKey actionCallKey, item Contribution, request PanelActionRequest,
) (*actionCall, string, json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	var bound binding
	for _, entry := range s.history[callKey.panelKey] {
		if entry.id == request.Revision {
			bound = entry.bindings[request.ActionID]
			break
		}
	}
	// A revision and the current declaration can each require local origin.
	// Never return a restricted result from the shared replay cache.
	callKey.operatorOnly = bound.operatorOnly || item.OperatorOnly[bound.action.Tool]
	if callKey.operatorOnly && !request.LocalOperator {
		return nil, "", nil, panelError(http.StatusForbidden, "tool_denied", "this action requires a local operator")
	}
	if existing := s.calls[callKey]; existing != nil {
		return existing, "", nil, nil
	}
	if !item.Healthy {
		return nil, "", nil, unavailable(item.Extension)
	}
	if bound.action.ID == "" {
		return nil, "", nil, panelError(http.StatusConflict, "action_stale", "reload the panel before retrying")
	}
	if err := item.validateBinding(bound); err != nil {
		return nil, "", nil, panelError(http.StatusForbidden, "tool_denied", err.Error())
	}
	if bound.action.Confirm != nil && !request.Confirmed {
		return nil, "", nil, panelError(http.StatusBadRequest, "confirmation_required", "confirm the action")
	}
	input, err := actionInput(bound, request.Fields)
	if err != nil {
		return nil, "", nil, err
	}
	call := &actionCall{key: callKey, done: make(chan struct{})}
	s.calls[callKey] = call
	return call, bound.action.Tool, input, nil
}

func actionInput(bound binding, fields map[string]json.RawMessage) (json.RawMessage, error) {
	input := make(map[string]json.RawMessage, len(bound.action.Input)+len(bound.fields))
	maps.Copy(input, bound.action.Input)
	for id, value := range fields {
		field, declared := bound.fields[id]
		if !declared || !validField(field, value) {
			return nil, invalidInput(fmt.Sprintf("fields.%s is undeclared or has an invalid value", id))
		}
		input[id] = value
	}
	for id, field := range bound.fields {
		if _, supplied := input[id]; supplied {
			continue
		}
		if field.Default != nil {
			input[id] = field.Default
		} else if field.Required {
			return nil, invalidInput(fmt.Sprintf("fields.%s is required", id))
		}
	}
	return json.Marshal(input)
}
