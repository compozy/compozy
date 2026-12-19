package browser

import (
	"bytes"
	"context"
	"crypto/sha256"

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
	for name, dst := range map[string]*string{"workspace_id": &workspace, fieldTabID: &tab} {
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
	if m.liveConfig().Disabled {
		return nil, browserDisabled()
	}
	switch op {
	case opOpen,
		opClose,
		opNavigate,
		opSaveScreenshot,
		opAct,
		"evaluate",
		opControl,
		opRuntime,
		opRequestLogin,
		opAnnotationCommit:
		return m.executeRecorded(ctx, a, op, id, raw)
	}
	return m.execute(ctx, a, op, id, raw)
}
func (m *Manager) execute(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if a.Kind == ActorApp && (!a.AppAllowed || !AllowsApp(op)) {
		return nil, denied()
	}
	if OperatorOperation(op) || op == opLoginResolve {
		if a.Kind != ActorHuman || !a.IsOperator {
			return nil, failure(ErrorCodeOperatorOnly, "Only an operator can perform this operation.")
		}
	}
	switch op {
	case opRelayTicket, opImportSources:
		return m.executeRuntime(ctx, a, op, id, raw)
	case opStatus, "install":
		return m.engineResult(ctx, a, op)
	case "servers":
		servers, err := m.ListDevServers(ctx, a)
		return struct {
			Servers []DevServerInfo `json:"servers"`
		}{servers}, err
	case "journal-list":
		var r JournalListRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if id != "" {
			r.TabID = id
		}
		return m.ListJournal(ctx, a, r)
	case "journal-export":
		var r JournalExportRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if id != "" {
			r.TabID = id
		}
		return m.ExportJournal(ctx, a, r)
	default:
		return m.executeWorkspace(ctx, a, op, id, raw)
	}
}

func (m *Manager) executeWorkspace(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opRuntime, opProfiles, opProfileCreate, opProfileClear, opProfileDelete, opProfileImport, opCookieBatch:
		if err := m.authorize(ctx, a); err != nil {
			return nil, err
		}
		return m.executeRuntime(ctx, a, op, id, raw)
	case opRequestLogin, "login-get", opLoginResolve, opLoginAck, opVaultPolicies, opVaultPut, opVaultDelete:
		if err := m.authorize(ctx, a); err != nil {
			return nil, err
		}
		return m.executeLogin(ctx, a, op, id, raw)
	case "annotation-start", "pick", "style-preview", opAnnotationCommit, "annotation-cancel":
		if a.Kind != ActorHuman {
			return nil, denied()
		}
		if err := m.authorize(ctx, a); err != nil {
			return nil, err
		}
		return m.executeMedia(ctx, a, op, id, raw)
	default:
		return m.executeTab(ctx, a, op, id, raw)
	}
}

func (m *Manager) executeTab(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opOpen:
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
	case opClose:
		err := m.Close(ctx, a, id)
		return CloseResult{id, err == nil}, err
	case opNavigate:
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
	case opSaveScreenshot:
		return m.SaveScreenshot(ctx, a, id)
	default:
		return m.executeInteraction(ctx, a, op, id, raw)
	}
}

func (m *Manager) executeInteraction(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opAct:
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
	case opControl:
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

func OperatorOperation(op string) bool {
	switch op {
	case opRelayTicket,
		"desktop-relay",
		opProfileCreate,
		opProfileClear,
		opProfileDelete,
		opImportSources,
		opProfileImport,
		opCookieBatch,
		opVaultPolicies,
		opVaultPut,
		opVaultDelete,
		"install":
		return true
	}
	return false
}
func AllowsApp(op string) bool {
	switch op {
	case opStatus,
		opOpen,
		"list",
		"get",
		opClose,
		opNavigate,
		"attach-ticket",
		"stream",
		"snapshot",
		opSaveScreenshot,
		"artifact",
		opAct,
		"wait",
		"logs",
		opProfiles,
		"servers",
		"uploads",
		mediaDownload,
		"pdf",
		"journal-list",
		"journal-export":
		return true
	}
	return false
}

type Stream struct {
	ceiling, limits captureLimits
	lastCapture     time.Time
	tab             *liveTab
	viewer          *Viewer
	window          *wire.FrameWindow
	guard           NavGuard
}

func (m *Manager) Attach(ctx context.Context, a Actor, id, token string, window *wire.FrameWindow) (*Stream, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return nil, err
	}
	m.tickets.mu.Lock()
	ticket, ok := m.tickets.tickets[sha256.Sum256([]byte(token))]
	m.tickets.mu.Unlock()
	if !ok || ticket.Actor.OwnerKey() != a.OwnerKey() || ticket.Actor.RunGeneration != a.RunGeneration ||
		ticket.Actor.RunID != a.RunID ||
		a.Kind == ActorApp && ticket.Binding.Mode != AttachRead {
		return nil, denied()
	}
	viewer, err := t.hub.Attach(token, ticket.Binding.Mode, window)
	if err != nil {
		return nil, err
	}
	if err := t.replayMedia(viewer); err != nil {
		return nil, errors.Join(err, viewer.Disconnect(ctx))
	}
	if err := t.hub.BroadcastControl(); err != nil {
		return nil, errors.Join(err, viewer.Disconnect(ctx))
	}
	s := &Stream{tab: t, viewer: viewer, window: window, guard: m.cfg.Guard}
	s.SetCaptureLimits(0, DefaultStreamQuality, DefaultStreamFPS)
	return s, nil
}

