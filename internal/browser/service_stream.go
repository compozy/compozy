package browser

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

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
