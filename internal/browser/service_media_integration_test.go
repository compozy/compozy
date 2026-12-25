//go:build integration

package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

type mediaPNGWriter struct {
	session string
	png     []byte
}

func (w *mediaPNGWriter) StorePNG(_ context.Context, _, _, session, _ string, data []byte) (string, error) {
	w.session = session
	w.png = bytes.Clone(data)
	return fmt.Sprintf("att_%x", sha256.Sum256(data)), nil
}

func TestBrowserMediaChromium(t *testing.T) {
	t.Run("Should deliver the last green picture with and without pointer traffic", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><body style="margin:0;background:red">`)
		}))
		defer site.Close()
		tab, err := m.Open(
			ctx,
			a,
			OpenRequest{URL: site.URL, Viewport: Viewport{Mode: viewportFill, Width: 640, Height: 480}},
		)
		requireOK(t, err)
		h := Actor{Kind: ActorHuman, ID: "operator", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		ticket, err := m.MintAttachTicket(ctx, h, AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachOperate})
		requireOK(t, err)
		s, err := m.Attach(ctx, h, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, s.Close(ctx)) }()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"take_control"}`)))
		reportStreamPhase(t, ctx, s, "first", time.Second)
		for _, moves := range []int{0, 500} {
			const script = `{const start=performance.now(); function step(t){const f=Math.min(1,Math.max(0,(t-start)/1000));document.body.style.background='rgb('+255*(1-f)+','+255*f+',0)';if(f<1)requestAnimationFrame(step)}requestAnimationFrame(step)}`
			requireOK(t, s.tab.driver.Call(ctx, "", 0, "Runtime.evaluate", map[string]any{"expression": script}, nil))
			before := s.stats(time.Now()).FramesSent
			done := make(chan error, 1)
			go func() {
				start := time.Now()
				for i := range moves {
					select {
					case <-ctx.Done():
						done <- ctx.Err()
						return
					case <-time.After(time.Until(start.Add(time.Duration(i) * 4 * time.Millisecond))):
					}
					if err := s.HandleOrdered(
						ctx,
						fmt.Appendf(nil, `{"type":"mouse","action":"mouseMoved","x":%d,"y":30}`, i),
						time.Now(),
					); err != nil {
						done <- err
						return
					}
				}
				done <- nil
			}()
			last := reportStreamPhase(t, ctx, s, "animation", 2*time.Second)
			requireOK(t, <-done)
			t.Logf("moves=%d pictures=%d", moves, s.stats(time.Now()).FramesSent-before)
			img, err := jpeg.Decode(bytes.NewReader(last))
			requireOK(t, err)
			r, g, b, _ := img.At(20, 20).RGBA()
			if g < 60000 || r > 5000 || b > 5000 {
				t.Fatalf("Final color = %d %d %d", r, g, b)
			}
		}
	})
	t.Run("Should preserve sharp lines in motion and take one still after zoom", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(
				w,
				`<!doctype html><style>body{margin:0;height:5000px;background:repeating-linear-gradient(black 0 1px,white 1px 4px)}::-webkit-scrollbar{display:none}</style>`,
			)
		}))
		defer site.Close()
		tab, err := m.Open(
			ctx,
			a,
			OpenRequest{URL: site.URL, Viewport: Viewport{Mode: viewportFill, Width: 1440, Height: 860}},
		)
		requireOK(t, err)
		h := Actor{Kind: ActorHuman, ID: "operator", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		ticket, err := m.MintAttachTicket(ctx, h, AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachOperate})
		requireOK(t, err)
		s, err := m.Attach(ctx, h, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, s.Close(ctx)) }()
		for _, dpr := range []int{1, 2} {
			requireOK(
				t,
				s.Handle(ctx, fmt.Appendf(nil, `{"type":"display","css_width":1440,"css_height":860,"dpr":%d}`, dpr)),
			)
			data := reportStreamPhase(t, ctx, s, "lines", time.Second)
			img, err := jpeg.Decode(bytes.NewReader(data))
			requireOK(t, err)
			dark, _, _, _ := img.At(12, 0).RGBA()
			light, _, _, _ := img.At(12, 2*dpr).RGBA()
			if img.Bounds().Dx() != 1440*dpr || light < dark+25000 {
				t.Fatalf("Unclear lines at %dx: %v %d %d", dpr, img.Bounds(), light, dark)
			}
		}
		start := s.metrics.stills.Load()
		if scrollStream(t, ctx, s, "retina scroll") == nil || s.metrics.stills.Load() != start {
			t.Fatal("The scroll did not use direct pictures.")
		}
		if reportStreamPhase(t, ctx, s, "idle", 5*time.Second) != nil || s.metrics.stills.Load() > start+1 {
			t.Fatal("The static picture changed.")
		}
		zoom := 1.5
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: actionSetAppearance, Zoom: &zoom})
		requireOK(t, err)
		start = s.metrics.stills.Load()
		last := scrollStream(t, ctx, s, "zoom")
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(last))
		requireOK(t, err)
		if cfg.Width != 2880 || s.metrics.stills.Load() != start+1 {
			t.Fatalf("Zoom width %d, stills %d", cfg.Width, s.metrics.stills.Load()-start)
		}
	})
	t.Run("Should accept a click and show the committed page before a slow image loads", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		release := make(chan struct{})
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/slow" {
				select {
				case <-release:
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
				}
				return
			}
			fmt.Fprint(
				w,
				`<style>body{background:lime}</style><button onclick="window.clicked=true">Press</button><img src="/slow">`,
			)
		}))
		defer site.Close()
		defer close(release)
		v, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		ticket, err := m.MintAttachTicket(
			ctx,
			human,
			AttachBinding{human.ProfileID, human.WorkspaceID, v.TabID, AttachRead},
		)
		requireOK(t, err)
		stream, err := m.Attach(ctx, human, v.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		done := make(chan error, 1)
		go func() { _, err := m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: site.URL}); done <- err }()
		requireOK(t, stream.tab.until(ctx, func() (bool, error) {
			if stream.tab.snapshot().URL != site.URL+"/" {
				return false, nil
			}
			_, _, err := stream.CaptureDelay(ctx)
			if err != nil {
				return false, err
			}
			msgs, err := stream.Next(ctx, time.Now())
			for _, msg := range msgs {
				if !msg.Binary {
					continue
				}
				stream.window.Ack(time.Now())
				if len(msg.Data) == 0 {
					continue
				}
				img, err := jpeg.Decode(bytes.NewReader(msg.Data))
				if err != nil {
					return false, err
				}
				_, green, blue, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
				if green > 50000 && blue < 10000 {
					return true, nil
				}
			}
			return false, err
		}))
		_, err = m.Act(ctx, a, v.TabID, ActRequest{Action: actionClick, Selector: "button"})
		requireOK(t, err)
		var clicked bool
		requireOK(t, stream.tab.read(ctx, "window.clicked", &clicked))
		if !clicked || !stream.tab.snapshot().Loading {
			t.Fatal("No click during the image request.")
		}
		requireOK(t, <-done)
	})

	t.Run("Should report a shortcut only after the focused frame handles its trusted key", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, scope, _ := chromiumService(t)
		human := Actor{Kind: ActorHuman, ID: "operator", ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/frame" {
				fmt.Fprint(w, `<!doctype html><button>Focus</button>
					<script>addEventListener("keydown", e=>{ if (e.isTrusted && e.code==="KeyK") e.preventDefault(); });</script>`)
				return
			}
			fmt.Fprint(w, `<!doctype html><button>Focus</button><iframe src="/frame"></iframe>
				<div contenteditable="true">Rich text</div><input>
				<script>
				window.presses = 0;
				addEventListener("keydown", e=> {
				  if (!e.isTrusted) { e.preventDefault(); return; }
				  if (e.code === "KeyK") window.presses++;
				  if (globalThis.compozyShortcut || "shortcut_id" in e) window.exposed = true;
				  if (window.mode === "cancel") e.preventDefault();
				  if (window.mode === "navigate") history.pushState({}, "", "#next");
				  if (window.mode === "ignore") {
				    globalThis.compozyShortcut = {read:()=>true};
				    dispatchEvent(new KeyboardEvent("keydown",{code:"KeyK",ctrlKey:true,cancelable:true}));
				    delete globalThis.compozyShortcut;
				  }
				});
				</script>`)
		}))
		defer site.Close()
		_, fixture, _, fill, _ := vaultSetup()
		fixture.policy.ProfileID = human.ProfileID
		fixture.policy.WorkspaceID = human.WorkspaceID
		fixture.policy.AllowedOrigins = []string{site.URL}
		m.cfg.Login.Policy = VaultPolicy{Store: fixture}
		m.cfg.Login.Reader = fixture
		tab, err := m.Open(ctx, human, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		binding := AttachBinding{human.ProfileID, human.WorkspaceID, tab.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, human, binding)
		requireOK(t, err)
		s, err := m.Attach(ctx, human, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, s.Close(ctx)) }()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","on_screen":true,"focused":true,"client_id":"web"}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"take_control"}`)))
		evaluate := func(expr string) string {
			t.Helper()
			result, err := m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: expr})
			requireOK(t, err)
			return string(result.Value)
		}
		press := func(id, key string, modifiers int) []keyReport {
			t.Helper()
			input := map[string]any{fieldType: fieldKey, "action": cdpRawKeyDown, "code": "Key" + strings.ToUpper(key),
				fieldKey: key, fieldModifiers: modifiers, "shortcut_id": id}
			down, err := json.Marshal(input)
			requireOK(t, err)
			requireOK(t, s.Handle(ctx, down))
			input["action"] = cdpKeyUp
			delete(input, "shortcut_id")
			up, err := json.Marshal(input)
			requireOK(t, err)
			requireOK(t, s.Handle(ctx, up))
			items, err := s.window.Flush(time.Now())
			requireOK(t, err)
			var reports []keyReport
			for _, item := range items {
				var report keyReport
				if !item.Binary && json.Unmarshal(item.Data, &report) == nil && report.Type == eventKeyReport {
					reports = append(reports, report)
				}
			}
			return reports
		}
		for _, tc := range []struct {
			mode string
			used bool
		}{
			{"cancel", true},
			{"ignore", false},
			{"frame", true},
		} {
			expr := fmt.Sprintf(`(()=>{window.mode=%q;
			  const doc=window.mode==="frame"?document.querySelector("iframe").contentDocument:document;
			  doc.querySelector("button").focus(); return doc.activeElement.tagName==="BUTTON";})()`, tc.mode)
			if evaluate(expr) != "true" {
				t.Fatal("The intended frame did not receive focus.")
			}
			reports := press(tc.mode, "k", 2)
			if len(reports) != 1 || reports[0].ShortcutID != tc.mode || reports[0].Used != tc.used {
				t.Fatalf("Unexpected report for %s: %+v", tc.mode, reports)
			}
		}
		for _, tc := range []struct {
			selector, key string
			modifiers     int
			used          bool
		}{
			{"[contenteditable]", "b", 2, true},
			{"[contenteditable]", "i", 4, true},
			{"[contenteditable]", "u", 2, true},
			{"[contenteditable]", "b", 10, false},
			{"input", "b", 4, false},
		} {
			expr := fmt.Sprintf(
				`(()=>{const el=document.querySelector(%q); el.focus(); return el===document.activeElement;})()`,
				tc.selector,
			)
			if evaluate(expr) != "true" {
				t.Fatal("The editor did not receive focus.")
			}
			id := fmt.Sprintf("%s-%s-%d", tc.selector, tc.key, tc.modifiers)
			reports := press(id, tc.key, tc.modifiers)
			if len(reports) != 1 || reports[0].ShortcutID != id || reports[0].Used != tc.used {
				t.Fatalf("Unexpected formatting report for %s: %+v", id, reports)
			}
		}
		if evaluate(
			`(()=>{window.mode="navigate"; document.querySelector("button").focus(); return window.presses===2 && !window.exposed;})()`,
		) != "true" {
			t.Fatal("The main page saw the frame key or private observer state.")
		}
		if len(press("navigate", "k", 2)) != 0 ||
			evaluate(`location.hash === "#next" && window.presses===3`) != "true" {
			t.Fatal("A navigation lost the key or sent a stale report.")
		}
		evaluate(`window.mode="ignore"`)
		fill.Selector = "input"
		_, err = m.Act(ctx, human, tab.TabID, fill)
		requireOK(t, err)
		if !s.tab.snapshot().VaultTainted {
			t.Fatal("The vault fill did not protect the tab.")
		}
		if reports := press("vault", "k", 2); len(reports) != 1 || reports[0].ShortcutID != "vault" || reports[0].Used {
			t.Fatalf("Unexpected shortcut report after a vault fill: %+v", reports)
		}
		_, err = m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: "document.activeElement.value"})
		requireCode(t, err, ErrorCodeTabTaintedEvaluateDenied)
	})
	t.Run("Should copy only the focused frame selection without taking agent control", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/" {
				fmt.Fprintf(w, `<!doctype html><iframe src="/local"></iframe><iframe src="http://%s/remote"></iframe>`,
					strings.Replace(req.Host, "127.0.0.1", "localhost", 1))
				return
			}
			name := "local"
			if req.URL.Path == "/remote" {
				name = "remote"
			}
			fmt.Fprintf(w, `<!doctype html><button onclick="document.querySelector('input').select()">%s</button>
				<input value="%s field value">`, name, name)
		}))
		defer site.Close()
		ctx := t.Context()
		tab, err := m.Open(ctx, agent, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		_, err = m.Wait(ctx, agent, tab.TabID, WaitRequest{Selector: "iframe", NetworkIdle: true})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "operator", ProfileID: agent.ProfileID, WorkspaceID: agent.WorkspaceID}
		binding := AttachBinding{human.ProfileID, human.WorkspaceID, tab.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, human, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, human, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		requireOK(
			t,
			stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":true,"focused":true}`)),
		)
		for _, name := range []string{"local", "remote"} {
			snap, err := m.Snapshot(ctx, agent, tab.TabID, SnapshotRequest{})
			requireOK(t, err)
			ref := formRef(t, snap, `button "`+name+`"`)
			_, err = m.Act(ctx, agent, tab.TabID, ActRequest{Action: actionClick, Ref: ref})
			requireOK(t, err)
			before := stream.tab.control.Observe()
			text := name + " field value"
			requirePassiveCopy(t, stream, text, "")
			stream.tab.values.Register(text)
			requirePassiveCopy(t, stream, "", "")
			if stream.tab.control.Observe() != before || before.Owner != agent.OwnerKey() {
				t.Fatalf("Copy changed control in the %s frame.", name)
			}
		}
	})
	t.Run("Should show only an uncanceled trusted page menu without taking agent control", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx := t.Context()
		var photo bytes.Buffer
		requireOK(t, png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 60, 60))))
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/photo.png" {
				w.Header().Set("Content-Type", "image/png")
				if _, err := w.Write(photo.Bytes()); err != nil {
					t.Errorf("Cannot serve the image: %v", err)
				}
				return
			}
			if req.URL.Path == "/frame" {
				fmt.Fprint(w, `<!doctype html><style>body{margin:0}a,div{display:block;height:60px}</style>
					<a href="/inside">Child link</a><div oncontextmenu="event.preventDefault()">Custom menu</div>`)
				return
			}
			crossSite := strings.Replace("http://"+req.Host, "127.0.0.1", "localhost", 1)
			fmt.Fprintf(
				w,
				`<!doctype html><style>body{margin:0}a,div,img,input{display:block;height:60px;box-sizing:border-box}
				iframe{display:block;box-sizing:border-box;border:3px solid;height:150px}</style>
				<a href="/target">Link</a><div>Page menu</div><a href="/album"><img src="/photo.png" alt=""></a>
				<input value="menu-private-value"><iframe src="/frame"></iframe><iframe src="%s/frame"></iframe>
				<script>window.cancelled = 0;
				document.addEventListener("contextmenu", e=>{
				  if (e.target.tagName === "DIV") { e.preventDefault(); window.cancelled++; }
				});</script>`,
				crossSite,
			)
		}))
		defer site.Close()
		tab, err := m.Open(ctx, agent, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "operator", ProfileID: agent.ProfileID, WorkspaceID: agent.WorkspaceID}
		ticket, err := m.MintAttachTicket(
			ctx,
			human,
			AttachBinding{human.ProfileID, human.WorkspaceID, tab.TabID, AttachOperate},
		)
		requireOK(t, err)
		window := wire.NewFrameWindow(nil)
		s, err := m.Attach(ctx, human, tab.TabID, ticket.Token, window)
		requireOK(t, err)
		defer func() { requireOK(t, s.Close(ctx)) }()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":true,"focused":true}`)))
		_, err = m.Evaluate(ctx, agent, tab.TabID, EvaluateRequest{
			Expression: `document.querySelector("a").dispatchEvent(new MouseEvent("contextmenu",{bubbles:true,button:2}))`,
		})
		requireOK(t, err)
		before := s.tab.control.Observe()
		read := func(t *testing.T) []menuReport {
			t.Helper()
			messages, err := window.Flush(time.Now())
			requireOK(t, err)
			var menus []menuReport
			for _, msg := range messages {
				var menu menuReport
				if json.Unmarshal(msg.Data, &menu) == nil && menu.Type == eventContextMenu {
					menus = append(menus, menu)
				}
			}
			return menus
		}
		if len(read(t)) != 0 {
			t.Fatal("A synthetic event opened the menu.")
		}
		press := func(t *testing.T, y int) {
			t.Helper()
			data := fmt.Sprintf(
				`{"type":"mouse","action":"mousePressed","x":12,"y":%d,"button":"right","buttons":2}`,
				y,
			)
			requireOK(t, s.Handle(ctx, []byte(data)))
		}
		press(t, 80)
		if len(read(t)) != 0 {
			t.Fatal("The page canceled the menu.")
		}
		check, err := m.Evaluate(ctx, agent, tab.TabID, EvaluateRequest{Expression: "window.cancelled"})
		requireOK(t, err)
		if string(check.Value) != "1" {
			t.Fatal("The page did not receive the right click.")
		}
		press(t, 20)
		menus := read(t)
		if len(menus) != 1 || menus[0].Target != "link" || menus[0].URL != site.URL+"/target" ||
			menus[0].ID == "" || menus[0].LinkURL != "" || s.tab.control.Observe() != before || before.Owner != agent.OwnerKey() {
			t.Fatalf("Unexpected menu or owner: %+v", menus)
		}
		t.Run("Should keep both addresses on a linked image", func(t *testing.T) {
			press(t, 140)
			items := read(t)
			if len(items) != 1 || items[0].Target != "image" || items[0].URL != site.URL+"/photo.png" ||
				items[0].LinkURL != site.URL+"/album" {
				t.Fatal("The image or its enclosing link lost its address.")
			}
			raw, err := json.Marshal(menuRequest{Type: inputContextAction, ID: items[0].ID, Action: menuSaveImage})
			requireOK(t, err)
			requireOK(t, s.Handle(ctx, raw))
			expectMenuDownload(t, s, human, before, photo.Bytes())
		})
		t.Run("Should use the frame under the pointer and respect its canceled event", func(t *testing.T) {
			for _, frame := range []struct {
				origin string
				top    int
			}{
				{site.URL, 240}, {strings.Replace(site.URL, "127.0.0.1", "localhost", 1), 390},
			} {
				press(t, frame.top+80)
				if len(read(t)) != 0 {
					t.Fatal("The frame canceled the menu.")
				}
				press(t, frame.top+20)
				items := read(t)
				if len(items) != 1 || items[0].Target != "link" || items[0].URL != frame.origin+"/inside" ||
					items[0].X != 12 || items[0].Y != float64(frame.top+20) {
					t.Fatalf("Unexpected menu in frame at y=%d: %+v", frame.top, items)
				}
			}
		})
		t.Run("Should retain the field menu without its sensitive selection", func(t *testing.T) {
			selectField := func() menuReport {
				t.Helper()
				_, err := m.Evaluate(
					ctx,
					agent,
					tab.TabID,
					EvaluateRequest{Expression: `(()=>{document.querySelector("input").select();return true})()`},
				)
				requireOK(t, err)
				press(t, 206)
				items := read(t)
				if len(items) != 1 || items[0].Target != "field" {
					t.Fatal("Missing field menu.")
				}
				return items[0]
			}
			if item := selectField(); !item.Selected || item.Text != "menu-private-value" {
				t.Fatal("Missing initial selection.")
			}
			s.tab.values.Register("menu-private-value")
			if item := selectField(); item.Selected || item.Text != "" {
				t.Fatal("The menu disclosed a registered value.")
			}
		})
		t.Run("Should keep Copy for long selections and refuse a partial copy", func(t *testing.T) {
			selectText := func(target string, size int) {
				t.Helper()
				expr := fmt.Sprintf(`(() => {
				  const text = "é".repeat(%d / 2);
				  if (%q === "field") {
				    const field = document.querySelector("input");
				    field.value = text;
				    field.select();
				  } else {
				    document.activeElement.blur();
				    const link = document.querySelector("a");
				    link.textContent = text;
				    getSelection().selectAllChildren(link);
				  }
				  return true;
				})()`, size, target)
				_, err := m.Evaluate(ctx, agent, tab.TabID, EvaluateRequest{Expression: expr})
				requireOK(t, err)
			}
			for _, tc := range []struct {
				target  string
				y, size int
			}{
				{"selection", 10, menuTextLimit},
				{"selection", 10, menuTextLimit + 2},
				{"field", 206, EvaluateLimit},
			} {
				selectText(tc.target, tc.size)
				press(t, tc.y)
				items := read(t)
				if len(items) != 1 || items[0].Target != tc.target || !items[0].Selected {
					t.Fatalf("The menu lost the %d-byte %s selection.", tc.size, tc.target)
				}
				text := strings.Repeat("é", tc.size/2)
				menuText := text
				if tc.size > menuTextLimit {
					menuText = ""
				}
				if items[0].Text != menuText {
					t.Fatal("The menu sent incomplete or excessive text.")
				}
				requirePassiveCopy(t, s, text, "")
			}
			selectText("field", EvaluateLimit+2)
			requirePassiveCopy(t, s, "", ErrorCodeResultTooLarge)
		})
	})
	t.Run(
		"Should apply the fill size and density before the first frame on both tabs of a profile",
		func(t *testing.T) {
			t.Parallel()
			m, a, _ := chromiumService(t)
			ctx := t.Context()
			human := Actor{Kind: ActorHuman, ID: "operator", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
			site := browserForm(t)
			ids := make(map[string]string)
			for _, path := range []string{"/form", "/dpr?fresh=1"} {
				tab, err := m.Open(ctx, human, OpenRequest{
					URL: site + path, Runtime: RuntimeHeadless, Viewport: Viewport{Mode: viewportFill},
				})
				requireOK(t, err)
				ids[path] = tab.TabID
				binding := AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachOperate}
				ticket, err := m.MintAttachTicket(ctx, human, binding)
				requireOK(t, err)
				window := wire.NewFrameWindow(nil)
				stream, err := m.Attach(ctx, human, tab.TabID, ticket.Token, window)
				requireOK(t, err)
				t.Cleanup(func() { requireOK(t, stream.Close(context.WithoutCancel(ctx))) })
				window.Pause(true)
				_, active, err := stream.CaptureDelay(ctx)
				requireOK(t, err)
				if active {
					t.Fatal("The stream started capture before display negotiation.")
				}
				requireOK(t, stream.Handle(ctx, []byte(`{"type":"frame_cap","max_width":2758}`)))
				requireOK(t, stream.Handle(ctx, []byte(`{"type":"display","css_width":1379,"css_height":728,"dpr":2}`)))
				requireOK(t, stream.Handle(ctx, []byte(`{"type":"resume"}`)))
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(firstStreamPicture(t, ctx, stream)))
				requireOK(t, err)
				if cfg.Width != 2758 || cfg.Height != 1456 {
					t.Fatalf("First frame on %s = %d × %d", path, cfg.Width, cfg.Height)
				}
			}
			for path, id := range ids {
				result, err := m.Evaluate(ctx, human, id, EvaluateRequest{
					Expression: `[location.pathname + location.search, devicePixelRatio, innerWidth, innerHeight,
						matchMedia("(resolution: 2dppx)").matches]`,
				})
				requireOK(t, err)
				if want := fmt.Sprintf("[%q,2,1379,728,true]", path); string(result.Value) != want {
					t.Fatalf("Page metrics on %s = %s, want %s", id, result.Value, want)
				}
			}
		},
	)
	t.Run("Should apply Fill after agent control and preserve the viewer density", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx := t.Context()
		tab, err := m.Open(ctx, agent, OpenRequest{URL: browserForm(t), Viewport: Viewport{Mode: viewportFill}})
		requireOK(t, err)
		live, err := m.lookup(ctx, agent, tab.TabID)
		requireOK(t, err)
		_, err = m.SetControl(ctx, agent, tab.TabID, ControlTake)
		requireOK(t, err)
		operator := Actor{
			Kind:        ActorHuman,
			ID:          "operator",
			ProfileID:   agent.ProfileID,
			WorkspaceID: agent.WorkspaceID,
			IsOperator:  true,
		}
		attach := func(mode string) *Stream {
			t.Helper()
			binding := AttachBinding{agent.ProfileID, agent.WorkspaceID, tab.TabID, mode}
			ticket, err := m.MintAttachTicket(ctx, operator, binding)
			requireOK(t, err)
			stream, err := m.Attach(ctx, operator, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
			requireOK(t, err)
			return stream
		}
		check := func(owner string, dpr, width, height int) {
			t.Helper()
			// Manager.Evaluate would claim an unclaimed page.
			var metrics [3]int
			requireOK(t, live.read(ctx, "[devicePixelRatio, innerWidth, innerHeight]", &metrics))
			info := live.snapshot()
			if metrics != [3]int{dpr, width, height} || info.Scale != float64(dpr) || info.Control.Owner != owner ||
				info.Viewport != (Viewport{Mode: viewportFill, Width: width, Height: height}) {
				t.Fatalf(
					"Page metrics = %v, viewport = %+v, scale = %v, owner = %s. Want %dx%d at %dx with owner %s.",
					metrics, info.Viewport, info.Scale, info.Control.Owner, width, height, dpr, owner,
				)
			}
		}
		check(agent.OwnerKey(), 2, 1280, 800)
		reader := attach(AttachRead)
		requireOK(t, reader.Handle(ctx, []byte(`{"type":"display","css_width":900,"css_height":600,"dpr":2}`)))
		check(agent.OwnerKey(), 2, 1280, 800)
		requireOK(t, reader.Close(ctx))
		stream := attach(AttachOperate)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		display := func(height int) {
			t.Helper()
			msg := fmt.Appendf(nil, `{"type":"display","css_width":1379,"css_height":%d,"dpr":2}`, height)
			requireOK(t, stream.Handle(ctx, msg))
		}
		_, initial := live.media.viewport.Current()
		display(728)
		check(agent.OwnerKey(), 2, 1280, 800)
		snapshot, err := m.Snapshot(ctx, agent, tab.TabID, SnapshotRequest{IncludeImage: true})
		requireOK(t, err)
		cfg, err := png.DecodeConfig(bytes.NewReader(snapshot.Image))
		requireOK(t, err)
		if cfg.Width != 1280 || cfg.Height != 800 {
			t.Fatalf("Agent snapshot = %d × %d", cfg.Width, cfg.Height)
		}
		check(agent.OwnerKey(), 2, 1280, 800)
		_, err = m.SetControl(ctx, agent, tab.TabID, ControlRelease)
		requireOK(t, err)
		check(Unclaimed, 2, 1379, 728)
		if _, revision := live.media.viewport.Current(); revision != initial+1 {
			t.Fatalf("Agent release changed the viewport revision from %d to %d", initial, revision)
		}
		display(720)
		check(Unclaimed, 2, 1379, 720)
		_, err = m.SetControl(ctx, agent, tab.TabID, ControlTake)
		requireOK(t, err)
		display(689)
		check(agent.OwnerKey(), 2, 1379, 720)
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlTake)
		requireOK(t, err)
		check(operator.OwnerKey(), 2, 1379, 689)
		display(728)
		check(operator.OwnerKey(), 2, 1379, 728)
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlRelease)
		requireOK(t, err)
		check(Unclaimed, 2, 1379, 728)
		artifact, err := m.SaveScreenshot(ctx, operator, tab.TabID)
		requireOK(t, err)
		file, err := m.GetArtifact(ctx, operator, artifact.ArtifactID)
		requireOK(t, err)
		cfg, err = png.DecodeConfig(file.Body)
		requireOK(t, file.Body.Close())
		requireOK(t, err)
		if cfg.Width != 2758 || cfg.Height != 1456 {
			t.Fatalf("Operator screenshot = %d × %d", cfg.Width, cfg.Height)
		}
	})
	t.Run("Should apply the last Fill box once when an agent turn or session ends", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx := t.Context()
		tab, err := m.Open(ctx, agent, OpenRequest{URL: browserForm(t), Viewport: Viewport{Mode: viewportFill}})
		requireOK(t, err)
		live, err := m.lookup(ctx, agent, tab.TabID)
		requireOK(t, err)
		operator := Actor{Kind: ActorHuman, ID: "operator", ProfileID: agent.ProfileID, WorkspaceID: agent.WorkspaceID}
		binding := AttachBinding{agent.ProfileID, agent.WorkspaceID, tab.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, operator, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, operator, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		for _, tc := range []struct {
			height  int
			release func() error
		}{
			{728, func() error { return m.TurnSettled(ctx, agent) }},
			{689, func() error { return m.SessionStopped(ctx, agent.ID) }},
		} {
			_, err = m.SetControl(ctx, agent, tab.TabID, ControlTake)
			requireOK(t, err)
			box, before := live.media.viewport.Current()
			for _, height := range []int{700, tc.height} {
				msg := fmt.Appendf(nil, `{"type":"display","css_width":1379,"css_height":%d,"dpr":2}`, height)
				requireOK(t, stream.Handle(ctx, msg))
			}
			if got, revision := live.media.viewport.Current(); got != box || revision != before {
				t.Fatalf("The viewer changed the agent viewport to %+v at revision %d", got, revision)
			}
			requireOK(t, tc.release())
			var metrics [3]int
			requireOK(t, live.read(ctx, "[devicePixelRatio, innerWidth, innerHeight]", &metrics))
			if _, revision := live.media.viewport.Current(); revision != before+1 ||
				metrics != [3]int{2, 1379, tc.height} || live.snapshot().Control.Owner != Unclaimed {
				t.Fatalf("Page metrics = %v, viewport revision %d became %d", metrics, before, revision)
			}
		}
	})
	t.Run("Should use the measured Fill pane after a preset or Freeform at 125 percent zoom", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		operator := Actor{Kind: ActorHuman, ID: "operator", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		tab, err := m.Open(ctx, operator, OpenRequest{URL: browserForm(t), Viewport: Viewport{Mode: viewportFill}})
		requireOK(t, err)
		live, err := m.lookup(ctx, operator, tab.TabID)
		requireOK(t, err)
		binding := AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, operator, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, operator, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		zoom := 1.25
		_, err = m.Act(ctx, operator, tab.TabID, ActRequest{Action: actionSetAppearance, Zoom: &zoom})
		requireOK(t, err)
		resize := func(box Viewport) {
			t.Helper()
			_, err := m.Act(ctx, operator, tab.TabID, ActRequest{Action: actionResize, Viewport: &box})
			requireOK(t, err)
		}
		display := func(width, height int) {
			t.Helper()
			msg := fmt.Appendf(nil, `{"type":"display","css_width":%d,"css_height":%d,"dpr":2}`, width, height)
			requireOK(t, stream.Handle(ctx, msg))
		}
		checkFill := func(width, height int) {
			t.Helper()
			var metrics [3]float64
			requireOK(t, live.read(ctx, "[innerWidth, innerHeight, devicePixelRatio]", &metrics))
			want := Viewport{Mode: viewportFill, Width: width, Height: height}
			if got := live.snapshot().Viewport; got != want ||
				metrics != [3]float64{float64(width), float64(height), 2.5} {
				t.Fatalf("Fill viewport = %+v, page metrics = %v, want %+v at 2.5x", got, metrics, want)
			}
		}
		for _, preview := range []Viewport{
			{Mode: viewportPreset, PresetID: "iphone-se", Width: 375, Height: 667},
			{Mode: viewportFreeform, Width: 800, Height: 600},
		} {
			resize(preview)
			display(preview.Width, preview.Height)
			resize(Viewport{Mode: viewportFill, Width: 1300, Height: 640})
			checkFill(1040, 512)
			display(1300, 640)
			_, before := live.media.viewport.Current()
			display(1379, 728)
			resize(Viewport{Mode: viewportFill, Width: 1379, Height: 728})
			checkFill(1103, 582)
			if _, after := live.media.viewport.Current(); after != before+1 {
				t.Fatalf("Closing the toolbar changed the Fill revision from %d to %d", before, after)
			}
		}
	})
	t.Run("Should show the scrolled viewport in scaled frames and agent snapshots", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx := t.Context()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><style>
				::-webkit-scrollbar { display:none }
				body { margin:0; width:2400px; height:2400px }
				main { position:absolute; left:400px; top:880px; width:840px; height:540px; background:blue }
				div { height:120px; background:lime }
				button { display:block; width:220px; height:120px; background:red; border:0 }
			</style><main><div><button aria-label="Select"></button></div></main>`)
		}))
		defer site.Close()
		box := Viewport{Mode: viewportFreeform, Width: 847, Height: 528}
		tab, err := m.Open(ctx, agent, OpenRequest{URL: site.URL, Viewport: box})
		requireOK(t, err)
		id := tab.TabID
		_, err = m.Wait(ctx, agent, id, WaitRequest{Selector: "button", NetworkIdle: true})
		requireOK(t, err)
		zoom := 1.1
		_, err = m.Act(ctx, agent, id, ActRequest{Action: actionSetAppearance, Zoom: &zoom})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: agent.ProfileID, WorkspaceID: agent.WorkspaceID}
		ticket, err := m.MintAttachTicket(
			ctx,
			human,
			AttachBinding{agent.ProfileID, agent.WorkspaceID, id, AttachOperate},
		)
		requireOK(t, err)
		stream, err := m.Attach(ctx, human, id, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"display","css_width":769.5,"css_height":480,"dpr":1}`)))
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"frame_cap","max_width":769}`)))
		_, err = m.Evaluate(ctx, agent, id, EvaluateRequest{Expression: "window.scrollTo(420, 900)"})
		requireOK(t, err)
		live := stream.tab
		info := live.snapshot()
		page, revision := live.media.viewport.Current()
		if page.Width != 770 || page.Height != 480 || info.Scale != 2*zoom {
			t.Fatalf("Unexpected page size or scale: %v at %v", page, info.Scale)
		}
		messages, err := stream.Next(ctx, time.Now())
		requireOK(t, err)
		n := len(messages)
		if n < 2 || !messages[n-1].Binary {
			t.Fatal("The stream did not send a frame.")
		}
		var meta wire.FrameMeta
		requireOK(t, json.Unmarshal(messages[n-2].Data, &meta))
		if meta.Type != "frame_meta" || meta.Scale != info.Scale || meta.Revision != revision {
			t.Fatalf("Unexpected frame metadata: %+v", meta)
		}
		requireScrolledViewport(t, messages[n-1].Data, 769, 479)
		snapshot, err := m.Snapshot(ctx, agent, id, SnapshotRequest{IncludeImage: true})
		requireOK(t, err)
		requireScrolledViewport(t, snapshot.Image, 770, 480)
		button, err := live.control.Refs().Resolve(agent, formRef(t, snapshot, "Select"))
		requireOK(t, err)
		picked, err := live.pickPoint(ctx, cursorPoint{16, 16})
		requireOK(t, err)
		if picked != button {
			t.Fatalf("The point in the red area selected %v, want %v", picked, button)
		}
		annotation, err := live.captureAnnotation(ctx, MediaCommit{}, nil)
		requireOK(t, err)
		requireScrolledViewport(t, annotation.PNG, 847, 528)
		// A denser viewer requests a target scale above the page scale.
		large, err := live.captureStream(ctx, &info, 1155, 720, 92)
		requireOK(t, err)
		requireScrolledViewport(t, large, 1155, 720)
	})
	t.Run("Should preserve the document and CSS revision across display changes", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		box := Viewport{Mode: viewportFill, Width: 640, Height: 480}
		tab, err := m.Open(ctx, a, OpenRequest{URL: browserForm(t), Viewport: box})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		_, revision := live.media.viewport.Current()
		eval := func(expr string) string {
			t.Helper()
			result, err := m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{Expression: expr})
			requireOK(t, err)
			return string(result.Value)
		}
		eval(
			`(()=>{ document.body.style.height="2000px"; document.querySelector("#field").value="retained"; scrollTo(0,300); return true })()`,
		)
		const state = `[scrollY,document.querySelector("#field").value,performance.timeOrigin]`
		initial := eval(state)
		if !strings.HasPrefix(initial, `[300,"retained",`) {
			t.Fatal(initial)
		}
		attach := func(id string, dpr int) *Stream {
			t.Helper()
			viewer := Actor{Kind: ActorHuman, ID: id, ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
			ticket, err := m.MintAttachTicket(
				ctx,
				viewer,
				AttachBinding{viewer.ProfileID, viewer.WorkspaceID, tab.TabID, AttachOperate},
			)
			requireOK(t, err)
			stream, err := m.Attach(ctx, viewer, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
			requireOK(t, err)
			requireOK(
				t,
				stream.Handle(
					ctx,
					fmt.Appendf(nil, `{"type":"display","css_width":640,"css_height":480,"dpr":%d}`, dpr),
				),
			)
			return stream
		}
		check := func(dpr string) {
			t.Helper()
			if got := eval("window.devicePixelRatio"); got != dpr {
				t.Fatalf("page DPR = %s, want %s", got, dpr)
			}
			if got := eval(state); got != initial {
				t.Fatalf("document changed from %s to %s", initial, got)
			}
			if v, rev := live.media.viewport.Current(); v != box || rev != revision {
				t.Fatalf("viewport %v revision %d", v, rev)
			}
		}
		standard := attach("standard", 1)
		check("2")
		retina := attach("retina", 2)
		check("2")
		for stream, width := range map[*Stream]int{standard: 640, retina: 1280} {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(firstStreamPicture(t, ctx, stream)))
			requireOK(t, err)
			if cfg.Width != width {
				t.Fatalf("frame width %d, want %d", cfg.Width, width)
			}
			if !stream.window.CanCapture(time.Now()) {
				t.Fatal("One picture exhausted the viewer window.")
			}
			for range 6 {
				requireOK(t, stream.window.Probe())
				_, err = stream.window.Flush(time.Now())
				requireOK(t, err)
			}
			_, active, err := stream.CaptureDelay(ctx)
			requireOK(t, err)
			if active {
				t.Fatal("A capture was scheduled without viewer credit.")
			}
		}
		snap, err := m.Snapshot(ctx, a, tab.TabID, SnapshotRequest{IncludeImage: true})
		requireOK(t, err)
		cfg, err := png.DecodeConfig(bytes.NewReader(snap.Image))
		requireOK(t, err)
		if cfg.Width != 640 {
			t.Fatalf("agent image width = %d", cfg.Width)
		}
		artifact, err := m.SaveScreenshot(ctx, a, tab.TabID)
		requireOK(t, err)
		file, err := m.GetArtifact(ctx, a, artifact.ArtifactID)
		requireOK(t, err)
		cfg, err = png.DecodeConfig(file.Body)
		requireOK(t, file.Body.Close())
		requireOK(t, err)
		if cfg.Width != 1280 {
			t.Fatalf("saved screenshot width = %d", cfg.Width)
		}
		requireOK(t, retina.Close(ctx))
		check("2")
		// The driver releases held inputs and advertises the new owner to peers.
		peer := attach("peer", 1)
		defer func() { requireOK(t, peer.Close(ctx)) }()
		requireOK(t, standard.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireOK(t, standard.Close(ctx))
		controls, err := peer.window.Flush(time.Now())
		requireOK(t, err)
		var last ControlState
		for _, msg := range controls {
			var event struct {
				Type string
				ControlState
			}
			requireOK(t, json.Unmarshal(msg.Data, &event))
			if event.Type == "control" {
				last = event.ControlState
			}
		}
		if last.Owner != Unclaimed || last.Draining {
			t.Fatalf("disconnected owner: %+v", last)
		}
	})
	t.Run("Should name the resolved button without logging its selector or secrets", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		j := &serviceJournal{observed: make(chan observedJournalEntry, 4)}
		m.cfg.Journal = j
		view, err := m.Open(ctx, a, OpenRequest{URL: browserForm(t)})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		tab.values.Register("private-label")
		_, err = m.Evaluate(ctx, a, tab.id, EvaluateRequest{
			Expression: `document.querySelector('#one').ariaLabel = 'Save private-label cmpz_abc ' + 'x'.repeat(120)`,
		})
		requireOK(t, err)
		_, err = m.Execute(ctx, a, opAct, tab.id, []byte(`{"action":"click","selector":"#one"}`))
		requireOK(t, err)
		select {
		case entry := <-j.observed:
			if entry.Detail == nil || entry.Detail.TargetRole != "button" || len(entry.Detail.TargetName) != 80 ||
				!strings.HasPrefix(entry.Detail.TargetName, "Save [redacted] [redacted]") ||
				entry.Summary != "Clicked the button “"+entry.Detail.TargetName+"”." {
				t.Fatalf("button entry = %+v", entry)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Missing button entry")
		}
	})

	t.Run("Should render an attachment image without a download or a notice", func(t *testing.T) {
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx := t.Context()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/_next/image" {
				w.Header().Set("Content-Type", "image/png")
				w.Header().Set("Content-Disposition", `attachment; filename="bigdata-com.png"`)
				if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
					t.Errorf("write image: %v", err)
				}
				return
			}
			if _, err := io.WriteString(w, `<!doctype html><img src="/_next/image">`); err != nil {
				t.Errorf("write page: %v", err)
			}
		}))
		defer site.Close()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		got, err := m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{
			AwaitPromise: true,
			Expression:   "document.images[0].decode().then(() => document.images[0].naturalWidth)",
		})
		requireOK(t, err)
		rows, err := db.ListBrowserArtifacts(ctx, a.ProfileID, 1)
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		window := wire.NewFrameWindow(nil)
		requireOK(t, live.replayMedia(&Viewer{window: window}))
		notices, err := window.Flush(time.Now())
		requireOK(t, err)
		if string(got.Value) != "3" || len(rows) != 0 || len(notices) != 0 {
			t.Fatalf("image width = %s, artifacts = %d, notices = %d", got.Value, len(rows), len(notices))
		}
	})

	t.Run("Should serve a second resource while a download waits for more bytes", func(t *testing.T) {
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/slow":
				w.Header().Set("Content-Disposition", "attachment; filename=slow.txt")
				if _, err := io.WriteString(w, "partial"); err != nil {
					t.Errorf("write download: %v", err)
					return
				}
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Errorf("flush download: %v", err)
					return
				}
				select {
				case started <- struct{}{}:
				case <-r.Context().Done():
					return
				}
				select {
				case <-release:
				case <-r.Context().Done():
				}
			default:
				if _, err := io.WriteString(w, "<!doctype html><title>Ready</title>"); err != nil {
					t.Errorf("write page: %v", err)
				}
			}
		}))
		defer site.Close()
		defer close(release)
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		_, err = m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{
			Expression: `document.body.appendChild(document.createElement("iframe")).src = "/slow"`,
		})
		requireOK(t, err)
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		got, err := m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{
			AwaitPromise: true, Expression: `fetch("/second").then(r => r.ok)`,
		})
		requireOK(t, err)
		if string(got.Value) != "true" {
			t.Fatalf("second response = %s", got.Value)
		}
		requireOK(t, m.Close(ctx, a, tab.TabID))
		rows, err := db.ListBrowserArtifacts(ctx, a.ProfileID, 1)
		requireOK(t, err)
		if len(rows) != 0 {
			t.Fatal("The tab retained an incomplete download.")
		}
	})

	t.Run("Should save a file that Chromium cannot show and keep its page", func(t *testing.T) {
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body := `<!doctype html><title>Reports</title><a href="/orders.csv">Orders</a>`
			if r.URL.Path == "/orders.csv" {
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				body = "item,quantity\napple,1\n"
			}
			if _, err := io.WriteString(w, body); err != nil {
				t.Errorf("write response: %v", err)
			}
		}))
		defer site.Close()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		_, err = m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{Expression: `document.querySelector("a").click()`})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		var saved string
		requireOK(t, live.until(ctx, func() (bool, error) {
			rows, err := db.ListBrowserArtifacts(ctx, a.ProfileID, 1)
			for _, row := range rows {
				saved = fmt.Sprintf("%s with %d bytes", row.Filename, row.Bytes)
			}
			return saved != "", err
		}))
		title, err := m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{Expression: "document.title"})
		requireOK(t, err)
		if saved != "orders.csv with 22 bytes" || string(title.Value) != `"Reports"` {
			t.Fatalf("Artifact = %s, page = %s", saved, title.Value)
		}
	})

	t.Run("Should expose a PDF response and keep the tab ready for the next navigation", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		const pdf = "%PDF-1.4\nReceipt 817\n%%EOF"
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/no-content" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.URL.Path == "/receipt.pdf" {
				w.Header().Set("Content-Type", "application/pdf")
				if _, err := io.WriteString(w, pdf); err != nil {
					t.Errorf("write receipt: %v", err)
				}
				return
			}
			if _, err := fmt.Fprint(w, "<!doctype html><title>Checkout</title>"); err != nil {
				t.Errorf("write checkout: %v", err)
			}
		}))
		defer site.Close()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		result, err := m.Navigate(ctx, a, tab.TabID, NavigateRequest{URL: site.URL + "/receipt.pdf", TimeoutMS: 3000})
		requireOK(t, err)
		if result.LoadError != "" {
			t.Fatalf("PDF navigation failed: %s", result.LoadError)
		}
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		live.media.pdf.mu.Lock()
		id := live.media.pdf.id
		live.media.pdf.mu.Unlock()
		live.mu.Lock()
		gen := live.media.document
		live.mu.Unlock()
		doc, err := m.PDF(ctx, a, tab.TabID, id)
		requireOK(t, err)
		data, err := io.ReadAll(doc.Content)
		requireOK(t, err)
		if string(data) != pdf {
			t.Fatalf("unexpected PDF: %q", data)
		}
		before := live.snapshot()
		unrelated, err := m.Navigate(ctx, a, tab.TabID, NavigateRequest{URL: site.URL + "/no-content", TimeoutMS: 3000})
		requireOK(t, err)
		after := live.snapshot()
		live.mu.Lock()
		sameDocument := live.media.document == gen
		live.mu.Unlock()
		if !sameDocument || unrelated.LoadError != "" || unrelated.URL != before.URL ||
			after.URL != before.URL || after.Title != before.Title || after.LoadError != nil || after.Loading ||
			after.CanGoBack != before.CanGoBack || after.CanGoForward != before.CanGoForward {
			t.Fatalf("A 204 after the PDF changed the page: %+v, result = %+v", after, unrelated)
		}
		_, err = m.Navigate(ctx, a, tab.TabID, NavigateRequest{URL: site.URL + "/next", TimeoutMS: 3000})
		requireOK(t, err)
		_, err = m.PDF(ctx, a, tab.TabID, id)
		requireCode(t, err, ErrorCodePermissionDenied)
		_, err = m.PDFForDocument(ctx, a, tab.TabID, id, gen)
		requireCode(t, err, ErrorCodeStaleRef)
	})

	t.Run("Should deliver distinct streamed releases in order after a dialog", func(t *testing.T) {
		t.Parallel()
		m, owner, _ := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		tab, err := m.Open(ctx, owner, OpenRequest{URL: browserForm(t)})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID}
		binding := AttachBinding{human.ProfileID, human.WorkspaceID, tab.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, human, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, human, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(t.Context())) }()
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)))
		_, err = m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: `(()=>{
		  window.releases = [];
		  document.addEventListener("keydown", e => {
		    if (e.code === "Enter") window.answer = confirm("Submit?");
		  });
		  document.addEventListener("keyup", e => window.releases.push(e.code));
		  document.addEventListener("mouseup", e => window.releases.push(e.button));
		  return true;
		})()`})
		requireOK(t, err)
		send := func(input string) {
			t.Helper()
			requireOK(t, stream.Handle(ctx, []byte(input)))
		}
		send(`{"type":"mouse","action":"mousePressed","x":1,"y":1,"button":"left","buttons":1}`)
		send(`{"type":"key","action":"rawKeyDown","key":"Shift","code":"ShiftLeft"}`)
		send(`{"type":"key","action":"rawKeyDown","key":"Enter","code":"Enter","modifiers":8}`)
		current, err := m.Get(ctx, human, tab.TabID)
		requireOK(t, err)
		if current.PendingDialog == nil {
			t.Fatal("Expected a pending confirmation from the key press.")
		}
		const enterUp = `{"type":"key","action":"keyUp","key":"Enter","code":"Enter","modifiers":8}`
		send(enterUp)
		send(`{"type":"mouse","action":"mouseReleased","x":1,"y":1,"button":"left"}`)
		send(enterUp)
		send(`{"type":"key","action":"keyUp","key":"Shift","code":"ShiftLeft"}`)
		send(fmt.Sprintf(`{"type":"dialog","dialog_id":%q,"document_gen":%d,"accept":true}`,
			current.PendingDialog.DialogID, current.PendingDialog.DocumentGen))
		got, err := m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: "[window.answer,window.releases]"})
		requireOK(t, err)
		if string(got.Value) != `[true,["Enter",0,"ShiftLeft"]]` {
			t.Fatalf("answer and releases = %s", got.Value)
		}
	})

	for _, tc := range []struct {
		name, event, release string
		input                ActRequest
		accept               bool
	}{
		{"the first click of a double-click", "click", "mouseup", ActRequest{Action: "double_click", Selector: "button"}, true},
		{"a click", "click", "mouseup", ActRequest{Action: "click", Selector: "button"}, true},
		{"mouse down", "mousedown", "mouseup", ActRequest{Action: "click", Selector: "button"}, false},
		{"key down", "keydown", "keyup", ActRequest{Action: "press", Selector: "button", Key: "Enter"}, true},
	} {
		t.Run(
			"Should let the next action answer a confirmation from "+tc.name+" and release input once",
			func(t *testing.T) {
				t.Parallel()
				m, a, _ := chromiumService(t)
				ctx := t.Context()
				site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					fmt.Fprintf(w, `<!doctype html><button>Submit</button><script>
					window.releases = 0;
					document.addEventListener("%s", () => window.releases++);
					document.addEventListener("%s", () => window.answer = confirm("Submit?"));
				</script>`, tc.release, tc.event)
				}))
				defer site.Close()
				tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
				requireOK(t, err)
				result, err := m.Act(ctx, a, tab.TabID, tc.input)
				requireOK(t, err)
				if result.OK || !result.DialogPending {
					t.Fatalf("interrupted input = %+v", result)
				}
				current, err := m.Get(ctx, a, tab.TabID)
				requireOK(t, err)
				if current.PendingDialog == nil || current.PendingDialog.Message != "Submit?" {
					t.Fatalf("pending dialog = %+v", current.PendingDialog)
				}
				dialog := current.PendingDialog
				if dialog.DialogID == "" || dialog.DocumentGen == 0 {
					t.Fatal("dialog without identity")
				}
				req := ActRequest{
					Action: actionDialog,
					Dialog: &DialogResponse{
						Accept:      tc.accept,
						DialogID:    dialog.DialogID,
						DocumentGen: dialog.DocumentGen,
					},
				}
				answer, err := m.Act(ctx, a, tab.TabID, req)
				requireOK(t, err)
				if !answer.OK || answer.DialogPending {
					t.Fatalf("dialog response = %+v", answer)
				}
				_, err = m.Act(ctx, a, tab.TabID, req)
				requireCode(t, err, ErrorCodeStaleRef)
				got, err := m.Evaluate(
					ctx,
					a,
					tab.TabID,
					EvaluateRequest{Expression: "[window.answer, window.releases]"},
				)
				requireOK(t, err)
				if want := fmt.Sprintf("[%t,1]", tc.accept); string(got.Value) != want {
					t.Fatalf("answer and release count = %s, want %s", got.Value, want)
				}
			},
		)
	}

	t.Run("Should bind picks and style rollback to the current page and persist one marked crop", func(t *testing.T) {
		t.Parallel()
		m, agent, db := chromiumService(t)
		ctx := t.Context()
		writer := new(mediaPNGWriter)
		m.cfg.Media.Attachments = writer
		human := Actor{
			ID:          "operator",
			Kind:        ActorHuman,
			IsOperator:  true,
			ProfileID:   agent.ProfileID,
			WorkspaceID: agent.WorkspaceID,
		}
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(
				w,
				`<!doctype html><button id="buy" style="position:absolute;`+
					`top:10px;left:10px;width:100px;height:40px;color:red">Buy</button>`,
			)
		}))
		defer site.Close()
		tab, err := m.Open(ctx, human, OpenRequest{URL: site.URL})
		requireOK(t, err)
		id := tab.TabID
		s, err := m.StartAnnotation(ctx, human, id)
		requireOK(t, err)
		_, err = m.Act(ctx, agent, id, ActRequest{Action: "press", Key: "Enter"})
		requireCode(t, err, ErrorCodeAnnotating)
		invoke := func(op string, payload any) any {
			t.Helper()
			raw, err := json.Marshal(payload)
			requireOK(t, err)
			result, err := m.Execute(ctx, human, op, id, raw)
			requireOK(t, err)
			return result
		}
		picked := invoke("pick", map[string]any{"annotation_session_id": s.ID, "x": 25, "y": 25}).(MediaSelection)
		elem := picked.Element
		if elem == nil || elem.Selector != "#buy" || elem.Role != "button" || elem.Name != "Buy" ||
			len(picked.Quads) != 1 {
			t.Fatalf("pick = %+v", picked)
		}
		invoke(
			"style-preview",
			map[string]string{
				"annotation_session_id": s.ID,
				"target_id":             elem.TargetID,
				"property":              "color",
				"value":                 "blue",
			},
		)
		result := invoke("annotation-commit", map[string]any{
			"annotation_session_id": s.ID,
			"session_id":            "session",
			"comment":               "Contrast",
			"target_ids":            []string{elem.TargetID},
		}).(MediaRecord)
		cfg, err := png.DecodeConfig(bytes.NewReader(writer.png))
		requireOK(t, err)
		if writer.session != "session" || !strings.HasPrefix(result.AttachmentID, "att_") || cfg.Width != 100 ||
			cfg.Height != 40 ||
			len(result.StyleChanges) != 1 ||
			result.StyleChanges[0].Before != "red" ||
			result.StyleChanges[0].After != "blue" {
			t.Fatalf("commit = %+v, crop = %v", result, cfg)
		}
		style, err := m.Evaluate(
			ctx,
			human,
			id,
			EvaluateRequest{Expression: "document.querySelector('#buy').style.color"},
		)
		requireOK(t, err)
		if string(style.Value) != `"red"` {
			t.Fatalf("style after commit = %s", style.Value)
		}
		private, err := m.Open(ctx, human, OpenRequest{URL: site.URL, Ephemeral: true})
		requireOK(t, err)
		privateSession, err := m.StartAnnotation(ctx, human, private.TabID)
		requireOK(t, err)
		raw, err := json.Marshal(MediaCommit{
			Session:       privateSession.ID,
			TargetSession: "private-target",
			Confirm:       true,
			Region:        &AnnotationRect{X: 10, Y: 10, Width: 80, Height: 40},
		})
		requireOK(t, err)
		privateResult, err := m.Execute(ctx, human, "annotation-commit", private.TabID, raw)
		requireOK(t, err)
		if writer.session != "private-target" || privateResult.(MediaRecord).AttachmentID == "" {
			t.Fatal("The private transfer did not reach the selected session.")
		}
		rows, err := db.ListBrowserArtifacts(ctx, human.ProfileID, 2)
		requireOK(t, err)
		if len(rows) != 1 || rows[0].Kind != "annotation" || rows[0].TabID != id {
			t.Fatalf("artifacts = %+v", rows)
		}
	})
	t.Run("Should upload without a viewer, preserve the file on cancel and refuse replay", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		root := t.TempDir()
		requireOK(t, os.WriteFile(filepath.Join(root, "report.txt"), []byte("contents"), 0600))
		m.cfg.Media.UploadRoots = func(context.Context, Actor) ([]string, error) { return []string{root}, nil }
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><input id="upload" type="file" accept=".txt">
				<script>
				window.uploadEvents = [];
				for (const type of ["input", "change", "cancel"]) {
					document.addEventListener(type, event => window.uploadEvents.push(event.type));
				}
				</script>`)
		}))
		defer site.Close()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL, Ephemeral: true})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		openChooser := func() FileChooser {
			t.Helper()
			_, err := m.Act(ctx, a, tab.TabID, ActRequest{Action: "click", Selector: "#upload"})
			requireOK(t, err)
			requireOK(t, live.until(ctx, func() (bool, error) {
				return len(live.snapshot().PendingFileChoosers) == 1, nil
			}))
			current, err := m.Get(ctx, a, tab.TabID)
			requireOK(t, err)
			return current.PendingFileChoosers[0]
		}
		req := ActRequest{
			Action:    "upload",
			ChooserID: openChooser().ChooserID,
			Paths:     []string{"report.txt"},
		}
		_, err = m.Act(ctx, a, tab.TabID, req)
		requireOK(t, err)
		result, err := m.Evaluate(
			ctx,
			a,
			tab.TabID,
			EvaluateRequest{Expression: "document.querySelector('#upload').files[0].text()", AwaitPromise: true},
		)
		requireOK(t, err)
		if string(result.Value) != `"contents"` {
			t.Fatalf("uploaded bytes = %s", result.Value)
		}
		_, err = m.Act(ctx, a, tab.TabID, req)
		requireCode(t, err, ErrorCodeNoFileChooser)

		chooser := openChooser()
		empty := func() (UploadFile, error) { return UploadFile{}, io.EOF }
		_, err = m.UploadForDocument(ctx, a, tab.TabID, chooser.ChooserID, chooser.DocumentGen+1, empty)
		requireCode(t, err, ErrorCodeStaleRef)
		reply, err := m.UploadForDocument(ctx, a, tab.TabID, chooser.ChooserID, chooser.DocumentGen, empty)
		requireOK(t, err)
		if !reply.OK || len(live.snapshot().PendingFileChoosers) != 0 {
			t.Fatal("Cancel did not close the chooser.")
		}
		_, err = m.UploadForDocument(ctx, a, tab.TabID, chooser.ChooserID, chooser.DocumentGen, empty)
		requireCode(t, err, ErrorCodeStaleRef)
		result, err = m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{
			Expression:   `document.querySelector('#upload').files[0].text().then(text => [text, ...window.uploadEvents])`,
			AwaitPromise: true,
		})
		requireOK(t, err)
		if string(result.Value) != `["contents","input","change","cancel"]` {
			t.Fatalf("File and events after cancel = %s", result.Value)
		}
	})
	t.Run("Should retain twenty downloads per tab without exposing another tab's bytes", func(t *testing.T) {
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx := t.Context()
		first, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		second, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		var last SaveScreenshotResult
		for i := range maxTabDownloads + 1 {
			last, err = m.storeMedia(
				ctx,
				a,
				first.TabID,
				"download",
				"data.txt",
				"application/octet-stream",
				strings.NewReader(fmt.Sprint(i)),
			)
			requireOK(t, err)
		}
		list, err := m.Execute(ctx, a, "downloads", first.TabID, nil)
		requireOK(t, err)
		items := list.(DownloadList).Downloads
		ids := map[string]bool{}
		for _, item := range items {
			if item.Filename != "data.txt" || ids[item.DownloadID] {
				t.Fatal(item)
			}
			ids[item.DownloadID] = true
		}
		if len(ids) != maxTabDownloads || !ids[last.ArtifactID] {
			t.Fatal(ids)
		}
		payload, err := json.Marshal(map[string]string{"download_id": last.ArtifactID})
		requireOK(t, err)
		_, err = m.Execute(ctx, a, opDownloadDismiss, second.TabID, payload)
		requireOK(t, err)
		list, err = m.Execute(ctx, a, opDownloads, first.TabID, nil)
		requireOK(t, err)
		if len(list.(DownloadList).Downloads) != maxTabDownloads {
			t.Fatal("Another tab dismissed a download.")
		}
		for range 2 {
			_, err = m.Execute(ctx, a, opDownloadDismiss, first.TabID, payload)
			requireOK(t, err)
		}
		list, err = m.Execute(ctx, a, "downloads", first.TabID, nil)
		requireOK(t, err)
		if len(list.(DownloadList).Downloads) != maxTabDownloads-1 {
			t.Fatal(list)
		}
		_, err = m.Download(ctx, a, second.TabID, last.ArtifactID)
		requireCode(t, err, ErrorCodeTabNotFound)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.RestoreWorkspace(ctx, a, map[string]bool{first.TabID: true}, nil))
		restored, err := m.lookup(ctx, a, first.TabID)
		requireOK(t, err)
		window := wire.NewFrameWindow(nil)
		requireOK(t, restored.replayMedia(&Viewer{window: window}))
		messages, err := window.Flush(time.Now())
		requireOK(t, err)
		if len(messages) != maxTabDownloads-1 {
			t.Fatalf("restored notices = %d", len(messages))
		}
		for _, message := range messages {
			var notice mediaNotice
			requireOK(t, json.Unmarshal(message.Data, &notice))
			if notice.DownloadID == last.ArtifactID || !ids[notice.DownloadID] {
				t.Fatal(notice)
			}
		}
		file, err := m.Download(ctx, a, first.TabID, last.ArtifactID)
		requireOK(t, err)
		data, err := io.ReadAll(file.Body)
		requireOK(t, file.Body.Close())
		requireOK(t, err)
		rows, err := db.ListBrowserArtifacts(ctx, a.ProfileID, 25)
		requireOK(t, err)
		if len(rows) != 20 || string(data) != "20" {
			t.Fatalf("retained = %d, last = %q", len(rows), data)
		}
	})
}

func requirePassiveCopy(t *testing.T, stream *Stream, want string, wantError ErrorCode) {
	t.Helper()
	requireOK(t, stream.Handle(t.Context(), []byte(`{"type":"passive_action","action":"copy"}`)))
	messages, err := stream.window.Flush(time.Now())
	requireOK(t, err)
	for _, msg := range messages {
		var event struct {
			Type, Text, Message string
			Code                ErrorCode
		}
		if msg.Binary || json.Unmarshal(msg.Data, &event) != nil {
			continue
		}
		switch event.Type {
		case clipboardEvent:
			if want == "" || event.Text != want {
				t.Fatal("Copy sent an unexpected selection.")
			}
			want = ""
		case eventError:
			if wantError == "" || event.Code != wantError || event.Message == "" {
				t.Fatalf("Unexpected Copy error %q.", event.Code)
			}
			wantError = ""
		}
	}
	if want != "" || wantError != "" {
		t.Fatal("Copy did not send the expected result.")
	}
}

// The viewport starts 20 CSS pixels inside the fixture on both axes.
// Check the first row and the lower edge, with room for JPEG quantization.
func requireScrolledViewport(t *testing.T, data []byte, width, height int) {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	requireOK(t, err)
	if img.Bounds().Size() != image.Pt(width, height) {
		t.Fatalf("Got %v, want %d × %d", img.Bounds(), width, height)
	}
	for _, sample := range []struct{ x, y, channel int }{
		{16, 0, 0}, {width - 16, 0, 1}, {16, height / 2, 2}, {width - 16, height - 2, 2},
	} {
		r, g, b, _ := img.At(sample.x, sample.y).RGBA()
		for channel, value := range [...]uint32{r, g, b} {
			if channel == sample.channel && value < 0xc000 || channel != sample.channel && value > 0x4000 {
				t.Fatalf("Pixel (%d,%d) in %dx%d is (%d,%d,%d), want primary channel %d",
					sample.x, sample.y, width, height, r, g, b, sample.channel)
			}
		}
	}
}

func expectMenuDownload(t *testing.T, s *Stream, human Actor, before ControlState, want []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var event struct {
		mediaNotice
		AutoSave bool `json:"auto_save"`
	}
	requireOK(t, s.tab.until(ctx, func() (bool, error) {
		messages, err := s.window.Flush(time.Now())
		for _, message := range messages {
			if json.Unmarshal(message.Data, &event) == nil && event.Type == mediaDownload && event.DownloadID != "" {
				return true, err
			}
		}
		return false, err
	}))
	if event.AutoSave || event.Name != "photo.png" || s.tab.control.Observe() != before {
		t.Fatal("The image download changed control or bypassed the download policy.")
	}
	file, err := s.tab.manager.Download(ctx, human, s.tab.id, event.DownloadID)
	requireOK(t, err)
	got, err := io.ReadAll(io.LimitReader(file.Body, int64(len(want))+1))
	requireOK(t, file.Body.Close())
	requireOK(t, err)
	if !bytes.Equal(got, want) {
		t.Fatal("The download did not contain the menu image.")
	}
}

// The report job compares launch density with the production capture policy.
func TestBrowserStreamReport(t *testing.T) {
	if os.Getenv("COMPOZY_STREAM_REPORT") == "" {
		t.Skip("The stream report runs in its own CI job.")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(
			w,
			`<!doctype html><style>body{margin:0;height:6000px;background:repeating-linear-gradient(black 0 1px,white 1px 4px)}::-webkit-scrollbar{display:none}</style>`,
		)
	}))
	defer site.Close()
	for _, density := range []int{2, 0} {
		m, a, _ := chromiumServiceAtDensity(t, density)
		tab, err := m.Open(
			ctx,
			a,
			OpenRequest{URL: site.URL, Viewport: Viewport{Mode: viewportFill, Width: 1440, Height: 860}},
		)
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if density == 2 {
			for _, quality := range []int{80, 85, 92} {
				work, stop := context.WithTimeout(ctx, 5*time.Second)
				events, err := subscribeCast(work, live.driver)
				requireOK(t, err)
				start := time.Now()
				requireOK(
					t,
					live.driver.Call(
						work,
						"",
						0,
						"Page.startScreencast",
						map[string]any{"format": "jpeg", "quality": quality, "sendLastFrame": true},
						nil,
					),
				)
				select {
				case event := <-events:
					var frame struct{ Data string }
					requireOK(t, json.Unmarshal(event.Params, &frame))
					raw, err := base64.StdEncoding.DecodeString(frame.Data)
					requireOK(t, err)
					cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
					requireOK(t, err)
					t.Logf(
						"density_probe platform=%s quality=%d width=%d height=%d density=%.3f supported=%t bytes=%d duration=%s",
						runtime.GOOS,
						quality,
						cfg.Width,
						cfg.Height,
						float64(cfg.Width)/1440,
						cfg.Width == 2880,
						len(raw),
						time.Since(start),
					)
					requireOK(t, live.driver.Call(work, "", 0, "Page.stopScreencast", nil, nil))
					if quality == DefaultStreamQuality {
						reportMotionJPEG(t, raw, cfg.Width)
					}
				case <-work.Done():
					stop()
					t.Fatal(work.Err())
				}
				stop()
			}
			continue
		}
		human := Actor{Kind: ActorHuman, ID: "operator", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		ticket, err := m.MintAttachTicket(
			ctx,
			human,
			AttachBinding{a.ProfileID, a.WorkspaceID, tab.TabID, AttachOperate},
		)
		requireOK(t, err)
		s, err := m.Attach(ctx, human, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, s.Close(ctx)) }()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"display","css_width":1440,"css_height":860,"dpr":2}`)))
		reportStreamPhase(t, ctx, s, "first", time.Second)
		requireOK(
			t,
			live.driver.Call(
				ctx,
				"",
				0,
				"Runtime.evaluate",
				map[string]any{
					"expression": `{let end=performance.now()+10000;function step(){scrollBy(0,3);if(performance.now()<end)requestAnimationFrame(step)}step()}`,
				},
				nil,
			),
		)
		reportStreamPhase(t, ctx, s, "scroll", 10*time.Second)
		reportStreamPhase(t, ctx, s, "static", 30*time.Second)
	}
}

