package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

func newAgentFillStream(t *testing.T) (*Stream, Actor) {
	t.Helper()
	s := testInputStream(t, AttachOperate, mockPage{
		call: func(context.Context, string, uint64, string, any, any) error { return nil },
	})
	tab := s.tab
	tab.hub.viewers[s.viewer] = struct{}{}
	requireOK(t, tab.resizeMedia(t.Context(), 1, Viewport{Mode: viewportFill, Width: 1280, Height: 800}))
	agent := Actor{
		Kind: ActorAgent, ID: "agent", RunID: "run", RunGeneration: 1,
		ProfileID: s.viewer.actor.ProfileID, WorkspaceID: s.viewer.actor.WorkspaceID,
	}
	tab.control.setOnTransfer(tab.controlTransferred)
	t.Cleanup(tab.control.Close)
	requireOK(t, tab.control.Take(t.Context(), agent))
	requireOK(t, s.setDisplay(t.Context(), displayRequest{CSSWidth: 900, CSSHeight: 600, DPR: 2}))
	return s, agent
}

type viewportMessage struct {
	Type          string
	Viewport      Viewport
	Width, Height int
	Revision      uint64
	Zoom, Scale   float64
}

func requireViewportEvent(t *testing.T, s *Stream, want viewportMessage) {
	t.Helper()
	messages, err := s.window.Flush(time.Time{})
	requireOK(t, err)
	if len(messages) != 1 {
		t.Fatalf("Expected one viewport event for %+v, got %d", want.Viewport, len(messages))
	}
	var got viewportMessage
	requireOK(t, json.Unmarshal(messages[0].Data, &got))
	if got != want {
		t.Fatalf("Viewport event = %+v, want %+v", got, want)
	}
}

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
		_, err := ValidateViewport(Viewport{Mode: viewportPreset, PresetID: "unknown"})
		requireCode(t, err, ErrorCodeInvalidRequest)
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
		if w, h := d.frameSize(box, 0, 1); w != 1000 || h != 600 {
			t.Errorf("letterboxed frame = %d x %d", w, h)
		}
		for _, dpr := range []float64{math.NaN(), math.Inf(1), -1, 0} {
			d.DPR = dpr
			if d.valid() {
				t.Errorf("accepted invalid density %v", dpr)
			}
		}
	})
	t.Run("Should resume Fill after idle release but not after a failed transfer", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s, agent := newAgentFillStream(t)
			tab := s.tab
			control := tab.control
			var transfers atomic.Int32
			control.setOnTransfer(func(ctx context.Context, epoch uint64) {
				transfers.Add(1)
				tab.controlTransferred(ctx, epoch)
			})
			time.Sleep(AgentIdleTimeout)
			synctest.Wait()
			info := tab.snapshot()
			if count := transfers.Load(); count != 1 || info.Control.Owner != Unclaimed || info.Scale != 2 ||
				info.Viewport != (Viewport{Mode: viewportFill, Width: 900, Height: 600}) {
				t.Fatalf("Idle release sent %d notifications with viewport %+v", count, info.Viewport)
			}
			control.mu.Lock()
			control.driver = fenceDriver{fence: func(context.Context, uint64) error { return context.DeadlineExceeded }}
			control.mu.Unlock()
			requireOK(t, control.Take(ctx, agent))
			requireOK(t, s.setDisplay(ctx, displayRequest{CSSWidth: 800, CSSHeight: 500, DPR: 2}))
			requireCode(t, control.Release(ctx, agent), ErrorCodeControlLost)
			if transfers.Load() != 1 || tab.snapshot().Viewport != info.Viewport {
				t.Fatal("A failed fence applied the pending Fill box.")
			}
		})
	})
	t.Run("Should preserve the CSS viewport when a new agent claims the tab during a screenshot", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s, agent := newAgentFillStream(t)
			tab := s.tab
			box := tab.snapshot().Viewport
			tab.media.viewport.metricsMu.Lock()
			released := make(chan error, 1)
			go func() { released <- tab.control.TurnSettled(ctx, agent) }()
			synctest.Wait()
			free := tab.control.Observe()
			if free.Owner != Unclaimed || free.Draining {
				t.Fatal("The previous turn still controls the tab.")
			}
			next := agent
			next.ID = "second"
			requireOK(t, tab.control.Take(ctx, next))
			tab.media.viewport.metricsMu.Unlock()
			requireOK(t, <-released)
			info := tab.snapshot()
			if info.Control.Epoch != free.Epoch || info.Control.Owner != next.OwnerKey() || info.Viewport != box {
				t.Fatalf("A pending resize changed the new turn: %+v", info)
			}
			requireOK(t, tab.control.SessionStopped(ctx, next.ID))
			if got := tab.snapshot().Viewport; got.Width != 900 || got.Height != 600 {
				t.Fatalf("Fill did not resume after the second turn: %+v", got)
			}
		})
	})
	t.Run("Should admit a mutation only after Fill publishes the new viewport", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s, agent := newAgentFillStream(t)
			tab := s.tab
			publish := make(chan struct{})
			tab.driver = mockPage{call: func(work context.Context, _ string, _ uint64, _ string, _, _ any) error {
				select {
				case <-publish:
					return nil
				case <-work.Done():
					return work.Err()
				}
			}}
			release, cancel := context.WithCancel(ctx)
			defer cancel()
			released := make(chan error, 1)
			go func() { released <- tab.control.Release(release, agent) }()
			synctest.Wait()
			cancel()
			mutated := make(chan error, 1)
			go func() {
				mutated <- tab.control.Mutate(ctx, agent, func(context.Context, uint64) error {
					if got := tab.snapshot().Viewport; got.Width != 900 || got.Height != 600 {
						t.Errorf("The mutation saw the previous viewport: %+v", got)
					}
					return nil
				})
			}()
			synctest.Wait()
			if tab.control.Observe().Owner != Unclaimed {
				t.Error("Control changed before Chromium acknowledged Fill.")
			}
			close(publish)
			requireOK(t, <-released)
			requireOK(t, <-mutated)
		})
	})
	t.Run("Should publish Fill before a release can fence the CDP session", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			local, peer := net.Pipe()
			client := cdp.New(local)
			defer func() {
				requireOK(t, client.Close())
				requireOK(t, peer.Close())
			}()
			s := testInputStream(t, AttachOperate, mockPage{call: client.Call})
			tab := s.tab
			tab.control.driver = client
			tab.hub.viewers[s.viewer] = struct{}{}
			tab.info.Viewport.Mode = viewportFill
			requireOK(t, tab.control.Take(ctx, s.viewer.actor))
			generation := client.DriverGeneration()
			applied := make(chan error, 1)
			go func() {
				applied <- s.setDisplay(ctx, displayRequest{CSSWidth: 900, CSSHeight: 600, DPR: 2})
			}()
			data, err := bufio.NewReader(peer).ReadBytes(0)
			requireOK(t, err)
			var command struct {
				ID     uint64
				Method string
			}
			requireOK(t, json.Unmarshal(data[:len(data)-1], &command))
			if command.Method != "Emulation.setDeviceMetricsOverride" {
				t.Fatalf("Unexpected command: %s", command.Method)
			}
			released := make(chan error, 1)
			go func() { released <- tab.control.Release(ctx, s.viewer.actor) }()
			time.Sleep(2 * DrainTimeout)
			synctest.Wait()
			if state := tab.control.Observe(); state.Draining || state.Owner != s.viewer.actor.OwnerKey() {
				t.Errorf("Release fenced a pending resize: %+v", state)
			}
			_, err = fmt.Fprintf(peer, `{"id":%d,"result":{}}`+"\x00", command.ID)
			requireOK(t, err)
			requireOK(t, <-applied)
			requireOK(t, <-released)
			view := tab.snapshot()
			if view.Control.Draining || view.Control.Owner != Unclaimed || generation != client.DriverGeneration() ||
				view.Viewport.Width != 900 || view.Viewport.Height != 600 || view.Scale != 2 {
				t.Fatalf("Release lost the resize or invalidated the driver: %+v", view)
			}
		})
	})
	t.Run("Should publish a late Fill reply before the next claim without retiring the tab", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			s, agent := newAgentFillStream(t)
			tab := s.tab
			sent := make(chan struct{})
			ack := make(chan struct{})
			tab.driver = mockPage{call: func(work context.Context, _ string, _ uint64, method string, _, _ any) error {
				if method != "Emulation.setDeviceMetricsOverride" {
					t.Errorf("Unexpected Fill command: %s", method)
				}
				close(sent)
				select {
				case <-ack:
					return nil
				case <-work.Done():
					return work.Err()
				}
			}}
			start := time.Now()
			_, revision := tab.media.viewport.Current()
			tab.media.viewport.metricsMu.Lock()
			released := make(chan error, 1)
			go func() { released <- tab.control.TurnSettled(ctx, agent) }()
			time.Sleep(time.Second)
			tab.media.viewport.metricsMu.Unlock()
			<-sent
			next := agent
			next.ID = "next"
			claim := make(chan error, 1)
			go func() {
				err := tab.control.Take(ctx, next)
				if got := tab.snapshot().Viewport; got.Width != 900 || got.Height != 600 {
					t.Errorf("The claim saw the wrong Fill dimensions: %+v", got)
				}
				claim <- err
			}()
			requireOK(t, <-released)
			if time.Since(start) != displayTimeout {
				t.Error("The release ignored the display deadline.")
			}
			time.Sleep(time.Second)
			synctest.Wait()
			select {
			case err := <-claim:
				t.Fatalf("The claim completed before the Fill reply: %v", err)
			default:
			}
			info := tab.snapshot()
			if info.Control.Draining || info.Control.Owner != Unclaimed || info.Viewport.Width != 1280 {
				t.Errorf("The timeout changed the live tab before the reply: %+v", info)
			}
			close(ack)
			requireOK(t, <-claim)
			if _, after := tab.media.viewport.Current(); after != revision+1 ||
				tab.control.Observe().Owner != next.OwnerKey() {
				t.Fatal("Fill did not publish once before the next owner took control.")
			}
		})
	})
	t.Run("Should resume Fill for a remaining operator when the last operator leaves", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, agent := newAgentFillStream(t)
		hub := s.tab.hub
		other := &Viewer{hub: hub, actor: s.viewer.actor, mode: AttachOperate, window: &viewerBuffer{}}
		other.actor.ID = "other"
		hub.mu.Lock()
		hub.viewers[other] = struct{}{}
		hub.mu.Unlock()
		last := &Stream{tab: s.tab, viewer: other}
		requireOK(t, last.setDisplay(ctx, displayRequest{CSSWidth: 700, CSSHeight: 400, DPR: 2}))
		requireOK(t, other.Disconnect(ctx))
		requireOK(t, last.setDisplay(ctx, displayRequest{}))
		requireOK(t, s.tab.control.Release(ctx, agent))
		if got := s.tab.snapshot().Viewport; got.Width != 900 || got.Height != 600 {
			t.Fatalf("Fill did not use the live operator: %+v", got)
		}
	})
	t.Run("Should refit the live panel when the last operator to resize disconnects", func(t *testing.T) {
		t.Parallel()
		for _, owner := range []bool{true, false} {
			ctx := t.Context()
			s, agent := newAgentFillStream(t)
			tab := s.tab
			requireOK(t, tab.control.Release(ctx, agent))
			other := &Viewer{hub: tab.hub, actor: s.viewer.actor, mode: AttachOperate, window: &viewerBuffer{}}
			other.actor.ID = "departing"
			tab.hub.mu.Lock()
			tab.hub.viewers[other] = struct{}{}
			tab.hub.mu.Unlock()
			last := &Stream{tab: tab, viewer: other}
			if owner {
				requireOK(t, tab.control.Take(ctx, other.actor))
			}
			requireOK(t, last.setDisplay(ctx, displayRequest{CSSWidth: 700, CSSHeight: 400, DPR: 3}))
			before, revision := tab.media.viewport.Current()
			if before.Width != 700 || before.Height != 400 {
				t.Fatalf("The departing operator did not set the viewport: %+v", before)
			}
			requireOK(t, last.Close(ctx))
			info := tab.snapshot()
			_, after := tab.media.viewport.Current()
			if info.Control.Owner != Unclaimed || info.Scale != 2 || after != revision+1 ||
				info.Viewport != (Viewport{Mode: viewportFill, Width: 900, Height: 600}) {
				t.Fatalf("Fill did not restore the remaining panel once (owner=%t): %+v", owner, info)
			}
		}
	})
	t.Run("Should bound lifecycle releases while waiting for viewport and screenshot locks", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, agent := newAgentFillStream(t)
			tab := s.tab
			state := &tab.media.viewport
			state.mu.Lock()
			start := time.Now()
			requireOK(t, tab.control.TurnSettled(t.Context(), agent))
			state.mu.Unlock()
			if time.Since(start) != 5*time.Second {
				t.Fatal("The viewport wait exceeded the Fill deadline.")
			}
			requireOK(t, tab.control.Take(t.Context(), agent))
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			state.metricsMu.Lock()
			start = time.Now()
			requireOK(t, tab.control.SessionStopped(ctx, agent.ID))
			state.metricsMu.Unlock()
			if time.Since(start) != time.Second || tab.snapshot().Viewport.Width != 1280 {
				t.Fatal("The screenshot wait ignored cancellation.")
			}
		})
	})
	t.Run("Should zoom a streamed page without resizing the configured preview", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			box           Viewport
			zoom, scale   float64
			width, height int
		}{
			{Viewport{Mode: viewportFreeform, Width: 1000, Height: 600}, 1.25, 2.5, 800, 480},
			{Viewport{Mode: viewportFreeform, Width: 200, Height: 100}, 2, 4, 100, 50},
			{Viewport{Mode: viewportPreset, PresetID: "nest-hub", Width: 1024, Height: 600}, 2, 4, 512, 300},
			{Viewport{Mode: viewportPreset, PresetID: "iphone-12-pro", Width: 390, Height: 844}, 2, 6, 195, 422},
		} {
			var metrics map[string]any
			page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, args, _ any) error {
				if method == "Emulation.setDeviceMetricsOverride" {
					var ok bool
					metrics, ok = args.(map[string]any)
					if !ok {
						t.Fatal(args)
					}
				}
				return nil
			}}
			s := testInputStream(t, AttachOperate, page)
			s.tab.hub.viewers[s.viewer] = struct{}{}
			s.viewer.display = displayRequest{CSSWidth: 1000, CSSHeight: 600, DPR: 2}
			s.tab.info.Zoom = 1
			ctx := t.Context()
			requireOK(t, s.tab.resizeMedia(ctx, 1, tc.box))
			_, before := s.tab.media.viewport.Current()
			requireOK(t, s.tab.setAppearance(ctx, 1, "", &tc.zoom))
			if metrics[fieldWidth] != tc.width || metrics[fieldHeight] != tc.height ||
				metrics["deviceScaleFactor"] != tc.scale {
				t.Fatalf("metrics for %+v at zoom %v = %+v", tc.box, tc.zoom, metrics)
			}
			info := s.tab.snapshot()
			if info.Viewport != tc.box || info.Zoom != tc.zoom || info.Scale != tc.scale {
				t.Fatalf("saved preview = %+v, zoom %v, scale %v", info.Viewport, info.Zoom, info.Scale)
			}
			want := viewportMessage{
				Type: fieldViewport, Viewport: tc.box, Width: tc.width, Height: tc.height,
				Revision: before + 1, Zoom: tc.zoom, Scale: tc.scale,
			}
			requireViewportEvent(t, s, want)
			requireOK(t, s.sendViewport())
			requireViewportEvent(t, s, want)
			reset := 1.0
			requireOK(t, s.tab.setAppearance(ctx, 1, "", &reset))
			if metrics[fieldWidth] != tc.box.Width || metrics[fieldHeight] != tc.box.Height {
				t.Fatalf("metrics after zoom reset = %+v", metrics)
			}
		}
	})
	t.Run("Should publish the native Fill size with its page zoom and scale", func(t *testing.T) {
		t.Parallel()
		s := testInputStream(t, AttachOperate, mockPage{})
		s.tab.hub.viewers[s.viewer] = struct{}{}
		s.tab.info.Runtime = RuntimeDesktop
		s.tab.info.Zoom, s.tab.info.Scale = 2, 1
		s.tab.info.Viewport.Mode = viewportFill
		s.tab.media.viewport.current = s.tab.info.Viewport
		box := Viewport{Mode: viewportFill, Width: 900, Height: 600}
		requireOK(t, s.tab.nativeViewerSize(t.Context(), box.Width, box.Height))
		requireViewportEvent(t, s, viewportMessage{
			Type: fieldViewport, Viewport: box, Width: box.Width, Height: box.Height,
			Revision: 1, Zoom: 2, Scale: 1,
		})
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