func (s *Stream) Mode() string { return s.viewer.mode }
func (s *Stream) Close(ctx context.Context) error {
	return errors.Join(s.tab.disconnectMedia(s.viewer), s.viewer.Disconnect(ctx))
}

type streamInput struct {
	menuSelection
	MaxWidth                                                        *int `json:"max_width"`
	MaxQuality                                                      *int `json:"max_quality"`
	MaxFPS                                                          *int `json:"max_fps"`
	Username, Password, URL, Text, Key, Code, Button, Action, Event string
	X, Y, DeltaX, DeltaY                                            float64
	Width, Height, Modifiers, Buttons, ClickCount                   int
	Accept                                                          bool
	PromptText                                                      string `json:"prompt_text"`
}

func (s *Stream) Handle(ctx context.Context, raw []byte) error {
	kind, _, err := wire.DecodeClient(raw)
	if err != nil {
		return err
	}
	var msg streamInput
	if err := json.Unmarshal(raw, &msg); err != nil {
		return err
	}
	if msg.Action == "" {
		msg.Action = msg.Event
	}
	t := s.tab
	if kind == inputTakeControl && s.viewer.mode == AttachOperate {
		if err := t.prepareTakeover(s.viewer.actor); err != nil {
			return err
		}
	}
	if kind == inputReleaseControl {
		if err := t.releaseMedia(s.viewer.actor); err != nil {
			return err
		}
	}
	err = s.viewer.Handle(ctx, kind, time.Now(), func(ctx context.Context, epoch uint64) error {
		call := func(method string, p map[string]any) error {
			if t.pauseStreamInput(epoch, method, p) {
				return nil
			}
			err := t.dispatchInput(ctx, "", epoch, method, p)
			if errors.Is(err, errInputOpenedDialog) {
				return nil
			}
			return err
		}
		switch kind {
		case inputSelectMenu:
			return t.selectMenu(ctx, epoch, msg.menuSelection)
		case "mouse", inputWheel:
			return call(cdpDispatchMouseEvent, msg.mouseParams(kind))
		case "key":
			return call(
				cdpDispatchKeyEvent,
				map[string]any{
					fieldType:      msg.Action,
					fieldKey:       msg.Key,
					"code":         msg.Code,
					fieldModifiers: msg.Modifiers,
					fieldText:      msg.Text,
				},
			)
		case "text":
			return call(cdpInsertText, map[string]any{fieldText: msg.Text})
		case actionResize:
			return t.resize(ctx, epoch, Viewport{Mode: viewportFreeform, Width: msg.Width, Height: msg.Height})
		case opNavigate:
			_, err := t.navigate(ctx, epoch, NavigateRequest{URL: msg.URL}, s.guard)
			return err
		case actionDialog:
			return t.answerDialog(
				ctx,
				s.viewer.actor,
				epoch,
				DialogAnswer{
					Accept: msg.Accept, PromptText: msg.PromptText,
					Username: msg.Username,
					Password: msg.Password,
				},
			)
		default:
			return invalidAction()
		}
	})
	if err == nil && kind == inputFrameCap {
		s.applyFrameCap(msg)
	}
	return t.finishInput(kind, err)
}

func (msg streamInput) mouseParams(kind string) map[string]any {
	params := map[string]any{
		fieldType:      msg.Action,
		"x":            msg.X,
		"y":            msg.Y,
		"buttons":      msg.Buttons,
		"clickCount":   msg.ClickCount,
		fieldModifiers: msg.Modifiers,
	}
	if msg.Button != "" {
		params["button"] = msg.Button
	}
	if kind == inputWheel {
		params[fieldType] = "mouseWheel"
		params["deltaX"] = msg.DeltaX
		params["deltaY"] = msg.DeltaY
	}
	return params
}

func (t *liveTab) finishInput(kind string, err error) error {
	if err == nil && kind == inputTakeControl {
		t.observe(opControl, "", 0)
	}
	if kind == inputTakeControl || kind == inputReleaseControl {
		return errors.Join(err, t.hub.BroadcastControl())
	}
	return err
}
func (t *liveTab) prepareTakeover(a Actor) error {
	if a.Kind != ActorHuman {
		return nil
	}
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine != nil && s.actor.OwnerKey() != a.OwnerKey() {
		return s.cancel(s.actor, s.id)
	}
	return nil
}

func (m *Manager) engineResult(ctx context.Context, a Actor, op string) (StatusResult, error) {
	var status EngineStatus
	var err error
	if op == opStatus {
		status, err = m.EngineStatus(ctx)
	} else {
		status, err = m.EnsureEngine(ctx, a)
	}
	out := StatusResult{
		Engine:        status,
		DesktopBridge: m.desktopConnected(a.ProfileID),
		DevServers:    []DevServerInfo{},
	}
	if err == nil && a.WorkspaceID != "" {
		out.DevServers, err = m.ListDevServers(ctx, a)
	}
	m.mu.Lock()
	for _, t := range m.tabs {
		if t.ready && t.same(a) {
			out.ActiveTabs++
		}
	}
	m.mu.Unlock()
	return out, err
}
