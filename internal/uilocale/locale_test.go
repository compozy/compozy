package uilocale_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/compozy/compozy/internal/uilocale"
)

func TestFromRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, header string
		want         uilocale.Locale
	}{
		{"Should select Brazilian Portuguese for a Portuguese browser", "pt", uilocale.Portuguese},
		{"Should use the preferred supported language", "en;q=0.2, pt-BR;q=0.8", uilocale.Portuguese},
		{"Should use the base language for unsupported tags", "ja", uilocale.English},
		{"Should use the base language without a header", "", uilocale.English},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			req.Header.Set("Accept-Language", tc.header)
			if got := uilocale.FromRequest(req); got != tc.want {
				t.Fatalf("locale = %q, want %q", got, tc.want)
			}
		})
	}
}
