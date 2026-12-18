package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

type ControlRequest struct {
	Action ControlAction `json:"action"`
}
type ControlResult struct {
	TabID   string       `json:"tab_id"`
	Control ControlState `json:"control"`
}
type CloseResult struct {
	TabID  string `json:"tab_id"`
	Closed bool   `json:"closed"`
}
type StatusResult struct {
	Engine        EngineStatus    `json:"engine"`
	DesktopBridge bool            `json:"desktop_bridge"`
	ActiveTabs    int             `json:"active_tabs"`
	DevServers    []DevServerInfo `json:"dev_servers"`
}
type TicketRequest struct {
	Mode string `json:"mode"`
}
type TicketResult struct {
	Ticket    string    `json:"ticket"`
	Mode      string    `json:"mode"`
	ExpiresAt time.Time `json:"expires_at"`
}

func decodeInput(raw []byte, out any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil || dec.Decode(new(any)) != io.EOF {
		return invalidAction()
	}
	return nil
}

// SplitInput separates routing fields from the typed browser request body.
func SplitInput(raw []byte) (workspace, tab string, body []byte, err error) {
	fields := map[string]json.RawMessage{}
	if err := decodeInput(raw, &fields); err != nil || fields == nil {
		return "", "", nil, invalidAction()
	}
	for name, dst := range map[string]*string{"workspace_id": &workspace, "tab_id": &tab} {
		if value, ok := fields[name]; ok {
			if err := json.Unmarshal(value, dst); err != nil || *dst == "" {
				return "", "", nil, invalidAction()
			}
			delete(fields, name)
		}
	}
	body, err = json.Marshal(fields)
	return workspace, tab, body, err
}

// Execute shares the typed request boundary across native, extension and HTTP callers.
func (m *Manager) Execute(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if a.Kind == ActorApp && (!a.AppAllowed || op == "evaluate" || op == "control" || op == "install") {
		return nil, denied()
	}
	switch op {
	case "status", "install":
		var status EngineStatus
		var err error
		if op == "status" {
			status, err = m.EngineStatus(ctx)
		} else {
			status, err = m.EnsureEngine(ctx, a)
		}
		out := StatusResult{Engine: status, DevServers: []DevServerInfo{}}
		m.mu.Lock()
		for _, t := range m.tabs {
			if t.ready && t.same(a) {
				out.ActiveTabs++
			}
		}
		m.mu.Unlock()
		return out, err
	case "open":
		var r OpenRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Open(ctx, a, r)
	case "list":
		var r ListRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.List(ctx, a, r)
	case "get":
		return m.Get(ctx, a, id)
	case "close":
		err := m.Close(ctx, a, id)
		return CloseResult{id, err == nil}, err
	case "navigate":
		var r NavigateRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Navigate(ctx, a, id, r)
	case "snapshot":
		var r SnapshotRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Snapshot(ctx, a, id, r)
	case "save_screenshot":
		return m.SaveScreenshot(ctx, a, id)
	case "act":
		var r ActRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Act(ctx, a, id, r)
	case "wait":
		var r WaitRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Wait(ctx, a, id, r)
	case "logs":
		var r LogsRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Logs(ctx, a, id, r)
	case "evaluate":
		var r EvaluateRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Evaluate(ctx, a, id, r)
	case "control":
		var r ControlRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		state, err := m.SetControl(ctx, a, id, r.Action)
		return ControlResult{id, state}, err
	case "attach-ticket":
		var r TicketRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		ticket, err := m.MintAttachTicket(ctx, a, AttachBinding{a.ProfileID, a.WorkspaceID, id, r.Mode})
		return TicketResult{ticket.Token, r.Mode, ticket.ExpiresAt}, err
	default:
		return nil, invalidAction()
	}
}

type Stream struct {
	tab    *liveTab
	viewer *Viewer
	window *wire.FrameWindow
	guard  NavGuard
}

