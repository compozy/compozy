package browser

import (
	"context"

	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

func (t *liveTab) capture(ctx context.Context, width int) ([]byte, error) {
	info := t.snapshot()

	params := map[string]any{"format": "png", "fromSurface": true}
	if width > 0 && info.Viewport.Width > width {
		params["clip"] = map[string]any{
			"x":         0,
			"y":         0,
			fieldWidth:  info.Viewport.Width,
			fieldHeight: info.Viewport.Height,
			"scale":     float64(width) / float64(info.Viewport.Width),
		}
	}
	var image struct{ Data string }
	if err := t.driver.Call(ctx, "", 0, "Page.captureScreenshot", params, &image); err != nil {
		return nil, err
	}
	if image.Data == "" {
		return nil, errors.New("no image returned by Chromium")
	}
	return t.loginCapture(image.Data)
}

func (m *Manager) Snapshot(ctx context.Context, a Actor, id string, r SnapshotRequest) (SnapshotResult, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return SnapshotResult{}, err
	}
	t.mu.Lock()
	frames := make([]FrameSession, 0, len(t.frames))
	for session, frame := range t.frames {
		frames = append(frames, FrameSession{session, frame})
	}
	t.mu.Unlock()
	slices.SortFunc(frames, func(a, b FrameSession) int { return strings.Compare(a.SessionID, b.SessionID) })
	source := &DriverSnapshotSource{Driver: t.driver, Frames: frames, State: t.metadata, Capture: t.capture}
	return t.control.Refs().Snapshot(ctx, a, source, r, t.values)
}

func (m *Manager) Logs(ctx context.Context, a Actor, id string, r LogsRequest) (LogsResult, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return LogsResult{}, err
	}
	return t.logs.Read(r)
}

func (m *Manager) Evaluate(ctx context.Context, a Actor, id string, r EvaluateRequest) (out EvaluateResult, err error) {
	if a.Kind == ActorApp || a.Kind == ActorExtension {
		return out, denied()
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return out, err
	}
	out.TabID = id
	err = t.control.Mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
		before := t.blockedCount()
		var err error
		out.Value, err = Evaluate(ctx, t.driver, epoch, r, t.snapshot().VaultTainted, t.values)
		if before != t.blockedCount() {
			return navigationBlocked()
		}
		return err
	})
	return out, err
}

func (t *liveTab) idle() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.requests) == 0 && time.Since(t.networkAt) >= 500*time.Millisecond
}

func (t *liveTab) until(ctx context.Context, check func() (bool, error)) error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		ok, err := check()
		if err != nil || ok {
			return driverError(err)
		}
		select {
		case <-ctx.Done():
			return driverError(ctx.Err())
		case <-tick.C:
		}
	}
}

func (m *Manager) Wait(ctx context.Context, a Actor, id string, r WaitRequest) (WaitResult, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return WaitResult{}, err
	}
	if r.TimeoutMS < 0 || r.Ref == "" && r.Selector == "" && r.Text == "" && r.URLIncludes == "" && !r.NetworkIdle {
		return WaitResult{}, invalidAction()
	}
	start := time.Now()
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 10000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer cancel()
	err = t.until(ctx, func() (bool, error) {
		if r.NetworkIdle && !t.idle() {
			return false, nil
		}
		if r.Selector != "" || r.Ref != "" {
			node, err := t.resolve(ctx, a, r.Ref, r.Selector)
			if err != nil && r.Ref != "" {
				return false, err
			}
			if node.BackendNodeID == 0 {
				return false, nil
			}
		}
		if r.Text == "" && r.URLIncludes == "" {
			return true, nil
		}
		page, err := t.metadata(ctx)
		return strings.Contains(page.VisibleText, r.Text) && strings.Contains(page.URL, r.URLIncludes), err
	})
	return WaitResult{
		TabID:     id,
		Matched:   err == nil,
		URL:       t.snapshot().URL,
		ElapsedMS: time.Since(start).Milliseconds(),
	}, err
}

func (t *liveTab) resolve(ctx context.Context, a Actor, ref, selector string) (NodeRef, error) {
	if ref != "" {
		return t.control.Refs().Resolve(a, ref)
	}
	if selector == "" {
		return NodeRef{}, nil
	}
	var doc struct{ Root struct{ NodeID int64 } }
	if err := t.driver.Call(ctx, "", 0, "DOM.getDocument", map[string]int{"depth": 0}, &doc); err != nil {
		return NodeRef{}, err
	}
	var match struct{ NodeID int64 }
	if err := t.driver.Call(
		ctx,
		"",
		0,
		"DOM.querySelector",
		map[string]any{"nodeId": doc.Root.NodeID, fieldSelector: selector},
		&match,
	); err != nil {
		return NodeRef{}, err
	}
	if match.NodeID == 0 {
		return NodeRef{}, staleRef()
	}
	var desc struct{ Node struct{ BackendNodeID int64 } }
	if err := t.driver.Call(
		ctx,
		"",
		0,
		cdpDescribeNode,
		map[string]int64{"nodeId": match.NodeID},
		&desc,
	); err != nil {
		return NodeRef{}, err
	}
	return NodeRef{BackendNodeID: desc.Node.BackendNodeID}, nil
}

