package compozysdk

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// Panel is the host-rendered session panel tree.
type Panel = contracts.Panel

// PanelSessionContext is the daemon-stamped identity and annotation of the subject session.
type PanelSessionContext = contracts.PanelSessionContext

// PanelHostCapabilities describes the protocol, blocks and updates the attached host understands.
type PanelHostCapabilities = contracts.PanelHostCapabilities

// PanelOpenRequest supplies the initial render context and a handle for subsequent pushes.
type PanelOpenRequest struct {
	ViewSession string
	Panel       string
	Session     PanelSessionContext
	Host        PanelHostCapabilities
	// HostAPI is the extension Host API, with its usual instance and permission scope.
	HostAPI *HostAPI
	Updates PanelSession
}

// Locale returns the host language for this view. Use the same language for
// subsequent updates. Hosts that do not send a locale use English.
func (r PanelOpenRequest) Locale() string {
	if slices.Contains(r.Host.Capabilities, "locale:pt-BR") {
		return "pt-BR"
	}
	return "en"
}

// PanelEvent carries the host's event and a handle scoped to this callback's response.
type PanelEvent struct {
	contracts.ViewEvent
	Name    string
	Updates PanelSession
}

// PanelHandlers implements a programmable session panel. Open is required.
type PanelHandlers struct {
	Open  func(context.Context, PanelOpenRequest) (Panel, error)
	Event func(context.Context, PanelEvent) error
	Close func(ctx context.Context, viewSession string) error
}

var panelMethods = [...]string{"view/open", "view/event", "view/close"}

var panelEvents = []string{"tab.select", "range", "filter", "search", "focus", "replay", "visibility", "resync"}

