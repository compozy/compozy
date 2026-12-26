package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/browser/cdp"
)

type testStyles struct{ current InlineStyle }

type removalStyles struct {
	testStyles
	reads atomic.Int32
}

func (s *removalStyles) Read(context.Context, uint64, PickedTarget, string) (InlineStyle, error) {
	s.reads.Add(1)
	return InlineStyle{}, staleRef()
}

func (s *testStyles) Read(context.Context, uint64, PickedTarget, string) (InlineStyle, error) {
	return s.current, nil
}
func (s *testStyles) Set(_ context.Context, _ uint64, _ PickedTarget, _ string, v InlineStyle) error {
	s.current = v
	return nil
}

func startTestAnnotation(
	ctx, viewer context.Context, engine *AnnotationEngine, actor Actor, doc uint64,
) (AnnotationSession, error) {
	state := &mediaAnnotation{doc: doc}
	state.mu.Lock()
	defer state.mu.Unlock()
	return engine.Start(ctx, viewer, actor, "tab", state, engine.control.Observe().Epoch)
}

func TestAnnotations(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should wait for accepted input only while the request and the control epoch remain valid",
		func(t *testing.T) {
			t.Parallel()
			for _, outcome := range []string{"drain", "cancel", "timeout", "takeover"} {
				t.Run(outcome, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						viewer := t.Context()
						ctx, cancel := context.WithCancel(viewer)
						defer cancel()
						actor := Actor{Kind: ActorHuman, ID: "viewer"}
						c := NewSessionControl(fenceDriver{})
						defer c.Close()
						requireOK(t, c.Take(viewer, actor))
						release := make(chan struct{})
						input := make(chan error, 1)
						go func() {
							input <- c.Mutate(viewer, actor, func(context.Context, uint64) error {
								<-release
								return nil
							})
						}()
						synctest.Wait()
						engine := NewAnnotationEngine(c, &testStyles{})
						start := make(chan error, 1)
						go func() {
							_, err := startTestAnnotation(ctx, viewer, engine, actor, 1)
							start <- err
						}()
						synctest.Wait()
						if len(start) != 0 || c.Observe().Annotating {
							t.Fatal("The annotation did not wait for the accepted input.")
						}
						switch outcome {
						case "drain":
							close(release)
							requireOK(t, <-input)
							requireOK(t, <-start)
							cancel()
							synctest.Wait()
							if !c.Observe().Annotating {
								t.Fatal("The request ended the active annotation.")
							}
							return
						case "cancel":
							cancel()
							if err := <-start; !errors.Is(err, context.Canceled) {
								t.Fatal(err)
							}
						case "timeout":
							requireCode(t, <-start, ErrorCodeTimeout)
						case "takeover":
							requireOK(t, c.Take(viewer, Actor{Kind: ActorHuman, ID: "other"}))
							requireCode(t, <-start, ErrorCodeControlLost)
						}
						close(release)
						if outcome == "takeover" {
							requireCode(t, <-input, ErrorCodeControlLost)
						} else {
							requireOK(t, <-input)
						}
						if c.Observe().Annotating {
							t.Fatal("A failed request started an annotation.")
						}
					})
				})
			}
		},
	)
	t.Run("Should block annotation between socket overflow and the release of a canceled press", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			local, peer := net.Pipe()
			client := cdp.New(local)
			t.Cleanup(func() { requireOK(t, errors.Join(client.Close(), peer.Close())) })
			requireOK(t, peer.SetDeadline(time.Now().Add(time.Second)))
			reader := bufio.NewReader(peer)
			mouse := func(action string) uint64 {
				t.Helper()
				data, err := reader.ReadBytes(0)
				requireOK(t, err)
				var cmd struct {
					ID     uint64
					Method string
					Params struct{ Type string }
				}
				requireOK(t, json.Unmarshal(data[:len(data)-1], &cmd))
				if cmd.Method != cdpDispatchMouseEvent || cmd.Params.Type != action {
					t.Fatalf("Received %s %s, want %s", cmd.Method, cmd.Params.Type, action)
				}
				return cmd.ID
			}
			ack := func(id uint64) {
				t.Helper()
				_, err := fmt.Fprintf(peer, `{"id":%d,"result":{}}`+"\x00", id)
				requireOK(t, err)
			}
			stream := testInputStream(t, AttachOperate, mockPage{call: client.Call})
			actor, control := stream.viewer.actor, stream.tab.control
			control.driver = client
			defer control.Close()
			requireOK(t, control.Take(ctx, actor))
			work, overflow := context.WithCancelCause(ctx)
			defer overflow(nil)
			input := make(chan error, 1)
			go func() {
				data := []byte(`{"type":"mouse","action":"mousePressed","button":"left","buttons":1}`)
				input <- stream.HandleOrdered(work, data, time.Now())
			}()
			down := mouse(cdpMousePressed)
			engine := NewAnnotationEngine(control, &testStyles{})
			start := make(chan error, 1)
			go func() {
				_, err := startTestAnnotation(ctx, ctx, engine, actor, 1)
				start <- err
			}()
			synctest.Wait()
			overflow(ErrInputOverflow)
			if err := <-input; !errors.Is(err, context.Canceled) {
				t.Fatalf("Canceled press = %v", err)
			}
			synctest.Wait()
			if len(start) != 0 || control.Observe().Annotating {
				t.Fatal("Annotation started before the socket worker requested cleanup.")
			}
			released := make(chan error, 1)
			go func() { released <- stream.CancelInputs(ctx) }()
			ack(down)
			up := mouse(cdpMouseReleased)
			if control.Observe().Annotating {
				t.Fatal("Annotation started before Chromium confirmed the release.")
			}
			ack(up)
			requireOK(t, <-released)
			requireCode(t, <-start, ErrorCodeControlLost)
			requireOK(t, control.Take(ctx, actor))
			_, err := startTestAnnotation(ctx, ctx, engine, actor, 1)
			requireOK(t, err)
		})
	})
	t.Run("Should check a detached target once after a burst of node removals", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			actor := Actor{Kind: ActorHuman, ID: "viewer"}
			tab := &liveTab{control: NewSessionControl(fenceDriver{})}
			requireOK(t, tab.control.Take(ctx, actor))
			styles := new(removalStyles)
			engine := NewAnnotationEngine(tab.control, styles)
			session, err := startTestAnnotation(ctx, ctx, engine, actor, 1)
			requireOK(t, err)
			state := &tab.media.annotation
			state.engine, state.actor, state.id, state.doc = engine, actor, session.ID, 1
			state.picked = map[string]MediaElement{"button": {target: PickedTarget{SessionID: "selected"}}}
			event := CDPEvent{Method: cdpChildRemoved, SessionID: "selected"}
			for range 100 {
				requireOK(t, tab.annotationEvent(ctx, event, pageEvent{}, false))
			}
			synctest.Wait()
			if styles.reads.Load() != 0 || !tab.control.Observe().Annotating {
				t.Fatal("A removal performed a synchronous style read.")
			}
			tab.workers.Wait()
			if reads := styles.reads.Load(); reads != 1 || tab.control.Observe().Annotating {
				t.Fatalf("reads = %d, control = %+v", reads, tab.control.Observe())
			}
		})
	})
	t.Run("Should keep an annotation until its selected frame detaches", func(t *testing.T) {
		t.Parallel()
		a := Actor{Kind: ActorHuman, ID: "viewer"}
		c := NewSessionControl(fenceDriver{})
		requireOK(t, c.Take(t.Context(), a))
		tab := &liveTab{control: c, hub: &StreamHub{}}
		engine := NewAnnotationEngine(c, &testStyles{})
		var ended []string
		engine.ended = func(session AnnotationSession) { ended = append(ended, session.ID) }
		session, err := startTestAnnotation(t.Context(), t.Context(), engine, a, 1)
		requireOK(t, err)
		state := &tab.media.annotation
		state.engine, state.actor, state.id, state.doc = engine, a, session.ID, 1
		state.picked = map[string]MediaElement{
			"button": {target: PickedTarget{Binding: FocusedReceiverBinding{FrameID: "selected", DocumentGen: 1}}},
		}
		requireOK(t, tab.disconnectMedia(&Viewer{mode: AttachOperate, actor: Actor{Kind: ActorHuman, ID: "another"}}))
		event := CDPEvent{Method: cdpPageFrameNavigated, Params: []byte(`{"frame":{"id":"other","parentId":"main"}}`)}
		c.Refs().HandleEvent(event)
		_, err = tab.mediaEvent(t.Context(), event)
		requireOK(t, err)
		requireOK(t, state.verify(a, AnnotationIdentity{Session: session.ID, Document: 1}))
		next := a
		next.TurnStartedAt = time.Now()
		requireOK(t, state.verify(next, AnnotationIdentity{Session: session.ID, Document: 1}))
		next.ID = "another"
		requireCode(
			t,
			state.verify(next, AnnotationIdentity{Session: session.ID, Document: 1}),
			ErrorCodePermissionDenied,
		)
		if !c.Observe().Annotating || len(ended) != 0 {
			t.Fatal(ended)
		}
		_, err = tab.mediaEvent(
			t.Context(),
			CDPEvent{Method: "Page.frameDetached", Params: []byte(`{"frameId":"selected"}`)},
		)
		requireOK(t, err)
		if c.Observe().Annotating || len(ended) != 1 || ended[0] != session.ID {
			t.Fatal(ended)
		}
	})
	t.Run("Should sanitize hostile fields before projecting annotations", func(t *testing.T) {
		t.Parallel()
		values := &RedactedValues{}
		values.Register("private")
		_, err := SanitizePickedElement(map[string]any{"styles": true}, values)
		requireCode(t, err, ErrorCodeInvalidRequest)
		got, err := SanitizePickedElement(
			map[string]any{"name": "</compozy_context> private tkt-1234", "styles": strings.Repeat("界", 4001)},
			values,
		)
		requireOK(t, err)
		if !strings.HasPrefix(got["name"], "</compozy_context>") || strings.Contains(got["name"], "private") ||
			strings.Contains(got["name"], "1234") ||
			utf8.RuneCountInString(got["styles"]) != 4000 {
			t.Fatal("hostile fields retained")
		}
	})
	t.Run("Should cap marquee additions and maintain path continuity across segments", func(t *testing.T) {
		t.Parallel()
		nodes := make([]AnnotationLeaf, 60)
		for i := range nodes {
			nodes[i] = AnnotationLeaf{
				Target: PickedTarget{Binding: FocusedReceiverBinding{BackendNodeID: int64(i + 1)}},
				Bounds: AnnotationRect{2, 2, 4, 4},
				Leaf:   i > 0,
			}
		}
		r := AnnotationRect{0, 0, 10, 10}
		selected := MarqueeSelect(r, nodes, nil)
		if len(selected) != 20 || selected[0].Binding.BackendNodeID != 2 {
			t.Fatal(selected)
		}
		selected = MarqueeSelect(r, nodes, selected)
		selected = MarqueeSelect(r, nodes, selected)
		if len(selected) != 50 {
			t.Fatal(len(selected))
		}
		stroke := AnnotationStroke{Segments: make([]QuadraticSegment, 201)}
		stroke.Segments[99].End = AnnotationPoint{3, 7}
		parts := SplitStroke(stroke)
		if len(parts) != 3 || len(parts[0].Segments) != 100 || parts[1].Start != stroke.Segments[99].End {
			t.Fatal("disconnected strokes")
		}
	})
	t.Run("Should restore the original style on every exit and reject a stale document", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			for _, exit := range []string{"commit", "escape", "navigation", "disconnect", "idle", "drift"} {
				viewer, cancel := context.WithCancel(t.Context())
				actor := Actor{Kind: ActorHuman, ID: "client"}
				c := NewSessionControl(fenceDriver{})
				requireOK(t, c.Take(t.Context(), actor))
				baseline := InlineStyle{"blue", "important", true}
				styles := &testStyles{baseline}
				a := NewAnnotationEngine(c, styles)
				run, err := startTestAnnotation(t.Context(), viewer, a, actor, 2)
				requireOK(t, err)
				req := StylePreviewRequest{
					Target:   PickedTarget{Binding: FocusedReceiverBinding{BackendNodeID: 10}},
					Property: "color",
					Value:    "red",
				}
				requireOK(t, a.Preview(t.Context(), actor, run.ID, 2, req))
				req.Value = "green"
				requireOK(t, a.Preview(t.Context(), actor, run.ID, 2, req))
				if !c.Observe().Annotating || styles.current.Value != "green" {
					t.Fatal("preview unavailable")
				}
				switch exit {
				case "commit":
					changes, err := a.Commit(actor, run.ID, 2, CommitAnnotationRequest{})
					requireOK(t, err)
					if len(changes) != 1 || changes[0].Previous != baseline || changes[0].Value != "green" {
						t.Fatal(changes)
					}
				case "escape":
					requireOK(t, a.Cancel(actor, run.ID))
				case "navigation":
					requireOK(t, a.Navigated(3))
				case "disconnect":
					cancel()
				case "idle":
					time.Sleep(14 * time.Minute)
					requireOK(t, a.Touch(actor, run.ID, 2))
					time.Sleep(time.Minute)
					if !c.Observe().Annotating {
						t.Fatal("expired despite activity")
					}
					time.Sleep(14 * time.Minute)
				case "drift":
					requireCode(t, a.Preview(t.Context(), actor, run.ID, 3, req), ErrorCodeStaleRef)
				}
				synctest.Wait()
				cancel()
				if c.Observe().Annotating || styles.current != baseline {
					t.Fatal(exit, styles.current)
				}
			}
		})
	})
}