func (t *liveTab) point(ctx context.Context, node NodeRef, epoch uint64) (float64, float64, error) {
	params := map[string]int64{fieldBackendNodeID: node.BackendNodeID}
	call := func(method string, p, out any) error {
		return t.driver.Call(ctx, node.CDPSessionID, epoch, method, p, out)
	}
	if err := call("DOM.scrollIntoViewIfNeeded", params, nil); err != nil {
		return 0, 0, err
	}
	var prev []float64
	for range 2 {
		var box struct{ Model struct{ Content []float64 } }
		if err := call("DOM.getBoxModel", params, &box); err != nil {
			return 0, 0, err
		}
		quad := box.Model.Content
		if len(quad) != 8 || prev != nil && !slices.Equal(prev, quad) {
			return 0, 0, staleRef()
		}
		if prev == nil {
			if err := call(
				cdpEvaluate,
				map[string]any{
					fieldExpression:   "new Promise(resolve=>requestAnimationFrame(()=>resolve(true)))",
					fieldAwaitPromise: true,
				},
				nil,
			); err != nil {
				return 0, 0, err
			}
		}
		prev = quad
	}
	x, y := (prev[0]+prev[4])/2, (prev[1]+prev[5])/2
	var hit struct{ BackendNodeID int64 }
	if err := call(
		"DOM.getNodeForLocation",
		map[string]int{"x": int(math.Round(x)), "y": int(math.Round(y))},
		&hit,
	); err != nil {
		return 0, 0, err
	}
	if hit.BackendNodeID != node.BackendNodeID {
		return 0, 0, staleRef()
	}
	return x, y, nil
}

func validSize(v Viewport) bool {
	return v.Width >= 100 && v.Width <= 4096 && v.Height >= 100 && v.Height <= 4096
}
func (t *liveTab) resize(ctx context.Context, epoch uint64, v Viewport) error {
	return t.resizeMedia(ctx, epoch, v)
}

func (m *Manager) Act(ctx context.Context, a Actor, id string, r ActRequest) (out ActResult, err error) {
	if r.Viewport != nil {
		v, err := normalizeViewport(*r.Viewport)
		if err != nil {
			return out, err
		}
		r.Viewport = &v
	}
	if err := ValidateActRequest(r); err != nil {
		return out, err
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return out, err
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 10000
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer stop()
	err = t.control.Mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
		actionErr := t.act(ctx, a, epoch, r)
		paused := errors.Is(actionErr, errInputOpenedDialog)
		if actionErr != nil && !paused {
			return driverError(actionErr)
		}
		info := t.snapshot()
		out = ActResult{
			TabID: id, Action: r.Action, URL: info.URL, Title: info.Title, Epoch: epoch,
			OK: !paused, DialogPending: paused,
		}
		if r.Action == actionResize || r.Action == actionSetAppearance {
			return m.persist(ctx, t, false)
		}
		return nil
	})
	return out, err
}

func (t *liveTab) act(ctx context.Context, a Actor, epoch uint64, r ActRequest) error {
	if r.SecretRef != "" {
		return t.fillSecret(ctx, a, epoch, r)
	}
	if r.Action == actionUpload || r.Action == actionDialog {
		return t.actMedia(ctx, a, epoch, r)
	}
	if r.Action == actionResize {
		return t.resize(ctx, epoch, *r.Viewport)
	}
	if r.Action == actionSetAppearance {
		return t.setAppearance(ctx, epoch, r.ColorScheme, r.Zoom)
	}
	if r.Action == actionDrag {
		r.Ref = r.SourceRef
	}
	n, err := t.resolve(ctx, a, r.Ref, r.Selector)
	if err != nil {
		return err
	}
	target := actionTarget{node: n, call: func(method string, p any) error {
		err := t.dispatchInput(ctx, n.CDPSessionID, epoch, method, p)
		if errors.Is(err, errInputOpenedDialog) {
			t.deferDialogRelease(n.CDPSessionID, epoch, method, p)
		}
		return err
	}}
	for _, mod := range r.Modifiers {
		target.modifiers |= map[string]int{"Alt": 1, "Control": 2, "Meta": 4, "Shift": 8}[mod]
	}

	if r.X != nil {
		target.x, target.y = *r.X, *r.Y
	}
	if n.BackendNodeID > 0 {
		target.x, target.y, err = t.point(ctx, n, epoch)
		if err != nil {
			return err
		}
	}
	return t.actOnTarget(ctx, a, epoch, r, target)
}

