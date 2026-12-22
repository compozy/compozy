package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// Install the listener in the main frame's isolated world. Read the trusted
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
      return {target,text,url:typeof url === "string" && url.length <= 8192 ? url : "",x:event.clientX,y:event.clientY};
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

func (t *liveTab) menuEval(ctx context.Context, world int, epoch uint64, expression string, out any) error {
	var reply evaluateReply
	params := map[string]any{
		fieldExpression: expression, fieldContextID: world, fieldReturnByValue: true, fieldSilent: true,
	}
	if err := t.driver.Call(ctx, "", epoch, cdpEvaluate, params, &reply); err != nil {
		return driverError(err)
	}
	if reply.ExceptionDetails != nil || len(reply.Result.Value) > EvaluateLimit ||
		json.Unmarshal(reply.Result.Value, out) != nil {
		return staleRef()
	}
	return nil
}

func (t *liveTab) readMenuTarget(ctx context.Context, m *contextMenu, msg *streamInput) (*menuReport, error) {
	var world struct{ ExecutionContextID int }
	params := map[string]string{fieldFrameID: m.frame, fieldWorldName: pageWorld}
	if err := t.driver.Call(ctx, "", 0, cdpCreateWorld, params, &world); err != nil {
		return nil, driverError(err)
	}
	if world.ExecutionContextID <= 0 {
		return nil, denied()
	}
	m.world = world.ExecutionContextID
	args, err := json.Marshal(map[string]any{"id": m.id, "x": msg.X, "y": msg.Y})
	if err != nil {
		return nil, err
	}
	var armed bool
	if err := t.menuEval(ctx, m.world, 0, armMenuScript+"("+string(args)+")", &armed); err != nil || !armed {
		return nil, err
	}
	if err := t.dispatchRightClick(ctx, m.epoch, msg); err != nil {
		if errors.Is(err, errInputOpenedDialog) {
			return nil, nil
		}
		return nil, err
	}
	var report *menuReport
	if err := t.menuEval(ctx, m.world, 0, "globalThis.compozyMenu.read()", &report); err != nil {
		return nil, err
	}
	if report == nil || math.Abs(report.X-msg.X) > 1 || math.Abs(report.Y-msg.Y) > 1 {
		return nil, nil
	}
	return report, nil
}

// Both halves run in the same passive queue slot. The user never owns the
// agent's epoch, and no delayed release can land between two agent actions.
func (t *liveTab) dispatchRightClick(ctx context.Context, epoch uint64, msg *streamInput) error {
	press := msg.mouseParams(inputMouse)
	press["buttons"], press["clickCount"] = 2, 1
	release := msg.mouseParams(inputMouse)
	release[fieldType], release["buttons"], release["clickCount"] = cdpMouseReleased, 0, 1
	err := t.dispatchInput(ctx, "", epoch, cdpDispatchMouseEvent, press)
	if t.pauseStreamInput(epoch, cdpDispatchMouseEvent, release) {
		return errInputOpenedDialog
	}
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), DrainTimeout)
	defer cancel()
	if upErr := t.dispatchInput(clean, "", epoch, cdpDispatchMouseEvent, release); upErr != nil {
		return errors.Join(err, upErr)
	}
	return err
}

func (t *liveTab) activateMenuTarget(ctx context.Context, m *contextMenu, action string, epoch uint64) error {
	var ok bool
	// The id is generated by the daemon and the action is an allowlisted constant.
	expr := fmt.Sprintf("globalThis.compozyMenu.apply(%q,%q)", m.id, action)
	if err := t.menuEval(ctx, m.world, epoch, expr, &ok); err != nil {
		return err
	}
	if !ok {
		return staleRef()
	}
	return nil
}
