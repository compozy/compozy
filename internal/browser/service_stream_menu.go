package browser

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
)

const (
	menuPaste     = "paste"
	menuSelectAll = "select_all"
	menuSaveImage = "save_image"
	menuTextLimit = 8192
)

type menuRequest struct {
	Type   string  `json:"type"`
	ID     string  `json:"menu_id"`
	Action string  `json:"action"`
	Text   *string `json:"text,omitempty"`
}

type menuReport struct {
	Type     string   `json:"type"`
	ID       string   `json:"menu_id"`
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Target   string   `json:"target"`
	URL      string   `json:"url,omitempty"`
	LinkURL  string   `json:"link_url,omitempty"`
	Text     string   `json:"text,omitempty"`
	Selected bool     `json:"selected,omitempty"`
	Actions  []string `json:"actions"`
}

// The page control owns one menu. Keep the selection only in the outgoing message.
type contextMenu struct {
	viewer            *Viewer
	id, client, image string
	menuFrame
	epoch   uint64
	actions []string
}

func (c *SessionControl) menuAllowedLocked(v *Viewer) bool {
	view := c.page.views[v]
	return v.mode == AttachOperate && view.visible && view.focused && !view.desktop &&
		c.admitsPassiveLocked(v, eventContextMenu)
}

func (s *Stream) openContextMenu(ctx context.Context, epoch uint64, input *streamInput) error {
	t, v := s.tab, s.viewer
	c := v.hub.control
	t.mu.Lock()
	frame := t.media.mainFrameID
	allowed := t.control == c && t.info.Runtime == RuntimeHeadless && !t.info.VaultTainted &&
		t.info.PendingDialog == nil && frame != ""
	t.mu.Unlock()
	if !allowed {
		return denied()
	}
	c.mu.Lock()
	if c.state.Epoch != epoch || !c.menuAllowedLocked(v) {
		c.mu.Unlock()
		return denied()
	}
	menu := &contextMenu{
		viewer:    v,
		client:    c.page.views[v].id,
		menuFrame: menuFrame{frame: frame},
		epoch:     epoch,
		id:        rand.Text(),
	}
	c.page.menu = menu
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, gestureLifetime)
	defer cancel()
	report, err := t.readMenuTarget(ctx, menu, input)
	if errors.Is(err, &Error{Code: ErrorCodeStaleRef}) {
		return nil
	}
	if err != nil || report == nil {
		return err
	}
	if !t.prepareMenuReport(ctx, menu.menuFrame, report) {
		return nil
	}
	t.mu.Lock()
	c.mu.Lock()
	valid := c.page.menu == menu && c.state.Epoch == epoch && c.menuAllowedLocked(v) &&
		t.control == c && !t.info.VaultTainted && ctx.Err() == nil
	if valid {
		menu.actions = report.Actions
		if report.Target == "image" {
			menu.image = report.URL
		}
	}
	c.mu.Unlock()
	t.mu.Unlock()
	if !valid {
		return nil
	}
	report.ID, report.Type = menu.id, eventContextMenu
	return s.sendPassive(report)
}

func (t *liveTab) prepareMenuReport(ctx context.Context, frame menuFrame, r *menuReport) bool {
	if len(r.Text) > menuTextLimit {
		return false
	}
	if t.values.Scrub(r.Text) != r.Text {
		r.Text = ""
	}
	if (r.Target != "image" && r.Target != "selection") || len(r.LinkURL) > menuTextLimit ||
		!t.safePageAddress(r.LinkURL) {
		r.LinkURL = ""
	}
	if len(r.URL) > menuTextLimit || !t.safePageAddress(r.URL) {
		r.URL = ""
	}
	r.Selected = r.Text != ""
	r.Actions = []string{menuSelectAll}
	switch r.Target {
	case "field":
		r.Actions = append(r.Actions, menuPaste)
	case "image":
		if r.URL != "" && t.cachedMenuImage(ctx, frame.session, frame.frame, r.URL) {
			r.Actions = append(r.Actions, menuSaveImage)
		}
	case "link":
		if r.URL == "" {
			r.Target = targetPage
		}
	case targetPage, "selection":
		r.URL = ""
	default:
		return false
	}
	return true
}

