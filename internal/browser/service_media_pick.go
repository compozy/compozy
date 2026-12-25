package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
)

type MediaElement struct {
	TargetID  string `json:"target_id"`
	Selector  string `json:"selector"`
	TagName   string `json:"tag_name"`
	HTML      string `json:"html_preview"`
	Styles    string `json:"styles"`
	Role      string `json:"role"`
	Name      string `json:"name"`
	Component string `json:"component_name,omitempty"`
	Source    string `json:"source,omitempty"`
	Summary   string `json:"summary"`
	target    PickedTarget
}

type MediaSelection struct {
	Element  *MediaElement  `json:"element,omitempty"`
	Elements []MediaElement `json:"elements,omitempty"`
	Quads    [][]float64    `json:"quads"`
}

func (t *liveTab) pickMedia(ctx context.Context, r MediaPick) (result MediaSelection, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	nodes, err := t.pickNodes(ctx, r)
	if err != nil {
		return result, err
	}
	state := &t.media.annotation
	result.Quads = [][]float64{}
	for _, node := range nodes {
		quad, err := t.mediaQuad(ctx, node.CDPSessionID, node.BackendNodeID)
		if err != nil {
			return result, err
		}
		elem, err := t.describePick(ctx, node)
		if err != nil {
			return result, err
		}
		for id, prior := range state.picked {
			if prior.target.Binding == elem.target.Binding && prior.target.SessionID == elem.target.SessionID {
				elem.TargetID = id
				break
			}
		}
		if elem.TargetID == "" {
			if len(state.picked) >= MaxAnnotationElements {
				return result, invalidAction()
			}
			elem.TargetID = "pick_" + rand.Text()
		}
		state.picked[elem.TargetID] = elem
		if r.Region == nil {
			result.Element = &elem
		} else {
			result.Elements = append(result.Elements, elem)
		}
		result.Quads = append(result.Quads, quad)
	}
	return result, nil
}

func (t *liveTab) mediaQuad(ctx context.Context, sid string, node int64) ([]float64, error) {
	box, err := t.nodeBox(ctx, sid, 0, node)
	if err != nil {
		return nil, err
	}
	q := box.Border
	if len(q) != 8 {
		q = box.Content
	}
	if len(q) != 8 {
		return nil, staleRef()
	}
	offset, err := t.frameOffset(ctx, sid, nil)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(q); i += 2 {
		q[i] += offset.x
		q[i+1] += offset.y
	}
	return q, nil
}

func quadRect(q []float64) AnnotationRect {
	x, y, right, bottom := q[0], q[1], q[0], q[1]
	for i := 2; i < 8; i += 2 {
		x = math.Min(x, q[i])
		right = math.Max(right, q[i])
		y = math.Min(y, q[i+1])
		bottom = math.Max(bottom, q[i+1])
	}
	return AnnotationRect{X: x, Y: y, Width: right - x, Height: bottom - y}
}

const pickMetadata = `function(){
 if(!this.isConnected || this.nodeType!==1) return null;
 const path=[];
 for(let e=this;e && path.length<20;e=e.parentElement){
   if(e.id){path.unshift("#"+CSS.escape(e.id));break}
   let i=1;
   for(let prev=e.previousElementSibling;prev;prev=prev.previousElementSibling) if(prev.localName===e.localName)i++;
   path.unshift(CSS.escape(e.localName)+":nth-of-type("+i+")");
 }
 const style=getComputedStyle(this);
 const styles=["display","position","width","height","font","color","background-color",
   "line-height","margin","padding","gap","border-radius","opacity"]
   .map(k=>k+": "+style.getPropertyValue(k)).join("; ");
 const html=this.matches("input[type=password]")?"<input type=password>":this.outerHTML.slice(0,4000);
 return {selector:path.join(" > ").slice(0,4000),tag_name:this.localName,html_preview:html,styles:styles.slice(0,4000)};
}`

