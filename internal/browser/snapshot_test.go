package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

type mockPage struct {
	PageDriver
	call func(context.Context, string, uint64, string, any, any) error
}

func (p mockPage) Call(ctx context.Context, s string, epoch uint64, method string, params, result any) error {
	return p.call(ctx, s, epoch, method, params, result)
}

func TestRefRegistry(t *testing.T) {
	t.Parallel()
	a := Actor{Kind: ActorHuman, ID: "one"}
	b := Actor{Kind: ActorExtension, ID: "two"}
	nodes := map[int]NodeRef{1: {"child", "f", 41}}
	t.Run("Should keep each observer generation and reject late publication", func(t *testing.T) {
		t.Parallel()
		r := NewRefRegistry()
		requireOK(t, r.Publish(r.Begin(a), nodes))
		requireOK(t, r.Publish(r.Begin(b), nodes))
		ref, err := r.Resolve(a, "ref=1:1")
		requireOK(t, err)
		if ref != nodes[1] {
			t.Fatal(ref)
		}
		_, err = r.Resolve(b, "1:1")
		requireCode(t, err, ErrorCodeStaleRef)
		older := r.Begin(a)
		requireOK(t, r.Publish(r.Begin(a), nodes))
		requireCode(t, r.Publish(older, nodes), ErrorCodeStaleRef)
		_, err = r.Resolve(b, "2:1")
		requireOK(t, err)
	})
	t.Run("Should revoke all generations across document and owner changes", func(t *testing.T) {
		t.Parallel()
		for _, event := range []string{
			"Page.frameNavigated",
			"Page.frameDetached",
			"Page.frameAttached",
			"Target.detachedFromTarget",
			"takeover",
			"runtime",
		} {
			c := NewSessionControl(fenceDriver{})
			r := c.Refs()
			requireOK(t, r.Publish(r.Begin(a), nodes))
			requireOK(t, r.Publish(r.Begin(b), nodes))
			pending := r.Begin(a)
			switch event {
			case "takeover":
				requireOK(t, c.Take(t.Context(), a))
			case "runtime":
				r.Invalidate()
			default:
				r.HandleEvent(CDPEvent{Method: event})
			}
			requireCode(t, r.Publish(pending, nodes), ErrorCodeStaleRef)
			_, err := r.Resolve(a, "1:1")
			requireCode(t, err, ErrorCodeStaleRef)
			_, err = r.Resolve(b, "2:1")
			requireCode(t, err, ErrorCodeStaleRef)
		}
	})
}

func TestFormatSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("Should scale only the agent snapshot when the native display density changes", func(t *testing.T) {
		t.Parallel()
		var response []byte
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, result any) error {
			if method != "Page.captureScreenshot" {
				t.Fatalf("unexpected call %s", method)
			}
			return json.Unmarshal(response, result)
		}}
		tab := testInputStream(t, AttachRead, page).tab
		tab.info.Runtime = RuntimeDesktop
		tab.info.Scale = 1
		tab.info.Viewport = Viewport{Mode: viewportFill, Width: 160, Height: 100}
		for _, density := range []int{1, 2} {
			var raster bytes.Buffer
			requireOK(t, png.Encode(&raster, image.NewRGBA(image.Rect(0, 0, 160*density, 100*density))))
			var err error
			response, err = json.Marshal(map[string][]byte{"data": raster.Bytes()})
			requireOK(t, err)
			snapshot, err := tab.capture(t.Context(), captureCSS)
			requireOK(t, err)
			cfg, err := png.DecodeConfig(bytes.NewReader(snapshot))
			requireOK(t, err)
			if cfg.Width != 160 || cfg.Height != 100 {
				t.Fatalf("agent image at %dx = %dx%d", density, cfg.Width, cfg.Height)
			}
			saved, err := tab.capture(t.Context(), captureSurface)
			requireOK(t, err)
			if !bytes.Equal(saved, raster.Bytes()) {
				t.Fatalf("saved screenshot changed at %dx", density)
			}
		}
	})
	t.Run("Should preserve agent and saved image sizes on a dense headless display", func(t *testing.T) {
		t.Parallel()
		img := image.NewRGBA(image.Rect(0, 0, 640, 480))
		corners := []image.Point{{0, 0}, {639, 479}}
		for _, p := range corners {
			img.Set(p.X, p.Y, color.White)
		}
		var buf bytes.Buffer
		requireOK(t, png.Encode(&buf, img))
		response, err := json.Marshal(map[string][]byte{"data": buf.Bytes()})
		requireOK(t, err)
		buf.Reset()
		requireOK(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1280, 960))))
		full, err := json.Marshal(map[string][]byte{"data": buf.Bytes()})
		requireOK(t, err)
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, result any) error {
			if method == "Page.getLayoutMetrics" {
				return json.Unmarshal([]byte(`{"cssVisualViewport":{"pageX":31.5,"pageY":76.25}}`), result)
			}
			args, ok := params.(map[string]any)
			if !ok || method != "Page.captureScreenshot" {
				t.Errorf("unexpected call %s", method)
			}
			if _, clipped := args["clip"]; !clipped {
				return json.Unmarshal(full, result)
			}
			clip, ok := args["clip"].(map[string]any)
			if !ok || clip["scale"] != 0.5 || clip["width"] != 640 || clip["height"] != 480 ||
				clip["x"] != 31.5 || clip["y"] != 76.25 {
				t.Errorf("clip = %+v", clip)
			}
			return json.Unmarshal(response, result)
		}}
		stream := testInputStream(t, AttachRead, page)
		stream.tab.info.Scale = 2
		stream.tab.info.Runtime = RuntimeHeadless
		stream.tab.info.Viewport = Viewport{Mode: viewportFill, Width: 640, Height: 480}
		stream.tab.vault.set(stream.tab.id, vaultTab{refs: []string{"vault:browser/test"}})
		data, err := stream.tab.capture(t.Context(), captureCSS)
		requireOK(t, err)
		saved, err := stream.tab.capture(t.Context(), captureSurface)
		requireOK(t, err)
		cfg, err := png.DecodeConfig(bytes.NewReader(saved))
		requireOK(t, err)
		if cfg.Width != 1280 || cfg.Height != 960 {
			t.Fatalf("Saved screenshot = %dx%d", cfg.Width, cfg.Height)
		}
		crop, err := stream.tab.capture(t.Context(), captureCrop)
		requireOK(t, err)
		if !bytes.Equal(crop, data) {
			t.Fatal("The annotation at default zoom changed the masked image.")
		}
		masked, err := png.Decode(bytes.NewReader(data))
		requireOK(t, err)
		for _, p := range corners {
			if color.RGBAModel.Convert(masked.At(p.X, p.Y)) != (color.RGBA{A: 255}) {
				t.Fatalf("The Vault mask missed %v in the scaled snapshot.", p)
			}
		}
	})
	t.Run("Should release the display lock without a screenshot when the origin is unavailable", func(t *testing.T) {
		t.Parallel()
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, _ any) error {
			if method != "Page.getLayoutMetrics" {
				t.Errorf("Unexpected call %s", method)
			}
			return context.DeadlineExceeded
		}}
		tab := testInputStream(t, AttachRead, page).tab
		tab.info.Scale = 2
		_, err := tab.capture(t.Context(), captureCSS)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Missing layout error: %v", err)
		}
		if !tab.media.viewport.metricsMu.TryLock() {
			t.Fatal("The failed capture retained the display lock.")
		}
		tab.media.viewport.metricsMu.Unlock()
	})
	t.Run("Should redact sensitive content and shed visible text before deep tree nodes", func(t *testing.T) {
		t.Parallel()
		values := &RedactedValues{}
		values.Register("top-secret")
		page := SnapshotPage{Title: "top-secret", VisibleText: strings.Repeat("x", SnapshotBudget), Nodes: []AXNode{
			{Role: "main", Name: "data:text/plain,hidden"},
			{Role: "textbox", Name: "Password", Password: true, Value: "sensitive", Depth: 1},
			{Role: "button", Name: "top-secret", Depth: 1, NodeRef: NodeRef{"child", "frame", 32}},
		}}
		out, refs := FormatSnapshot(page, 4, 0, values)
		if !slices.Equal(out.Omitted, []string{"visible_text"}) || out.VisibleText != "" ||
			!strings.Contains(out.Tree, "[ref=4:3]") ||
			refs[3].BackendNodeID != 32 {
			t.Fatal(out, refs)
		}
		for _, secret := range []string{"sensitive", "hidden", "top-secret"} {
			if strings.Contains(out.Title+out.Tree, secret) {
				t.Fatal("unmasked value")
			}
		}
		page.Nodes = append(
			page.Nodes,
			AXNode{Role: "link", Depth: 2, Name: strings.Repeat("界", 8000), BackendNodeID: 99},
			AXNode{Role: "footer"},
		)
		out, refs = FormatSnapshot(page, 5, 0, values)
		if len(out.Tree) > SnapshotBudget || !strings.Contains(out.Tree, "footer") || len(refs) != 1 ||
			!slices.Equal(out.Omitted, []string{"visible_text", "tree"}) {
			t.Fatal(out.Omitted, refs)
		}
	})
	t.Run("Should hide passwords echoed in other nodes and visible text", func(t *testing.T) {
		t.Parallel()
		page := SnapshotPage{VisibleText: "Echoed password-value", Nodes: []AXNode{
			{Role: "textbox", Name: "Password", Value: "password-value", Password: true},
			{Role: "heading", Name: "password-value"},
		}}
		out, _ := FormatSnapshot(page, 3, 0, nil)
		if strings.Contains(out.Tree+out.VisibleText, "password-value") || !strings.Contains(out.Tree, "Password") {
			t.Fatal("password disclosure or missing label")
		}
	})
	t.Run("Should read local and remote frames once without taking control", func(t *testing.T) {
		t.Parallel()
		var reads []FrameSession
		driver := mockPage{
			call: func(_ context.Context, session string, epoch uint64, method string, params any, result any) error {
				if epoch != 0 {
					t.Fatalf("read %s used control epoch %d", method, epoch)
				}
				if method == "Page.getFrameTree" {
					if session == "" {
						return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"top"},"childFrames":[
							{"frame":{"id":"local"},"childFrames":[{"frame":{"id":"child"}}]}
						]}}`), result)
					}
					return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"child"},
						"childFrames":[{"frame":{"id":"nested"}}]}}`), result)
				}
				if method != "Accessibility.getFullAXTree" {
					t.Fatal(method)
				}
				frame := params.(map[string]string)["frameId"]
				reads = append(reads, FrameSession{session, frame})
				if frame == "child" {
					return json.Unmarshal([]byte(
						`{"nodes":[{"nodeId":"1","role":{"value":"button"},"name":{"value":"Submit"},"backendDOMNodeId":42}]}`,
					), result)
				}
				return json.Unmarshal(
					[]byte(`{"nodes":[{"nodeId":"1","role":{"value":"main"},"backendDOMNodeId":11}]}`),
					result,
				)
			},
		}
		source := &DriverSnapshotSource{
			Driver: driver,
			Frames: []FrameSession{{"", ""}, {"o", "child"}},
			State:  func(context.Context) (SnapshotPage, error) { return SnapshotPage{TabID: "tab"}, nil },
		}
		c := NewSessionControl(fenceDriver{})
		a := Actor{Kind: ActorHuman, ID: "a"}
		out, err := c.Refs().Snapshot(t.Context(), a, source, SnapshotRequest{}, nil)
		requireOK(t, err)
		want := []FrameSession{{"", "top"}, {"", "local"}, {"o", "child"}, {"o", "nested"}}
		if !slices.Equal(reads, want) {
			t.Fatalf("frame reads = %v, want %v", reads, want)
		}
		if !strings.Contains(out.Tree, `button "Submit" [ref=1:3]`) || c.Observe().Owner != Unclaimed {
			t.Fatal(out)
		}
		for ref, wantNode := range map[string]NodeRef{
			"1:2": {"", "local", 11}, "1:3": {"o", "child", 42}, "1:4": {"o", "nested", 11},
		} {
			node, err := c.Refs().Resolve(a, ref)
			requireOK(t, err)
			if node != wantNode {
				t.Fatalf("ref %s = %+v, want %+v", ref, node, wantNode)
			}
		}
	})
	t.Run("Should read the page and name the frames that stalled or went away", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			driver := mockPage{call: func(
				ctx context.Context, session string, _ uint64, method string, params, result any,
			) error {
				switch session {
				case "stalled":
					<-ctx.Done()
					return ctx.Err()
				case "ended":
					return cdp.ErrTargetDetached
				}
				switch method {
				case cdpGetFrameTree:
					return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"top"},
						"childFrames":[{"frame":{"id":"local"}},{"frame":{"id":"removed"}}]}}`), result)
				case cdpDescribeNode:
					frame := map[int64]string{
						5: `{"node":{"frameId":"pay","attributes":["src","https://pay.example/card?key=private"]}}`,
						6: `{"node":{"frameId":"ad","attributes":["id","banner"]}}`,
						7: `{"node":{"frameId":"local","attributes":["src","/local"]}}`,
					}[params.(map[string]int64)["backendNodeId"]]
					return json.Unmarshal([]byte(frame), result)
				}
				switch params.(map[string]string)["frameId"] {
				case "top":
					return json.Unmarshal([]byte(`{"nodes":[
						{"nodeId":"1","role":{"value":"RootWebArea"},"backendDOMNodeId":1},
						{"nodeId":"5","parentId":"1","role":{"value":"Iframe"},"backendDOMNodeId":5},
						{"nodeId":"6","parentId":"1","role":{"value":"Iframe"},"backendDOMNodeId":6},
						{"nodeId":"7","parentId":"1","role":{"value":"Iframe"},"backendDOMNodeId":7}
					]}`), result)
				case "local":
					return json.Unmarshal([]byte(
						`{"nodes":[{"nodeId":"1","role":{"value":"button"},"name":{"value":"Send"},"backendDOMNodeId":9}]}`,
					), result)
				}
				return errors.New("frame not found")
			}}
			source := &DriverSnapshotSource{
				Driver: driver,
				Frames: []FrameSession{{"", ""}, {"ended", "ad"}, {"stalled", "pay"}},
				State:  func(context.Context) (SnapshotPage, error) { return SnapshotPage{}, nil },
			}
			started := time.Now()
			out, err := NewRefRegistry().Snapshot(t.Context(), Actor{}, source, SnapshotRequest{}, nil)
			requireOK(t, err)
			if !slices.Equal(out.Omitted, []string{"frame:https://pay.example", "frame"}) ||
				!strings.Contains(out.Tree, `button "Send"`) || time.Since(started) >= SnapshotTimeout {
				t.Fatalf("Snapshot after %v omits %v:\n%s", time.Since(started), out.Omitted, out.Tree)
			}
		})
	})
	t.Run("Should place each node once under its parent when Chromium replies level by level", func(t *testing.T) {
		t.Parallel()
		source := &DriverSnapshotSource{
			State: func(context.Context) (SnapshotPage, error) { return SnapshotPage{}, nil },
			Driver: mockPage{call: func(_ context.Context, _ string, _ uint64, method string, _, result any) error {
				if method == "Page.getFrameTree" {
					return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"top"}}}`), result)
				}
				return json.Unmarshal([]byte(`{"nodes":[
					{"nodeId":"1","role":{"value":"RootWebArea"},"backendDOMNodeId":1},
					{"nodeId":"2","parentId":"1","role":{"value":"listitem"},"name":{"value":"One"},"backendDOMNodeId":2},
					{"nodeId":"3","parentId":"1","ignored":true},
					{"nodeId":"4","parentId":"3","role":{"value":"listitem"},"name":{"value":"Two"},"backendDOMNodeId":4},
					{"nodeId":"5","parentId":"2","role":{"value":"link"},"name":{"value":"First"},"backendDOMNodeId":5},
					{"nodeId":"6","parentId":"4","role":{"value":"link"},"name":{"value":"Second"},"backendDOMNodeId":6},
					{"nodeId":"6","parentId":"4","role":{"value":"link"},"name":{"value":"Second"},"backendDOMNodeId":6}
				]}`), result)
			}},
		}
		out, err := NewRefRegistry().Snapshot(t.Context(), Actor{}, source, SnapshotRequest{}, nil)
		requireOK(t, err)
		want := strings.Join([]string{
			`- RootWebArea [ref=1:1]`,
			`  - listitem "One" [ref=1:2]`,
			`    - link "First" [ref=1:3]`,
			`  - listitem "Two" [ref=1:4]`,
			`    - link "Second" [ref=1:5]`,
		}, "\n")
		if out.Tree != want {
			t.Fatalf("Tree = \n%s\nwant\n%s", out.Tree, want)
		}
	})
	t.Run("Should keep deep links and drop wrappers and repeated text over the budget", func(t *testing.T) {
		t.Parallel()
		page := SnapshotPage{Nodes: []AXNode{{Role: "RootWebArea", Name: "News"}}}
		want := make(map[int]NodeRef)
		for i := range 100 {
			for depth := 1; depth < 9; depth++ {
				page.Nodes = append(page.Nodes, AXNode{Role: "generic", Depth: depth})
			}
			name, ref := fmt.Sprintf("Story %03d", i), NodeRef{BackendNodeID: int64(i + 1)}
			page.Nodes = append(page.Nodes, AXNode{Role: "link", Name: name, Depth: 9, NodeRef: ref})
			want[len(page.Nodes)] = ref
			page.Nodes = append(page.Nodes, AXNode{Role: "StaticText", Name: name, Depth: 10})
		}
		for i, role := range []string{"Date", "DateTime", "InputTime", "ColorWell", "DisclosureTriangle"} {
			ref := NodeRef{BackendNodeID: int64(i + 1000)}
			page.Nodes = append(page.Nodes, AXNode{Role: role, Depth: 1, NodeRef: ref})
			want[len(page.Nodes)] = ref
		}
		out, refs := FormatSnapshot(page, 1, 0, nil)
		if len(out.Tree) > SnapshotBudget || !slices.Equal(out.Omitted, []string{"tree"}) {
			t.Fatalf("Tree has %d bytes and omits %v", len(out.Tree), out.Omitted)
		}
		if !maps.Equal(refs, want) ||
			!strings.HasPrefix(out.Tree, "- RootWebArea \"News\"\n  - link \"Story 000\" [ref=1:10]\n") {
			t.Fatalf("Kept %d of %d links:\n%.300s", len(refs), len(want), out.Tree)
		}
	})
	t.Run("Should fill the budget from shallow controls and drop the children of an omitted link", func(t *testing.T) {
		t.Parallel()
		page := SnapshotPage{Nodes: []AXNode{{Role: "RootWebArea"}, {Role: "navigation", Name: "Site", Depth: 1}}}
		for i := range 1000 {
			page.Nodes = append(page.Nodes, AXNode{Role: "link", Name: fmt.Sprintf("Section %04d", i), Depth: 2})
		}
		page.Nodes = append(
			page.Nodes,
			AXNode{Role: "dialog", Name: "Consent", Depth: 1},
			AXNode{Role: "link", Name: strings.Repeat("x", SnapshotBudget), Depth: 1},
			AXNode{Role: "button", Name: "Orphan", Depth: 2},
		)
		out, _ := FormatSnapshot(page, 1, 0, nil)
		if len(out.Tree) > SnapshotBudget || len(out.Tree) < SnapshotBudget-100 {
			t.Fatalf("Tree has %d bytes", len(out.Tree))
		}
		if !strings.Contains(out.Tree, `link "Section 0000"`) || !strings.HasSuffix(out.Tree, `- dialog "Consent"`) {
			t.Fatalf("The cut lost a whole level or a later shallow control: %.200s", out.Tree)
		}
	})
	t.Run("Should report unfinished stages after ten seconds", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			driver := mockPage{call: func(ctx context.Context, _ string, _ uint64, _ string, _, _ any) error {
				<-ctx.Done()
				return ctx.Err()
			}}
			source := &DriverSnapshotSource{
				Driver: driver,
				State:  func(context.Context) (SnapshotPage, error) { return SnapshotPage{}, nil },
			}
			start := time.Now()
			_, err := NewRefRegistry().Snapshot(t.Context(), Actor{}, source, SnapshotRequest{IncludeImage: true}, nil)
			requireCode(t, err, ErrorCodeTimeout)
			if time.Since(start) != 10*time.Second ||
				!slices.Equal(err.(*Error).PendingStages, []string{"ax_tree", "screenshot"}) {
				t.Fatal(err)
			}
		})
	})
}
