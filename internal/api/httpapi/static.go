package httpapi

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"embed"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	webassets "github.com/compozy/compozy-web-assets"
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/remoteproto"
)

const webDistDirEnvVar = "COMPOZY_WEB_DIST_DIR"

// wasm-unsafe-eval lets the on-device dictation engine compile WebAssembly; eval stays forbidden.
const productionContentSecurityPolicy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; font-src 'self'; " +
	"connect-src 'self'; worker-src 'self' blob:; frame-src 'self'; frame-ancestors 'none'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'"

type staticSourceFS struct {
	fs     fs.FS
	source string
}

func newStaticFS() (staticSourceFS, error) {
	if override := strings.TrimSpace(os.Getenv(webDistDirEnvVar)); override != "" {
		return newLocalStaticFS(override)
	}
	return newEmbeddedStaticFS()
}

func NewHostedAppHandler(logger *slog.Logger, startedAt time.Time, cloudOrigin string) (http.Handler, error) {
	return NewHostedAppHandlerFromDir(logger, startedAt, cloudOrigin, "")
}

func NewHostedAppHandlerFromDir(
	logger *slog.Logger,
	startedAt time.Time,
	cloudOrigin string,
	distDir string,
) (http.Handler, error) {
	var (
		source staticSourceFS
		err    error
	)
	if trimmed := strings.TrimSpace(distDir); trimmed != "" {
		source, err = newLocalStaticFS(trimmed)
	} else {
		source, err = newStaticFS()
	}
	if err != nil {
		return nil, err
	}
	handlers := &Handlers{
		BaseHandlers: &core.BaseHandlers{Logger: logger, StartedAt: startedAt},
		staticFS:     source.fs,
		hostedAssets: &compressedAssets{},
		hostedCloudMeta: []byte(`<head><meta name="compozy-cloud-origin" content="` +
			html.EscapeString(cloudOrigin) + `">`),
	}
	router := ginutil.NewEngine()
	router.NoRoute(handlers.serveStaticRoute)
	return router, nil
}

func newEmbeddedStaticFS() (staticSourceFS, error) {
	staticFS, err := fs.Sub(webassets.DistFS, webassets.DistDir)
	if err != nil {
		return staticSourceFS{}, fmt.Errorf("embedded web bundle directory %q: %w", webassets.DistDir, err)
	}
	if _, err := fs.Stat(staticFS, "index.html"); err != nil {
		return staticSourceFS{}, fmt.Errorf("embedded web bundle missing index.html: %w", err)
	}
	return staticSourceFS{
		fs:     staticFS,
		source: fmt.Sprintf("embedded %s/%s", "github.com/compozy/compozy-web-assets", webassets.DistDir),
	}, nil
}

func newLocalStaticFS(dir string) (staticSourceFS, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return staticSourceFS{}, fmt.Errorf("%s resolve %q: %w", webDistDirEnvVar, dir, err)
	}
	//nolint:gosec // dir is the operator-chosen web dist directory, not request input.
	info, err := os.Stat(absDir)
	if err != nil {
		return staticSourceFS{}, fmt.Errorf("%s stat %q: %w", webDistDirEnvVar, absDir, err)
	}
	if !info.IsDir() {
		return staticSourceFS{}, fmt.Errorf("%s %q is not a directory", webDistDirEnvVar, absDir)
	}
	indexPath := filepath.Join(absDir, "index.html")
	//nolint:gosec // dir is the operator-chosen web dist directory, not request input.
	indexInfo, err := os.Stat(indexPath)
	if err != nil {
		return staticSourceFS{}, fmt.Errorf(
			"%s missing readable index.html at %q: %w",
			webDistDirEnvVar,
			indexPath,
			err,
		)
	}
	if indexInfo.IsDir() {
		return staticSourceFS{}, fmt.Errorf("%s index.html at %q is a directory", webDistDirEnvVar, indexPath)
	}
	//nolint:gosec // dir is the operator-chosen web dist directory, not request input.
	file, err := os.Open(indexPath)
	if err != nil {
		return staticSourceFS{}, fmt.Errorf("%s open index.html at %q: %w", webDistDirEnvVar, indexPath, err)
	}
	if err := file.Close(); err != nil {
		return staticSourceFS{}, fmt.Errorf("%s close index.html at %q: %w", webDistDirEnvVar, indexPath, err)
	}
	return staticSourceFS{
		fs:     os.DirFS(absDir),
		source: webDistDirEnvVar + "=" + absDir,
	}, nil
}

