package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

const (
	previewMintRoute         = "/api/workspaces/ws/files/previews"
	previewWorktreeMintRoute = "/api/workspaces/ws/worktrees/wt/files/previews"
	previewScriptStart       = "<script>(function(){"
)

// filePreviewFixture serves previews through the complete middleware chain of the daemon.
type filePreviewFixture struct {
	handler http.Handler
	root    string
	now     time.Time
	removed bool
	logs    *bytes.Buffer
}

type previewWorktreeService struct {
	core.WorktreeService
	root string
}

func (s previewWorktreeService) Resolve(_ context.Context, _ string, ref string) (*worktree.Worktree, error) {
	if ref != "wt" {
		return nil, worktree.ErrNotFound
	}
	return &worktree.Worktree{ID: "wt", ProfileID: store.DefaultProfileID, Path: s.root}, nil
}

func newFilePreviewFixture(t *testing.T, files map[string]string) *filePreviewFixture {
	t.Helper()
	fixture := &filePreviewFixture{
		root: t.TempDir(), now: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC), logs: &bytes.Buffer{},
	}
	worktreeRoot := t.TempDir()
	writePreviewFile(t, worktreeRoot, "docs/a.html", "<p>worktree")
	for name, body := range files {
		writePreviewFile(t, fixture.root, name, body)
	}
	server, err := New(
		WithHomePaths(newTestHomePaths(t)),
		WithHost("127.0.0.1"),
		WithSessionManager(&stubSessionManager{}),
		WithObserver(stubObserver{}),
		WithWorkspaceResolver(stubWorkspaceService{
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{
					Scope:       workspacepkg.ScopeWorkspace,
					ID:          "ws",
					Name:        "ws",
					RootDir:     fixture.root,
					WorkspaceID: "ws",
				}, nil
			},
			ResolveRegistrationFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				if fixture.removed {
					return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspacepkg.Workspace{ID: "ws", Name: "ws", RootDir: fixture.root}, nil
			},
		}),
		WithWorktreeService(previewWorktreeService{root: worktreeRoot}),
		WithLogger(slog.New(slog.NewTextHandler(fixture.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
		WithNow(func() time.Time { return fixture.now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	fixture.handler = server.surfaceHandler()
	return fixture
}

func writePreviewFile(t *testing.T, root, name, body string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", filepath.Dir(target), err)
	}
	if err := os.WriteFile(target, []byte(body), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", target, err)
	}
}

func (f *filePreviewFixture) mint(t *testing.T, route, path string) contract.FilePreviewPayload {
	t.Helper()
	body := mustJSONBody(t, contract.FilePreviewRequest{Path: path})
	response := performRequest(t, f.handler, http.MethodPost, route, body)
	if response.Code != http.StatusOK {
		t.Fatalf("POST %s %q = %d %s", route, path, response.Code, response.Body)
	}
	var payload contract.FilePreviewResponse
	decodeJSONResponse(t, response, &payload)
	return payload.Preview
}

// load requests a file as an opaque-origin page does: with "Origin: null" outside navigations.
func (f *filePreviewFixture) load(
	t *testing.T, method, target, destination string, extra ...string,
) *httptest.ResponseRecorder {
	t.Helper()
	headers := map[string]string{}
	if destination != "" {
		headers["Sec-Fetch-Dest"] = destination
		headers["Sec-Fetch-Site"] = "cross-site"
	}
	if destination != "document" && destination != "iframe" {
		headers["Origin"] = "null"
	}
	for index := 0; index+1 < len(extra); index += 2 {
		headers[extra[index]] = extra[index+1]
	}
	return performRequestWithHeaders(t, f.handler, method, target, nil, headers)
}

// previewBase returns the URL of the project root inside a preview.
func previewBase(t *testing.T, preview contract.FilePreviewPayload) (base, token string) {
	t.Helper()
	rest, ok := strings.CutPrefix(preview.URL, contract.FilePreviewPathPrefix)
	token, _, found := strings.Cut(rest, "/")
	if !ok || !found || len(token) != 43 {
		t.Fatalf("preview URL %q does not hold a 256-bit token", preview.URL)
	}
	return contract.FilePreviewPathPrefix + token + "/", token
}

// splitPreviewScript separates the added script from the document it was added to.
func splitPreviewScript(t *testing.T, body string) (before, script, after string) {
	t.Helper()
	start := strings.Index(body, previewScriptStart)
	if start < 0 {
		t.Fatalf("document has no added script: %q", body)
	}
	length := strings.Index(body[start:], "</script>") + len("</script>")
	return body[:start], body[start : start+length], body[start+length:]
}

// Invariant: a preview URL alone reads exactly the files its page needs, in an opaque origin.
func TestFilePreviewIsolation(t *testing.T) {
	t.Parallel()

	files := map[string]string{
		"docs/a.html": "<p>a", "docs/b.htm": "<p>b", "docs/app.js": "run()", "docs/app.mjs": "run()",
		"docs/app.css": "p{}", "shared/theme.css": "p{}", "docs/data.json": "{}", "docs/rows.csv": "a,b",
		"docs/rows.tsv": "a\tb", "docs/note.txt": "x", "docs/feed.xml": "<x/>", "docs/logo.svg": "<svg/>",
		"docs/logo.png": "png", "docs/lib.wasm": "wasm", "docs/font.woff2": "font", "docs/clip.mp4": "0123456789",
		"docs/cues.vtt": "WEBVTT", "docs/scene.glb": "glb", "docs/scene.gltf": "{}", "docs/paper.pdf": "pdf",
		"docs/README.md": "# x", "docs/main.ts": "x", "docs/.hidden.json": "{}", "docs/.cache/x.json": "{}",
		"docs/credentials.json": "SECRET", "docs/.env": "SECRET", "shared/data.json": "{}", "src/main.go": "package x",
		"shared/logo.png": "png", "shared/clip.mp4": "0123456789", "shared/cues.vtt": "WEBVTT",
		"shared/app.mjs": "run()", "shared/font.woff2": "font", "docs/.icons/logo.png": "png",
	}

	t.Run("Should serve each type with its MIME type and the isolation headers", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, files)
		link := filepath.Join(fixture.root, "docs", "linked.png")
		if err := os.Symlink(filepath.Join(fixture.root, "shared", "logo.png"), link); err != nil {
			t.Fatalf("os.Symlink(%q) error = %v", link, err)
		}
		base, _ := previewBase(t, fixture.mint(t, previewMintRoute, "docs/a.html"))
		for _, tc := range []struct{ path, destination, mime, allowOrigin string }{
			{"docs/a.html", "iframe", "text/html; charset=utf-8", ""},
			{"docs/a.html", "document", "text/html; charset=utf-8", ""},
			{"docs/a.html", "", "text/html; charset=utf-8", "*"},
			{"docs/a.html", "empty", "text/html", "*"},
			{"docs/b.htm", "iframe", "text/html; charset=utf-8", ""},
			{"docs/app.js", "script", "text/javascript; charset=utf-8", "*"},
			{"docs/app.mjs", "script", "text/javascript; charset=utf-8", "*"},
			{"docs/app.js", "worker", "text/javascript; charset=utf-8", "*"},
			{"docs/app.css", "style", "text/css; charset=utf-8", "*"},
			{"shared/theme.css", "style", "text/css; charset=utf-8", "*"},
			{"docs/logo.png", "image", "image/png", "*"},
			{"docs/logo.svg", "image", "image/svg+xml", "*"},
			{"docs/font.woff2", "font", "font/woff2", "*"},
			{"docs/clip.mp4", "video", "video/mp4", "*"},
			{"docs/cues.vtt", "track", "text/vtt; charset=utf-8", "*"},
			{"docs/paper.pdf", "iframe", "application/pdf", ""},
			{"docs/data.json", "empty", "application/json", "*"},
			{"docs/data.json", "", "application/json", "*"},
			{"docs/rows.csv", "empty", "text/csv; charset=utf-8", "*"},
			{"docs/rows.tsv", "empty", "text/tab-separated-values; charset=utf-8", "*"},
			{"docs/note.txt", "empty", "text/plain; charset=utf-8", "*"},
			{"docs/feed.xml", "empty", "application/xml", "*"},
			{"docs/logo.svg", "empty", "image/svg+xml", "*"},
			{"docs/lib.wasm", "empty", "application/wasm", "*"},
			{"docs/font.woff2", "empty", "font/woff2", "*"},
			{"docs/clip.mp4", "empty", "video/mp4", "*"},
			{"docs/scene.glb", "empty", "model/gltf-binary", "*"},
			{"docs/scene.gltf", "empty", "model/gltf+json", "*"},
			// CORS makes the content of these types readable, which stops at the folder of the page.
			{"shared/logo.png", "image", "image/png", ""},
			{"shared/clip.mp4", "video", "video/mp4", ""},
			{"shared/clip.mp4", "audio", "video/mp4", ""},
			{"shared/cues.vtt", "track", "text/vtt; charset=utf-8", ""},
			{"docs/.icons/logo.png", "image", "image/png", ""},
			{"docs/linked.png", "image", "image/png", ""},
			{"docs/clip.mp4", "audio", "video/mp4", "*"},
			// Modules and fonts do not load without CORS, and the page does not get their bytes.
			{"shared/app.mjs", "script", "text/javascript; charset=utf-8", "*"},
			{"shared/font.woff2", "font", "font/woff2", "*"},
		} {
			response := fixture.load(t, http.MethodGet, base+tc.path, tc.destination)
			if response.Code != http.StatusOK {
				t.Fatalf("%s as %q = %d %s", tc.path, tc.destination, response.Code, response.Body)
			}
			for name, want := range map[string]string{
				"Content-Type": tc.mime,
				"Content-Security-Policy": "sandbox allow-scripts allow-forms allow-popups allow-modals " +
					"allow-downloads; frame-ancestors 'self'",
				"Cross-Origin-Resource-Policy":     "cross-origin",
				"X-Content-Type-Options":           "nosniff",
				"Referrer-Policy":                  "no-referrer",
				"Cache-Control":                    "no-store",
				"Access-Control-Allow-Origin":      tc.allowOrigin,
				"Access-Control-Allow-Credentials": "",
				"X-Frame-Options":                  "",
			} {
				if got := response.Header().Get(name); got != want {
					t.Fatalf("%s as %q %s = %q, want %q", tc.path, tc.destination, name, got, want)
				}
			}
			if strings.Contains(
				strings.Join(response.Header().Values("Content-Security-Policy"), ";"),
				"allow-same-origin",
			) {
				t.Fatalf("%s runs in the CompozyOS origin", tc.path)
			}
		}
	})

	t.Run("Should refuse files that the destination must not reach", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, files)
		outside := t.TempDir()
		writePreviewFile(t, outside, "outside.png", "SECRET")
		for link, target := range map[string]string{
			"docs/escape.png": filepath.Join(outside, "outside.png"),
			"docs/source.png": filepath.Join(fixture.root, "src", "main.go"),
			"docs/far.json":   filepath.Join(fixture.root, "shared", "data.json"),
			"docs/env.json":   filepath.Join(fixture.root, "docs", ".env"),
		} {
			if err := os.Symlink(target, filepath.Join(fixture.root, filepath.FromSlash(link))); err != nil {
				t.Fatalf("os.Symlink(%q) error = %v", link, err)
			}
		}
		base, token := previewBase(t, fixture.mint(t, previewMintRoute, "docs/a.html"))
		for _, tc := range []struct {
			path, destination string
			status            int
			code              string
		}{
			{"docs/app.js", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/app.js", "", http.StatusForbidden, "preview_forbidden"},
			{"docs/app.css", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/main.ts", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/main.ts", "script", http.StatusForbidden, "preview_forbidden"},
			{"docs/b.htm", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/README.md", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/README.md", "iframe", http.StatusForbidden, "preview_forbidden"},
			{"docs/.hidden.json", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/.cache/x.json", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/.env", "empty", http.StatusForbidden, "preview_forbidden"},
			{"shared/data.json", "empty", http.StatusForbidden, "preview_forbidden"},
			{"shared/data.json", "", http.StatusForbidden, "preview_forbidden"},
			{"docs/data.json", "script", http.StatusForbidden, "preview_forbidden"},
			{"docs/logo.png", "script", http.StatusForbidden, "preview_forbidden"},
			{"docs/source.png", "image", http.StatusForbidden, "preview_forbidden"},
			{"docs/far.json", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/env.json", "empty", http.StatusForbidden, "sensitive_file"},
			{"docs/credentials.json", "empty", http.StatusForbidden, "sensitive_file"},
			{"docs/escape.png", "image", http.StatusForbidden, "path_outside_root"},
			{"docs/%2E%2E/%2E%2E/x.png", "image", http.StatusBadRequest, "invalid_path"},
			{"docs/%2E%2E/shared/data.json", "empty", http.StatusForbidden, "preview_forbidden"},
			{"docs/missing.png", "image", http.StatusNotFound, "file_not_found"},
		} {
			response := fixture.load(t, http.MethodGet, base+tc.path, tc.destination)
			var payload contract.ErrorPayload
			decodeJSONResponse(t, response, &payload)
			if response.Code != tc.status || payload.Code != tc.code {
				t.Fatalf("%s as %q = %d %s", tc.path, tc.destination, response.Code, response.Body)
			}
			if response.Header().Get("Access-Control-Allow-Origin") != "" ||
				strings.Contains(response.Body.String(), "SECRET") ||
				strings.Contains(
					response.Body.String(),
					fixture.root,
				) || strings.Contains(response.Body.String(), token) {
				t.Fatalf(
					"%s as %q lets the page read more than the refusal: %s",
					tc.path,
					tc.destination,
					response.Body,
				)
			}
		}
	})

	t.Run("Should serve ranges and HEAD without a body", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, files)
		preview := fixture.mint(t, previewMintRoute, "docs/a.html")
		base, _ := previewBase(t, preview)
		part := fixture.load(t, http.MethodGet, base+"docs/clip.mp4", "video", "Range", "bytes=2-5")
		if part.Code != http.StatusPartialContent || part.Body.String() != "2345" ||
			part.Header().Get("Content-Range") != "bytes 2-5/10" {
			t.Fatalf("range = %d %q %q", part.Code, part.Header().Get("Content-Range"), part.Body)
		}
		for _, target := range []string{base + "docs/clip.mp4", preview.URL} {
			full := fixture.load(t, http.MethodGet, target, "")
			head := fixture.load(t, http.MethodHead, target, "")
			if head.Code != http.StatusOK || head.Body.Len() != 0 ||
				head.Header().Get("Content-Length") != strconv.Itoa(full.Body.Len()) {
				t.Fatalf("HEAD %s = %d, length %q, body %q; GET body has %d bytes", target, head.Code,
					head.Header().Get("Content-Length"), head.Body, full.Body.Len())
			}
		}
	})

	t.Run("Should keep null origins and framing out of every other route", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, files)
		preview := fixture.mint(t, previewMintRoute, "docs/a.html")
		_, token := previewBase(t, preview)
		body := mustJSONBody(t, contract.FilePreviewRequest{Path: "docs/a.html"})
		null := map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}
		for _, tc := range []struct {
			method, target string
			body           []byte
		}{
			{http.MethodPost, previewMintRoute, body},
			{http.MethodGet, "/api/workspaces/ws/files/content?path=docs/note.txt", nil},
			{http.MethodPost, preview.URL, nil},
		} {
			response := performRequestWithHeaders(t, fixture.handler, tc.method, tc.target, tc.body, null)
			if response.Code != http.StatusForbidden || response.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("%s %s from a null origin = %d %s", tc.method, tc.target, response.Code, response.Body)
			}
		}
		content := performRequest(t, fixture.handler, http.MethodGet,
			"/api/workspaces/ws/files/content?path=docs/note.txt", nil)
		if content.Code != http.StatusOK || content.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("content = %d, X-Frame-Options %q", content.Code, content.Header().Get("X-Frame-Options"))
		}
		rebound := performRequest(t, fixture.handler, http.MethodGet, "http://evil.example"+preview.URL, nil)
		if rebound.Code != http.StatusForbidden {
			t.Fatalf("preview for a rebound host = %d", rebound.Code)
		}
		if local := fixture.load(t, http.MethodGet, "/c/local"+preview.URL, "iframe"); local.Code != http.StatusOK {
			t.Fatalf("preview through the local computer alias = %d %s", local.Code, local.Body)
		}
		if logs := fixture.logs.String(); !strings.Contains(logs, core.FilePreviewRoute) ||
			strings.Contains(logs, token) {
			t.Fatalf("access log misses the preview route or holds its token: %s", logs)
		}
	})

	t.Run("Should hide the token and ambient credentials from later middleware", func(t *testing.T) {
		t.Parallel()
		engine := gin.New()
		engine.Use(filePreviewBoundary())
		var dump []byte
		var token string
		engine.GET(core.FilePreviewRoute, func(c *gin.Context) {
			var err error
			if dump, err = httputil.DumpRequest(c.Request, false); err != nil {
				t.Errorf("httputil.DumpRequest() error = %v", err)
			}
			token = c.Param("token")
		})
		performRequestWithHeaders(
			t,
			engine,
			http.MethodGet,
			contract.FilePreviewPathPrefix+"token-value/a.html?q=1",
			nil,
			map[string]string{
				"Cookie":        "a=secret",
				"Authorization": "Bearer secret",
				"Referer":       "http://h/token-value",
			},
		)
		if token != "token-value" || len(dump) == 0 || bytes.Contains(dump, []byte("token-value")) ||
			bytes.Contains(dump, []byte("secret")) {
			t.Fatalf("token = %q, request dump = %s", token, dump)
		}
	})
}

