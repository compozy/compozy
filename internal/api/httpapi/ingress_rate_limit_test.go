package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/gin-gonic/gin"
)

func TestIngressRateLimit(t *testing.T) {
	t.Parallel()

	const (
		signed   = "sha256=signed"
		unsigned = "sha256=unsigned"
	)
	now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
	newDeliver := func(
		t *testing.T, maximum int,
	) func(endpoint string, remoteAddr string, signature string) *httptest.ResponseRecorder {
		t.Helper()
		handlers := newHandlers(&handlerConfig{
			automation: apitestutil.StubAutomationManager{
				HandleWebhookFn: func(
					_ context.Context, request automationpkg.WebhookRequest,
				) (automationpkg.TriggerResult, error) {
					if request.Signature != signed {
						return automationpkg.TriggerResult{}, automationpkg.ErrWebhookSignatureInvalid
					}
					if err := request.Verified(automationpkg.Trigger{ID: request.Endpoint}); err != nil {
						return automationpkg.TriggerResult{}, err
					}
					return automationpkg.TriggerResult{Matched: 1}, nil
				},
			},
			ingressLimiter: ingress.NewDeliveryLimiter(maximum, time.Minute, func() time.Time { return now }),
			boundHost:      "127.0.0.1:2123",
		})
		router := gin.New()
		RegisterRoutes(router, handlers)
		return func(endpoint string, remoteAddr string, signature string) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"http://127.0.0.1:2123/api/webhooks/global/"+endpoint,
				bytes.NewBufferString(`{"payload":"deploy"}`),
			)
			req.RemoteAddr = remoteAddr
			req.Header.Set("X-Forwarded-For", "198.51.100.10")
			req.Header.Set(core.WebhookTimestampHeader, now.Format(time.RFC3339))
			req.Header.Set(core.WebhookDeliveryIDHeader, "delivery")
			req.Header.Set(core.WebhookSignatureHeader, signature)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			return response
		}
	}
	requireStatus := func(t *testing.T, response *httptest.ResponseRecorder, want int) {
		t.Helper()
		if response.Code != want {
			t.Fatalf("delivery status = %d, want %d; body=%s", response.Code, want, response.Body.String())
		}
	}

	t.Run("Should rate limit unsigned requests by source and endpoint", func(t *testing.T) {
		t.Parallel()

		deliver := newDeliver(t, 1)
		requireStatus(t, deliver("deploy--wbh_one", "203.0.113.8:43001", unsigned), http.StatusUnauthorized)
		limited := deliver("deploy--wbh_one", "203.0.113.8:43002", unsigned)
		requireStatus(t, limited, http.StatusTooManyRequests)
		if got := limited.Header().Get("Retry-After"); got != "60" {
			t.Fatalf("Retry-After = %q, want %q", got, "60")
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal(limited.Body.Bytes(), &payload); err != nil {
			t.Fatalf("Unmarshal(rate-limit response) error = %v", err)
		}
		if payload.Code != "ingress_rate_limited" {
			t.Fatalf("rate-limit payload = %#v, want ingress_rate_limited", payload)
		}

		requireStatus(t, deliver("release--wbh_two", "203.0.113.8:43003", unsigned), http.StatusUnauthorized)
		requireStatus(t, deliver("deploy--wbh_one", "203.0.113.9:43004", unsigned), http.StatusUnauthorized)
	})

	t.Run("Should accept signed deliveries during a flood of unsigned requests", func(t *testing.T) {
		t.Parallel()

		deliver := newDeliver(t, 2)
		for range 5 {
			deliver("deploy--wbh_one", "127.0.0.1:43001", unsigned)
		}
		requireStatus(t, deliver("deploy--wbh_one", "127.0.0.1:43002", signed), http.StatusOK)
		requireStatus(t, deliver("deploy--wbh_one", "127.0.0.1:43003", signed), http.StatusOK)
	})

	t.Run("Should rate limit signed deliveries by trigger", func(t *testing.T) {
		t.Parallel()

		deliver := newDeliver(t, 1)
		requireStatus(t, deliver("deploy--wbh_one", "203.0.113.8:43001", signed), http.StatusOK)
		limited := deliver("deploy--wbh_one", "203.0.113.9:43002", signed)
		requireStatus(t, limited, http.StatusTooManyRequests)
		if got := limited.Header().Get("Retry-After"); got != "60" {
			t.Fatalf("Retry-After = %q, want %q", got, "60")
		}
		requireStatus(t, deliver("release--wbh_two", "203.0.113.8:43003", signed), http.StatusOK)
	})
}

// not parallel: Gin mode and DefaultWriter are process-wide.
func TestNewRemoteWebhookRoutes(t *testing.T) {
	t.Run("Should register the remote endpoints without Gin debug output", func(t *testing.T) {
		previousMode, previousWriter := gin.Mode(), gin.DefaultWriter
		var output bytes.Buffer
		gin.SetMode(gin.DebugMode)
		gin.DefaultWriter = &output
		t.Cleanup(func() {
			gin.DefaultWriter = previousWriter
			gin.SetMode(previousMode)
		})

		admit := func(context.Context, string, ingress.SubjectRef) error { return nil }
		if routes := NewRemoteWebhookRoutes(nil, nil, admit, time.Now); routes == nil {
			t.Fatal("NewRemoteWebhookRoutes() = nil, want a handler")
		}
		if output.Len() != 0 {
			t.Fatalf("Gin setup output = %q, want empty", output.String())
		}
	})
}
