package core_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

type discardFlushWriter struct {
	writes  int
	flushes int
}

func (w *discardFlushWriter) Write(p []byte) (int, error) {
	w.writes++
	return len(p), nil
}

func (w *discardFlushWriter) Flush() {
	w.flushes++
}

type recordingFlushWriter struct {
	buf     bytes.Buffer
	writes  int
	flushes int
}

func (w *recordingFlushWriter) Write(p []byte) (int, error) {
	w.writes++
	return w.buf.Write(p)
}

func (w *recordingFlushWriter) Flush() {
	w.flushes++
}

type benchAccountService struct {
	core.AccountService
	lifetime      context.Context
	lifetimeCalls atomic.Int64
}

func (s *benchAccountService) Status() account.Installation {
	return account.Installation{State: account.SignedIn, Gate: account.GateEnforced}
}

func (s *benchAccountService) OperatorLifetime() context.Context {
	s.lifetimeCalls.Add(1)
	return s.lifetime
}

func (s *benchAccountService) AdmitNewWork() error {
	return nil
}

type benchResponseWriter struct {
	header http.Header
	code   int
}

func (w *benchResponseWriter) Header() http.Header         { return w.header }
func (w *benchResponseWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *benchResponseWriter) WriteHeader(code int)        { w.code = code }

// Invariant: WriteSSERaw, WriteSSE, and WriteSSEComment coalesce each frame into one
// writer.Write call while preserving exact SSE wire framing.
// Owning layer: internal/api/core SSE writer.
func TestWriteSSERawCoalescedFrame(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should emit exact wire frames in one write for raw, JSON, empty, large, and comment payloads",
		func(t *testing.T) {
			t.Parallel()

			w := &recordingFlushWriter{}
			if err := core.WriteSSERaw(w, "42", `{"ok":true}`, "agent_message"); err != nil {
				t.Fatalf("WriteSSERaw() error = %v", err)
			}
			if got, want := w.buf.String(), "id: 42\nevent: agent_message\ndata: {\"ok\":true}\n\n"; got != want {
				t.Fatalf("WriteSSERaw() = %q, want %q", got, want)
			}
			if w.writes != 1 || w.flushes != 1 {
				t.Fatalf("WriteSSERaw() writes=%d flushes=%d, want 1/1", w.writes, w.flushes)
			}

			w = &recordingFlushWriter{}
			if err := core.WriteSSERaw(w, "", ""); err != nil {
				t.Fatalf("WriteSSERaw(empty) error = %v", err)
			}
			if got, want := w.buf.String(), "data: null\n\n"; got != want {
				t.Fatalf("WriteSSERaw(empty) = %q, want %q", got, want)
			}
			if w.writes != 1 {
				t.Fatalf("WriteSSERaw(empty) writes=%d, want 1", w.writes)
			}

			large := strings.Repeat("x", 2048)
			w = &recordingFlushWriter{}
			if err := core.WriteSSERaw(w, "big", large, "chunk"); err != nil {
				t.Fatalf("WriteSSERaw(large) error = %v", err)
			}
			if w.writes != 1 || !strings.Contains(w.buf.String(), large) {
				t.Fatalf("WriteSSERaw(large) writes=%d len=%d", w.writes, w.buf.Len())
			}

			w = &recordingFlushWriter{}
			if err := core.WriteSSEComment(w, "keepalive"); err != nil {
				t.Fatalf("WriteSSEComment() error = %v", err)
			}
			if got, want := w.buf.String(), ": keepalive\n\n"; got != want {
				t.Fatalf("WriteSSEComment() = %q, want %q", got, want)
			}
			if w.writes != 1 || w.flushes != 1 {
				t.Fatalf("WriteSSEComment() writes=%d flushes=%d, want 1/1", w.writes, w.flushes)
			}
		},
	)
}

// Invariant: StreamLogs skips Observer.QueryEvents whenever EventSequenceHead has not advanced
// past scan, and queries promptly once the head advances.
// Owning layer: internal/api/core logs_stream.
func TestStreamLogsSkipsQueryEventsWhenHeadUnchanged(t *testing.T) {
	t.Parallel()

	t.Run("Should avoid QueryEvents on idle polls and emit once head advances", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		var headCalls atomic.Int64
		var queryCalls atomic.Int64
		observer := testutil.StubObserver{
			EventSequenceHeadFn: func(context.Context) (int64, error) {
				call := headCalls.Add(1)
				// Initial read (1) and first poll tick (2) stay at head 10; poll tick 3 advances to 11.
				if call <= 2 {
					return 10, nil
				}
				return 11, nil
			},
			QueryEventsFn: func(_ context.Context, query store.EventSummaryQuery) ([]store.EventSummary, error) {
				queryCalls.Add(1)
				if query.AfterSequence != 10 {
					t.Fatalf("QueryEvents() AfterSequence = %d, want 10", query.AfterSequence)
				}
				close(done)
				return []store.EventSummary{{
					ID:        "evt-11",
					Sequence:  11,
					Type:      "session.updated",
					Timestamp: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
				}}, nil
			},
		}
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, observer, testutil.StubWorkspaceService{})
		fixture.Handlers.SetStreamDone(done)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/logs/stream?replay=false", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		if got := headCalls.Load(); got < 3 {
			t.Fatalf("EventSequenceHead calls = %d, want at least 3", got)
		}
		if got := queryCalls.Load(); got != 1 {
			t.Fatalf("QueryEvents calls = %d, want 1 (idle tick must short-circuit)", got)
		}
		records := testutil.ParseSSE(t, resp.Body.String())
		if len(records) != 1 || records[0].Event != "session.updated" {
			t.Fatalf("records = %#v, want one session.updated event", records)
		}
	})
}

