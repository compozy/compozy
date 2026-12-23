package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/gin-gonic/gin"
)

type searchIndexStub struct {
	status     sessionsearch.Status
	rebuilds   int
	rebuildErr error
}

func (s *searchIndexStub) Status(context.Context) (sessionsearch.Status, error) { return s.status, nil }

func (s *searchIndexStub) Rebuild(context.Context) error {
	s.rebuilds++
	return s.rebuildErr
}

func TestBaseHandlersSessionSearchIndex(t *testing.T) {
	t.Parallel()
	perform := func(
		t *testing.T, service core.SessionSearchIndexService, method, path string,
	) *httptest.ResponseRecorder {
		t.Helper()
		gin.SetMode(gin.TestMode)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName: "uds-test", Sessions: &apitestutil.StubSessionManager{},
			StreamDone: make(chan struct{}), SessionSearchIndex: service,
		})
		router := gin.New()
		router.GET("/index", handlers.GetSessionSearchIndex)
		router.POST("/index/rebuild", handlers.RebuildSessionSearchIndex)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
		return recorder
	}

	for _, tc := range []struct {
		name, method, path string
		code, rebuilds     int
	}{
		{name: "read the index state", method: http.MethodGet, path: "/index", code: http.StatusOK},
		{
			name: "accept a rebuild", method: http.MethodPost, path: "/index/rebuild",
			code: http.StatusAccepted, rebuilds: 1,
		},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			service := &searchIndexStub{status: sessionsearch.Status{
				State: sessionsearch.StateDegraded, IndexedSessions: 7, TotalSessions: 9,
				FailedSessions: 2, SizeBytes: 4096, LastErrorCode: "transcript_unreadable",
			}}
			recorder := perform(t, service, tc.method, tc.path)
			if recorder.Code != tc.code || service.rebuilds != tc.rebuilds {
				t.Fatalf("status = %d, rebuilds = %d, body = %s", recorder.Code, service.rebuilds, recorder.Body)
			}
			var got contract.SessionSearchIndexStatus
			if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode status: %v", err)
			}
			want := contract.SessionSearchIndexStatus{
				State: contract.SessionSearchIndexDegraded, IndexedSessions: 7, TotalSessions: 9,
				FailedSessions: 2, SizeBytes: 4096, LastErrorCode: "transcript_unreadable",
			}
			if got != want {
				t.Fatalf("body = %#v, want %#v", got, want)
			}
		})

		t.Run("Should refuse to "+tc.name+" without an index", func(t *testing.T) {
			t.Parallel()
			recorder := perform(t, nil, tc.method, tc.path)
			var body contract.ErrorPayload
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if recorder.Code != http.StatusServiceUnavailable || body.Error == "" {
				t.Fatalf("status = %d, body = %s, want 503 with an error", recorder.Code, recorder.Body)
			}
		})
	}

	t.Run("Should report a rebuild that the index refuses", func(t *testing.T) {
		t.Parallel()
		service := &searchIndexStub{rebuildErr: errors.New("index is closed")}
		recorder := perform(t, service, http.MethodPost, "/index/rebuild")
		if recorder.Code != http.StatusInternalServerError || recorder.Body.Len() == 0 {
			t.Fatalf("status = %d, body = %s, want 500 with an error", recorder.Code, recorder.Body)
		}
	})
}