// Exercise the same writer as a late viewer. Only the call that reduces the image is timed.
func reportMotionJPEG(t *testing.T, raw []byte, width int) {
	t.Helper()
	w := wire.NewFrameWindow(nil)
	before := time.Now().Add(-time.Second)
	for range 6 {
		requireOK(t, w.Probe())
	}
	probes, err := w.Flush(before)
	requireOK(t, err)
	w.Picture(before)
	for range probes {
		w.Ack(time.Now())
	}
	w.TakePicture(time.Now())
	meta := wire.FrameMeta{MotionWidth: width / 2}
	accepted, err := w.OfferFrame(raw, true, time.Now(), meta, w.CaptureVersion())
	requireOK(t, err)
	if !accepted {
		t.Fatal("The motion picture did not enter the queue.")
	}
	start := time.Now()
	messages, err := w.Next(start)
	elapsed := time.Since(start)
	requireOK(t, err)
	for _, msg := range messages {
		if msg.Binary && len(msg.Data) != 0 {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(msg.Data))
			requireOK(t, err)
			t.Logf("motionJPEG source_width=%d width=%d bytes=%d duration=%s", width, cfg.Width, len(msg.Data), elapsed)
		}
	}
}

func scrollStream(t *testing.T, ctx context.Context, s *Stream, phase string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	const script = `(() => {
        window.scrollSteps = 0;
        function step() {
            scrollBy(0, 3);
            if (++window.scrollSteps < 120) requestAnimationFrame(step);
        }
        requestAnimationFrame(step);
    })()`
	requireOK(t, s.tab.driver.Call(ctx, "", 0, cdpEvaluate, map[string]any{fieldExpression: script}, nil))
	return readStreamPhase(t, ctx, s, phase, 250*time.Millisecond, func() bool {
		var steps int
		requireOK(t, s.tab.read(ctx, "window.scrollSteps", &steps))
		at, idle := s.window.IdleDeadline()
		return steps == 120 && idle && !time.Now().Before(at) && !s.needsStill
	})
}

