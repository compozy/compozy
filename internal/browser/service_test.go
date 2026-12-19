package browser

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/monitor"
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
	t.Run("Should discard only requests from the detached frame", func(t *testing.T) {
		t.Parallel()
		tab := &liveTab{requests: map[string]LogEntry{"a/1": {}, "a/2": {}, "ab/1": {}, "/1": {}}}
		requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpTargetDetachedFromTarget}, pageEvent{SessionID: "a"}))
		_, root := tab.requests["/1"]
		_, sibling := tab.requests["ab/1"]
		if len(tab.requests) != 2 || !root || !sibling {
			t.Fatalf("remaining requests = %v", tab.requests)
		}
	})
	t.Run("Should install guards before navigation and close partial pages on failure", func(t *testing.T) {
		t.Parallel()
		page := &servicePage{fail: "Network.enable"}
		m := NewService(
			ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }},
		)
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
		m := NewService(
			ServiceConfig{
				MaxTabs:  1,
				OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil },
			},
		)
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
	t.Run("Should pin the exact workspace tab and release its monitor once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &servicePage{}
		m := NewService(
			ServiceConfig{
				IdleTimeout: time.Second,
				OpenPage:    func(context.Context, headless.Profile) (PageDriver, error) { return page, nil },
			},
		)
		defer func() { requireOK(t, m.Shutdown(ctx)) }()
		tab, err := m.Open(ctx, actor, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		spec := monitor.Spec{
			SessionID:    "session",
			BrowserTabID: tab.TabID,
			ProfileID:    actor.ProfileID,
			WorkspaceID:  "other",
			Until:        monitor.UntilHTTPError,
		}
		_, _, err = m.SubscribeBrowser(ctx, spec)
		requireCode(t, err, ErrorCodeTabNotFound)
		spec.WorkspaceID = actor.WorkspaceID
		events, release, err := m.SubscribeBrowser(ctx, spec)
		requireOK(t, err)
		defer release()
		requireOK(t, m.Sweep(ctx, time.Now().Add(time.Hour)))
		if page.closed {
			t.Fatal("The monitor lost its idle pin")
		}
		live, err := m.lookup(ctx, actor, tab.TabID)
		requireOK(t, err)
		requireOK(
			t,
			live.handle(
				ctx,
				m.cfg,
				CDPEvent{
					Method: "Network.responseReceived",
					Params: []byte(`{"requestId":"r","response":{"status":503,"url":"https://example.org/private"}}`),
				},
			),
		)
		select {
		case e := <-events:
			if e.Status != 503 || e.Value != "" || e.Condition != monitor.UntilHTTPError {
				t.Fatalf("Unexpected event: %+v", e)
			}
		default:
			t.Fatal("Missing HTTP error event")
		}
		release()
		release()
		requireOK(t, m.Sweep(ctx, time.Now().Add(time.Hour)))
		if !page.closed {
			t.Fatal("The idle tab retained the monitor pin")
		}
	})
	t.Run("Should run navigation hooks only after the URL guard accepts the request", func(t *testing.T) {
		t.Parallel()
		var calls []NavigationRequest
		cfg := ServiceConfig{
			PreNavigate: func(_ context.Context, req NavigationRequest, _ bool) error {
				calls = append(calls, req)
				return navigationBlocked()
			},
		}
		page := &servicePage{}
		tab := &liveTab{owner: actor, id: "brw_test", driver: page, control: NewSessionControl(page)}
		tab.info.URL = "https://source.example/path"
		controller := actor
		controller.ID = "other"
		requireOK(t, tab.control.Take(t.Context(), controller))
		for _, raw := range []string{
			`{"requestId":"1","resourceType":"Document","request":{"url":"file:///etc/hosts"}}`,
			`{"requestId":"2","resourceType":"Document","redirectedRequestId":"1",` +
				`"request":{"url":"https://example.org/"}}`,
		} {
			requireOK(t, tab.handle(t.Context(), cfg, CDPEvent{Method: "Fetch.requestPaused", Params: []byte(raw)}))
		}
		if len(calls) != 1 || len(page.methods) != 2 || page.methods[0] != "Fetch.failRequest" ||
			page.methods[1] != "Fetch.failRequest" {
			t.Fatalf("Hooks = %v, calls = %v", calls, page.methods)
		}
		if got := calls[0]; !got.IsRedirect || got.FromURL != tab.info.URL || got.Actor != controller ||
			got.URL != "https://example.org/" || !got.TopLevel {
			t.Fatalf("Navigation = %+v", got)
		}
	})
}
