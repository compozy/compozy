//go:build integration

package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

func chromiumService(t *testing.T) (*Manager, Actor, *workspacedb.DB) {
	t.Helper()
	ctx := t.Context()
	actor := Actor{
		Kind:          ActorAgent,
		ID:            "session",
		RunID:         "run",
		RunGeneration: 1,
		ProfileID:     "profile",
		WorkspaceID:   "ws-browser",
	}
	installer := headless.NewInstaller("", "")
	if installer.Status().State != "installed" {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatal("The Chromium cache is empty.")
		}
		t.Skip("Install the pinned Chromium binary to run this suite.")
	}
	db, err := workspacedb.Open(
		ctx,
		workspacedb.Options{HomeDir: t.TempDir(), WorkspaceID: actor.WorkspaceID, WorkspaceRoot: t.TempDir()},
	)
	requireOK(t, err)
	root := t.TempDir()
	pool := headless.NewPool(
		headless.Config{Installer: installer, ProfileRoot: root, DisableSandbox: os.Getenv("GITHUB_ACTIONS") == "true"},
	)
	m := NewService(
		ServiceConfig{
			Installer: installer,
			Pool:      pool,
			Database:  func(context.Context, string) (*workspacedb.DB, error) { return db, nil },
		},
	)
	t.Cleanup(func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := m.Shutdown(clean); err != nil {
			t.Error(err)
		}
		if err := db.Close(clean); err != nil {
			t.Error(err)
		}
	})
	return m, actor, db
}

func TestBrowserPersistence(t *testing.T) {
	t.Run("Should isolate tabs and restore only live window owners", func(t *testing.T) { // IT-001
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx := t.Context()
		site := httptest.NewServer(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<title>Alpha</title>") }),
		)
		defer site.Close()
		first, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		operator := Actor{
			Kind:        ActorHuman,
			ID:          "operator",
			IsOperator:  true,
			WorkspaceID: a.WorkspaceID,
			ProfileID:   a.ProfileID,
		}
		second, err := m.Open(ctx, operator, OpenRequest{})
		requireOK(t, err)
		third, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		list, err := m.List(ctx, a, ListRequest{})
		requireOK(t, err)
		if len(list.Tabs) != 3 || first.Title != "Alpha" || second.URL != "about:blank" {
			t.Fatalf("tabs = %+v", list)
		}
		requireOK(t, m.Close(ctx, a, third.TabID))
		_, err = m.Get(ctx, a, third.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
		args, err := m.Evaluate(ctx, a, first.TabID, EvaluateRequest{Expression: "location.href"})
		requireOK(t, err)
		if !strings.Contains(string(args.Value), site.URL) {
			t.Fatalf("unexpected URL %s", args.Value)
		}
		if _, err := os.Stat(
			m.cfg.Pool.ProfileDir(
				headless.Profile{ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID},
			) + "/DevToolsActivePort",
		); !os.IsNotExist(
			err,
		) {
			t.Fatalf("debug port file: %v", err)
		}
		zoom := 1.1
		_, err = m.Act(ctx, a, first.TabID, ActRequest{Action: actionSetAppearance, ColorScheme: "dark"})
		requireOK(t, err)
		_, err = m.Act(ctx, a, first.TabID, ActRequest{Action: actionSetAppearance, Zoom: &zoom})
		requireOK(t, err)
		sibling, err := m.Get(ctx, a, second.TabID)
		requireOK(t, err)
		if sibling.Zoom != 1 || sibling.ColorScheme != "system" {
			t.Fatalf("sibling inherited the first tab's display: %+v", sibling)
		}
		site.Close()
		nav, err := m.Navigate(ctx, a, second.TabID, NavigateRequest{URL: site.URL})
		requireOK(t, err)
		if nav.LoadError == "" {
			t.Fatal("missing load error for an unreachable listener")
		}
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.RestoreWorkspace(ctx, a, map[string]bool{first.TabID: true}, nil))
		restored, err := m.Get(ctx, a, first.TabID)
		requireOK(t, err)
		if restored.Zoom != zoom || restored.ColorScheme != "dark" {
			t.Fatalf("restored display = %+v", restored)
		}
		media, err := m.Evaluate(ctx, a, first.TabID, EvaluateRequest{
			Expression: "matchMedia('(prefers-color-scheme: dark)').matches",
		})
		requireOK(t, err)
		if string(media.Value) != "true" {
			t.Fatalf("restored dark media query = %s", media.Value)
		}
		rows, err := db.ListOpenBrowserTabs(ctx, a.ProfileID)
		requireOK(t, err)
		if len(rows) != 1 || rows[0].ID != first.TabID || rows[0].OwnerSessionID != a.ID {
			t.Fatalf("open rows = %+v", rows)
		}
		h, err := m.PrepareWorkspaceRemoval(ctx, a.WorkspaceID)
		requireOK(t, err)
		requireOK(t, m.RollbackWorkspaceRemoval(ctx, h))
		_, err = m.Get(ctx, a, first.TabID)
		requireOK(t, err)
		h, err = m.PrepareWorkspaceRemoval(ctx, a.WorkspaceID)
		requireOK(t, err)
		requireOK(t, m.CommitWorkspaceRemoval(ctx, h))
		_, err = m.Get(ctx, a, first.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
	})
}

func browserForm(t *testing.T) string {
	t.Helper()
	child := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<!doctype html><button>Child</button>")
		}),
	)
	t.Cleanup(child.Close)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/failed" {
			w.WriteHeader(503)
			return
		}
		fmt.Fprintf(w, `<!doctype html><title>Example</title>
 <input id="field" aria-label="Name"><input type="password" value="hidden-value">
 <button id="one">First</button><button id="two">Second</button>
 <select id="choice"><option>A</option><option>B</option></select>
 <div id="shadow"></div><iframe src="%s"></iframe>
 <script>
 document.querySelector('#shadow').attachShadow({mode:'open'}).innerHTML='<button>Shadow</button>'
 console.error("password=hidden-value")
 console.error("second error")
 fetch('/failed?token=hidden-value')
 </script>`, strings.Replace(child.URL, "127.0.0.1", "localhost", 1))
	}))
	t.Cleanup(site.Close)
	return site.URL
}