func (s *Stream) handleContextAction(ctx context.Context, raw []byte) error {
	if s.viewer.mode != AttachOperate {
		return denied()
	}
	var req menuRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || req.ID == "" || (req.Action == menuPaste) != (req.Text != nil) ||
		req.Text != nil && (*req.Text == "" || len(*req.Text) > menuTextLimit) {
		return invalidAction()
	}
	var err error
	switch req.Action {
	case menuSaveImage:
		err = s.passiveAction(ctx, &streamInput{menu: &req, Action: req.Action})
	case menuSelectAll, menuPaste:
		err = s.applyMenuInput(ctx, &req)
	default:
		return invalidAction()
	}
	if errors.Is(err, &Error{Code: ErrorCodeStaleRef}) {
		return s.sendViewerError(ErrorCodeStaleRef, "The page no longer accepts this menu action.")
	}
	return err
}

// Check the id and consume it before the input can acquire control. A stale or
// foreign id cannot change ownership or invalidate the other viewer's menu.
func (c *SessionControl) consumeMenuLocked(v *Viewer, id, action string) (*contextMenu, error) {
	m := c.page.menu
	if m == nil || m.viewer != v || m.id != id || m.epoch != c.state.Epoch ||
		c.page.views[v].id != m.client || !c.menuAllowedLocked(v) || !slices.Contains(m.actions, action) {
		return nil, staleRef()
	}
	c.page.menu = nil
	return m, nil
}

func (s *Stream) applyMenuInput(ctx context.Context, req *menuRequest) error {
	v, t := s.viewer, s.tab
	c := v.hub.control
	v.mu.Lock()
	if v.closed || t.control != c || t.snapshot().VaultTainted {
		v.mu.Unlock()
		return denied()
	}
	if err := c.lockAdmission(ctx); err != nil {
		v.mu.Unlock()
		return err
	}
	menu, err := c.consumeMenuLocked(v, req.ID, req.Action)
	if err != nil {
		c.mu.Unlock()
		v.mu.Unlock()
		return err
	}
	expected := c.state.Epoch
	if c.state.Owner == Unclaimed {
		expected++
	}
	err = c.takeInputLocked(ctx, v.actor, v)
	v.mu.Unlock()
	if err != nil {
		return err
	}
	return c.mutate(ctx, v.actor, expected, func(ctx context.Context, epoch uint64) error {
		if err := v.input.LockContext(ctx); err != nil {
			return err
		}
		defer v.input.Unlock()
		select {
		case <-v.replaced:
			return shownElsewhere()
		default:
		}
		if t.snapshot().VaultTainted || t.loginPinned() {
			return denied()
		}
		ctx, cancel := context.WithTimeout(ctx, gestureLifetime)
		defer cancel()
		if err := t.activateMenuTarget(ctx, menu, req.Action, epoch); err != nil {
			return err
		}
		if req.Action == menuPaste {
			return s.dispatch(ctx, epoch, fieldText, streamInput{Text: *req.Text, inputSession: menu.session})
		}
		return nil
	})
}

// A child frame can navigate without changing the main document or control epoch.
func (c *SessionControl) invalidateMenu(e CDPEvent, p pageEvent) {
	switch e.Method {
	case cdpPageFrameNavigated, cdpPageNavigatedWithinDocument, cdpFrameDetached, cdpTargetDetachedFromTarget:
	default:
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.page.menu
	if m == nil {
		return
	}
	targetGone := p.SessionID != "" && p.SessionID == m.session
	mainVisit := e.Method == cdpPageNavigatedWithinDocument && e.SessionID == ""
	if len(m.actions) == 0 || p.Frame.ID == m.frame || p.FrameID == m.frame || targetGone || mainVisit {
		c.page.menu = nil
	}
}