type worktreeStreamStub struct {
	core.WorktreeService
	inspect func(context.Context, string, string) (*worktree.Inspection, error)
}

func (s worktreeStreamStub) Inspect(ctx context.Context, wsID, ref string) (*worktree.Inspection, error) {
	return s.inspect(ctx, wsID, ref)
}

// Invariant: StreamWorktree skips QueryEvents when EventSequenceHead has not advanced, delivers
// new worktree events when the head advances, and falls through to QueryEvents if head lookup fails.
// Owning layer: internal/api/core worktree_stream.
func TestStreamWorktreeEventSequenceHeadGating(t *testing.T) {
	t.Parallel()

	newRouter := func(observer core.Observer, done <-chan struct{}) *gin.Engine {
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			PollInterval: 5 * time.Millisecond,
			Observer:     observer,
			Workspaces: testutil.StubWorkspaceService{
				ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{ID: "ws-reg", Name: ref, WorkspaceID: "ws-pub"}, nil
				},
			},
			Worktrees: worktreeStreamStub{
				inspect: func(_ context.Context, wsID, _ string) (*worktree.Inspection, error) {
					return &worktree.Inspection{Worktree: worktree.Worktree{ID: "wt-1", WorkspaceID: wsID}}, nil
				},
			},
		})
		handlers.SetStreamDone(done)
		router := gin.New()
		router.GET("/workspaces/:workspace_id/worktrees/:worktree_id/stream", handlers.StreamWorktree)
		return router
	}

	t.Run("Should skip QueryEvents while head is unchanged and query when head advances", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		var headCalls atomic.Int64
		var queryCalls atomic.Int64
		observer := testutil.StubObserver{
			EventSequenceHeadFn: func(context.Context) (int64, error) {
				call := headCalls.Add(1)
				if call <= 3 {
					return 5, nil
				}
				return 6, nil
			},
			QueryEventsFn: func(_ context.Context, _ store.EventSummaryQuery) ([]store.EventSummary, error) {
				n := queryCalls.Add(1)
				if n == 1 {
					return nil, nil
				}
				close(done)
				evt := store.EventSummary{
					Sequence: 6,
					Type:     worktree.EventStatusRefreshed,
				}
				evt.SetContent(json.RawMessage(`{"dirty":true}`))
				return []store.EventSummary{evt}, nil
			},
		}
		router := newRouter(observer, done)
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/workspaces/ws-pub/worktrees/wt-1/stream",
			http.NoBody,
		)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := headCalls.Load(); got < 4 {
			t.Fatalf("headCalls = %d, want at least 4", got)
		}
		// Initial replay (1) + post-advance replay (2); intermediate idle ticks skipped QueryEvents.
		if got := queryCalls.Load(); got != 2 {
			t.Fatalf("queryCalls = %d, want 2", got)
		}
		if !strings.Contains(rec.Body.String(), "id: 6\n") {
			t.Fatalf("body = %q, want event id 6", rec.Body.String())
		}
	})

	t.Run("Should fall through to QueryEvents when EventSequenceHead returns an error", func(t *testing.T) {
		t.Parallel()

		done := make(chan struct{})
		var queryCalls atomic.Int64
		observer := testutil.StubObserver{
			EventSequenceHeadFn: func(context.Context) (int64, error) {
				return 0, errors.New("head unavailable")
			},
			QueryEventsFn: func(_ context.Context, _ store.EventSummaryQuery) ([]store.EventSummary, error) {
				if queryCalls.Add(1) >= 2 {
					close(done)
					evt := store.EventSummary{
						Sequence: 2,
						Type:     worktree.EventCreated,
					}
					evt.SetContent(json.RawMessage(`{"state":"ready"}`))
					return []store.EventSummary{evt}, nil
				}
				return nil, nil
			},
		}
		router := newRouter(observer, done)
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/workspaces/ws-pub/worktrees/wt-1/stream",
			http.NoBody,
		)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "id: 2\n") {
			t.Fatalf("body = %q, want fallback event id 2", rec.Body.String())
		}
	})
}