func (m *Manager) Attach(ctx context.Context, a Actor, id, token string, window *wire.FrameWindow) (*Stream, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return nil, err
	}
	m.tickets.mu.Lock()
	ticket, ok := m.tickets.tickets[sha256.Sum256([]byte(token))]
	m.tickets.mu.Unlock()
	if !ok || ticket.Actor.OwnerKey() != a.OwnerKey() || ticket.Actor.RunGeneration != a.RunGeneration || ticket.Actor.RunID != a.RunID || a.Kind == ActorApp && ticket.Binding.Mode != AttachRead {
		return nil, denied()
	}
	viewer, err := t.hub.Attach(token, ticket.Binding.Mode, window)
	if err != nil {
		return nil, err
	}
	if err := t.hub.BroadcastControl(); err != nil {
		return nil, errors.Join(err, viewer.Disconnect(ctx))
	}
	return &Stream{t, viewer, window, m.cfg.Guard}, nil
}

func (s *Stream) Close(ctx context.Context) error { return s.viewer.Disconnect(ctx) }
func (s *Stream) Next(ctx context.Context, now time.Time) ([]wire.Message, error) {
	t := s.tab
	s.viewer.mu.Lock()
	closed := s.viewer.closed
	s.viewer.mu.Unlock()
	if closed {
		return nil, io.EOF
	}
	if !t.snapshot().VaultTainted {
		var image struct{ Data string }
		if err := t.driver.Call(ctx, "", 0, "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 80}, &image); err != nil {
			return nil, err
		}
		data, err := base64.StdEncoding.DecodeString(image.Data)
		if err != nil {
			return nil, err
		}
		if err := s.window.Offer(data, true, now); err != nil {
			return nil, err
		}
	}
	return s.window.Next(now)
}
func (s *Stream) Handle(ctx context.Context, raw []byte) error {
	kind, _, err := wire.DecodeClient(raw)
	if err != nil {
		return err
	}
	var msg struct {
		URL, Text, Key, Code, Button, Action, Event   string
		X, Y, DeltaX, DeltaY                          float64
		Width, Height, Modifiers, Buttons, ClickCount int
		Accept                                        bool
		PromptText                                    string `json:"prompt_text"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return err
	}
	if msg.Action == "" {
		msg.Action = msg.Event
	}
	t := s.tab
	err = s.viewer.Handle(ctx, kind, time.Now(), func(ctx context.Context, epoch uint64) error {
		call := func(method string, p any) error { return t.driver.Call(ctx, "", epoch, method, p, nil) }
		switch kind {
		case "mouse", "wheel":
			params := map[string]any{"type": msg.Action, "x": msg.X, "y": msg.Y, "buttons": msg.Buttons, "clickCount": msg.ClickCount, "modifiers": msg.Modifiers}
			if msg.Button != "" {
				params["button"] = msg.Button
			}
			if kind == "wheel" {
				params["type"] = "mouseWheel"
				params["deltaX"] = msg.DeltaX
				params["deltaY"] = msg.DeltaY
			}
			return call("Input.dispatchMouseEvent", params)
		case "key":
			return call("Input.dispatchKeyEvent", map[string]any{"type": msg.Action, "key": msg.Key, "code": msg.Code, "modifiers": msg.Modifiers, "text": msg.Text})
		case "text":
			return call("Input.insertText", map[string]string{"text": msg.Text})
		case "resize":
			return t.resize(ctx, epoch, Viewport{Mode: "freeform", Width: msg.Width, Height: msg.Height})
		case "navigate":
			_, err := t.navigate(ctx, epoch, NavigateRequest{URL: msg.URL}, s.guard)
			return err
		case "dialog":
			return call("Page.handleJavaScriptDialog", map[string]any{"accept": msg.Accept, "promptText": msg.PromptText})
		default:
			return invalidAction()
		}
	})
	if kind == "take_control" || kind == "release_control" {
		return errors.Join(err, t.hub.BroadcastControl())
	}
	return err
}
