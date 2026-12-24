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

const CapabilityProvideHeartbeatSource = "heartbeat.source"
const ExtensionServiceMethodHeartbeatSourcePoll = "heartbeat/source_poll"

type HeartbeatSourceKind = contracts.HeartbeatSourceKind
type HeartbeatSourceLimits = contracts.HeartbeatSourceLimits
type WorkspaceRef = contracts.HeartbeatSourceWorkspaceRef
type HeartbeatSourceRequest = contracts.HeartbeatSourceRequest
type HeartbeatSourceItem = contracts.HeartbeatSourceItem
type HeartbeatSourceResult = contracts.HeartbeatSourceResult

// Status values of a HeartbeatSourceItem. An empty status means open.
const (
	HeartbeatSourceItemOpen     = "open"
	HeartbeatSourceItemResolved = "resolved"
)

type registeredHeartbeatSource struct {
	descriptor HeartbeatSourceKind
	handler    func(context.Context, HeartbeatSourceRequest) (HeartbeatSourceResult, error)
}

func (e *Extension) HeartbeatSource(
	kind string,
	options HeartbeatSourceKind,
	handler func(context.Context, HeartbeatSourceRequest) (HeartbeatSourceResult, error),
) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.initialized || !heartbeatSourceKindPattern.MatchString(kind) || handler == nil {
		return NewInvalidParamsError("invalid heartbeat source registration", nil)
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