// Invariant: a grant names one authorized root and entry, and ends with its hour, its place in the
// store or its workspace.
func TestFilePreviewGrants(t *testing.T) {
	t.Parallel()

	t.Run("Should renew the same URL and refuse it after it expires", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{"docs/a.html": "<p>a", "docs/b.html": "<p>b"})
		first := fixture.mint(t, previewMintRoute, "docs/a.html")
		if want := fixture.now.Add(time.Hour); !first.ExpiresAt.Equal(want) {
			t.Fatalf("expires_at = %s, want %s", first.ExpiresAt, want)
		}
		if other := fixture.mint(t, previewMintRoute, "docs/b.html"); other.URL == first.URL ||
			strings.HasPrefix(other.URL, strings.TrimSuffix(first.URL, "docs/a.html")) {
			t.Fatalf("two entries share the grant %q", other.URL)
		}
		fixture.now = fixture.now.Add(59 * time.Minute)
		renewed := fixture.mint(t, previewMintRoute, "docs/./a.html")
		if renewed.URL != first.URL || !renewed.ExpiresAt.Equal(fixture.now.Add(time.Hour)) {
			t.Fatalf("renewal = %+v, want the URL of %+v", renewed, first)
		}
		fixture.now = fixture.now.Add(59 * time.Minute)
		if response := fixture.load(t, http.MethodGet, first.URL, "iframe"); response.Code != http.StatusOK {
			t.Fatalf("renewed preview = %d %s", response.Code, response.Body)
		}
		fixture.now = fixture.now.Add(time.Minute)
		assertPreviewGone(t, fixture, first.URL)
		if again := fixture.mint(t, previewMintRoute, "docs/a.html"); again.URL == first.URL ||
			again.Revision == first.Revision {
			t.Fatal("an expired token or its revision came back")
		}
	})

	t.Run("Should replace the URL when the entry resolves to another folder", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{
			"one/a.html": "<p>one", "one/data.json": "1", "two/a.html": "<p>two", "two/data.json": "2",
		})
		link := filepath.Join(fixture.root, "site")
		point := func(folder string) {
			t.Helper()
			if err := os.Symlink(filepath.Join(fixture.root, folder), link); err != nil {
				t.Fatalf("os.Symlink(%q) error = %v", folder, err)
			}
		}
		read := func(preview contract.FilePreviewPayload, status int, want string) {
			t.Helper()
			base, _ := previewBase(t, preview)
			response := fixture.load(t, http.MethodGet, base+"site/data.json", "empty")
			if response.Code != status || (status == http.StatusOK && response.Body.String() != want) {
				t.Fatalf("data = %d %s, want %d %s", response.Code, response.Body, status, want)
			}
		}
		point("one")
		first := fixture.mint(t, previewMintRoute, "site/a.html")
		read(first, http.StatusOK, "1")
		if err := os.Remove(link); err != nil {
			t.Fatalf("os.Remove() error = %v", err)
		}
		point("two")
		read(first, http.StatusForbidden, "")
		moved := fixture.mint(t, previewMintRoute, "site/a.html")
		if moved.URL == first.URL {
			t.Fatal("the running page got the data of another folder")
		}
		assertPreviewGone(t, fixture, first.URL)
		read(first, http.StatusNotFound, "")
		read(moved, http.StatusOK, "2")
		if again := fixture.mint(t, previewMintRoute, "site/a.html"); again.URL != moved.URL {
			t.Fatalf("renewal = %q, want %q", again.URL, moved.URL)
		}
	})

	t.Run("Should refuse an unknown token", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{"docs/a.html": "<p>a"})
		assertPreviewGone(t, fixture, contract.FilePreviewPathPrefix+strings.Repeat("A", 43)+"/docs/a.html")
	})

	t.Run("Should drop the oldest grant above the limit", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{}
		for index := range 257 {
			files[fmt.Sprintf("%03d.html", index)] = "<p>x"
		}
		fixture := newFilePreviewFixture(t, files)
		urls := make([]string, 0, 257)
		for index := range 257 {
			fixture.now = fixture.now.Add(time.Second)
			urls = append(urls, fixture.mint(t, previewMintRoute, fmt.Sprintf("%03d.html", index)).URL)
		}
		assertPreviewGone(t, fixture, urls[0])
		for _, target := range []string{urls[1], urls[256]} {
			if response := fixture.load(t, http.MethodGet, target, "iframe"); response.Code != http.StatusOK {
				t.Fatalf("live grant = %d %s", response.Code, response.Body)
			}
		}
	})

	t.Run("Should give concurrent equal requests one URL", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{"docs/a.html": "<p>a"})
		body := mustJSONBody(t, contract.FilePreviewRequest{Path: "docs/a.html"})
		responses := make([]*httptest.ResponseRecorder, 16)
		var group sync.WaitGroup
		for index := range responses {
			group.Go(func() {
				responses[index] = performRequest(t, fixture.handler, http.MethodPost, previewMintRoute, body)
			})
		}
		group.Wait()
		for _, response := range responses {
			if response.Code != http.StatusOK || response.Body.String() != responses[0].Body.String() {
				t.Fatalf("concurrent mint = %d %s, want %s", response.Code, response.Body, responses[0].Body)
			}
		}
	})

	t.Run("Should end the grant when its workspace is removed", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{"docs/a.html": "<p>a"})
		preview := fixture.mint(t, previewMintRoute, "docs/a.html")
		fixture.removed = true
		assertPreviewGone(t, fixture, preview.URL)
		fixture.removed = false
		assertPreviewGone(t, fixture, preview.URL)
	})

	t.Run("Should bind a worktree preview to the worktree root", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{"docs/a.html": "<p>workspace"})
		preview := fixture.mint(t, previewWorktreeMintRoute, "docs/a.html")
		response := fixture.load(t, http.MethodGet, preview.URL, "iframe")
		if response.Code != http.StatusOK || !strings.HasSuffix(response.Body.String(), "<p>worktree") {
			t.Fatalf("worktree preview = %d %s", response.Code, response.Body)
		}
	})

	t.Run("Should refuse to mint what the content read refuses and what is not HTML", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{
			"docs/a.html": "<p>a", "docs/README.md": "# x", ".env": "SECRET", "dir.html/x.txt": "x",
		})
		for _, tc := range []struct {
			route, body string
			status      int
			code        string
		}{
			{previewMintRoute, `{"path":"docs/README.md"}`, http.StatusUnprocessableEntity, "not_html"},
			{previewMintRoute, `{"path":"dir.html"}`, http.StatusUnprocessableEntity, "not_a_file"},
			{previewMintRoute, `{"path":"docs/missing.html"}`, http.StatusNotFound, "file_not_found"},
			{previewMintRoute, `{"path":".env"}`, http.StatusForbidden, "sensitive_file"},
			{previewMintRoute, `{"path":"../a.html"}`, http.StatusBadRequest, "invalid_path"},
			{previewMintRoute, `{"file":"docs/a.html"}`, http.StatusBadRequest, "invalid_request"},
			{
				"/api/workspaces/ws/worktrees/gone/files/previews", `{"path":"docs/a.html"}`,
				http.StatusNotFound, "worktree_not_found",
			},
		} {
			response := performRequest(t, fixture.handler, http.MethodPost, tc.route, []byte(tc.body))
			var payload contract.ErrorPayload
			decodeJSONResponse(t, response, &payload)
			if response.Code != tc.status || payload.Code != tc.code ||
				strings.Contains(response.Body.String(), fixture.root) {
				t.Fatalf("POST %s %s = %d %s", tc.route, tc.body, response.Code, response.Body)
			}
		}

		request := httptest.NewRequestWithContext(
			core.ContextWithAppToken(t.Context(), apptoken.Token{}), http.MethodPost,
			"http://127.0.0.1"+previewMintRoute, strings.NewReader(`{"path":"docs/a.html"}`),
		)
		response := httptest.NewRecorder()
		fixture.handler.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("mint with an app token = %d %s", response.Code, response.Body)
		}
	})
}

