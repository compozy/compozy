package browser

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
)

type servicePage struct {
	PageDriver
	methods []string
	fail    string
	closed  bool
}

func (p *servicePage) DriverGeneration() uint64 { return 1 }
func (p *servicePage) Call(_ context.Context, _ string, _ uint64, method string, _, _ any) error {
	p.methods = append(p.methods, method)
	if method == p.fail {
		return errors.New("CDP unavailable")
	}
	return nil
}
func (p *servicePage) SubscribeEvents(context.Context) (<-chan CDPEvent, error) { return nil, nil }
func (p *servicePage) Close(context.Context) error                              { p.closed = true; return nil }
func (p *servicePage) FenceTakeover(context.Context, uint64) error              { return nil }

func TestBrowserService(t *testing.T) {
	t.Parallel()
	actor := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "profile", WorkspaceID: "ws", IsOperator: true}
	t.Run("Should install guards before navigation and close partial pages on failure", func(t *testing.T) {
		t.Parallel()
		page := &servicePage{fail: "Network.enable"}
		m := NewService(ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }})
		defer func() { requireOK(t, m.Shutdown(t.Context())) }()
		_, err := m.Open(t.Context(), actor, OpenRequest{URL: "https://example.com", Ephemeral: true})
		if err == nil || !page.closed || len(page.methods) == 0 || page.methods[0] != "Fetch.enable" {
			t.Fatalf("open failure = %v, calls %v", err, page.methods)
		}
		list, err := m.List(t.Context(), actor, ListRequest{})
		requireOK(t, err)
		if len(list.Tabs) != 0 {
			t.Fatal("a failed tab is visible")
		}
	})
	t.Run("Should isolate private tabs and consume app tickets once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &servicePage{}
		m := NewService(ServiceConfig{MaxTabs: 1, OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }})
		defer func() { requireOK(t, m.Shutdown(ctx)) }()
		tab, err := m.Open(ctx, actor, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		_, err = m.Open(ctx, actor, OpenRequest{Ephemeral: true})
		requireCode(t, err, ErrorCodeTabLimitReached)
		other := actor
		other.ProfileID = "other"
		_, err = m.Get(ctx, other, tab.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
		_, err = m.SaveScreenshot(ctx, actor, tab.TabID)
		requireCode(t, err, ErrorCodeIncognitoPersistenceDenied)
		app := actor
		app.Kind, app.ID, app.AppAllowed, app.IsOperator = ActorApp, "app", true, false
		binding := AttachBinding{app.ProfileID, app.WorkspaceID, tab.TabID, AttachOperate}
		_, err = m.MintAttachTicket(ctx, app, binding)
		requireCode(t, err, ErrorCodePermissionDenied)
		binding.Mode = AttachRead
		now := time.Now()
		m.tickets.now = func() time.Time { return now }
		first, err := m.MintAttachTicket(ctx, app, binding)
		requireOK(t, err)
		now = now.Add(30 * time.Second)
		_, err = m.Attach(ctx, app, tab.TabID, first.Token, wire.NewFrameWindow(nil))
		requireCode(t, err, ErrorCodePermissionDenied)
		ticket, err := m.MintAttachTicket(ctx, app, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, app, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		_, err = m.Attach(ctx, app, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireCode(t, err, ErrorCodePermissionDenied)
		requireCode(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)), ErrorCodePermissionDenied)
		requireOK(t, stream.Close(ctx))
		h, err := m.PrepareWorkspaceRemoval(ctx, actor.WorkspaceID)
		requireOK(t, err)
		requireOK(t, m.RollbackWorkspaceRemoval(ctx, h))
		_, err = m.Get(ctx, actor, tab.TabID)
		requireOK(t, err)
		h, err = m.PrepareWorkspaceRemoval(ctx, actor.WorkspaceID)
		requireOK(t, err)
		requireOK(t, m.CommitWorkspaceRemoval(ctx, h))
		if !page.closed {
			t.Fatal("the tab survived workspace removal")
		}
	})
}
