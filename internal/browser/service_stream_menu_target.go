package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

// Install the listener in the target frame's isolated world. Read the trusted
// event only after Chromium has run the page's own cancellation handlers.
const armMenuScript = `(({id,x,y}) => {
  globalThis.compozyMenu?.dispose();
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 5000);
  const dispose = () => { clearTimeout(timer); controller.abort(); };
  let event, node;
  addEventListener("contextmenu", e => {
    if (!e.isTrusted || e.button !== 2 || Math.abs(e.clientX-x)>1 || Math.abs(e.clientY-y)>1) return;
    event = e;
    node = e.composedPath()[0];
    dispose();
  }, {capture:true, signal:controller.signal});
  const input = el => el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement;
  const editable = el => el.isContentEditable || (input(el) && !el.disabled && !el.readOnly &&
    (el instanceof HTMLTextAreaElement || /^(text|search|tel|url|email|password|number)$/.test(el.type)));
  globalThis.compozyMenu = {dispose,
    read() {
      dispose();
      if (!event || event.defaultPrevented || !(node instanceof Element) || !node.isConnected) return null;
      const link = node.closest("a[href],area[href]");
      const image = node.closest("img");
      let text = "";
      if (input(node)) {
        if (node.type !== "password" && node.selectionStart != null && node.selectionEnd != null)
          text = node.value.slice(node.selectionStart, Math.min(node.selectionEnd, node.selectionStart+8193));
      } else {
        const selection = getSelection();
        if (selection && !selection.isCollapsed && selection.containsNode(node,true))
          text = selection.toString().slice(0,8193);
      }
      if (new TextEncoder().encode(text).length > 8192) text = "";
      const target = editable(node) ? "field" : text ? "selection" : image ? "image" : link ? "link" : "page";
      const url = target === "image" ? image.currentSrc : target === "link" ? link.href : "";
      const address = value => typeof value === "string" && value.length <= 8192 ? value : "";
      const link_url = target === "image" || target === "selection" ? address(link?.href) : "";
      return {target,text,url:address(url),link_url,x:event.clientX,y:event.clientY};
    },
    apply(key, action) {
      if (id !== key || !node?.isConnected || node.ownerDocument !== document) return false;
      delete globalThis.compozyMenu;
      if (editable(node)) {
        const field = input(node) ? node : node.closest("[contenteditable]") || node;
        field.focus({preventScroll:true});
        if (!field.matches(":focus") && !field.contains(document.activeElement)) return false;
        if (action === "paste") return true;
        if (input(field)) { field.select(); return true; }
        getSelection().selectAllChildren(field);
        return true;
      }
      if (action !== "select_all" || !document.body) return false;
      getSelection().selectAllChildren(document.body);
      return true;
    }
  };
  return true;
})`

func (t *liveTab) menuEval(ctx context.Context, m *contextMenu, epoch uint64, expression string, out any) error {
	var reply evaluateReply
	params := map[string]any{
		fieldExpression: expression, fieldContextID: m.world, fieldReturnByValue: true, fieldSilent: true,
	}
	if err := t.driver.Call(ctx, m.session, epoch, cdpEvaluate, params, &reply); err != nil {
		return driverError(err)
	}
	if reply.ExceptionDetails != nil || len(reply.Result.Value) > EvaluateLimit ||
		json.Unmarshal(reply.Result.Value, out) != nil {
		return staleRef()
	}
	return nil
}

func (t *liveTab) readMenuTarget(ctx context.Context, m *contextMenu, msg *streamInput) (*menuReport, error) {
	frame, err := t.locateMenuFrame(ctx, m.frame, msg.X, msg.Y)
	if err != nil {
		return nil, err
	}
	// A navigation can invalidate the pending menu during the frame lookup.
	c := m.viewer.hub.control
	c.mu.Lock()
	if c.page.menu != m {
		c.mu.Unlock()
		return nil, nil
	}
	m.menuFrame = frame
	c.mu.Unlock()
	args, err := json.Marshal(map[string]any{"id": m.id, "x": frame.x, "y": frame.y})
	if err != nil {
		return nil, err
	}
	var armed bool
	if err := t.menuEval(ctx, m, 0, armMenuScript+"("+string(args)+")", &armed); err != nil || !armed {
		return nil, err
	}
	click := *msg
	click.X, click.Y = frame.inputX, frame.inputY
	if err := t.dispatchRightClick(ctx, frame.session, m.epoch, &click); err != nil {
		if errors.Is(err, errInputOpenedDialog) {
			return nil, nil
		}
		return nil, err
	}
	var report *menuReport
	if err := t.menuEval(ctx, m, 0, "globalThis.compozyMenu.read()", &report); err != nil {
		return nil, err
	}
	if report == nil || math.Abs(report.X-frame.x) > 1 || math.Abs(report.Y-frame.y) > 1 {
		return nil, nil
	}
	report.X, report.Y = msg.X, msg.Y
	return report, nil
}

// Both halves run in the same passive queue slot. The user never owns the
// agent's epoch, and no delayed release can land between two agent actions.
func (t *liveTab) dispatchRightClick(ctx context.Context, session string, epoch uint64, msg *streamInput) error {
	press := msg.mouseParams(inputMouse)
	press["buttons"], press["clickCount"] = 2, 1
	release := msg.mouseParams(inputMouse)
	release[fieldType], release["buttons"], release["clickCount"] = cdpMouseReleased, 0, 1
	err := t.dispatchInput(ctx, session, epoch, cdpDispatchMouseEvent, press)
	if t.pauseStreamInput(epoch, cdpDispatchMouseEvent, release) {
		return errInputOpenedDialog
	}
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), DrainTimeout)
	defer cancel()
	if upErr := t.dispatchInput(clean, session, epoch, cdpDispatchMouseEvent, release); upErr != nil {
		return errors.Join(err, upErr)
	}
	return err
}

