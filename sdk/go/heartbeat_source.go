package compozysdk

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
)

var heartbeatSourceKindPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// CapabilityProvideHeartbeatSource advertises a source that supplies check-in items.
const CapabilityProvideHeartbeatSource = "heartbeat.source"

// ExtensionServiceMethodHeartbeatSourcePoll identifies a poll from the daemon.
const ExtensionServiceMethodHeartbeatSourcePoll = "heartbeat/source_poll"

// HeartbeatSourceKind describes a source kind and its parameter schema.
type HeartbeatSourceKind = contracts.HeartbeatSourceKind

// HeartbeatSourceLimits bounds the work of one poll.
type HeartbeatSourceLimits = contracts.HeartbeatSourceLimits

// WorkspaceRef identifies the workspace of a check-in source.
type WorkspaceRef = contracts.HeartbeatSourceWorkspaceRef

// HeartbeatSourceRequest carries the source configuration and previous poll state.
type HeartbeatSourceRequest = contracts.HeartbeatSourceRequest

// HeartbeatSourceItem identifies one open or resolved item.
type HeartbeatSourceItem = contracts.HeartbeatSourceItem

// HeartbeatSourceResult returns items and the state for the next poll.
type HeartbeatSourceResult = contracts.HeartbeatSourceResult

// Status values of a HeartbeatSourceItem. An empty status means open.
const (
	// HeartbeatSourceItemOpen indicates an item that still needs attention.
	HeartbeatSourceItemOpen = "open"
	// HeartbeatSourceItemResolved indicates an item that no longer needs attention.
	HeartbeatSourceItemResolved = "resolved"
)

type registeredHeartbeatSource struct {
	descriptor HeartbeatSourceKind
	handler    func(context.Context, HeartbeatSourceRequest) (HeartbeatSourceResult, error)
}

// HeartbeatSource registers a poll handler for one kind before initialization.
func (e *Extension) HeartbeatSource(
	kind string,
	options HeartbeatSourceKind,
	handler func(context.Context, HeartbeatSourceRequest) (HeartbeatSourceResult, error),
) error {
	if e == nil {
		return NewInternalError("An extension is required.")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.initialized {
		return NewInvalidParamsError("Register heartbeat sources before initialization.", nil)
	}
	if !heartbeatSourceKindPattern.MatchString(kind) {
		return NewInvalidParamsError("Use letters, digits, underscores or hyphens for the source kind.", nil)
	}
	if handler == nil {
		return NewInvalidParamsError("A heartbeat source handler is required.", nil)
	}
	if _, ok := e.heartbeatHandlers[kind]; ok {
		return NewInvalidParamsError("heartbeat source already registered", nil)
	}
	if _, ok := e.handlers[ExtensionServiceMethodHeartbeatSourcePoll]; ok {
		return NewInvalidParamsError("heartbeat/source_poll is reserved", nil)
	}
	options.Kind = kind
	options.ParamsSchema = cloneRawMessage(options.ParamsSchema)
	e.heartbeatHandlers[kind] = registeredHeartbeatSource{options, handler}
	e.definition.Capabilities.Provides = normalizeStrings(
		append(e.definition.Capabilities.Provides, CapabilityProvideHeartbeatSource),
	)
	e.transport.Handle(ExtensionServiceMethodHeartbeatSourcePoll, e.dispatch)
	return nil
}
func (e *Extension) heartbeatSourceKindsLocked() []HeartbeatSourceKind {
	out := make([]HeartbeatSourceKind, 0, len(e.heartbeatHandlers))
	for _, h := range e.heartbeatHandlers {
		d := h.descriptor
		d.ParamsSchema = cloneRawMessage(d.ParamsSchema)
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b HeartbeatSourceKind) int { return cmp.Compare(a.Kind, b.Kind) })
	return out
}

func (e *Extension) handleHeartbeatSourcePoll(
	ctx context.Context,
	params json.RawMessage,
) (HeartbeatSourceResult, error) {
	var req HeartbeatSourceRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return HeartbeatSourceResult{}, NewInvalidParamsError(err.Error(), nil)
	}
	e.mu.RLock()
	h, ok := e.heartbeatHandlers[req.Kind]
	e.mu.RUnlock()
	if !ok {
		return HeartbeatSourceResult{}, NewInvalidParamsError("heartbeat source kind is not registered", nil)
	}
	return h.handler(ctx, req)
}
