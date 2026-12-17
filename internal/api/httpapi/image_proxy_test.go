package httpapi

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/compozy/compozy/internal/outboundpolicy"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

// loopbackImageClient permits the httptest loopback upstream while keeping the same redirect
// Referer stripping as production; production wiring uses the strict public-network policy.
func loopbackImageClient(t *testing.T) *http.Client {
	t.Helper()
	return newImageProxyClientWithPolicy(outboundpolicy.New(true))
}

func TestImageProxyFetchStreamsImageWithoutCredentials(t *testing.T) {
	pngBytes := testPNG(t)
	var gotCookie, gotReferer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		gotReferer = r.Header.Get("Referer")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	data, media, err := fetchImageProxy(context.Background(), srv.URL+"/chart.png", loopbackImageClient(t))
	if err != nil {
		t.Fatalf("fetchImageProxy error = %v", err)
	}
	if media != "image/png" {
		t.Fatalf("media = %q, want image/png", media)
	}
	if !bytes.Equal(data, pngBytes) {
		t.Fatalf("data length = %d, want %d", len(data), len(pngBytes))
	}
	if gotCookie != "" {
		t.Fatalf("upstream received a Cookie header %q; the proxy must fetch without credentials", gotCookie)
	}
	if gotReferer != "" {
		t.Fatalf("upstream received a Referer header %q; the proxy must not forward one", gotReferer)
	}
}

func TestImageProxyFetchStripsEmbeddedUserInfo(t *testing.T) {
	var gotAuthorization string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		_, _ = w.Write(testPNG(t))
	}))
	defer srv.Close()

	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	parsed.User = url.UserPassword("agent", "secret")
	_, _, err = fetchImageProxy(context.Background(), parsed.String(), loopbackImageClient(t))
	if err != nil {
		t.Fatalf("fetchImageProxy error = %v", err)
	}
	if gotAuthorization != "" {
		t.Fatalf("upstream received Authorization %q from URL userinfo; credentials must be stripped", gotAuthorization)
	}
}

func TestImageProxyFetchStripsRefererOnRedirect(t *testing.T) {
	var secondHopReferer string
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHopReferer = r.Header.Get("Referer")
		_, _ = w.Write(testPNG(t))
	}))
	defer final.Close()

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL+"/signed.png?token=secret", http.StatusFound)
	}))
	defer first.Close()

	_, _, err := fetchImageProxy(context.Background(), first.URL+"/start", loopbackImageClient(t))
	if err != nil {
		t.Fatalf("fetchImageProxy error = %v", err)
	}
	if secondHopReferer != "" {
		t.Fatalf("redirect target received Referer %q; the proxy must not forward one on any hop", secondHopReferer)
	}
}

func TestImageProxyFetchDropsFragment(t *testing.T) {
	var upstreamPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamPath = r.URL.Path
		_, _ = w.Write(testPNG(t))
	}))
	defer srv.Close()

	_, _, err := fetchImageProxy(context.Background(), srv.URL+"/chart.png#section", loopbackImageClient(t))
	if err != nil {
		t.Fatalf("fetchImageProxy with fragment error = %v", err)
	}
	if upstreamPath != "/chart.png" {
		t.Fatalf("upstream path = %q, want /chart.png (fragment must not be sent)", upstreamPath)
	}
}

func TestImageProxyFetchRejectsNonImageContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html>not an image</html>"))
	}))
	defer srv.Close()

	_, _, err := fetchImageProxy(context.Background(), srv.URL, loopbackImageClient(t))
	pe, ok := errors.AsType[*imageProxyError](err)
	if !ok {
		t.Fatalf("error = %v, want imageProxyError", err)
	}
	if pe.Status != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want %d", pe.Status, http.StatusUnsupportedMediaType)
	}
}

func TestImageProxyFetchRejectsOversizedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(bytes.Repeat([]byte{0x89}, imageProxyMaxBytes+1))
	}))
	defer srv.Close()

	_, _, err := fetchImageProxy(context.Background(), srv.URL, loopbackImageClient(t))
	pe, ok := errors.AsType[*imageProxyError](err)
	if !ok {
		t.Fatalf("error = %v, want imageProxyError", err)
	}
	if pe.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", pe.Status, http.StatusRequestEntityTooLarge)
	}
}

func TestImageProxyFetchRejectsRedirectToLinkLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "https://169.254.169.254/latest/meta-data/", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	_, _, err := fetchImageProxy(context.Background(), srv.URL+"/start", loopbackImageClient(t))
	if err == nil {
		t.Fatal("expected a blocked redirect to a link-local address, got nil")
	}
	pe, ok := errors.AsType[*imageProxyError](err)
	if !ok || pe.Status != http.StatusForbidden {
		t.Fatalf("error = %v, want forbidden imageProxyError", err)
	}
}

func TestImageProxyFetchRejectsNonHTTPSURL(t *testing.T) {
	_, _, err := fetchImageProxy(context.Background(), "http://example.com/image.png", newImageProxyClient())
	pe, ok := errors.AsType[*imageProxyError](err)
	if !ok {
		t.Fatalf("error = %v, want imageProxyError", err)
	}
	if pe.Status != http.StatusForbidden {
		t.Fatalf("status = %d, want %d for a non-https target", pe.Status, http.StatusForbidden)
	}
}

func TestImageProxyRouteRejectsMissingURL(t *testing.T) {
	homePaths := newTestHomePaths(t)
	engine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, homePaths))

	resp := performRequest(t, engine, http.MethodGet, "/api/image-proxy", nil)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/image-proxy status = %d, want 400; body=%s", resp.Code, resp.Body.String())
	}
}

func TestImageProxyRouteRejectsPrivateLoopbackTarget(t *testing.T) {
	homePaths := newTestHomePaths(t)
	engine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, homePaths))

	resp := performRequest(
		t,
		engine,
		http.MethodGet,
		"/api/image-proxy?url="+urlQuery("http://127.0.0.1:9/secret.png"),
		nil,
	)
	if resp.Code != http.StatusForbidden {
		t.Fatalf("loopback target status = %d, want 403; body=%s", resp.Code, resp.Body.String())
	}
}

func TestImageProxyRouteRejectsInvalidURL(t *testing.T) {
	homePaths := newTestHomePaths(t)
	engine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, homePaths))

	resp := performRequest(t, engine, http.MethodGet, "/api/image-proxy?url="+urlQuery("not-a-url"), nil)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("invalid url status = %d, want 400; body=%s", resp.Code, resp.Body.String())
	}
}

func TestImageProxyRouteServesImageThroughFullRouter(t *testing.T) {
	pngBytes := testPNG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	homePaths := newTestHomePaths(t)
	handlers := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, homePaths)
	handlers.imageProxyClient = loopbackImageClient(t)
	engine := newTestRouter(t, handlers)

	resp := performRequest(t, engine, http.MethodGet, "/api/image-proxy?url="+urlQuery(srv.URL+"/chart.png"), nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
	}
	if resp.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", resp.Header().Get("Content-Type"))
	}
	if resp.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatalf("CORP = %q, want same-origin", resp.Header().Get("Cross-Origin-Resource-Policy"))
	}
	if resp.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff = %q", resp.Header().Get("X-Content-Type-Options"))
	}
	if !bytes.Equal(resp.Body.Bytes(), pngBytes) {
		t.Fatalf("proxied bytes differ from upstream PNG")
	}
}

func urlQuery(raw string) string {
	return url.QueryEscape(raw)
}