func formRef(t *testing.T, snap SnapshotResult, label string) string {
	t.Helper()
	match := regexp.MustCompile(regexp.QuoteMeta(label) + `[^\n]*\[ref=([0-9]+:[0-9]+)\]`).FindStringSubmatch(snap.Tree)
	if len(match) != 2 {
		t.Fatalf("missing %s in %s", label, snap.Tree)
	}
	return match[1]
}

func TestBrowserMenuSelection(t *testing.T) {
	t.Parallel()
	t.Run("Should apply menu input only to the focused select and dispatch both DOM events", func(t *testing.T) {
		t.Parallel()
		m, owner, _ := chromiumService(t)
		ctx := t.Context()
		tab, err := m.Open(ctx, owner, OpenRequest{URL: browserForm(t)})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID}
		binding := AttachBinding{human.ProfileID, human.WorkspaceID, tab.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, human, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, human, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)))
		const setup = `(()=>{
 const el=document.querySelector('#choice');
 el.focus();
 window.events=[];
 for(const name of ['input','change'])document.addEventListener(name,e=>window.events.push(name+e.target.value));
 return true;
})()`
		_, err = m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: setup})
		requireOK(t, err)
		bad := []byte(`{"type":"select_menu","index":1,"selector":"#field"}`)
		requireCode(t, stream.Handle(ctx, bad), ErrorCodeInvalidRequest)
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"select_menu","selector":"#choice","value":"B"}`)))
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"select_menu","index":0}`)))
		got, err := m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: "window.events"})
		requireOK(t, err)
		if string(got.Value) != `["inputB","changeB","inputA","changeA"]` {
			t.Fatalf("menu events = %s", got.Value)
		}
	})
}

