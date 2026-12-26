package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/apptoken"
)

type clientPerformanceGate struct{ core.AccountService }

func (clientPerformanceGate) AdmitNewWork() error { return account.ErrSignInRequired }

func TestClientPerformanceHandler(t *testing.T) {
	t.Parallel()
	const path = "/api/client-performance"
	const timing = `{"kind":"interaction","route":"/session/$id","source":"keyboard",
		"duration_ms":300,"script_ms":100,"layout_ms":15}`
	const frame = `{"kind":"long_frame","route":"/","source":"user-callback",
		"duration_ms":100,"script_ms":12,"layout_ms":0}`
	const web = `{"timings":[` + timing + "," + frame + `]}`
	const desktop = `{"processes":[{"process_type":"gpu","cpu_percent":0,"memory_bytes":1234}]}`
	router := func(t *testing.T, logs *bytes.Buffer) http.Handler {
		t.Helper()
		h := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		h.Logger = slog.New(slog.NewJSONHandler(logs, nil))
		return newTestRouter(t, h)
	}

	t.Run("Should log each validated sample with export disabled and cap batches per source", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		engine := router(t, &logs)
		for range 6 {
			r := performRequest(t, engine, http.MethodPost, path, []byte(web))
			if r.Code != http.StatusNoContent || r.Body.Len() != 0 {
				t.Fatalf("web response = %d %s", r.Code, r.Body)
			}
		}
		r := performRequest(t, engine, http.MethodPost, path, []byte(web))
		if r.Code != http.StatusTooManyRequests || !strings.Contains(r.Body.String(), "rate_limited") {
			t.Fatalf("web limit = %d %s", r.Code, r.Body)
		}
		r = performRequest(t, engine, http.MethodPost, path, []byte(desktop))
		if r.Code != http.StatusNoContent || r.Body.Len() != 0 {
			t.Fatalf("desktop response = %d %s", r.Code, r.Body)
		}
		output := logs.String()
		if strings.Count(output, `"msg":"client timing"`) != 12 ||
			!strings.Contains(output, `"route":"/session/$id"`) ||
			!strings.Contains(output, `"source":"user-callback"`) ||
			!strings.Contains(output, `"memory_bytes":1234`) {
			t.Fatalf("unexpected sample logs %s", output)
		}
	})

	t.Run("Should deny callers outside the operator gate", func(t *testing.T) {
		t.Parallel()
		h := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		h.Account = clientPerformanceGate{}
		r := performRequest(t, newTestRouter(t, h), http.MethodPost, path, []byte(desktop))
		if r.Code != http.StatusUnauthorized || !strings.Contains(r.Body.String(), "sign_in_required") {
			t.Fatalf("response = %d %s", r.Code, r.Body)
		}
	})
	t.Run("Should deny app tokens", func(t *testing.T) {
		t.Parallel()
		auth := appTokenHTTPAuthenticatorStub{authenticate: func(context.Context, string) (apptoken.Token, error) {
			return apptoken.Token{ID: "apt_performance"}, nil
		}}
		engine := newAppTokenTestRouter(t, appTokenTestHost, auth, nil, nil)
		RegisterRoutes(engine, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t)))
		r := performRequestWithHeaders(t, engine, http.MethodPost, "http://"+appTokenTestHost+path, []byte(web),
			map[string]string{"Authorization": "Bearer cpz_app_performance_test"})
		assertAppTokenHTTPResponse(t, r, http.StatusForbidden, "app_token_route_forbidden")
	})

	t.Run("Should reject invalid batches before logging or reflecting any fields", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		engine := router(t, &logs)
		for _, tc := range []struct{ name, body string }{
			{"an empty object", "{}"},
			{"two JSON values", web + web},
			{"an empty list", `{"timings":[]}`},
			{"too many samples", `{"timings":[` + strings.Repeat(frame+",", 8) + frame + `]}`},
			{"a concrete route", strings.Replace(web, "/session/$id", "/session/private", 1)},
			{"an unknown source", strings.Replace(web, "user-callback", "private", 1)},
			{"a source of another kind", strings.Replace(web, "long_frame", "interaction", 1)},
			{"a negative duration", strings.Replace(web, "300", "-1", 1)},
			{"a layout time above the duration", strings.Replace(web, "15", "301", 1)},
			{"an unknown field", strings.Replace(web, `"kind":`, `"title":"private","kind":`, 1)},
			{"a duplicate field", strings.Replace(web, `"kind":`, `"kind":"private","kind":`, 1)},
			{"an unknown process type", strings.Replace(desktop, "gpu", "private", 1)},
			{"a null memory size", strings.Replace(desktop, "1234", "null", 1)},
			{"a negative CPU share", strings.Replace(desktop, ":0", ":-1", 1)},
			{"a missing CPU share", strings.Replace(desktop, `"cpu_percent":0,`, "", 1)},
			{"a null process list", strings.TrimSuffix(web, "}") + `,"processes":null}`},
			{"web and desktop samples together", strings.TrimSuffix(web, "}") + "," + strings.TrimPrefix(desktop, "{")},
		} {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				r := performRequest(t, engine, http.MethodPost, path, []byte(tc.body))
				if r.Code != http.StatusBadRequest || !strings.Contains(r.Body.String(), "invalid_request") ||
					strings.Contains(r.Body.String(), "private") {
					t.Fatalf("response for %s = %d %s", tc.body, r.Code, r.Body)
				}
			})
		}
		r := performRequest(t, engine, http.MethodPost, path, []byte(strings.Repeat(" ", 16<<10)+web))
		if r.Code != http.StatusRequestEntityTooLarge || !strings.Contains(r.Body.String(), "request body too large") {
			t.Fatalf("response = %d %s", r.Code, r.Body)
		}
		if logs.Len() != 0 {
			t.Fatalf("rejected batch produced logs %s", logs.String())
		}
	})
}
