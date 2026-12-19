package browser

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestViewport(t *testing.T) {
	t.Parallel()
	t.Run("Should validate the device catalog and boundary dimensions", func(t *testing.T) {
		t.Parallel()
		ids := map[string]bool{}
		for _, v := range ViewportPresets() {
			ids[v.PresetID] = true
			got, err := ValidateViewport(Viewport{Mode: "preset", PresetID: v.PresetID})
			requireOK(t, err)
			if got != v {
				t.Fatal(got)
			}
			v.Width, v.Height = v.Height, v.Width
			_, err = ValidateViewport(v)
			requireOK(t, err)
		}
		if len(ids) != 17 {
			t.Fatal(ids)
		}
		for _, n := range []int{99, 100, 4096, 4097} {
			_, err := ValidateViewport(Viewport{Mode: "freeform", Width: n, Height: n})
			if n < 100 || n > 4096 {
				requireCode(t, err, ErrorCodeInvalidRequest)
			} else {
				requireOK(t, err)
			}
		}
	})
	t.Run("Should negotiate density separately from CSS size and page zoom", func(t *testing.T) {
		t.Parallel()
		box := Viewport{Mode: viewportFill, Width: 1000, Height: 600}
		for _, tc := range []struct {
			viewers []float64
			zoom    float64
			width   int
			scale   float64
		}{
			{nil, 1, 1000, 1},
			{[]float64{1, 2}, 1, 1000, 2},
			{[]float64{1}, 1, 1000, 1},
			{[]float64{2.4}, 1, 1000, 3},
			{[]float64{2.6}, 1, 1000, 3},
			{[]float64{4}, 1, 1000, 3},
			{[]float64{1}, 1.25, 800, 1.25},
			{[]float64{2}, 1.25, 800, 2.5},
			{[]float64{1}, 2, 500, 2},
			{[]float64{2}, 2, 500, 4},
		} {
			v := zoomViewport(box, tc.zoom)
			if got := pageScale(v, tc.zoom, tc.viewers...); v.Width != tc.width || got != tc.scale {
				t.Errorf("viewers %v zoom %v: width %d scale %v", tc.viewers, tc.zoom, v.Width, got)
			}
		}
		if got := pageScale(Viewport{Mode: viewportFill, Width: 2048, Height: 2048}, 1, 3); got != 2 {
			t.Errorf("density exceeds the frame budget: %v", got)
		}
		d := displayRequest{CSSWidth: 500, CSSHeight: 500, DPR: 2}
		if w, h := d.frameSize(box, 0); w != 1000 || h != 600 {
			t.Errorf("letterboxed frame = %d x %d", w, h)
		}
		for _, dpr := range []float64{math.NaN(), math.Inf(1), -1, 0} {
			d.DPR = dpr
			if d.valid() {
				t.Errorf("accepted invalid density %v", dpr)
			}
		}
	})
	t.Run("Should follow viewer density only for size-only presets", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			id                      string
			standard, retina, dense float64
		}{
			{"nest-hub", 1, 2, 3},
			{"nest-hub-max", 1, 2, 3},
			{"iphone-12-pro", 3, 3, 3},
			{"ipad-mini", 2, 2, 2},
			{"surface-pro-7", 2, 2, 2},
		} {
			v, err := ValidateViewport(Viewport{Mode: viewportPreset, PresetID: tc.id})
			requireOK(t, err)
			got := [3]float64{pageScale(v, 1, 1), pageScale(v, 1, 1, 2), pageScale(v, 1, 2.5)}
			if want := [3]float64{tc.standard, tc.retina, tc.dense}; got != want {
				t.Errorf("%s page densities = %v, want %v", tc.id, got, want)
			}
		}
	})
	t.Run("Should clear phone emulation when leaving a device preset", func(t *testing.T) {
		t.Parallel()
		phone := Viewport{Mode: viewportPreset, PresetID: "iphone-12-pro", Width: 390, Height: 844}
		if got := traits(phone); !got.touch || !got.mobile || pageScale(phone, 1, 1) != 3 {
			t.Fatal(got)
		}
		for _, v := range []Viewport{{Mode: viewportFill}, {Mode: viewportFreeform}, {Mode: viewportPreset, PresetID: "nest-hub"}} {
			if got := traits(v); got.touch || got.mobile || got.density != 1 {
				t.Errorf("traits for %v: %v", v, got)
			}
		}
	})
	t.Run("Should claim a free viewport on the first wheel and retain CSS coordinates", func(t *testing.T) {
		t.Parallel()
		var events []map[string]any
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			event, ok := params.(map[string]any)
			if !ok || method != cdpDispatchMouseEvent {
				t.Fatalf("unexpected input %s %+v", method, params)
			}
			events = append(events, event)
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		s.tab.info.Scale = 2
		s.tab.hub.viewers[s.viewer] = struct{}{}
		ctx := t.Context()
		requireOK(t, s.Handle(ctx, []byte(`{"type":"mouse","action":"mouseMoved","x":5,"y":10}`)))
		requireOK(t, s.Handle(ctx, []byte(`{"type":"key","action":"keyUp","key":"Shift"}`)))
		if len(events) != 0 || s.tab.control.Observe().Owner != Unclaimed {
			t.Fatal("Passive input claimed the viewport.")
		}
		requireOK(t, s.Handle(ctx, []byte(`{"type":"wheel","x":5,"y":10,"deltaX":-3,"deltaY":12}`)))
		if len(events) != 1 || events[0][fieldType] != "mouseWheel" || events[0]["x"] != 5.0 ||
			events[0]["y"] != 10.0 || events[0]["deltaX"] != -3.0 || events[0]["deltaY"] != 12.0 {
			t.Fatalf("wheel events = %+v", events)
		}
		messages, err := s.window.Flush(time.Time{})
		requireOK(t, err)
		if len(messages) != 1 {
			t.Fatalf("control messages = %+v", messages)
		}
		var state ControlState
		requireOK(t, json.Unmarshal(messages[0].Data, &state))
		if state.Owner != s.viewer.actor.OwnerKey() {
			t.Fatalf("owner after scroll = %s", state.Owner)
		}
	})
	t.Run("Should sample the latest viewport cursor without delaying a press", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var queries []string
			var stopped error
			var pressed bool
			release := make(chan struct{}, 1)
			page := mockPage{
				call: func(ctx context.Context, _ string, _ uint64, method string, params, result any) error {
					args, ok := params.(map[string]any)
					if !ok {
						return invalidAction()
					}
					if method == cdpDispatchMouseEvent {
						pressed = pressed || args[fieldType] == cdpMousePressed
						return nil
					}
					expr, ok := args[fieldExpression].(string)
					if !ok || method != cdpEvaluate {
						return invalidAction()
					}
					queries = append(queries, expr)
					select {
					case <-ctx.Done():
						stopped = ctx.Err()
						return stopped
					case <-release:
						return json.Unmarshal([]byte(`{"result":{"value":"pointer"}}`), result)
					}
				},
			}
			s := testInputStream(t, AttachOperate, page)
			ctx := t.Context()
			requireOK(t, s.tab.control.Take(ctx, s.viewer.actor))
			s.startCursor(ctx)
			defer s.stopCursor()
			send := func(raw string) {
				t.Helper()
				requireOK(t, s.Handle(ctx, []byte(raw)))
				synctest.Wait()
			}
			send(`{"type":"mouse","action":"mouseMoved","x":1,"y":2}`)
			send(`{"type":"mouse","action":"mouseMoved","x":3,"y":4}`)
			send(`{"type":"mouse","action":"mouseMoved","x":5,"y":6}`)
			send(`{"type":"mouse","action":"mousePressed","x":5,"y":6,"button":"left"}`)
			if !pressed || len(queries) != 1 || stopped != nil {
				t.Fatalf("press = %v, queries = %d, error = %v", pressed, len(queries), stopped)
			}
			release <- struct{}{}
			time.Sleep(99 * time.Millisecond)
			synctest.Wait()
			messages, err := s.window.Flush(time.Time{})
			requireOK(t, err)
			if len(queries) != 1 || len(messages) != 1 {
				t.Fatalf("queries = %d, cursor messages = %+v", len(queries), messages)
			}
			var cursor struct{ Type, CSS string }
			requireOK(t, json.Unmarshal(messages[0].Data, &cursor))
			if cursor.Type != "cursor" || cursor.CSS != "pointer" {
				t.Fatalf("cursor message = %+v", cursor)
			}
			time.Sleep(time.Millisecond)
			synctest.Wait()
			if len(queries) != 2 || !strings.Contains(queries[1], "elementFromPoint(5.000000,6.000000)") {
				t.Fatalf("cursor queries = %v", queries)
			}
			send(`{"type":"mouse","action":"mouseMoved","x":7,"y":8}`)
			time.Sleep(100 * time.Millisecond)
			synctest.Wait()
			requireOK(t, s.Close(ctx))
			if len(queries) != 2 || !errors.Is(stopped, context.Canceled) {
				t.Fatalf("queries = %d, lookup error on close = %v", len(queries), stopped)
			}
		})
	})
	t.Run("Should serialize revisions for competing resizes", func(t *testing.T) {
		t.Parallel()
		var wg sync.WaitGroup
		var s ViewportState
		var applied uint64
		for i := range 4 {
			wg.Go(func() {
				_, err := s.Resize(
					t.Context(),
					Viewport{Mode: "freeform", Width: 100 + i, Height: 200},
					func(_ context.Context, _ Viewport, n uint64) error {
						applied++
						if applied != n {
							t.Errorf("revision %d, want %d", n, applied)
						}
						return nil
					},
				)
				if err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if _, rev := s.Current(); rev != 4 {
			t.Fatal(rev)
		}
	})
	t.Run("Should allow only HTTP auth dismissal for agents", func(t *testing.T) {
		t.Parallel()
		a := Actor{Kind: ActorAgent}
		d := Dialog{Type: "http_auth"}
		requireOK(t, HandleDialog(a, d, DialogAnswer{}))
		requireCode(t, HandleDialog(a, d, DialogAnswer{Password: "pw"}), ErrorCodeOperatorOnly)
		requireCode(
			t,
			HandleDialog(a, d, DialogAnswer{Accept: true}),
			ErrorCodeOperatorOnly,
		)
	})
}

func TestUploadAndPDFGuards(t *testing.T) {
	t.Parallel()
	t.Run("Should confine files to authorized roots and consume a chooser once", func(t *testing.T) {
		t.Parallel()
		root, extra, outside := t.TempDir(), t.TempDir(), t.TempDir()
		roots := []string{root, extra}
		for _, dir := range []string{root, extra, outside} {
			requireOK(t, os.WriteFile(filepath.Join(dir, "file"), []byte("body"), 0600))
		}
		var u UploadChooser
		u.Set(FileChooser{ChooserID: "id", Multiple: true})
		consume := func(_ context.Context, files []UploadFile) error {
			if len(files) != 2 {
				t.Fatal(files)
			}
			for _, f := range files {
				body, err := io.ReadAll(f.Content)
				requireOK(t, err)
				if string(body) != "body" {
					t.Fatal("invalid descriptor")
				}
			}
			return nil
		}
		requireCode(
			t,
			u.WithFiles(t.Context(), "id", roots, []string{filepath.Join(outside, "file")}, consume),
			ErrorCodeWorkspaceAccessDenied,
		)
		requireCode(t, u.WithFiles(t.Context(), "id", roots, make([]string, 21), consume), ErrorCodeResultTooLarge)
		requireOK(t, u.WithFiles(t.Context(), "id", roots, []string{"file", filepath.Join(extra, "file")}, consume))
		requireCode(t, u.WithFiles(t.Context(), "id", roots, []string{"file"}, consume), ErrorCodeNoFileChooser)
	})
	t.Run("Should reject escaping symlinks before consuming a file", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		outside := t.TempDir()
		requireOK(t, os.WriteFile(filepath.Join(outside, "file"), []byte("private"), 0600))
		if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		var u UploadChooser
		u.Set(FileChooser{ChooserID: "id"})
		requireCode(
			t,
			u.WithFiles(t.Context(), "id", []string{root}, []string{filepath.Join("escape", "file")}, nil),
			ErrorCodeWorkspaceAccessDenied,
		)
	})
	t.Run("Should enforce per file and aggregate ceilings with sparse files", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		name := filepath.Join(root, "large")
		requireOK(t, os.WriteFile(name, nil, 0600))
		var u UploadChooser
		u.Set(FileChooser{ChooserID: "id", Multiple: true})
		requireOK(t, os.Truncate(name, MaxUploadBytes+1))
		requireCode(t, u.WithFiles(t.Context(), "id", []string{root}, []string{name}, nil), ErrorCodeResultTooLarge)
		requireOK(t, os.Truncate(name, MaxUploadBytes))
		requireCode(
			t,
			u.WithFiles(t.Context(), "id", []string{root}, []string{name, name, name, name, name, name}, nil),
			ErrorCodeResultTooLarge,
		)
	})
	t.Run("Should discard incognito downloads and serve only verified tab documents", func(t *testing.T) {
		t.Parallel()
		var v VolatileDownload
		_, err := v.Write([]byte("download"))
		requireOK(t, err)
		requireOK(t, v.Close())
		if _, err = v.WriteTo(io.Discard); err == nil {
			t.Fatal("retained download")
		}
		var c PDFCache
		_, err = c.Store("tab", "application/pdf", "receipt.pdf", false, strings.NewReader("%PDF-1.7"))
		requireCode(t, err, ErrorCodePermissionDenied)
		id, err := c.Store("tab", "application/pdf", "receipt.pdf", true, strings.NewReader("%PDF-1.7"))
		requireOK(t, err)
		doc, err := c.Get("tab", id)
		requireOK(t, err)
		if doc.ContentSecurityPolicy != "sandbox" {
			t.Fatal(doc)
		}
		_, err = c.Get("other", id)
		requireCode(t, err, ErrorCodePermissionDenied)
		_, err = c.Get("tab", "https://example.org/x.pdf")
		requireCode(t, err, ErrorCodePermissionDenied)
		c.Invalidate()
		_, err = c.Get("tab", id)
		requireCode(t, err, ErrorCodePermissionDenied)
	})
}
