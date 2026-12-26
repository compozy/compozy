package compozysdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// HookOptions limits an event handler to an optional profile.
type HookOptions struct {
	Profile string
}

// HookHandler receives one JSON payload and returns an event patch or nil.
type HookHandler func(context.Context, json.RawMessage) (any, error)

// Hook registers a one-shot handler. The generated executor selects it with --hook.
func (e *Extension) Hook(event contracts.HookEvent, options HookOptions, handler HookHandler) error {
	if e == nil {
		return NewInternalError("extension is required")
	}
	event = contracts.HookEvent(strings.TrimSpace(string(event)))
	if event == "" || handler == nil {
		return NewInvalidParamsError("hook event and handler are required", nil)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.initialized {
		return NewInvalidParamsError("extension registration is closed after initialize", nil)
	}
	if e.hookHandlers[event] != nil {
		return NewInvalidParamsError("duplicate hook for "+string(event), nil)
	}
	e.hookHandlers[event] = handler
	profile := strings.TrimSpace(options.Profile)
	for i, item := range e.definition.SupportedHookEvents {
		if item.Event == event && strings.TrimSpace(item.Profile) == profile {
			e.definition.SupportedHookEvents[i].Handler = true
			return nil
		}
	}
	e.definition.SupportedHookEvents = append(e.definition.SupportedHookEvents, DescribeHookEvent{
		Event: event, Profile: profile, Handler: true,
	})
	return nil
}

func (e *Extension) runHook(ctx context.Context, event string, input io.Reader, output io.Writer) error {
	e.mu.RLock()
	handler := e.hookHandlers[contracts.HookEvent(event)]
	e.mu.RUnlock()
	if handler == nil {
		return fmt.Errorf("no hook handler for %q", event)
	}
	decoder := json.NewDecoder(input)
	var payload json.RawMessage
	if err := decoder.Decode(&payload); err != nil {
		return fmt.Errorf("read hook payload: %w", err)
	}
	if payload[0] != '{' || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		return errors.New("the hook requires one JSON object")
	}
	patch, err := handler(ctx, payload)
	if err != nil {
		return fmt.Errorf("handle hook %q: %w", event, err)
	}
	if patch == nil {
		patch = struct{}{}
	}
	return json.NewEncoder(output).Encode(patch)
}