func TestBrowserInteractions(t *testing.T) {
	t.Run("Should guard a popup before its first request and keep the opener usable", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/denied" {
				t.Error("The denied popup reached the server.")
			}
			if _, err := io.WriteString(
				w,
				`<title>Checkout</title><a target="_blank" href="/denied">Pay</a>`,
			); err != nil {
				t.Error(err)
			}
		}))
		defer site.Close()
		guarded := make(chan struct{}, 1)
		m.cfg.PreNavigate = func(_ context.Context, req NavigationRequest, _ bool) error {
			if req.URL == site.URL+"/denied" {
				select {
				case guarded <- struct{}{}:
				default:
					t.Error("The guard ran twice.")
				}
				return navigationBlocked()
			}
			return nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: "click", Selector: "a"})
		requireOK(t, err)
		select {
		case <-guarded:
		case <-ctx.Done():
			t.Fatal("The popup did not reach the navigation guard.")
		}
		nav, err := m.Navigate(ctx, a, tab.TabID, NavigateRequest{URL: site.URL + "/next"})
		requireOK(t, err)
		if nav.URL != site.URL+"/next" || nav.LoadError != "" || len(guarded) != 0 {
			t.Fatalf("opener navigation = %+v, extra guard calls = %d", nav, len(guarded))
		}
	})
	t.Run(
		"Should keep observations separate from persisted artifacts and mutations",
		func(t *testing.T) { // IT-009, IT-010, IT-011
			t.Parallel()
			m, a, db := chromiumService(t)
			ctx := t.Context()
			tab, err := m.Open(ctx, a, OpenRequest{URL: browserForm(t)})
			requireOK(t, err)
			id := tab.TabID
			_, err = m.Wait(ctx, a, id, WaitRequest{Selector: "#field", NetworkIdle: true})
			requireOK(t, err)
			snap, err := m.Snapshot(ctx, a, id, SnapshotRequest{IncludeImage: true})
			requireOK(t, err)
			if len(snap.Image) == 0 {
				t.Fatal("snapshot omitted the requested image")
			}
			if strings.Contains(snap.Tree, "hidden-value") {
				t.Fatal("snapshot exposed the password")
			}
			for _, label := range []string{"Shadow", "Child"} {
				if !strings.Contains(snap.Tree, `button "`+label+`"`) {
					t.Fatalf("missing %s button in snapshot: %s", label, snap.Tree)
				}
			}
			var artifacts int
			requireOK(t, db.DB().QueryRowContext(ctx, "SELECT count(*) FROM browser_artifacts").Scan(&artifacts))
			if artifacts != 0 {
				t.Fatal("snapshot persisted an image")
			}
			first, second := formRef(t, snap, "First"), formRef(t, snap, "Second")
			observer := a
			observer.ID = "observer"
			_, err = m.Snapshot(ctx, observer, id, SnapshotRequest{})
			requireOK(t, err)
			live, err := m.lookup(ctx, observer, id)
			requireOK(t, err)
			_, err = live.control.Refs().Resolve(observer, first)
			requireCode(t, err, ErrorCodeStaleRef)
			text := "sample"
			delta := 12.0
			for _, action := range []ActRequest{
				{Action: "hover", Ref: first}, {Action: "click", Ref: first}, {Action: "double_click", Ref: second},
				{Action: "type", Selector: "#field", Text: &text}, {Action: "fill", Selector: "#field", Text: &text},
				{Action: "select", Selector: "#choice", Values: []string{"B"}},
				{Action: "drag", SourceRef: first, TargetRef: second},
				{Action: "press", Key: "Escape"}, {Action: "scroll", DeltaY: &delta},
				{Action: "resize", Viewport: &Viewport{Mode: "freeform", Width: 900, Height: 600}},
				{Action: "set_appearance", ColorScheme: "dark"},
			} {
				result, err := m.Act(ctx, a, id, action)
				if err != nil || !result.OK {
					t.Fatalf("%s: %+v, %v", action.Action, result, err)
				}
			}
			value, err := m.Evaluate(
				ctx,
				a,
				id,
				EvaluateRequest{
					Expression:   `await Promise.resolve(document.querySelector('#choice').value)`,
					AwaitPromise: true,
				},
			)
			requireOK(t, err)
			if string(value.Value) != `"B"` {
				t.Fatalf("selection = %s", value.Value)
			}
			_, err = m.Evaluate(ctx, a, id, EvaluateRequest{Expression: "'x'.repeat(70000)"})
			requireCode(t, err, ErrorCodeResultTooLarge)
			artifact, err := m.SaveScreenshot(ctx, a, id)
			requireOK(t, err)
			body, err := m.GetArtifact(ctx, a, artifact.ArtifactID)
			requireOK(t, err)
			data, err := io.ReadAll(body.Body)
			requireOK(t, err)
			requireOK(t, body.Body.Close())
			if !bytes.HasPrefix(data, []byte("\x89PNG")) {
				t.Fatal("invalid screenshot")
			}
			page, err := m.Logs(ctx, a, id, LogsRequest{Kind: "console", Limit: 1})
			requireOK(t, err)
			next, err := m.Logs(ctx, a, id, LogsRequest{Kind: "console", Limit: 1, AfterSeq: page.NextAfterSeq})
			requireOK(t, err)
			if len(page.Entries) != 1 || len(next.Entries) != 1 || next.Entries[0].Seq <= page.NextAfterSeq {
				t.Fatal("log cursor did not advance")
			}
			failed, err := m.Logs(ctx, a, id, LogsRequest{Kind: "network", FailedOnly: true})
			requireOK(t, err)
			raw, err := json.Marshal([]LogsResult{page, next, failed})
			requireOK(t, err)
			if len(failed.Entries) == 0 || bytes.Contains(raw, []byte("hidden-value")) {
				t.Fatalf("logs = %s", raw)
			}
			_, err = m.Navigate(ctx, a, id, NavigateRequest{URL: "about:blank"})
			requireOK(t, err)
			_, err = m.Act(ctx, a, id, ActRequest{Action: "click", Ref: first})
			requireCode(t, err, ErrorCodeStaleRef)
		},
	)
}

