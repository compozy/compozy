package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
      const selected = text !== "";
      if (new TextEncoder().encode(text).length > 8192) text = "";
      const target = editable(node) ? "field" : selected ? "selection" : image ? "image" : link ? "link" : "page";
      const url = target === "image" ? image.currentSrc : target === "link" ? link.href : "";
      const address = value => typeof value === "string" && value.length <= 8192 ? value : "";
      const link_url = target === "image" || target === "selection" ? address(link?.href) : "";
      return {target,selected,text,url:address(url),link_url,x:event.clientX,y:event.clientY};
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

func (t *liveTab) readMenuTarget(ctx context.Context, m *contextMenu, msg *streamInput) (*menuReport, error) {
	frame, err := t.locateInputFrame(ctx, m.frame, &cursorPoint{msg.X, msg.Y})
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
	m.inputFrame = frame
	c.mu.Unlock()
	args, err := json.Marshal(map[string]any{"id": m.id, "x": frame.x, "y": frame.y})
	if err != nil {
		return nil, err
	}
	var armed bool
	if err := t.evalInputWorld(ctx, m.inputFrame, 0, armMenuScript+"("+string(args)+")", &armed); err != nil || !armed {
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
	if err := t.evalInputWorld(ctx, m.inputFrame, 0, "globalThis.compozyMenu.read()", &report); err != nil {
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
	if err := t.evalInputWorld(ctx, m.inputFrame, epoch, expr, &ok); err != nil {
		return err
	}
	if !ok {
		return staleRef()
	}
	return nil
}
