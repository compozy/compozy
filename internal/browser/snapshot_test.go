package browser

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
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
		for _, event := range []string{"Page.frameNavigated", "Page.frameDetached", "Page.frameAttached", "Target.detachedFromTarget", "takeover", "runtime"} {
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
			AXNode{Role: "link", Depth: 2, Name: strings.Repeat("界", 8000), NodeRef: NodeRef{BackendNodeID: 99}},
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
	t.Run("Should read flattened child sessions without taking control", func(t *testing.T) {
		t.Parallel()
		driver := mockPage{
			call: func(_ context.Context, session string, epoch uint64, method string, _ any, result any) error {
				if method != "Accessibility.getFullAXTree" || epoch != 0 {
					t.Fatal(method, epoch)
				}
				if session == "" {
					return json.Unmarshal([]byte(`{"nodes":[{"nodeId":"1","role":{"value":"main"}}]}`), result)
				}
				return json.Unmarshal(
					[]byte(
						`{"nodes":[{"nodeId":"1","role":{"value":"button"},"name":{"value":"Submit"},"backendDOMNodeId":42}]}`,
					),
					result,
				)
			},
		}
		source := &DriverSnapshotSource{
			Driver: driver,
			Frames: []FrameSession{{"", "top"}, {"o", "child"}},
			State:  func(context.Context) (SnapshotPage, error) { return SnapshotPage{TabID: "tab"}, nil },
		}
		c := NewSessionControl(fenceDriver{})
		a := Actor{Kind: ActorHuman, ID: "a"}
		out, err := c.Refs().Snapshot(t.Context(), a, source, SnapshotRequest{}, nil)
		requireOK(t, err)
		if !strings.Contains(out.Tree, `button "Submit" [ref=1:2]`) || c.Observe().Owner != Unclaimed {
			t.Fatal(out)
		}
		node, err := c.Refs().Resolve(a, "1:2")
		requireOK(t, err)
		if node != (NodeRef{"o", "child", 42}) {
			t.Fatal(node)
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
