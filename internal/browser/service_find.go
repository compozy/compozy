package browser

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type FindRequest struct {
	Query     string `json:"query,omitempty"`
	Direction string `json:"direction,omitempty"`
}

type FindResult struct {
	Count       int  `json:"count"`
	ActiveIndex int  `json:"active_index"` // One-based. Zero means no match.
	Truncated   bool `json:"truncated"`
}

// Find never claims control, enters the action journal or passes page text to the caller.
func (m *Manager) Find(ctx context.Context, a Actor, id string, r FindRequest) (FindResult, error) {
	var out FindResult
	if a.Kind != ActorHuman {
		return out, denied()
	}
	if !r.valid() {
		return out, invalidAction()
	}
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return out, err
	}
	if t.snapshot().VaultTainted || t.loginPinned() {
		return out, denied()
	}
	t.findMu.Lock()
	defer t.findMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	t.mu.Lock()
	frame := t.media.mainFrameID
	t.mu.Unlock()
	if frame == "" {
		var tree struct {
			FrameTree struct{ Frame struct{ ID string } }
		}
		if err := t.driver.Call(ctx, "", 0, cdpGetFrameTree, nil, &tree); err != nil {
			return out, driverError(err)
		}
		frame = tree.FrameTree.Frame.ID
	}
	var world struct{ ExecutionContextID int }
	params := map[string]string{fieldFrameID: frame, fieldWorldName: "compozy.find"}
	if err := t.driver.Call(ctx, "", 0, cdpCreateWorld, params, &world); err != nil {
		return out, driverError(err)
	}
	if world.ExecutionContextID <= 0 {
		return out, invalidAction()
	}
	var reply evaluateReply
	input := map[string]any{
		"executionContextId": world.ExecutionContextID, fieldFunctionDeclaration: findPageText,
		fieldArguments: []map[string]any{{fieldValue: r}}, fieldReturnByValue: true, fieldSilent: true,
	}
	if err := t.driver.Call(ctx, "", 0, cdpCallFunctionOn, input, &reply); err != nil {
		return out, driverError(err)
	}
	var match struct {
		FindResult
		Quad []float64 `json:"quad"`
	}
	if reply.ExceptionDetails != nil || json.Unmarshal(reply.Result.Value, &match) != nil {
		return FindResult{}, invalidAction()
	}
	if t.snapshot().VaultTainted || t.loginPinned() {
		return FindResult{}, denied()
	}
	if err := t.highlightMatch(ctx, match.Quad); err != nil {
		return FindResult{}, driverError(err)
	}
	return match.FindResult, nil
}

// The DevTools overlay does not alter DOM selection, clipboard contents or page styles.
func (t *liveTab) highlightMatch(ctx context.Context, quad []float64) error {
	if len(quad) == 0 {
		if !t.findOverlay {
			return nil
		}
		return t.driver.Call(ctx, "", 0, "Overlay.hideHighlight", nil, nil)
	}
	if len(quad) != 8 {
		return invalidAction()
	}
	if !t.findOverlay {
		for _, method := range []string{"DOM.enable", "Overlay.enable"} {
			if err := t.driver.Call(ctx, "", 0, method, nil, nil); err != nil {
				return err
			}
		}
		t.findOverlay = true
	}
	return t.driver.Call(ctx, "", 0, "Overlay.highlightQuad", map[string]any{
		"quad": quad, "color": map[string]any{"r": 255, "g": 192, "b": 0, "a": 0.45},
	}, nil)
}

func (r FindRequest) valid() bool {
	if r.Direction == opClose {
		return r.Query == ""
	}
	if len(r.Query) > 256 || strings.TrimSpace(r.Query) == "" {
		return false
	}
	switch r.Direction {
	case "", directionForward, "reverse", "backward":
		return true
	}
	return false
}

// The isolated world keeps the cursor for this document. Limits also apply when there are no matches.
const findPageText = `function({query, direction}) {
  const empty = {count: 0, active_index: 0, truncated: false};
  const previous = globalThis.findCursor;
  delete globalThis.findCursor;
  if (direction === "close" || !document.body) return empty;
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const term = query.toLowerCase(), ranges = [];
  const pattern = new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), "giu");
  let nodes = 10000, left = 500000, truncated = false;
  let block, text = "", parts = [];
  function collect() {
    let i = 0;
    for (const match of text.matchAll(pattern)) {
      while (parts[i].end <= match.index) i++;
      const range = new Range();
      range.setStart(parts[i].node, match.index - parts[i].start);
      const end = match.index + match[0].length;
      while (parts[i].end < end) i++;
      range.setEnd(parts[i].node, end - parts[i].start);
      if (range.getClientRects().length) ranges.push(range);
      if (ranges.length === 1000) { truncated = true; break; }
    }
    text = "";
    parts = [];
  }
  for (let node; (node = walker.nextNode());) {
    if (--nodes < 0 || left <= 0) { truncated = true; break; }
    const element = node.parentElement;
    if (!node.length || !element ||
        element.closest('script,style,noscript,textarea,select,input,[contenteditable]') ||
        getComputedStyle(element).visibility !== "visible" || !element.getClientRects().length) continue;
    let container = element;
    while (container.parentElement && getComputedStyle(container).display === "inline") {
      container = container.parentElement;
    }
    if (container !== block) {
      collect();
      if (truncated) break;
      block = container;
    }
    const start = text.length;
    text += node.data.slice(0, left);
    parts.push({node, start, end:text.length});
    left -= node.length;
    if (left < 0) truncated = true;
  }
  if (ranges.length < 1000) collect();
  const count = ranges.length;
  if (!count) return {...empty, truncated};
  const reverse = direction === "reverse" || direction === "backward";
  const last = previous?.term === term ? previous.index : reverse ? 0 : -1;
  const index = (last + (reverse ? -1 : 1) + count) % count;
  const range = ranges[index];
  range.startContainer.parentElement.scrollIntoView({block:"nearest", inline:"nearest", behavior:"instant"});
  globalThis.findCursor = {term, index};
  const {left:x, top:y, right:r, bottom:b} = range.getBoundingClientRect();
  return {count, active_index:index + 1, truncated, quad:[x,y,r,y,r,b,x,b]};
}`
