//go:build integration

package browser

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

func chromiumService(t *testing.T) (*Manager, Actor, *workspacedb.DB) {
	t.Helper()
	return chromiumServiceAtDensity(t, 0)
}

func chromiumInstaller(t *testing.T) *headless.Installer {
	t.Helper()
	installer := headless.NewInstaller("", "")
	if installer.Status().State != "installed" {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatal("The Chromium cache is empty.")
		}
		t.Skip("Install the pinned Chromium binary to run this suite.")
	}
	return installer
}

func chromiumServiceAtDensity(t *testing.T, density int) (*Manager, Actor, *workspacedb.DB) {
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
	installer := chromiumInstaller(t)
	db, err := workspacedb.Open(
		ctx,
		workspacedb.Options{HomeDir: t.TempDir(), WorkspaceID: actor.WorkspaceID, WorkspaceRoot: t.TempDir()},
	)
	requireOK(t, err)
	pool := headless.NewPool(headless.Config{
		Installer:      installer,
		ProfileRoot:    t.TempDir(),
		DisableSandbox: os.Getenv("GITHUB_ACTIONS") == "true",
		RenderDensity:  density,
	})
	m := NewService(
		&ServiceConfig{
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
	t.Run("Should preserve a live document after a 204 and report a refused connection", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/empty" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			fmt.Fprint(w, "<title>Original</title>")
		}))
		defer site.Close()
		v, err := m.Open(ctx, a, OpenRequest{URL: site.URL + "/original"})
		requireOK(t, err)
		result, err := m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: site.URL + "/empty"})
		requireOK(t, err)
		got, err := m.Get(ctx, a, v.TabID)
		requireOK(t, err)
		if result.LoadError != "" || got.LoadError != nil || got.URL != v.URL {
			t.Fatalf("204 replaced the page: %+v", got)
		}
		site.Close()
		_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: site.URL + "/refused"})
		requireOK(t, err)
		got, err = m.Get(ctx, a, v.TabID)
		requireOK(t, err)
		if got.LoadError == nil || got.LoadError.Code != "net::ERR_CONNECTION_REFUSED" {
			t.Fatalf("Refusal = %+v", got)
		}
	})
	t.Run("Should retain the position of a page and its children across a Manager restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, op, _ := loginService(t)
		first, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		last, err := m.Open(ctx, op, OpenRequest{})
		requireOK(t, err)
		source, err := m.lookup(ctx, op, first.TabID)
		requireOK(t, err)
		child, err := m.openFromOpener(ctx, op, source, OpenRequest{})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		next := NewService(&ServiceConfig{Database: m.cfg.Database, OpenPage: m.cfg.OpenPage})
		t.Cleanup(func() { requireOK(t, next.Shutdown(context.WithoutCancel(ctx))) })
		requireOK(t, next.ReconcileWorkspace(ctx, op, func() (map[string]bool, error) { return nil, nil }, nil))
		requireGroupPositions(t, next, op, first.TabID, child.TabID, last.TabID)
		_, err = next.Get(ctx, op, first.TabID)
		requireOK(t, err)
		restored, err := next.lookup(ctx, op, first.TabID)
		requireOK(t, err)
		sibling, err := next.openFromOpener(ctx, op, restored, OpenRequest{})
		requireOK(t, err)
		requireGroupPositions(t, next, op, first.TabID, child.TabID, sibling.TabID, last.TabID)
	})
	t.Run("Should reload the address with cookies and zoom and invalidate earlier refs", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := r.Cookie("theme"); err != nil {
				http.SetCookie(w, &http.Cookie{Name: "theme", Value: "dark", Path: "/"})
				fmt.Fprint(w, "<button>Initial</button>")
				return
			}
			fmt.Fprint(w, "<button>Restored</button>")
		}))
		defer site.Close()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL + "/tab", zoom: 1.25})
		requireOK(t, err)
		before, err := m.Snapshot(ctx, a, tab.TabID, SnapshotRequest{})
		requireOK(t, err)
		old := formRef(t, before, "Initial")
		requireOK(t, m.Sleep(ctx, a, tab.TabID))
		requireSleepingPage(t, m, a, tab.TabID)
		result, err := m.Execute(ctx, a, opSnapshot, tab.TabID, nil)
		requireOK(t, err)
		after, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if after.URL != tab.URL || after.Zoom != 1.25 || after.Life != tab.Life {
			t.Fatal(after)
		}
		fresh, ok := result.(SnapshotResult)
		if !ok || formRef(t, fresh, "Restored") == old {
			t.Fatal("The first snapshot after wake reused a stale ref.")
		}
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: actionClick, Ref: old})
		requireCode(t, err, ErrorCodeStaleRef)
	})
	t.Run("Should migrate readable tabs and record each deleted home once across boot retries", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		db, _, err := m.storage(ctx, op)
		requireOK(t, err)
		for _, id := range []string{a.ID, "restricted"} {
			r := workspacedb.BrowserTab{
				ID:                    id,
				ProfileID:             a.ProfileID,
				BrowserProfile:        profileDefault,
				CreatorKind:           "agent",
				CreatorID:             id,
				OwnerSessionID:        id,
				LastURL:               blankURL,
				ViewportJSON:          "{}",
				TaintedSecretRefsJSON: "[]",
			}
			requireOK(t, db.SaveBrowserTab(ctx, r, true))
		}
		dir.unreadable = "restricted"
		dir.fail = errors.New("cannot resolve session")
		unresolved, err := m.ReconcileBrowserHomes(ctx, dir.scope)
		if !errors.Is(err, dir.fail) || len(unresolved) != 1 || !unresolved[dir.unreadable] {
			t.Fatal("Missing partial boot error.")
		}
		good, err := db.GetBrowserTab(ctx, a.ProfileID, a.ID)
		requireOK(t, err)
		kept, err := db.GetBrowserTab(ctx, a.ProfileID, dir.unreadable)
		requireOK(t, err)
		if good.HomeSessionID.String != "root" || kept.HomeSessionID.Valid || kept.Revision != 1 {
			t.Fatal(good, kept)
		}
		dir.fail = nil
		dir.facts[dir.unreadable] = SessionFact{ID: dir.unreadable}
		delete(dir.facts, "root")
		journal := &serviceJournal{}
		m.cfg.Journal = journal
		hooks := 0
		m.cfg.ObserveTab = func(_ context.Context, _ Actor, v *TabSnapshot, reason CloseReason) {
			if v.TabID != a.ID || reason != CloseSessionDeleted {
				t.Fatal(v, reason)
			}
			hooks++
		}
		requireResolvedHomes(t, m, dir.scope)
		requireResolvedHomes(t, m, dir.scope)
		if hooks != 1 || len(journal.operations) != 1 {
			t.Fatal(hooks, journal.operations)
		}
		closed, err := db.GetBrowserTab(ctx, a.ProfileID, a.ID)
		requireOK(t, err)
		if !closed.Closed || closed.CloseReason != string(CloseSessionDeleted) {
			t.Fatal(closed)
		}
	})

	t.Run("Should retain origin, placement, display choices and icon across a Manager restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, a, op, _ := loginService(t)
		dir := browserHomes(a)
		m.cfg.Sessions = dir
		first, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		second, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		pin, mute, start := true, true, ""
		updated, err := m.UpdateTab(
			ctx,
			op,
			second.TabID,
			UpdateTabRequest{Pinned: &pin, Muted: &mute, AfterTabID: &start},
		)
		requireOK(t, err)
		if updated.Position != 1 || first.Group != second.Group {
			t.Fatal(updated)
		}
		live, err := m.lookup(ctx, op, second.TabID)
		requireOK(t, err)
		var buf bytes.Buffer
		requireOK(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))))
		icon := iconPrefix + base64.StdEncoding.EncodeToString(buf.Bytes())
		live.handlePageMessage(pageMessage{Type: "icon", Text: icon})
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		next := NewService(&ServiceConfig{Database: m.cfg.Database, OpenPage: m.cfg.OpenPage, Sessions: dir})
		t.Cleanup(func() { requireOK(t, next.Shutdown(context.WithoutCancel(ctx))) })
		requireResolvedHomes(t, next, dir.scope)
		db, _, err := next.storage(ctx, op)
		requireOK(t, err)
		before, err := db.GetBrowserTab(ctx, a.ProfileID, second.TabID)
		requireOK(t, err)
		requireResolvedHomes(t, next, dir.scope)
		after, err := db.GetBrowserTab(ctx, a.ProfileID, second.TabID)
		requireOK(t, err)
		if after.Revision != before.Revision || after.Life != 1 {
			t.Fatal(before, after)
		}
		requireOK(t, next.ReconcileWorkspace(ctx, op, func() (map[string]bool, error) { return nil, nil }, nil))
		next.cfg.IdleTimeout = time.Minute
		requireOK(t, next.Sweep(ctx, time.Now().Add(48*time.Hour)))
		page, err := next.List(ctx, a, ListRequest{Mine: true, State: "asleep"})
		requireOK(t, err)
		if page.Total != 2 {
			t.Fatal(page)
		}
		for i := range page.Tabs {
			v := &page.Tabs[i]
			if v.HomeSessionID != "root" || v.Group != second.Group || v.Origin.CreatorID != a.ID ||
				v.Origin.SessionID != a.ID {
				t.Fatal(v)
			}
			if v.TabID == first.TabID {
				if v.Position != 2 || v.Pinned || v.Muted {
					t.Fatal(v)
				}
			} else if v.Position != 1 || !v.Pinned || !v.Muted || v.FaviconURL != icon {
				t.Fatal(v)
			}
		}
		restored, err := next.Get(ctx, op, second.TabID)
		requireOK(t, err)
		if restored.Group != second.Group || restored.Position != 1 || !restored.Pinned || !restored.Muted ||
			restored.Origin.CreatorID != a.ID {
			t.Fatal(restored)
		}
	})

	t.Run("Should hold window requests until the workspace index is complete", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		tab, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		binding := AttachBinding{operator.ProfileID, operator.WorkspaceID, tab.TabID, AttachOperate}
		requireOK(t, m.ReconcileWorkspace(ctx, operator, func() (map[string]bool, error) {
			other := operator
			other.ProfileID = "another-profile"
			page, err := m.List(ctx, other, ListRequest{})
			requireOK(t, err)
			if len(page.Tabs) != 0 {
				t.Fatalf("Another profile saw the saved tab = %+v", page)
			}
			listCtx, cancelList := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancelList()
			if _, err := m.List(listCtx, operator, ListRequest{}); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("List during reconciliation = %v", err)
			}
			ticketCtx, cancelTicket := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancelTicket()
			if _, err := m.MintAttachTicket(ticketCtx, operator, binding); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Ticket during reconciliation = %v", err)
			}
			return map[string]bool{tab.TabID: true}, nil
		}, nil))
		m.cfg.IdleTimeout = time.Second
		ticket, err := m.MintAttachTicket(ctx, operator, binding)
		requireOK(t, err)
		requireOK(t, m.Sweep(ctx, time.Now().Add(2*time.Second)))
		stream, err := m.Attach(ctx, operator, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"viewer","on_screen":true}`)))
		later := time.Now().Add(time.Hour)
		requireOK(t, m.Sweep(ctx, later))
		view, err := m.Get(ctx, operator, tab.TabID)
		requireOK(t, err)
		if view.State != "ready" || view.Control.Owner != Unclaimed {
			t.Fatalf("Restored viewer changed the tab = %+v", view)
		}
		requireOK(t, stream.Close(ctx))
		requireOK(t, m.Sweep(ctx, later))
		requireSleepingPage(t, m, operator, tab.TabID)
	})
	t.Run("Should restore the requested headless runtime and keep legacy tabs automatic", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, _, operator, _ := loginService(t)
		opened, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeHeadless, Reveal: true})
		requireOK(t, err)
		db, _, err := m.storage(ctx, operator)
		requireOK(t, err)
		row, err := db.GetBrowserTab(ctx, operator.ProfileID, opened.TabID)
		requireOK(t, err)
		if row.RequestedRuntime != string(RuntimeHeadless) {
			t.Fatalf("Saved runtime = %q", row.RequestedRuntime)
		}
		row.ID, row.RequestedRuntime = "brw_legacy", ""
		requireOK(t, db.SaveBrowserTab(ctx, row, true))
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.ReconcileWorkspace(ctx, operator, func() (map[string]bool, error) {
			return map[string]bool{opened.TabID: true, row.ID: true}, nil
		}, nil))
		page, err := m.List(ctx, operator, ListRequest{})
		requireOK(t, err)
		want := map[string]RuntimeKind{opened.TabID: RuntimeHeadless, row.ID: RuntimeAuto}
		for _, tab := range page.Tabs {
			if tab.State != "dormant" || tab.Runtime != want[tab.TabID] || tab.RuntimeReason != "" {
				t.Fatalf("Dormant tab = %+v", tab)
			}
			delete(want, tab.TabID)
		}
		if len(want) != 0 {
			t.Fatalf("Missing dormant tabs = %v", want)
		}
		restored, err := m.Get(ctx, operator, opened.TabID)
		requireOK(t, err)
		if restored.Runtime != RuntimeHeadless || restored.RuntimeReason != "" {
			t.Fatalf("Restored tab = %+v", restored)
		}
		legacy, err := m.Get(ctx, operator, row.ID)
		requireOK(t, err)
		if legacy.Runtime != RuntimeHeadless || legacy.RuntimeReason != runtimeLeased {
			t.Fatalf("Legacy tab did not join the active lease = %+v", legacy)
		}
	})
	t.Run("Should publish a new tab before the first byte and before the last image", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		operator := Actor{
			Kind:        ActorHuman,
			ID:          "operator",
			IsOperator:  true,
			ProfileID:   agent.ProfileID,
			WorkspaceID: agent.WorkspaceID,
		}
		for _, path := range []string{"/first", "/document"} {
			t.Run(path, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
				defer cancel()
				waiting := make(chan struct{}, 1)
				release := make(chan struct{})
				site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/document":
						fmt.Fprint(w, `<!doctype html><title>Loading</title><img src="/image">`)
					case "/image", "/first":
						select {
						case waiting <- struct{}{}:
						default:
						}
						select {
						case <-release:
						case <-r.Context().Done():
						}
					default:
						http.NotFound(w, r)
					}
				}))
				defer site.Close()
				defer close(release)
				url := site.URL + path
				tab, err := m.Open(ctx, agent, OpenRequest{URL: url, Readiness: readinessNone})
				requireOK(t, err)
				if tab.URL != url || !tab.Loading || tab.NavigationID == 0 || tab.LoadError != nil {
					t.Fatalf("Open = %+v", tab)
				}
				select {
				case <-waiting:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				view, err := m.Get(ctx, operator, tab.TabID)
				requireOK(t, err)
				if view.URL != url || !view.Loading || view.NavigationID != tab.NavigationID {
					t.Fatalf("Pending page = %+v", view)
				}
				listed, err := m.List(ctx, operator, ListRequest{})
				requireOK(t, err)
				if !slices.ContainsFunc(listed.Tabs, func(entry TabSnapshot) bool {
					return entry.TabID == tab.TabID && entry.URL == url && entry.Loading &&
						entry.NavigationID == tab.NavigationID
				}) {
					t.Fatalf("Missing pending tab %s in %+v", tab.TabID, listed.Tabs)
				}
				_, err = m.Navigate(
					ctx,
					operator,
					tab.TabID,
					NavigateRequest{Direction: "stop", NavigationID: view.NavigationID},
				)
				requireOK(t, err)
				view, err = m.Get(ctx, operator, tab.TabID)
				requireOK(t, err)
				if view.Loading || view.LoadError != nil {
					t.Fatalf("Stopped page = %+v", view)
				}
			})
		}
	})
	t.Run("Should stop a pending resource without stopping a later load", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		m, a, _ := chromiumService(t)
		pending := make(chan struct{}, 1)
		release := make(chan struct{})
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/slow":
				select {
				case pending <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-r.Context().Done():
				}
			case "/ok":
				fmt.Fprint(w, "<title>Complete</title>")
			default:
				fmt.Fprint(w, `<!doctype html><title>Loading</title><img src="/slow">`)
			}
		}))
		defer site.Close()
		defer close(release)
		tab, err := m.Open(ctx, a, OpenRequest{})
		requireOK(t, err)
		_, err = m.Navigate(ctx, a, tab.TabID, NavigateRequest{URL: site.URL, Readiness: readinessNone})
		requireOK(t, err)
		select {
		case <-pending:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		state, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if !state.Loading || state.NavigationID == 0 {
			t.Fatalf("Load state = %+v", state)
		}
		stop := NavigateRequest{Direction: "stop", NavigationID: state.NavigationID}
		_, err = m.Navigate(ctx, a, tab.TabID, stop)
		requireOK(t, err)
		_, err = m.Navigate(ctx, a, tab.TabID, NavigateRequest{URL: site.URL + "/ok"})
		requireOK(t, err)
		_, err = m.Navigate(ctx, a, tab.TabID, stop)
		requireCode(t, err, ErrorCodeStaleRef)
		got, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if got.Loading || got.Title != "Complete" || got.LoadError != nil {
			t.Fatalf("Replacement load = %+v", got)
		}
	})
	t.Run("Should persist the main document after a link, async title and history changes", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		m, actor, db := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/frame":
				fmt.Fprint(w, `<script>history.pushState(null,"","/iframe-history")</script>`)
			case "/next":
				fmt.Fprint(w, `<title>Second</title><iframe src="/frame"></iframe>
				<script>onload=()=>{history.pushState(null,"","/last");setTimeout(()=>document.title="Final",100)}</script>`)
			case "/last":
				fmt.Fprint(w, "<title>Final</title>")
			default:
				fmt.Fprint(w, `<title>First</title><a href="/next">Follow</a>`)
			}
		}))
		defer site.Close()
		view, err := m.Open(ctx, actor, OpenRequest{URL: site.URL})
		requireOK(t, err)
		tab, err := m.lookup(ctx, actor, view.TabID)
		requireOK(t, err)
		_, err = m.Act(ctx, actor, view.TabID, ActRequest{Action: "click", Selector: "a"})
		requireOK(t, err)
		requireOK(t, tab.until(ctx, func() (bool, error) {
			got := tab.snapshot()
			row, err := db.GetBrowserTab(ctx, actor.ProfileID, tab.id)
			return got.CanGoBack && !got.CanGoForward && !got.Loading && got.URL == site.URL+"/last" &&
				got.Title == "Final" && row.Title == got.Title && row.LastURL == got.URL, err
		}))
		tab.mu.Lock()
		generation := tab.nav.document
		tab.mu.Unlock()
		_, err = m.Navigate(ctx, actor, tab.id, NavigateRequest{Direction: "back"})
		requireOK(t, err)
		requireOK(t, tab.until(ctx, func() (bool, error) { return tab.snapshot().CanGoForward, nil }))
		_, err = m.Navigate(ctx, actor, tab.id, NavigateRequest{Direction: "forward"})
		requireOK(t, err)
		requireOK(t, tab.until(ctx, func() (bool, error) {
			row, err := db.GetBrowserTab(ctx, actor.ProfileID, tab.id)
			return row.LastURL == site.URL+"/last" && !tab.snapshot().CanGoForward, err
		}))
		tab.mu.Lock()
		after := tab.nav.document
		tab.mu.Unlock()
		if after != generation {
			t.Fatalf("History changed the document from %d to %d", generation, after)
		}
		requireOK(t, m.closeMatching(ctx, func(*liveTab) bool { return true }, false))
		requireOK(t, m.RestoreWorkspace(ctx, actor, map[string]bool{tab.id: true}, nil))
		restored, err := m.Get(ctx, actor, tab.id)
		requireOK(t, err)
		if restored.URL != site.URL+"/last" || restored.Title != "Final" {
			t.Fatalf("Restored page = %+v", restored)
		}
	})
	t.Run("Should keep a failed first load available for a successful retry", func(t *testing.T) {
		t.Parallel()
		m, actor, _ := chromiumService(t)
		ctx := t.Context()
		unavailable := httptest.NewServer(http.NotFoundHandler())
		unavailable.Close()
		view, err := m.Open(ctx, actor, OpenRequest{URL: unavailable.URL})
		requireOK(t, err)
		if view.LoadError == nil || view.LoadError.Code != "net::ERR_CONNECTION_REFUSED" ||
			view.LoadError.URL != unavailable.URL || view.TabID == "" {
			t.Fatalf("Missing initial load failure at %s: %+v", unavailable.URL, view.LoadError)
		}
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, "<title>Recovered</title>")
		}))
		defer site.Close()
		_, err = m.Navigate(ctx, actor, view.TabID, NavigateRequest{URL: site.URL})
		requireOK(t, err)
		got, err := m.Get(ctx, actor, view.TabID)
		requireOK(t, err)
		if got.LoadError != nil || got.Title != "Recovered" {
			t.Fatalf("Retry = %+v", got)
		}
	})
	t.Run("Should restore visible tabs and keep windowless tabs dormant", func(t *testing.T) { // IT-001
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
		list, err = m.List(ctx, operator, ListRequest{})
		requireOK(t, err)
		states := make(map[string]TabState)
		for _, tab := range list.Tabs {
			states[tab.TabID] = tab.State
		}
		if len(list.Tabs) != 2 || states[first.TabID] != "ready" || states[second.TabID] != "dormant" {
			t.Fatalf("Restored tabs = %+v", list)
		}
		saved, err := db.GetBrowserTab(ctx, operator.ProfileID, second.TabID)
		requireOK(t, err)
		if saved.Closed || saved.Background || saved.CreatorID != operator.ID {
			t.Fatalf("Saved operator tab = %+v", saved)
		}
		requireOK(t, m.Close(ctx, operator, second.TabID))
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
		_, err = m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: `(() => {
			const select = document.querySelector("#choice");
			for (let i = 2; i < 249; i++) select.add(new Option("Country name " + i, String(i)));
			return select.options.length;
		})()`})
		requireOK(t, err)
		_, err = m.Act(ctx, human, tab.TabID, ActRequest{Action: actionClick, Selector: "#choice"})
		requireOK(t, err)
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		requireOK(t, stream.tab.until(wait, func() (bool, error) {
			messages, err := stream.window.Flush(time.Now())
			for _, event := range messages {
				var menu pageMessage
				if json.Unmarshal(event.Data, &menu) == nil && menu.Type == inputSelectMenu {
					return strings.HasPrefix(menu.Selector, "[data-compozy-choice=") &&
						len(menu.Options) == 249 && menu.Options[248].Value == "248", nil
				}
			}
			return false, err
		}))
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
	t.Run("Should expose one Chromium identity in request headers and the page", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		requests := make(chan http.Header, 1)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/identity" {
				http.NotFound(w, r)
				return
			}
			select {
			case requests <- r.Header.Clone():
			default:
			}
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><body id="identity">Chromium</body>`)
		}))
		defer site.Close()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL + "/identity"})
		requireOK(t, err)
		_, err = m.Wait(ctx, a, tab.TabID, WaitRequest{Selector: "#identity"})
		requireOK(t, err)
		result, err := m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{AwaitPromise: true, Expression: `(async () => {
            const data = navigator.userAgentData;
            const {fullVersionList} = await data.getHighEntropyValues(["fullVersionList"]);
            return {ua: navigator.userAgent, platform: data.platform, brands: data.brands, fullVersionList};
        })()`})
		requireOK(t, err)
		type brand struct{ Brand, Version string }
		var page struct {
			UA, Platform            string
			Brands, FullVersionList []brand
		}
		requireOK(t, json.Unmarshal(result.Value, &page))
		var headers http.Header
		select {
		case headers = <-requests:
		default:
			t.Fatal("The fixture did not receive a document request.")
		}
		major, _, _ := strings.Cut(headless.Version, ".")
		if headers.Get("User-Agent") != page.UA || !strings.Contains(page.UA, " Chrome/"+headless.Version+" ") ||
			headers.Get("Sec-CH-UA") != fmt.Sprintf(`"Chromium";v="%s"`, major) ||
			page.Platform == "" || headers.Get("Sec-CH-UA-Platform") != fmt.Sprintf("%q", page.Platform) ||
			!slices.Equal(page.Brands, []brand{{"Chromium", major}}) ||
			!slices.Equal(page.FullVersionList, []brand{{"Chromium", headless.Version}}) {
			t.Fatalf("Inconsistent Chromium identity: page=%+v, hints=%q", page, headers.Get("Sec-CH-UA"))
		}
		for _, token := range []string{"HeadlessChrome", "Compozy", "Electron", "Google Chrome"} {
			if strings.Contains(page.UA, token) {
				t.Fatalf("Unexpected product token %q", token)
			}
		}
	})
	t.Run("Should allow the page to prevent editing and end hover outside the page", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		m, owner, _ := chromiumService(t)
		tab, err := m.Open(ctx, owner, OpenRequest{URL: browserForm(t)})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID}
		ticket, err := m.MintAttachTicket(
			ctx,
			human,
			AttachBinding{human.ProfileID, human.WorkspaceID, tab.TabID, AttachOperate},
		)
		requireOK(t, err)
		s, err := m.Attach(ctx, human, tab.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, s.Close(ctx)) }()
		send := func(raw string) { t.Helper(); requireOK(t, s.Handle(ctx, []byte(raw))) }
		eval := func(expr string) string {
			t.Helper()
			got, err := m.Evaluate(ctx, human, tab.TabID, EvaluateRequest{Expression: expr})
			requireOK(t, err)
			return string(got.Value)
		}
		send(`{"type":"take_control"}`)
		eval(
			`(()=>{const field=document.querySelector("#field");field.focus();field.value="abcd";field.setSelectionRange(4,4);return true})()`,
		)
		selectAll := func() {
			send(`{"type":"key","key":"a","code":"KeyA","action":"rawKeyDown","modifiers":4,"platform":"mac"}`)
			send(`{"type":"key","key":"a","code":"KeyA","action":"keyUp","modifiers":4,"platform":"mac"}`)
		}
		selectAll()
		send(`{"type":"key","key":"Backspace","code":"Backspace","action":"rawKeyDown"}`)
		send(`{"type":"key","key":"Backspace","code":"Backspace","action":"keyUp"}`)
		if got := eval(`document.querySelector("#field").value`); got != `""` {
			t.Fatalf("The field contains %s", got)
		}
		eval(`(()=>{const field=document.querySelector("#field");field.value="abcd";field.setSelectionRange(4,4);
 field.addEventListener("keydown",e=>{if(e.code==="KeyA"){e.preventDefault();field.dataset.used="yes"}},{once:true});return true})()`)
		selectAll()
		if got := eval(
			`(()=>{const field=document.querySelector("#field");return [field.dataset.used,field.selectionStart,field.selectionEnd]})()`,
		); got != `["yes",4,4]` {
			t.Fatalf("Canceled edit = %s", got)
		}
		eval(
			`(()=>{document.body.innerHTML='<style>#region{position:fixed;left:0;top:0;width:100px;height:100px}#menu{display:none}#region:hover #menu{display:block}</style><div id="region"><div id="menu">Menu</div></div>';return true})()`,
		)
		const menu = `getComputedStyle(document.querySelector("#menu")).display`
		send(`{"type":"mouse","action":"mouseMoved","x":30,"y":30}`)
		if got := eval(menu); got != `"block"` {
			t.Fatalf("Hover menu = %s", got)
		}
		send(`{"type":"mouse","action":"mouseMoved","left":true,"x":30,"y":30}`)
		if got := eval(menu); got != `"none"` {
			t.Fatalf("Menu after exit = %s", got)
		}
	})
	t.Run(
		"Should report exceptions and blocked CORS once and keep a missing image in network logs",
		func(t *testing.T) {
			t.Parallel()
			m, a, _ := chromiumService(t)
			remote := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }),
			)
			defer remote.Close()
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, "<title>Evidence</title>")
			}))
			defer site.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
			requireOK(t, err)
			events, stop, err := m.SubscribeBrowser(
				ctx,
				monitor.Spec{
					SessionID:    a.ID,
					WorkspaceID:  a.WorkspaceID,
					ProfileID:    a.ProfileID,
					BrowserTabID: tab.TabID,
					Until:        monitor.UntilConsoleError,
				},
			)
			requireOK(t, err)
			defer stop()
			_, err = m.Evaluate(
				ctx,
				a,
				tab.TabID,
				EvaluateRequest{Expression: `setTimeout(()=>{throw Error("timer")},0)`},
			)
			requireOK(t, err)
			select {
			case event := <-events:
				if event.Condition != monitor.UntilConsoleError {
					t.Fatal(event)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			stop()
			_, err = m.Evaluate(
				ctx,
				a,
				tab.TabID,
				EvaluateRequest{
					Expression: fmt.Sprintf(
						`void (Promise.reject(Error("rejected")),fetch(%q).catch(()=>{}),new Image().src="/missing")`,
						remote.URL,
					),
				},
			)
			requireOK(t, err)
			live, err := m.lookup(ctx, a, tab.TabID)
			requireOK(t, err)
			var counts map[string]int
			err = live.until(ctx, func() (bool, error) {
				logs, err := m.Logs(ctx, a, tab.TabID, LogsRequest{})
				if err != nil {
					return false, err
				}
				counts = map[string]int{}
				for _, e := range logs.Entries {
					if e.Level == eventError {
						counts[e.Source]++
					}
					if e.Kind == logNetwork && e.Status == 404 && strings.HasSuffix(e.URL, "/missing") {
						counts["missing"]++
					}
				}
				return counts["exception"] == 1 && counts["rejection"] == 1 && counts["security"] == 1 &&
					counts["missing"] == 1 &&
					len(counts) == 4, nil
			})
			if err != nil {
				t.Fatalf("Evidence counts = %v, error = %v", counts, err)
			}
		},
	)
	t.Run("Should return an actionable dialog reference only for a covered target", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(
				w,
				`<!doctype html><button id="buy">Buy</button><div role="dialog" aria-label="Preferences" style="position:fixed;inset:0;background:white" onclick="this.remove()">Settings</div>`,
			)
		}))
		defer site.Close()
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: actionClick, Selector: "#buy"})
		e, ok := errors.AsType[*Error](err)
		if !ok || e.Code != ErrorCodeStaleRef || e.Cause != "target_covered" || e.Cover == nil ||
			e.Cover.Role != "dialog" ||
			e.Cover.Name != "Preferences" {
			t.Fatal(err)
		}
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: actionClick, Ref: e.Cover.Ref})
		requireOK(t, err)
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: actionClick, Selector: "[role=dialog]"})
		if stale, ok := errors.AsType[*Error](err); !ok || stale.Code != ErrorCodeStaleRef || stale.Cover != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should click a page that gets no animation frame", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><script>requestAnimationFrame = () => 0</script>
				<button id="buy" onclick="this.dataset.clicked = 'yes'">Buy</button>`)
		}))
		defer site.Close()
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: actionClick, Selector: "#buy", TimeoutMS: 5000})
		requireOK(t, err)
		got, err := m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{
			Expression: `document.querySelector("#buy").dataset.clicked`,
		})
		requireOK(t, err)
		if string(got.Value) != `"yes"` {
			t.Fatalf("The button received no click: %s", got.Value)
		}
	})
	t.Run("Should open one background tab next to the source of each modified link click", func(t *testing.T) {
		t.Parallel()
		m, owner, _ := chromiumService(t)
		op := Actor{
			Kind:        ActorHuman,
			ID:          "operator",
			ProfileID:   owner.ProfileID,
			WorkspaceID: owner.WorkspaceID,
			IsOperator:  true,
		}
		var requests atomic.Int32
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			switch r.URL.Path {
			case "/":
				fmt.Fprint(w, `<!doctype html><style>body{margin:0}a,iframe{display:block;height:60px;border:0}</style>
					<a href="/normal">Normal</a><a href="/isolated" target="_blank" rel="noopener">No opener</a>
					<iframe src="/frame"></iframe>`)
			case "/frame":
				fmt.Fprint(
					w,
					`<!doctype html><body style="margin:0"><a style="display:block;height:60px" href="/inside">Frame</a>`,
				)
			case "/normal", "/isolated", "/inside":
				requests.Add(1)
				fmt.Fprint(w, "<title>Opened</title>")
			}
		}))
		defer site.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		source, err := m.Open(ctx, op, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		neighbor, err := m.Open(ctx, op, OpenRequest{Runtime: RuntimeHeadless})
		requireOK(t, err)
		binding := AttachBinding{op.ProfileID, op.WorkspaceID, source.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, op, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, op, source.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(t.Context())) }()
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireOK(
			t,
			stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"links","on_screen":true,"focused":true}`)),
		)
		requirePageTargets(ctx, t, stream.tab, 2)
		for index, path := range []string{"/normal", "/isolated", "/inside"} {
			for _, click := range []struct {
				button             string
				modifiers, buttons int
			}{{"left", 2, 1}, {"left", 4, 1}, {"middle", 0, 4}} {
				t.Logf("Click %s with %s and modifiers %d", path, click.button, click.modifiers)
				before := requests.Load()
				id := clickBackgroundLink(t, stream, 60*index+25, click.button, click.buttons, click.modifiers)
				child, err := m.Get(t.Context(), op, id)
				requireOK(t, err)
				if child.OpenerTabID != source.TabID || child.URL != site.URL+path {
					t.Fatalf("Unexpected opener %q or URL %q", child.OpenerTabID, child.URL)
				}
				requireGroupPositions(t, m, op, source.TabID, id, neighbor.TabID)
				requireOK(t, m.Close(t.Context(), op, id))
				requirePageTargets(t.Context(), t, stream.tab, 2)
				if count := requests.Load() - before; count != 1 {
					t.Fatalf("Got %d link requests, want one.", count)
				}
			}
		}
	})
	t.Run("Should keep a page open while it starts hundreds of requests at once", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		const total = 600
		var requests atomic.Int32
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/item" {
				requests.Add(1)
				return
			}
			fmt.Fprintf(w, `<!doctype html><script>
				const items = Array.from({length: %d}, (_, i) => fetch("/item?" + i));
				Promise.all(items).then(() => { document.body.dataset.done = "true"; });
				</script><body>`, total)
		}))
		defer site.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		_, err = m.Wait(ctx, a, tab.TabID, WaitRequest{Selector: "body[data-done]", TimeoutMS: 30_000})
		requireOK(t, err)
		if got := requests.Load(); got != total {
			t.Fatalf("The site received %d requests, want %d.", got, total)
		}
	})
	t.Run("Should list every story link in page order when a table layout exceeds the budget", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		const stories = 30
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><title>News</title><center><table><tr><td><table>`)
			for i := range stories {
				fmt.Fprintf(w, `<tr><td><span>%[1]d.</span></td><td><center><a href="/vote?%[1]d"><div title="upvote">
					</div></a></center></td><td><span><a href="/story?%[1]d">Story %02[1]d has a headline of usual length</a>
					<span>(<a href="/from?%[1]d"><span>example.org</span></a>)</span></span></td></tr>
					<tr><td colspan="2"></td><td><span><span>%[1]d points</span> by <a href="/user?%[1]d">author%[1]d</a>
					<span><a href="/item?%[1]d">3 hours ago</a></span> | <a href="/hide?%[1]d">hide</a> |
					<a href="/item?%[1]d">Comments %02[1]d</a></span></td></tr><tr style="height:5px"></tr>`, i)
			}
			fmt.Fprint(w, `</table></td></tr></table></center>`)
		}))
		defer site.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		snap, err := m.Snapshot(ctx, a, tab.TabID, SnapshotRequest{})
		requireOK(t, err)
		if !slices.Contains(snap.Omitted, "tree") {
			t.Fatalf("The fixture fits the budget with %d bytes.", len(snap.Tree))
		}
		rest := snap.Tree
		for i := range stories {
			for _, link := range []string{fmt.Sprintf(`link "Story %02d has`, i), fmt.Sprintf(`link "Comments %02d"`, i)} {
				_, after, found := strings.Cut(rest, link)
				if !found {
					t.Fatalf("Missing or misplaced %s in:\n%s", link, snap.Tree)
				}
				rest = after
			}
		}
		if !strings.Contains(snap.Tree, "29 points by author29") {
			t.Fatalf("The cut removed text that fits the budget:\n%s", snap.Tree)
		}
	})
	t.Run("Should copy selected form text without disclosing a password", func(t *testing.T) {
		t.Parallel()
		m, owner, _ := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><input id="secret" type="password" value="hidden">
				<textarea id="text">before selected after</textarea>
				<button id="ranges" onclick="copyRanges()">Copy</button>
				<button id="api" onclick="navigator.clipboard.writeText('é'.repeat(10240))">Copy text</button>
				<button id="editor" onclick="editorCopy()">Copy editor</button>
				<button id="limit" onclick="navigator.clipboard.writeText('x'.repeat(65537))">Too much</button>
				<script>
				function editorCopy() {
					document.addEventListener('copy', event => {
						event.preventDefault();
						event.clipboardData.setData('text/plain', 'editor value');
					}, { once: true });
					document.execCommand('copy');
				}
				function copyRanges() {
					document.querySelector('#secret').select();
					document.execCommand('copy');
					const field = document.querySelector('#text');
					field.focus();
					field.setSelectionRange(7, 15);
					document.execCommand('copy');
				}
				</script>`)
		}))
		defer site.Close()
		view, err := m.Open(ctx, owner, OpenRequest{URL: site.URL})
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "operator", ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID}
		binding := AttachBinding{human.ProfileID, human.WorkspaceID, view.TabID, AttachOperate}
		ticket, err := m.MintAttachTicket(ctx, human, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, human, view.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		defer func() { requireOK(t, stream.Close(ctx)) }()
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"take_control"}`)))
		requireOK(
			t,
			stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"copy","on_screen":true,"focused":true}`)),
		)
		nextStreamPicture(t, ctx, stream, false)
		click := func(selector string) {
			t.Helper()
			var point struct{ X, Y float64 }
			requireOK(t, stream.tab.read(ctx, `(() => {
		 const r = document.querySelector("#`+selector+`").getBoundingClientRect();
		 return {x:r.left+r.width/2,y:r.top+r.height/2};
		})()`, &point))
			for _, action := range []string{cdpMousePressed, cdpMouseReleased} {
				raw, encodeErr := json.Marshal(
					map[string]any{
						fieldType:    inputMouse,
						"action":     action,
						"button":     "left",
						"clickCount": 1,
						"x":          point.X,
						"y":          point.Y,
					},
				)
				requireOK(t, encodeErr)
				requireOK(t, stream.Handle(ctx, raw))
			}
		}
		expect := func(text string, code ErrorCode) {
			t.Helper()
			requireOK(t, stream.tab.until(ctx, func() (bool, error) {
				messages, err := stream.window.Flush(time.Now())
				for _, event := range messages {
					var msg struct {
						Type, Text string
						Code       ErrorCode
					}
					if json.Unmarshal(event.Data, &msg) == nil &&
						(msg.Type == clipboardEvent || msg.Type == eventError) {
						if msg.Text != text || msg.Code != code {
							t.Fatalf("Unexpected clipboard result: %d bytes, %s", len(msg.Text), msg.Code)
						}
						return true, nil
					}
				}
				return false, err
			}))
		}
		click("ranges")
		expect("selected", "")
		requireOK(
			t,
			stream.Handle(
				ctx,
				[]byte(`{"type":"key","key":"c","code":"KeyC","action":"rawKeyDown","modifiers":4,"platform":"mac"}`),
			),
		)
		requireOK(
			t,
			stream.Handle(
				ctx,
				[]byte(`{"type":"key","key":"c","code":"KeyC","action":"keyUp","modifiers":4,"platform":"mac"}`),
			),
		)
		expect("selected", "")
		click("editor")
		expect("editor value", "")
		// Headless Shell dismisses permission prompts. Permit plain text writes
		// only for this test page. The real mouse click must still reach the viewer.
		permission := map[string]any{
			"origin":     site.URL,
			"permission": map[string]string{fieldName: "clipboard-write"},
			"setting":    "granted",
		}
		requireOK(t, stream.tab.driver.Call(ctx, "", 0, "Browser.setPermission", permission, nil))
		click("api")
		expect(strings.Repeat("é", 10240), "")
		click("limit")
		expect("", ErrorCodeResultTooLarge)
	})
	t.Run("Should require human action only while a dialog interrupts the click", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, agent, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><button onclick="confirm('Continue?')">Continue</button>`)
		}))
		defer site.Close()
		view, err := m.Open(ctx, agent, OpenRequest{URL: site.URL})
		requireOK(t, err)
		click, err := m.Act(ctx, agent, view.TabID, ActRequest{Action: actionClick, Selector: "button"})
		requireOK(t, err)
		if !click.HumanActionRequired || !click.DialogPending || click.OK || click.PopupTabID != "" {
			t.Fatalf("Interrupted click = %+v", click)
		}
		current, err := m.Get(ctx, agent, view.TabID)
		requireOK(t, err)
		dialog := current.PendingDialog
		if dialog == nil {
			t.Fatal("The dialog is missing.")
		}
		answer, err := m.Act(ctx, agent, view.TabID, ActRequest{
			Action: actionDialog,
			Dialog: &DialogResponse{DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true},
		})
		requireOK(t, err)
		if answer.HumanActionRequired || answer.DialogPending || !answer.OK || answer.PopupTabID != "" {
			t.Fatalf("Dialog answer = %+v", answer)
		}
	})
	t.Run("Should report a popup blocked during load to each subsequent viewer", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		ctx = tracePopupClose(ctx, t)
		m, agent, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				fmt.Fprint(w, `<!doctype html><script>window.open("/coupon")</script>`)
			} else if r.URL.Path == "/coupon" {
				t.Error("The blocked popup sent a request.")
			}
		}))
		defer site.Close()
		view, err := m.Open(ctx, agent, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		tab, err := m.lookup(ctx, agent, view.TabID)
		requireOK(t, err)
		// Both viewers must arrive after the original event.
		requireOK(t, tab.until(ctx, func() (bool, error) {
			select {
			case id := <-tab.pendingPopup():
				if id != "" {
					t.Fatal("An unsolicited window received a tab ID.")
				}
				return true, nil
			default:
				return false, nil
			}
		}))
		requirePopupReplay(ctx, t, m, agent, view.TabID, site.URL+"/coupon")
	})
	t.Run("Should finish loading and waking a page with two popups and an iframe popup", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		ctx = tracePopupClose(ctx, t)
		m, agent, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/":
				fmt.Fprint(w, `<!doctype html><script>
					window.childrenOpened = [window.open("/one"), window.open("/two")];
				</script><iframe src="/frame"></iframe>`)
			case "/frame":
				fmt.Fprint(w, `<!doctype html><script>parent.childrenOpened.push(window.open("/three"))</script>`)
			case "/one", "/two", "/three":
				t.Errorf("A blocked popup requested %s.", r.URL.Path)
			}
		}))
		defer site.Close()
		view, err := m.Open(ctx, agent, OpenRequest{URL: site.URL, Runtime: RuntimeHeadless})
		requireOK(t, err)
		for load := range 2 {
			if load == 1 {
				requireOK(t, m.Sleep(ctx, agent, view.TabID))
				requireSleepingPage(t, m, agent, view.TabID)
				_, err = m.Get(ctx, agent, view.TabID)
				requireOK(t, err)
			}
			tab, err := m.lookup(ctx, agent, view.TabID)
			requireOK(t, err)
			requireOK(t, tab.until(ctx, func() (bool, error) {
				var closed bool
				err := tab.read(ctx, `document.readyState === "complete" && window.childrenOpened.length === 3 &&
					window.childrenOpened.every(child => !child || child.closed)`, &closed)
				return closed, err
			}))
		}
		requirePopupReplay(ctx, t, m, agent, view.TabID, site.URL+"/one", site.URL+"/two", site.URL+"/three")
	})
	t.Run("Should preserve the login popup and its opener only when a window shows the agent page", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/login" {
				fmt.Fprint(
					w,
					`<title>Login</title><script>window.opener.postMessage("Connected",location.origin)</script>`,
				)
				return
			}
			fmt.Fprint(w, `<title>Home</title><script>onmessage=e=>document.title=e.data</script>
				<button onclick="window.login = window.open('/login')">Log in</button>`)
		}))
		defer site.Close()
		view, err := m.Open(ctx, a, OpenRequest{URL: site.URL, Ephemeral: true})
		requireOK(t, err)
		neighbor, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		human := Actor{Kind: ActorHuman, ID: "viewer", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		binding := AttachBinding{a.ProfileID, a.WorkspaceID, view.TabID, AttachRead}
		ticket, err := m.MintAttachTicket(ctx, human, binding)
		requireOK(t, err)
		stream, err := m.Attach(ctx, human, view.TabID, ticket.Token, wire.NewFrameWindow(nil))
		requireOK(t, err)
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":false}`)))
		click := ActRequest{Action: actionClick, Selector: "button"}
		blocked, err := m.Act(ctx, a, view.TabID, click)
		requireOK(t, err)
		if !blocked.HumanActionRequired || blocked.PopupTabID != "" {
			t.Fatalf("The agent did not receive the blocked login result: %+v", blocked)
		}
		requireOK(t, tab.until(ctx, func() (bool, error) {
			var closed bool
			err := tab.read(ctx, "window.login === null || window.login?.closed === true", &closed)
			return closed, err
		}))
		requireBlockedPopups(t, stream.window, view.TabID, site.URL+"/login")
		requireOK(t, stream.Handle(ctx, []byte(`{"type":"on_screen","client_id":"web","on_screen":true}`)))
		action, err := m.Act(ctx, a, view.TabID, click)
		requireOK(t, err)
		var child string
		requireOK(t, tab.until(ctx, func() (bool, error) {
			list, err := m.List(ctx, a, ListRequest{})
			for _, entry := range list.Tabs {
				if entry.OpenerTabID == view.TabID && entry.BrowserProfile == view.BrowserProfile &&
					entry.URL == site.URL+"/login" {
					child = entry.TabID
				}
			}
			return len(list.Tabs) == 3 && child != "" && tab.snapshot().Title == "Connected", err
		}))
		if action.PopupTabID != child || !action.HumanActionRequired {
			t.Fatalf("Popup action = %+v, want child %s", action, child)
		}
		requireGroupPositions(t, m, a, view.TabID, child, neighbor.TabID)
		requireOK(t, stream.Close(ctx))
		requireOK(t, m.Close(ctx, a, view.TabID))
		_, err = m.Get(ctx, a, child)
		requireCloseReason(t, err, CloseByAgent)
	})
	t.Run("Should track the streamed match after scroll without exposing Find to the page", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx := t.Context()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if _, err := io.WriteString(
				w,
				`<body style="height:3000px"><p style="margin-top:80px">apple banana apple</p>
<div id="box" style="height:60px;overflow:auto"><p style="margin:20px 0 400px">cherry</p></div></body>`,
			); err != nil {
				t.Error(err)
			}
		}))
		defer site.Close()
		view, err := m.Open(ctx, agent, OpenRequest{URL: site.URL})
		requireOK(t, err)
		human := Actor{
			Kind:        ActorHuman,
			ID:          "operator",
			IsOperator:  true,
			ProfileID:   agent.ProfileID,
			WorkspaceID: agent.WorkspaceID,
		}
		tab, err := m.lookup(ctx, human, view.TabID)
		requireOK(t, err)
		window := wire.NewFrameWindow(nil)
		ticket, err := m.MintAttachTicket(
			ctx,
			human,
			AttachBinding{human.ProfileID, human.WorkspaceID, view.TabID, AttachOperate},
		)
		requireOK(t, err)
		viewer, err := tab.hub.Attach(ticket.Token, AttachOperate, window)
		requireOK(t, err)
		const bodyHTML = "document.body.innerHTML"
		var before, after string
		requireOK(t, tab.read(ctx, bodyHTML, &before))
		first, err := m.Find(ctx, human, view.TabID, FindRequest{Query: "apple"})
		requireOK(t, err)
		next, err := m.Find(ctx, human, view.TabID, FindRequest{Query: "apple"})
		requireOK(t, err)
		mark := next.Highlight
		if first.Highlight == nil || mark == nil || mark.ID == first.Highlight.ID || mark.X <= first.Highlight.X ||
			mark.Width <= 0 ||
			mark.Height <= 0 {
			t.Fatalf("Unexpected match positions: %+v, %+v", first.Highlight, mark)
		}
		var isolated bool
		requireOK(t, tab.read(ctx, `(scrollBy(0, 30), !("findCursor" in globalThis))`, &isolated))
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		moved := func(id string, match func(*FindHighlight) bool) {
			t.Helper()
			requireOK(t, tab.until(wait, func() (bool, error) {
				frames, err := window.Flush(time.Now())
				if err != nil {
					return false, err
				}
				for _, frame := range frames {
					var event struct {
						Type string
						FindResult
					}
					if err := json.Unmarshal(frame.Data, &event); err != nil {
						return false, err
					}
					pos := event.Highlight
					if event.Type == findResultEvent && pos != nil && pos.ID == id && match(pos) {
						return true, nil
					}
				}
				return false, nil
			}))
		}
		moved(mark.ID, func(pos *FindHighlight) bool { return pos.Y == mark.Y-30 })
		nested, err := m.Find(ctx, human, view.TabID, FindRequest{Query: "cherry"})
		requireOK(t, err)
		inner := nested.Highlight
		if inner == nil || inner.Height <= 0 {
			t.Fatalf("Unexpected nested match: %+v", inner)
		}
		// The scroll container hides the top of the match first, and then all of it.
		var scrolled bool
		requireOK(t, tab.read(ctx, `(document.getElementById("box").scrollTo(0, 30), true)`, &scrolled))
		moved(inner.ID, func(pos *FindHighlight) bool {
			return pos.Y > inner.Y-30 && pos.Height > 0 && pos.Height < inner.Height
		})
		requireOK(t, tab.read(ctx, `(document.getElementById("box").scrollTo(0, 200), true)`, &scrolled))
		moved(inner.ID, func(pos *FindHighlight) bool { return pos.Height == 0 })
		closed, err := m.Find(ctx, human, view.TabID, FindRequest{Direction: opClose})
		requireOK(t, err)
		requireOK(t, tab.read(ctx, bodyHTML, &after))
		if !isolated || before != after || closed.Highlight != nil {
			t.Fatal("Find exposed the cursor, changed the DOM or retained the match.")
		}
		requireOK(t, viewer.Disconnect(ctx))
	})
	t.Run("Should cycle through page matches without taking control", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx := t.Context()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<p>Alpha <b>beta</b> Alpha</p><p hidden>Alpha</p><span id="word">Keep</span>
				<script>getSelection().selectAllChildren(document.querySelector("#word"))</script>`)
		}))
		defer site.Close()
		view, err := m.Open(ctx, agent, OpenRequest{URL: site.URL})
		requireOK(t, err)
		human := Actor{
			Kind:        ActorHuman,
			ID:          "operator",
			IsOperator:  true,
			WorkspaceID: agent.WorkspaceID,
			ProfileID:   agent.ProfileID,
		}
		tab, err := m.lookup(ctx, agent, view.TabID)
		requireOK(t, err)
		for _, tc := range []struct {
			req          FindRequest
			count, index int
		}{
			{FindRequest{Query: "alpha"}, 2, 1},
			{FindRequest{Query: "alpha", Direction: "forward"}, 2, 2},
			{FindRequest{Query: "alpha", Direction: "reverse"}, 2, 1},
			{FindRequest{Query: "alpha beta"}, 1, 1},
			{FindRequest{Query: "absent"}, 0, 0},
			{FindRequest{Direction: "close"}, 0, 0},
		} {
			got, err := m.Find(ctx, human, view.TabID, tc.req)
			requireOK(t, err)
			if got.Count != tc.count || got.ActiveIndex != tc.index {
				t.Fatalf("Find = %+v, want %+v", got, tc)
			}
			var selection string
			requireOK(t, tab.read(ctx, "getSelection().toString()", &selection))
			if selection != "Keep" {
				t.Fatalf("Find changed the page selection to %q", selection)
			}
		}
		after, err := m.Get(ctx, human, view.TabID)
		requireOK(t, err)
		if after.Control.Owner != view.Control.Owner || after.Control.Epoch != view.Control.Epoch {
			t.Fatal("Find took control.")
		}
	})
	t.Run("Should guard a popup before its first request and keep the opener usable", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/denied" || r.URL.Path == "/blocked" {
				t.Error("The denied request reached the server.")
			}
			link := `<a target="_blank" href="/denied">Pay</a>`
			if r.URL.Path == "/next" {
				link = `<a id="same-tab" href="/blocked">Blocked link</a>`
			}
			if _, err := io.WriteString(w, "<title>Checkout</title>"+link); err != nil {
				t.Error(err)
			}
		}))
		defer site.Close()
		guarded := make(chan struct{}, 1)
		m.cfg.PreNavigate = func(_ context.Context, req NavigationRequest, _ bool) error {
			if req.URL == site.URL+"/blocked" {
				return navigationBlocked()
			}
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
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		_, err = m.Act(ctx, a, tab.TabID, ActRequest{Action: actionClick, Selector: "#same-tab"})
		requireOK(t, err)
		requireOK(t, live.until(ctx, func() (bool, error) {
			failure := live.snapshot().LoadError
			return failure != nil && failure.Code == loadBlocked, nil
		}))
		back, err := m.Navigate(ctx, a, tab.TabID, NavigateRequest{Direction: "back"})
		requireOK(t, err)
		after := live.snapshot()
		if back.URL != nav.URL || after.LoadError != nil || !after.CanGoBack {
			t.Fatalf("Back skipped the source of the blocked link: %+v", after)
		}
		_, err = m.Wait(ctx, a, tab.TabID, WaitRequest{Selector: "#same-tab"})
		requireOK(t, err)
	})
	t.Run("Should click visible targets by ref after scrolling and reject a covering label", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><style>
				body { margin:0; width:3200px; height:3000px }
				main { position:absolute; left:1740px; top:1840px; width:200px }
				button, label, #host { display:block; width:200px; height:44px }
				span { display:block; line-height:32px }
			</style><main>
				<button id="plain">Plain</button>
				<button id="nested"><span>Nested</span></button>
				<label for="check" id="label"><span>Choose</span></label><input type="checkbox" id="check">
				<div id="host"></div>
				<div style="position:relative"><button id="blocked">Blocked</button>
					<label for="blocked" style="position:absolute;inset:0">Cover</label></div>
			</main><script>
				document.querySelector("#host").attachShadow({mode:"closed"}).innerHTML =
					'<span style="display:block;height:44px">Inside</span>';
				window.clicks = [];
				for (const node of document.querySelectorAll("button,#host,label")) {
					node.onclick = () => clicks.push(node.id);
				}
			</script>`)
		}))
		defer site.Close()
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		id := tab.TabID
		_, err = m.Wait(ctx, a, id, WaitRequest{Selector: "#blocked", NetworkIdle: true})
		requireOK(t, err)
		zoom := 1.25
		_, err = m.Act(ctx, a, id, ActRequest{Action: actionSetAppearance, Zoom: &zoom})
		requireOK(t, err)
		_, err = m.Evaluate(ctx, a, id, EvaluateRequest{Expression: "scrollTo(1700, 1800)"})
		requireOK(t, err)
		snap, err := m.Snapshot(ctx, a, id, SnapshotRequest{})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, id)
		requireOK(t, err)
		plain := formRef(t, snap, "Plain")
		want, err := live.control.Refs().Resolve(a, plain)
		requireOK(t, err)
		picked, err := live.pickPoint(ctx, cursorPoint{140, 62})
		requireOK(t, err)
		if picked != want {
			t.Fatalf("Picked %v after scroll, want %v", picked, want)
		}
		for _, action := range []ActRequest{
			{Action: actionClick, Ref: plain},
			{Action: actionClick, Ref: formRef(t, snap, "Nested")},
			{Action: actionClick, Selector: "#label"},
			{Action: actionClick, Selector: "#host"},
		} {
			_, err := m.Act(ctx, a, id, action)
			if err != nil {
				t.Fatalf("Click ref %q selector %q: %v", action.Ref, action.Selector, err)
			}
		}
		_, err = m.Act(ctx, a, id, ActRequest{Action: actionClick, Selector: "#blocked"})
		requireCode(t, err, ErrorCodeStaleRef)
		got, err := m.Evaluate(ctx, a, id, EvaluateRequest{
			Expression: `[scrollX > 0, scrollY > 0, document.querySelector("#check").checked, ...clicks]`,
		})
		requireOK(t, err)
		if string(got.Value) != `[true,true,true,"plain","nested","label","host"]` {
			t.Fatalf("Unexpected scroll, checkbox or click results: %s", got.Value)
		}
	})
	t.Run("Should pick and click inside scrolled frames and reject an overlay in the parent", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				fmt.Fprintf(w, `<!doctype html><style>
					body { margin:0 }
					iframe { display:block; width:270px; height:120px; margin-left:40px; border:4px solid }
					#overlay { position:absolute; left:40px; top:128px; width:278px; height:128px }
				</style><body><script>onmessage = e => document.body.setAttribute("data-"+e.data, "")</script>
				<iframe src="/local"></iframe><iframe src="http://%s/remote"></iframe><div id="overlay" hidden></div>`,
					strings.Replace(r.Host, "127.0.0.1", "localhost", 1))
				return
			}
			name := "local"
			if r.URL.Path == "/remote" {
				name = "remote"
			}
			fmt.Fprintf(w, `<!doctype html><style>
				body { margin:0; height:1500px }
				section { position:absolute; top:700px; left:20px; height:70px; width:200px; overflow:auto }
				button { display:block; width:140px; height:40px; margin-top:360px }
			</style><section><button onclick="parent.postMessage(this.textContent, '*')">%s</button>
			<div style="height:90px"></div></section>
			<script>document.querySelector("section").scrollTop = 360; scrollTo(0, 680)</script>`, name)
		}))
		defer site.Close()
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		id := tab.TabID
		_, err = m.Wait(ctx, a, id, WaitRequest{Selector: "#overlay", NetworkIdle: true})
		requireOK(t, err)
		snap, err := m.Snapshot(ctx, a, id, SnapshotRequest{})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, id)
		requireOK(t, err)
		for i, name := range []string{"local", "remote"} {
			ref := formRef(t, snap, `button "`+name+`"`)
			want, err := live.control.Refs().Resolve(a, ref)
			requireOK(t, err)
			if (want.CDPSessionID != "") != (name == "remote") {
				t.Fatalf("Unexpected CDP session for the %s frame: %q", name, want.CDPSessionID)
			}
			x, y := 100.0, float64(i*128+44)
			nodes, err := live.pickNodes(ctx, MediaPick{X: &x, Y: &y})
			requireOK(t, err)
			if len(nodes) != 1 || nodes[0] != want {
				t.Fatalf("Picked %v in %s frame, want %v", nodes, name, want)
			}
			quad, err := live.mediaQuad(ctx, want.CDPSessionID, want.BackendNodeID)
			requireOK(t, err)
			if x < quad[0] || x > quad[4] || y < quad[1] || y > quad[5] {
				t.Fatalf("The %s annotation missed the pointer: %v", name, quad)
			}
			_, err = m.Act(ctx, a, id, ActRequest{Action: actionClick, Ref: ref})
			requireOK(t, err)
			_, err = m.Wait(ctx, a, id, WaitRequest{Selector: "body[data-" + name + "]"})
			requireOK(t, err)
		}
		_, err = m.Evaluate(
			ctx,
			a,
			id,
			EvaluateRequest{Expression: `document.querySelector("#overlay").hidden = false`},
		)
		requireOK(t, err)
		_, err = m.Act(ctx, a, id, ActRequest{Action: actionClick, Ref: formRef(t, snap, `button "remote"`)})
		requireCode(t, err, ErrorCodeStaleRef)
	})
	t.Run("Should isolate the frames of another site and give them the appearance of the page", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				fmt.Fprintf(w, `<!doctype html><body><script>
				onmessage = e => document.body.setAttribute("data-" + e.data, "")
				const embed = name => {
					const frame = document.createElement("iframe")
					frame.src = "http://%s/" + name
					document.body.append(frame)
				}
				embed("first")</script>`, strings.Replace(r.Host, "127.0.0.1", "localhost", 1))
				return
			}
			fmt.Fprintf(w, `<!doctype html><script>
			const dark = matchMedia("(prefers-color-scheme: dark)")
			const tell = () => parent.postMessage(%q + (dark.matches ? "-dark" : "-light"), "*")
			dark.onchange = tell
			tell()</script>`, strings.TrimPrefix(r.URL.Path, "/"))
		}))
		defer site.Close()
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		appearance := func(scheme, frame string) {
			t.Helper()
			_, err := m.Act(ctx, a, tab.TabID, ActRequest{Action: actionSetAppearance, ColorScheme: scheme})
			requireOK(t, err)
			_, err = m.Wait(ctx, a, tab.TabID, WaitRequest{Selector: "body[data-" + frame + "-" + scheme + "]"})
			requireOK(t, err)
		}
		appearance("dark", "first")
		_, err = m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{Expression: `embed("second")`})
		requireOK(t, err)
		appearance("dark", "second")
		appearance("light", "second")
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		live.mu.Lock()
		defer live.mu.Unlock()
		if len(live.frames) != 3 {
			t.Fatalf("The page and its two frames have %d sessions.", len(live.frames))
		}
	})
	t.Run("Should keep a page with workers open and guard the requests of its workers", func(t *testing.T) {
		t.Parallel()
		const script = `const probe = name => Promise.all(["/allowed", "/denied"].map(path =>
			fetch(path + "?" + name).then(r => r.ok, () => false))).then(r => r.join())
		const kind = self.constructor.name
		if (kind === "SharedWorkerGlobalScope") onconnect = e => probe("shared").then(r => e.ports[0].postMessage(r))
		else if (kind === "ServiceWorkerGlobalScope")
			onmessage = e => e.waitUntil(probe("service").then(r => e.ports[0].postMessage(r)))
		else probe("dedicated").then(r => postMessage(r))`
		var mu sync.Mutex
		passed := make(map[string]bool)
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/worker.js":
				w.Header().Set("Content-Type", "text/javascript")
				fmt.Fprint(w, script)
			case "/denied":
				mu.Lock()
				passed[r.URL.RawQuery] = true
				mu.Unlock()
			case "/":
				fmt.Fprint(w, `<!doctype html><title>Workers</title><body><script>
				const got = {}
				const answer = (name, value) => {
					got[name] = value
					if (Object.keys(got).length === 3) document.body.append(document.createElement("output"))
				}
				new Worker("/worker.js").onmessage = e => answer("dedicated", e.data)
				new SharedWorker("/worker.js").port.onmessage = e => answer("shared", e.data)
				navigator.serviceWorker.register("/worker.js").then(async () => {
					const channel = new MessageChannel()
					channel.port1.onmessage = e => answer("service", e.data)
					const { active } = await navigator.serviceWorker.ready
					active.postMessage("probe", [channel.port2])
				})</script>`)
			}
		}))
		defer site.Close()
		m, a, _ := chromiumService(t)
		m.cfg.PreNavigate = func(_ context.Context, req NavigationRequest, _ bool) error {
			if strings.Contains(req.URL, "/denied") {
				return navigationBlocked()
			}
			return nil
		}
		ctx := t.Context()
		tab, err := m.Open(ctx, a, OpenRequest{URL: site.URL})
		requireOK(t, err)
		_, err = m.Wait(ctx, a, tab.TabID, WaitRequest{Selector: "output", TimeoutMS: 30000})
		requireOK(t, err)
		result, err := m.Evaluate(ctx, a, tab.TabID, EvaluateRequest{Expression: `[got.dedicated, got.service]`})
		requireOK(t, err)
		if string(result.Value) != `["true,false","true,false"]` {
			t.Fatalf("Worker answers = %s", result.Value)
		}
		mu.Lock()
		defer mu.Unlock()
		// The page session does not attach a shared worker, so this page cannot hold its requests.
		if passed["dedicated"] || passed["service"] {
			t.Fatalf("A denied worker request reached the server: %v", passed)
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

func clickBackgroundLink(t *testing.T, stream *Stream, y int, button string, buttons, modifiers int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, action := range []string{cdpMousePressed, cdpMouseReleased} {
		data, err := json.Marshal(map[string]any{
			fieldType: inputMouse, "action": action, "button": button, "buttons": buttons,
			"clickCount": 1, fieldModifiers: modifiers, "x": 30, "y": y,
		})
		requireOK(t, err)
		requireOK(t, stream.Handle(ctx, data))
		buttons = 0
	}
	var id string
	requireOK(t, stream.tab.until(ctx, func() (bool, error) {
		messages, err := stream.window.Flush(time.Now())
		for _, event := range messages {
			var msg struct {
				Type       string
				TabID      string `json:"tab_id"`
				ClientID   string `json:"client_id"`
				Foreground *bool
			}
			if json.Unmarshal(event.Data, &msg) != nil || msg.Type != "popup" {
				continue
			}
			if msg.ClientID != "links" || msg.TabID == "" || msg.Foreground == nil || *msg.Foreground {
				t.Fatalf("Unexpected background tab notice: %+v", msg)
			}
			id = msg.TabID
			return true, nil
		}
		return false, err
	}))
	return id
}

func requirePageTargets(ctx context.Context, t *testing.T, tab *liveTab, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var got int
	err := tab.until(ctx, func() (bool, error) {
		var result struct{ TargetInfos []struct{} }
		filter := map[string]any{"filter": []map[string]string{{"type": "page"}}}
		err := tab.driver.Call(ctx, "", 0, "Target.getTargets", filter, &result)
		got = len(result.TargetInfos)
		return got == want, err
	})
	if err != nil {
		t.Fatalf("Got %d Chromium pages, want %d: %v", got, want, err)
	}
}

func tracePopupClose(ctx context.Context, t *testing.T) context.Context {
	t.Helper()
	started := time.Now()
	var mu sync.Mutex
	var commands []string
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		t.Log("Popup close commands:", strings.Join(commands, "\n"))
	})
	return headless.WithCloseTrace(ctx, func(sid, method string, start bool, err error) {
		mu.Lock()
		defer mu.Unlock()
		status := "end ok"
		switch {
		case start:
			status = "start"
		case err != nil:
			status = "end error " + pageFailure(err)
		}
		commands = append(commands, fmt.Sprintf("%s %s %s %s", time.Since(started), sid, method, status))
	})
}