// SessionPanel registers handlers for a programmable panel declared in Resources.SessionPanels.
func (e *Extension) SessionPanel(id string, handlers PanelHandlers) error {
	if e == nil {
		return NewInternalError("extension is required")
	}
	if id == "" || strings.TrimSpace(id) != id || handlers.Open == nil {
		return NewInvalidParamsError("panel id and open handler are required", nil)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.initialized {
		return NewInvalidParamsError("extension registration is closed after initialize", nil)
	}
	view := "ext." + strings.TrimSpace(e.definition.Name) + "." + id
	if _, exists := e.panels[view]; exists {
		return NewInvalidParamsError("session panel is already registered: "+id, nil)
	}
	if e.panels == nil {
		if err := e.bindPanelMethods(); err != nil {
			return err
		}
	}
	e.panels[view] = handlers
	return nil
}

func (e *Extension) bindPanelMethods() error {
	for _, method := range panelMethods {
		if _, exists := e.handlers[method]; exists {
			return NewInvalidParamsError(method+" is already registered", nil)
		}
	}
	handlers := [...]ExtensionHandler{
		typedPanelHandler(e.openPanel),
		typedPanelHandler(e.eventPanel),
		typedPanelHandler(e.closePanel),
	}
	for i, method := range panelMethods {
		e.handlers[method] = handlers[i]
		e.transport.Handle(method, e.dispatch)
	}
	e.panels = make(map[string]PanelHandlers)
	e.panelSessions = make(map[string]*panelSessionState)
	e.definition.Capabilities.Provides = normalizeStrings(append(
		e.definition.Capabilities.Provides, CapabilityProvideViewProvider,
	))
	return nil
}

func typedPanelHandler[Request any, Response any](
	handler func(context.Context, *ExtensionContext, Request) (Response, error),
) ExtensionHandler {
	return func(ctx context.Context, extension ExtensionContext, raw json.RawMessage) (any, error) {
		var req *Request
		if err := json.Unmarshal(raw, &req); err != nil || req == nil {
			return nil, NewInvalidParamsError("invalid session panel request", nil)
		}
		return handler(ctx, &extension, *req)
	}
}

func (e *Extension) openPanel(
	ctx context.Context, extension *ExtensionContext, req contracts.ViewOpenRequest,
) (contracts.ViewFrame, error) {
	if req.ViewSession == "" || req.Session == nil || req.Host == nil {
		return contracts.ViewFrame{}, NewInvalidParamsError("view/open requires panel session and host context", nil)
	}
	e.mu.Lock()
	handlers, exists := e.panels[req.View]
	if !exists || e.panelSessions[req.ViewSession] != nil {
		e.mu.Unlock()
		return contracts.ViewFrame{}, NewInvalidParamsError("unknown panel or duplicate view session", nil)
	}
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	state := &panelSessionState{host: extension.Host, request: req, handlers: handlers, cancel: cancel}
	e.panelSessions[req.ViewSession] = state
	e.mu.Unlock()

	tree, err := handlers.Open(ctx, PanelOpenRequest{
		ViewSession: req.ViewSession, Panel: req.View, Session: *req.Session, Host: *req.Host,
		HostAPI: extension.Host, Updates: panelUpdates{state: state, ctx: lifetime},
	})
	if err != nil {
		e.removePanelSession(req.ViewSession)
		return contracts.ViewFrame{}, err
	}
	state.mu.Lock()
	if err := lifetime.Err(); err != nil {
		state.mu.Unlock()
		if handlers.Close != nil {
			return contracts.ViewFrame{}, errors.Join(err, handlers.Close(context.WithoutCancel(ctx), req.ViewSession))
		}
		return contracts.ViewFrame{}, err
	}
	defer state.mu.Unlock()
	state.revision = 1
	frame := state.frame(state.revision, 0, 0)
	frame.Payload = panelPayload(tree)
	return frame, nil
}

func (e *Extension) eventPanel(
	ctx context.Context, _ *ExtensionContext, event contracts.ViewEvent,
) (contracts.EmptyResult, error) {
	e.mu.RLock()
	state := e.panelSessions[event.ViewSession]
	e.mu.RUnlock()
	if state == nil || event.Seq <= 0 || event.Generation == 0 {
		return contracts.EmptyResult{}, NewInvalidParamsError(
			"view/event requires a live panel, sequence and generation",
			nil,
		)
	}
	state.mu.Lock()
	state.generation = max(state.generation, event.Generation)
	state.mu.Unlock()
	if state.handlers.Event == nil {
		return contracts.EmptyResult{}, nil
	}
	updates := panelUpdates{state: state, ctx: ctx, generation: event.Generation, seq: event.Seq}
	return contracts.EmptyResult{}, state.handlers.Event(ctx, PanelEvent{
		ViewEvent: event, Name: event.Handler, Updates: updates,
	})
}

func (e *Extension) closePanel(
	ctx context.Context, _ *ExtensionContext, req contracts.ViewCloseRequest,
) (contracts.EmptyResult, error) {
	state := e.removePanelSession(req.ViewSession)
	if state == nil || state.handlers.Close == nil {
		return contracts.EmptyResult{}, nil
	}
	state.mu.Lock()
	opened := state.revision != 0
	state.mu.Unlock()
	// An open in progress owns its cleanup once the callback returns.
	if opened {
		return contracts.EmptyResult{}, state.handlers.Close(ctx, req.ViewSession)
	}
	return contracts.EmptyResult{}, nil
}

func (e *Extension) removePanelSession(id string) *panelSessionState {
	e.mu.Lock()
	defer e.mu.Unlock()
	state := e.panelSessions[id]
	if state != nil {
		delete(e.panelSessions, id)
		state.cancel()
	}
	return state
}

// PanelReadRequest is the fixed input to a panel's read-only source tool.
// The daemon stamps SessionID and bounds Limit before calling the tool.
type PanelReadRequest struct {
	SessionID string `json:"session_id"`
	Tab       string `json:"tab"`
	After     int64  `json:"after"`
	Limit     int    `json:"limit"`
}