func reportStreamPhase(t *testing.T, ctx context.Context, s *Stream, phase string, duration time.Duration) []byte {
	t.Helper()
	return readStreamPhase(t, ctx, s, phase, duration, nil)
}

func readStreamPhase(
	t *testing.T,
	ctx context.Context,
	s *Stream,
	phase string,
	duration time.Duration,
	complete func() bool,
) []byte {
	var last []byte
	t.Helper()
	stop := time.NewTimer(duration)
	defer stop.Stop()
	timer := time.NewTimer(0)
	defer timer.Stop()
	var bytesSent int
	for {
		delay, active, err := s.CaptureDelay(ctx)
		requireOK(t, err)
		still := false
		if at, ok := s.window.StillAt(); ok && (!active || time.Until(at) < delay) {
			still = true
			delay = time.Until(at)
			active = true
		}
		if active {
			timer.Reset(delay)
		} else {
			timer.Stop()
		}
		var messages []wire.Message
		select {
		case <-stop.C:
			if complete != nil && !complete() {
				stop.Reset(duration)
				continue
			}
			stats, err := json.Marshal(s.stats(time.Now()))
			requireOK(t, err)
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			t.Logf("phase=%s bytes=%d heap_bytes=%d stream=%s", phase, bytesSent, mem.HeapAlloc, stats)
			if s.stats(time.Now()).FramesSent == 0 {
				t.Fatal("No picture arrived.")
			}
			return last
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-s.window.WriterReady():
			messages, err = s.window.Next(time.Now())
		case <-timer.C:
			if still {
				messages, err = s.window.Next(time.Now())
			} else {
				messages, err = s.Next(ctx, time.Now())
			}
		}
		requireOK(t, err)
		for _, msg := range messages {
			if msg.Binary {
				if len(msg.Data) > 0 {
					last = msg.Data
					if phase == "retina scroll" {
						cfg, err := jpeg.DecodeConfig(bytes.NewReader(last))
						requireOK(t, err)
						if cfg.Width != 2880 {
							t.Fatalf("Scroll width = %d", cfg.Width)
						}
					}
					bytesSent += len(msg.Data)
					s.RecordSent(msg.Data, time.Now())
				}
				s.window.Ack(time.Now())
			}
		}
	}
}