// Invariant: the revision moves once for each change to a file that the page asked for, and only then.
func TestFilePreviewRevision(t *testing.T) {
	t.Parallel()

	t.Run("Should move once for each change on disk and stay stable between changes", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{
			"docs/a.html": "<p>a", "docs/app.css": "p{}", "docs/app.js": "run()", "docs/unused.css": "p{}",
		})
		first := fixture.mint(t, previewMintRoute, "docs/a.html")
		if first.Revision == "" {
			t.Fatal("the first preview has no revision")
		}
		base, _ := previewBase(t, first)
		load := func(name, destination string, status int) {
			t.Helper()
			if response := fixture.load(t, http.MethodGet, base+name, destination); response.Code != status {
				t.Fatalf("%s = %d %s, want %d", name, response.Code, response.Body, status)
			}
		}
		write := func(name, body string) func() {
			return func() { writePreviewFile(t, fixture.root, name, body) }
		}
		last := first.Revision
		for _, step := range []struct {
			name    string
			act     func()
			changes bool
		}{
			{"load the page", func() {
				load("docs/a.html", "iframe", http.StatusOK)
				load("docs/app.css", "style", http.StatusOK)
				load("docs/app.js", "script", http.StatusOK)
				load("docs/late.json", "empty", http.StatusNotFound)
				load("docs/main.go", "empty", http.StatusForbidden)
			}, false},
			{"change a file that the page does not use", write("docs/unused.css", "p{color:red}"), false},
			{"add a file that the policy refused", write("docs/main.go", "package x"), false},
			{"change the style", write("docs/app.css", "p{color:red}"), true},
			{"load the new style", func() { load("docs/app.css", "style", http.StatusOK) }, false},
			{"add the missing file", write("docs/late.json", "{}"), true},
			{"remove the script", func() {
				if err := os.Remove(filepath.Join(fixture.root, "docs", "app.js")); err != nil {
					t.Fatalf("os.Remove() error = %v", err)
				}
			}, true},
			{"load the page without the script", func() {
				load("docs/a.html", "iframe", http.StatusOK)
				load("docs/app.js", "script", http.StatusNotFound)
			}, false},
			{"touch the entry without a new size", func() {
				changed := time.Now().Add(time.Hour)
				if err := os.Chtimes(filepath.Join(fixture.root, "docs", "a.html"), changed, changed); err != nil {
					t.Fatalf("os.Chtimes() error = %v", err)
				}
			}, true},
			{"change and load the style before the next request", func() {
				write("docs/app.css", "p{}")()
				load("docs/app.css", "style", http.StatusOK)
			}, true},
			{"change two files together", func() {
				write("docs/app.css", "p{margin:0}")()
				write("docs/late.json", "[1]")()
			}, true},
		} {
			step.act()
			next := fixture.mint(t, previewMintRoute, "docs/a.html")
			if next.URL != first.URL || (next.Revision != last) != step.changes {
				t.Fatalf("%s: preview %+v after revision %q, want a change: %t", step.name, next, last, step.changes)
			}
			if again := fixture.mint(t, previewMintRoute, "docs/a.html"); again.Revision != next.Revision {
				t.Fatalf("%s: revision %q moved to %q without a change", step.name, next.Revision, again.Revision)
			}
			last = next.Revision
		}
	})

	t.Run("Should keep the first files and stay stable above the limit", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"a.html": "<p>a"}
		for index := range 300 {
			files[fmt.Sprintf("%03d.css", index)] = "p{}"
		}
		fixture := newFilePreviewFixture(t, files)
		first := fixture.mint(t, previewMintRoute, "a.html")
		base, _ := previewBase(t, first)
		for range 2 {
			for index := range 300 {
				response := fixture.load(t, http.MethodGet, fmt.Sprintf("%s%03d.css", base, index), "style")
				if response.Code != http.StatusOK {
					t.Fatalf("style %d = %d %s", index, response.Code, response.Body)
				}
			}
			if next := fixture.mint(t, previewMintRoute, "a.html"); next.Revision != first.Revision {
				t.Fatalf("revision moved from %q to %q without a change", first.Revision, next.Revision)
			}
		}
		writePreviewFile(t, fixture.root, "000.css", "p{color:red}")
		if next := fixture.mint(t, previewMintRoute, "a.html"); next.Revision == first.Revision {
			t.Fatal("a change to a tracked file is not reported")
		}
	})

	t.Run("Should report one change to concurrent requests", func(t *testing.T) {
		t.Parallel()
		fixture := newFilePreviewFixture(t, map[string]string{"a.html": "<p>a"})
		first := fixture.mint(t, previewMintRoute, "a.html")
		writePreviewFile(t, fixture.root, "a.html", "<p>changed")
		body := mustJSONBody(t, contract.FilePreviewRequest{Path: "a.html"})
		responses := make([]*httptest.ResponseRecorder, 16)
		var group sync.WaitGroup
		for index := range responses {
			group.Go(func() {
				responses[index] = performRequest(t, fixture.handler, http.MethodPost, previewMintRoute, body)
			})
		}
		group.Wait()
		settled := fixture.mint(t, previewMintRoute, "a.html")
		if settled.Revision == first.Revision {
			t.Fatal("the change is not reported")
		}
		for _, response := range responses {
			var payload contract.FilePreviewResponse
			decodeJSONResponse(t, response, &payload)
			if response.Code != http.StatusOK || payload.Preview.Revision != settled.Revision {
				t.Fatalf("concurrent mint = %d %s, want revision %q", response.Code, response.Body, settled.Revision)
			}
		}
	})
}

