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
	if reply.ExceptionDetails != nil || json.Unmarshal(reply.Result.Value, &out) != nil {
		return FindResult{}, invalidAction()
	}
	if t.snapshot().VaultTainted || t.loginPinned() {
		return FindResult{}, denied()
	}
	return out, nil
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
  const selection = getSelection();
  if (previous?.range && selection.rangeCount && selection.getRangeAt(0) === previous.range) {
    selection.removeAllRanges();
  }
  delete globalThis.findCursor;
  if (direction === "close" || !document.body) return empty;
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const ranges = [], term = query.toLowerCase();
  let nodes = 10000, left = 500000, truncated = false;
  for (let node; (node = walker.nextNode());) {
    if (--nodes < 0 || left <= 0 || ranges.length === 1000) { truncated = true; break; }
    const element = node.parentElement;
    if (!element || element.closest('script,style,noscript,textarea,select,input,[contenteditable]')) continue;
    if (node.length > left) truncated = true;
    const text = node.data.slice(0, left).toLowerCase();
    left -= node.length;
    for (let start = 0; (start = text.indexOf(term, start)) >= 0; start += term.length) {
      if (start + term.length > node.length) break;
      const range = new Range();
      range.setStart(node, start);
      range.setEnd(node, start + term.length);
      if (!range.getClientRects().length || getComputedStyle(element).visibility !== 'visible') break;
      ranges.push(range);
      if (ranges.length === 1000) { truncated = true; break; }
    }
  }
  const count = ranges.length;
  if (!count) return {...empty, truncated};
  const reverse = direction === "reverse" || direction === "backward";
  const last = previous?.term === term ? previous.index : reverse ? 0 : -1;
  const index = (last + (reverse ? -1 : 1) + count) % count;
  const range = ranges[index];
  selection.removeAllRanges();
  selection.addRange(range);
  range.startContainer.parentElement.scrollIntoView({block:"nearest", inline:"nearest"});
  globalThis.findCursor = {term, index, range};
  return {count, active_index: index + 1, truncated};
}`
