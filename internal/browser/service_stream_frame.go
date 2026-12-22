package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

func (t *liveTab) evalInputWorld(ctx context.Context, m inputFrame, epoch uint64, expression string, out any) error {
	value, err := t.inputWorldValue(ctx, m, epoch, expression)
	if err != nil {
		return err
	}
	if len(value) > EvaluateLimit || json.Unmarshal(value, out) != nil {
		return staleRef()
	}
	return nil
}

func (t *liveTab) inputWorldValue(
	ctx context.Context,
	m inputFrame,
	epoch uint64,
	expression string,
) (json.RawMessage, error) {
	var reply evaluateReply
	params := map[string]any{
		fieldExpression: expression, fieldContextID: m.world, fieldReturnByValue: true, fieldSilent: true,
	}
	if err := t.driver.Call(ctx, m.session, epoch, cdpEvaluate, params, &reply); err != nil {
		return nil, driverError(err)
	}
	if reply.ExceptionDetails != nil {
		return nil, staleRef()
	}
	return reply.Result.Value, nil
}

// Events use frame-local CSS pixels. Input uses the viewport of the target
// session, which can contain several nested same-process frames.
type inputFrame struct {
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

const focusedChildFrame = `(() => {
  let node = document.activeElement;
  while (node?.shadowRoot?.activeElement) node = node.shadowRoot.activeElement;
  return node instanceof HTMLIFrameElement || node instanceof HTMLFrameElement ? node : null;
})()`

// A key follows focus. A context menu follows the pointer. Each descent can
// cross into another process, which has its own CDP session and isolated world.
func (t *liveTab) locateInputFrame(ctx context.Context, main string, point *cursorPoint) (inputFrame, error) {
	f := inputFrame{frame: main}
	if point != nil {
		f.x, f.y, f.inputX, f.inputY = point.x, point.y, point.x, point.y
	}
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
			return inputFrame{}, staleRef()
		}
		f.world = world.ExecutionContextID
		var hit struct {
			Result           struct{ ObjectID, Subtype string }
			ExceptionDetails *struct{}
		}
		eval := map[string]any{
			fieldContextID:  f.world,
			fieldSilent:     true,
			fieldExpression: focusedChildFrame,
		}
		if point != nil {
			eval[fieldExpression] = fmt.Sprintf("%s(%g,%g)", menuFrameAtPoint, f.x, f.y)
		}
		if err := t.driver.Call(ctx, f.session, 0, cdpEvaluate, eval, &hit); err != nil || hit.ExceptionDetails != nil {
			return inputFrame{}, staleRef()
		}
		if hit.Result.Subtype == "null" {
			f.document = t.frameGeneration(f.frame)
			return f, nil
		}
		if hit.Result.ObjectID == "" {
			return inputFrame{}, staleRef()
		}
		child, err := t.childInputFrame(ctx, f, hit.Result.ObjectID, point != nil)
		if err != nil {
			return inputFrame{}, err
		}
		f = child
	}
	return inputFrame{}, staleRef()
}

func (t *liveTab) childInputFrame(
	ctx context.Context,
	parent inputFrame,
	object string,
	pointer bool,
) (child inputFrame, err error) {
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
	child = inputFrame{frame: desc.Node.FrameID, session: parent.session, inputX: parent.inputX, inputY: parent.inputY}
	if pointer {
		child.x, child.y, err = t.childFramePoint(ctx, parent, object)
		if err != nil {
			return child, err
		}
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

func (t *liveTab) childFramePoint(ctx context.Context, parent inputFrame, object string) (float64, float64, error) {
	var reply evaluateReply
	args := map[string]any{
		fieldObjectID: object, fieldFunctionDeclaration: menuFramePoint, fieldReturnByValue: true, fieldSilent: true,
		fieldArguments: []map[string]float64{{fieldValue: parent.x}, {fieldValue: parent.y}},
	}
	var point *struct{ X, Y float64 }
	if err := t.driver.Call(
		ctx,
		parent.session,
		0,
		cdpCallFunctionOn,
		args,
		&reply,
	); err != nil || reply.ExceptionDetails != nil ||
		json.Unmarshal(reply.Result.Value, &point) != nil ||
		point == nil {
		return 0, 0, staleRef()
	}
	return point.X, point.Y, nil
}