// Resume can precede first paint. Wait for the writer schedule and leave the picture unacknowledged.
func firstStreamPicture(t *testing.T, ctx context.Context, s *Stream) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		delay, active, err := s.CaptureDelay(ctx)
		requireOK(t, err)
		if active {
			timer.Reset(delay)
		} else {
			timer.Stop()
		}
		select {
		case <-ctx.Done():
			t.Fatal("The stream did not schedule the first frame.", ctx.Err())
		case <-s.window.WriterReady():
			continue
		case <-timer.C:
			messages, err := s.Next(ctx, time.Now())
			requireOK(t, err)
			if len(messages) == 0 || !messages[len(messages)-1].Binary {
				t.Fatal("The stream did not send a frame.")
			}
			return messages[len(messages)-1].Data
		}
	}
}

func nextStreamPicture(t *testing.T, ctx context.Context, s *Stream, wantNavigation bool) []byte {
	t.Helper()
	var data []byte
	navigation := false
	requireOK(t, s.tab.until(ctx, func() (bool, error) {
		_, _, err := s.CaptureDelay(ctx)
		if err != nil {
			return false, err
		}
		messages, err := s.Next(ctx, time.Now())
		for _, message := range messages {
			if !message.Binary {
				if string(message.Data) == `{"type":"navigation"}` {
					navigation = true
				}
				continue
			}
			s.window.Ack(time.Now())
			if len(message.Data) == 0 {
				continue
			}
			if wantNavigation && !navigation {
				t.Fatal("picture preceded navigation")
			}
			data = message.Data
		}
		return data != nil, err
	}))
	return data
}