//go:embed notices
var releaseNotices embed.FS

func (h *Handlers) serveStaticRoute(c *gin.Context) {
	if c == nil {
		return
	}
	requestPath := normalizedRequestPath(c.Request.URL.Path)
	if isAPIPath(requestPath) {
		core.RespondRouteNotFound(c)
		return
	}
	if h == nil || h.staticFS == nil {
		respondNotFound(c)
		return
	}
	if isStaticBypassPath(requestPath) || !isStaticRequestMethod(c.Request.Method) {
		respondNotFound(c)
		return
	}

	const notices = "THIRD_PARTY_NOTICES.md"
	if requestPath == "/"+notices {
		if data, err := releaseNotices.ReadFile("notices/" + notices); err == nil {
			c.Header("Cache-Control", "no-cache")
			c.Header("Content-Security-Policy", productionContentSecurityPolicy)
			c.Header("Content-Type", "text/plain; charset=utf-8")
			http.ServeContent(c.Writer, c.Request, notices, h.StartedAt, bytes.NewReader(data))
			return
		}
	}
	if asset, ok := h.resolveStaticAsset(requestPath); ok {
		h.serveAsset(c, asset)
		return
	}
	if shouldServeSPAIndex(requestPath, c.GetHeader("Accept")) {
		h.serveAsset(c, "index.html")
		return
	}

	respondNotFound(c)
}

func (h *Handlers) resolveStaticAsset(requestPath string) (string, bool) {
	if h == nil || h.staticFS == nil {
		return "", false
	}

	asset := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(requestPath)), "/")
	if asset == "manifest.webmanifest" {
		asset = "site.webmanifest"
	}
	if asset == "." || asset == "" {
		return "index.html", true
	}
	if info, err := fs.Stat(h.staticFS, asset); err == nil && !info.IsDir() {
		return asset, true
	}

	return "", false
}

func (h *Handlers) serveAsset(c *gin.Context, asset string) {
	cleanAsset := strings.TrimPrefix(asset, "/")
	file, err := h.staticFS.Open(cleanAsset)
	if err != nil {
		respondNotFound(c)
		return
	}
	defer func() {
		if err := file.Close(); err != nil {
			h.Logger.Debug("httpapi: close static asset failed", "asset", cleanAsset, "error", err)
		}
	}()
	info, err := file.Stat()
	if err != nil {
		respondNotFound(c)
		return
	}
	modified := cmp.Or(info.ModTime(), h.StartedAt)
	c.Header("Content-Security-Policy", productionContentSecurityPolicy)
	c.Header("Cache-Control", staticCacheControl(cleanAsset))
	if c.Request.URL.Path == remoteproto.BrowserCallbackPath {
		c.Header("Cache-Control", "no-store")
	}
	if strings.HasSuffix(cleanAsset, ".webmanifest") {
		c.Header("Content-Type", "application/manifest+json")
	}

	if cleanAsset == "index.html" && len(h.hostedCloudMeta) != 0 {
		data, err := io.ReadAll(file)
		if err != nil {
			respondNotFound(c)
			return
		}
		c.Header("Cache-Control", "no-store")
		data = bytes.Replace(data, []byte("<head>"), h.hostedCloudMeta, 1)
		http.ServeContent(c.Writer, c.Request, cleanAsset, time.Time{}, bytes.NewReader(data))
		return
	}

	if h.hostedAssets != nil && compressibleAsset(cleanAsset) {
		c.Writer.Header().Add("Vary", "Accept-Encoding")
		if c.GetHeader("Range") == "" && core.AcceptsGzip(c.GetHeader("Accept-Encoding")) {
			compressed, err := h.hostedAssets.read(cleanAsset, file)
			if err != nil {
				h.Logger.Error("httpapi: cannot compress static asset", "asset", cleanAsset, "error", err)
				c.Status(http.StatusInternalServerError)
				return
			}
			c.Header("Content-Encoding", "gzip")
			c.Header("Content-Length", strconv.Itoa(len(compressed)))
			http.ServeContent(c.Writer, c.Request, path.Base(asset), modified, bytes.NewReader(compressed))
			return
		}
	}
	if seeker, ok := file.(io.ReadSeeker); ok {
		http.ServeContent(c.Writer, c.Request, path.Base(asset), modified, seeker)
		return
	}

	data, err := io.ReadAll(file)
	if err != nil {
		respondNotFound(c)
		return
	}
	http.ServeContent(c.Writer, c.Request, path.Base(asset), modified, bytes.NewReader(data))
}

