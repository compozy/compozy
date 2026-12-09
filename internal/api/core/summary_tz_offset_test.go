package core

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParseOptionalTZOffsetMinutes(t *testing.T) {
	t.Parallel()

	t.Run("Should return nil when tz_offset_minutes is omitted or blank", func(t *testing.T) {
		t.Parallel()
		targets := []string{
			"/api/loop-executions/summary",
			"/api/loop-executions/summary?tz_offset_minutes=",
		}
		for _, target := range targets {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
			got, err := parseOptionalTZOffsetMinutes(c)
			if err != nil {
				t.Fatalf("parseOptionalTZOffsetMinutes(%q) error = %v", target, err)
			}
			if got != nil {
				t.Fatalf("parseOptionalTZOffsetMinutes(%q) = %d, want nil", target, *got)
			}
		}
	})

	t.Run("Should parse valid negative zero and positive minute offsets", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			raw  string
			want int
		}{
			{raw: "-840", want: -840},
			{raw: "-180", want: -180},
			{raw: "0", want: 0},
			{raw: "330", want: 330},
			{raw: "840", want: 840},
		}
		for _, tc := range cases {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/api/summary?tz_offset_minutes="+tc.raw,
				http.NoBody,
			)
			got, err := parseOptionalTZOffsetMinutes(c)
			if err != nil {
				t.Fatalf("parseOptionalTZOffsetMinutes(%q) error = %v", tc.raw, err)
			}
			if got == nil || *got != tc.want {
				t.Fatalf("parseOptionalTZOffsetMinutes(%q) = %v, want %d", tc.raw, got, tc.want)
			}
		}
	})

	t.Run("Should reject out-of-range non-integer or repeated offsets", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{
			"/api/summary?tz_offset_minutes=-841",
			"/api/summary?tz_offset_minutes=841",
			"/api/summary?tz_offset_minutes=abc",
			"/api/summary?tz_offset_minutes=-180&tz_offset_minutes=0",
		} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
			if got, err := parseOptionalTZOffsetMinutes(c); err == nil {
				t.Fatalf("parseOptionalTZOffsetMinutes(%q) = %v, want error", target, got)
			}
		}
	})
}