type stalledServicePage struct {
	servicePage
	generation uint64
	held       bool
}

func (p *stalledServicePage) DriverGeneration() uint64 { return p.generation }
func (p *stalledServicePage) FenceTakeover(ctx context.Context, _ uint64) error {
	if !p.held {
		return ctx.Err()
	}
	<-ctx.Done()
	p.generation++
	p.held = false
	return ctx.Err()
}

func TestBrowserDelayedFence(t *testing.T) {
	t.Run("Should reject late references and gate input after a timed out drain", func(t *testing.T) { // IT-012
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			p := &stalledServicePage{generation: 1, held: true}
			m := NewService(
				ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return p, nil }},
			)
			defer func() { requireOK(t, m.Shutdown(ctx)) }()
			a := Actor{
				Kind:          ActorAgent,
				ID:            "session",
				RunID:         "run",
				RunGeneration: 1,
				WorkspaceID:   "ws",
				ProfileID:     "profile",
			}
			h := Actor{Kind: ActorHuman, ID: "operator", WorkspaceID: "ws", ProfileID: "profile"}
			tab, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
			requireOK(t, err)
			_, err = m.SetControl(ctx, a, tab.TabID, ControlTake)
			requireOK(t, err)
			live, err := m.lookup(ctx, a, tab.TabID)
			requireOK(t, err)
			refs := live.control.Refs()
			stamp := refs.Begin(a)
			refs.HandleEvent(CDPEvent{Method: "Page.frameDetached"})
			requireCode(t, refs.Publish(stamp, nil), ErrorCodeStaleRef)
			stamp = refs.Begin(a)
			start := time.Now()
			_, err = m.SetControl(ctx, h, tab.TabID, ControlTake)
			requireCode(t, err, ErrorCodeControlLost)
			if time.Since(start) != 250*time.Millisecond || p.held || p.generation != 2 {
				t.Fatal("the delayed driver did not invalidate its generation")
			}
			requireCode(t, refs.Publish(stamp, nil), ErrorCodeStaleRef)
			action := ActRequest{Action: "press", Key: "Enter"}
			_, err = m.Act(ctx, h, tab.TabID, action)
			requireCode(t, err, ErrorCodeControlLost)
			requireOK(t, live.control.Recover(ctx, p))
			_, err = m.Act(ctx, h, tab.TabID, action)
			requireOK(t, err)
		})
	})
}
