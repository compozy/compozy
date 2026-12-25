package browser

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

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
	err = t.mutatePage(ctx, a, func(ctx context.Context, epoch uint64) error {
		if err := t.waitDisplayReplay(ctx); err != nil {
			return err
		}
		before := t.blockedCount()
		var err error
		out.Value, err = Evaluate(ctx, t.driver, epoch, r, t.snapshot().VaultTainted, t.values)
		if before != t.blockedCount() {
			// The script ran. Its value must not hide the navigation that it started.
			if err != nil {
				return navigationBlocked()
			}
			out.LoadError = t.blockedDocument()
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
	if r.TimeoutMS < 0 || r.ControlAvailable == r.hasPageCondition() {
		return WaitResult{}, invalidAction()
	}
	if r.ControlAvailable {
		return m.WaitControl(ctx, a, id, r)
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return WaitResult{}, err
	}
	start := time.Now()
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 10000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer cancel()
	work, finish := m.pageCallContext(ctx, t)
	wait := func(ctx context.Context) error {
		return t.until(ctx, func() (bool, error) {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			return t.matchesPage(ctx, a, r)
		})
	}
	if r.Selector != "" || r.Text != "" || r.URLIncludes != "" {
		err = t.withPageCommand(work, wait)
	} else {
		err = wait(work)
	}
	if closed := finish(); err != nil && closed != nil {
		return WaitResult{}, closed
	}
	return WaitResult{
		Condition: targetPage,
		TabID:     id,
		Matched:   err == nil,
		URL:       t.snapshot().URL,
		ElapsedMS: time.Since(start).Milliseconds(),
	}, err
}

func (t *liveTab) matchesPage(ctx context.Context, a Actor, r WaitRequest) (bool, error) {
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

// The desktop app draws a hidden page once each second. The timer ends the wait
// for a frame, because the caller compares positions and does not need a frame.
const nextFrame = "new Promise(r => { requestAnimationFrame(() => r(true)); setTimeout(() => r(true), 50) })"

func (t *liveTab) point(ctx context.Context, a Actor, node NodeRef, epoch uint64) (cursorPoint, cursorPoint, error) {
	params := map[string]int64{fieldBackendNodeID: node.BackendNodeID}
	call := func(method string, p, out any) error {
		return t.driver.Call(ctx, node.CDPSessionID, epoch, method, p, out)
	}
	if err := call("DOM.scrollIntoViewIfNeeded", params, nil); err != nil {
		return cursorPoint{}, cursorPoint{}, err
	}
	var prev []float64
	for frame := range 10 {
		if frame > 0 {
			if err := call(
				cdpEvaluate,
				map[string]any{
					fieldExpression:   nextFrame,
					fieldAwaitPromise: true,
				},
				nil,
			); err != nil {
				return cursorPoint{}, cursorPoint{}, err
			}
		}
		if err := ctx.Err(); err != nil {
			return cursorPoint{}, cursorPoint{}, err
		}
		box, err := t.nodeBox(ctx, node.CDPSessionID, epoch, node.BackendNodeID)
		if err != nil {
			return cursorPoint{}, cursorPoint{}, err
		}
		quad := box.Content
		if len(quad) != 8 {
			return cursorPoint{}, cursorPoint{}, staleRef()
		}
		if !slices.Equal(prev, quad) {
			prev = quad
			continue
		}
		local := cursorPoint{(quad[0] + quad[4]) / 2, (quad[1] + quad[5]) / 2}
		offset, err := t.checkHit(ctx, a, node, epoch, local)
		return local, cursorPoint{local.x + offset.x, local.y + offset.y}, err
	}
	return cursorPoint{}, cursorPoint{}, staleRef()
}

func validSize(v Viewport) bool {
	return v.Width >= 100 && v.Width <= 4096 && v.Height >= 100 && v.Height <= 4096
}
func (t *liveTab) resize(ctx context.Context, epoch uint64, v Viewport) error {
	return t.resizeMedia(ctx, epoch, v)
}

func (t *liveTab) actionResult(action string, epoch uint64, paused bool) ActResult {
	info := t.snapshot()
	return ActResult{
		TabID: t.id, Action: action, URL: info.URL, Title: info.Title, Epoch: epoch,
		OK: !paused, DialogPending: paused, HumanActionRequired: paused,
	}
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
	display := r.Action == actionResize || r.Action == actionSetAppearance
	if display && t.pageDialogOpen() {
		return t.actionResult(r.Action, t.control.Observe().Epoch, true), nil
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 10000
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer stop()
	mutate := t.mutatePage
	if r.Action == actionDialog {
		return t.actDialog(ctx, a, r.Dialog)
	}
	if display {
		mutate = t.control.Mutate
	}
	err = mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
		if err := t.waitDisplayReplay(ctx); err != nil {
			return err
		}
		before := t.pendingPopup()
		actionErr := t.actWithLease(ctx, a, epoch, r)
		paused := errors.Is(actionErr, errInputOpenedDialog)
		if actionErr != nil && !paused {
			return driverError(actionErr)
		}
		out = t.actionResult(r.Action, epoch, paused)
		if r.Action == actionPress {
			out.Warning = keyWarning(r.Key)
		}
		if popup := t.pendingPopup(); popup != before {
			out.HumanActionRequired = true
			if !paused && t.snapshot().Runtime == RuntimeHeadless {
				out.PopupTabID = actionPopupID(ctx, popup)
			}
		}
		if display && !paused {
			return m.persist(ctx, t, saveDisplay)
		}
		return nil
	})
	return out, err
}

func (t *liveTab) act(ctx context.Context, a Actor, epoch uint64, r ActRequest) error {
	if r.SecretRef != "" {
		return t.fillSecret(ctx, a, epoch, r)
	}
	if r.Action == actionUpload {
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
	t.captureJournalTarget(ctx, n)
	target := actionTarget{node: n, call: func(method string, p any) error {
		err := t.dispatchInput(ctx, n.CDPSessionID, epoch, method, p)
		if errors.Is(err, errInputOpenedDialog) {
			if releaseErr := t.deferDialogRelease(n.CDPSessionID, epoch, method, p); releaseErr != nil {
				return releaseErr
			}
		}
		return err
	}}
	for _, mod := range r.Modifiers {
		target.modifiers |= map[string]int{
			keyNameAlt: keyAlt, keyNameControl: keyCtrl, keyNameMeta: keyMeta, keyNameShift: keyShift,
		}[mod]
	}

	if r.X != nil {
		target.local = cursorPoint{*r.X, *r.Y}
		target.viewer = target.local
	}
	if n.BackendNodeID > 0 {
		target.local, target.viewer, err = t.point(ctx, a, n, epoch)
		if err != nil {
			return err
		}
	}
	return t.actOnTarget(ctx, a, epoch, r, target)
}

type actionTarget struct {
	node          NodeRef
	local, viewer cursorPoint
	modifiers     int
	call          func(string, any) error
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
		t.control.operatorAction(a, epoch, target.modifiers)
		return pressKey(r, target.modifiers, call)
	case actionScroll:
		if r.X != nil || n.BackendNodeID != 0 {
			t.queuePointer(a, epoch, r.Action, target.viewer)
		}
		return call(
			cdpDispatchMouseEvent,
			map[string]any{
				fieldType: "mouseWheel",
				"x":       target.local.x,
				"y":       target.local.y,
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
				map[string]any{fieldType: cdpRawKeyDown, "commands": []string{editSelectAll}},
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
	local, viewer, call := input.local, input.viewer, input.call
	if a.Kind == ActorHuman && r.Action == actionClick {
		input.modifiers = t.clickModifiers(input.modifiers)
	}
	mouse := func(kind, button string, count int) error {
		if kind == cdpMouseMoved || kind == cdpMousePressed && count == 1 {
			t.queuePointer(a, epoch, r.Action, viewer)
		}
		return call(
			cdpDispatchMouseEvent,
			map[string]any{
				fieldType:      kind,
				"x":            local.x,
				"y":            local.y,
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
	var end, endViewer cursorPoint
	if r.Action == actionDrag {
		target, err := t.resolve(ctx, a, r.TargetRef, "")
		if err != nil || target.CDPSessionID != input.node.CDPSessionID {
			return staleRef()
		}
		end, endViewer, err = t.point(ctx, a, target, epoch)
		if err != nil {
			return err
		}
	}
	t.control.operatorAction(a, epoch, input.modifiers)
	for j := 1; j <= count; j++ {
		if err := mouse(cdpMousePressed, mouseButtonLeft, j); err != nil {
			return err
		}
		if r.Action == actionDrag {
			local, viewer = end, endViewer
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