func requirePopupReplay(ctx context.Context, t *testing.T, m *Manager, agent Actor, id string, urls ...string) {
	t.Helper()
	human := Actor{Kind: ActorHuman, ID: "operator", ProfileID: agent.ProfileID, WorkspaceID: agent.WorkspaceID}
	for _, mode := range []string{AttachRead, AttachOperate} {
		binding := AttachBinding{human.ProfileID, human.WorkspaceID, id, mode}
		ticket, err := m.MintAttachTicket(ctx, human, binding)
		requireOK(t, err)
		window := wire.NewFrameWindow(nil)
		stream, err := m.Attach(ctx, human, id, ticket.Token, window)
		requireOK(t, err)
		requireBlockedPopups(t, window, id, urls...)
		requireOK(t, stream.Close(ctx))
	}
	page, err := m.List(ctx, agent, ListRequest{})
	requireOK(t, err)
	if page.Total != 1 {
		t.Fatal("A blocked popup opened a tab.")
	}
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
	t.Run("Should keep an alert through takeover and release held input after the answer", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		operator := Actor{Kind: ActorHuman, ID: "operator", ProfileID: agent.ProfileID, WorkspaceID: agent.WorkspaceID}
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><script>window.effects = []</script>
				<button id="click" onclick="alert('click')">Click</button>
				<button id="key" onkeydown="alert('key')" onkeyup="effects.push('keyUp')">Key</button>
				<button id="down" onmousedown="alert('down')" onmouseup="effects.push('mouseUp')">Press</button>
				<button id="next" onclick="effects.push('next')">Next</button>`)
		}))
		defer site.Close()
		tab, err := m.Open(ctx, agent, OpenRequest{URL: site.URL})
		requireOK(t, err)
		open := func(actor Actor, request ActRequest) Dialog {
			t.Helper()
			result, err := m.Act(ctx, actor, tab.TabID, request)
			requireOK(t, err)
			view, err := m.Get(ctx, actor, tab.TabID)
			requireOK(t, err)
			if result.OK || !result.DialogPending || !result.HumanActionRequired || view.PendingDialog == nil {
				t.Fatalf("Interrupted %s = %+v, dialog = %+v", request.Action, result, view.PendingDialog)
			}
			return *view.PendingDialog
		}
		answer := func(actor Actor, dialog Dialog) {
			t.Helper()
			control, err := m.SetControl(ctx, actor, tab.TabID, ControlTake)
			requireOK(t, err)
			view, err := m.Get(ctx, actor, tab.TabID)
			requireOK(t, err)
			if control.Draining || control.Owner != actor.OwnerKey() || view.PendingDialog == nil ||
				*view.PendingDialog != dialog {
				t.Fatalf("Control and alert after takeover = %+v, %+v", control, view.PendingDialog)
			}
			result, err := m.Act(ctx, actor, tab.TabID, ActRequest{
				Action: actionDialog,
				Dialog: &DialogResponse{DialogID: dialog.DialogID, DocumentGen: dialog.DocumentGen, Accept: true},
			})
			requireOK(t, err)
			if !result.OK || result.DialogPending {
				t.Fatalf("Answer from %s = %+v", actor.Kind, result)
			}
		}

		requireDialog := func(err error) {
			t.Helper()
			requireCode(t, err, ErrorCodeInvalidRequest)
			if problem, ok := errors.AsType[*Error](err); !ok || problem.HeldBy != actionDialog {
				t.Fatalf("Missing dialog reason in %+v", err)
			}
		}
		_, err = m.Evaluate(ctx, agent, tab.TabID, EvaluateRequest{Expression: `alert("script"); true`})
		requireDialog(err)
		view, err := m.Get(ctx, agent, tab.TabID)
		requireOK(t, err)
		if view.PendingDialog == nil || view.PendingDialog.Message != "script" {
			t.Fatalf("Script dialog = %+v", view.PendingDialog)
		}
		_, err = m.Evaluate(ctx, agent, tab.TabID, EvaluateRequest{Expression: `effects.push("late")`})
		requireDialog(err)
		_, err = m.Snapshot(ctx, agent, tab.TabID, SnapshotRequest{})
		requireDialog(err)
		_, err = m.Wait(ctx, agent, tab.TabID, WaitRequest{Text: "Next"})
		requireDialog(err)
		answer(operator, *view.PendingDialog)
		_, err = m.Act(ctx, operator, tab.TabID, ActRequest{Action: actionClick, Selector: "#next"})
		requireOK(t, err)
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlRelease)
		requireOK(t, err)

		dialog := open(agent, ActRequest{Action: actionClick, Selector: "#click"})
		answer(operator, dialog)
		_, err = m.Act(ctx, operator, tab.TabID, ActRequest{Action: actionClick, Selector: "#next"})
		requireOK(t, err)

		dialog = open(operator, ActRequest{Action: actionPress, Selector: "#key", Key: "Enter"})
		_, err = m.SetControl(ctx, operator, tab.TabID, ControlRelease)
		requireOK(t, err)
		answer(agent, dialog)

		dialog = open(agent, ActRequest{Action: actionClick, Selector: "#down"})
		requireOK(t, m.SessionStopped(ctx, agent.ID))
		answer(operator, dialog)
		got, err := m.Evaluate(ctx, operator, tab.TabID, EvaluateRequest{Expression: "window.effects"})
		requireOK(t, err)
		if string(got.Value) != `["next","next","keyUp","mouseUp"]` {
			t.Fatalf("Input after the alerts = %s", got.Value)
		}
	})
	t.Run("Should reject late references and gate input after a timed out drain", func(t *testing.T) { // IT-012
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			p := &stalledServicePage{generation: 1, held: true}
			m := NewService(
				&ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return p, nil }},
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

func requireResolvedHomes(t *testing.T, m *Manager, s SessionScope) {
	t.Helper()
	unresolved, err := m.ReconcileBrowserHomes(t.Context(), s)
	requireOK(t, err)
	if len(unresolved) != 0 {
		t.Fatal(unresolved)
	}
}

func TestPagePositionChromium(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the first streamed page at index zero before and after sleep", func(t *testing.T) {
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if _, err := io.WriteString(w, "<title>First</title>"); err != nil {
				t.Error(err)
			}
		}))
		defer site.Close()
		address := site.URL + "/first"
		opened, err := m.Open(ctx, a, OpenRequest{Runtime: RuntimeHeadless, URL: address})
		requireOK(t, err)
		check := func(view *TabSnapshot) {
			t.Helper()
			row, err := db.GetBrowserTab(ctx, a.ProfileID, view.TabID)
			requireOK(t, err)
			position := decodePosition(row.PositionJSON, address)
			if view.CanGoBack || view.URL != address || position == nil || len(position.Entries) != 1 {
				t.Fatalf("First page = %+v, saved position = %s", view, row.PositionJSON)
			}
			_, err = m.Navigate(ctx, a, view.TabID, NavigateRequest{Direction: "back"})
			requireCode(t, err, ErrorCodeInvalidRequest)
		}
		check(&opened)
		_, err = m.SetControl(ctx, a, opened.TabID, ControlRelease)
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, a, opened.TabID))
		requireSleepingPage(t, m, a, opened.TabID)
		restored, err := m.Get(ctx, a, opened.TabID)
		requireOK(t, err)
		check(&restored)
	})
	t.Run("Should reload a streamed form result with GET and preserve the next GET position", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		var posts, gets atomic.Int32
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if r.URL.Path == "/saved" {
				switch r.Method {
				case http.MethodPost:
					posts.Add(1)
				case http.MethodGet:
					if r.ContentLength == 0 {
						gets.Add(1)
					}
				}
			}
			if _, err := fmt.Fprint(w, `<!doctype html><style>body{height:3000px}</style>
				<form method="post" action="/saved"><input name="note" value="milk"><button>Save</button></form>`); err != nil {
				t.Error(err)
			}
		}))
		defer site.Close()
		v, err := m.Open(ctx, a, OpenRequest{URL: site.URL + "/form", Runtime: RuntimeHeadless})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, v.TabID)
		requireOK(t, err)
		_, err = m.Act(ctx, a, v.TabID, ActRequest{Action: actionClick, Selector: "button"})
		requireOK(t, err)
		requireOK(t, tab.until(ctx, func() (bool, error) {
			got := tab.snapshot()
			return got.URL == site.URL+"/saved" && !got.Loading, nil
		}))
		reload := func(count int32) {
			t.Helper()
			got, err := m.Navigate(ctx, a, v.TabID, NavigateRequest{Reload: true})
			requireOK(t, err)
			if got.LoadError != "" || got.URL != site.URL+"/saved" || posts.Load() != 1 || gets.Load() != count {
				t.Fatalf("Reload = %+v, POST = %d, GET = %d", got, posts.Load(), gets.Load())
			}
		}
		reload(1)
		before := tab.savedPosition()
		var y int
		requireOK(t, tab.read(ctx, "(scrollTo(0,800),scrollY)", &y))
		reload(2)
		requireOK(t, tab.read(ctx, "scrollY", &y))
		after := tab.savedPosition()
		if before == nil || after == nil || before.Index != after.Index ||
			len(before.Entries) != len(after.Entries) || y != 800 {
			t.Fatalf("GET reload changed the position: before=%+v after=%+v scroll=%d", before, after, y)
		}
	})
	t.Run("Should restore scroll and navigate both saved ranges without a form submission", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		var posts atomic.Int32
		var short atomic.Bool
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				posts.Add(1)
			}
			if !short.Load() {
				fmt.Fprint(w, "<style>body{height:3000px}</style>")
			}
			fmt.Fprint(w, `<form method="post" action="/three"><button>Submit</button></form>`)
		}))
		defer site.Close()
		v, err := m.Open(ctx, a, OpenRequest{URL: site.URL + "/one"})
		requireOK(t, err)
		_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: site.URL + "/two"})
		requireOK(t, err)
		_, err = m.Act(ctx, a, v.TabID, ActRequest{Action: actionClick, Selector: "button"})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, v.TabID)
		requireOK(t, err)
		requireOK(
			t,
			tab.until(
				ctx,
				func() (bool, error) { got := tab.snapshot(); return got.URL == site.URL+"/three" && !got.Loading, nil },
			),
		)
		var y int
		requireOK(t, tab.read(ctx, "(scrollTo(0,800),scrollY)", &y))
		_, err = m.SetControl(ctx, a, v.TabID, ControlRelease)
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, a, v.TabID))
		requireSleepingPage(t, m, a, v.TabID)
		_, err = m.Get(ctx, a, v.TabID)
		requireOK(t, err)
		tab, err = m.lookup(ctx, a, v.TabID)
		requireOK(t, err)
		requireOK(t, tab.read(ctx, "scrollY", &y))
		if y < 795 || y > 805 || posts.Load() != 1 {
			t.Fatalf("Scroll=%d, submissions=%d", y, posts.Load())
		}
		for i, path := range []string{"/two", "/one", "/two", "/three"} {
			direction := "back"
			if i >= 2 {
				direction = directionForward
			}
			got, err := m.Navigate(ctx, a, v.TabID, NavigateRequest{Direction: direction})
			if err != nil {
				t.Fatalf("History step %d (%s to %s): %v, position = %+v", i, direction, path, err, tab.savedPosition())
			}
			if got.LoadError != "" || got.URL != site.URL+path || posts.Load() != 1 {
				t.Fatalf("History step %d = %+v", i, got)
			}
		}
		requireOK(t, tab.read(ctx, "(scrollTo(0,800),scrollY)", &y))
		_, err = m.SetControl(ctx, a, v.TabID, ControlRelease)
		requireOK(t, err)
		requireOK(t, m.Sleep(ctx, a, v.TabID))
		short.Store(true)
		_, err = m.Get(ctx, a, v.TabID)
		requireOK(t, err)
		tab, err = m.lookup(ctx, a, v.TabID)
		requireOK(t, err)
		requireOK(t, tab.read(ctx, "scrollY", &y))
		if y != 0 {
			t.Fatalf("Short page scroll = %d", y)
		}
	})
}

func TestLocalServerNavigation(t *testing.T) {
	t.Run("Should retry the refused port once and stop after the page loads", func(t *testing.T) {
		t.Parallel()
		m, a, _ := chromiumService(t)
		ctx := t.Context()
		fixture := httptest.NewServer(http.NotFoundHandler())
		fixture.Close()
		tab, err := m.Open(ctx, a, OpenRequest{URL: fixture.URL + "/start"})
		requireOK(t, err)
		if tab.WaitingForServer == nil {
			t.Fatalf("no wait: %+v", tab)
		}
		var loads atomic.Int32
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/start" {
				loads.Add(1)
			}
			fmt.Fprint(w, "Server recovered")
		}))
		requireOK(t, server.Listener.Close())
		server.Listener, err = net.Listen("tcp", tab.WaitingForServer.Address)
		requireOK(t, err)
		server.Start()
		defer server.Close()
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		requireOK(
			t,
			live.until(
				deadline,
				func() (bool, error) { return live.snapshot().LoadError == nil && !live.snapshot().Loading, nil },
			),
		)
		view, err := m.Get(ctx, a, tab.TabID)
		requireOK(t, err)
		if view.WaitingForServer != nil || view.LoadError != nil {
			t.Fatalf("retry: %+v", view)
		}
		if view.Control.Owner != Unclaimed {
			t.Fatalf("The server retry gave control to %s.", view.Control.Owner)
		}
		_, err = m.SetControl(ctx, a, tab.TabID, ControlTake)
		requireOK(t, err)
		_, err = m.Navigate(ctx, a, tab.TabID, NavigateRequest{Direction: "stop", NavigationID: view.NavigationID})
		requireOK(t, err)
		if loads.Load() != 1 {
			t.Fatalf("loads=%d", loads.Load())
		}
	})
	t.Run("Should read a fresh leaf before saving and using an Incognito exception", func(t *testing.T) {
		t.Parallel()
		m, agent, _ := chromiumService(t)
		ctx := t.Context()
		op := Actor{
			ID:          "operator",
			Kind:        ActorHuman,
			IsOperator:  true,
			ProfileID:   agent.ProfileID,
			WorkspaceID: agent.WorkspaceID,
		}
		sample := httptest.NewTLSServer(http.NotFoundHandler())
		first := sample.TLS.Certificates[0]
		leaf := *sample.Certificate()
		sample.Close()
		second := first
		leaf.SerialNumber = big.NewInt(123456)
		der, err := x509.CreateCertificate(rand.Reader, &leaf, &leaf, leaf.PublicKey, first.PrivateKey)
		requireOK(t, err)
		second.Certificate = [][]byte{der}
		second.Leaf = nil
		var active atomic.Pointer[tls.Certificate]
		active.Store(&first)
		site := httptest.NewUnstartedServer(
			http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "Local certificate accepted") },
			),
		)
		site.TLS = &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
				return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*active.Load()}}, nil
			},
		}
		site.StartTLS()
		defer site.Close()
		u, err := url.Parse(site.URL)
		requireOK(t, err)
		point, ok := loopbackEndpoint(u)
		if !ok {
			t.Fatal("missing endpoint")
		}
		original := point.readCertificate(ctx)
		if !original.Trustable {
			t.Fatal("missing leaf")
		}
		open := func() TabSnapshot {
			t.Helper()
			v, err := m.Open(ctx, agent, OpenRequest{Ephemeral: true, Runtime: RuntimeHeadless, URL: site.URL + "/"})
			requireOK(t, err)
			if v.LoadError == nil || v.LoadError.Certificate == nil || v.LoadError.Certificate.ChallengeID == "" ||
				v.LoadError.Certificate.Fingerprint != original.Fingerprint {
				t.Fatalf("challenge = %+v", v.LoadError)
			}
			return v
		}
		tab := open()
		live, err := m.lookup(ctx, op, tab.TabID)
		requireOK(t, err)
		requireOK(t, live.control.Take(ctx, agent))
		requireOK(t, live.control.Release(ctx, agent))
		body, err := json.Marshal(TrustCertificateRequest{ChallengeID: tab.LoadError.Certificate.ChallengeID})
		requireOK(t, err)
		if _, err = m.Execute(
			ctx,
			agent,
			"certificate-trust",
			tab.TabID,
			body,
		); !errors.Is(
			err,
			&Error{Code: ErrorCodeOperatorOnly},
		) {
			t.Fatal(err)
		}
		active.Store(&second)
		if _, err = m.Execute(
			ctx,
			op,
			"certificate-trust",
			tab.TabID,
			body,
		); !errors.Is(
			err,
			&Error{Code: ErrorCodeControlLost},
		) {
			t.Fatalf("changed certificate = %v", err)
		}
		changed, err := m.Get(ctx, op, tab.TabID)
		requireOK(t, err)
		if changed.LoadError == nil || changed.LoadError.Certificate == nil ||
			changed.LoadError.Certificate.ChallengeID == "" ||
			changed.LoadError.Certificate.ChallengeID == tab.LoadError.Certificate.ChallengeID ||
			changed.LoadError.Certificate.Fingerprint != point.readCertificate(ctx).Fingerprint {
			t.Fatalf("The card did not show the replacement certificate: %+v", changed.LoadError)
		}
		active.Store(&first)
		_, err = m.Execute(ctx, op, "certificate-trust", tab.TabID, body)
		requireCode(t, err, ErrorCodeControlLost)
		_, err = m.Navigate(ctx, op, tab.TabID, NavigateRequest{URL: site.URL + "/"})
		requireOK(t, err)
		restored, err := m.Get(ctx, op, tab.TabID)
		requireOK(t, err)
		if restored.LoadError == nil || restored.LoadError.Certificate == nil ||
			restored.LoadError.Certificate.Fingerprint != original.Fingerprint ||
			restored.LoadError.Certificate.ChallengeID == "" ||
			restored.LoadError.Certificate.ChallengeID == tab.LoadError.Certificate.ChallengeID {
			t.Fatalf("The original certificate did not get a fresh challenge: %+v", restored.LoadError)
		}
		body, err = json.Marshal(TrustCertificateRequest{ChallengeID: restored.LoadError.Certificate.ChallengeID})
		requireOK(t, err)
		_, err = m.Execute(ctx, op, "certificate-trust", tab.TabID, body)
		requireOK(t, err)
		ready, err := m.Wait(ctx, op, tab.TabID, WaitRequest{Text: "Local certificate accepted", TimeoutMS: 5000})
		requireOK(t, err)
		if !ready.Matched {
			t.Fatal(ready)
		}
		if owner := live.control.Observe().Owner; owner != Unclaimed {
			t.Fatalf("The certificate retry gave control to %s.", owner)
		}
		active.Store(&second)
		if live.inspectCertificate(ctx, site.URL+"/", tab.LoadError.Code, "", 0, 0) {
			t.Fatal("accepted a new leaf")
		}
		requireOK(t, m.Close(ctx, op, tab.TabID))
		active.Store(&first)
		next := open()
		if next.LoadError.Certificate.ChallengeID == tab.LoadError.Certificate.ChallengeID {
			t.Fatal("challenge survived close")
		}
		v6, err := net.Listen("tcp6", net.JoinHostPort("::1", u.Port()))
		if err != nil {
			t.Log("IPv6 listener unavailable", err)
			return
		}
		other := httptest.NewUnstartedServer(http.NotFoundHandler())
		requireOK(t, other.Listener.Close())
		other.Listener = v6
		other.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{second}}
		other.StartTLS()
		defer other.Close()
		u.Host = net.JoinHostPort("localhost", u.Port())
		pair, _ := loopbackEndpoint(u)
		if pair.readCertificate(ctx).Trustable {
			t.Fatal("accepted different certificates across address families")
		}
		other.Close()
		if got := pair.readCertificate(ctx); got.Fingerprint != original.Fingerprint {
			t.Fatal(got)
		}
	})
}
