package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif" // Decode GIF favicons with image.Decode.
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"golang.org/x/image/draw"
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
		Disabled bool   `json:"disabled,omitempty"`
		Selected bool   `json:"selected,omitempty"`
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
		t.iconVersion++
		t.info.FaviconURL = icon
		t.mu.Unlock()
		return
	case "icon_url":
		if len(msg.Text) <= 2048 && t.values.Scrub(msg.Text) == msg.Text {
			t.queueIcon(msg.Text)
		}
		return
	case "clipboard":
		if msg.Text == "" || len(msg.Text) > 8192 {
			return
		}
	case inputSelectMenu:
		if len(msg.Options) == 0 || len(msg.Options) > 512 || msg.Selector == "" {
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

type iconRequest struct {
	location string
	version  uint64
}

// Only the event worker produces requests. A newer link supersedes a queued one.
func (t *liveTab) queueIcon(location string) {
	if t.iconRequests == nil || t.manager == nil {
		return
	}
	t.mu.Lock()
	t.iconVersion++
	req := iconRequest{location: location, version: t.iconVersion}
	t.mu.Unlock()
	select {
	case <-t.iconRequests:
	default:
	}
	t.iconRequests <- req
}

func (t *liveTab) watchIcons(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case req := <-t.iconRequests:
			icon := t.fetchIcon(ctx, req.location)
			t.mu.Lock()
			if t.iconVersion == req.version && !t.info.VaultTainted && t.control.Observe().LoginReqID == "" {
				t.info.FaviconURL = icon
			}
			t.mu.Unlock()
		}
	}
}

// The daemon requests only public icon addresses. Resolve once and dial the checked IP.
// Never pass browser cookies, URL credentials, proxy settings or redirect targets.
func (t *liveTab) fetchIcon(ctx context.Context, location string) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	u, err := url.Parse(location)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != schemeHTTPS && u.Scheme != schemeHTTP) {
		return ""
	}
	view := t.snapshot()
	if view.VaultTainted || view.Control.LoginReqID != "" ||
		(strings.HasPrefix(view.URL, "https:") && u.Scheme != schemeHTTPS) {
		return ""
	}
	cfg := t.manager.cfg
	if err := t.checkNavigation(ctx, cfg, NavigationRequest{URL: location, ResourceType: "Image"}); err != nil {
		return ""
	}
	ip, ok := cfg.Guard.iconAddress(ctx, u)
	if !ok {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return ""
	}
	transport := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, ip.String())
		},
	}
	// RoundTrip never follows redirects.
	res, err := transport.RoundTrip(req)
	if err != nil {
		return ""
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			slog.DebugContext(ctx, "Cannot close the icon response.", fieldTabID, t.id)
		}
	}()
	const limit = 64 << 10
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return ""
	}
	return iconPNG(data)
}

func (g NavGuard) iconAddress(ctx context.Context, u *url.URL) (netip.AddrPort, bool) {
	lookup := g.LookupIP
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	host, port := endpoint(u)
	addrs, err := lookup(ctx, "ip", host)
	if err != nil {
		return netip.AddrPort{}, false
	}
	for _, ip := range addrs {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || g.checkResponse(ctx, u.String(), ip.String()) != nil {
			continue
		}
		addr, err := netip.ParseAddrPort(net.JoinHostPort(ip.String(), port))
		if err == nil && addr.Port() != 0 {
			return addr, true
		}
	}
	return netip.AddrPort{}, false
}

func iconPNG(data []byte) string {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 512 || cfg.Height > 512 {
		return ""
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	dst := image.NewRGBA(image.Rect(0, 0, 32, 32))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return ""
	}
	return iconPrefix + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// Chromium decodes same-origin and inline icons. The daemon checks other hosts.
const observePageScript = `if (window === top) {
  const send = data => compozyPageEvent(JSON.stringify(data));
  let title, href, pending = false;
  async function update() {
    pending = false;
    if (title !== document.title) { title = document.title; send({type:"title"}); }
    const next = document.querySelector('link[rel~="icon" i]')?.href ||
      (/^https?:$/.test(location.protocol) ? new URL("/favicon.ico", location.href).href : "");
    if (next === href) return;
    href = next;
    send({type:"icon", text:""});
    if (!next || next.length > 16384) return;
    try {
      const url = new URL(next);
      if (url.protocol !== "data:" && !/^https?:$/.test(url.protocol)) return;
      if (url.username || url.password) return;
      if (url.protocol !== "data:" && url.origin !== location.origin) {
        send({type:"icon_url", text:url.href});
        return;
      }
      const res = await fetch(url, {credentials:"omit", redirect:"error", referrerPolicy:"no-referrer",
        signal:AbortSignal.timeout(2000)});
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
        !select.options.length || select.options.length > 512) return;
    const options = Array.from(select.options, o => ({label:o.label, value:o.value,
      disabled:o.matches(":disabled") || undefined, selected:o.selected || undefined}));
    const key = crypto.getRandomValues(new Uint32Array(4)).join("-");
    const rect = select.getBoundingClientRect();
    const msg = JSON.stringify({type:"select_menu",options,selector:'[data-compozy-choice="'+key+'"]',
      x:rect.left,y:rect.bottom});
    // The binding sends a JSON string inside a CDP envelope. Count escaped UTF-8 bytes.
    if (new TextEncoder().encode(JSON.stringify(msg)).length > 63 * 1024) return;
    event.preventDefault();
    select.setAttribute("data-compozy-choice", key);
    select.focus();
    compozyPageEvent(msg);
  }, true);
  addEventListener("copy", event => {
    if (!event.isTrusted || !navigator.userActivation.isActive) return;
    let field = document.activeElement;
    while (field?.shadowRoot?.activeElement) field = field.shadowRoot.activeElement;
    let text;
    if (field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement) {
      if (field.type === "password" || field.selectionStart === null || field.selectionEnd === null) return;
      text = field.value.slice(field.selectionStart, field.selectionEnd);
    } else {
      text = getSelection()?.toString();
    }
    if (text && new TextEncoder().encode(text).length <= 8192) {
      compozyPageEvent(JSON.stringify({type:"clipboard",text}));
    }
  }, true);
}`