// Each hosted handler owns its cache. Two distributions can use different asset names.
type compressedAssets struct {
	mu      sync.Mutex
	entries map[string]func() ([]byte, error)
}

func (a *compressedAssets) read(name string, file io.Reader) ([]byte, error) {
	a.mu.Lock()
	if a.entries == nil {
		a.entries = make(map[string]func() ([]byte, error))
	}
	load := a.entries[name]
	if load == nil {
		load = sync.OnceValues(func() ([]byte, error) {
			data, err := compressAsset(file)
			if err != nil {
				// Evict once, before waking waiters. A late waiter must not evict a successful retry.
				a.mu.Lock()
				delete(a.entries, name)
				a.mu.Unlock()
			}
			return data, err
		})
		a.entries[name] = load
	}
	a.mu.Unlock()
	// The first caller also waits here, so its file remains open through compression.
	return load()
}

func compressAsset(file io.Reader) ([]byte, error) {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := io.Copy(writer, file); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func compressibleAsset(asset string) bool {
	switch path.Ext(asset) {
	case ".js", ".css", ".svg", ".json", ".wasm":
		return fingerprintedAsset.MatchString(asset)
	default:
		return false
	}
}

// fingerprintedAsset matches Vite's build output, assets/<name>-<8-character hash>.<ext>. Public
// files copied under assets/ keep their own subdirectories (emojibase), so they never match.
var fingerprintedAsset = regexp.MustCompile(`^assets/[^/]+-[A-Za-z0-9_-]{8}\.[A-Za-z0-9]+$`)

// staticCacheControl makes clients revalidate the SPA shell and every unversioned file before
// reusing a cached copy. Without it a browser may keep a heuristically fresh index.html across a
// runtime update and boot the previous release's bundle (#742). A fingerprinted file's URL
// changes with its content, so it can be cached for good.
func staticCacheControl(asset string) string {
	if fingerprintedAsset.MatchString(asset) {
		return "public, max-age=31536000, immutable"
	}
	return "no-cache"
}

func normalizedRequestPath(rawPath string) string {
	clean := path.Clean("/" + strings.TrimSpace(rawPath))
	if clean == "." {
		return "/"
	}
	return clean
}

func isAPIPath(requestPath string) bool {
	return requestPath == "/api" || strings.HasPrefix(requestPath, "/api/")
}

func isStaticBypassPath(requestPath string) bool {
	return requestPath == "/ws" || strings.HasPrefix(requestPath, "/ws/")
}

func isStaticRequestMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead:
		return true
	default:
		return false
	}
}

func shouldServeSPAIndex(requestPath string, accept string) bool {
	if requestPath == "/" {
		return true
	}
	if strings.Contains(strings.ToLower(accept), "text/html") {
		return true
	}

	lastSegment := path.Base(requestPath)
	return !strings.Contains(lastSegment, ".")
}

func respondNotFound(c *gin.Context) {
	c.String(http.StatusNotFound, "404 page not found")
}