func assertPreviewGone(t *testing.T, fixture *filePreviewFixture, target string) {
	t.Helper()
	response := fixture.load(t, http.MethodGet, target, "iframe")
	var payload contract.ErrorPayload
	decodeJSONResponse(t, response, &payload)
	if response.Code != http.StatusNotFound || payload.Code != "preview_not_found" {
		t.Fatalf("GET %s = %d %s, want 404 preview_not_found", target, response.Code, response.Body)
	}
}

// Invariant: the added script runs before every page script, and nothing else in the page changes. It
// covers storage and the links that leave the app's frame; E2E-002 runs both in a browser.
func TestFilePreviewDocument(t *testing.T) {
	t.Parallel()

	const page = `<script>page()</script>`
	for _, tc := range []struct{ name, before, after, contentType string }{
		{
			name:   "Should start the head after a quoted attribute",
			before: `<!doctype html><html data-x="a>b"><head>`, after: page + `</head><body></body></html>`,
		},
		{name: "Should start a page without a head", after: `<h1>x</h1>` + page},
		{name: "Should not take a header element for the head", after: `<header>x</header>` + page},
		{name: "Should keep a byte order mark first", before: "\ufeff<!DOCTYPE html>\n", after: `<p>x` + page},
		{
			name:   "Should ignore a head inside a comment",
			before: "<!-- <head> -->\n<!DOCTYPE html><!--><HTML><!-- x --!><HEAD data-x=1>", after: page,
		},
		{name: "Should stay before an unterminated comment", before: "<!doctype html>", after: "<!-- <head>" + page},
		{
			name:   "Should move a declared encoding to the header",
			before: `<head>`, after: `<meta charset="windows-1252">` + page + "\xe9",
			contentType: "text/html; charset=windows-1252",
		},
		{
			name:   "Should ignore an encoding inside a comment",
			before: `<head>`, after: `<!-- <meta charset="utf-8"> --><meta charset="windows-1252">` + page + "\xe9",
			contentType: "text/html; charset=windows-1252",
		},
		{
			name:        "Should not take a quoted attribute value for a comment",
			before:      `<head>`,
			after:       `<meta name="example" content="<!--"><meta charset="windows-1252">` + page + "\xe9",
			contentType: "text/html; charset=windows-1252",
		},
		{
			name:   "Should ignore an encoding inside the value of another attribute",
			before: `<head>`,
			after:  `<meta name="description" content="> charset=windows-1252"><meta charset="utf-8">` + page,
		},
		{
			name:        "Should read the encoding of an http-equiv element",
			before:      `<head>`,
			after:       `<META content='text/html; charset=windows-1252' HTTP-EQUIV=Content-Type>` + page + "\xe9",
			contentType: "text/html; charset=windows-1252",
		},
		{
			name:   "Should keep the doctype first after a comment longer than the scanned part",
			before: "<!--" + strings.Repeat("x", 66_000) + "--><!doctype html><html><head>", after: page,
		},
		{
			name:   "Should find the head when the scanned part ends inside its tag",
			before: "<!--" + strings.Repeat("x", 64<<10-12) + "--><head>", after: page,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := newFilePreviewFixture(t, map[string]string{"a.html": tc.before + tc.after})
			response := fixture.load(t, http.MethodGet, fixture.mint(t, previewMintRoute, "a.html").URL, "iframe")
			before, script, after := splitPreviewScript(t, response.Body.String())
			if response.Code != http.StatusOK || before != tc.before || after != tc.after {
				t.Fatalf("document = %d, before %q, after %q; want %q and %q",
					response.Code, before, after, tc.before, tc.after)
			}
			for _, name := range []string{"localStorage", "sessionStorage", "compozy:preview-open-link"} {
				if !strings.Contains(script, name) {
					t.Fatalf("added script does not cover %s: %s", name, script)
				}
			}
			want := tc.contentType
			if want == "" {
				want = "text/html; charset=utf-8"
			}
			if got := response.Header().Get("Content-Type"); got != want {
				t.Fatalf("Content-Type = %q, want %q", got, want)
			}
			if got := response.Header().Get("Content-Length"); got != strconv.Itoa(response.Body.Len()) {
				t.Fatalf("Content-Length = %q for %d bytes", got, response.Body.Len())
			}
		})
	}

	t.Run("Should convert a UTF-16 page", func(t *testing.T) {
		t.Parallel()
		source := "\xff\xfe"
		for _, char := range "<head><p>olá" {
			source += string([]byte{byte(char), byte(char >> 8)})
		}
		fixture := newFilePreviewFixture(t, map[string]string{"a.html": source})
		response := fixture.load(t, http.MethodGet, fixture.mint(t, previewMintRoute, "a.html").URL, "iframe")
		before, _, after := splitPreviewScript(t, response.Body.String())
		if before != "<head>" || after != "<p>olá" ||
			response.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatalf("document = %q %q as %q", before, after, response.Header().Get("Content-Type"))
		}
	})

	t.Run("Should stream a page larger than the scanned part", func(t *testing.T) {
		t.Parallel()
		tail := strings.Repeat("é", 100<<10)
		fixture := newFilePreviewFixture(t, map[string]string{"a.html": "<head>x" + tail})
		response := fixture.load(t, http.MethodGet, fixture.mint(t, previewMintRoute, "a.html").URL, "iframe")
		if before, _, after := splitPreviewScript(t, response.Body.String()); before != "<head>" || after != "x"+tail ||
			response.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatalf("document has %d bytes before and %d after the script as %q", len(before), len(after),
				response.Header().Get("Content-Type"))
		}
	})

	t.Run("Should leave other files and fetched markup unchanged", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"a b#1.html": "<p>a", "app.js": "run()", "logo.svg": "<svg/>"}
		fixture := newFilePreviewFixture(t, files)
		preview := fixture.mint(t, previewMintRoute, "a b#1.html")
		base, _ := previewBase(t, preview)
		for name, destination := range map[string]string{"a b#1.html": "empty", "app.js": "script", "logo.svg": "iframe"} {
			response := fixture.load(t, http.MethodGet, base+url.PathEscape(name), destination)
			if response.Code != http.StatusOK || response.Body.String() != files[name] {
				t.Fatalf("%s = %d %q", name, response.Code, response.Body)
			}
		}
	})
}