const pickReact = `function(){
 const key=Object.keys(this).find(k=>k.startsWith("__reactFiber$")||k.startsWith("__reactInternalInstance$"));
 if(!key)return {};
 for(let f=this[key],i=0;f && i<50;f=f.return,i++){
   const t=f.type;
   if(!t || typeof t==="string")continue;
   const name=t.displayName||t.name||t.render?.displayName||t.render?.name;
   if(typeof name!=="string")continue;
   const s=f._debugSource||f._debugOwner?._debugSource;
   const pathOf=value=>{
     if(typeof value!=="string")return "";
     try{return new URL(value, location.href).pathname;}catch{return "";}
   };
   let source=pathOf(s?.fileName);
   if(source)source+=":"+(s.lineNumber||0)+":"+(s.columnNumber||0);
   else {
     const stack=f._debugStack?.stack||f._debugOwner?._debugStack?.stack;
     for(const frame of typeof stack==="string"?stack.split("\n"):[]){
       const match=frame.match(/(?:\(|@|\s)((?:https?:\/\/|file:\/\/|\/)[^\n]*?):(\d+):(\d+)\)?$/);
       if(!match)continue;
       const path=pathOf(match[1]);
       if(!path||/(?:\/node_modules\/|\/react(?:-dom)?(?:[.-]|\/)|\/react-refresh)/.test(path))continue;
       source=path+":~"+match[2]+":"+match[3];
       break;
     }
   }
   return {component_name:name.slice(0,300),source:source.slice(0,1000)};
 }
 return {};
}`

func (t *liveTab) accessibleTarget(ctx context.Context, node NodeRef) (axRecord, bool) {
	var ax struct{ Nodes []axRecord }
	params := map[string]any{fieldBackendNodeID: node.BackendNodeID, "fetchRelatives": false}
	err := t.driver.Call(ctx, node.CDPSessionID, 0, "Accessibility.getPartialAXTree", params, &ax)
	if err != nil || len(ax.Nodes) == 0 {
		return axRecord{}, false
	}
	return ax.Nodes[0], true
}

func (t *liveTab) describePick(ctx context.Context, node NodeRef) (element MediaElement, err error) {
	state := &t.media.annotation
	sid := node.CDPSessionID
	params := map[string]any{fieldBackendNodeID: node.BackendNodeID}
	var resolved struct{ Object struct{ ObjectID string } }
	if err := t.driver.Call(ctx, sid, 0, cdpResolveNode, params, &resolved); err != nil {
		return element, err
	}
	obj := resolved.Object.ObjectID
	if obj == "" {
		return element, staleRef()
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(
			err,
			t.driver.Call(release, sid, 0, cdpReleaseObject, map[string]string{fieldObjectID: obj}, nil),
		)
	}()
	read := func(ctx context.Context, fn string) (map[string]any, error) {
		var reply struct {
			Result           struct{ Value map[string]any }
			ExceptionDetails *struct{}
		}
		args := map[string]any{
			fieldObjectID:            obj,
			fieldFunctionDeclaration: fn,
			fieldReturnByValue:       true,
			fieldSilent:              true,
		}
		if err := t.driver.Call(ctx, sid, state.epoch, cdpCallFunctionOn, args, &reply); err != nil {
			return nil, err
		}
		if reply.ExceptionDetails != nil || reply.Result.Value == nil {
			return nil, staleRef()
		}
		return reply.Result.Value, nil
	}
	fields, err := read(ctx, pickMetadata)
	if err != nil {
		return element, err
	}
	if target, ok := t.accessibleTarget(ctx, node); ok {
		fields[fieldRole], fields[fieldName] = target.Role.text(), target.Name.text()
	}
	probe, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if react, err := read(probe, pickReact); err == nil {
		for _, key := range []string{fieldComponentName, fieldSource} {
			if value, ok := react[key]; ok {
				fields[key] = value
			}
		}
	}
	return t.pickElement(node, fields)
}

const marqueeScript = `(r=>{
 const nodes=[];
 const walker=document.createTreeWalker(document.body,NodeFilter.SHOW_ELEMENT);
 for(let n=walker.nextNode(),i=0;n && nodes.length<20 && i<50000;n=walker.nextNode(),i++){
   if(n.childElementCount)continue;
   const b=n.getBoundingClientRect();
   if(b.width>0 && b.height>0 && b.left<r.X+r.Width && b.right>r.X && b.top<r.Y+r.Height && b.bottom>r.Y)nodes.push(n);
 }
 return nodes;
})`