func pressKey(r ActRequest, modifiers int, call func(string, any) error) error {
	for _, kind := range []string{cdpKeyDown, cdpKeyUp} {
		params := map[string]any{fieldType: kind, fieldKey: r.Key, fieldModifiers: modifiers}
		if r.Key == "Enter" {
			params["windowsVirtualKeyCode"] = 13
			if kind == cdpKeyDown {
				params[fieldText] = "\r"
			}
		}
		if err := call(cdpDispatchKeyEvent, params); err != nil {
			return err
		}
	}
	return nil
}

type actionTarget struct {
	node      NodeRef
	x, y      float64
	modifiers int
	call      func(string, any) error
}

func (t *liveTab) actOnTarget(ctx context.Context, a Actor, epoch uint64, r ActRequest, target actionTarget) error {
	n, call := target.node, target.call
	focus := func() error {
		if n.BackendNodeID == 0 {
			return nil
		}
		return call("DOM.focus", map[string]int64{fieldBackendNodeID: n.BackendNodeID})
	}
	switch r.Action {
	case actionPress:
		if err := focus(); err != nil {
			return err
		}
		return pressKey(r, target.modifiers, call)
	case actionScroll:
		return call(
			cdpDispatchMouseEvent,
			map[string]any{
				fieldType: "mouseWheel",
				"x":       target.x,
				"y":       target.y,
				"deltaX":  number(r.DeltaX),
				"deltaY":  number(r.DeltaY),
			},
		)
	case actionSelect:
		return t.selectValues(ctx, n, epoch, r.Values)
	case actionFill, actionType:
		if err := focus(); err != nil {
			return err
		}
		if r.Action == actionFill {
			if err := call(
				cdpDispatchKeyEvent,
				map[string]any{fieldType: cdpRawKeyDown, "commands": []string{"selectAll"}},
			); err != nil {
				return err
			}
			if err := call(cdpDispatchKeyEvent, map[string]string{fieldType: cdpKeyUp}); err != nil {
				return err
			}
		}
		if r.X == nil {
			return call(cdpInsertText, map[string]string{fieldText: *r.Text})
		}
	}
	return t.pointerAction(ctx, a, epoch, r, target)
}

func (t *liveTab) pointerAction(ctx context.Context, a Actor, epoch uint64, r ActRequest, input actionTarget) error {
	x, y, call := input.x, input.y, input.call
	mouse := func(kind, button string, count int) error {
		return call(
			cdpDispatchMouseEvent,
			map[string]any{
				fieldType:      kind,
				"x":            x,
				"y":            y,
				"button":       button,
				"clickCount":   count,
				fieldModifiers: input.modifiers,
			},
		)
	}
	if r.Action == actionHover {
		return mouse(cdpMouseMoved, "none", 0)
	}
	count := 1
	if r.Action == actionDoubleClick {
		count = 2
	}
	var dx, dy float64
	if r.Action == actionDrag {
		target, err := t.resolve(ctx, a, r.TargetRef, "")
		if err != nil || target.CDPSessionID != input.node.CDPSessionID {
			return staleRef()
		}
		dx, dy, err = t.point(ctx, target, epoch)
		if err != nil {
			return err
		}
	}
	for j := 1; j <= count; j++ {
		if err := mouse(cdpMousePressed, mouseButtonLeft, j); err != nil {
			return err
		}
		if r.Action == actionDrag {
			x, y = dx, dy
			if err := mouse(cdpMouseMoved, mouseButtonLeft, 0); err != nil {
				if errors.Is(err, errInputOpenedDialog) {
					return err
				}
				return errors.Join(err, mouse(cdpMouseReleased, mouseButtonLeft, 1))
			}
		}
		if err := mouse(cdpMouseReleased, mouseButtonLeft, j); err != nil {
			return err
		}
	}
	if r.Action == actionType {
		return call(cdpInsertText, map[string]string{fieldText: *r.Text})
	}
	return nil
}
func number(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func (t *liveTab) selectValues(ctx context.Context, n NodeRef, epoch uint64, values []string) (err error) {
	var object struct{ Object struct{ ObjectID string } }
	call := func(method string, p, out any) error {
		return t.driver.Call(ctx, n.CDPSessionID, epoch, method, p, out)
	}
	if err := call(cdpResolveNode, map[string]int64{fieldBackendNodeID: n.BackendNodeID}, &object); err != nil {
		return err
	}
	id := object.Object.ObjectID
	if id == "" {
		return staleRef()
	}
	defer func() {
		err = errors.Join(err, call(cdpReleaseObject, map[string]string{fieldObjectID: id}, nil))
	}()
	var result struct{ ExceptionDetails json.RawMessage }
	args := map[string]any{
		fieldObjectID: id,
		fieldFunctionDeclaration: "function(values){" +
			"for(const o of this.options)o.selected=values.includes(o.value);" +
			"for(const name of ['input','change'])this.dispatchEvent(new Event(name,{bubbles:true}))}",
		fieldArguments: []map[string]any{{fieldValue: values}},
	}
	if err := call(cdpCallFunctionOn, args, &result); err != nil {
		return err
	}
	if len(result.ExceptionDetails) > 0 {
		return invalidAction()
	}
	return nil
}
