package browser

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"time"
)

type nodeQuads struct{ Content, Border []float64 }

func (t *liveTab) nodeBox(ctx context.Context, sid string, epoch uint64, id int64) (nodeQuads, error) {
	var box struct{ Model nodeQuads }
	params := map[string]int64{fieldBackendNodeID: id}
	err := t.driver.Call(ctx, sid, epoch, "DOM.getBoxModel", params, &box)
	return box.Model, err
}

// The visual viewport origin is in document CSS pixels, including at
// non-default zoom and device scale. Keep fractional offsets for image clips.
func (t *liveTab) viewportOrigin(ctx context.Context, sid string, epoch uint64) (cursorPoint, error) {
	var metrics struct {
		CSSVisualViewport struct{ PageX, PageY float64 }
	}
	if err := t.driver.Call(ctx, sid, epoch, "Page.getLayoutMetrics", nil, &metrics); err != nil {
		return cursorPoint{}, err
	}
	viewport := metrics.CSSVisualViewport
	return cursorPoint{viewport.PageX, viewport.PageY}, nil
}

// Box quads and input use the session viewport. Blink's getNodeForLocation
// takes document coordinates. Only the session root's scroll is missing:
// Blink already accounts for inner scrollers and same-process frames.
func (t *liveTab) nodeAtPoint(ctx context.Context, sid string, epoch uint64, point cursorPoint) (NodeRef, error) {
	origin, err := t.viewportOrigin(ctx, sid, epoch)
	if err != nil {
		return NodeRef{}, err
	}
	args := map[string]int{
		"x": int(math.Round(point.x + origin.x)),
		"y": int(math.Round(point.y + origin.y)),
	}
	var hit NodeRef
	if err := t.driver.Call(ctx, sid, epoch, "DOM.getNodeForLocation", args, &hit); err != nil {
		return NodeRef{}, err
	}
	if hit.BackendNodeID <= 0 {
		return NodeRef{}, staleRef()
	}
	hit.CDPSessionID = sid
	return hit, nil
}

func (t *liveTab) checkHit(
	ctx context.Context,
	a Actor,
	node NodeRef,
	epoch uint64,
	point cursorPoint,
) (cursorPoint, error) {
	hit, err := t.nodeAtPoint(ctx, node.CDPSessionID, epoch, point)
	if err != nil {
		return cursorPoint{}, err
	}
	if hit.BackendNodeID != node.BackendNodeID {
		if err := t.checkDescendant(ctx, a, node, hit, epoch); err != nil {
			return cursorPoint{}, err
		}
	}
	return t.frameOffset(ctx, node.CDPSessionID, &point)
}

// Blink descends through same-process frames itself. At a process boundary
// it returns the frame owner. Only enter a session attached to that owner.
func (t *liveTab) childAtNode(ctx context.Context, node NodeRef) (string, error) {
	t.mu.Lock()
	attached := len(t.frameParents) > 0
	t.mu.Unlock()
	if !attached {
		return "", nil
	}
	var desc struct{ Node struct{ FrameID string } }
	params := map[string]int64{fieldBackendNodeID: node.BackendNodeID, "depth": 0}
	if err := t.driver.Call(ctx, node.CDPSessionID, 0, cdpDescribeNode, params, &desc); err != nil {
		return "", err
	}
	if desc.Node.FrameID != "" {
		t.mu.Lock()
		defer t.mu.Unlock()
		for sid, parent := range t.frameParents {
			if parent == node.CDPSessionID && t.frames[sid] == desc.Node.FrameID {
				return sid, nil
			}
		}
	}
	return "", nil
}

// Each out-of-process frame has a separate viewport. Use its content origin
// for annotation quads. For actions, also reject overlays in parent sessions.
func (t *liveTab) frameOffset(ctx context.Context, sid string, point *cursorPoint) (cursorPoint, error) {
	var offset cursorPoint
	for depth := 0; sid != ""; depth++ {
		t.mu.Lock()
		frame := t.frames[sid]
		parent, attached := t.frameParents[sid]
		t.mu.Unlock()
		if !attached || frame == "" || depth >= 32 {
			return cursorPoint{}, staleRef()
		}
		var owner struct{ BackendNodeID int64 }
		params := map[string]string{fieldFrameID: frame}
		if err := t.driver.Call(ctx, parent, 0, "DOM.getFrameOwner", params, &owner); err != nil {
			return cursorPoint{}, err
		}
		box, err := t.nodeBox(ctx, parent, 0, owner.BackendNodeID)
		if err != nil {
			return cursorPoint{}, err
		}
		if len(box.Content) != 8 {
			return cursorPoint{}, staleRef()
		}
		offset.x += box.Content[0]
		offset.y += box.Content[1]
		if point != nil {
			hit, err := t.nodeAtPoint(ctx, parent, 0, cursorPoint{point.x + offset.x, point.y + offset.y})
			if err != nil {
				return cursorPoint{}, err
			}
			if hit.BackendNodeID != owner.BackendNodeID {
				return cursorPoint{}, staleRef()
			}
		}
		sid = parent
	}
	return offset, nil
}

