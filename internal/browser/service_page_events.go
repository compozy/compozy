package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"log/slog"
	"strings"
)

const (
	pageWorld         = "compozy.page"
	pageBinding       = "compozyPageEvent"
	contextCreated    = "Runtime.executionContextCreated"
	contextDestroyed  = "Runtime.executionContextDestroyed"
	contextsCleared   = "Runtime.executionContextsCleared"
	pageBindingCalled = "Runtime.bindingCalled"
	iconPrefix        = "data:image/png;base64,"
)

func (t *liveTab) installPageEvents(ctx context.Context) error {
	binding := map[string]string{fieldName: pageBinding, "executionContextName": pageWorld}
	if err := t.driver.Call(ctx, "", 0, "Runtime.addBinding", binding, nil); err != nil {
		return err
	}
	script := observePageScript
	if t.snapshot().Runtime == RuntimeHeadless {
		script += headlessGestures
	}
	params := map[string]any{fieldWorldName: pageWorld, fieldSource: script, "runImmediately": true}
	return t.driver.Call(ctx, "", 0, "Page.addScriptToEvaluateOnNewDocument", params, nil)
}

// Only the main frame in the isolated world can send UI events. The event worker owns pageContext.
func (t *liveTab) pageEvent(e CDPEvent) {
	if e.SessionID != "" || len(e.Params) > 64<<10 {
		return
	}
	var event struct {
		Context struct {
			ID      int
			Name    string
			AuxData struct{ FrameID string }
		}
		ExecutionContextID int
		Name, Payload      string
	}
	if json.Unmarshal(e.Params, &event) != nil {
		return
	}
	switch e.Method {
	case contextCreated:
		t.mu.Lock()
		main := t.media.mainFrameID
		t.mu.Unlock()
		if event.Context.Name == pageWorld && main != "" && event.Context.AuxData.FrameID == main {
			t.pageContext = event.Context.ID
		}
	case contextsCleared:
		t.pageContext = 0
	case contextDestroyed:
		if event.ExecutionContextID == t.pageContext {
			t.pageContext = 0
		}
	case pageBindingCalled:
		if event.Name == pageBinding && t.pageContext != 0 && t.pageContext == event.ExecutionContextID {
			t.documentMessage(event.Payload)
		}
	}
}

type pageMessage struct {
	Type     string  `json:"type"`
	Text     string  `json:"text,omitempty"`
	Selector string  `json:"selector,omitempty"`
	X        float64 `json:"x,omitempty"`
	Y        float64 `json:"y,omitempty"`
	Options  []struct {
		Label    string `json:"label"`
		Value    string `json:"value"`
		Disabled bool   `json:"disabled"`
		Selected bool   `json:"selected"`
	} `json:"options,omitempty"`
}

func (t *liveTab) documentMessage(raw string) {
	var msg pageMessage
	if json.Unmarshal([]byte(raw), &msg) != nil {
		return
	}
	if msg.Type == "title" {
		t.queueMetadata()
		return
	}
	view := t.snapshot()
	if view.VaultTainted || view.Control.LoginReqID != "" {
		return
	}
	switch msg.Type {
	case "icon":
		icon := safePageIcon(msg.Text)
		t.mu.Lock()
		t.info.FaviconURL = icon
		t.mu.Unlock()
		return
	case "clipboard":
		if len(msg.Text) == 0 || len(msg.Text) > 8192 {
			return
		}
	case inputSelectMenu:
		if len(msg.Options) == 0 || len(msg.Options) > 200 || msg.Selector == "" {
			return
		}
	default:
		return
	}
	if t.values.Scrub(raw) != raw {
		return
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for _, v := range t.hub.Viewers() {
		if v.mode == AttachOperate && v.actor.Kind == ActorHuman && v.actor.OwnerKey() == view.Control.Owner {
			if err := v.Window().Control(data); err != nil {
				slog.Debug("Cannot send the browser gesture.", fieldTabID, t.id)
			}
		}
	}
}

func safePageIcon(value string) string {
	encoded, ok := strings.CutPrefix(value, iconPrefix)
	if !ok || len(encoded) > 16<<10 {
		return ""
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 64 || cfg.Height > 64 {
		return ""
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return ""
	}
	return iconPrefix + base64.StdEncoding.EncodeToString(data)
}

// The page fetches only same-origin icons without credentials. The UI receives a bounded PNG.
const observePageScript = `if (window === top) {
  const send = data => compozyPageEvent(JSON.stringify(data));
  let title, href, pending = false;
  async function update() {
    pending = false;
    if (title !== document.title) { title = document.title; send({type:"title"}); }
    const next = document.querySelector('link[rel~="icon" i]')?.href || "";
    if (next === href) return;
    href = next;
    send({type:"icon", text:""});
    if (!next || next.length > 16384) return;
    try {
      const url = new URL(next);
      if (url.protocol !== "data:" && (!/^https?:$/.test(url.protocol) || url.origin !== location.origin)) return;
      const res = await fetch(url, {credentials:"omit", redirect:"error", signal:AbortSignal.timeout(2000)});
      if (!res.ok || !res.body || !res.headers.get("content-type")?.startsWith("image/")) return;
      const reader = res.body.getReader(), chunks = [];
      for (let size = 0;;) {
        const {done, value} = await reader.read();
        if (done) break;
        size += value.length;
        if (size > 65536) { await reader.cancel(); return; }
        chunks.push(value);
      }
      const bitmap = await createImageBitmap(new Blob(chunks), {resizeWidth:32, resizeHeight:32});
      const canvas = document.createElement("canvas");
      canvas.width = canvas.height = 32;
      canvas.getContext("2d").drawImage(bitmap, 0, 0, 32, 32);
      bitmap.close();
      if (href === next) send({type:"icon",text:canvas.toDataURL()});
    } catch {}
  }
  function schedule() {
    if (!pending) { pending = true; setTimeout(update, 100); }
  }
  function watchHead() {
    schedule();
    if (document.head) new MutationObserver(schedule).observe(document.head,
      {subtree:true, childList:true, characterData:true, attributes:true, attributeFilter:["href","rel"]});
  }
  if (document.readyState === "loading") addEventListener("DOMContentLoaded", watchHead, {once:true});
  else watchHead();
}
`

const headlessGestures = `if (window === top) {
  addEventListener("mousedown", event => {
    const select = event.target;
    if (!event.isTrusted || event.button !== 0 || !(select instanceof HTMLSelectElement) ||
        select.multiple || select.size > 1 || select.matches(":disabled") ||
        !select.options.length || select.options.length > 200) return;
    const options = Array.from(select.options, o => ({label:o.label, value:o.value,
      disabled:o.matches(":disabled"), selected:o.selected}));
    const key = crypto.getRandomValues(new Uint32Array(4)).join("-");
    const rect = select.getBoundingClientRect();
    const msg = JSON.stringify({type:"select_menu",options,selector:'[data-compozy-choice="'+key+'"]',
      x:rect.left,y:rect.bottom});
    if (msg.length > 16000) return;
    event.preventDefault();
    select.setAttribute("data-compozy-choice", key);
    select.focus();
    compozyPageEvent(msg);
  }, true);
  addEventListener("copy", event => {
    if (!event.isTrusted || !navigator.userActivation.isActive ||
        document.activeElement?.closest("input,textarea,[contenteditable]")) return;
    const text = getSelection()?.toString();
    if (text && text.length <= 8192) compozyPageEvent(JSON.stringify({type:"clipboard",text}));
  }, true);
}`