func TestStreamFirstPaint(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	m, scope, _ := chromiumService(t)
	human := Actor{
		Kind:        ActorHuman,
		ID:          "operator",
		IsOperator:  true,
		ProfileID:   scope.ProfileID,
		WorkspaceID: scope.WorkspaceID,
	}
	blocked := make(chan struct{}, 2)
	pending := make(chan struct{}, 1)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/initial":
			fmt.Fprint(w, `<!doctype html><style>body{background:red}</style>Old
				<script>onwheel=()=>document.body.style.background="blue"</script>`)
		case "/pending":
			select {
			case pending <- struct{}{}:
			case <-ctx.Done():
				return
			}
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
		case "/a":
			w.Header().Set("Cache-Control", "public, max-age=600")
			fmt.Fprint(w, `<!doctype html><body style="background:red" onclick="document.title='clicked'">A`)
		case "/b":
			fmt.Fprint(w, `<!doctype html><body style="background:blue">B`)
		case "/green", "/stop":
			fmt.Fprintf(w, `<!doctype html><link rel="stylesheet" href="/slow.css?from=%s"><body>New`, r.URL.Path)
		case "/slow.css":
			w.Header().Set("Content-Type", "text/css")
			w.Header().Set("Cache-Control", "no-store")
			blocked <- struct{}{}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
			}
			fmt.Fprint(w, "body{background:lime}")
		default:
			fmt.Fprint(w, "<!doctype html><body></body>")
		}
	}))
	defer site.Close()
	defer cancel()
	v, err := m.Open(ctx, human, OpenRequest{URL: site.URL + "/initial", Runtime: RuntimeHeadless})
	requireOK(t, err)
	ticket, err := m.MintAttachTicket(
		ctx,
		human,
		AttachBinding{human.ProfileID, human.WorkspaceID, v.TabID, AttachOperate},
	)
	requireOK(t, err)
	s, err := m.Attach(ctx, human, v.TabID, ticket.Token, wire.NewFrameWindow(nil))
	requireOK(t, err)
	defer func() { requireOK(t, s.Close(ctx)) }()
	s.window.SetPageInfo(true)
	requireOK(t, s.Handle(ctx, []byte(`{"type":"take_control"}`)))
	stopTrace := traceHistoryEvents(t, ctx, s.tab)
	defer stopTrace()
	nextPicture := func(wantNavigation bool) []byte {
		t.Helper()
		return nextStreamPicture(t, ctx, s, wantNavigation)
	}
	nextPicture(false)
	exercisePendingDocument(t, ctx, m, s, human, pending, nextPicture)
	exercisePaintHistory(t, ctx, m, s, human, site.URL, nextPicture)
	old, _ := s.tab.streamStamp()
	revision := func() uint64 { _, r := s.tab.media.viewport.Current(); return r }()
	for _, path := range []string{"/green", "/blank", "/stop"} {
		_, err = m.Navigate(ctx, human, v.TabID, NavigateRequest{URL: site.URL + path, Readiness: readinessNone})
		requireOK(t, err)
		if path != "/blank" {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-blocked:
			}
			if _, active, err := s.CaptureDelay(ctx); err != nil || active {
				t.Fatalf("capture before paint = %v, %v", active, err)
			}
			requireCode(
				t,
				s.validateFrame(inputMouse, &streamInput{Revision: &revision, Generation: old}),
				ErrorCodePermissionDenied,
			)
			if path == "/stop" {
				state := s.tab.snapshot()
				_, err = m.Navigate(
					ctx,
					human,
					v.TabID,
					NavigateRequest{Direction: "stop", NavigationID: state.NavigationID},
				)
				requireOK(t, err)
			}
		}
		data := nextPicture(true)
		img, err := jpeg.Decode(bytes.NewReader(data))
		requireOK(t, err)
		red, green, blue, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
		if path == "/green" && (green < 50000 || red > 10000 || blue > 10000) {
			t.Fatalf("first picture = %d %d %d", red, green, blue)
		}
		if gen, ready := s.tab.streamStamp(); !ready || gen <= old {
			t.Fatalf("generation=%d ready=%t", gen, ready)
		} else {
			old = gen
		}
	}
}