func (t *liveTab) activateMenuTarget(ctx context.Context, m *contextMenu, action string, epoch uint64) error {
	var ok bool
	// The id is generated by the daemon and the action is an allowlisted constant.
	expr := fmt.Sprintf("globalThis.compozyMenu.apply(%q,%q)", m.id, action)
	if err := t.menuEval(ctx, m, epoch, expr, &ok); err != nil {
		return err
	}
	if !ok {
		return staleRef()
	}
	return nil
}

// Events use frame-local CSS pixels. Input uses the viewport of the target
// session, which can contain several nested same-process frames.
type menuFrame struct {
	frame, session       string
	world                int
	document             uint64
	x, y, inputX, inputY float64
}

const menuFrameAtPoint = `((x,y)=>{
  let node=document.elementFromPoint(x,y);
  while(node?.shadowRoot) {
    const child=node.shadowRoot.elementFromPoint(x,y);
    if (!child || child===node) break;
    node=child;
  }
  return node instanceof HTMLIFrameElement || node instanceof HTMLFrameElement ? node : null;
})`

const menuFramePoint = `function(x,y) {
  if (!this.isConnected || !this.offsetWidth || !this.offsetHeight) return null;
  const rect=this.getBoundingClientRect(), css=getComputedStyle(this);
  if (!rect.width || !rect.height) return null;
  const left=(x-rect.left)*this.offsetWidth/rect.width-this.clientLeft-parseFloat(css.paddingLeft);
  const top=(y-rect.top)*this.offsetHeight/rect.height-this.clientTop-parseFloat(css.paddingTop);
  if (!(left>=0 && top>=0 && left<this.clientWidth && top<this.clientHeight)) return null;
  return {x:left,y:top};
}`

func (t *liveTab) locateMenuFrame(ctx context.Context, main string, x, y float64) (menuFrame, error) {
	f := menuFrame{frame: main, x: x, y: y, inputX: x, inputY: y}
	for range 32 {
		var world struct{ ExecutionContextID int }
		params := map[string]string{fieldFrameID: f.frame, fieldWorldName: pageWorld}
		if err := t.driver.Call(
			ctx,
			f.session,
			0,
			cdpCreateWorld,
			params,
			&world,
		); err != nil ||
			world.ExecutionContextID <= 0 {
			return menuFrame{}, staleRef()
		}
		f.world = world.ExecutionContextID
		var hit struct {
			Result           struct{ ObjectID, Subtype string }
			ExceptionDetails *struct{}
		}
		eval := map[string]any{
			fieldContextID:  f.world,
			fieldSilent:     true,
			fieldExpression: fmt.Sprintf("%s(%g,%g)", menuFrameAtPoint, f.x, f.y),
		}
		if err := t.driver.Call(ctx, f.session, 0, cdpEvaluate, eval, &hit); err != nil || hit.ExceptionDetails != nil {
			return menuFrame{}, staleRef()
		}
		if hit.Result.Subtype == "null" {
			f.document = t.frameGeneration(f.frame)
			return f, nil
		}
		if hit.Result.ObjectID == "" {
			return menuFrame{}, staleRef()
		}
		child, err := t.childMenuFrame(ctx, f, hit.Result.ObjectID)
		if err != nil {
			return menuFrame{}, err
		}
		f = child
	}
	return menuFrame{}, staleRef()
}

func (t *liveTab) childMenuFrame(ctx context.Context, parent menuFrame, object string) (child menuFrame, err error) {
	ref := map[string]string{fieldObjectID: object}
	defer func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(err, t.driver.Call(clean, parent.session, 0, cdpReleaseObject, ref, nil))
	}()
	var desc struct{ Node struct{ FrameID string } }
	if err = t.driver.Call(ctx, parent.session, 0, cdpDescribeNode, ref, &desc); err != nil || desc.Node.FrameID == "" {
		return child, staleRef()
	}
	var reply evaluateReply
	args := map[string]any{
		fieldObjectID: object, fieldFunctionDeclaration: menuFramePoint, fieldReturnByValue: true, fieldSilent: true,
		fieldArguments: []map[string]float64{{fieldValue: parent.x}, {fieldValue: parent.y}},
	}
	var point *struct{ X, Y float64 }
	if err = t.driver.Call(
		ctx,
		parent.session,
		0,
		cdpCallFunctionOn,
		args,
		&reply,
	); err != nil || reply.ExceptionDetails != nil ||
		json.Unmarshal(reply.Result.Value, &point) != nil ||
		point == nil {
		return child, staleRef()
	}
	child = menuFrame{
		frame:   desc.Node.FrameID,
		session: parent.session,
		x:       point.X,
		y:       point.Y,
		inputX:  parent.inputX,
		inputY:  parent.inputY,
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for session, frame := range t.frames {
		if frame == child.frame && session != "" && session != parent.session {
			child.session = session
			child.inputX, child.inputY = child.x, child.y
			break
		}
	}
	return child, nil
}