// Invariant: SignInRoutes avoids stream cancellation binding on ordinary JSON GET requests while
// still binding streaming, prompt, follow-log, bridge, and SSE Accept routes to OperatorLifetime.
// Owning layer: internal/api/core SignInRoutes.
func TestSignInRoutesStreamOnlyBinding(t *testing.T) {
	t.Parallel()

	t.Run("Should skip OperatorLifetime binding for ordinary JSON GETs and bind streaming routes", func(t *testing.T) {
		t.Parallel()

		engine := gin.New()
		lifetime, cancelLifetime := context.WithCancelCause(t.Context())
		defer cancelLifetime(nil)

		acct := &benchAccountService{lifetime: lifetime}
		base := core.NewBaseHandlers(nil)
		base.Account = acct
		signIn := core.NewSignInRoutes(engine, base)
		signIn.RequireSignedIn(core.SignInLocal, func() {
			engine.GET("/api/sessions", func(c *gin.Context) {
				c.Status(http.StatusNoContent)
			})
			engine.GET("/api/extensions/:name/logs", func(c *gin.Context) {
				c.Status(http.StatusNoContent)
			})
			engine.GET("/api/logs/stream", func(c *gin.Context) {
				writer, err := core.PrepareSSE(c)
				if err != nil {
					t.Errorf("PrepareSSE() error = %v", err)
					return
				}
				_ = writer
				cancelLifetime(account.ErrSignInRequired)
				<-c.Request.Context().Done()
			})
		})

		// Ordinary JSON GET and non-follow logs GET must not touch OperatorLifetime.
		for _, path := range []string{"/api/sessions", "/api/extensions/swarm/logs"} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
			engine.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("GET %s status = %d, want 204", path, rec.Code)
			}
		}
		if got := acct.lifetimeCalls.Load(); got != 0 {
			t.Fatalf("OperatorLifetime calls for JSON GETs = %d, want 0", got)
		}

		// Follow query on extension logs must bind OperatorLifetime.
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/extensions/swarm/logs?follow=true",
			http.NoBody,
		)
		engine.ServeHTTP(rec, req)
		if got := acct.lifetimeCalls.Load(); got != 1 {
			t.Fatalf("OperatorLifetime calls after follow=true = %d, want 1", got)
		}

		// Accept: text/event-stream on any GET must also bind OperatorLifetime.
		rec = httptest.NewRecorder()
		req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/sessions", http.NoBody)
		req.Header.Set("Accept", "text/event-stream")
		engine.ServeHTTP(rec, req)
		if got := acct.lifetimeCalls.Load(); got != 2 {
			t.Fatalf("OperatorLifetime calls after Accept SSE = %d, want 2", got)
		}

		// Real SSE stream route must cancel on OperatorLifetime eviction and emit 4401 SSE frame.
		rec = httptest.NewRecorder()
		req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/logs/stream", http.NoBody)
		engine.ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), "event: sign_in_required\n") ||
			!strings.Contains(rec.Body.String(), `"code":4401`) {
			t.Fatalf("SSE eviction body = %q, want sign_in_required code 4401", rec.Body.String())
		}
	})
}

func BenchmarkWriteSSERaw(b *testing.B) {
	writer := &discardFlushWriter{}
	payload := `{"type":"agent_message","session_id":"sess-0123456789abcdef","content":"hello world"}`
	b.ReportAllocs()
	for b.Loop() {
		if err := core.WriteSSERaw(writer, "42", payload, "agent_message"); err != nil {
			b.Fatalf("WriteSSERaw() error = %v", err)
		}
	}
	b.ReportMetric(float64(writer.writes)/float64(b.N), "writes/op")
}

func BenchmarkSignInRoutesJSONGet(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	lifetime, cancel := context.WithCancel(b.Context())
	b.Cleanup(cancel)

	base := core.NewBaseHandlers(nil)
	base.Account = &benchAccountService{lifetime: lifetime}
	signIn := core.NewSignInRoutes(engine, base)
	signIn.RequireSignedIn(core.SignInLocal, func() {
		engine.GET("/api/sessions", func(c *gin.Context) {
			c.Status(http.StatusNoContent)
		})
	})

	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/api/sessions", http.NoBody)
	writer := &benchResponseWriter{header: make(http.Header)}
	b.ReportAllocs()
	for b.Loop() {
		writer.code = 0
		engine.ServeHTTP(writer, req)
		if writer.code != http.StatusNoContent {
			b.Fatalf("status = %d, want %d", writer.code, http.StatusNoContent)
		}
	}
}
