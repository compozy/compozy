package sessionpanel

import (
	"context"
	"encoding/json"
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
)

type PanelActionRequest struct {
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
}

type actionCallKey struct {
	panelKey
	id string
}

type actionCall struct {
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
	for i, old := range history {
		if old.id != id {
			continue
		}
		if !reflect.DeepEqual(old.bindings, bindings) {
			return invalidInput("revision already serves different action bindings")
		}
		history = slices.Delete(history, i, i+1)
		break
	}
	s.history[key] = append(history, revision{id: id, bindings: bindings, served: now})
	return nil
}

func (s *Service) pruneLocked(now time.Time) {
	for key, history := range s.history {
		old := 0
		for i, revision := range history {
			age := now.Sub(revision.served)
			if age < idleRetention && (len(history)-i <= recentRevisions || age < minRevisionAge) {
				break
			}
			old++
		}
		if old == len(history) {
			delete(s.history, key)
			continue
		}
		s.history[key] = slices.Delete(history, 0, old)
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
	call, tool, input, err := s.beginAction(key, item, request)
	if err != nil {
		return PanelActionResponse{}, err
	}
	if tool == "" {
		select {
		case <-call.done:
			return call.result, call.err
		case <-ctx.Done():
			return PanelActionResponse{}, ctx.Err()
		}
	}
	result, err := s.call(ctx, scope, tool, input, true)
	s.mu.Lock()
	call.result, call.err, call.finished = PanelActionResponse{Result: result}, err, s.now()
	close(call.done)
	s.mu.Unlock()
	return call.result, call.err
}

func (s *Service) beginAction(
	key panelKey, item Contribution, request PanelActionRequest,
) (*actionCall, string, json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	key = key.storageKey()
	callKey := actionCallKey{key, request.IdempotencyKey}
	if existing := s.calls[callKey]; existing != nil {
		return existing, "", nil, nil
	}
	if !item.Healthy {
		return nil, "", nil, unavailable(item.Extension)
	}
	var bound binding
	for _, entry := range s.history[key] {
		if entry.id == request.Revision {
			bound = entry.bindings[request.ActionID]
			break
		}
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
	call := &actionCall{done: make(chan struct{})}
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
