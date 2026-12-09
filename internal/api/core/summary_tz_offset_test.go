package core

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/gin-gonic/gin"
)

func TestParseOptionalSummaryTimeZone(t *testing.T) {
	t.Parallel()

	t.Run("Should return empty when tz is omitted or blank", func(t *testing.T) {
		t.Parallel()
		targets := []string{
			"/api/loop-executions/summary",
			"/api/loop-executions/summary?tz=",
			"/api/loop-executions/summary?tz=%20%20",
		}
		for _, target := range targets {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
			got, err := parseOptionalSummaryTimeZone(c)
			if err != nil {
				t.Fatalf("parseOptionalSummaryTimeZone(%q) error = %v", target, err)
			}
			if got != "" {
				t.Fatalf("parseOptionalSummaryTimeZone(%q) = %q, want empty", target, got)
			}
		}
	})

	t.Run("Should accept valid IANA time zone names", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			raw  string
			want string
		}{
			{raw: "UTC", want: "UTC"},
			{raw: "America/New_York", want: "America/New_York"},
			{raw: " America/Sao_Paulo ", want: "America/Sao_Paulo"},
			{raw: "Asia/Kolkata", want: "Asia/Kolkata"},
			{raw: "Pacific/Auckland", want: "Pacific/Auckland"},
		}
		for _, tc := range cases {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/api/summary?tz="+url.QueryEscape(tc.raw),
				http.NoBody,
			)
			got, err := parseOptionalSummaryTimeZone(c)
			if err != nil {
				t.Fatalf("parseOptionalSummaryTimeZone(%q) error = %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("parseOptionalSummaryTimeZone(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		}
	})

	t.Run("Should reject Local invalid IANA names and repeated tz params", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{
			"/api/summary?tz=Local",
			"/api/summary?tz=local",
			"/api/summary?tz=Mars/Olympus",
			"/api/summary?tz=-180",
			"/api/summary?tz=UTC&tz=America/New_York",
		} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
			got, err := parseOptionalSummaryTimeZone(c)
			if !errors.Is(err, execution.ErrValidation) {
				t.Fatalf("parseOptionalSummaryTimeZone(%q) = (%q, %v), want ErrValidation", target, got, err)
			}
		}
	})
}