// Walk from the actual hit so a closed shadow root can lead to its host.
// A checkbox can also receive a click through its associated label.
const hitInsideTarget = `function(hit) {
  if (!this.isConnected || !hit.isConnected || this.ownerDocument !== hit.ownerDocument) return false;
  for (let n = hit; n; n = n.assignedSlot || n.parentNode || (n instanceof ShadowRoot ? n.host : null)) {
    if (n === this) return true;
    if (this.type === "checkbox" && n instanceof HTMLLabelElement && n.control === this) return true;
  }
  return false;
}`

func (t *liveTab) checkDescendant(ctx context.Context, a Actor, node, hit NodeRef, epoch uint64) (err error) {
	if hit.FrameID == "" || node.FrameID != "" && node.FrameID != hit.FrameID {
		return staleRef()
	}
	sid := node.CDPSessionID
	var world struct{ ExecutionContextID int }
	params := map[string]string{fieldFrameID: hit.FrameID, fieldWorldName: pageWorld}
	if err := t.driver.Call(ctx, sid, epoch, cdpCreateWorld, params, &world); err != nil {
		return err
	}
	if world.ExecutionContextID <= 0 {
		return staleRef()
	}
	group := "hit-" + rand.Text()
	defer func() { err = errors.Join(err, t.releaseObjectGroup(ctx, sid, group)) }()
	var objects [2]string
	for i, id := range [...]int64{node.BackendNodeID, hit.BackendNodeID} {
		var reply struct{ Object struct{ ObjectID string } }
		resolve := map[string]any{
			fieldBackendNodeID: id, fieldExecutionContextID: world.ExecutionContextID, fieldObjectGroup: group,
		}
		if err := t.driver.Call(ctx, sid, epoch, cdpResolveNode, resolve, &reply); err != nil {
			return err
		}
		if reply.Object.ObjectID == "" {
			return staleRef()
		}
		objects[i] = reply.Object.ObjectID
	}
	var reply struct {
		Result           struct{ Value bool }
		ExceptionDetails *struct{}
	}
	args := map[string]any{
		fieldObjectID: objects[0], fieldFunctionDeclaration: hitInsideTarget,
		fieldArguments:     []map[string]string{{fieldObjectID: objects[1]}},
		fieldReturnByValue: true, fieldSilent: true,
	}
	if err := t.driver.Call(ctx, sid, epoch, cdpCallFunctionOn, args, &reply); err != nil {
		return err
	}
	if reply.ExceptionDetails != nil {
		return staleRef()
	}
	if !reply.Result.Value {
		return t.covered(ctx, a, node, hit, epoch)
	}
	return nil
}

func (t *liveTab) releaseObjectGroup(ctx context.Context, sid, group string) error {
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	return t.driver.Call(clean, sid, 0, "Runtime.releaseObjectGroup", map[string]string{fieldObjectGroup: group}, nil)
}

// Follow only ancestors. A sibling in the AX response cannot describe the hit.
func (t *liveTab) covered(ctx context.Context, a Actor, node, hit NodeRef, epoch uint64) error {
	registry := t.control.Refs()
	stamp := registry.Begin(a)
	var ax struct{ Nodes []axRecord }
	params := map[string]any{fieldBackendNodeID: hit.BackendNodeID, "fetchRelatives": true}
	if err := t.driver.Call(
		ctx,
		hit.CDPSessionID,
		epoch,
		"Accessibility.getPartialAXTree",
		params,
		&ax,
	); err != nil ||
		len(ax.Nodes) == 0 {
		return staleRef()
	}
	parents := make(map[string]*axRecord, len(ax.Nodes))
	for i := range ax.Nodes {
		parents[ax.Nodes[i].NodeID] = &ax.Nodes[i]
	}
	chosen := &ax.Nodes[0]
	for current, depth := chosen, 0; current != nil && depth < 32; current, depth = parents[current.ParentID], depth+1 {
		if current.BackendDOMNodeID <= 0 || current.Ignored {
			continue
		}
		role := current.Role.text()
		if role == "dialog" || role == "alertdialog" {
			chosen = current
			break
		}
		if chosen.Ignored || chosen.Role.text() == "generic" && current.Name.text() != "" && role != "RootWebArea" {
			chosen = current
		}
	}
	if chosen.BackendDOMNodeID > 0 {
		hit.BackendNodeID = chosen.BackendDOMNodeID
	}
	cover := &TargetCover{
		Role: capChars(t.values.Scrub(chosen.Role.text()), 80),
		Name: capChars(t.values.Scrub(chosen.Name.text()), 240),
	}
	if cover.Role == "" || cover.Role == "none" {
		cover.Role = "element"
	}
	target := "target"
	if record, ok := t.accessibleTarget(ctx, node); ok {
		target = fmt.Sprintf(
			"%s %q",
			capChars(t.values.Scrub(record.Role.text()), 80),
			capChars(t.values.Scrub(record.Name.text()), 240),
		)
	}
	cover.Ref = registry.coverRef(stamp, hit)
	if cover.Ref == "" {
		return staleRef()
	}
	return &Error{
		Code:                   ErrorCodeStaleRef,
		Cause:                  "target_covered",
		Cover:                  cover,
		Phase:                  "execute",
		Retryable:              new(true),
		EffectMayHaveCommitted: new(false),
		Message: fmt.Sprintf(
			"The %s %q covers the %s. Close it or act on it first.",
			cover.Role,
			cover.Name,
			target,
		),
	}
}