func (t *liveTab) marqueeNodes(ctx context.Context, region AnnotationRect) (nodes []NodeRef, err error) {
	if _, err := region.pixels(1); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(region)
	if err != nil {
		return nil, err
	}
	group := "marquee-" + rand.Text()
	defer func() {
		err = errors.Join(err, t.releaseObjectGroup(ctx, "", group))
	}()
	var reply struct{ Result struct{ ObjectID string } }
	if err := t.driver.Call(
		ctx,
		"",
		t.media.annotation.epoch,
		cdpEvaluate,
		map[string]any{fieldExpression: marqueeScript + "(" + string(raw) + ")", fieldObjectGroup: group},
		&reply,
	); err != nil {
		return nil, err
	}
	if reply.Result.ObjectID == "" {
		return nil, staleRef()
	}
	var props struct {
		Result []struct {
			Value struct{ ObjectID, Subtype string }
		}
	}
	if err := t.driver.Call(
		ctx,
		"",
		0,
		"Runtime.getProperties",
		map[string]any{fieldObjectID: reply.Result.ObjectID, "ownProperties": true},
		&props,
	); err != nil {
		return nil, err
	}
	for _, prop := range props.Result {
		if prop.Value.Subtype != "node" {
			continue
		}
		var item struct {
			Node struct {
				BackendNodeID int64
				FrameID       string
			}
		}
		if err := t.driver.Call(
			ctx,
			"",
			0,
			cdpDescribeNode,
			map[string]string{fieldObjectID: prop.Value.ObjectID},
			&item,
		); err != nil {
			return nil, err
		}
		nodes = append(nodes, NodeRef{BackendNodeID: item.Node.BackendNodeID, FrameID: item.Node.FrameID})
		if len(nodes) == MaxMarqueeLeaves {
			break
		}
	}
	return nodes, nil
}

func (t *liveTab) pickNodes(ctx context.Context, r MediaPick) ([]NodeRef, error) {
	if r.Region != nil {
		if r.X != nil || r.Y != nil {
			return nil, invalidAction()
		}
		return t.marqueeNodes(ctx, *r.Region)
	}
	v := t.pageViewport()
	if r.X == nil || r.Y == nil ||
		!(*r.X >= 0 && *r.X < float64(v.Width) && *r.Y >= 0 && *r.Y < float64(v.Height)) {
		return nil, invalidAction()
	}
	node, err := t.pickPoint(ctx, cursorPoint{*r.X, *r.Y})
	if err != nil {
		return nil, err
	}
	return []NodeRef{node}, nil
}

func (t *liveTab) pickPoint(ctx context.Context, point cursorPoint) (NodeRef, error) {
	var sid string
	for range 32 {
		node, err := t.nodeAtPoint(ctx, sid, 0, point)
		if err != nil {
			return NodeRef{}, err
		}
		child, err := t.childAtNode(ctx, node)
		if err != nil {
			return NodeRef{}, err
		}
		if child == "" {
			return node, nil
		}
		box, err := t.nodeBox(ctx, sid, 0, node.BackendNodeID)
		if err != nil {
			return NodeRef{}, err
		}
		q := box.Content
		if len(q) != 8 {
			return NodeRef{}, staleRef()
		}
		if point.x < q[0] || point.x >= q[4] || point.y < q[1] || point.y >= q[5] {
			return node, nil
		}
		point.x -= q[0]
		point.y -= q[1]
		sid = child
	}
	return NodeRef{}, staleRef()
}

func (t *liveTab) pickElement(node NodeRef, fields map[string]any) (element MediaElement, err error) {
	sid := node.CDPSessionID
	state := &t.media.annotation
	clean, err := SanitizePickedElement(fields, t.values)
	if err != nil {
		return element, err
	}
	if clean[fieldSelector] == "" || clean[fieldTagName] == "" {
		return element, staleRef()
	}
	summary := capChars(strings.TrimSpace(clean[fieldTagName]+" "+clean[fieldName]+" "+clean[fieldComponentName]), 500)
	element = MediaElement{
		Selector:  clean[fieldSelector],
		TagName:   clean[fieldTagName],
		HTML:      clean["html_preview"],
		Styles:    clean["styles"],
		Role:      clean[fieldRole],
		Name:      clean[fieldName],
		Component: clean[fieldComponentName],
		Source:    clean[fieldSource],
		Summary:   summary,
	}
	element.target = PickedTarget{
		SessionID: sid,
		Selector:  element.Selector,
		Summary:   summary,
		Binding: FocusedReceiverBinding{
			FrameID:       node.FrameID,
			BackendNodeID: node.BackendNodeID,
			DocumentGen:   state.doc,
		},
	}
	return element, nil
}