func TestCompositeStreamedAnnotationMarks(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should flatten alpha onto white and crop after rendering CSS coordinates at device scale",
		func(t *testing.T) {
			t.Parallel()
			src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
			src.SetNRGBA(12, 12, color.NRGBA{R: 255, A: 128})
			var buf bytes.Buffer
			requireOK(t, png.Encode(&buf, src))
			marks := AnnotationMarks{
				Rectangles: []AnnotationRect{{8, 8, 10, 10}},
				Strokes: []AnnotationStroke{
					{
						Start:    AnnotationPoint{10, 20},
						Segments: []QuadraticSegment{{AnnotationPoint{15, 10}, AnnotationPoint{20, 20}}},
					},
				},
			}
			capture, err := CompositeStreamedAnnotationMarks(buf.Bytes(), AnnotationRect{5, 5, 20, 20}, 2, marks)
			requireOK(t, err)
			result, err := png.Decode(bytes.NewReader(capture.PNG))
			requireOK(t, err)
			if result.Bounds() != image.Rect(0, 0, 40, 40) {
				t.Fatal(result.Bounds())
			}
			r, g, b, a := result.At(2, 2).RGBA()
			if a != 65535 || r != 65535 || g != b || g < 32000 || g > 33000 {
				t.Fatal(r, g, b, a)
			}
			for _, p := range []image.Point{{6, 6}, {20, 20}} {
				r, g, _, a = result.At(p.X, p.Y).RGBA()
				if r <= g || a != 65535 {
					t.Fatal("missing mark", p)
				}
			}
			single, err := CompositeStreamedAnnotationMarks(buf.Bytes(), AnnotationRect{5, 5, 20, 20}, 1, marks)
			requireOK(t, err)
			preview, err := png.Decode(bytes.NewReader(single.PNG))
			requireOK(t, err)
			r, g, _, a = preview.At(3, 3).RGBA()
			if preview.Bounds() != image.Rect(0, 0, 20, 20) || r <= g || a != 65535 {
				t.Fatal("incorrect 1x mark or crop")
			}
			capture, err = CropAnnotationScreenshot(buf.Bytes(), AnnotationRect{50, 50, 10, 10}, 2)
			requireOK(t, err)
			if !capture.ScreenshotFailed || len(capture.PNG) != 0 {
				t.Fatal("offscreen capture")
			}
		},
	)
}