// Record the navigation events because cache eligibility depends on the Chromium build.
func traceHistoryEvents(t *testing.T, ctx context.Context, tab *liveTab) func() {
	t.Helper()
	trace, cancel := context.WithCancel(ctx)
	events, err := tab.driver.SubscribeEvents(trace)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for e := range events {
			if e.SessionID != "" {
				continue
			}
			switch e.Method {
			case cdpPageFrameNavigated, cdpPageNavigatedWithinDocument, frameLoading, frameStopped,
				"Page.lifecycleEvent", "Page.backForwardCacheNotUsed":
				var p struct {
					Type, Name, NavigationType, LoaderID, URL string
					Frame                                     struct{ URL, LoaderID string }
				}
				if json.Unmarshal(e.Params, &p) == nil {
					t.Logf("IT-023 %s %s %s %s %s %s", e.Method, p.Type+p.NavigationType, p.Name,
						p.LoaderID+p.Frame.LoaderID, p.URL, p.Frame.URL)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func exercisePendingDocument(
	t *testing.T, ctx context.Context, m *Manager, s *Stream, human Actor,
	pending <-chan struct{}, picture func(bool) []byte,
) {
	t.Helper()
	old, _ := s.tab.streamStamp()
	var started bool
	requireOK(t, s.tab.read(ctx, `(setTimeout(()=>location.assign('/pending'),0),true)`, &started))
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	requireOK(t, s.tab.until(ctx, func() (bool, error) { return s.tab.snapshot().Loading, nil }))
	_, rev := s.tab.media.viewport.Current()
	wheel := fmt.Appendf(nil, `{"type":"wheel","x":5,"y":10,"deltaY":12,"revision":%d,"generation":%d}`, rev, old)
	requireOK(t, s.Handle(ctx, wheel))
	requireOK(t, s.tab.until(ctx, func() (bool, error) {
		img, err := jpeg.Decode(bytes.NewReader(picture(false)))
		if err != nil {
			return false, err
		}
		r, g, b, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
		return b > 50000 && r < 10000 && g < 10000, nil
	}))
	state := s.tab.snapshot()
	if gen, ready := s.tab.streamStamp(); gen != old || !ready || !state.Loading {
		t.Fatalf("The source document changed before the response: %+v", state)
	}
	_, err := m.Navigate(ctx, human, s.tab.id, NavigateRequest{Direction: "stop", NavigationID: state.NavigationID})
	requireOK(t, err)
}

func exercisePaintHistory(
	t *testing.T, ctx context.Context, m *Manager, s *Stream, human Actor, base string, picture func(bool) []byte,
) {
	t.Helper()
	for _, path := range []string{"/a", "/b"} {
		_, err := m.Navigate(ctx, human, s.tab.id, NavigateRequest{URL: base + path})
		requireOK(t, err)
		picture(true)
	}
	back := NavigateRequest{Direction: "back", Readiness: readinessNone}
	_, err := m.Navigate(ctx, human, s.tab.id, back)
	requireOK(t, err)
	img, err := jpeg.Decode(bytes.NewReader(picture(true)))
	requireOK(t, err)
	r, g, b, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
	if r < 50000 || g > 10000 || b > 10000 || s.tab.snapshot().URL != base+"/a" {
		t.Fatalf("Back did not show A: %d %d %d", r, g, b)
	}
	gen, _ := s.tab.streamStamp()
	_, rev := s.tab.media.viewport.Current()
	for _, action := range []string{cdpMousePressed, cdpMouseReleased} {
		buttons := 0
		if action == cdpMousePressed {
			buttons = 1
		}
		click := fmt.Appendf(nil, `{"type":"mouse","action":"%s","x":10,"y":10,"button":"left",
			"buttons":%d,"clickCount":1,"revision":%d,"generation":%d}`, action, buttons, rev, gen)
		requireOK(t, s.Handle(ctx, click))
	}
	requireOK(t, s.tab.until(ctx, func() (bool, error) {
		var clicked bool
		err := s.tab.read(ctx, `document.title === "clicked"`, &clicked)
		return clicked, err
	}))
	var pushed bool
	requireOK(t, s.tab.read(ctx, `(history.pushState({}, "", "#entry"),true)`, &pushed))
	requireOK(t, s.tab.until(ctx, func() (bool, error) { return s.tab.snapshot().URL == base+"/a#entry", nil }))
	_, err = m.Navigate(ctx, human, s.tab.id, back)
	requireOK(t, err)
	state := s.tab.snapshot()
	if current, ready := s.tab.streamStamp(); current != gen || !ready || state.Loading || state.URL != base+"/a" {
		t.Fatalf("Back within A changed the document or kept the loading state: %+v", state)
	}
}
